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
        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/stats"
)

// qcRouter — маршруты /api/qc (контроль качества по данным ЛИС get_lis_qc_data); монтируется внутри requireAuth.
// Доступны только тесты из мониторинга.
func (s *Server) qcRouter() http.Handler {
        r := chi.NewRouter()
        r.Get("/tests", s.qcTests)
        r.Get("/points", s.qcPoints)
        r.Get("/summary", s.qcSummary)
        r.Get("/rules", s.qcGetRules)
        r.Put("/points/{id}/reason", s.qcSetReason)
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
                if codes, err = s.Monitoring.QCCodes(r.Context(), tc); err != nil {
                        monErr(w, err)
                        return
                }
        } else {
                var err error
                if codes, err = s.Monitoring.QCCollectCodes(r.Context(), false); err != nil {
                        monErr(w, err)
                        return
                }
        }
        uid := claims(r).UID
        batch := strings.TrimSpace(in.TestCode) == ""
        s.audit(r, "запущена загрузка контроля качества", "from", in.From, "to", in.To, "tests", len(codes))
        go func() {
                bg := applog.WithUser(context.Background(), &uid)
                var (
                        res monitoring.QCCollectResult
                        err error
                )
                if batch {
                        res, err = s.Monitoring.CollectQCBatch(bg, codes, from, to)
                } else {
                        res, err = s.Monitoring.CollectQC(bg, codes, from, to)
                }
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
                codes, err := s.Monitoring.QCCodes(bg, code)
                if err != nil {
                        codes = []string{code}
                }
                if _, err := s.Monitoring.CollectQC(bg, codes, to.AddDate(0, 0, -monitoring.QCInitialDays), to); err != nil {
                        applog.Warn(monitoring.Module, "не удалось загрузить контроль качества для нового теста мониторинга", "test", code, "error", err.Error())
                }
        }()
}

// reportQC — блок «Контроль качества» отчёта за период (Этап 13.4): GET /api/reports/{id}/qc?item_id=&threshold_pct=.
// Период и прибор — из отчёта; смещения пациентов по приборам — из выбранного пункта (по умолчанию первый).
// Тест не из мониторинга — monitored=false (контроль собирается только по тестам мониторинга).
func (s *Server) reportQC(w http.ResponseWriter, r *http.Request) {
        if !s.monReady(w) {
                return
        }
        id, ok := idParam(r, "id")
        if !ok {
                writeErr(w, http.StatusBadRequest, "bad_id")
                return
        }
        q := r.URL.Query()
        thr := 0.0
        if v := q.Get("threshold_pct"); v != "" {
                f, err := strconv.ParseFloat(v, 64)
                if err != nil || f <= 0 || f > 100 {
                        writeErr(w, http.StatusBadRequest, "bad_threshold")
                        return
                }
                thr = f
        }
        var itemID int64
        if v := q.Get("item_id"); v != "" {
                n, err := strconv.ParseInt(v, 10, 64)
                if err != nil || n <= 0 {
                        writeErr(w, http.StatusBadRequest, "bad_id")
                        return
                }
                itemID = n
        }
        rep, err := s.Reports.Get(r.Context(), id, true)
        if err != nil {
                dbErr(w, err)
                return
        }
        var eq *int64
        if rep.Equipment != nil && rep.Equipment.ID > 0 {
                e := rep.Equipment.ID
                eq = &e
        }
        var patients []monitoring.PatientEquipment
        for i, it := range rep.Items {
                if (itemID == 0 && i > 0) || (itemID != 0 && it.ID != itemID) {
                        continue
                }
                var st struct {
                        ByEquipment []stats.EquipmentSummary `json:"byEquipment"`
                }
                if len(it.Stats) > 0 {
                        _ = json.Unmarshal(it.Stats, &st)
                }
                for _, e := range st.ByEquipment {
                        patients = append(patients, monitoring.PatientEquipment{EquipmentID: e.EquipmentID, Label: e.Label,
                                N: e.N, Median: e.Median, MedianDiffPct: e.MedianDiffPct})
                }
        }
        rules, err := s.qcRules(r.Context())
        if err != nil {
                dbErr(w, err)
                return
        }
        res, err := s.Monitoring.ReportQC(r.Context(), rep.TestCode, rep.DateFrom, rep.DateTo, eq, patients, thr, rules)
        if err != nil {
                monErr(w, err)
                return
        }
        writeJSON(w, http.StatusOK, res)
}

// qcSetReason — PUT /api/qc/points/{id}/reason {reason, comment}: причина исключения точки контроля.
// Пустой reason удаляет причину. Доступно любому пользователю (журнал фиксирует автора).
func (s *Server) qcSetReason(w http.ResponseWriter, r *http.Request) {
        id, ok := idParam(r, "id")
        if !ok {
                writeErr(w, http.StatusBadRequest, "bad_id")
                return
        }
        if !s.monReady(w) {
                return
        }
        var in struct {
                Reason  string `json:"reason"`
                Comment string `json:"comment"`
        }
        if err := readJSON(r, &in); err != nil {
                writeErr(w, http.StatusBadRequest, "bad_json")
                return
        }
        reason, comment, err := monitoring.NormalizeQCReason(in.Reason, in.Comment)
        if err != nil {
                writeErr(w, http.StatusBadRequest, err.Error())
                return
        }
        if err := s.Monitoring.Store().SetQCPointReason(r.Context(), id, reason, comment, claims(r).UID); err != nil {
                monErr(w, err)
                return
        }
        s.audit(r, "указана причина исключения точки контроля", "point", id, "reason", reason)
        writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
