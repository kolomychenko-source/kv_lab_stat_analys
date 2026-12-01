package ri

import "math"

// BoxCox — параметры преобразования y = ((x+shift)^λ − 1)/λ (λ = 0: ln(x+shift)).
type BoxCox struct {
	Lambda float64
	Shift  float64
}

func (b BoxCox) Fwd(x float64) float64 {
	x += b.Shift
	if x <= 0 {
		return math.NaN()
	}
	if math.Abs(b.Lambda) < 1e-9 {
		return math.Log(x)
	}
	return (math.Pow(x, b.Lambda) - 1) / b.Lambda
}

func (b BoxCox) Inv(y float64) float64 {
	var x float64
	if math.Abs(b.Lambda) < 1e-9 {
		x = math.Exp(y)
	} else {
		t := b.Lambda*y + 1
		if t <= 0 {
			if b.Lambda > 0 {
				return math.Max(0, -b.Shift) // ниже нуля шкалы — нижний предел
			}
			return math.Inf(1)
		}
		x = math.Pow(t, 1/b.Lambda)
	}
	return x - b.Shift
}

func (b BoxCox) Apply(xs []float64) []float64 {
	out := make([]float64, len(xs))
	for i, x := range xs {
		out[i] = b.Fwd(x)
	}
	return out
}

// shiftFor — сдвиг, делающий все значения положительными (Box-Cox определён при x > 0).
func shiftFor(xs []float64) float64 {
	mn := math.Inf(1)
	for _, x := range xs {
		mn = math.Min(mn, x)
	}
	if mn > 0 {
		return 0
	}
	mx := math.Inf(-1)
	for _, x := range xs {
		mx = math.Max(mx, x)
	}
	return -mn + 0.01*math.Max(mx-mn, 1e-6)
}

// boxCoxLL — профильное логарифмическое правдоподобие λ.
func boxCoxLL(xs []float64, lambda, shift float64) float64 {
	b := BoxCox{lambda, shift}
	n := float64(len(xs))
	var sl float64
	y := make([]float64, len(xs))
	for i, x := range xs {
		y[i] = b.Fwd(x)
		sl += math.Log(x + shift)
	}
	_, sd := meanSD(y)
	v := sd * sd * (n - 1) / n
	if v <= 0 || math.IsNaN(v) {
		return math.Inf(-1)
	}
	return -n/2*math.Log(v) + (lambda-1)*sl
}

// FitBoxCox оценивает λ методом максимального правдоподобия (сетка [-3; 3] + золотое сечение).
func FitBoxCox(xs []float64) BoxCox {
	shift := shiftFor(xs)
	if len(xs) < 3 {
		return BoxCox{1, shift}
	}
	best, bestLL := 1.0, math.Inf(-1)
	for l := -3.0; l <= 3.0001; l += 0.05 {
		if ll := boxCoxLL(xs, l, shift); ll > bestLL {
			best, bestLL = l, ll
		}
	}
	a, b := best-0.05, best+0.05
	g := (math.Sqrt(5) - 1) / 2
	for i := 0; i < 40; i++ {
		c, d := b-g*(b-a), a+g*(b-a)
		if boxCoxLL(xs, c, shift) > boxCoxLL(xs, d, shift) {
			b = d
		} else {
			a = c
		}
	}
	return BoxCox{Lambda: (a + b) / 2, Shift: shift}
}

// AndersonDarling — критерий нормальности (параметры оцениваются по выборке).
// Возвращает A*² (с поправкой на объём) и приближённое p-значение (D'Agostino & Stephens).
func AndersonDarling(xs []float64) (float64, float64) {
	n := len(xs)
	if n < 8 {
		return math.NaN(), math.NaN()
	}
	m, sd := meanSD(xs)
	if !(sd > 0) {
		return math.NaN(), math.NaN()
	}
	s := sortedCopy(xs)
	const eps = 1e-300
	var sum float64
	for i := 0; i < n; i++ {
		f1 := normCDF((s[i] - m) / sd)
		f2 := normCDF((s[n-1-i] - m) / sd)
		sum += float64(2*i+1) * (math.Log(math.Max(f1, eps)) + math.Log(math.Max(1-f2, eps)))
	}
	nf := float64(n)
	a2 := -nf - sum/nf
	as := a2 * (1 + 0.75/nf + 2.25/(nf*nf))
	var p float64
	switch {
	case as >= 0.6:
		p = math.Exp(1.2937 - 5.709*as + 0.0186*as*as)
	case as >= 0.34:
		p = math.Exp(0.9177 - 4.279*as - 1.38*as*as)
	case as >= 0.2:
		p = 1 - math.Exp(-8.318+42.796*as-59.938*as*as)
	default:
		p = 1 - math.Exp(-13.436+101.14*as-223.73*as*as)
	}
	return as, math.Max(0, math.Min(1, p))
}
