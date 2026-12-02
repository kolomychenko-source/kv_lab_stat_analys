package monitoring

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"time"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/lis"
)

// prevLimit — сколько предыдущих точек серии читается (для EWMA/CUSUM и тренда с учётом пропусков low_n).
const prevLimit = 60

var isoDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

type obs struct {
	date  string
	age   int
	value float64
}

func sexParam(sex string) int {
	switch sex {
	case SexMale:
		return 1
	case SexFemale:
		return 2
	}
	return 0
}

// fetch запрашивает результаты ЛИС за период (все возрасты 0–150, пол и прибор из конфигурации).
// Значения без числа пропускаются; дата берётся из requestDate (первые 10 символов).
func (s *Service) fetch(ctx context.Context, cfg Config, from, to time.Time) ([]obs, error) {
	cli, err := s.lisClient(ctx)
	if err != nil {
		return nil, err
	}
	q := lis.Query{TestCode: cfg.TestCode, Sex: sexParam(cfg.Sex), AgeFrom: 0, AgeTo: 150, DateFrom: from, DateTo: to}
	if cfg.EquipmentID != nil {
		q.Equipment = &lis.EquipmentRef{ID: *cfg.EquipmentID}
	}
	start := time.Now()
	resp, err := cli.GetTestStatsBySexAge(ctx, q)
	ev := applog.QueryEvent{UserID: applog.UserFrom(ctx), Kind: "monitoring", TestCode: cfg.TestCode, Duration: time.Since(start),
		Success: err == nil, Params: map[string]any{"configId": cfg.ID, "sex": cfg.Sex,
			"dateFrom": from.Format("2006-01-02"), "dateTo": to.Format("2006-01-02")}}
	if cfg.EquipmentID != nil {
		ev.Params["equipmentId"] = *cfg.EquipmentID
	}
	if err != nil {
		ev.Error = err.Error()
		applog.RecordQuery(ev)
		return nil, err
	}
	fallback := from.Format("2006-01-02")
	lo, hi := from.Format("2006-01-02"), to.Format("2006-01-02")
	out := make([]obs, 0, len(resp.Values))
	for _, v := range resp.Values {
		if v.Value == nil || math.IsNaN(*v.Value) || math.IsInf(*v.Value, 0) {
			continue
		}
		d := v.RequestDate
		if len(d) > 10 {
			d = d[:10]
		}
		if !isoDate.MatchString(d) {
			// Неизвестный формат даты: при сборе за одни сутки относим к ним, иначе пропускаем.
			if lo != hi {
				continue
			}
			d = fallback
		}
		if d < lo || d > hi {
			continue
		}
		out = append(out, obs{date: d, age: v.Age, value: *v.Value})
	}
	ev.Rows = len(out)
	applog.RecordQuery(ev)
	return out, nil
}

// CollectForDate собирает статистику за одну дату по одной конфигурации:
//  1. получает данные из ЛИС за дату (один запрос на все возрасты);
//  2. группирует: по каждой возрастной группе (age_range_ids конфигурации или все активные группы
//     справочника) и агрегированная строка (age_range_id = NULL) по всем выбранным группам;
//  3. считает описательную статистику (ComputeDescriptive);
//  4. загружает предыдущие точки серии из БД;
//  5. обновляет EWMA и CUSUM по суточной медиане (CUSUM — только при заданной базовой линии);
//  6. проверяет тревоги (DetectAlerts) и сохраняет их;
//  7. сохраняет точку в monitoring_daily_stats (повторный сбор перезаписывает).
func (s *Service) CollectForDate(ctx context.Context, cfg Config, date time.Time) error {
	day := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, s.loc)
	vals, err := s.fetch(ctx, cfg, day, day)
	if err != nil {
		return err
	}
	ranges, err := s.store.AgeRanges(ctx, cfg.AgeRangeIDs)
	if err != nil {
		return err
	}
	ds := day.Format("2006-01-02")
	var all []float64
	byRange := make([][]float64, len(ranges))
	for _, v := range vals {
		matched := false
		for i, r := range ranges {
			if v.age >= r.From && v.age <= r.To {
				byRange[i] = append(byRange[i], v.value)
				matched = true
			}
		}
		if matched || len(cfg.AgeRangeIDs) == 0 {
			all = append(all, v.value)
		}
	}
	if err := s.collectPoint(ctx, cfg, ds, nil, all); err != nil {
		return err
	}
	for i, r := range ranges {
		id := r.ID
		if err := s.collectPoint(ctx, cfg, ds, &id, byRange[i]); err != nil {
			return err
		}
	}
	return nil
}

func fp(v float64) *float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	return &v
}

// PointResult — результат расчёта одной точки серии (без обращения к БД; для тестов).
type PointResult struct {
	Stat   DailyStat
	Alerts []Alert
}

// ComputePoint рассчитывает точку серии по значениям за сутки и предыдущим точкам (от новых к старым).
func ComputePoint(cfg Config, date, sex string, ageRangeID *int64, values []float64, prev []DailyStat) PointResult {
	d := ComputeDescriptive(values, TrimFrac)
	st := DailyStat{ConfigID: cfg.ID, StatDate: date, Sex: sex, AgeRangeID: ageRangeID, N: d.N}
	if d.N > 0 {
		st.Mean, st.Median, st.TrimmedMean, st.SD, st.IQR = fp(d.Mean), fp(d.Median), fp(d.TrimmedMean), fp(d.SD), fp(d.IQR)
		st.P10, st.P25, st.P75, st.P90, st.ValMin, st.ValMax = fp(d.P10), fp(d.P25), fp(d.P75), fp(d.P90), fp(d.Min), fp(d.Max)
	}
	var last *DailyStat
	if len(prev) > 0 {
		last = &prev[0]
	}
	var prevEWMA *float64
	var prevPos, prevNeg float64
	if last != nil {
		prevEWMA = last.EWMA
		// После пересчёта базовой линии CUSUM начинается заново.
		if cfg.BaselineEnd == nil || last.StatDate > *cfg.BaselineEnd {
			prevPos, prevNeg = last.CUSUMPos, last.CUSUMNeg
		}
	}
	res := PointResult{}
	if d.N < cfg.MinN {
		// Недостаточно данных: EWMA/CUSUM переносятся без изменений, точка не участвует в тренде.
		st.EWMA, st.CUSUMPos, st.CUSUMNeg = prevEWMA, prevPos, prevNeg
		if ageRangeID == nil {
			thr := float64(cfg.MinN)
			n := float64(d.N)
			msg := fmt.Sprintf("Мало результатов за сутки: %d при минимуме %d — статистика ненадёжна", d.N, cfg.MinN)
			res.Alerts = append(res.Alerts, Alert{AlertType: AlertLowN, Value: &n, ThresholdVal: &thr, Message: &msg})
		}
		res.Stat = st
		return res
	}
	ewma := UpdateEWMA(d.Median, prevEWMA, cfg.EWMALambda)
	st.EWMA = &ewma
	if !cfg.HasBaseline() {
		res.Stat = st
		return res
	}
	target, sigma := *cfg.BaselineTarget, *cfg.BaselineSigma
	st.CUSUMPos, st.CUSUMNeg = UpdateCUSUM(d.Median, target, sigma, cfg.CUSUMk, prevPos, prevNeg)
	// Серия для тренда: предыдущие надёжные медианы (по возрастанию даты) + текущая.
	var series []float64
	for i := len(prev) - 1; i >= 0; i-- {
		p := prev[i]
		if p.N >= cfg.MinN && p.Median != nil {
			series = append(series, *p.Median)
		}
	}
	series = append(series, d.Median)
	for _, t := range DetectAlerts(series, ewma, st.CUSUMPos, st.CUSUMNeg, cfg.CUSUMh, target, sigma) {
		a := Alert{AlertType: t}
		var v, thr float64
		var msg string
		switch t {
		case AlertCUSUMPos:
			v, thr = st.CUSUMPos, cfg.CUSUMh
			msg = fmt.Sprintf("CUSUM+ = %.2f превысил порог h = %.2f: устойчивый сдвиг вверх", v, thr)
		case AlertCUSUMNeg:
			v, thr = st.CUSUMNeg, cfg.CUSUMh
			msg = fmt.Sprintf("CUSUM− = %.2f превысил порог h = %.2f: устойчивый сдвиг вниз", v, thr)
		case AlertEWMAHigh:
			v, thr = ewma, target+EWMALimitSigma*sigma
			msg = fmt.Sprintf("EWMA = %.4g выше верхней границы μ0+2σ = %.4g", v, thr)
		case AlertEWMALow:
			v, thr = ewma, target-EWMALimitSigma*sigma
			msg = fmt.Sprintf("EWMA = %.4g ниже нижней границы μ0−2σ = %.4g", v, thr)
		case AlertTrendUp:
			v, thr = d.Median, target
			msg = fmt.Sprintf("%d суточных медиан подряд выше μ0 = %.4g", TrendRun, target)
		case AlertTrendDown:
			v, thr = d.Median, target
			msg = fmt.Sprintf("%d суточных медиан подряд ниже μ0 = %.4g", TrendRun, target)
		}
		a.Value, a.ThresholdVal, a.Message = &v, &thr, &msg
		res.Alerts = append(res.Alerts, a)
	}
	res.Stat = st
	return res
}

func (s *Service) collectPoint(ctx context.Context, cfg Config, date string, ageRangeID *int64, values []float64) error {
	prev, err := s.store.PrevStats(ctx, cfg.ID, cfg.Sex, ageRangeID, date, prevLimit)
	if err != nil {
		return err
	}
	r := ComputePoint(cfg, date, cfg.Sex, ageRangeID, values, prev)
	if err := s.store.UpsertStat(ctx, r.Stat); err != nil {
		return err
	}
	if err := s.store.ReplaceAlerts(ctx, cfg.ID, date, cfg.Sex, ageRangeID, r.Alerts); err != nil {
		return err
	}
	for _, a := range r.Alerts {
		if a.AlertType != AlertLowN {
			applog.Warn(Module, "тревога мониторинга", "config", cfg.ID, "test", cfg.TestCode, "date", date,
				"type", a.AlertType, "ageRangeId", ageRangeID, "message", *a.Message)
		}
	}
	return nil
}
