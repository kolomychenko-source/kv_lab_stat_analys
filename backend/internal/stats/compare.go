package stats

import "math"

// Comparison — сравнение текущей выборки (B) с базовой (A) по одному тесту/полу/возрастному диапазону.
type Comparison struct {
	NA             int       `json:"nA"`
	NB             int       `json:"nB"`
	MedianA        float64   `json:"medianA"`
	MedianB        float64   `json:"medianB"`
	DeltaMedian    float64   `json:"deltaMedian"`
	DeltaMedianPct float64   `json:"deltaMedianPct"`
	MeanA          float64   `json:"meanA"`
	MeanB          float64   `json:"meanB"`
	DeltaMeanPct   float64   `json:"deltaMeanPct"`
	PctHighA       float64   `json:"pctHighA"`
	PctHighB       float64   `json:"pctHighB"`
	PctLowA        float64   `json:"pctLowA"`
	PctLowB        float64   `json:"pctLowB"`
	BiasIndexA     float64   `json:"biasIndexA"`
	BiasIndexB     float64   `json:"biasIndexB"`
	DeltaBiasIndex float64   `json:"deltaBiasIndex"`
	HLShift        *float64  `json:"hlShift"` // оценка сдвига Ходжеса–Лемана (B−A)
	MannWhitney    *MWResult `json:"mannWhitney"`
	Significant    bool      `json:"significant"`
	Direction      string    `json:"direction"` // up | down | none
	Flags          []Flag    `json:"flags"`
}

func values(obs []Observation) []float64 {
	v := make([]float64, len(obs))
	for i, o := range obs {
		v[i] = o.Value
	}
	return v
}

func normalizedValues(obs []Observation) []float64 {
	v := make([]float64, 0, len(obs))
	for _, o := range obs {
		if nv := NormalizedValue(o); nv != nil {
			v = append(v, *nv)
		}
	}
	return v
}

func pctChange(a, b float64) float64 {
	if a == 0 {
		return 0
	}
	return (b - a) / math.Abs(a) * 100
}

// Compare сравнивает две выборки.
func Compare(a, b []Observation, p Params) Comparison {
	sa, sb := Describe(a, p), Describe(b, p)
	c := Comparison{
		NA: sa.N, NB: sb.N,
		MedianA: sa.Median, MedianB: sb.Median,
		MeanA: sa.Mean, MeanB: sb.Mean,
		PctHighA: sa.PctHigh, PctHighB: sb.PctHigh,
		PctLowA: sa.PctLow, PctLowB: sb.PctLow,
		BiasIndexA: sa.BiasIndex, BiasIndexB: sb.BiasIndex,
		Direction: "none", Flags: []Flag{},
	}
	if sa.N == 0 || sb.N == 0 {
		c.Flags = append(c.Flags, Flag{Code: "NO_DATA", Level: "warn"})
		return c
	}
	c.DeltaMedian = sb.Median - sa.Median
	c.DeltaMedianPct = pctChange(sa.Median, sb.Median)
	c.DeltaMeanPct = pctChange(sa.Mean, sb.Mean)
	c.DeltaBiasIndex = sb.BiasIndex - sa.BiasIndex
	va, vb := values(a), values(b)
	if hl, ok := HodgesLehmann(va, vb); ok {
		c.HLShift = &hl
	}
	if mw, ok := MannWhitney(va, vb); ok {
		c.MannWhitney = &mw
		c.Significant = mw.PValue < p.PValue
	}
	if c.DeltaMedian > 0 {
		c.Direction = "up"
	} else if c.DeltaMedian < 0 {
		c.Direction = "down"
	}
	if sa.N < p.MinN || sb.N < p.MinN {
		c.Flags = append(c.Flags, Flag{Code: "INSUFFICIENT_N", Level: "warn",
			Params: map[string]float64{"nA": float64(sa.N), "nB": float64(sb.N), "minN": float64(p.MinN)}})
	}
	if c.Significant && math.Abs(c.DeltaMedianPct) >= p.ShiftThresholdPct {
		code := "SHIFT_UP"
		if c.Direction == "down" {
			code = "SHIFT_DOWN"
		}
		c.Flags = append(c.Flags, Flag{Code: code, Level: "alert",
			Params: map[string]float64{"deltaMedianPct": round(c.DeltaMedianPct, 1), "pValue": c.MannWhitney.PValue,
				"threshold": p.ShiftThresholdPct}})
	} else if c.Significant {
		c.Flags = append(c.Flags, Flag{Code: "SHIFT_SIGNIFICANT_SMALL", Level: "info",
			Params: map[string]float64{"deltaMedianPct": round(c.DeltaMedianPct, 1), "pValue": c.MannWhitney.PValue}})
	}
	if p.BiasIndexThreshold > 0 && math.Abs(c.DeltaBiasIndex) >= p.BiasIndexThreshold {
		code := "BIAS_INDEX_UP"
		if c.DeltaBiasIndex < 0 {
			code = "BIAS_INDEX_DOWN"
		}
		c.Flags = append(c.Flags, Flag{Code: code, Level: "warn",
			Params: map[string]float64{"delta": round(c.DeltaBiasIndex, 1), "threshold": p.BiasIndexThreshold}})
	}
	return c
}

// AgeGroupInput — выборка одного возрастного диапазона.
type AgeGroupInput struct {
	Code string
	Name string
	Obs  []Observation
}

// AgeGroupStat — показатели диапазона в сравнении с остальными.
type AgeGroupStat struct {
	Code       string    `json:"code"`
	Name       string    `json:"name"`
	N          int       `json:"n"`
	Median     float64   `json:"median"`
	NormMedian *float64  `json:"normMedian"`
	PctHigh    float64   `json:"pctHigh"`
	PctLow     float64   `json:"pctLow"`
	BiasIndex  float64   `json:"biasIndex"`
	VsRest     *MWResult `json:"vsRest"` // нормированные значения диапазона против остальных диапазонов
	Direction  string    `json:"direction"`
	Flags      []Flag    `json:"flags"`
}

// AgeGroupsResult — сравнение возрастных диапазонов за один период.
type AgeGroupsResult struct {
	Groups        []AgeGroupStat `json:"groups"`
	KruskalWallis *KWResult      `json:"kruskalWallis"`
	Flags         []Flag         `json:"flags"`
}

// CompareAgeGroups сравнивает возрастные диапазоны за один период.
// Используются нормированные к референсу значения, т.к. референсы зависят от возраста.
func CompareAgeGroups(groups []AgeGroupInput, p Params) AgeGroupsResult {
	res := AgeGroupsResult{Groups: []AgeGroupStat{}, Flags: []Flag{}}
	norms := make([][]float64, len(groups))
	for i, g := range groups {
		norms[i] = normalizedValues(g.Obs)
	}
	for i, g := range groups {
		s := Describe(g.Obs, p)
		st := AgeGroupStat{Code: g.Code, Name: g.Name, N: s.N, Median: s.Median, NormMedian: s.NormMedian,
			PctHigh: s.PctHigh, PctLow: s.PctLow, BiasIndex: s.BiasIndex, Direction: "none", Flags: []Flag{}}
		rest := []float64{}
		for j := range groups {
			if j != i {
				rest = append(rest, norms[j]...)
			}
		}
		if mw, ok := MannWhitney(rest, norms[i]); ok {
			st.VsRest = &mw
			if mw.PValue < p.PValue {
				if mw.ProbSuperiority > 0.5 {
					st.Direction = "up"
					st.Flags = append(st.Flags, Flag{Code: "AGE_GROUP_HIGHER", Level: "warn",
						Params: map[string]float64{"pValue": mw.PValue, "probSuperiority": round(mw.ProbSuperiority, 3)}})
				} else {
					st.Direction = "down"
					st.Flags = append(st.Flags, Flag{Code: "AGE_GROUP_LOWER", Level: "warn",
						Params: map[string]float64{"pValue": mw.PValue, "probSuperiority": round(mw.ProbSuperiority, 3)}})
				}
			}
		}
		if s.N > 0 && s.N < p.MinN {
			st.Flags = append(st.Flags, Flag{Code: "INSUFFICIENT_N", Level: "warn",
				Params: map[string]float64{"n": float64(s.N), "minN": float64(p.MinN)}})
		}
		res.Groups = append(res.Groups, st)
	}
	if kw, ok := KruskalWallis(norms); ok {
		res.KruskalWallis = &kw
		if kw.PValue < p.PValue {
			res.Flags = append(res.Flags, Flag{Code: "AGE_GROUPS_DIFFER", Level: "info",
				Params: map[string]float64{"h": round(kw.H, 2), "pValue": kw.PValue}})
		}
	}
	// Однонаправленное смещение во всех диапазонах — признак систематической ошибки системы,
	// а не популяционной особенности одной группы.
	up, down, considered := 0, 0, 0
	for _, g := range res.Groups {
		if g.N < p.MinN {
			continue
		}
		considered++
		if g.BiasIndex >= p.BiasIndexThreshold {
			up++
		} else if g.BiasIndex <= -p.BiasIndexThreshold {
			down++
		}
	}
	if considered >= 2 && up == considered {
		res.Flags = append(res.Flags, Flag{Code: "ALL_GROUPS_BIAS_HIGH", Level: "alert",
			Params: map[string]float64{"groups": float64(considered)}})
	} else if considered >= 2 && down == considered {
		res.Flags = append(res.Flags, Flag{Code: "ALL_GROUPS_BIAS_LOW", Level: "alert",
			Params: map[string]float64{"groups": float64(considered)}})
	}
	return res
}
