package stats

import (
	"math"
	"sort"
)

// NormalCDF — функция распределения стандартного нормального закона.
func NormalCDF(z float64) float64 { return 0.5 * math.Erfc(-z/math.Sqrt2) }

type ranked struct {
	v float64
	g int
}

// rankAll возвращает ранги (средние для связок) и поправочный член для связок Σ(t³−t).
func rankAll(groups [][]float64) ([][]float64, float64, int) {
	all := []ranked{}
	for gi, g := range groups {
		for _, v := range g {
			all = append(all, ranked{v, gi})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].v < all[j].v })
	n := len(all)
	ranks := make([]float64, n)
	var tie float64
	for i := 0; i < n; {
		j := i
		for j+1 < n && all[j+1].v == all[i].v {
			j++
		}
		r := float64(i+j)/2 + 1
		for k := i; k <= j; k++ {
			ranks[k] = r
		}
		t := float64(j - i + 1)
		tie += t*t*t - t
		i = j + 1
	}
	out := make([][]float64, len(groups))
	for k, a := range all {
		out[a.g] = append(out[a.g], ranks[k])
	}
	return out, tie, n
}

// MWResult — результат U-критерия Манна–Уитни.
type MWResult struct {
	U      float64 `json:"u"`
	Z      float64 `json:"z"`
	PValue float64 `json:"pValue"`
	// Вероятность превосходства P(B > A) (общий язык размера эффекта), 0.5 = нет сдвига
	ProbSuperiority float64 `json:"probSuperiority"`
}

// MannWhitney сравнивает выборку b с базовой a (двусторонний, нормальная аппроксимация с поправкой на связки).
func MannWhitney(a, b []float64) (MWResult, bool) {
	na, nb := float64(len(a)), float64(len(b))
	if na < 3 || nb < 3 {
		return MWResult{}, false
	}
	r, tie, n := rankAll([][]float64{a, b})
	var rb float64
	for _, x := range r[1] {
		rb += x
	}
	ub := rb - nb*(nb+1)/2
	mu := na * nb / 2
	N := float64(n)
	sigma := math.Sqrt(na * nb / 12 * ((N + 1) - tie/(N*(N-1))))
	res := MWResult{U: ub, ProbSuperiority: ub / (na * nb)}
	if sigma == 0 {
		res.PValue = 1
		return res, true
	}
	// поправка на непрерывность
	d := ub - mu
	if d > 0 {
		d -= 0.5
	} else if d < 0 {
		d += 0.5
	}
	res.Z = d / sigma
	res.PValue = 2 * (1 - NormalCDF(math.Abs(res.Z)))
	if res.PValue > 1 {
		res.PValue = 1
	}
	return res, true
}

// HodgesLehmann — оценка сдвига (медиана попарных разностей b−a). ok=false при слишком больших выборках.
func HodgesLehmann(a, b []float64) (float64, bool) {
	if len(a) == 0 || len(b) == 0 || len(a)*len(b) > 4_000_000 {
		return 0, false
	}
	diffs := make([]float64, 0, len(a)*len(b))
	for _, x := range b {
		for _, y := range a {
			diffs = append(diffs, x-y)
		}
	}
	return Median(diffs), true
}

// KWResult — результат H-критерия Краскела–Уоллиса.
type KWResult struct {
	H      float64 `json:"h"`
	DF     int     `json:"df"`
	PValue float64 `json:"pValue"`
}

// KruskalWallis — непараметрическое сравнение k групп.
func KruskalWallis(groups [][]float64) (KWResult, bool) {
	valid := [][]float64{}
	for _, g := range groups {
		if len(g) >= 3 {
			valid = append(valid, g)
		}
	}
	if len(valid) < 2 {
		return KWResult{}, false
	}
	r, tie, n := rankAll(valid)
	N := float64(n)
	var h float64
	for _, g := range r {
		var s float64
		for _, x := range g {
			s += x
		}
		h += s * s / float64(len(g))
	}
	h = 12/(N*(N+1))*h - 3*(N+1)
	if c := 1 - tie/(N*N*N-N); c > 0 {
		h /= c
	}
	df := len(valid) - 1
	return KWResult{H: h, DF: df, PValue: ChiSquareSF(h, float64(df))}, true
}

// ChiSquareSF — P(X > x) для распределения хи-квадрат с df степенями свободы.
func ChiSquareSF(x, df float64) float64 {
	if x <= 0 {
		return 1
	}
	return gammaQ(df/2, x/2)
}

// gammaQ — регуляризованная верхняя неполная гамма-функция Q(a, x).
func gammaQ(a, x float64) float64 {
	if x < a+1 {
		return 1 - gammaPSeries(a, x)
	}
	return gammaQCF(a, x)
}

func gammaPSeries(a, x float64) float64 {
	lg, _ := math.Lgamma(a)
	sum := 1 / a
	del := sum
	ap := a
	for i := 0; i < 500; i++ {
		ap++
		del *= x / ap
		sum += del
		if math.Abs(del) < math.Abs(sum)*1e-14 {
			break
		}
	}
	return sum * math.Exp(-x+a*math.Log(x)-lg)
}

func gammaQCF(a, x float64) float64 {
	lg, _ := math.Lgamma(a)
	const tiny = 1e-300
	b := x + 1 - a
	c := 1 / tiny
	d := 1 / b
	h := d
	for i := 1; i < 500; i++ {
		an := -float64(i) * (float64(i) - a)
		b += 2
		d = an*d + b
		if math.Abs(d) < tiny {
			d = tiny
		}
		c = b + an/c
		if math.Abs(c) < tiny {
			c = tiny
		}
		d = 1 / d
		del := d * c
		h *= del
		if math.Abs(del-1) < 1e-14 {
			break
		}
	}
	return math.Exp(-x+a*math.Log(x)-lg) * h
}
