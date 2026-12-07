package httpapi

import (
	"net/http"
	"strconv"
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
	if !s.monReady(w) {
		return
	}
	days := 7
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || !dashboardDays[n] {
			writeErr(w, http.StatusBadRequest, "bad_days")
			return
		}
		days = n
	}
	ctx := r.Context()
	cfg, err := s.Settings.All(ctx)
	if err != nil {
		dbErr(w, err)
		return
	}
	rules, err := s.qcRules(ctx)
	if err != nil {
		dbErr(w, err)
		return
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
		return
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
	d, err := s.Monitoring.Dashboard(ctx, monitoring.DashboardParams{Now: now, Days: days,
		MaxGap: time.Duration(gap) * time.Hour, Rules: rules, LotChanges: changes})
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
