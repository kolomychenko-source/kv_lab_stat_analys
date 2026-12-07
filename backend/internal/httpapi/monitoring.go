package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/monitoring"
)

// monitoringRouter — маршруты /api/monitoring (монтируется внутри группы requireAuth).
func (s *Server) monitoringRouter() http.Handler {
	r := chi.NewRouter()
	r.Get("/configs", s.monListConfigs)
	r.Get("/configs/{id}", s.monGetConfig)
	r.Get("/configs/{id}/series", s.monSeries)
	r.Get("/configs/{id}/baselines", s.monBaselines)
	r.Get("/stats", s.monStats)
	r.Get("/alerts", s.monAlerts)
	r.Get("/events", s.monEvents)
	r.Get("/groups", s.monListGroups)
	r.Get("/raw", s.monRaw)
	// Ручное заведение событий (калибровка, новый лот, контроль…) доступно всем пользователям;
	// удалить событие может администратор или автор.
	r.Post("/events", s.monCreateEvent)
	r.Put("/events/{id}", s.monUpdateEvent)
	r.Delete("/events/{id}", s.monDeleteEvent)

	r.Group(func(r chi.Router) {
		r.Use(s.requireAdmin)
		r.Post("/configs", s.monCreateConfig)
		r.Put("/configs/{id}", s.monUpdateConfig)
		r.Delete("/configs/{id}", s.monDeleteConfig)
		r.Post("/configs/{id}/run", s.monRun)
		r.Post("/configs/{id}/baseline", s.monBaseline)
		r.Post("/alerts/{id}/ack", s.monAck)
		r.Post("/groups", s.monCreateGroup)
		r.Put("/groups/{id}", s.monUpdateGroup)
		r.Delete("/groups/{id}", s.monDeleteGroup)
		r.Put("/groups/order", s.monReorderGroups)
		r.Put("/configs/{id}/group", s.monSetConfigGroup)
		r.Put("/configs/{id}/chart-limits", s.monSetChartLimits)
		r.Get("/events-token", s.monEventsToken)
		r.Post("/events-token/rotate", s.monRotateEventsToken)
	})
	return r
}

func (s *Server) monReady(w http.ResponseWriter) bool {
	if s.Monitoring == nil {
		writeErr(w, http.StatusServiceUnavailable, "monitoring_unavailable")
		return false
	}
	return true
}

// monErr переводит ошибки мониторинга в HTTP-ответ.
func monErr(w http.ResponseWriter, err error) {
	if errors.Is(err, monitoring.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	switch m := err.Error(); m {
	case "test_code_required", "bad_sex", "bad_ewma_lambda", "bad_cusum_k", "bad_cusum_h", "bad_min_n", "bad_baseline_sigma",
		"bad_date", "bad_period", "period_too_long", "bad_event_type", "bad_equipment", "too_long", "bad_source",
		"group_name_required", "bad_group_order", "bad_chart_limits", "too_many_aliases":
		writeErr(w, http.StatusBadRequest, m)
		return
	case "baseline_insufficient_data", "baseline_zero_sigma":
		writeErr(w, http.StatusUnprocessableEntity, m)
		return
	case "lis_url_not_set", "qc_not_supported":
		writeErr(w, http.StatusBadRequest, m)
		return
	}
	dbErr(w, err)
}

// lisErr — ошибка обращения к ЛИС при сборе/пересчёте.
func lisErr(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusBadGateway, map[string]string{"error": "lis_request_failed", "details": err.Error()})
}

func intParam(r *http.Request, name string) (int, bool) {
	v, ok := idParam(r, name)
	return int(v), ok && v <= 1<<31-1
}

func parseDay(s string, loc *time.Location) (time.Time, error) {
	t, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(s), loc)
	if err != nil {
		return time.Time{}, errors.New("bad_date")
	}
	return t, nil
}

func validDateQuery(v string) bool {
	if v == "" {
		return true
	}
	_, err := time.Parse("2006-01-02", v)
	return err == nil
}

// ---------- конфигурации ----------

func (s *Server) monListConfigs(w http.ResponseWriter, r *http.Request) {
	if !s.monReady(w) {
		return
	}
	list, err := s.Monitoring.Store().ListConfigs(r.Context(), r.URL.Query().Get("active") == "true")
	if err != nil {
		monErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) monGetConfig(w http.ResponseWriter, r *http.Request) {
	id, ok := intParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	if !s.monReady(w) {
		return
	}
	c, err := s.Monitoring.Store().GetConfig(r.Context(), id)
	if err != nil {
		monErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) monCreateConfig(w http.ResponseWriter, r *http.Request) {
	if !s.monReady(w) {
		return
	}
	var in monitoring.ConfigInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	if err := in.Normalize(); err != nil {
		monErr(w, err)
		return
	}
	uid := claims(r).UID
	id, err := s.Monitoring.Store().CreateConfig(r.Context(), in, &uid)
	if err != nil {
		monErr(w, err)
		return
	}
	s.audit(r, "создана конфигурация мониторинга", "id", id, "test", in.TestCode)
	s.qcInitialLoad(uid, in.TestCode)
	c, err := s.Monitoring.Store().GetConfig(r.Context(), id)
	if err != nil {
		monErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) monUpdateConfig(w http.ResponseWriter, r *http.Request) {
	id, ok := intParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	if !s.monReady(w) {
		return
	}
	var in monitoring.ConfigInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	if err := in.Normalize(); err != nil {
		monErr(w, err)
		return
	}
	old, err := s.Monitoring.Store().GetConfig(r.Context(), id)
	if err != nil {
		monErr(w, err)
		return
	}
	if err := s.Monitoring.Store().UpdateConfig(r.Context(), id, in); err != nil {
		monErr(w, err)
		return
	}
	s.audit(r, "изменена конфигурация мониторинга", "id", id, "test", in.TestCode)
	// новый тест или новые алиасы контроля — догружаем контроль за последние дни
	newAlias := false
	for _, a := range in.QCAliases {
		found := false
		for _, o := range old.QCAliases {
			found = found || strings.EqualFold(a, o)
		}
		newAlias = newAlias || !found
	}
	if newAlias || !strings.EqualFold(old.TestCode, in.TestCode) {
		s.qcInitialLoad(claims(r).UID, in.TestCode)
	}
	c, err := s.Monitoring.Store().GetConfig(r.Context(), id)
	if err != nil {
		monErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) monDeleteConfig(w http.ResponseWriter, r *http.Request) {
	id, ok := intParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	if !s.monReady(w) {
		return
	}
	if err := s.Monitoring.Store().DeleteConfig(r.Context(), id); err != nil {
		monErr(w, err)
		return
	}
	s.audit(r, "удалена конфигурация мониторинга", "id", id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// monRun — ручной сбор: {"date":"YYYY-MM-DD"} — синхронно за одни сутки;
// {"from":"…","to":"…"} — за период (до 92 суток) в фоне, ответ 202.
func (s *Server) monRun(w http.ResponseWriter, r *http.Request) {
	id, ok := intParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	if !s.monReady(w) {
		return
	}
	var in struct {
		Date string `json:"date"`
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	loc := s.Monitoring.Location()
	cfg, err := s.Monitoring.Store().GetConfig(r.Context(), id)
	if err != nil {
		monErr(w, err)
		return
	}
	uid := claims(r).UID
	ctx := applog.WithUser(r.Context(), &uid)
	if in.From != "" || in.To != "" {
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
		s.audit(r, "запущен сбор мониторинга за период", "id", id, "from", in.From, "to", in.To)
		go func() {
			bg := applog.WithUser(context.Background(), &uid)
			n, err := s.Monitoring.CollectRange(bg, *cfg, from, to)
			if err != nil {
				applog.Error(monitoring.Module, "ошибка сбора мониторинга за период", "config", id, "collected", n, "error", err.Error())
				return
			}
			applog.Info(monitoring.Module, "сбор мониторинга за период завершён", "config", id, "days", n)
		}()
		writeJSON(w, http.StatusAccepted, map[string]any{"status": "started", "days": days})
		return
	}
	day := s.Monitoring.Yesterday()
	if in.Date != "" {
		if day, err = parseDay(in.Date, loc); err != nil {
			writeErr(w, http.StatusBadRequest, "bad_date")
			return
		}
	}
	if err := s.Monitoring.CollectForDate(ctx, *cfg, day); err != nil {
		if err.Error() == "lis_url_not_set" {
			monErr(w, err)
			return
		}
		lisErr(w, err) // прочие ошибки сбора — обращение к ЛИС
		return
	}
	s.audit(r, "выполнен сбор мониторинга", "id", id, "date", day.Format("2006-01-02"))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "date": day.Format("2006-01-02")})
}

func (s *Server) monBaseline(w http.ResponseWriter, r *http.Request) {
	id, ok := intParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	if !s.monReady(w) {
		return
	}
	var in struct {
		From string `json:"from"`
		To   string `json:"to"`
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
	uid := claims(r).UID
	c, err := s.Monitoring.RecalcBaseline(applog.WithUser(r.Context(), &uid), id, from, to)
	if err != nil {
		code := err.Error()
		switch {
		case errors.Is(err, monitoring.ErrNotFound), code == "bad_period", code == "period_too_long",
			code == "baseline_insufficient_data", code == "baseline_zero_sigma", code == "lis_url_not_set":
			monErr(w, err)
		default:
			if _, e := s.Monitoring.Store().GetConfig(r.Context(), id); e != nil {
				monErr(w, err)
				return
			}
			lisErr(w, err)
		}
		return
	}
	s.audit(r, "пересчитана базовая линия мониторинга", "id", id, "from", in.From, "to", in.To, "saved", c.Saved)
	writeJSON(w, http.StatusOK, c)
}

// equipmentQuery разбирает фильтр equipmentId: пусто — все строки, 0 — сводная по приборам, > 0 — прибор.
func equipmentQuery(v string) (*int64, bool) {
	if v == "" {
		return nil, true
	}
	e, err := strconv.ParseInt(v, 10, 64)
	if err != nil || e < 0 {
		return nil, false
	}
	return &e, true
}

// monSeries — серии конфигурации (пол × возрастная группа × прибор) с базовыми линиями.
func (s *Server) monSeries(w http.ResponseWriter, r *http.Request) {
	id, ok := intParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	if !s.monReady(w) {
		return
	}
	if _, err := s.Monitoring.Store().GetConfig(r.Context(), id); err != nil {
		monErr(w, err)
		return
	}
	list, err := s.Monitoring.Store().ListSeries(r.Context(), id)
	if err != nil {
		monErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// monBaselines — базовые линии серий конфигурации.
func (s *Server) monBaselines(w http.ResponseWriter, r *http.Request) {
	id, ok := intParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	if !s.monReady(w) {
		return
	}
	if _, err := s.Monitoring.Store().GetConfig(r.Context(), id); err != nil {
		monErr(w, err)
		return
	}
	list, err := s.Monitoring.Store().Baselines(r.Context(), id)
	if err != nil {
		monErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// ---------- статистика и тревоги ----------

func (s *Server) monStats(w http.ResponseWriter, r *http.Request) {
	if !s.monReady(w) {
		return
	}
	q := r.URL.Query()
	cid, err := strconv.Atoi(q.Get("configId"))
	if err != nil || cid <= 0 {
		writeErr(w, http.StatusBadRequest, "config_id_required")
		return
	}
	f := monitoring.StatFilter{ConfigID: cid, From: q.Get("from"), To: q.Get("to"), Sex: q.Get("sex")}
	if !validDateQuery(f.From) || !validDateQuery(f.To) {
		writeErr(w, http.StatusBadRequest, "bad_date")
		return
	}
	switch a := q.Get("ageRangeId"); a {
	case "":
	case "all", "0":
		z := int64(0)
		f.AgeRangeID = &z
	default:
		v, err := strconv.ParseInt(a, 10, 64)
		if err != nil || v <= 0 {
			writeErr(w, http.StatusBadRequest, "bad_age_range")
			return
		}
		f.AgeRangeID = &v
	}
	eq, ok := equipmentQuery(q.Get("equipmentId"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_equipment")
		return
	}
	f.EquipmentID = eq
	list, err := s.Monitoring.Store().ListStats(r.Context(), f)
	if err != nil {
		monErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) monAlerts(w http.ResponseWriter, r *http.Request) {
	if !s.monReady(w) {
		return
	}
	q := r.URL.Query()
	f := monitoring.AlertFilter{From: q.Get("from"), To: q.Get("to")}
	if !validDateQuery(f.From) || !validDateQuery(f.To) {
		writeErr(w, http.StatusBadRequest, "bad_date")
		return
	}
	if v := q.Get("configId"); v != "" {
		cid, err := strconv.Atoi(v)
		if err != nil || cid <= 0 {
			writeErr(w, http.StatusBadRequest, "bad_id")
			return
		}
		f.ConfigID = cid
	}
	if v := q.Get("ack"); v != "" {
		b := v == "true" || v == "1"
		f.Ack = &b
	}
	sev, err := monitoring.ParseSeverities(q.Get("severity"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_severity")
		return
	}
	// Уровень может быть повышен отбраковкой контроля (warning → critical), поэтому при фильтре «критические»
	// выбираются и предупреждения, а точный фильтр применяется после сопоставления с контролем.
	f.Severities = sev
	if containsSev(sev, monitoring.SeverityCritical) && !containsSev(sev, monitoring.SeverityWarning) {
		f.Severities = append(append([]string{}, sev...), monitoring.SeverityWarning)
	}
	eq, ok := equipmentQuery(q.Get("equipmentId"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_equipment")
		return
	}
	f.EquipmentID = eq
	list, err := s.Monitoring.Store().ListAlerts(r.Context(), f)
	if err != nil {
		monErr(w, err)
		return
	}
	s.applyQCToAlerts(r.Context(), list)
	if len(sev) > 0 {
		kept := list[:0]
		for _, a := range list {
			if containsSev(sev, a.Severity) {
				kept = append(kept, a)
			}
		}
		list = kept
	}
	writeJSON(w, http.StatusOK, list)
}

func containsSev(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// applyQCToAlerts сопоставляет тревоги приборных серий с контролем качества того же прибора в тот же день
// (Этап 13.3). Ошибка чтения контроля не мешает выдаче тревог — пишется в журнал.
func (s *Server) applyQCToAlerts(ctx context.Context, alerts []monitoring.Alert) {
	if len(alerts) == 0 {
		return
	}
	cfgs, err := s.Monitoring.Store().ListConfigs(ctx, false)
	if err != nil {
		applog.Warn(monitoring.Module, "контроль качества не сопоставлен с тревогами", "error", err.Error())
		return
	}
	code := map[int]string{}
	for _, c := range cfgs {
		code[c.ID] = strings.TrimSpace(c.TestCode)
	}
	// период — от самой ранней до самой поздней тревоги по каждому тесту
	span := map[string][2]string{}
	for _, a := range alerts {
		if a.EquipmentID == nil || code[a.ConfigID] == "" {
			continue
		}
		k := strings.ToLower(code[a.ConfigID])
		p, ok := span[k]
		if !ok {
			p = [2]string{a.StatDate, a.StatDate}
		}
		if a.StatDate < p[0] {
			p[0] = a.StatDate
		}
		if a.StatDate > p[1] {
			p[1] = a.StatDate
		}
		span[k] = p
	}
	if len(span) == 0 {
		return
	}
	rules, err := s.qcRules(ctx)
	if err != nil {
		applog.Warn(monitoring.Module, "контроль качества не сопоставлен с тревогами", "error", err.Error())
		return
	}
	links := map[string]*monitoring.QCLink{}
	for k, p := range span {
		l, err := s.Monitoring.QCLinkFor(ctx, k, p[0], p[1], rules)
		if err != nil {
			applog.Warn(monitoring.Module, "контроль качества не сопоставлен с тревогами", "test", k, "error", err.Error())
			continue
		}
		links[k] = l
	}
	monitoring.ApplyQCToAlerts(alerts, func(cfgID int) *monitoring.QCLink { return links[strings.ToLower(code[cfgID])] })
	monitoring.SortAlerts(alerts)
}

func (s *Server) monAck(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	if !s.monReady(w) {
		return
	}
	if err := s.Monitoring.Store().AckAlert(r.Context(), id, claims(r).UID); err != nil {
		monErr(w, err)
		return
	}
	s.audit(r, "подтверждена тревога мониторинга", "id", id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------- события ----------

func (s *Server) monEvents(w http.ResponseWriter, r *http.Request) {
	if !s.monReady(w) {
		return
	}
	q := r.URL.Query()
	f := monitoring.EventFilter{From: q.Get("from"), To: q.Get("to"), TestCode: strings.TrimSpace(q.Get("testCode"))}
	if !validDateQuery(f.From) || !validDateQuery(f.To) {
		writeErr(w, http.StatusBadRequest, "bad_date")
		return
	}
	if v := q.Get("configId"); v != "" {
		cid, err := strconv.Atoi(v)
		if err != nil || cid <= 0 {
			writeErr(w, http.StatusBadRequest, "bad_id")
			return
		}
		f.ConfigID = cid
	}
	if v := q.Get("equipmentId"); v != "" {
		e, err := strconv.ParseInt(v, 10, 64)
		if err != nil || e <= 0 {
			writeErr(w, http.StatusBadRequest, "bad_equipment")
			return
		}
		f.EquipmentID = &e
	}
	list, err := s.Monitoring.Store().ListEvents(r.Context(), f)
	if err != nil {
		monErr(w, err)
		return
	}
	// Синтетические события контроля качества (Этап 13.3): дни с отбраковкой и смены серии контрольного материала.
	// qc=0 — только события БД.
	if q.Get("qc") != "0" {
		list = monitoring.MergeEvents(list, s.qcEvents(r.Context(), f))
	}
	writeJSON(w, http.StatusOK, list)
}

// qcEvents — события контроля для фильтра событий (тест конфигурации или код теста; прибор — из конфигурации
// или фильтра). Ошибка чтения контроля не мешает выдаче событий БД.
func (s *Server) qcEvents(ctx context.Context, f monitoring.EventFilter) []monitoring.Event {
	code, eq := f.TestCode, f.EquipmentID
	if f.ConfigID > 0 {
		cfg, err := s.Monitoring.Store().GetConfig(ctx, f.ConfigID)
		if err != nil {
			return nil
		}
		code, eq = cfg.TestCode, cfg.EquipmentID
	}
	if strings.TrimSpace(code) == "" {
		return nil
	}
	rules, err := s.qcRules(ctx)
	if err != nil {
		return nil
	}
	l, err := s.Monitoring.QCLinkFor(ctx, code, f.From, f.To, rules)
	if err != nil {
		applog.Warn(monitoring.Module, "не удалось получить события контроля качества", "test", code, "error", err.Error())
		return nil
	}
	return monitoring.QCEvents(l, code, eq)
}

// createEvent проверяет и сохраняет событие; при configId проверяет существование конфигурации.
func (s *Server) createEvent(ctx context.Context, in monitoring.EventInput, by *int64) (int64, bool, error) {
	if err := in.Normalize(s.Monitoring.Location()); err != nil {
		return 0, false, err
	}
	if in.ConfigID != nil {
		if _, err := s.Monitoring.Store().GetConfig(ctx, *in.ConfigID); err != nil {
			return 0, false, err
		}
	}
	return s.Monitoring.Store().CreateEvent(ctx, in, by)
}

func (s *Server) monCreateEvent(w http.ResponseWriter, r *http.Request) {
	if !s.monReady(w) {
		return
	}
	var in monitoring.EventInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	in.Source, in.ExternalSystem, in.ExternalID = "manual", "", ""
	uid := claims(r).UID
	id, _, err := s.createEvent(r.Context(), in, &uid)
	if err != nil {
		monErr(w, err)
		return
	}
	s.audit(r, "добавлено событие мониторинга", "id", id, "type", in.EventType, "test", in.TestCode)
	e, err := s.Monitoring.Store().GetEvent(r.Context(), id)
	if err != nil {
		monErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, e)
}

// monUpdateEvent — PUT /api/monitoring/events/{id}: правка ручного события реестра (админ или автор).
func (s *Server) monUpdateEvent(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	if !s.monReady(w) {
		return
	}
	e, err := s.Monitoring.Store().GetEvent(r.Context(), id)
	if err != nil {
		monErr(w, err)
		return
	}
	c := claims(r)
	if c.Role != "admin" && (e.CreatedBy == nil || *e.CreatedBy != c.UID) {
		writeErr(w, http.StatusForbidden, "forbidden")
		return
	}
	if e.Source != "manual" {
		writeErr(w, http.StatusConflict, "event_not_manual")
		return
	}
	var in monitoring.EventInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	in.Source, in.ExternalSystem, in.ExternalID = "manual", "", ""
	if err := in.Normalize(s.Monitoring.Location()); err != nil {
		monErr(w, err)
		return
	}
	if in.ConfigID != nil {
		if _, err := s.Monitoring.Store().GetConfig(r.Context(), *in.ConfigID); err != nil {
			monErr(w, err)
			return
		}
	}
	if err := s.Monitoring.Store().UpdateEvent(r.Context(), id, in); err != nil {
		monErr(w, err)
		return
	}
	s.audit(r, "изменено событие мониторинга", "id", id, "type", in.EventType)
	upd, err := s.Monitoring.Store().GetEvent(r.Context(), id)
	if err != nil {
		monErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, upd)
}

func (s *Server) monDeleteEvent(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	if !s.monReady(w) {
		return
	}
	e, err := s.Monitoring.Store().GetEvent(r.Context(), id)
	if err != nil {
		monErr(w, err)
		return
	}
	c := claims(r)
	if c.Role != "admin" && (e.CreatedBy == nil || *e.CreatedBy != c.UID) {
		writeErr(w, http.StatusForbidden, "forbidden")
		return
	}
	if err := s.Monitoring.Store().DeleteEvent(r.Context(), id); err != nil {
		monErr(w, err)
		return
	}
	s.audit(r, "удалено событие мониторинга", "id", id, "type", e.EventType)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------- приём событий из внешних систем ----------

// MaxExternalEvents — максимум событий в одном запросе внешней системы.
const MaxExternalEvents = 500

func (s *Server) monEventsToken(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.Settings.All(r.Context())
	if err != nil {
		dbErr(w, err)
		return
	}
	s.audit(r, "просмотрен токен приёма событий мониторинга")
	writeJSON(w, http.StatusOK, map[string]any{"token": cfg["monitoring_events_token"], "enabled": cfg["monitoring_events_token"] != ""})
}

// monRotateEventsToken выпускает новый токен; {"disable":true} — выключает приём (очищает токен).
func (s *Server) monRotateEventsToken(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Disable bool `json:"disable"`
	}
	_ = readJSON(r, &in)
	tok := ""
	if !in.Disable {
		t, err := generateLogExportToken()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "internal_error")
			return
		}
		tok = t
	}
	if err := s.Settings.Update(r.Context(), map[string]string{"monitoring_events_token": tok}); err != nil {
		dbErr(w, err)
		return
	}
	s.audit(r, "изменён токен приёма событий мониторинга", "disabled", in.Disable)
	writeJSON(w, http.StatusOK, map[string]any{"token": tok, "enabled": tok != ""})
}

func extractEventsToken(r *http.Request) string {
	if h := strings.TrimSpace(r.Header.Get("Authorization")); len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return strings.TrimSpace(r.Header.Get("X-Events-Token"))
}

// externalEvents — POST /api/v1/monitoring/events: приём событий (калибровка, новый лот, постановка
// контроля…) из внешних систем по ID анализатора (equipmentId ЛИС) и коду теста. Авторизация —
// токен приёма событий (Authorization: Bearer … или X-Events-Token). Тело — объект или массив объектов.
// Повтор с тем же externalSystem+externalId обновляет событие, а не создаёт дубль.
func (s *Server) externalEvents(w http.ResponseWriter, r *http.Request) {
	if !s.monReady(w) {
		return
	}
	cfg, err := s.Settings.All(r.Context())
	if err != nil {
		dbErr(w, err)
		return
	}
	expected, got := cfg["monitoring_events_token"], extractEventsToken(r)
	switch {
	case expected == "":
		writeErr(w, http.StatusForbidden, "events_api_disabled")
		return
	case got == "":
		writeErr(w, http.StatusUnauthorized, "events_token_required")
		return
	case subtle.ConstantTimeCompare([]byte(expected), []byte(got)) != 1:
		applog.Warn(monitoring.Module, "приём событий: неверный токен", "ip", clientIP(r))
		writeErr(w, http.StatusUnauthorized, "events_token_invalid")
		return
	}
	var raw json.RawMessage
	if err := readJSON(r, &raw); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	var list []monitoring.EventInput
	if t := strings.TrimSpace(string(raw)); strings.HasPrefix(t, "[") {
		if err := json.Unmarshal(raw, &list); err != nil {
			writeErr(w, http.StatusBadRequest, "bad_json")
			return
		}
	} else {
		var one monitoring.EventInput
		if err := json.Unmarshal(raw, &one); err != nil {
			writeErr(w, http.StatusBadRequest, "bad_json")
			return
		}
		list = append(list, one)
	}
	if len(list) == 0 {
		writeErr(w, http.StatusBadRequest, "empty")
		return
	}
	if len(list) > MaxExternalEvents {
		writeErr(w, http.StatusRequestEntityTooLarge, "too_many_events")
		return
	}
	type result struct {
		Index   int    `json:"index"`
		ID      int64  `json:"id,omitempty"`
		Created bool   `json:"created"`
		Error   string `json:"error,omitempty"`
	}
	res := make([]result, 0, len(list))
	okN, failN := 0, 0
	for i, in := range list {
		in.Source = "external"
		if in.EquipmentID == nil && in.ConfigID == nil {
			res = append(res, result{Index: i, Error: "equipment_id_required"})
			failN++
			continue
		}
		id, created, err := s.createEvent(r.Context(), in, nil)
		if err != nil {
			code := err.Error()
			if errors.Is(err, monitoring.ErrNotFound) {
				code = "config_not_found"
			} else if !strings.HasPrefix(code, "bad_") && code != "test_code_required" && code != "too_long" {
				noteErr(w, "monitoring", err)
				code = "internal_error"
			}
			res = append(res, result{Index: i, Error: code})
			failN++
			continue
		}
		res = append(res, result{Index: i, ID: id, Created: created})
		okN++
	}
	applog.Info(monitoring.Module, "приняты события из внешней системы", "ip", clientIP(r), "accepted", okN, "rejected", failN)
	code := http.StatusOK
	if okN == 0 {
		code = http.StatusBadRequest
	}
	writeJSON(w, code, map[string]any{"accepted": okN, "rejected": failN, "results": res})
}
