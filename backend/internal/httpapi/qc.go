package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/monitoring"
)

// qcRouter — маршруты /api/qc (контроль качества по данным ЛИС get_lis_qc_data); монтируется внутри requireAuth.
// Доступны только тесты из мониторинга.
func (s *Server) qcRouter() http.Handler {
	r := chi.NewRouter()
	r.Get("/tests", s.qcTests)
	r.Get("/points", s.qcPoints)
	r.Get("/summary", s.qcSummary)
	r.Get("/rules", s.qcGetRules)
	r.Group(func(r chi.Router) {
		r.Use(s.requireAdmin)
		r.Post("/collect", s.qcCollect)
		r.Put("/rules", s.qcPutRules)
	})
	return r
}

func (s *Server) qcTests(w http.ResponseWriter, r *http.Request) {
	if !s.monReady(w) {
		return
	}
	list, err := s.Monitoring.QCTests(r.Context())
	if err != nil {
		monErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// qcFilter разбирает test_code (обязателен, только тест из мониторинга), from, to, equipment_id, level.
func (s *Server) qcFilter(w http.ResponseWriter, r *http.Request) (monitoring.QCFilter, bool) {
	q := r.URL.Query()
	f := monitoring.QCFilter{TestCode: strings.TrimSpace(q.Get("test_code")), From: q.Get("from"), To: q.Get("to")}
	if f.TestCode == "" {
		writeErr(w, http.StatusBadRequest, "test_code_required")
		return f, false
	}
	if !validDateQuery(f.From) || !validDateQuery(f.To) {
		writeErr(w, http.StatusBadRequest, "bad_date")
		return f, false
	}
	if v := q.Get("equipment_id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id < 0 {
			writeErr(w, http.StatusBadRequest, "bad_equipment")
			return f, false
		}
		f.EquipmentID = &id
	}
	if v := q.Get("level"); v != "" {
		l, err := strconv.Atoi(v)
		if err != nil || l < 0 {
			writeErr(w, http.StatusBadRequest, "bad_level")
			return f, false
		}
		f.LevelRank = &l
	}
	ok, err := s.Monitoring.IsMonitoredTest(r.Context(), f.TestCode)
	if err != nil {
		monErr(w, err)
		return f, false
	}
	if !ok {
		writeErr(w, http.StatusNotFound, "test_not_monitored")
		return f, false
	}
	return f, true
}

func (s *Server) qcPoints(w http.ResponseWriter, r *http.Request) {
	if !s.monReady(w) {
		return
	}
	f, ok := s.qcFilter(w, r)
	if !ok {
		return
	}
	pts, err := s.qcEvaluated(r, f)
	if err != nil {
		monErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pts)
}

func (s *Server) qcSummary(w http.ResponseWriter, r *http.Request) {
	if !s.monReady(w) {
		return
	}
	f, ok := s.qcFilter(w, r)
	if !ok {
		return
	}
	pts, err := s.qcEvaluated(r, f)
	if err != nil {
		monErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, monitoring.SummarizeQCEval(pts))
}

// qcRules — текущий набор правил Вестгарда из системной настройки (пусто/повреждено — по умолчанию).
func (s *Server) qcRules(ctx context.Context) ([]monitoring.WestgardRule, error) {
	m, err := s.Settings.All(ctx)
	if err != nil {
		return nil, err
	}
	return monitoring.ParseWestgardRules(m[monitoring.QCRulesSettingKey]), nil
}

// qcEvaluated — точки периода с результатом правил Вестгарда (вычисляются на чтении).
func (s *Server) qcEvaluated(r *http.Request, f monitoring.QCFilter) ([]monitoring.QCPointEval, error) {
	rules, err := s.qcRules(r.Context())
	if err != nil {
		return nil, err
	}
	return s.Monitoring.EvaluatedQC(r.Context(), f, rules)
}

// qcGetRules — правила Вестгарда (доступно всем пользователям: нужны для легенды и пояснений).
func (s *Server) qcGetRules(w http.ResponseWriter, r *http.Request) {
	rules, err := s.qcRules(r.Context())
	if err != nil {
		dbErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules, "defaults": monitoring.DefaultWestgardRules()})
}

// qcPutRules — сохранение правил (админ): {"rules":[{"code","enabled","level"}]}; пропущенные — по умолчанию.
func (s *Server) qcPutRules(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Rules []monitoring.WestgardRule `json:"rules"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	rules, err := monitoring.NormalizeWestgardRules(in.Rules)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	b, _ := json.Marshal(rules)
	if err := s.Settings.Update(r.Context(), map[string]string{monitoring.QCRulesSettingKey: string(b)}); err != nil {
		dbErr(w, err)
		return
	}
	on := []string{}
	for _, x := range rules {
		if x.Enabled {
			on = append(on, x.Code+":"+x.Level)
		}
	}
	s.audit(r, "изменены правила Вестгарда", "enabled", strings.Join(on, ","))
	s.qcGetRules(w, r)
}

// qcCollect — загрузка контроля за период в фоне: {"from","to","testCode"?}; без testCode — все тесты мониторинга.
func (s *Server) qcCollect(w http.ResponseWriter, r *http.Request) {
	if !s.monReady(w) {
		return
	}
	var in struct {
		From     string `json:"from"`
		To       string `json:"to"`
		TestCode string `json:"testCode"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	loc := s.Monitoring.Location()
	from, err1 := parseDay(in.From, loc)
	to, err2 := parseDay(in.To, loc)
	if err1 != nil || err2 != nil {
		writeErr(w, http.StatusBadRequest, "bad_date")
		return
	}
	days := int(to.Sub(from).Hours()/24) + 1
	if days < 1 {
		writeErr(w, http.StatusBadRequest, "bad_period")
		return
	}
	if days > monitoring.MaxRunDays {
		writeErr(w, http.StatusBadRequest, "period_too_long")
		return
	}
	var codes []string
	if tc := strings.TrimSpace(in.TestCode); tc != "" {
		ok, err := s.Monitoring.IsMonitoredTest(r.Context(), tc)
		if err != nil {
			monErr(w, err)
			return
		}
		if !ok {
			writeErr(w, http.StatusNotFound, "test_not_monitored")
			return
		}
		codes = []string{tc}
	} else {
		var err error
		if codes, err = s.Monitoring.MonitoredTestCodes(r.Context(), false); err != nil {
			monErr(w, err)
			return
		}
	}
	uid := claims(r).UID
	s.audit(r, "запущена загрузка контроля качества", "from", in.From, "to", in.To, "tests", len(codes))
	go func() {
		bg := applog.WithUser(context.Background(), &uid)
		res, err := s.Monitoring.CollectQC(bg, codes, from, to)
		if err != nil {
			applog.Error(monitoring.Module, "ошибка загрузки контроля качества за период", "points", res.Points, "error", err.Error())
			return
		}
		applog.Info(monitoring.Module, "загрузка контроля качества за период завершена", "tests", res.Tests, "points", res.Points)
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "started", "days": days, "tests": len(codes)})
}

// qcInitialLoad — фоновая загрузка контроля за последние QCInitialDays дней при добавлении теста в мониторинг.
func (s *Server) qcInitialLoad(uid int64, code string) {
	if s.Monitoring == nil || strings.TrimSpace(code) == "" {
		return
	}
	go func() {
		bg := applog.WithUser(context.Background(), &uid)
		to := s.Monitoring.Yesterday().AddDate(0, 0, 1)
		if _, err := s.Monitoring.CollectQC(bg, []string{code}, to.AddDate(0, 0, -monitoring.QCInitialDays), to); err != nil {
			applog.Warn(monitoring.Module, "не удалось загрузить контроль качества для нового теста мониторинга", "test", code, "error", err.Error())
		}
	}()
}
