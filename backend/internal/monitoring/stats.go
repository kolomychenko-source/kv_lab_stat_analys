package monitoring

import (
	"math"
	"sort"
)

// DescStat — описательная статистика суточной выборки.
type DescStat struct {
	N                  int
	Mean               float64
	Median             float64
	TrimmedMean        float64
	SD                 float64 // выборочное (n-1); 0 при n<2
	IQR                float64
	P10, P25, P75, P90 float64
	Min, Max           float64
}

// percentile — перцентиль по отсортированной выборке, линейная интерполяция (тип 7, как в Excel/R).
func percentile(sorted []float64, q float64) float64 {
	n := len(sorted)
	if n == 0 {
		return math.NaN()
	}
	if n == 1 {
		return sorted[0]
	}
	h := float64(n-1) * q
	lo := math.Floor(h)
	i := int(lo)
	if i >= n-1 {
		return sorted[n-1]
	}
	return sorted[i] + (h-lo)*(sorted[i+1]-sorted[i])
}

// ComputeDescriptive вычисляет описательную статистику по срезу значений.
// trimFrac — доля, отбрасываемая с каждого хвоста для усечённого среднего (0.05 = 5%).
// Для пустой выборки возвращает DescStat{N: 0} с NaN в остальных полях.
func ComputeDescriptive(values []float64, trimFrac float64) DescStat {
	n := len(values)
	if n == 0 {
		nan := math.NaN()
		return DescStat{Mean: nan, Median: nan, TrimmedMean: nan, SD: nan, IQR: nan,
			P10: nan, P25: nan, P75: nan, P90: nan, Min: nan, Max: nan}
	}
	s := append([]float64(nil), values...)
	sort.Float64s(s)
	sum := 0.0
	for _, x := range s {
		sum += x
	}
	mean := sum / float64(n)
	sd := 0.0
	if n > 1 {
		ss := 0.0
		for _, x := range s {
			ss += (x - mean) * (x - mean)
		}
		sd = math.Sqrt(ss / float64(n-1))
	}
	if trimFrac < 0 {
		trimFrac = 0
	}
	if trimFrac >= 0.5 {
		trimFrac = 0.49
	}
	k := int(math.Floor(float64(n) * trimFrac))
	tr := s[k : n-k]
	tsum := 0.0
	for _, x := range tr {
		tsum += x
	}
	d := DescStat{N: n, Mean: mean, SD: sd, TrimmedMean: tsum / float64(len(tr)),
		Median: percentile(s, 0.5), P10: percentile(s, 0.10), P25: percentile(s, 0.25),
		P75: percentile(s, 0.75), P90: percentile(s, 0.90), Min: s[0], Max: s[n-1]}
	d.IQR = d.P75 - d.P25
	return d
}

// UpdateEWMA обновляет EWMA: lambda·x + (1−lambda)·prev.
// Если prevEWMA == nil — первое наблюдение, EWMA = x.
func UpdateEWMA(x float64, prevEWMA *float64, lambda float64) float64 {
	if prevEWMA == nil {
		return x
	}
	return lambda*x + (1-lambda)*(*prevEWMA)
}

// UpdateCUSUM обновляет накопленные суммы табличного CUSUM (в единицах σ):
//
//	pos = max(0, prevPos + (x−target)/sigma − k)
//	neg = max(0, prevNeg − (x−target)/sigma − k)
//
// target — μ0, sigma — σ мониторинга, k — допустимое отклонение (в долях σ).
// При sigma <= 0 суммы не меняются.
func UpdateCUSUM(x, target, sigma, k float64, prevPos, prevNeg float64) (pos, neg float64) {
	if sigma <= 0 || math.IsNaN(sigma) {
		return prevPos, prevNeg
	}
	z := (x - target) / sigma
	return math.Max(0, prevPos+z-k), math.Max(0, prevNeg-z-k)
}

// DetectAlerts проверяет условия тревоги для последней точки серии (по CLSI C24 / правилам PBRTQC):
//   - cusum_pos / cusum_neg — накопленная сумма превысила h;
//   - ewma_high / ewma_low — EWMA вне μ0 ± 2σ;
//   - trend_up / trend_down — TrendRun (7) последних точек серии подряд выше/ниже μ0.
//
// series — суточные медианы по возрастанию даты (последняя — текущая точка), ewma — текущее EWMA.
// При sigma <= 0 (базовая линия не задана) тревоги не формируются.
func DetectAlerts(series []float64, ewma, cusumPos, cusumNeg, h, target, sigma float64) []string {
	if sigma <= 0 || math.IsNaN(sigma) {
		return nil
	}
	var out []string
	if cusumPos > h {
		out = append(out, AlertCUSUMPos)
	}
	if cusumNeg > h {
		out = append(out, AlertCUSUMNeg)
	}
	if !math.IsNaN(ewma) {
		if ewma > target+EWMALimitSigma*sigma {
			out = append(out, AlertEWMAHigh)
		} else if ewma < target-EWMALimitSigma*sigma {
			out = append(out, AlertEWMALow)
		}
	}
	if len(series) >= TrendRun {
		up, down := true, true
		for _, x := range series[len(series)-TrendRun:] {
			if !(x > target) {
				up = false
			}
			if !(x < target) {
				down = false
			}
		}
		if up {
			out = append(out, AlertTrendUp)
		}
		if down {
			out = append(out, AlertTrendDown)
		}
	}
	return out
}

// Baseline вычисляет μ0 (медиана суточных медиан) и σ (выборочное SD суточных медиан).
func Baseline(dailyMedians []float64) (target, sigma float64, ok bool) {
	if len(dailyMedians) < 2 {
		return 0, 0, false
	}
	d := ComputeDescriptive(dailyMedians, 0)
	return d.Median, d.SD, d.SD > 0
}
