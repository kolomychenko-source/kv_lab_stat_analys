// Package stats — статистический анализ результатов ЛИС для выявления
// систематического смещения аналитической системы (patient-based QC).
// Методики описаны в docs/ANALYSIS_BEST_PRACTICES.md.
package stats

import (
	"math"
	"sort"
)

// Observation — одно значение результата пациента.
type Observation struct {
	Date     string   `json:"date"` // YYYY-MM-DD
	Age      int      `json:"age"`
	Sex      int      `json:"sex"`
	Value    float64  `json:"value"`
	NormLow  *float64 `json:"normLow,omitempty"`
	NormHigh *float64 `json:"normHigh,omitempty"`
	Status   string   `json:"status"` // normal | high | low | "" (нет нормы)
	// Equipment — название анализатора ("" — не указан; старые отчёты без поля).
	Equipment string `json:"equipment,omitempty"`
	// EquipmentID — id анализатора из byEquipment KVAPI (0 — неизвестен или название неоднозначно).
	EquipmentID int64 `json:"equipmentId,omitempty"`
}

// Flag — признак отклонения (код машинный, текст переводится на фронтенде).
type Flag struct {
	Code   string             `json:"code"`
	Level  string             `json:"level"` // info | warn | alert
	Scope  string             `json:"scope,omitempty"`
	Params map[string]float64 `json:"params,omitempty"`
}

// Params — пороги анализа (из system_settings).
type Params struct {
	MinN               int     `json:"minN"`
	BiasIndexThreshold float64 `json:"biasIndexThreshold"` // п.п. (%выше − %ниже)
	ShiftThresholdPct  float64 `json:"shiftThresholdPct"`  // % относительного сдвига медианы
	PValue             float64 `json:"pValue"`
	EWMALambda         float64 `json:"ewmaLambda"`
	BaselinePoints     int     `json:"baselinePoints"`
	// Фильтрация выбросов перед расчётом: "none" | "iqr" | "mad".
	OutlierMethod string  `json:"outlierMethod,omitempty"`
	OutlierK      float64 `json:"outlierK,omitempty"`  // 0 = авто (IQR — 1.5, MAD — 3.0)
	MinDailyN     int     `json:"minDailyN,omitempty"` // дни с N < MinDailyN помечаются Excluded
}

func DefaultParams() Params {
	return Params{MinN: 30, BiasIndexThreshold: 10, ShiftThresholdPct: 10, PValue: 0.01, EWMALambda: 0.2, BaselinePoints: 4}
}

// DaySummary — сводка за день.
type DaySummary struct {
	Date   string  `json:"date"`
	N      int     `json:"n"`
	Mean   float64 `json:"mean"`
	Median float64 `json:"median"`
	Min    float64 `json:"min"`
	Max    float64 `json:"max"`
	Normal int     `json:"normal"`
	High   int     `json:"high"`
	Low    int     `json:"low"`
	NoNorm int     `json:"noNorm"`
	// MovingMedian — центрированная скользящая медиана трёх соседних дневных медиан.
	MovingMedian *float64 `json:"movingMedian,omitempty"`
	Excluded     bool     `json:"excluded,omitempty"` // день исключён по MinDailyN
}

// Summary — описательная статистика выборки.
type Summary struct {
	N           int          `json:"n"`
	Mean        float64      `json:"mean"`
	SD          float64      `json:"sd"`
	CV          float64      `json:"cv"` // %
	Median      float64      `json:"median"`
	Q1          float64      `json:"q1"`
	Q3          float64      `json:"q3"`
	IQR         float64      `json:"iqr"`
	Min         float64      `json:"min"`
	Max         float64      `json:"max"`
	TrimmedMean float64      `json:"trimmedMean"` // усечённое среднее (по 5% с каждой стороны)
	MeanCI      [2]float64   `json:"meanCi"`      // 95% ДИ среднего
	MedianCI    [2]float64   `json:"medianCi"`    // 95% ДИ медианы (порядковые статистики)
	RefLow      *float64     `json:"refLow,omitempty"`
	RefHigh     *float64     `json:"refHigh,omitempty"`
	Normal      int          `json:"normal"`
	High        int          `json:"high"`
	Low         int          `json:"low"`
	NoNorm      int          `json:"noNorm"`
	PctNormal   float64      `json:"pctNormal"`
	PctHigh     float64      `json:"pctHigh"`
	PctLow      float64      `json:"pctLow"`
	BiasIndex   float64      `json:"biasIndex"`  // %выше − %ниже (п.п.)
	NormMedian  *float64     `json:"normMedian"` // медиана нормированных значений, % полуширины референса от центра
	NormMean    *float64     `json:"normMean"`
	RefPosition *float64     `json:"refPosition"` // положение медианы в референсе, % (0 = нижняя граница, 100 = верхняя)
	Sufficient  bool         `json:"sufficient"`
	ByDate      []DaySummary `json:"byDate"`
	Flags       []Flag       `json:"flags"`
	// Фильтр выбросов
	OutlierMethod string   `json:"outlierMethod,omitempty"`
	FilteredN     int      `json:"filteredN"`            // сколько значений отброшено фильтром
	FilterLow     *float64 `json:"filterLow,omitempty"`  // нижняя граница фильтра
	FilterHigh    *float64 `json:"filterHigh,omitempty"` // верхняя граница фильтра
	// ByEquipment — разбивка по анализаторам (после фильтра выбросов); пусто, если
	// у наблюдений нет данных об анализаторе (старые отчёты).
	ByEquipment []EquipmentSummary `json:"byEquipment,omitempty"`
}

// Quantile — квантиль по отсортированной выборке (линейная интерполяция, тип 7).
func Quantile(sorted []float64, q float64) float64 {
	n := len(sorted)
	if n == 0 {
		return math.NaN()
	}
	if n == 1 {
		return sorted[0]
	}
	h := (float64(n) - 1) * q
	lo := math.Floor(h)
	hi := math.Ceil(h)
	return sorted[int(lo)] + (h-lo)*(sorted[int(hi)]-sorted[int(lo)])
}

func Median(xs []float64) float64 {
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	return Quantile(s, 0.5)
}

func meanSD(xs []float64) (float64, float64) {
	n := float64(len(xs))
	if n == 0 {
		return math.NaN(), math.NaN()
	}
	var sum float64
	for _, x := range xs {
		sum += x
	}
	m := sum / n
	if n < 2 {
		return m, 0
	}
	var ss float64
	for _, x := range xs {
		ss += (x - m) * (x - m)
	}
	return m, math.Sqrt(ss / (n - 1))
}

// NormalizedValue — положение значения относительно референса:
// 0 = центр, ±100 = границы. nil, если референс не задан/некорректен.
func NormalizedValue(o Observation) *float64 {
	if o.NormLow == nil || o.NormHigh == nil {
		return nil
	}
	lo, hi := *o.NormLow, *o.NormHigh
	if !(hi > lo) {
		return nil
	}
	mid := (lo + hi) / 2
	half := (hi - lo) / 2
	v := (o.Value - mid) / half * 100
	return &v
}

func ptr(v float64) *float64 { return &v }

func round(v float64, d int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	p := math.Pow(10, float64(d))
	return math.Round(v*p) / p
}

// NormalizeOutlierMethod приводит название метода к "none" | "iqr" | "mad".
func NormalizeOutlierMethod(m string) string {
	switch m {
	case "iqr", "IQR":
		return "iqr"
	case "mad", "MAD", "hampel":
		return "mad"
	}
	return "none"
}

// OutlierBounds — границы допустимых значений по методу Тьюки (IQR) или Хэмпела (MAD).
// ok=false, если фильтр не применяется (метод "none" или пустая выборка).
func OutlierBounds(vals []float64, method string, k float64) (lo, hi float64, ok bool) {
	method = NormalizeOutlierMethod(method)
	if method == "none" || len(vals) == 0 {
		return 0, 0, false
	}
	s := append([]float64(nil), vals...)
	sort.Float64s(s)
	switch method {
	case "iqr":
		if k <= 0 {
			k = 1.5
		}
		q1, q3 := Quantile(s, 0.25), Quantile(s, 0.75)
		iqr := q3 - q1
		if !(iqr > 0) { // нулевой разброс — фильтр отбросил бы всё, кроме моды
			return 0, 0, false
		}
		return q1 - k*iqr, q3 + k*iqr, true
	default: // mad
		if k <= 0 {
			k = 3.0
		}
		med := Quantile(s, 0.5)
		dev := make([]float64, len(s))
		for i, x := range s {
			dev[i] = math.Abs(x - med)
		}
		// Идентификатор Хэмпела: MAD масштабируется 1.4826 (оценка σ для нормального распределения)
		mad := 1.4826 * Median(dev)
		if !(mad > 0) {
			return 0, 0, false
		}
		return med - k*mad, med + k*mad, true
	}
}

// FilterOutliers отбрасывает выбросы; возвращает оставшиеся наблюдения и границы.
func FilterOutliers(obs []Observation, method string, k float64) ([]Observation, float64, float64, bool) {
	vals := make([]float64, len(obs))
	for i, o := range obs {
		vals[i] = o.Value
	}
	lo, hi, ok := OutlierBounds(vals, method, k)
	if !ok {
		return obs, 0, 0, false
	}
	out := make([]Observation, 0, len(obs))
	for _, o := range obs {
		if o.Value >= lo && o.Value <= hi {
			out = append(out, o)
		}
	}
	return out, lo, hi, true
}

// DropSparseDays убирает наблюдения дней, где результатов меньше minDailyN.
func DropSparseDays(obs []Observation, minDailyN int) []Observation {
	if minDailyN <= 0 {
		return obs
	}
	cnt := map[string]int{}
	for _, o := range obs {
		cnt[o.Date]++
	}
	out := make([]Observation, 0, len(obs))
	for _, o := range obs {
		if cnt[o.Date] >= minDailyN {
			out = append(out, o)
		}
	}
	return out
}

func median3(a, b, c float64) float64 {
	return math.Max(math.Min(a, b), math.Min(math.Max(a, b), c))
}

// Describe считает описательную статистику и флаги для одной выборки.
func Describe(obs []Observation, p Params) Summary {
	s := Summary{ByDate: []DaySummary{}, Flags: []Flag{}}
	if m := NormalizeOutlierMethod(p.OutlierMethod); m != "none" {
		s.OutlierMethod = m
		filtered, lo, hi, ok := FilterOutliers(obs, m, p.OutlierK)
		if ok {
			s.FilteredN = len(obs) - len(filtered)
			s.FilterLow, s.FilterHigh = ptr(lo), ptr(hi)
			obs = filtered
		}
	}
	s.N = len(obs)
	if len(obs) == 0 {
		s.Flags = append(s.Flags, Flag{Code: "NO_DATA", Level: "warn"})
		return s
	}
	vals := make([]float64, 0, len(obs))
	norm := make([]float64, 0, len(obs))
	refCount := map[[2]float64]int{}
	for _, o := range obs {
		vals = append(vals, o.Value)
		switch o.Status {
		case "normal":
			s.Normal++
		case "high":
			s.High++
		case "low":
			s.Low++
		default:
			s.NoNorm++
		}
		if nv := NormalizedValue(o); nv != nil {
			norm = append(norm, *nv)
			refCount[[2]float64{*o.NormLow, *o.NormHigh}]++
		}
	}
	sort.Float64s(vals)
	n := len(vals)
	s.Mean, s.SD = meanSD(vals)
	if s.Mean != 0 {
		s.CV = s.SD / math.Abs(s.Mean) * 100
	}
	s.Median = Quantile(vals, 0.5)
	s.Q1 = Quantile(vals, 0.25)
	s.Q3 = Quantile(vals, 0.75)
	s.IQR = s.Q3 - s.Q1
	s.Min, s.Max = vals[0], vals[n-1]
	k := int(math.Floor(float64(n) * 0.05))
	tm, _ := meanSD(vals[k : n-k])
	s.TrimmedMean = tm
	se := s.SD / math.Sqrt(float64(n))
	s.MeanCI = [2]float64{s.Mean - 1.96*se, s.Mean + 1.96*se}
	// ДИ медианы через биномиальное приближение порядковых статистик
	lo := int(math.Floor(float64(n)/2 - 1.96*math.Sqrt(float64(n))/2))
	hi := int(math.Ceil(float64(n)/2 + 1.96*math.Sqrt(float64(n))/2))
	if lo < 0 {
		lo = 0
	}
	if hi > n-1 {
		hi = n - 1
	}
	s.MedianCI = [2]float64{vals[lo], vals[hi]}
	s.ByEquipment = ByEquipment(obs, s.Median)

	withNorm := s.Normal + s.High + s.Low
	if withNorm > 0 {
		s.PctNormal = float64(s.Normal) / float64(withNorm) * 100
		s.PctHigh = float64(s.High) / float64(withNorm) * 100
		s.PctLow = float64(s.Low) / float64(withNorm) * 100
		s.BiasIndex = s.PctHigh - s.PctLow
	}
	// Наиболее частый референсный интервал
	best, bestN := [2]float64{}, 0
	for r, c := range refCount {
		if c > bestN || (c == bestN && (r[0] < best[0] || (r[0] == best[0] && r[1] < best[1]))) {
			best, bestN = r, c
		}
	}
	if bestN > 0 {
		s.RefLow, s.RefHigh = ptr(best[0]), ptr(best[1])
		s.RefPosition = ptr((s.Median - best[0]) / (best[1] - best[0]) * 100)
	}
	if len(norm) > 0 {
		nm, _ := meanSD(norm)
		s.NormMedian = ptr(Median(norm))
		s.NormMean = ptr(nm)
	}
	s.Sufficient = n >= p.MinN

	// По датам
	byDate := map[string][]Observation{}
	for _, o := range obs {
		byDate[o.Date] = append(byDate[o.Date], o)
	}
	dates := make([]string, 0, len(byDate))
	for d := range byDate {
		dates = append(dates, d)
	}
	sort.Strings(dates)
	for _, d := range dates {
		group := byDate[d]
		dv := make([]float64, 0, len(group))
		ds := DaySummary{Date: d, N: len(group)}
		for _, o := range group {
			dv = append(dv, o.Value)
			switch o.Status {
			case "normal":
				ds.Normal++
			case "high":
				ds.High++
			case "low":
				ds.Low++
			default:
				ds.NoNorm++
			}
		}
		sort.Float64s(dv)
		ds.Mean, _ = meanSD(dv)
		ds.Median = Quantile(dv, 0.5)
		ds.Min, ds.Max = dv[0], dv[len(dv)-1]
		ds.Excluded = p.MinDailyN > 0 && ds.N < p.MinDailyN
		s.ByDate = append(s.ByDate, ds)
	}
	// Скользящая медиана (окно 3, центрированное) по неисключённым дням
	idx := make([]int, 0, len(s.ByDate))
	for i, d := range s.ByDate {
		if !d.Excluded {
			idx = append(idx, i)
		}
	}
	for j := 1; j+1 < len(idx); j++ {
		a, b, c := s.ByDate[idx[j-1]].Median, s.ByDate[idx[j]].Median, s.ByDate[idx[j+1]].Median
		s.ByDate[idx[j]].MovingMedian = ptr(median3(a, b, c))
	}

	// Флаги
	if !s.Sufficient {
		s.Flags = append(s.Flags, Flag{Code: "INSUFFICIENT_N", Level: "warn",
			Params: map[string]float64{"n": float64(n), "minN": float64(p.MinN)}})
	}
	if withNorm > 0 && p.BiasIndexThreshold > 0 {
		lvl := ""
		if math.Abs(s.BiasIndex) >= 2*p.BiasIndexThreshold {
			lvl = "alert"
		} else if math.Abs(s.BiasIndex) >= p.BiasIndexThreshold {
			lvl = "warn"
		}
		if lvl != "" {
			code := "BIAS_HIGH"
			if s.BiasIndex < 0 {
				code = "BIAS_LOW"
			}
			s.Flags = append(s.Flags, Flag{Code: code, Level: lvl,
				Params: map[string]float64{"biasIndex": round(s.BiasIndex, 1), "threshold": p.BiasIndexThreshold,
					"pctHigh": round(s.PctHigh, 1), "pctLow": round(s.PctLow, 1)}})
		}
	}
	if s.FilteredN > 0 {
		s.Flags = append(s.Flags, Flag{Code: "OUTLIERS_FILTERED", Level: "info",
			Params: map[string]float64{"filtered": float64(s.FilteredN), "total": float64(n + s.FilteredN)}})
	}
	if s.NoNorm > 0 && float64(s.NoNorm)/float64(n) > 0.2 {
		s.Flags = append(s.Flags, Flag{Code: "MANY_NO_NORM", Level: "info",
			Params: map[string]float64{"noNorm": float64(s.NoNorm), "n": float64(n)}})
	}
	return s
}
