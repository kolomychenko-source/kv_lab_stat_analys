package monitoring

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
)

// baselineAcc — суточные значения одной серии за период расчёта базовой линии.
type baselineAcc struct {
	key    SeriesKey
	name   string
	byDate map[string][]float64
}

// baselineSeries раскладывает значения периода по сериям (пол × прибор × [агрегат и каждая возрастная группа]).
// Прибор задан в конфигурации — только серии этого прибора; «все анализаторы» — серии каждого прибора с
// известным id и сводные серии (equipment = nil) по всем значениям.
func baselineSeries(cfg Config, ranges []AgeRange, vals []obs) map[string]*baselineAcc {
	out := map[string]*baselineAcc{}
	put := func(k SeriesKey, name, date string, v float64) {
		id := k.id()
		a, ok := out[id]
		if !ok {
			a = &baselineAcc{key: k, byDate: map[string][]float64{}}
			out[id] = a
		}
		if a.name == "" {
			a.name = name
		}
		a.byDate[date] = append(a.byDate[date], v)
	}
	for _, v := range vals {
		var equips []*int64
		if cfg.EquipmentID != nil {
			id := *cfg.EquipmentID
			equips = []*int64{&id}
		} else {
			equips = []*int64{nil}
			if v.equipID != nil {
				id := *v.equipID
				equips = append(equips, &id)
			}
		}
		var ages []*int64
		for _, r := range ranges {
			if v.age >= r.From && v.age <= r.To {
				id := r.ID
				ages = append(ages, &id)
			}
		}
		inAgg := len(cfg.AgeRangeIDs) == 0 || len(ages) > 0
		for _, e := range equips {
			name := ""
			if e != nil {
				name = v.equipName
			}
			if inAgg {
				put(SeriesKey{Sex: v.sex, EquipmentID: e}, name, v.date, v.value)
			}
			for _, a := range ages {
				put(SeriesKey{Sex: v.sex, AgeRangeID: a, EquipmentID: e}, name, v.date, v.value)
			}
		}
	}
	return out
}

func i64(p *int64) int64 {
	if p == nil {
		return -1
	}
	return *p
}

// computeBaselines считает μ0/σ каждой серии по суткам периода с n ≥ min_n. Возвращает результаты по всем
// сериям (по прибору → полу → возрастной группе) и базовые линии для сохранения (статус ok).
func computeBaselines(cfg Config, groups map[string]*baselineAcc, from, to time.Time) ([]BaselineSeriesResult, []SeriesBaseline) {
	accs := make([]*baselineAcc, 0, len(groups))
	for _, a := range groups {
		accs = append(accs, a)
	}
	sort.Slice(accs, func(i, j int) bool {
		a, b := accs[i].key, accs[j].key
		// сводная (nil) — в конце
		ea, eb := i64(a.EquipmentID), i64(b.EquipmentID)
		if (ea < 0) != (eb < 0) {
			return eb < 0
		}
		if ea != eb {
			return ea < eb
		}
		if a.Sex != b.Sex {
			return a.Sex < b.Sex
		}
		return i64(a.AgeRangeID) < i64(b.AgeRangeID)
	})
	fs, ts := from.Format("2006-01-02"), to.Format("2006-01-02")
	var res []BaselineSeriesResult
	var save []SeriesBaseline
	for _, a := range accs {
		var medians []float64
		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			if xs := a.byDate[d.Format("2006-01-02")]; len(xs) >= cfg.MinN {
				medians = append(medians, ComputeDescriptive(xs, 0).Median)
			}
		}
		r := BaselineSeriesResult{Sex: a.key.Sex, AgeRangeID: a.key.AgeRangeID, EquipmentID: a.key.EquipmentID,
			EquipmentName: a.name, Days: len(medians)}
		switch target, sigma, ok := Baseline(medians); {
		case len(medians) < MinBaselineDays:
			r.Status = BaselineInsufficient
		case !ok:
			r.Status = BaselineZeroSigma
		default:
			t, sg := target, sigma
			r.Target, r.Sigma, r.Status = &t, &sg, BaselineOK
			save = append(save, SeriesBaseline{ConfigID: cfg.ID, Sex: a.key.Sex, AgeRangeID: a.key.AgeRangeID,
				EquipmentID: a.key.EquipmentID, EquipmentName: a.name, Start: fs, End: ts, Target: t, Sigma: sg, Days: len(medians)})
		}
		res = append(res, r)
	}
	return res, save
}

// RecalcBaseline пересчитывает базовые линии всех серий конфигурации за период по данным ЛИС:
// μ0 — медиана суточных медиан, σ — SD суточных медиан (учитываются сутки с n ≥ min_n, нужно не меньше
// MinBaselineDays суток). Сохраняются серии со статусом ok; серии без достаточных данных сохраняют
// прежнюю базовую линию. Затем цепочка EWMA/CUSUM и тревоги после конца периода пересчитываются
// из сохранённой суточной статистики (без запросов к ЛИС). Добавляется событие baseline_reset.
// Если после конца периода собранных дней нет, в результате возвращается предупреждение WarnNoDataAfterPeriod.
func (s *Service) RecalcBaseline(ctx context.Context, cfgID int, from, to time.Time) (*BaselineResult, error) {
	if to.Before(from) {
		return nil, errors.New("bad_period")
	}
	if int(to.Sub(from).Hours()/24)+1 > MaxRunDays {
		return nil, errors.New("period_too_long")
	}
	cfg, err := s.store.GetConfig(ctx, cfgID)
	if err != nil {
		return nil, err
	}
	ranges, err := s.store.AgeRanges(ctx, cfg.AgeRangeIDs)
	if err != nil {
		return nil, err
	}
	vals, err := s.fetch(ctx, *cfg, from, to)
	if err != nil {
		return nil, err
	}
	results, save := computeBaselines(*cfg, baselineSeries(*cfg, ranges, vals), from, to)
	if len(save) == 0 {
		for _, r := range results {
			if r.Status == BaselineInsufficient {
				return nil, errors.New("baseline_insufficient_data")
			}
		}
		if len(results) > 0 {
			return nil, errors.New("baseline_zero_sigma")
		}
		return nil, errors.New("baseline_insufficient_data")
	}
	for _, b := range save {
		if err := s.store.UpsertBaseline(ctx, b); err != nil {
			return nil, err
		}
	}
	recomputed, err := s.RecomputeFromStored(ctx, *cfg, save)
	if err != nil {
		return nil, err
	}
	id := cfg.ID
	_, _, _ = s.store.CreateEvent(ctx, EventInput{ConfigID: &id, EventType: EventBaselineReset, Source: "system",
		EventDate: to.Format("2006-01-02"), Description: baselineSummary(from, to, results, len(save))}, nil)
	applog.Info(Module, "базовые линии пересчитаны", "config", cfg.ID, "series", len(results), "saved", len(save),
		"recomputed", recomputed)
	last, err := s.store.LastStatDate(ctx, cfg.ID)
	if err != nil {
		return nil, err
	}
	ts := to.Format("2006-01-02")
	return &BaselineResult{ConfigID: cfg.ID, From: from.Format("2006-01-02"), To: ts,
		Saved: len(save), Recomputed: recomputed, Series: results, LastDataDate: last, Warning: afterPeriodWarning(last, ts)}, nil
}

// baselineSummary — описание события: агрегированные серии (все возрасты) по приборам и полу.
func baselineSummary(from, to time.Time, res []BaselineSeriesResult, saved int) string {
	var parts []string
	for _, r := range res {
		if r.AgeRangeID != nil || r.Status != BaselineOK {
			continue
		}
		name := "сводно"
		if r.EquipmentID != nil {
			name = r.EquipmentName
			if name == "" {
				name = fmt.Sprintf("прибор %d", *r.EquipmentID)
			}
		}
		parts = append(parts, fmt.Sprintf("%s, %s: μ0=%.4g, σ=%.4g (суток: %d)", name, r.Sex, *r.Target, *r.Sigma, r.Days))
	}
	if len(parts) > 12 {
		parts = append(parts[:12], "…")
	}
	return fmt.Sprintf("Базовые линии пересчитаны за %s — %s: серий %d из %d. %s",
		from.Format("02.01.2006"), to.Format("02.01.2006"), saved, len(res), strings.Join(parts, "; "))
}

// RecomputeFromStored пересчитывает EWMA, CUSUM и тревоги серий с новой базовой линией по сохранённой суточной
// статистике после конца периода базовой линии; CUSUM внутри периода и до него обнуляется (устаревшие значения
// от прежней базовой линии). Возвращает число пересчитанных точек.
func (s *Service) RecomputeFromStored(ctx context.Context, cfg Config, baselines []SeriesBaseline) (int, error) {
	n := 0
	devDates := map[string]map[string]bool{} // пол → даты с точками отдельных приборов
	for _, b := range baselines {
		b := b
		k := b.Key()
		if err := s.store.ResetCUSUMUntil(ctx, cfg.ID, k, b.End); err != nil {
			return n, err
		}
		stats, err := s.store.SeriesStatsFrom(ctx, cfg.ID, k, b.End)
		if err != nil {
			return n, err
		}
		if len(stats) == 0 {
			continue
		}
		if k.EquipmentID == nil && cfg.EquipmentID == nil {
			if _, ok := devDates[k.Sex]; !ok {
				dd, err := s.store.DeviceDates(ctx, cfg.ID, k.Sex, b.End)
				if err != nil {
					return n, err
				}
				devDates[k.Sex] = dd
			}
		}
		prev, err := s.store.PrevStats(ctx, cfg.ID, k, stats[0].StatDate, prevLimit)
		if err != nil {
			return n, err
		}
		for _, st := range stats {
			reference := k.EquipmentID == nil && devDates[k.Sex][st.StatDate]
			r := chainPoint(cfg, st, prev, &b, reference)
			if err := s.savePoint(ctx, cfg, k, r); err != nil {
				return n, err
			}
			prev = append([]DailyStat{r.Stat}, prev...)
			if len(prev) > prevLimit {
				prev = prev[:prevLimit]
			}
			n++
		}
	}
	return n, nil
}
