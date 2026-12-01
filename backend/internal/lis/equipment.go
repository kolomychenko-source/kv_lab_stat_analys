package lis

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
)

// EquipmentStats — агрегаты результатов одного анализатора (элемент byEquipment KVAPI).
type EquipmentStats struct {
	EquipmentID int64    `json:"equipmentId"`
	Equipment   string   `json:"equipment"`
	Count       int      `json:"count"`
	MinValue    *float64 `json:"minValue"`
	MaxValue    *float64 `json:"maxValue"`
	AvgValue    *float64 `json:"avgValue"`
	MedianValue *float64 `json:"medianValue"`
	NormalCount int      `json:"normalCount"`
	LowCount    int      `json:"lowCount"`
	HighCount   int      `json:"highCount"`
	NoNormCount int      `json:"noNormCount"`
}

// EquipmentName — название анализатора значения: equipment (текущий KVAPI),
// при его отсутствии — analyzer (старый формат); "" — не указан.
func (v Value) EquipmentName() string {
	if v.Equipment != nil {
		if s := strings.TrimSpace(*v.Equipment); s != "" {
			return s
		}
	}
	if v.Analyzer != nil {
		return strings.TrimSpace(*v.Analyzer)
	}
	return ""
}

// EquipmentIDs — соответствие «название анализатора → equipmentId» по byEquipment.
// Значения KVAPI содержат только название, поэтому id берётся отсюда. Если одно
// название встречается у нескольких приборов с разными id, оно неоднозначно и
// в карту не попадает (такие значения группируются по названию).
func (r *Response) EquipmentIDs() map[string]int64 {
	out := map[string]int64{}
	amb := map[string]bool{}
	for _, e := range r.ByEquipment {
		name := strings.TrimSpace(e.Equipment)
		if name == "" || e.EquipmentID == 0 {
			continue
		}
		if id, ok := out[name]; ok && id != e.EquipmentID {
			amb[name] = true
		}
		out[name] = e.EquipmentID
	}
	for n := range amb {
		delete(out, n)
	}
	return out
}

// FilterParams — параметры фильтра, которые KVAPI возвращает в ответе.
type FilterParams struct {
	TestCode string `json:"testCode"`
	TestName string `json:"testName"`
	Sex      *int   `json:"sex"`
	AgeFrom  *int   `json:"ageFrom"`
	AgeTo    *int   `json:"ageTo"`
	DateFrom string `json:"dateFrom"`
	DateTo   string `json:"dateTo"`
}

// Filter разбирает filterParams: объект (текущий KVAPI) или строку вида
// "TestCode=10-D&Sex=2" (старый формат/mock; допускаются разделители & ; ,).
// Нераспознанное значение даёт пустую структуру.
func (r *Response) Filter() FilterParams {
	var fp FilterParams
	raw := []byte(strings.TrimSpace(string(r.FilterParams)))
	if len(raw) == 0 || string(raw) == "null" {
		return fp
	}
	if raw[0] == '{' {
		var m map[string]any
		if json.Unmarshal(raw, &m) != nil {
			return fp
		}
		for k, v := range m {
			setFilterField(&fp, k, v)
		}
		return fp
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return fp
	}
	for _, part := range strings.FieldsFunc(s, func(c rune) bool { return c == '&' || c == ';' || c == ',' }) {
		k, v, ok := strings.Cut(part, "=")
		if ok {
			setFilterField(&fp, strings.TrimSpace(k), strings.TrimSpace(v))
		}
	}
	return fp
}

func setFilterField(fp *FilterParams, key string, v any) {
	str := func() string {
		switch t := v.(type) {
		case string:
			return t
		case float64:
			return strconv.FormatFloat(t, 'f', -1, 64)
		}
		return ""
	}
	num := func() *int {
		switch t := v.(type) {
		case float64:
			n := int(t)
			return &n
		case string:
			if n, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
				return &n
			}
		}
		return nil
	}
	switch strings.ToLower(key) {
	case "testcode":
		fp.TestCode = str()
	case "testname":
		fp.TestName = str()
	case "sex":
		fp.Sex = num()
	case "agefrom":
		fp.AgeFrom = num()
	case "ageto":
		fp.AgeTo = num()
	case "datefrom":
		fp.DateFrom = str()
	case "dateto":
		fp.DateTo = str()
	}
}

// mergeEquipment объединяет byEquipment нескольких ответов по equipmentId:
// счётчики суммируются, min/max пересчитываются, avg/median — по values этого
// прибора (значения сопоставляются по названию из byEquipment каждого ответа).
// Если значений прибора нет, avg — взвешенное по count среднее, median — из
// единственного источника (при нескольких источниках неизвестна, null).
func mergeEquipment(parts []*Response, values []Value) []EquipmentStats {
	type acc struct {
		e       EquipmentStats
		sources int
		wsum    float64
		wn      int
	}
	byID := map[int64]*acc{}
	var order []int64
	for _, p := range parts {
		if p == nil {
			continue
		}
		for _, e := range p.ByEquipment {
			a, ok := byID[e.EquipmentID]
			if !ok {
				a = &acc{e: EquipmentStats{EquipmentID: e.EquipmentID, Equipment: e.Equipment}}
				byID[e.EquipmentID] = a
				order = append(order, e.EquipmentID)
			}
			a.sources++
			a.e.Count += e.Count
			a.e.NormalCount += e.NormalCount
			a.e.LowCount += e.LowCount
			a.e.HighCount += e.HighCount
			a.e.NoNormCount += e.NoNormCount
			a.e.MinValue = pick(a.e.MinValue, e.MinValue, math.Min)
			a.e.MaxValue = pick(a.e.MaxValue, e.MaxValue, math.Max)
			if e.AvgValue != nil && e.Count > 0 {
				a.wsum += *e.AvgValue * float64(e.Count)
				a.wn += e.Count
			}
			if a.sources == 1 {
				a.e.MedianValue = e.MedianValue
			} else {
				a.e.MedianValue = nil
			}
		}
	}
	if len(order) == 0 {
		return nil
	}
	// Значения каждого прибора: название → id по объединённому списку (однозначные названия).
	merged := &Response{}
	for _, id := range order {
		merged.ByEquipment = append(merged.ByEquipment, byID[id].e)
	}
	ids := merged.EquipmentIDs()
	nums := map[int64][]float64{}
	for _, v := range values {
		if v.Value == nil {
			continue
		}
		if id, ok := ids[v.EquipmentName()]; ok {
			nums[id] = append(nums[id], *v.Value)
		}
	}
	out := make([]EquipmentStats, 0, len(order))
	for _, id := range order {
		a := byID[id]
		if xs := nums[id]; len(xs) > 0 {
			mn, mx, avg, med := describe(xs)
			a.e.MinValue = pick(a.e.MinValue, &mn, math.Min)
			a.e.MaxValue = pick(a.e.MaxValue, &mx, math.Max)
			a.e.AvgValue, a.e.MedianValue = &avg, &med
		} else if a.wn > 0 {
			avg := a.wsum / float64(a.wn)
			a.e.AvgValue = &avg
		}
		out = append(out, a.e)
	}
	return out
}

func pick(cur, v *float64, f func(a, b float64) float64) *float64 {
	if v == nil {
		return cur
	}
	if cur == nil {
		x := *v
		return &x
	}
	x := f(*cur, *v)
	return &x
}

// describe — min, max, среднее и медиана выборки (входной срез сортируется).
func describe(xs []float64) (mn, mx, avg, med float64) {
	sort.Float64s(xs)
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	n := len(xs)
	med = xs[n/2]
	if n%2 == 0 {
		med = (xs[n/2-1] + xs[n/2]) / 2
	}
	return xs[0], xs[n-1], sum / float64(n), med
}
