// Package ri — расчёт референсных интервалов (РИ) по данным ЛИС.
//
// РИ-1 (прямой метод, CLSI EP28-A3c): непараметрические перцентили 2,5/97,5, параметрический
// метод на шкале Box-Cox (при 40 ≤ N < 120 — робастный Horn–Pesce), 90% ДИ бутстрэпом,
// критерии деления по возрасту (Краскел–Уоллис + Данн/Холм, Harris–Boyd, Lahti, SDR) и
// сравнение с нормой ЛИС (normLow/normHigh из ответа KVAPI).
//
// РИ-2 (косвенный метод TML, Arzideh/Wosniok/Haeckel): выделение «здоровой» части смеси
// по гистограмме на шкале Box-Cox методом усечённого максимального правдоподобия.
//
// Пакет не имеет внешних зависимостей (только стандартная библиотека).
package ri

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
)

// Num — число в результате; NaN/±Inf сериализуются как null, значения округляются до 6 значащих цифр.
type Num float64

func (n Num) MarshalJSON() ([]byte, error) {
	v := float64(n)
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return []byte("null"), nil
	}
	return []byte(strconv.FormatFloat(v, 'g', 6, 64)), nil
}

func (n *Num) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*n = Num(math.NaN())
		return nil
	}
	var v float64
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*n = Num(v)
	return nil
}

// z975 — квантиль 0,975 стандартного нормального распределения.
const z975 = 1.959963984540054

func normCDF(z float64) float64 { return 0.5 * math.Erfc(-z/math.Sqrt2) }

// normQuantile — обратная функция стандартного нормального распределения (алгоритм Acklam).
func normQuantile(p float64) float64 {
	if p <= 0 {
		return math.Inf(-1)
	}
	if p >= 1 {
		return math.Inf(1)
	}
	a := []float64{-3.969683028665376e+01, 2.209460984245205e+02, -2.759285104469687e+02, 1.383577518672690e+02, -3.066479806614716e+01, 2.506628277459239e+00}
	b := []float64{-5.447609879822406e+01, 1.615858368580409e+02, -1.556989798598866e+02, 6.680131188771972e+01, -1.328068155288572e+01}
	c := []float64{-7.784894002430293e-03, -3.223964580411365e-01, -2.400758277161838e+00, -2.549732539343734e+00, 4.374664141464968e+00, 2.938163982698783e+00}
	d := []float64{7.784695709041462e-03, 3.224671290700398e-01, 2.445134137142996e+00, 3.754408661907416e+00}
	const pl = 0.02425
	switch {
	case p < pl:
		q := math.Sqrt(-2 * math.Log(p))
		return (((((c[0]*q+c[1])*q+c[2])*q+c[3])*q+c[4])*q + c[5]) / ((((d[0]*q+d[1])*q+d[2])*q+d[3])*q + 1)
	case p <= 1-pl:
		q := p - 0.5
		r := q * q
		return (((((a[0]*r+a[1])*r+a[2])*r+a[3])*r+a[4])*r + a[5]) * q / (((((b[0]*r+b[1])*r+b[2])*r+b[3])*r+b[4])*r + 1)
	default:
		q := math.Sqrt(-2 * math.Log(1-p))
		return -(((((c[0]*q+c[1])*q+c[2])*q+c[3])*q+c[4])*q + c[5]) / ((((d[0]*q+d[1])*q+d[2])*q+d[3])*q + 1)
	}
}

// tQuantile975 — приближённый квантиль 0,975 распределения Стьюдента (разложение Корниша–Фишера).
func tQuantile975(df float64) float64 {
	if df <= 0 {
		return math.NaN()
	}
	z := z975
	z3, z5 := z*z*z, z*z*z*z*z
	return z + (z3+z)/(4*df) + (5*z5+16*z3+3*z)/(96*df*df)
}

func meanSD(xs []float64) (float64, float64) {
	n := float64(len(xs))
	if n == 0 {
		return math.NaN(), math.NaN()
	}
	var s float64
	for _, x := range xs {
		s += x
	}
	m := s / n
	if n < 2 {
		return m, math.NaN()
	}
	var ss float64
	for _, x := range xs {
		ss += (x - m) * (x - m)
	}
	return m, math.Sqrt(ss / (n - 1))
}

func sortedCopy(xs []float64) []float64 {
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	return s
}

// percentileRank — перцентиль по отсортированной выборке методом ранга r = p·(n+1)
// с линейной интерполяцией между соседними рангами (рекомендация CLSI EP28).
func percentileRank(sorted []float64, p float64) float64 {
	n := len(sorted)
	if n == 0 {
		return math.NaN()
	}
	r := p * float64(n+1)
	if r <= 1 {
		return sorted[0]
	}
	if r >= float64(n) {
		return sorted[n-1]
	}
	lo := math.Floor(r)
	i := int(lo) - 1
	return sorted[i] + (r-lo)*(sorted[i+1]-sorted[i])
}

// quantile7 — квантиль с линейной интерполяцией (тип 7), для служебных целей.
func quantile7(sorted []float64, q float64) float64 {
	n := len(sorted)
	if n == 0 {
		return math.NaN()
	}
	h := (float64(n) - 1) * q
	lo := math.Floor(h)
	hi := math.Ceil(h)
	return sorted[int(lo)] + (h-lo)*(sorted[int(hi)]-sorted[int(lo)])
}

func median(xs []float64) float64 { return quantile7(sortedCopy(xs), 0.5) }

// ranks — ранги объединённой выборки по группам (средние для связок) и поправка Σ(t³−t).
func ranks(groups [][]float64) ([][]float64, float64, int) {
	type rv struct {
		v float64
		g int
	}
	var all []rv
	for gi, g := range groups {
		for _, v := range g {
			all = append(all, rv{v, gi})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].v < all[j].v })
	n := len(all)
	rk := make([]float64, n)
	var tie float64
	for i := 0; i < n; {
		j := i
		for j+1 < n && all[j+1].v == all[i].v {
			j++
		}
		r := float64(i+j)/2 + 1
		for k := i; k <= j; k++ {
			rk[k] = r
		}
		t := float64(j - i + 1)
		tie += t*t*t - t
		i = j + 1
	}
	out := make([][]float64, len(groups))
	for k, a := range all {
		out[a.g] = append(out[a.g], rk[k])
	}
	return out, tie, n
}

// nelderMead минимизирует f в R² (симплекс Нелдера–Мида), возвращает точку минимума.
func nelderMead(f func([2]float64) float64, x0 [2]float64, step [2]float64, maxIter int) ([2]float64, float64) {
	pts := [3][2]float64{x0, {x0[0] + step[0], x0[1]}, {x0[0], x0[1] + step[1]}}
	val := [3]float64{f(pts[0]), f(pts[1]), f(pts[2])}
	for it := 0; it < maxIter; it++ {
		// сортировка по значению
		for i := 0; i < 2; i++ {
			for j := i + 1; j < 3; j++ {
				if val[j] < val[i] {
					val[i], val[j] = val[j], val[i]
					pts[i], pts[j] = pts[j], pts[i]
				}
			}
		}
		if math.Abs(val[2]-val[0]) < 1e-10*(1+math.Abs(val[0])) {
			break
		}
		c := [2]float64{(pts[0][0] + pts[1][0]) / 2, (pts[0][1] + pts[1][1]) / 2}
		xr := [2]float64{c[0] + (c[0] - pts[2][0]), c[1] + (c[1] - pts[2][1])}
		fr := f(xr)
		switch {
		case fr < val[0]:
			xe := [2]float64{c[0] + 2*(c[0]-pts[2][0]), c[1] + 2*(c[1]-pts[2][1])}
			if fe := f(xe); fe < fr {
				pts[2], val[2] = xe, fe
			} else {
				pts[2], val[2] = xr, fr
			}
		case fr < val[1]:
			pts[2], val[2] = xr, fr
		default:
			xc := [2]float64{c[0] + 0.5*(pts[2][0]-c[0]), c[1] + 0.5*(pts[2][1]-c[1])}
			if fc := f(xc); fc < val[2] {
				pts[2], val[2] = xc, fc
			} else {
				for i := 1; i < 3; i++ {
					pts[i] = [2]float64{pts[0][0] + 0.5*(pts[i][0]-pts[0][0]), pts[0][1] + 0.5*(pts[i][1]-pts[0][1])}
					val[i] = f(pts[i])
				}
			}
		}
	}
	best := 0
	for i := 1; i < 3; i++ {
		if val[i] < val[best] {
			best = i
		}
	}
	return pts[best], val[best]
}
