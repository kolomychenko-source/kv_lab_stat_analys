package stats

import (
	"fmt"
	"math"
	"sort"
)

// EquipmentSummary — статистика результатов одного анализатора в пункте отчёта.
type EquipmentSummary struct {
	Key         string  `json:"key"`         // "id:<equipmentId>" | "name:<название>" | "" (не указан)
	EquipmentID int64   `json:"equipmentId"` // 0 — неизвестен
	Equipment   string  `json:"equipment"`   // название ("" — не указан)
	Label       string  `json:"label"`       // название для показа; при совпадении названий — с id
	N           int     `json:"n"`
	Median      float64 `json:"median"`
	Mean        float64 `json:"mean"`
	High        int     `json:"high"`
	Low         int     `json:"low"`
	PctHigh     float64 `json:"pctHigh"`   // % выше нормы (от результатов с нормой)
	PctLow      float64 `json:"pctLow"`    // % ниже нормы
	BiasIndex   float64 `json:"biasIndex"` // %выше − %ниже (п.п.)
	// MedianDiff — отклонение медианы прибора от общей медианы пункта (в единицах теста),
	// MedianDiffPct — то же в % от общей медианы (null, если общая медиана 0).
	MedianDiff    float64  `json:"medianDiff"`
	MedianDiffPct *float64 `json:"medianDiffPct"`
}

// EquipmentKey — ключ группировки наблюдения по анализатору: по equipmentId,
// при его отсутствии — по названию; "" — анализатор не указан.
func EquipmentKey(o Observation) string {
	switch {
	case o.EquipmentID != 0:
		return fmt.Sprintf("id:%d", o.EquipmentID)
	case o.Equipment != "":
		return "name:" + o.Equipment
	}
	return ""
}

// ByEquipment — разбивка наблюдений по анализаторам, отсортированная по убыванию N.
// Возвращает nil, если ни у одного наблюдения нет данных об анализаторе.
func ByEquipment(obs []Observation, overallMedian float64) []EquipmentSummary {
	type grp struct {
		s        EquipmentSummary
		vals     []float64
		withNorm int
	}
	groups := map[string]*grp{}
	known := false
	for _, o := range obs {
		k := EquipmentKey(o)
		known = known || k != ""
		g, ok := groups[k]
		if !ok {
			g = &grp{s: EquipmentSummary{Key: k, EquipmentID: o.EquipmentID, Equipment: o.Equipment}}
			groups[k] = g
		}
		g.vals = append(g.vals, o.Value)
		switch o.Status {
		case "high":
			g.s.High++
		case "low":
			g.s.Low++
		case "normal":
		default:
			continue
		}
		g.withNorm++
	}
	if !known {
		return nil
	}
	names := map[string]int{}
	for _, g := range groups {
		names[g.s.Equipment]++
	}
	out := make([]EquipmentSummary, 0, len(groups))
	for _, g := range groups {
		s := g.s
		sort.Float64s(g.vals)
		s.N = len(g.vals)
		s.Median = Quantile(g.vals, 0.5)
		s.Mean, _ = meanSD(g.vals)
		if g.withNorm > 0 {
			s.PctHigh = float64(s.High) / float64(g.withNorm) * 100
			s.PctLow = float64(s.Low) / float64(g.withNorm) * 100
			s.BiasIndex = s.PctHigh - s.PctLow
		}
		s.MedianDiff = s.Median - overallMedian
		if overallMedian != 0 {
			s.MedianDiffPct = ptr(s.MedianDiff / math.Abs(overallMedian) * 100)
		}
		s.Label = s.Equipment
		if s.EquipmentID != 0 && names[s.Equipment] > 1 {
			s.Label = fmt.Sprintf("%s (id %d)", s.Equipment, s.EquipmentID)
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].N != out[j].N {
			return out[i].N > out[j].N
		}
		return out[i].Key < out[j].Key
	})
	return out
}
