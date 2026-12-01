package stats

import (
	"math"
	"testing"
)

func f(v float64) *float64 { return &v }

func near(a, b, eps float64) bool { return math.Abs(a-b) <= eps }

func mkObs(vals []float64, lo, hi float64) []Observation {
	out := make([]Observation, len(vals))
	for i, v := range vals {
		st := "normal"
		if v > hi {
			st = "high"
		} else if v < lo {
			st = "low"
		}
		out[i] = Observation{Date: "2026-11-2" + string(rune('0'+i%5)), Value: v, NormLow: f(lo), NormHigh: f(hi), Status: st}
	}
	return out
}

func TestQuantileMedian(t *testing.T) {
	if m := Median([]float64{3, 1, 2}); m != 2 {
		t.Fatalf("median=%v", m)
	}
	if m := Median([]float64{4, 1, 2, 3}); m != 2.5 {
		t.Fatalf("median=%v", m)
	}
}

func TestDescribeBias(t *testing.T) {
	vals := []float64{}
	for i := 0; i < 40; i++ {
		vals = append(vals, 3+float64(i%10)*0.1) // всё выше нормы 0.35–2.6
	}
	s := Describe(mkObs(vals, 0.35, 2.6), DefaultParams())
	if s.N != 40 || s.High != 40 || !near(s.BiasIndex, 100, 1e-9) {
		t.Fatalf("unexpected %+v", s)
	}
	found := false
	for _, fl := range s.Flags {
		if fl.Code == "BIAS_HIGH" && fl.Level == "alert" {
			found = true
		}
	}
	if !found {
		t.Fatalf("BIAS_HIGH alert flag expected, got %+v", s.Flags)
	}
	if s.NormMedian == nil || *s.NormMedian <= 100 {
		t.Fatalf("normMedian should be >100, got %v", s.NormMedian)
	}
	if len(s.ByDate) != 5 {
		t.Fatalf("byDate=%d", len(s.ByDate))
	}
}

func TestDescribeEmpty(t *testing.T) {
	s := Describe(nil, DefaultParams())
	if s.N != 0 || len(s.Flags) != 1 || s.Flags[0].Code != "NO_DATA" {
		t.Fatalf("%+v", s)
	}
}

func TestMannWhitneyShift(t *testing.T) {
	a, b := []float64{}, []float64{}
	for i := 0; i < 50; i++ {
		a = append(a, float64(i))
		b = append(b, float64(i)+15)
	}
	r, ok := MannWhitney(a, b)
	if !ok || r.PValue > 0.01 || r.ProbSuperiority <= 0.5 {
		t.Fatalf("expected significant up shift %+v", r)
	}
	r2, _ := MannWhitney(a, a)
	if r2.PValue < 0.9 {
		t.Fatalf("identical samples p=%v", r2.PValue)
	}
	hl, ok := HodgesLehmann(a, b)
	if !ok || hl != 15 {
		t.Fatalf("HL=%v", hl)
	}
}

func TestChiSquareSF(t *testing.T) {
	// критические значения: χ²(1)=3.841 → 0.05; χ²(5)=11.07 → 0.05
	if p := ChiSquareSF(3.841, 1); !near(p, 0.05, 0.001) {
		t.Fatalf("p=%v", p)
	}
	if p := ChiSquareSF(11.07, 5); !near(p, 0.05, 0.001) {
		t.Fatalf("p=%v", p)
	}
}

func TestKruskalWallis(t *testing.T) {
	g1 := []float64{1, 2, 3, 4, 5, 6}
	g2 := []float64{11, 12, 13, 14, 15, 16}
	g3 := []float64{21, 22, 23, 24, 25, 26}
	r, ok := KruskalWallis([][]float64{g1, g2, g3})
	if !ok || r.DF != 2 || r.PValue > 0.01 {
		t.Fatalf("%+v", r)
	}
}

func TestCompareShiftUp(t *testing.T) {
	a, b := []float64{}, []float64{}
	for i := 0; i < 60; i++ {
		a = append(a, 1.0+float64(i%20)*0.05)
		b = append(b, 1.3+float64(i%20)*0.05)
	}
	c := Compare(mkObs(a, 0.35, 2.6), mkObs(b, 0.35, 2.6), DefaultParams())
	if !c.Significant || c.Direction != "up" {
		t.Fatalf("%+v", c)
	}
	has := false
	for _, fl := range c.Flags {
		if fl.Code == "SHIFT_UP" {
			has = true
		}
	}
	if !has {
		t.Fatalf("SHIFT_UP expected %+v", c.Flags)
	}
}

func TestAgeGroupsAllHigh(t *testing.T) {
	mk := func(base float64) []Observation {
		v := []float64{}
		for i := 0; i < 35; i++ {
			v = append(v, base+float64(i%7)*0.1)
		}
		return mkObs(v, 0.35, 2.6)
	}
	r := CompareAgeGroups([]AgeGroupInput{{Code: "A", Obs: mk(3)}, {Code: "B", Obs: mk(3.5)}}, DefaultParams())
	has := false
	for _, fl := range r.Flags {
		if fl.Code == "ALL_GROUPS_BIAS_HIGH" {
			has = true
		}
	}
	if !has || len(r.Groups) != 2 {
		t.Fatalf("%+v", r)
	}
}

func TestTrendDetectsShift(t *testing.T) {
	in := []TrendInput{}
	meds := []float64{10, 10.2, 9.9, 10.1, 10, 10.1, 11.5, 11.6, 11.7}
	for i, m := range meds {
		in = append(in, TrendInput{ReportID: int64(i + 1), N: 100, Median: m})
	}
	r := AnalyzeTrend(in, DefaultParams())
	if r.BaselineN != 4 {
		t.Fatalf("baselineN=%d", r.BaselineN)
	}
	last := r.Points[len(r.Points)-1]
	if len(last.Violations) == 0 {
		t.Fatalf("violations expected, got %+v", last)
	}
	if len(r.Flags) == 0 || r.Flags[0].Code != "TREND_ALERT_UP" {
		t.Fatalf("flags %+v", r.Flags)
	}
	// стабильная точка без нарушений
	if len(r.Points[4].Violations) != 0 {
		t.Fatalf("point 5 should be stable: %+v", r.Points[4])
	}
}

func TestTrendNoBaseline(t *testing.T) {
	r := AnalyzeTrend([]TrendInput{{N: 100, Median: 1}}, DefaultParams())
	if len(r.Flags) != 1 || r.Flags[0].Code != "TREND_NO_BASELINE" {
		t.Fatalf("%+v", r.Flags)
	}
}

func TestOutlierFilterIQRAndMAD(t *testing.T) {
	vals := []float64{5, 5.1, 4.9, 5.2, 4.8, 5.0, 5.1, 4.95, 5.05, 50}
	for _, m := range []string{"iqr", "mad"} {
		s := Describe(mkObs(vals, 4, 6), Params{MinN: 1, OutlierMethod: m})
		if s.FilteredN != 1 || s.N != 9 || s.Max >= 50 {
			t.Fatalf("%s: filteredN=%d n=%d max=%v", m, s.FilteredN, s.N, s.Max)
		}
		if s.FilterHigh == nil || *s.FilterHigh >= 50 {
			t.Fatalf("%s: bad bounds", m)
		}
	}
	s := Describe(mkObs(vals, 4, 6), Params{MinN: 1})
	if s.FilteredN != 0 || s.N != 10 {
		t.Fatalf("none: filteredN=%d n=%d", s.FilteredN, s.N)
	}
}

func TestMovingMedianAndExcluded(t *testing.T) {
	var obs []Observation
	add := func(d string, vs ...float64) {
		for _, v := range vs {
			obs = append(obs, Observation{Date: d, Value: v})
		}
	}
	add("2026-11-01", 1, 1)
	add("2026-11-02", 10, 10)
	add("2026-11-03", 2)
	add("2026-11-04", 3, 3)
	add("2026-11-05", 4, 4)
	s := Describe(obs, Params{MinN: 1, MinDailyN: 2})
	if len(s.ByDate) != 5 || !s.ByDate[2].Excluded || s.ByDate[0].Excluded {
		t.Fatalf("excluded flags wrong: %+v", s.ByDate)
	}
	// неисключённые медианы: 1, 10, 3, 4 → скользящие: -, 3, 4, -
	if s.ByDate[0].MovingMedian != nil || s.ByDate[4].MovingMedian != nil || s.ByDate[2].MovingMedian != nil {
		t.Fatal("moving median should be nil on edges/excluded")
	}
	if *s.ByDate[1].MovingMedian != 3 || *s.ByDate[3].MovingMedian != 4 {
		t.Fatalf("moving median: %v %v", *s.ByDate[1].MovingMedian, *s.ByDate[3].MovingMedian)
	}
	if got := DropSparseDays(obs, 2); len(got) != 8 {
		t.Fatalf("DropSparseDays: %d", len(got))
	}
}

func TestByEquipment(t *testing.T) {
	var obs []Observation
	add := func(id int64, name string, st string, vs ...float64) {
		for _, v := range vs {
			obs = append(obs, Observation{Date: "2026-11-25", Value: v, Status: st, Equipment: name, EquipmentID: id})
		}
	}
	add(1, "BS800", "normal", 4, 5, 6)
	add(1, "BS800", "high", 7)
	add(2, "BS800", "low", 1, 2) // то же название, другой прибор
	add(0, "Old", "normal", 10)  // старый формат: только название
	add(0, "", "", 3)            // анализатор не указан
	s := Describe(obs, Params{})
	if len(s.ByEquipment) != 4 {
		t.Fatalf("groups=%d", len(s.ByEquipment))
	}
	e := s.ByEquipment[0]
	if e.Key != "id:1" || e.N != 4 || e.Median != 5.5 || e.Mean != 5.5 || e.PctHigh != 25 || e.BiasIndex != 25 || e.Label != "BS800 (id 1)" {
		t.Fatalf("bad id1: %+v", e)
	}
	if e.MedianDiff != 5.5-s.Median || e.MedianDiffPct == nil {
		t.Fatalf("bad diff: %+v (overall %v)", e, s.Median)
	}
	if s.ByEquipment[1].Label != "BS800 (id 2)" || s.ByEquipment[1].PctLow != 100 {
		t.Fatalf("bad id2: %+v", s.ByEquipment[1])
	}
	labels := map[string]string{}
	for _, g := range s.ByEquipment {
		labels[g.Key] = g.Label
	}
	if labels["name:Old"] != "Old" || labels[""] != "" {
		t.Fatalf("labels=%v", labels)
	}
	// старые наблюдения без анализатора — разбивки нет
	if Describe([]Observation{{Value: 1}, {Value: 2}}, Params{}).ByEquipment != nil {
		t.Fatal("expected nil ByEquipment")
	}
}
