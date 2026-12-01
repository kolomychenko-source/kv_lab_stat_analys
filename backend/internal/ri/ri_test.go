package ri

import (
	"encoding/json"
	"math"
	"math/rand"
	"os"
	"testing"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/lis"
)

// Логнормальное распределение: ln X ~ N(1; 0,4²). Истинные P2,5/P97,5 = exp(1 ∓ 1,96·0,4).
const lnMu, lnSigma = 1.0, 0.4

var trueLow, trueHigh = math.Exp(lnMu - z975*lnSigma), math.Exp(lnMu + z975*lnSigma)

func lognormal(n int, seed int64) []float64 {
	r := rand.New(rand.NewSource(seed))
	out := make([]float64, n)
	for i := range out {
		out[i] = math.Exp(lnMu + lnSigma*r.NormFloat64())
	}
	return out
}

func within(t *testing.T, name string, got, want, tol float64) {
	t.Helper()
	if math.IsNaN(got) || math.Abs(got-want)/want > tol {
		t.Errorf("%s = %.4f, ожидается %.4f ± %.0f%%", name, got, want, tol*100)
	} else {
		t.Logf("%s = %.4f (истинное %.4f, откл. %+.1f%%)", name, got, want, 100*(got-want)/want)
	}
}

// Синтетика: 10 повторов по 1000 логнормальных значений. Средние по повторам
// расчётные границы должны попадать в ±5 % от истинных P2,5/P97,5 (проверка смещения);
// отдельный повтор — в ±12 % (выборочная ошибка перцентилей при n=1000 ≈ 3–4 % на 1σ).
func TestNonparametricAndBoxCoxLognormal(t *testing.T) {
	const reps = 10
	var npLo, npHi, bcLo, bcHi float64
	for rep := 0; rep < reps; rep++ {
		xs := lognormal(1000, int64(100+rep))
		np := NonparametricRI(xs, 500, 42)
		par := ParametricRI(xs)
		if par.Method != "boxcox" {
			t.Fatalf("метод = %s, ожидается boxcox", par.Method)
		}
		if math.Abs(float64(par.Lambda)) > 0.35 {
			t.Errorf("λ = %.3f, для логнормального ожидается ≈ 0", float64(par.Lambda))
		}
		if !(float64(np.LowCI[0]) <= float64(np.Low) && float64(np.Low) <= float64(np.LowCI[1])) {
			t.Errorf("P2,5 вне своего ДИ: %v %v", np.Low, np.LowCI)
		}
		within(t, "непарам. P2,5 (повтор)", float64(np.Low), trueLow, 0.12)
		within(t, "непарам. P97,5 (повтор)", float64(np.High), trueHigh, 0.12)
		within(t, "Box-Cox P2,5 (повтор)", float64(par.Low), trueLow, 0.12)
		within(t, "Box-Cox P97,5 (повтор)", float64(par.High), trueHigh, 0.12)
		npLo += float64(np.Low) / reps
		npHi += float64(np.High) / reps
		bcLo += float64(par.Low) / reps
		bcHi += float64(par.High) / reps
	}
	within(t, "непарам. P2,5 (среднее)", npLo, trueLow, 0.05)
	within(t, "непарам. P97,5 (среднее)", npHi, trueHigh, 0.05)
	within(t, "Box-Cox P2,5 (среднее)", bcLo, trueLow, 0.05)
	within(t, "Box-Cox P97,5 (среднее)", bcHi, trueHigh, 0.05)

	// После Box-Cox логнормальная выборка должна проходить тест нормальности
	par := ParametricRI(lognormal(1000, 7))
	if !par.Normal {
		t.Errorf("после Box-Cox распределение должно быть нормальным, p = %v", par.ADP)
	}
}

func TestHornPesceSmallSample(t *testing.T) {
	xs := lognormal(80, 3)
	par := ParametricRI(xs)
	if par.Method != "horn_pesce" {
		t.Fatalf("при N < 120 ожидается horn_pesce, получено %s", par.Method)
	}
	within(t, "Horn–Pesce P97,5", float64(par.High), trueHigh, 0.20)
}

func TestTMLWithPathology(t *testing.T) {
	healthy := lognormal(1000, 11)
	r := rand.New(rand.NewSource(5))
	// 20% «патологии»: сдвиг вправо
	for i := 0; i < 250; i++ {
		healthy = append(healthy, math.Exp(lnMu+0.9+0.35*r.NormFloat64()))
	}
	res := TML(healthy)
	if res == nil || !res.Suitable {
		t.Fatalf("TML не выполнен: %+v", res)
	}
	t.Logf("TML: λ=%.3f доля здоровых=%.2f окно=[%.2f; %.2f] χ²/df=%.2f кандидатов=%d",
		float64(res.Lambda), float64(res.HealthyShare), float64(res.WindowLow), float64(res.WindowHigh), float64(res.Chi2)/float64(res.DF), res.Candidates)
	within(t, "TML P2,5", float64(res.Low), trueLow, 0.10)
	within(t, "TML P97,5", float64(res.High), trueHigh, 0.10)
	if len(res.Histogram) == 0 {
		t.Error("пустая гистограмма")
	}
	if _, err := json.Marshal(res); err != nil {
		t.Errorf("сериализация: %v", err)
	}
}

func TestPartitionDecision(t *testing.T) {
	same := partitionTest([]namedSample{{"A", lognormal(300, 1)}, {"B", lognormal(300, 2)}})
	if same == nil || same.Decision != "merge" {
		t.Errorf("одинаковые группы: ожидается merge, получено %+v", same)
	}
	shifted := lognormal(300, 4)
	for i := range shifted {
		shifted[i] *= 1.6
	}
	diff := partitionTest([]namedSample{{"A", lognormal(300, 1)}, {"B", shifted}})
	if diff == nil || diff.Decision != "split" {
		t.Errorf("сдвинутые группы: ожидается split, получено %+v", diff)
	}
}

func TestHolm(t *testing.T) {
	got := holm([]float64{0.01, 0.04, 0.03})
	want := []float64{0.03, 0.06, 0.06}
	for i := range got {
		if math.Abs(got[i]-want[i]) > 1e-12 {
			t.Fatalf("holm = %v, ожидается %v", got, want)
		}
	}
}

func TestAnalyzeLognormalAgreesWithNorm(t *testing.T) {
	xs := lognormal(1000, 21)
	lo, hi := trueLow, trueHigh
	var obs []Obs
	for i, v := range xs {
		obs = append(obs, Obs{Age: 20 + i%40, Value: v, NormLow: &lo, NormHigh: &hi, Unit: "ед"})
	}
	res := Analyze(Input{Groups: []AgeGroup{{Min: 18, Max: 39, Label: "18–39"}, {Min: 40, Max: 59}}, Obs: obs})
	if len(res.Sets) != 1 || len(res.Sets[0].Groups) != 2 {
		t.Fatalf("структура результата: %+v", res)
	}
	for _, g := range res.Sets[0].Groups {
		if g.Compare.Conclusion != "agrees" {
			t.Errorf("группа %s: вывод %s, ожидается agrees", g.Label, g.Compare.Conclusion)
		}
	}
	if p := res.Sets[0].Partition; p == nil || p.Decision != "merge" {
		t.Errorf("деление: ожидается merge, получено %+v", p)
	}
	if !hasWarn(res.Warnings, "analyzer_missing") {
		t.Error("ожидается предупреждение analyzer_missing")
	}
	if _, err := json.Marshal(res); err != nil {
		t.Fatalf("сериализация: %v", err)
	}
}

func TestAnalyzeDetectsTooLowNorm(t *testing.T) {
	xs := lognormal(1000, 31)
	lo, hi := trueLow, trueHigh*0.7 // норма ЛИС занижена
	var obs []Obs
	for _, v := range xs {
		obs = append(obs, Obs{Age: 30, Value: v, NormLow: &lo, NormHigh: &hi, Analyzer: "X"})
	}
	res := Analyze(Input{Groups: []AgeGroup{{Min: 18, Max: 60}}, Obs: obs})
	g := res.Sets[0].Groups[0]
	if g.Compare.Conclusion != "lis_too_low" {
		t.Errorf("вывод %s, ожидается lis_too_low", g.Compare.Conclusion)
	}
	if !(float64(g.Compare.PValue) < 0.001) {
		t.Errorf("χ² p = %v, ожидается < 0,001", g.Compare.PValue)
	}
	if res.Sets[0].Analyzer != "X" {
		t.Errorf("анализатор %q", res.Sets[0].Analyzer)
	}
}

func TestAnalyzerFilterAndSeparation(t *testing.T) {
	a, b := "A", "B"
	var obs []Obs
	for i, v := range lognormal(200, 9) {
		an := a
		if i%2 == 1 {
			an = b
		}
		obs = append(obs, Obs{Age: 30, Value: v, Analyzer: an})
	}
	res := Analyze(Input{Groups: []AgeGroup{{Min: 18, Max: 60}}, Obs: obs})
	if len(res.Sets) != 2 {
		t.Fatalf("ожидается 2 набора (по анализаторам), получено %d", len(res.Sets))
	}
	res = Analyze(Input{Groups: []AgeGroup{{Min: 18, Max: 60}}, Obs: obs, Analyzer: "b"})
	if len(res.Sets) != 1 || res.Sets[0].Analyzer != "B" || res.Sets[0].NRaw != 100 {
		t.Fatalf("фильтр по анализатору: %+v", res.Sets)
	}
}

func hasWarn(ws []Warning, code string) bool {
	for _, w := range ws {
		if w.Code == code {
			return true
		}
	}
	return false
}

// Реальная фикстура KVAPI: тестостерон, женщины 30–39 лет, 79% результатов выше normHigh.
func TestFixtureTestosteroneHighShare(t *testing.T) {
	body, err := os.ReadFile("../lis/testdata/kvapi_stats_64-01.json")
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		Data lis.Response `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatal(err)
	}
	obs := FromLIS(env.Data.Values)
	if len(obs) != 39 {
		t.Fatalf("значений %d, ожидается 39", len(obs))
	}
	res := Analyze(Input{Groups: []AgeGroup{{Min: 30, Max: 39}}, Obs: obs})
	set := res.Sets[0]
	g := set.Groups[0]
	if !hasWarn(set.Warnings, "lis_high_share") {
		t.Errorf("ожидается флаг «доля выше нормы > 50%%», предупреждения: %+v", set.Warnings)
	}
	if pct := float64(g.Compare.PctAboveHigh); math.Abs(pct-79.49) > 0.1 {
		t.Errorf("доля выше normHigh = %.2f%%, ожидается 79,49%%", pct)
	}
	if !g.Insufficient || g.Nonparam != nil {
		t.Errorf("N = 39 < 40: РИ не должен считаться")
	}
	if float64(g.LIS.High) != 2.6 || float64(g.LIS.Low) != 0.35 {
		t.Errorf("норма ЛИС %v–%v, ожидается 0,35–2,6", g.LIS.Low, g.LIS.High)
	}
	if !(float64(g.Compare.PValue) < 1e-6) {
		t.Errorf("p = %v, ожидается ≪ 0,05", g.Compare.PValue)
	}
	if !hasWarn(set.Warnings, "tml_skipped") && !hasWarn(set.Warnings, "tml_small_n") {
		t.Error("ожидается предупреждение о малом N для косвенного метода")
	}
}

// Результат должен сериализоваться в JSON при вырожденных данных (NaN → null).
func TestResultJSONDegenerate(t *testing.T) {
	var obs []Obs
	for i := 0; i < 60; i++ {
		lo, hi := 0.5, 2.0
		obs = append(obs, Obs{Age: 20 + i%40, Value: 1, NormLow: &lo, NormHigh: &hi})
	}
	res := Analyze(Input{Groups: []AgeGroup{{Min: 18, Max: 39}, {Min: 40, Max: 60}}, Obs: obs})
	if _, err := json.Marshal(res); err != nil {
		t.Fatalf("ошибка сериализации: %v", err)
	}
}

// Отсечение ×k/÷k считается от границ производителя, если они заданы, иначе — от нормы ЛИС.
func TestPrecutUsesManufBounds(t *testing.T) {
	lo, hi := 1.0, 10.0
	var obs []Obs
	for i := 0; i < 50; i++ {
		obs = append(obs, Obs{Age: 30, Value: 5, NormLow: &lo, NormHigh: &hi})
	}
	obs = append(obs, Obs{Age: 30, Value: 20, NormLow: &lo, NormHigh: &hi})  // < 3·10, но > 3·5
	obs = append(obs, Obs{Age: 30, Value: 0.5, NormLow: &lo, NormHigh: &hi}) // > 1/3, но < 2/3
	res := Analyze(Input{Groups: []AgeGroup{{Min: 18, Max: 60}}, Obs: obs})
	g := res.Sets[0].Groups[0]
	if g.NCut != 0 || g.CutHighBasis != "lis" || g.Manuf != nil {
		t.Fatalf("без производителя: nCut=%d basis=%s manuf=%v", g.NCut, g.CutHighBasis, g.Manuf)
	}
	ml, mh := 2.0, 5.0
	res = Analyze(Input{Groups: []AgeGroup{{Min: 18, Max: 60, ManufLow: &ml, ManufHigh: &mh}}, Obs: obs})
	g = res.Sets[0].Groups[0]
	if g.NCut != 2 || g.CutHighBasis != "manuf" || g.CutLowBasis != "manuf" {
		t.Fatalf("с производителем: nCut=%d low=%s high=%s, ожидается 2 manuf manuf", g.NCut, g.CutLowBasis, g.CutHighBasis)
	}
	// задана только верхняя — нижнее отсечение от ЛИС
	res = Analyze(Input{Groups: []AgeGroup{{Min: 18, Max: 60, ManufHigh: &mh}}, Obs: obs})
	g = res.Sets[0].Groups[0]
	if g.NCut != 1 || g.CutLowBasis != "lis" || g.CutHighBasis != "manuf" {
		t.Fatalf("только верхняя: nCut=%d low=%s high=%s", g.NCut, g.CutLowBasis, g.CutHighBasis)
	}
	if g.Manuf == nil || g.Manuf.ConclusionLow != "no_norm" || !math.IsNaN(float64(g.Manuf.Low)) {
		t.Fatalf("сравнение с производителем без нижней границы: %+v", g.Manuf)
	}
}

// Сравнение с производителем: заниженная граница производителя → manuf_too_low; ЛИС при этом согласуется.
func TestManufCompare(t *testing.T) {
	xs := lognormal(1000, 41)
	lo, hi := trueLow, trueHigh
	var obs []Obs
	for _, v := range xs {
		obs = append(obs, Obs{Age: 30, Value: v, NormLow: &lo, NormHigh: &hi})
	}
	ml, mh := trueLow, trueHigh*0.7
	res := Analyze(Input{Groups: []AgeGroup{{Min: 18, Max: 60, ManufLow: &ml, ManufHigh: &mh}}, Obs: obs})
	g := res.Sets[0].Groups[0]
	if g.Compare.Conclusion != "agrees" {
		t.Errorf("ЛИС: вывод %s, ожидается agrees", g.Compare.Conclusion)
	}
	m := g.Manuf
	if m == nil {
		t.Fatal("нет сравнения с производителем")
	}
	if m.Conclusion != "manuf_too_low" || m.ConclusionLow != "agrees" {
		t.Errorf("производитель: верх %s, низ %s; ожидается manuf_too_low / agrees", m.Conclusion, m.ConclusionLow)
	}
	if !(float64(m.BiasHigh) > 0) || !(float64(m.PctAboveHigh) > 5) || !(float64(m.PValue) < 0.001) {
		t.Errorf("смещение %v, %% выше %v, p %v", m.BiasHigh, m.PctAboveHigh, m.PValue)
	}
	if m.NAboveHigh <= g.Compare.NAboveHigh {
		t.Errorf("выше границы производителя (%d) должно быть больше, чем выше ЛИС (%d)", m.NAboveHigh, g.Compare.NAboveHigh)
	}
	if _, err := json.Marshal(res); err != nil {
		t.Fatalf("сериализация: %v", err)
	}
}

func TestValidateManuf(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	cases := []struct {
		g    AgeGroup
		want string
	}{
		{AgeGroup{}, ""},
		{AgeGroup{ManufLow: f(0)}, ""},
		{AgeGroup{ManufHigh: f(3)}, ""},
		{AgeGroup{ManufLow: f(1), ManufHigh: f(3)}, ""},
		{AgeGroup{ManufLow: f(3), ManufHigh: f(3)}, "bad_manuf_ref"},
		{AgeGroup{ManufLow: f(-0.1)}, "bad_manuf_ref"},
		{AgeGroup{ManufHigh: f(math.Inf(1))}, "bad_manuf_ref"},
	}
	for i, c := range cases {
		if got := c.g.ValidateManuf(); got != c.want {
			t.Errorf("случай %d: %q, ожидается %q", i, got, c.want)
		}
	}
}
