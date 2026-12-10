package monitoring

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/lis"
)

// prevLimit — сколько предыдущих точек серии читается (для EWMA/CUSUM и тренда с учётом пропусков low_n).
const prevLimit = 60

var isoDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

type obs struct {
	date       string
	age        int
	sex        string // M или F
	value      float64
	refLow     *float64
	refHigh    *float64
	normStatus *string
	equipID    *int64 // прибор (nil — не удалось определить id)
	equipName  string
	doneAt     *time.Time // дата и время выполнения (done_date), nil — не передано
	sampleNo   *string    // номер пробы (если ЛИС передала)
	unit       *string    // единица измерения (если ЛИС передала)
	activation *string    // дата активации пробы (как пришла из ЛИС)
}

// recentEquipDays — сколько суток прибор считается «работающим»: если у него были точки за этот срок,
// а за текущие сутки данных нет, в его серию пишется точка n = 0 (и тревога «мало данных»).
const recentEquipDays = 14

// sexesOf — полы, по которым ведётся раздельный расчёт: для both — M и F отдельно.
func sexesOf(sex string) []string {
	if sex == SexMale || sex == SexFemale {
		return []string{sex}
	}
	return []string{SexMale, SexFemale}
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

// fetch запрашивает результаты ЛИС за период по всем полам конфигурации: для both — два запроса
// (Sex=1 и Sex=2), каждое значение помечено полом.
func (s *Service) fetch(ctx context.Context, cfg Config, from, to time.Time) ([]obs, error) {
	var out []obs
	for _, sx := range sexesOf(cfg.Sex) {
		part, err := s.fetchSex(ctx, cfg, from, to, sx)
		if err != nil {
			return nil, err
		}
		out = append(out, part...)
	}
	return out, nil
}

// fetchSex запрашивает результаты ЛИС за период для одного пола (M или F; все возрасты 0–150, прибор из конфигурации).
// Значения без числа пропускаются; дата берётся из requestDate (первые 10 символов).
func (s *Service) fetchSex(ctx context.Context, cfg Config, from, to time.Time, sex string) ([]obs, error) {
	cli, err := s.lisClient(ctx)
	if err != nil {
		return nil, err
	}
	q := lis.Query{TestCode: cfg.TestCode, Sex: sexParam(sex), AgeFrom: 0, AgeTo: 150, DateFrom: from, DateTo: to}
	if cfg.EquipmentID != nil {
		q.Equipment = &lis.EquipmentRef{ID: *cfg.EquipmentID}
	}
	start := time.Now()
	resp, err := cli.GetTestStatsBySexAge(ctx, q)
	ev := applog.QueryEvent{UserID: applog.UserFrom(ctx), Kind: "monitoring", TestCode: cfg.TestCode, Duration: time.Since(start),
		Success: err == nil, Params: map[string]any{"configId": cfg.ID, "sex": sex,
			"dateFrom": from.Format("2006-01-02"), "dateTo": to.Format("2006-01-02")}}
	if cfg.EquipmentID != nil {
		ev.Params["equipmentId"] = *cfg.EquipmentID
	}
	if err != nil {
		ev.Error = err.Error()
		applog.RecordQuery(ev)
		return nil, err
	}
	ids := resp.EquipmentIDs()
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
		o := obs{date: d, age: v.Age, sex: sex, value: *v.Value, refLow: finite(v.NormLow), refHigh: finite(v.NormHigh)}
		if ns := strings.TrimSpace(v.NormStatus); ns != "" {
			o.normStatus = &ns
		}
		o.equipName = v.EquipmentName()
		o.doneAt = ParseDoneAt(v.Done(), s.loc)
		if sn := v.Sample(); sn != "" {
			o.sampleNo = &sn
		}
		if un := strings.TrimSpace(v.Unit); un != "" {
			o.unit = &un
		}
		if ad := v.Activation(); ad != "" {
			o.activation = &ad
		}
		if cfg.EquipmentID != nil {
			// ЛИС уже отфильтровала по прибору конфигурации
			id := *cfg.EquipmentID
			o.equipID = &id
		} else if id, ok := ids[o.equipName]; ok {
			o.equipID = &id
		}
		out = append(out, o)
	}
	ev.Rows = len(out)
	applog.RecordQuery(ev)
	return out, nil
}

// doneLayouts — форматы done_date (без зоны — время в часовом поясе сервиса).
var doneLayouts = []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02T15:04",
	"2006-01-02 15:04", "02.01.2006 15:04:05", "02.01.2006 15:04"}

// ParseDoneAt разбирает дату и время выполнения результата; пусто/неизвестный формат — nil.
func ParseDoneAt(s string, loc *time.Location) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	if loc == nil {
		loc = time.UTC
	}
	for _, l := range doneLayouts {
		var t time.Time
		var err error
		if l == time.RFC3339Nano {
			t, err = time.Parse(l, s)
		} else {
			t, err = time.ParseInLocation(l, s, loc)
		}
		if err == nil {
			t = t.UTC()
			return &t
		}
	}
	return nil
}

func finite(p *float64) *float64 {
	if p == nil || math.IsNaN(*p) || math.IsInf(*p, 0) {
		return nil
	}
	v := *p
	return &v
}

// equipGroup — значения одного прибора за сутки.
type equipGroup struct {
	id   *int64
	name string
	vals []obs
}

// splitByEquipment раскладывает значения пола по приборам.
//   - прибор задан в конфигурации — одна серия этого прибора (даже без значений), сводной строки нет;
//   - «все анализаторы» — серия на каждый прибор с известным id (по возрастанию id) и сводная строка
//     по всем значениям (withCombined = true); значения без известного прибора попадают только в сводную.
func splitByEquipment(cfg Config, vals []obs) (devs []equipGroup, combined []obs, withCombined bool) {
	if cfg.EquipmentID != nil {
		id := *cfg.EquipmentID
		g := equipGroup{id: &id, vals: vals}
		for _, v := range vals {
			if v.equipName != "" {
				g.name = v.equipName
				break
			}
		}
		return []equipGroup{g}, nil, false
	}
	byID := map[int64]int{}
	for _, v := range vals {
		if v.equipID == nil {
			continue
		}
		i, ok := byID[*v.equipID]
		if !ok {
			id := *v.equipID
			devs = append(devs, equipGroup{id: &id, name: v.equipName})
			i = len(devs) - 1
			byID[id] = i
		}
		devs[i].vals = append(devs[i].vals, v)
	}
	sortGroups(devs)
	return devs, vals, true
}

func sortGroups(devs []equipGroup) {
	sort.Slice(devs, func(i, j int) bool { return *devs[i].id < *devs[j].id })
}

// CollectForDate собирает статистику за одну дату по одной конфигурации.
// Серия = пол × возрастная группа × прибор. Для пола both мужчины и женщины считаются раздельно.
// По каждому полу:
//  1. получает данные из ЛИС за дату (один запрос на все возрасты);
//  2. раскладывает по приборам (splitByEquipment). Прибор, у которого были данные за последние
//     recentEquipDays суток, но нет за текущие, получает точку n = 0;
//  3. в каждой серии прибора — возрастные группы и агрегированная строка (age_range_id = NULL);
//  4. считает описательную статистику, EWMA и CUSUM (CUSUM — при базовой линии серии) и тревоги;
//  5. сводная строка по всем приборам (equipment_id = NULL) — справочная: тревоги по ней не выдаются,
//     если в данных есть отдельные приборы (иначе — единственная серия, тревоги как обычно);
//  6. сохраняет точки, тревоги и сырые значения пациентов (с прибором).
func (s *Service) CollectForDate(ctx context.Context, cfg Config, date time.Time) error {
	day := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, s.loc)
	ranges, err := s.store.AgeRanges(ctx, cfg.AgeRangeIDs)
	if err != nil {
		return err
	}
	bm, err := s.store.BaselineMap(ctx, cfg.ID)
	if err != nil {
		return err
	}
	ds := day.Format("2006-01-02")
	since := day.AddDate(0, 0, -recentEquipDays).Format("2006-01-02")
	for _, sx := range sexesOf(cfg.Sex) {
		vals, err := s.fetchSex(ctx, cfg, day, day, sx)
		if err != nil {
			return err
		}
		devs, combined, withCombined := splitByEquipment(cfg, vals)
		if withCombined {
			recent, err := s.store.RecentEquipment(ctx, cfg.ID, sx, since, ds)
			if err != nil {
				return err
			}
			devs = addMissingEquipment(devs, recent)
		}
		for _, g := range devs {
			if err := s.collectSeries(ctx, cfg, ds, sx, g, ranges, bm, false); err != nil {
				return err
			}
		}
		if withCombined {
			g := equipGroup{vals: combined}
			if err := s.collectSeries(ctx, cfg, ds, sx, g, ranges, bm, len(devs) > 0); err != nil {
				return err
			}
		}
		_, _, raw := groupValues(cfg, ranges, vals)
		if err := s.store.UpsertRawValues(ctx, cfg.ID, ds, sx, raw); err != nil {
			return err
		}
	}
	return nil
}

// addMissingEquipment добавляет пустые группы для недавно работавших приборов без данных за сутки.
func addMissingEquipment(devs []equipGroup, recent map[int64]string) []equipGroup {
	have := map[int64]bool{}
	for _, g := range devs {
		have[*g.id] = true
	}
	added := false
	for id, name := range recent {
		if !have[id] {
			id := id
			devs = append(devs, equipGroup{id: &id, name: name})
			added = true
		}
	}
	if added {
		sortGroups(devs)
	}
	return devs
}

// collectSeries считает агрегированную строку и возрастные группы одной группы значений (прибор или сводно).
func (s *Service) collectSeries(ctx context.Context, cfg Config, ds, sx string, g equipGroup, ranges []AgeRange,
	bm map[string]SeriesBaseline, reference bool) error {
	all, byRange, _ := groupValues(cfg, ranges, g.vals)
	k := SeriesKey{Sex: sx, EquipmentID: g.id}
	if err := s.collectPoint(ctx, cfg, ds, k, g.name, all, bm, reference); err != nil {
		return err
	}
	for i, r := range ranges {
		id := r.ID
		k.AgeRangeID = &id
		if err := s.collectPoint(ctx, cfg, ds, k, g.name, byRange[i], bm, reference); err != nil {
			return err
		}
	}
	return nil
}

// groupValues раскладывает значения одного пола по возрастным группам. all — значения, попавшие хотя бы
// в одну группу (или все, если группы в конфигурации не заданы); raw — сырые значения для сохранения
// (age_range_id — первая подходящая группа или NULL).
func groupValues(cfg Config, ranges []AgeRange, vals []obs) (all []float64, byRange [][]float64, raw []RawValue) {
	byRange = make([][]float64, len(ranges))
	for _, v := range vals {
		var first *int64
		for i, r := range ranges {
			if v.age >= r.From && v.age <= r.To {
				byRange[i] = append(byRange[i], v.value)
				if first == nil {
					id := r.ID
					first = &id
				}
			}
		}
		if first == nil && len(cfg.AgeRangeIDs) > 0 {
			continue // вне выбранных возрастных групп — не участвует ни в расчёте, ни в таблице
		}
		all = append(all, v.value)
		raw = append(raw, RawValue{ConfigID: cfg.ID, StatDate: v.date, Sex: v.sex, Age: v.age, AgeRangeID: first,
			EquipmentID: v.equipID, EquipmentName: v.equipName, DoneAt: v.doneAt, SampleNo: v.sampleNo, Unit: v.unit, ActivationDate: v.activation,
			Value: v.value, RefLow: v.refLow, RefHigh: v.refHigh, NormStatus: v.normStatus})
	}
	return all, byRange, raw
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

// ComputePoint рассчитывает точку серии k по значениям за сутки и предыдущим точкам (от новых к старым).
// bl — базовая линия серии (nil — не задана: CUSUM и тревоги EWMA/тренда не считаются).
// reference — справочная серия (сводная по приборам): статистика считается, тревоги не выдаются.
func ComputePoint(cfg Config, date string, k SeriesKey, values []float64, prev []DailyStat, bl *SeriesBaseline, reference bool) PointResult {
	d := ComputeDescriptive(values, TrimFrac)
	st := DailyStat{ConfigID: cfg.ID, StatDate: date, Sex: k.Sex, AgeRangeID: k.AgeRangeID, EquipmentID: k.EquipmentID, N: d.N}
	if d.N > 0 {
		st.Mean, st.Median, st.TrimmedMean, st.SD, st.IQR = fp(d.Mean), fp(d.Median), fp(d.TrimmedMean), fp(d.SD), fp(d.IQR)
		st.P10, st.P25, st.P75, st.P90, st.ValMin, st.ValMax = fp(d.P10), fp(d.P25), fp(d.P75), fp(d.P90), fp(d.Min), fp(d.Max)
	}
	return chainPoint(cfg, st, prev, bl, reference)
}

// chainPoint дополняет точку (N и медиана уже известны) EWMA, CUSUM и тревогами по предыдущим точкам серии.
// Используется и при сборе, и при пересчёте цепочки из сохранённой статистики после смены базовой линии.
func chainPoint(cfg Config, st DailyStat, prev []DailyStat, bl *SeriesBaseline, reference bool) PointResult {
	st.EWMA, st.CUSUMPos, st.CUSUMNeg = nil, 0, 0
	var last *DailyStat
	if len(prev) > 0 {
		last = &prev[0]
	}
	var prevEWMA *float64
	var prevPos, prevNeg float64
	if last != nil {
		prevEWMA = last.EWMA
		// После пересчёта базовой линии CUSUM начинается заново.
		if bl == nil || last.StatDate > bl.End {
			prevPos, prevNeg = last.CUSUMPos, last.CUSUMNeg
		}
	}
	res := PointResult{}
	if st.N < cfg.MinN || st.Median == nil {
		// Недостаточно данных: EWMA/CUSUM переносятся без изменений, точка не участвует в тренде.
		st.EWMA, st.CUSUMPos, st.CUSUMNeg = prevEWMA, prevPos, prevNeg
		if st.AgeRangeID == nil && !reference {
			thr := float64(cfg.MinN)
			n := float64(st.N)
			msg := fmt.Sprintf("Мало результатов за сутки: %d при минимуме %d — статистика ненадёжна", st.N, cfg.MinN)
			res.Alerts = append(res.Alerts, Alert{AlertType: AlertLowN, Severity: SeverityInfo, Value: &n, ThresholdVal: &thr, Message: &msg})
		}
		res.Stat = st
		return res
	}
	median := *st.Median
	ewma := UpdateEWMA(median, prevEWMA, cfg.EWMALambda)
	st.EWMA = &ewma
	if bl == nil || !(bl.Sigma > 0) {
		res.Stat = st
		return res
	}
	target, sigma := bl.Target, bl.Sigma
	st.CUSUMPos, st.CUSUMNeg = UpdateCUSUM(median, target, sigma, cfg.CUSUMk, prevPos, prevNeg)
	if reference {
		res.Stat = st
		return res
	}
	// Серия для тренда: предыдущие надёжные медианы (по возрастанию даты) + текущая.
	var series []float64
	for i := len(prev) - 1; i >= 0; i-- {
		p := prev[i]
		if p.N >= cfg.MinN && p.Median != nil {
			series = append(series, *p.Median)
		}
	}
	series = append(series, median)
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
			v, thr = median, target
			msg = fmt.Sprintf("%d суточных медиан подряд выше μ0 = %.4g", TrendRun, target)
		case AlertTrendDown:
			v, thr = median, target
			msg = fmt.Sprintf("%d суточных медиан подряд ниже μ0 = %.4g", TrendRun, target)
		}
		a.Value, a.ThresholdVal, a.Message = &v, &thr, &msg
		res.Alerts = append(res.Alerts, a)
	}
	ApplySeverity(res.Alerts, &target, &sigma)
	res.Stat = st
	return res
}

func baselineFor(bm map[string]SeriesBaseline, k SeriesKey) *SeriesBaseline {
	if b, ok := bm[k.id()]; ok {
		return &b
	}
	return nil
}

func (s *Service) collectPoint(ctx context.Context, cfg Config, date string, k SeriesKey, equipName string, values []float64,
	bm map[string]SeriesBaseline, reference bool) error {
	prev, err := s.store.PrevStats(ctx, cfg.ID, k, date, prevLimit)
	if err != nil {
		return err
	}
	r := ComputePoint(cfg, date, k, values, prev, baselineFor(bm, k), reference)
	r.Stat.EquipmentName = equipName
	return s.savePoint(ctx, cfg, k, r)
}

func (s *Service) savePoint(ctx context.Context, cfg Config, k SeriesKey, r PointResult) error {
	if err := s.store.UpsertStat(ctx, r.Stat); err != nil {
		return err
	}
	if err := s.store.ReplaceAlerts(ctx, cfg.ID, r.Stat.StatDate, k, r.Stat.EquipmentName, r.Alerts); err != nil {
		return err
	}
	for _, a := range r.Alerts {
		// Информационные (low_n) в журнал и во внешний экспорт логов не пишутся
		if a.Severity != SeverityInfo {
			applog.Warn(Module, "тревога мониторинга", "config", cfg.ID, "test", cfg.TestCode, "date", r.Stat.StatDate,
				"type", a.AlertType, "severity", a.Severity, "sex", k.Sex, "ageRangeId", k.AgeRangeID,
				"equipmentId", k.EquipmentID, "equipment", r.Stat.EquipmentName, "message", *a.Message)
		}
	}
	return nil
}
