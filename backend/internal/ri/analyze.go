package ri

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/lis"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/stats"
)

// AgeGroup — возрастная группа исследования (границы включительно).
type AgeGroup struct {
	Min   int    `json:"min"`
	Max   int    `json:"max"`
	Label string `json:"label"`
	// Границы РИ производителя (необязательно; можно задать одну или обе).
	// Если граница задана, широкое отсечение по этой стороне считается от неё, а не от нормы ЛИС,
	// и в результат добавляется сравнение с производителем (GroupResult.Manuf).
	ManufLow  *float64 `json:"manufLow,omitempty"`
	ManufHigh *float64 `json:"manufHigh,omitempty"`
}

// HasManuf — задана хотя бы одна граница производителя.
func (g AgeGroup) HasManuf() bool { return g.ManufLow != nil || g.ManufHigh != nil }

// ValidateManuf проверяет границы производителя: конечные, ≥ 0; если заданы обе — low < high.
// Возвращает машинный код ошибки или "".
func (g AgeGroup) ValidateManuf() string {
	for _, v := range []*float64{g.ManufLow, g.ManufHigh} {
		if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0) || *v < 0) {
			return "bad_manuf_ref"
		}
	}
	if g.ManufLow != nil && g.ManufHigh != nil && *g.ManufLow >= *g.ManufHigh {
		return "bad_manuf_ref"
	}
	return ""
}

// Name — подпись группы (label или «min–max»).
func (g AgeGroup) Name() string {
	if strings.TrimSpace(g.Label) != "" {
		return strings.TrimSpace(g.Label)
	}
	return fmt.Sprintf("%d–%d", g.Min, g.Max)
}

// Obs — одно значение из ЛИС.
type Obs struct {
	Age      int
	Value    float64
	NormLow  *float64
	NormHigh *float64
	Analyzer string // "" = не указан
	Unit     string
}

// Params — настройки расчёта.
type Params struct {
	CutFactor float64 `json:"cutFactor"` // широкое отсечение: > k·normHigh и < normLow/k (по умолчанию 3)
	Bootstrap int     `json:"bootstrap"` // число повторов бутстрэпа (по умолчанию 2000)
	Seed      int64   `json:"seed"`      // зерно генератора (по умолчанию 42)
	MinN      int     `json:"minN"`      // минимум значений для расчёта (по умолчанию 40)
}

// Normalize подставляет значения по умолчанию.
func (p Params) Normalize() Params {
	if p.CutFactor <= 1 {
		p.CutFactor = 3
	}
	if p.Bootstrap <= 0 {
		p.Bootstrap = 2000
	}
	if p.Bootstrap > 10000 {
		p.Bootstrap = 10000
	}
	if p.Seed == 0 {
		p.Seed = 42
	}
	if p.MinN < 20 {
		p.MinN = 40
	}
	return p
}

// Warning — предупреждение (код переводится в интерфейсе: ri.warn.<code>).
type Warning struct {
	Level  string         `json:"level"` // info | warn | alert
	Code   string         `json:"code"`
	Group  string         `json:"group,omitempty"`
	Params map[string]any `json:"params,omitempty"`
}

// LISNorm — норма ЛИС по выборке группы.
type LISNorm struct {
	Low     Num  `json:"low"`    // медиана normLow
	High    Num  `json:"high"`   // медиана normHigh
	Spread  bool `json:"spread"` // нормы в выборке различаются > 1%
	NoNormN int  `json:"noNormN"`
}

// LISCompare — сравнение расчётного РИ с нормой ЛИС (первичная цель).
type LISCompare struct {
	BiasLow          Num    `json:"biasLow"`  // P2,5 − normLow
	BiasHigh         Num    `json:"biasHigh"` // P97,5 − normHigh
	NAboveHigh       int    `json:"nAboveHigh"`
	NBelowLow        int    `json:"nBelowLow"`
	PctAboveHigh     Num    `json:"pctAboveHigh"` // % значений выше normHigh (до отсечения), ожидается ≈2,5%
	PctBelowLow      Num    `json:"pctBelowLow"`
	Chi2             Num    `json:"chi2"` // χ² одной пропорции: H0 доля выше normHigh = 2,5%
	PValue           Num    `json:"pValue"`
	PctAboveCalcHigh Num    `json:"pctAboveCalcHigh"` // % выше расчётного P97,5 (контроль ≈2,5%)
	Conclusion       string `json:"conclusion"`       // верхняя граница: lis_too_low | lis_too_high | agrees | insufficient | no_norm
	ConclusionLow    string `json:"conclusionLow"`    // нижняя граница: то же
}

// ManufCompare — сравнение расчётного РИ с границами производителя (дополнительно к LISCompare).
// Доли считаются по всем значениям группы до широкого отсечения; χ² — для верхней границы (H0: 2,5%).
type ManufCompare struct {
	Low           Num    `json:"low"`      // граница производителя (NaN → null, если не задана)
	High          Num    `json:"high"`     //
	BiasLow       Num    `json:"biasLow"`  // P2,5 − manufLow
	BiasHigh      Num    `json:"biasHigh"` // P97,5 − manufHigh
	NAboveHigh    int    `json:"nAboveHigh"`
	NBelowLow     int    `json:"nBelowLow"`
	PctAboveHigh  Num    `json:"pctAboveHigh"`
	PctBelowLow   Num    `json:"pctBelowLow"`
	Chi2          Num    `json:"chi2"`
	PValue        Num    `json:"pValue"`
	Conclusion    string `json:"conclusion"`    // верхняя: manuf_too_low | manuf_too_high | agrees | insufficient | no_norm
	ConclusionLow string `json:"conclusionLow"` // нижняя: то же
}

// GroupResult — результат по возрастной группе.
type GroupResult struct {
	Label        string         `json:"label"`
	Min          int            `json:"min"`
	Max          int            `json:"max"`
	Unit         string         `json:"unit"`
	NRaw         int            `json:"nRaw"` // всего значений
	NCut         int            `json:"nCut"` // исключено широким отсечением
	N            int            `json:"n"`    // использовано в расчёте
	Median       Num            `json:"median"`
	Mean         Num            `json:"mean"`
	SD           Num            `json:"sd"`
	Insufficient bool           `json:"insufficient"` // N < MinN — РИ не считается
	LIS          LISNorm        `json:"lis"`
	Nonparam     *Nonparametric `json:"nonparametric"`
	Parametric   *Parametric    `json:"parametric"`
	Compare      LISCompare     `json:"compare"`
	Manuf        *ManufCompare  `json:"manuf"`        // nil — границы производителя не заданы
	CutLowBasis  string         `json:"cutLowBasis"`  // от чего считалось нижнее отсечение: manuf | lis | none
	CutHighBasis string         `json:"cutHighBasis"` // то же для верхнего
}

// SetResult — результат по одному анализатору (результаты разных анализаторов не смешиваются).
type SetResult struct {
	Analyzer  string        `json:"analyzer"` // "" = не указан
	NRaw      int           `json:"nRaw"`
	Groups    []GroupResult `json:"groups"`
	Partition *Partition    `json:"partition"`
	TML       *TMLResult    `json:"tml"`
	Warnings  []Warning     `json:"warnings"`
}

// Result — полный результат исследования.
type Result struct {
	Params    Params      `json:"params"`
	TotalN    int         `json:"totalN"`
	Analyzers []string    `json:"analyzers"`
	Sets      []SetResult `json:"sets"`
	Warnings  []Warning   `json:"warnings"`
}

// Input — данные для расчёта.
type Input struct {
	Groups   []AgeGroup
	Obs      []Obs
	Analyzer string // фильтр: только этот анализатор ("" = все, по каждому отдельно)
	Params   Params
}

// Analyze — полный расчёт РИ-1 и РИ-2.
func Analyze(in Input) Result {
	p := in.Params.Normalize()
	res := Result{Params: p, TotalN: len(in.Obs), Analyzers: []string{}, Sets: []SetResult{}, Warnings: []Warning{
		{Level: "info", Code: "pregnancy_not_excluded"},
		{Level: "info", Code: "repeats_not_excluded"},
	}}
	filter := strings.TrimSpace(in.Analyzer)
	bySet := map[string][]Obs{}
	for _, o := range in.Obs {
		a := strings.TrimSpace(o.Analyzer)
		if filter != "" && !strings.EqualFold(a, filter) {
			continue
		}
		bySet[a] = append(bySet[a], o)
	}
	keys := make([]string, 0, len(bySet))
	for k := range bySet {
		keys = append(keys, k)
	}
	sort.Strings(keys) // "" (не указан) — первым
	for _, k := range keys {
		if k != "" {
			res.Analyzers = append(res.Analyzers, k)
		}
	}
	if _, ok := bySet[""]; ok {
		res.Warnings = append(res.Warnings, Warning{Level: "warn", Code: "analyzer_missing", Params: map[string]any{"n": len(bySet[""])}})
	}
	if len(res.Analyzers) > 1 {
		res.Warnings = append(res.Warnings, Warning{Level: "info", Code: "multiple_analyzers", Params: map[string]any{"n": len(res.Analyzers)}})
	}
	if filter != "" && len(bySet) == 0 {
		res.Warnings = append(res.Warnings, Warning{Level: "alert", Code: "analyzer_not_found", Params: map[string]any{"analyzer": filter}})
	}
	if len(in.Obs) == 0 {
		res.Warnings = append(res.Warnings, Warning{Level: "alert", Code: "no_data"})
	}
	for i, k := range keys {
		res.Sets = append(res.Sets, analyzeSet(k, bySet[k], in.Groups, p, int64(i)))
	}
	return res
}

func analyzeSet(analyzer string, obs []Obs, groups []AgeGroup, p Params, seedOff int64) SetResult {
	set := SetResult{Analyzer: analyzer, NRaw: len(obs), Groups: []GroupResult{}, Warnings: []Warning{}}
	var samples []namedSample
	var pooled []float64
	var pooledAbove, pooledNormN int
	for gi, g := range groups {
		var gobs []Obs
		for _, o := range obs {
			if o.Age >= g.Min && o.Age <= g.Max {
				gobs = append(gobs, o)
			}
		}
		gr, vals, w := analyzeGroup(g, gobs, p, p.Seed+seedOff*1000+int64(gi))
		set.Groups = append(set.Groups, gr)
		set.Warnings = append(set.Warnings, w...)
		samples = append(samples, namedSample{label: gr.Label, vals: vals})
		pooled = append(pooled, vals...)
		pooledAbove += gr.Compare.NAboveHigh
		if !math.IsNaN(float64(gr.LIS.High)) {
			pooledNormN += gr.NRaw - gr.LIS.NoNormN
		}
	}
	if len(groups) >= 2 {
		set.Partition = partitionTest(samples)
		if set.Partition == nil {
			set.Warnings = append(set.Warnings, Warning{Level: "info", Code: "partition_skipped"})
		}
	}
	// РИ-2: косвенный метод на объединённой выборке
	n := len(pooled)
	if n < 400 {
		set.Warnings = append(set.Warnings, Warning{Level: "warn", Code: "tml_small_n", Params: map[string]any{"n": n}})
	}
	set.TML = TML(pooled)
	share := 0.0
	if pooledNormN > 0 {
		share = 100 * float64(pooledAbove) / float64(pooledNormN)
	}
	if set.TML == nil {
		set.Warnings = append(set.Warnings, Warning{Level: "warn", Code: "tml_skipped", Params: map[string]any{"n": n}})
	} else {
		if math.IsNaN(float64(set.TML.Mu)) || set.TML.DF == 0 {
			set.TML.Suitable = false
			set.Warnings = append(set.Warnings, Warning{Level: "warn", Code: "tml_failed"})
		}
		if share > 50 {
			set.TML.Suitable = false
			set.Warnings = append(set.Warnings, Warning{Level: "alert", Code: "tml_unsuitable_share", Params: map[string]any{"pct": round1(share)}})
		}
		if n < 400 {
			set.TML.Suitable = false
		}
		if s := float64(set.TML.HealthyShare); set.TML.Suitable && s > 0 && s < 0.6 {
			set.Warnings = append(set.Warnings, Warning{Level: "warn", Code: "tml_low_healthy", Params: map[string]any{"pct": round1(100 * s)}})
		}
	}
	return set
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// normSummary — медиана норм ЛИС и признак расхождения > 1%.
func normSummary(xs []float64) (float64, bool) {
	if len(xs) == 0 {
		return math.NaN(), false
	}
	s := sortedCopy(xs)
	m := quantile7(s, 0.5)
	spread := false
	if m != 0 {
		spread = (s[len(s)-1]-s[0])/math.Abs(m) > 0.01
	} else {
		spread = s[len(s)-1] != s[0]
	}
	return m, spread
}

func analyzeGroup(g AgeGroup, obs []Obs, p Params, seed int64) (GroupResult, []float64, []Warning) {
	gr := GroupResult{Label: g.Name(), Min: g.Min, Max: g.Max, NRaw: len(obs)}
	var ws []Warning
	warn := func(level, code string, params map[string]any) {
		ws = append(ws, Warning{Level: level, Code: code, Group: gr.Label, Params: params})
	}
	var lows, highs []float64
	for _, o := range obs {
		if gr.Unit == "" && o.Unit != "" {
			gr.Unit = strings.TrimSpace(o.Unit)
		}
		if o.NormLow != nil {
			lows = append(lows, *o.NormLow)
		}
		if o.NormHigh != nil {
			highs = append(highs, *o.NormHigh)
		}
		if o.NormLow == nil && o.NormHigh == nil {
			gr.LIS.NoNormN++
		}
	}
	nl, sl := normSummary(lows)
	nh, sh := normSummary(highs)
	gr.LIS.Low, gr.LIS.High, gr.LIS.Spread = Num(nl), Num(nh), sl || sh
	if gr.LIS.Spread {
		warn("warn", "lis_norm_spread", nil)
	}

	// Сравнение с нормой: доли за границами ЛИС (до отсечения, по нормам каждого значения)
	cmp := &gr.Compare
	var nNorm, nNormLow int
	for _, o := range obs {
		if o.NormHigh != nil {
			nNorm++
			if o.Value > *o.NormHigh {
				cmp.NAboveHigh++
			}
		}
		if o.NormLow != nil {
			nNormLow++
			if o.Value < *o.NormLow {
				cmp.NBelowLow++
			}
		}
	}
	cmp.PctAboveHigh, cmp.PctBelowLow = Num(math.NaN()), Num(math.NaN())
	cmp.Chi2, cmp.PValue = Num(math.NaN()), Num(math.NaN())
	if nNorm > 0 {
		pa := 100 * float64(cmp.NAboveHigh) / float64(nNorm)
		cmp.PctAboveHigh = Num(pa)
		e := 0.025 * float64(nNorm)
		o := float64(cmp.NAboveHigh)
		chi := (o-e)*(o-e)/e + (o-e)*(o-e)/(float64(nNorm)-e)
		cmp.Chi2, cmp.PValue = Num(chi), Num(stats.ChiSquareSF(chi, 1))
		if pa > 50 {
			warn("alert", "lis_high_share", map[string]any{"pct": round1(pa)})
		}
	}
	if nNormLow > 0 {
		cmp.PctBelowLow = Num(100 * float64(cmp.NBelowLow) / float64(nNormLow))
	}

	// Сравнение с производителем (до отсечения)
	if g.HasManuf() {
		gr.Manuf = manufShares(g, obs)
	}

	// Широкое предварительное отсечение явной патологии: от границ производителя, если заданы, иначе от нормы ЛИС
	cutLow, cutHigh := nl, nh
	gr.CutLowBasis, gr.CutHighBasis = "lis", "lis"
	if g.ManufLow != nil {
		cutLow, gr.CutLowBasis = *g.ManufLow, "manuf"
	} else if math.IsNaN(nl) {
		gr.CutLowBasis = "none"
	}
	if g.ManufHigh != nil {
		cutHigh, gr.CutHighBasis = *g.ManufHigh, "manuf"
	} else if math.IsNaN(nh) {
		gr.CutHighBasis = "none"
	}
	vals := make([]float64, 0, len(obs))
	for _, o := range obs {
		if !math.IsNaN(cutHigh) && o.Value > p.CutFactor*cutHigh {
			gr.NCut++
			continue
		}
		if !math.IsNaN(cutLow) && cutLow > 0 && o.Value < cutLow/p.CutFactor {
			gr.NCut++
			continue
		}
		vals = append(vals, o.Value)
	}
	gr.N = len(vals)
	if gr.NCut > 0 {
		warn("info", "precut", map[string]any{"n": gr.NCut, "k": p.CutFactor})
	}
	m, sd := meanSD(vals)
	gr.Mean, gr.SD, gr.Median = Num(m), Num(sd), Num(math.NaN())
	if len(vals) > 0 {
		gr.Median = Num(median(vals))
	}
	cmp.BiasLow, cmp.BiasHigh, cmp.PctAboveCalcHigh = Num(math.NaN()), Num(math.NaN()), Num(math.NaN())
	cmp.Conclusion, cmp.ConclusionLow = "insufficient", "insufficient"
	if math.IsNaN(nh) {
		cmp.Conclusion = "no_norm"
	}
	if math.IsNaN(nl) {
		cmp.ConclusionLow = "no_norm"
	}
	if gr.N < p.MinN {
		gr.Insufficient = true
		warn("alert", "insufficient", map[string]any{"n": gr.N, "min": p.MinN})
		return gr, vals, ws
	}
	if gr.N < 120 {
		warn("warn", "small_n", map[string]any{"n": gr.N})
	}
	np := NonparametricRI(vals, p.Bootstrap, seed)
	gr.Nonparam = &np
	if !np.Reliable {
		warn("warn", "ci_unreliable", map[string]any{"ratio": Num(math.Round(float64(np.CIRatio)*100) / 100)})
	}
	par := ParametricRI(vals)
	gr.Parametric = &par
	if !par.Normal {
		warn("warn", "nonnormal", map[string]any{"p": par.ADP})
	}
	var above int
	for _, v := range vals {
		if v > float64(np.High) {
			above++
		}
	}
	cmp.PctAboveCalcHigh = Num(100 * float64(above) / float64(len(vals)))
	if !math.IsNaN(nh) {
		cmp.BiasHigh = Num(float64(np.High) - nh)
		cmp.Conclusion = conclusion(nh, np.HighCI)
	}
	if !math.IsNaN(nl) {
		cmp.BiasLow = Num(float64(np.Low) - nl)
		cmp.ConclusionLow = conclusion(nl, np.LowCI)
	}
	if mc := gr.Manuf; mc != nil {
		if g.ManufHigh != nil {
			mc.BiasHigh = Num(float64(np.High) - *g.ManufHigh)
			mc.Conclusion = manufConclusion(conclusion(*g.ManufHigh, np.HighCI))
		}
		if g.ManufLow != nil {
			mc.BiasLow = Num(float64(np.Low) - *g.ManufLow)
			mc.ConclusionLow = manufConclusion(conclusion(*g.ManufLow, np.LowCI))
		}
	}
	return gr, vals, ws
}

// manufShares — доли значений за границами производителя (до отсечения) и χ² для верхней границы.
// Смещения и выводы заполняются после расчёта РИ (по умолчанию insufficient / no_norm).
func manufShares(g AgeGroup, obs []Obs) *ManufCompare {
	nan := Num(math.NaN())
	mc := &ManufCompare{Low: nan, High: nan, BiasLow: nan, BiasHigh: nan, PctAboveHigh: nan, PctBelowLow: nan, Chi2: nan, PValue: nan,
		Conclusion: "no_norm", ConclusionLow: "no_norm"}
	n := len(obs)
	if g.ManufHigh != nil {
		mc.High, mc.Conclusion = Num(*g.ManufHigh), "insufficient"
		for _, o := range obs {
			if o.Value > *g.ManufHigh {
				mc.NAboveHigh++
			}
		}
		if n > 0 {
			mc.PctAboveHigh = Num(100 * float64(mc.NAboveHigh) / float64(n))
			e := 0.025 * float64(n)
			o := float64(mc.NAboveHigh)
			chi := (o-e)*(o-e)/e + (o-e)*(o-e)/(float64(n)-e)
			mc.Chi2, mc.PValue = Num(chi), Num(stats.ChiSquareSF(chi, 1))
		}
	}
	if g.ManufLow != nil {
		mc.Low, mc.ConclusionLow = Num(*g.ManufLow), "insufficient"
		for _, o := range obs {
			if o.Value < *g.ManufLow {
				mc.NBelowLow++
			}
		}
		if n > 0 {
			mc.PctBelowLow = Num(100 * float64(mc.NBelowLow) / float64(n))
		}
	}
	return mc
}

// manufConclusion переводит код вывода сравнения с ЛИС в код для производителя.
func manufConclusion(c string) string {
	switch c {
	case "lis_too_low":
		return "manuf_too_low"
	case "lis_too_high":
		return "manuf_too_high"
	}
	return c
}

// conclusion — вывод по границе: норма ЛИС ниже 90% ДИ расчётной — «занижена», выше — «завышена».
func conclusion(norm float64, ci [2]Num) string {
	lo, hi := float64(ci[0]), float64(ci[1])
	switch {
	case math.IsNaN(lo) || math.IsNaN(hi):
		return "insufficient"
	case norm < lo:
		return "lis_too_low"
	case norm > hi:
		return "lis_too_high"
	default:
		return "agrees"
	}
}

// FromLIS преобразует значения ответа KVAPI (значения без числа пропускаются).
func FromLIS(vs []lis.Value) []Obs {
	out := make([]Obs, 0, len(vs))
	for _, v := range vs {
		if v.Value == nil || math.IsNaN(*v.Value) {
			continue
		}
		o := Obs{Age: v.Age, Value: *v.Value, NormLow: v.NormLow, NormHigh: v.NormHigh, Unit: v.Unit}
		o.Analyzer = v.EquipmentName() // equipment (текущий KVAPI) или analyzer (старый формат)
		out = append(out, o)
	}
	return out
}
