package stats

import "math"

// TrendInput — точка временного ряда (один отчёт за период).
type TrendInput struct {
	ReportID   int64    `json:"reportId"`
	DateFrom   string   `json:"dateFrom"`
	DateTo     string   `json:"dateTo"`
	N          int      `json:"n"`
	Median     float64  `json:"median"`
	Mean       float64  `json:"mean"`
	PctHigh    float64  `json:"pctHigh"`
	PctLow     float64  `json:"pctLow"`
	BiasIndex  float64  `json:"biasIndex"`
	NormMedian *float64 `json:"normMedian"`
}

// TrendPoint — точка с рассчитанными контрольными показателями.
type TrendPoint struct {
	TrendInput
	Z          *float64 `json:"z"`        // (медиана − μ0)/σ0
	ShiftPct   *float64 `json:"shiftPct"` // относительный сдвиг медианы от базовой линии, %
	EWMA       *float64 `json:"ewma"`
	UCL        *float64 `json:"ucl"`
	LCL        *float64 `json:"lcl"`
	CusumPos   *float64 `json:"cusumPos"` // в единицах σ0
	CusumNeg   *float64 `json:"cusumNeg"`
	IsBaseline bool     `json:"isBaseline"`
	Violations []string `json:"violations"`
}

// TrendResult — результат анализа ряда.
type TrendResult struct {
	Points       []TrendPoint `json:"points"`
	BaselineMean *float64     `json:"baselineMean"`
	BaselineSD   *float64     `json:"baselineSd"`
	BaselineN    int          `json:"baselineN"`
	Lambda       float64      `json:"lambda"`
	CusumK       float64      `json:"cusumK"`
	CusumH       float64      `json:"cusumH"`
	Flags        []Flag       `json:"flags"`
}

// AnalyzeTrend строит EWMA/CUSUM-карты по медианам отчётов и применяет
// адаптированные правила Вестгарда (1-3s, 2-2s, 4-1s, 10x) и правило тренда 7T.
// Базовая линия — первые p.BaselinePoints достаточных по объёму точек.
func AnalyzeTrend(in []TrendInput, p Params) TrendResult {
	lambda := p.EWMALambda
	if lambda <= 0 || lambda > 1 {
		lambda = 0.2
	}
	res := TrendResult{Points: make([]TrendPoint, len(in)), Lambda: lambda, CusumK: 0.5, CusumH: 4, Flags: []Flag{}}
	for i, x := range in {
		res.Points[i] = TrendPoint{TrendInput: x, Violations: []string{}}
	}
	bp := p.BaselinePoints
	if bp < 2 {
		bp = 2
	}
	baseIdx := []int{}
	for i, x := range in {
		if len(baseIdx) >= bp {
			break
		}
		if x.N >= p.MinN || p.MinN <= 0 {
			baseIdx = append(baseIdx, i)
		}
	}
	if len(baseIdx) < 2 {
		res.Flags = append(res.Flags, Flag{Code: "TREND_NO_BASELINE", Level: "info",
			Params: map[string]float64{"required": float64(bp), "available": float64(len(baseIdx))}})
		return res
	}
	bv := make([]float64, len(baseIdx))
	for k, i := range baseIdx {
		bv[k] = in[i].Median
		res.Points[i].IsBaseline = true
	}
	mu0, sd0 := meanSD(bv)
	// σ0 не может быть нулевой; нижняя граница — 1% от μ0
	if minSD := math.Abs(mu0) * 0.01; sd0 < minSD || sd0 == 0 {
		sd0 = math.Max(minSD, 1e-9)
	}
	res.BaselineMean, res.BaselineSD, res.BaselineN = ptr(mu0), ptr(sd0), len(baseIdx)

	ewma := mu0
	cp, cn := 0.0, 0.0
	zs := make([]float64, len(in))
	step := 0
	for i := range in {
		x := in[i].Median
		z := (x - mu0) / sd0
		zs[i] = z
		pt := &res.Points[i]
		pt.Z = ptr(z)
		if mu0 != 0 {
			pt.ShiftPct = ptr((x - mu0) / math.Abs(mu0) * 100)
		}
		step++
		ewma = lambda*x + (1-lambda)*ewma
		w := sd0 * math.Sqrt(lambda/(2-lambda)*(1-math.Pow(1-lambda, float64(2*step))))
		pt.EWMA, pt.UCL, pt.LCL = ptr(ewma), ptr(mu0+3*w), ptr(mu0-3*w)
		cp = math.Max(0, cp+z-res.CusumK)
		cn = math.Min(0, cn+z+res.CusumK)
		pt.CusumPos, pt.CusumNeg = ptr(cp), ptr(cn)

		if pt.IsBaseline {
			continue
		}
		v := pt.Violations
		if ewma > *pt.UCL {
			v = append(v, "EWMA_UCL")
		}
		if ewma < *pt.LCL {
			v = append(v, "EWMA_LCL")
		}
		if cp > res.CusumH {
			v = append(v, "CUSUM_POS")
		}
		if cn < -res.CusumH {
			v = append(v, "CUSUM_NEG")
		}
		if math.Abs(z) > 3 {
			v = append(v, "W_1_3S")
		}
		if i >= 1 && ((zs[i] > 2 && zs[i-1] > 2) || (zs[i] < -2 && zs[i-1] < -2)) {
			v = append(v, "W_2_2S")
		}
		if i >= 3 && sameSide(zs[i-3:i+1], 1) {
			v = append(v, "W_4_1S")
		}
		if i >= 9 && sameSide(zs[i-9:i+1], 0) {
			v = append(v, "W_10X")
		}
		if i >= 6 && monotonic(in[i-6:i+1]) {
			v = append(v, "TREND_7T")
		}
		if pt.ShiftPct != nil && p.ShiftThresholdPct > 0 && math.Abs(*pt.ShiftPct) >= p.ShiftThresholdPct {
			v = append(v, "SHIFT_PCT")
		}
		pt.Violations = v
	}
	// Флаг по последней точке
	last := res.Points[len(res.Points)-1]
	if len(last.Violations) > 0 && !last.IsBaseline {
		dir := "TREND_ALERT_UP"
		if last.Z != nil && *last.Z < 0 {
			dir = "TREND_ALERT_DOWN"
		}
		res.Flags = append(res.Flags, Flag{Code: dir, Level: "alert",
			Params: map[string]float64{"violations": float64(len(last.Violations)), "z": round(*last.Z, 2)}})
	}
	return res
}

func sameSide(zs []float64, limit float64) bool {
	pos, neg := true, true
	for _, z := range zs {
		if !(z > limit) {
			pos = false
		}
		if !(z < -limit) {
			neg = false
		}
	}
	return pos || neg
}

func monotonic(in []TrendInput) bool {
	inc, dec := true, true
	for i := 1; i < len(in); i++ {
		if !(in[i].Median > in[i-1].Median) {
			inc = false
		}
		if !(in[i].Median < in[i-1].Median) {
			dec = false
		}
	}
	return inc || dec
}
