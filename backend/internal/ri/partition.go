package ri

import (
	"math"
	"sort"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/stats"
)

// Пороги критериев деления.
const (
	alphaSplit   = 0.05
	cohenDLimit  = 0.4 // Lahti: Cohen's d ≥ 0,4 — клинически значимое различие
	sdrLimit     = 0.4 // SDR (Ichihara) ≥ 0,4 — делить
	hbSDRatio    = 1.5 // Harris–Boyd: отношение SD > 1,5 — делить
	lahtiLowPct  = 0.9 // Lahti: доля за общей границей < 0,9% или > 4,1% — делить
	lahtiHighPct = 4.1
)

// PairTest — сравнение двух возрастных групп (соседних или любых).
type PairTest struct {
	A        string `json:"a"`
	B        string `json:"b"`
	Adjacent bool   `json:"adjacent"`
	DunnZ    Num    `json:"dunnZ"`
	DunnP    Num    `json:"dunnP"` // с поправкой Холма
	CohenD   Num    `json:"cohenD"`
	HBZ      Num    `json:"hbZ"`      // Harris–Boyd: z
	HBZCrit  Num    `json:"hbZCrit"`  // z* = 3·√(n̄/120)
	SDRatio  Num    `json:"sdRatio"`  // отношение большего SD к меньшему
	HBSplit  bool   `json:"hbSplit"`  // критерий Harris–Boyd выполнен
	Split    bool   `json:"split"`    // рекомендация для пары (только для соседних)
	Decision string `json:"decision"` // split | merge
}

// LahtiGroup — доля значений группы за общими границами (P2,5/P97,5 объединённой выборки).
type LahtiGroup struct {
	Group    string `json:"group"`
	N        int    `json:"n"`
	PctBelow Num    `json:"pctBelow"`
	PctAbove Num    `json:"pctAbove"`
	Split    bool   `json:"split"`
	SmallN   bool   `json:"smallN"` // N < 120 — критерий малоинформативен
}

// Partition — итог проверки необходимости деления по возрасту.
type Partition struct {
	KW       *stats.KWResult `json:"kruskalWallis"`
	SDR      Num             `json:"sdr"`
	Pairs    []PairTest      `json:"pairs"`
	Lahti    []LahtiGroup    `json:"lahti"`
	Decision string          `json:"decision"` // split | merge
	Reasons  []string        `json:"reasons"`  // коды обоснования
}

type namedSample struct {
	label string
	vals  []float64
}

// partitionTest — критерии деления по группам (значения в исходной шкале; d, Harris–Boyd и SDR —
// на общей шкале Box-Cox объединённой выборки).
func partitionTest(groups []namedSample) *Partition {
	var gs []namedSample
	for _, g := range groups {
		if len(g.vals) >= 3 {
			gs = append(gs, g)
		}
	}
	if len(gs) < 2 {
		return nil
	}
	p := &Partition{Pairs: []PairTest{}, Lahti: []LahtiGroup{}, Reasons: []string{}}
	raw := make([][]float64, len(gs))
	var pooled []float64
	for i, g := range gs {
		raw[i] = g.vals
		pooled = append(pooled, g.vals...)
	}
	if kw, ok := stats.KruskalWallis(raw); ok && !math.IsNaN(kw.H) && !math.IsNaN(kw.PValue) {
		p.KW = &kw
	}
	bc := FitBoxCox(pooled)
	tr := make([][]float64, len(gs))
	for i := range gs {
		tr[i] = bc.Apply(gs[i].vals)
	}
	p.SDR = Num(sdr(tr))

	// Тест Данна (все пары) с поправкой Холма
	rk, tie, n := ranks(raw)
	N := float64(n)
	meanRank := make([]float64, len(gs))
	for i, r := range rk {
		var s float64
		for _, x := range r {
			s += x
		}
		meanRank[i] = s / float64(len(r))
	}
	type idx struct{ i, j int }
	var pairs []idx
	var praw []float64
	for i := 0; i < len(gs); i++ {
		for j := i + 1; j < len(gs); j++ {
			pairs = append(pairs, idx{i, j})
		}
	}
	zs := make([]float64, len(pairs))
	for k, pr := range pairs {
		se := math.Sqrt((N*(N+1)/12 - tie/(12*(N-1))) * (1/float64(len(raw[pr.i])) + 1/float64(len(raw[pr.j]))))
		z := (meanRank[pr.i] - meanRank[pr.j]) / se
		zs[k] = z
		praw = append(praw, 2*(1-normCDF(math.Abs(z))))
	}
	padj := holm(praw)

	anyAdjSplit := false
	for k, pr := range pairs {
		a, b := tr[pr.i], tr[pr.j]
		ma, sa := meanSD(a)
		mb, sb := meanSD(b)
		na, nb := float64(len(a)), float64(len(b))
		pooledSD := math.Sqrt(((na-1)*sa*sa + (nb-1)*sb*sb) / (na + nb - 2))
		d := math.Abs(ma-mb) / pooledSD
		hbz := math.Abs(ma-mb) / math.Sqrt(sa*sa/na+sb*sb/nb)
		hbc := 3 * math.Sqrt((na+nb)/240)
		ratio := math.Max(sa, sb) / math.Min(sa, sb)
		pt := PairTest{A: gs[pr.i].label, B: gs[pr.j].label, Adjacent: pr.j == pr.i+1,
			DunnZ: Num(zs[k]), DunnP: Num(padj[k]), CohenD: Num(d), HBZ: Num(hbz), HBZCrit: Num(hbc), SDRatio: Num(ratio)}
		pt.HBSplit = hbz > hbc || ratio > hbSDRatio
		pt.Split = padj[k] < alphaSplit && (d >= cohenDLimit || pt.HBSplit)
		pt.Decision = map[bool]string{true: "split", false: "merge"}[pt.Split]
		if pt.Adjacent && pt.Split {
			anyAdjSplit = true
		}
		p.Pairs = append(p.Pairs, pt)
	}

	// Lahti: доля за общими границами
	sp := sortedCopy(pooled)
	lo, hi := percentileRank(sp, 0.025), percentileRank(sp, 0.975)
	lahtiSplit := false
	for i, g := range gs {
		var below, above int
		for _, v := range raw[i] {
			if v < lo {
				below++
			} else if v > hi {
				above++
			}
		}
		nn := float64(len(raw[i]))
		pb, pa := 100*float64(below)/nn, 100*float64(above)/nn
		lg := LahtiGroup{Group: g.label, N: len(raw[i]), PctBelow: Num(pb), PctAbove: Num(pa), SmallN: len(raw[i]) < 120}
		lg.Split = pb < lahtiLowPct || pb > lahtiHighPct || pa < lahtiLowPct || pa > lahtiHighPct
		if lg.Split && !lg.SmallN {
			lahtiSplit = true
		}
		p.Lahti = append(p.Lahti, lg)
	}

	kwSig := p.KW != nil && p.KW.PValue < alphaSplit
	sdrSplit := float64(p.SDR) >= sdrLimit
	if kwSig {
		p.Reasons = append(p.Reasons, "kw_significant")
	} else {
		p.Reasons = append(p.Reasons, "kw_not_significant")
	}
	if sdrSplit {
		p.Reasons = append(p.Reasons, "sdr_high")
	} else {
		p.Reasons = append(p.Reasons, "sdr_low")
	}
	if anyAdjSplit {
		p.Reasons = append(p.Reasons, "pair_clinical")
	} else {
		p.Reasons = append(p.Reasons, "pair_not_clinical")
	}
	if lahtiSplit {
		p.Reasons = append(p.Reasons, "lahti_outside")
	}
	if kwSig && (sdrSplit || anyAdjSplit || lahtiSplit) {
		p.Decision = "split"
	} else {
		p.Decision = "merge"
	}
	return p
}

// sdr — отношение SD между группами к SD внутри групп (однофакторный дисперсионный анализ, Ichihara).
func sdr(groups [][]float64) float64 {
	var N, grand float64
	k := float64(len(groups))
	for _, g := range groups {
		for _, v := range g {
			grand += v
		}
		N += float64(len(g))
	}
	grand /= N
	var ssb, ssw, sumN2 float64
	for _, g := range groups {
		m, _ := meanSD(g)
		ng := float64(len(g))
		ssb += ng * (m - grand) * (m - grand)
		for _, v := range g {
			ssw += (v - m) * (v - m)
		}
		sumN2 += ng * ng
	}
	msb, msw := ssb/(k-1), ssw/(N-k)
	n0 := (N - sumN2/N) / (k - 1)
	if msw <= 0 || n0 <= 0 {
		return math.NaN()
	}
	vb := (msb - msw) / n0
	if vb < 0 {
		vb = 0
	}
	return math.Sqrt(vb) / math.Sqrt(msw)
}

// holm — поправка Холма–Бонферрони на множественные сравнения.
func holm(p []float64) []float64 {
	m := len(p)
	idx := make([]int, m)
	for i := range idx {
		idx[i] = i
	}
	sort.Slice(idx, func(a, b int) bool { return p[idx[a]] < p[idx[b]] })
	out := make([]float64, m)
	prev := 0.0
	for r, i := range idx {
		v := math.Min(1, float64(m-r)*p[i])
		if v < prev {
			v = prev
		}
		out[i], prev = v, v
	}
	return out
}
