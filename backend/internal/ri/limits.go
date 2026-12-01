package ri

import (
	"math"
	"math/rand"
	"sort"
)

// Nonparametric — непараметрический РИ (перцентили 2,5 и 97,5) с 90% ДИ бутстрэпом.
type Nonparametric struct {
	Low      Num    `json:"low"`
	High     Num    `json:"high"`
	LowCI    [2]Num `json:"lowCi"`   // 90% ДИ нижней границы
	HighCI   [2]Num `json:"highCi"`  // 90% ДИ верхней границы
	CIRatio  Num    `json:"ciRatio"` // макс. ширина ДИ / ширина РИ (критерий EP28: < 0,2)
	Reliable bool   `json:"reliable"`
	Boot     int    `json:"bootstrap"`
}

// NonparametricRI считает P2,5/P97,5 и перцентильный 90% ДИ бутстрэпом (детерминированно, seed).
func NonparametricRI(xs []float64, boot int, seed int64) Nonparametric {
	s := sortedCopy(xs)
	res := Nonparametric{Low: Num(percentileRank(s, 0.025)), High: Num(percentileRank(s, 0.975)), Boot: boot}
	n := len(s)
	if boot <= 0 || n < 2 {
		res.LowCI = [2]Num{Num(math.NaN()), Num(math.NaN())}
		res.HighCI = res.LowCI
		res.CIRatio = Num(math.NaN())
		return res
	}
	rng := rand.New(rand.NewSource(seed))
	lows := make([]float64, boot)
	highs := make([]float64, boot)
	buf := make([]float64, n)
	for b := 0; b < boot; b++ {
		for i := range buf {
			buf[i] = s[rng.Intn(n)]
		}
		sort.Float64s(buf)
		lows[b] = percentileRank(buf, 0.025)
		highs[b] = percentileRank(buf, 0.975)
	}
	sort.Float64s(lows)
	sort.Float64s(highs)
	res.LowCI = [2]Num{Num(quantile7(lows, 0.05)), Num(quantile7(lows, 0.95))}
	res.HighCI = [2]Num{Num(quantile7(highs, 0.05)), Num(quantile7(highs, 0.95))}
	w := float64(res.High - res.Low)
	if w > 0 {
		r := math.Max(float64(res.LowCI[1]-res.LowCI[0]), float64(res.HighCI[1]-res.HighCI[0])) / w
		res.CIRatio = Num(r)
		res.Reliable = r < 0.2
	} else {
		res.CIRatio = Num(math.NaN())
	}
	return res
}

// Parametric — параметрический РИ на шкале Box-Cox.
type Parametric struct {
	Method   string `json:"method"` // boxcox | horn_pesce
	Lambda   Num    `json:"lambda"`
	Shift    Num    `json:"shift"`
	Mean     Num    `json:"mean"` // на преобразованной шкале (для horn_pesce — бивес-центр)
	SD       Num    `json:"sd"`   // на преобразованной шкале (для horn_pesce — бивес-масштаб)
	Low      Num    `json:"low"`
	High     Num    `json:"high"`
	AD       Num    `json:"ad"`  // A*² Андерсона–Дарлинга после преобразования
	ADP      Num    `json:"adP"` // p-значение
	Normal   bool   `json:"normal"`
	TukeyOut int    `json:"tukeyOut"` // выбросы Тьюки на шкале Box-Cox (исключены)
}

// ParametricRI — Box-Cox (λ по МП) с исключением выбросов Тьюки на преобразованной шкале
// (алгоритм Horn), затем mean ± 1,96·SD; при N < 120 — робастный метод Horn–Pesce.
func ParametricRI(xs []float64) Parametric {
	bc := FitBoxCox(xs)
	y := bc.Apply(xs)
	// Тьюки на шкале Box-Cox: «далёкие» выбросы (3·IQR). Фенсы 1,5·IQR отсекают ~0,7 %
	// нормальной выборки и систематически сужают интервал (проверено на синтетике).
	sy := sortedCopy(y)
	q1, q3 := quantile7(sy, 0.25), quantile7(sy, 0.75)
	lo, hi := q1-3*(q3-q1), q3+3*(q3-q1)
	kept := make([]float64, 0, len(xs))
	for i, v := range y {
		if v >= lo && v <= hi {
			kept = append(kept, xs[i])
		}
	}
	out := len(xs) - len(kept)
	if len(kept) >= 20 && out > 0 {
		bc = FitBoxCox(kept)
		y = bc.Apply(kept)
	}
	p := Parametric{Lambda: Num(bc.Lambda), Shift: Num(bc.Shift), TukeyOut: out}
	a, ap := AndersonDarling(y)
	p.AD, p.ADP = Num(a), Num(ap)
	p.Normal = !math.IsNaN(ap) && ap >= 0.05
	n := float64(len(y))
	if len(y) < 120 {
		t, s := biweightLocation(y), biweightScale(y)
		k := tQuantile975(n-1) * s * math.Sqrt(1+1/n)
		p.Method, p.Mean, p.SD = "horn_pesce", Num(t), Num(s)
		p.Low, p.High = Num(bc.Inv(t-k)), Num(bc.Inv(t+k))
		return p
	}
	m, sd := meanSD(y)
	p.Method, p.Mean, p.SD = "boxcox", Num(m), Num(sd)
	p.Low, p.High = Num(bc.Inv(m-z975*sd)), Num(bc.Inv(m+z975*sd))
	return p
}

func mad(xs []float64, center float64) float64 {
	d := make([]float64, len(xs))
	for i, x := range xs {
		d[i] = math.Abs(x - center)
	}
	return median(d)
}

// biweightLocation — бивес-оценка центра Тьюки (c = 3,7), итерационно.
func biweightLocation(xs []float64) float64 {
	t := median(xs)
	for it := 0; it < 50; it++ {
		m := mad(xs, t)
		if m == 0 {
			return t
		}
		var sw, swx float64
		for _, x := range xs {
			u := (x - t) / (3.7 * m)
			if math.Abs(u) < 1 {
				w := (1 - u*u) * (1 - u*u)
				sw += w
				swx += w * x
			}
		}
		if sw == 0 {
			return t
		}
		nt := swx / sw
		if math.Abs(nt-t) < 1e-10*(1+math.Abs(t)) {
			return nt
		}
		t = nt
	}
	return t
}

// biweightScale — бивес-оценка масштаба (c = 9, Mosteller–Tukey).
func biweightScale(xs []float64) float64 {
	m := median(xs)
	md := mad(xs, m)
	if md == 0 {
		_, sd := meanSD(xs)
		return sd
	}
	var num, den float64
	for _, x := range xs {
		u := (x - m) / (9 * md)
		if math.Abs(u) < 1 {
			a := 1 - u*u
			num += (x - m) * (x - m) * a * a * a * a
			den += a * (1 - 5*u*u)
		}
	}
	if den == 0 {
		_, sd := meanSD(xs)
		return sd
	}
	return math.Sqrt(float64(len(xs))*num) / math.Abs(den)
}
