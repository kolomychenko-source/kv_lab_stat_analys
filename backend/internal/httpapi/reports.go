package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/report"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/scheduler"
)

// runAsync выполняет отчёт в фоне (запросы в ЛИС могут идти долго) и фиксирует
// событие в статистике запросов (kind = report_build | report_rerun).
func (s *Server) runAsync(id int64, kind string, uid *int64) {
	go func() {
		ctx, cancel := context.WithTimeout(applog.WithUser(context.Background(), uid), 30*time.Minute)
		defer cancel()
		start := time.Now()
		res, err := s.Reports.Run(ctx, id)
		ev := applog.QueryEvent{UserID: uid, Kind: kind, TestCode: res.TestCode, Params: map[string]any{"reportId": id},
			Duration: time.Since(start), Rows: res.Rows, Success: err == nil && res.Status != "error", Error: res.Error}
		if err != nil {
			ev.Error = err.Error()
			applog.Error("report", "ошибка выполнения отчёта", "report", id, "err", err)
		}
		applog.RecordQuery(ev)
	}()
}

func (s *Server) listReports(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := report.ListFilter{TestCode: strings.TrimSpace(q.Get("test_code")), Status: q.Get("status")}
	if v := q.Get("sex"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			f.Sex = &n
		}
	}
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	f.Offset, _ = strconv.Atoi(q.Get("offset"))
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 50
	}
	items, total, err := s.Reports.List(r.Context(), f)
	if err != nil {
		dbErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (s *Server) createReport(w http.ResponseWriter, r *http.Request) {
	var req report.CreateRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	// Параметры анализа можно передать и в query (outlier_method, outlier_k, min_daily_n).
	q := r.URL.Query()
	if v := q.Get("outlier_method"); v != "" {
		req.OutlierMethod = v
	}
	if v := q.Get("outlier_k"); v != "" {
		k, err := strconv.ParseFloat(v, 64)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "bad_outlier_k")
			return
		}
		req.OutlierK = k
	}
	if v := q.Get("min_daily_n"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "bad_min_daily_n")
			return
		}
		req.MinDailyN = n
	}
	uid := claims(r).UID
	req.CreatedBy = &uid
	req.Source = "manual"
	id, err := s.Reports.Create(r.Context(), req)
	if err != nil {
		switch err.Error() {
		case "bad_date_from", "bad_date_to", "bad_period", "bad_sex", "no_age_ranges", "bad_outlier_k", "bad_min_daily_n", "bad_equipment":
			writeErr(w, http.StatusBadRequest, err.Error())
		case "test_not_found":
			writeErr(w, http.StatusNotFound, "test_not_found")
		default:
			dbErr(w, err)
		}
		return
	}
	s.runAsync(id, "report_build", &uid)
	writeJSON(w, http.StatusAccepted, map[string]int64{"id": id})
}

func (s *Server) getReport(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	rep, err := s.Reports.Get(r.Context(), id, true)
	if err != nil {
		dbErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) getReportItem(w http.ResponseWriter, r *http.Request) {
	id, ok1 := idParam(r, "id")
	itemID, ok2 := idParam(r, "itemId")
	if !ok1 || !ok2 {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	it, err := s.Reports.ItemWithObservations(r.Context(), id, itemID)
	if err != nil {
		dbErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, it)
}

func (s *Server) rerunReport(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	rep, err := s.Reports.Get(r.Context(), id, false)
	if err != nil {
		dbErr(w, err)
		return
	}
	if rep.Status == "running" {
		writeErr(w, http.StatusConflict, "report_running")
		return
	}
	s.runAsync(id, "report_rerun", uidPtr(r))
	writeJSON(w, http.StatusAccepted, map[string]int64{"id": id})
}

func (s *Server) deleteReport(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	if err := s.Reports.Delete(r.Context(), id); err != nil {
		dbErr(w, err)
		return
	}
	s.audit(r, "отчёт удалён", "report", id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) compareReports(w http.ResponseWriter, r *http.Request) {
	a, errA := strconv.ParseInt(r.URL.Query().Get("a"), 10, 64)
	b, errB := strconv.ParseInt(r.URL.Query().Get("b"), 10, 64)
	if errA != nil || errB != nil || a <= 0 || b <= 0 {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	start := time.Now()
	res, err := s.Reports.Compare(r.Context(), a, b)
	ev := applog.QueryEvent{UserID: uidPtr(r), Kind: "compare", Params: map[string]any{"a": a, "b": b}, Duration: time.Since(start), Success: err == nil}
	if err != nil {
		ev.Error = err.Error()
		applog.RecordQuery(ev)
		dbErr(w, err)
		return
	}
	ev.TestCode, ev.Rows = res.B.TestCode, res.Overall.NA+res.Overall.NB
	applog.RecordQuery(ev)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) trend(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	code := strings.TrimSpace(q.Get("test_code"))
	if code == "" {
		writeErr(w, http.StatusBadRequest, "test_code_required")
		return
	}
	sex, _ := strconv.Atoi(q.Get("sex"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 26
	}
	opts := report.AnalysisOptions{OutlierMethod: q.Get("outlier_method")}
	if v := q.Get("outlier_k"); v != "" {
		k, err := strconv.ParseFloat(v, 64)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "bad_outlier_k")
			return
		}
		opts.OutlierK = k
	}
	if v := q.Get("min_daily_n"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "bad_min_daily_n")
			return
		}
		opts.MinDailyN = n
	}
	start := time.Now()
	ageCode := strings.TrimSpace(q.Get("age_range_code"))
	res, err := s.Reports.Trend(r.Context(), code, sex, ageCode, limit, opts)
	ev := applog.QueryEvent{UserID: uidPtr(r), Kind: "trend", TestCode: code, Duration: time.Since(start), Success: err == nil,
		Params: map[string]any{"sex": sex, "ageRangeCode": ageCode, "limit": limit, "outlierMethod": opts.OutlierMethod, "minDailyN": opts.MinDailyN}}
	if err != nil {
		ev.Error = err.Error()
	} else {
		ev.Rows = len(res.Points)
	}
	applog.RecordQuery(ev)
	if err != nil {
		if msg := err.Error(); msg == "bad_outlier_k" || msg == "bad_min_daily_n" {
			writeErr(w, http.StatusBadRequest, msg)
			return
		}
		dbErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// ---------- расписания ----------

func (s *Server) listSchedules(w http.ResponseWriter, r *http.Request) {
	list, err := s.Schedules.List(r.Context())
	if err != nil {
		dbErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func scheduleErr(w http.ResponseWriter, err error) {
	switch msg := err.Error(); {
	case msg == "name_required" || msg == "bad_sex" || msg == "bad_period_type":
		writeErr(w, http.StatusBadRequest, msg)
	case strings.Contains(msg, "expected") || strings.Contains(msg, "cron") || strings.Contains(msg, "syntax") || strings.Contains(msg, "failed to parse"):
		writeErr(w, http.StatusBadRequest, "bad_cron")
	default:
		dbErr(w, err)
	}
}

func (s *Server) createSchedule(w http.ResponseWriter, r *http.Request) {
	in := scheduler.Input{IsActive: true}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	uid := claims(r).UID
	id, err := s.Schedules.Create(r.Context(), in, &uid)
	if err != nil {
		scheduleErr(w, err)
		return
	}
	s.audit(r, "расписание создано", "schedule", id, "name", in.Name)
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (s *Server) updateSchedule(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	var in scheduler.Input
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	if err := s.Schedules.Update(r.Context(), id, in); err != nil {
		scheduleErr(w, err)
		return
	}
	s.audit(r, "расписание изменено", "schedule", id, "name", in.Name, "active", in.IsActive)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) deleteSchedule(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	if err := s.Schedules.Delete(r.Context(), id); err != nil {
		dbErr(w, err)
		return
	}
	s.audit(r, "расписание удалено", "schedule", id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) runSchedule(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	rid, err := s.Schedules.RunNow(r.Context(), id)
	if err != nil {
		if errors.Is(err, report.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "not_found")
			return
		}
		scheduleErr(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]int64{"reportId": rid})
}
