package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/monitoring"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/settings"
)

// dashboardDays — допустимая глубина ленты событий дашборда (дни). Дашборд показывает актуальное состояние;
// более глубокая история — в разделах «Контроль качества», «Мониторинг» и отчётах.
var dashboardDays = map[int]bool{1: true, 7: true, 14: true, 30: true}

// dashboard — GET /api/dashboard?days=7: светофор по актуальному состоянию контроля, отбраковки, смены лотов,
// результаты без подтверждения контролем, тревоги PBRTQC.
func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	p, ok := s.dashboardParams(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	now, days := p.Now, p.Days
	d, err := s.Monitoring.Dashboard(ctx, p)
	if err != nil {
		monErr(w, err)
		return
	}
	// Непризнанные тревоги PBRTQC за период (уровень с учётом отбраковки контроля в тот же день).
	loc := s.Monitoring.Location()
	ack := false
	alerts, err := s.Monitoring.Store().ListAlerts(ctx, monitoring.AlertFilter{
		From: now.In(loc).AddDate(0, 0, -days).Format("2006-01-02"), Ack: &ack,
		Severities: []string{monitoring.SeverityCritical, monitoring.SeverityWarning}})
	if err != nil {
		monErr(w, err)
		return
	}
	s.applyQCToAlerts(ctx, alerts)
	sum := map[string]int{}
	top := []monitoring.Alert{}
	for _, a := range alerts {
		sum[a.Severity]++
	}
	monitoring.SortAlerts(alerts)
	for _, a := range alerts {
		if len(top) >= 20 {
			break
		}
		top = append(top, a)
	}
	writeJSON(w, http.StatusOK, map[string]any{"dashboard": d, "alerts": map[string]any{"counts": sum, "items": top}})
}

// dashboardParams разбирает ?days= и собирает параметры дашборда (порог разрыва контроля, правила, смены лотов).
// При ошибке ответ уже записан и ok=false.
func (s *Server) dashboardParams(w http.ResponseWriter, r *http.Request) (monitoring.DashboardParams, bool) {
	var p monitoring.DashboardParams
	if !s.monReady(w) {
		return p, false
	}
	days := 7
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || !dashboardDays[n] {
			writeErr(w, http.StatusBadRequest, "bad_days")
			return p, false
		}
		days = n
	}
	ctx := r.Context()
	cfg, err := s.Settings.All(ctx)
	if err != nil {
		dbErr(w, err)
		return p, false
	}
	rules, err := s.qcRules(ctx)
	if err != nil {
		dbErr(w, err)
		return p, false
	}
	now := time.Now()
	gap := settings.Int(cfg, "qc_max_gap_hours", 24)
	if gap < 1 {
		gap = 24
	}
	lookback := monitoring.QCStateLookbackDays
	if days > lookback {
		lookback = days
	}
	opens, err := s.rg().Openings(ctx, now.AddDate(0, 0, -lookback))
	if err != nil {
		dbErr(w, err)
		return p, false
	}
	changes := []monitoring.LotChange{}
	for _, o := range opens {
		if !o.LotChanged {
			continue
		}
		c := monitoring.LotChange{ID: o.ID, EquipmentID: o.EquipmentID, EquipmentName: o.EquipmentName,
			ReagentName: o.ReagentName, LotNo: o.LotNo, OpenedAt: o.OpenedAt}
		if o.TestCode != nil {
			c.TestCode = *o.TestCode
		}
		if o.PrevLotNo != nil {
			c.PrevLotNo = *o.PrevLotNo
		}
		changes = append(changes, c)
	}
	return monitoring.DashboardParams{Now: now, Days: days, MaxGap: time.Duration(gap) * time.Hour, Rules: rules, LotChanges: changes}, true
}

// unconfirmedReasons — допустимые значения фильтра reason.
var unconfirmedReasons = map[string]bool{monitoring.ReasonNoQCGap: true, monitoring.ReasonQCRejected: true, monitoring.ReasonLotNoQC: true}

// dashboardUnconfirmed — GET /api/dashboard/unconfirmed?days=&test=|config=&eq=&reason=&page=&page_size=:
// построчно результаты пациентов, не подтверждённые контролем (по убыванию времени выполнения).
func (s *Server) dashboardUnconfirmed(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := monitoring.UnconfirmedFilter{TestCode: strings.TrimSpace(q.Get("test")), Reason: q.Get("reason"), Page: 1, PageSize: 100}
	intParam := func(name string, min int, dst *int) bool {
		v := q.Get(name)
		if v == "" {
			return true
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < min {
			writeErr(w, http.StatusBadRequest, "bad_"+name)
			return false
		}
		*dst = n
		return true
	}
	if !intParam("config", 1, &f.ConfigID) || !intParam("page", 1, &f.Page) || !intParam("page_size", 1, &f.PageSize) {
		return
	}
	if f.PageSize > monitoring.MaxUnconfirmedPageSize {
		writeErr(w, http.StatusBadRequest, "bad_page_size")
		return
	}
	if v := q.Get("eq"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			writeErr(w, http.StatusBadRequest, "bad_eq")
			return
		}
		f.EquipmentID = n
	}
	if f.Reason != "" && !unconfirmedReasons[f.Reason] {
		writeErr(w, http.StatusBadRequest, "bad_reason")
		return
	}
	p, ok := s.dashboardParams(w, r)
	if !ok {
		return
	}
	pg, err := s.Monitoring.Unconfirmed(r.Context(), p, f)
	if err != nil {
		monErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pg)
}
