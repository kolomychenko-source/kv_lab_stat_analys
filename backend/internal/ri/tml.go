package ri

import (
	"math"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/stats"
)

// HistBin — столбец гистограммы для визуализации (исходная шкала).
type HistBin struct {
	Lo    Num `json:"lo"`
	Hi    Num `json:"hi"`
	Mid   Num `json:"mid"`
	Count int `json:"count"`
	Model Num `json:"model"` // ожидаемое число «здоровых» значений по модели TML
}

// TMLResult — итог косвенного метода (РИ-2).
type TMLResult struct {
	N            int       `json:"n"`
	Lambda       Num       `json:"lambda"`
	Shift        Num       `json:"shift"`
	Mu           Num       `json:"mu"`           // среднее «здоровой» части на шкале Box-Cox
	Sigma        Num       `json:"sigma"`        // SD «здоровой» части на шкале Box-Cox
	HealthyMean  Num       `json:"healthyMean"`  // медиана здоровой части в исходной шкале (обратное преобразование μ)
	HealthyShare Num       `json:"healthyShare"` // доля «здоровых» в выборке (0..1)
	WindowLow    Num       `json:"windowLow"`    // окно усечения (исходная шкала)
	WindowHigh   Num       `json:"windowHigh"`
	WindowN      int       `json:"windowN"`
	Low          Num       `json:"low"`  // расчётный РИ: обратное Box-Cox от μ − 1,96σ
	High         Num       `json:"high"` // μ + 1,96σ
	Chi2         Num       `json:"chi2"` // χ² согласия здоровой модели в окне
	DF           int       `json:"df"`
	Candidates   int       `json:"candidates"` // число проверенных моделей (λ × число компонент)
	Components   int       `json:"components"` // число компонент выбранной смеси
	Histogram    []HistBin `json:"histogram"`
	Suitable     bool      `json:"suitable"` // данные пригодны для косвенного метода
}

type tmlFit struct {
	bc          BoxCox
	mu, sigma   float64
	share       float64
	a, b        float64 // окно на шкале Box-Cox
	nIn         int
	chi2, score float64
	pval        float64
	df          int
}

// TML — косвенный метод усечённого максимального правдоподобия (РИ-2).
//
//  1. Выбор λ Box-Cox (сетка [0; 1]) и разложение на компоненты: смесь 1–3 нормальных на шкале
//     Box-Cox (EM), выбор по BIC с учётом якобиана преобразования. «Здоровая» компонента — с
//     наибольшим весом (в лабораторных данных здоровые/условно здоровые — большинство).
//  2. Окно усечения: μ ± 2,576σ здоровой компоненты, но не дальше точек, где плотность прочих
//     компонент («патологии») превышает плотность здоровой.
//  3. В окне — МП-оценка (μ, σ) усечённого нормального распределения; доля «здоровых» =
//     n_окна / (N·P(окно)). Согласие — χ² по гистограмме в окне + штраф, если модель предсказывает
//     «здоровых» вне окна больше, чем наблюдается (ограничение TML).
//
// λ ∈ [0; 1]: «здоровые» распределения лабораторных показателей скошены вправо (от логнормального
// до нормального); отрицательные λ позволяют описать смесь одной «длиннохвостой» кривой.
func TML(xs []float64) *TMLResult {
	n := len(xs)
	if n < 100 {
		return nil
	}
	shift := shiftFor(xs)
	var sumLog float64
	for _, x := range xs {
		sumLog += math.Log(x + shift)
	}
	bestBIC := math.Inf(1)
	var bestBC BoxCox
	var bestG gmm
	bestJ, iters := 0, 0
	for l := 0.0; l <= 1.0001; l += 0.1 {
		bc := BoxCox{Lambda: l, Shift: shift}
		y := bc.Apply(xs)
		for k := 1; k <= 3; k++ {
			g := fitGMM(y, k)
			iters++
			ll := g.ll + (l-1)*sumLog
			bic := -2*ll + float64(3*k)*math.Log(float64(n)) // 3k−1 параметров смеси + λ
			if bic < bestBIC {
				j := 0
				for q := range g.w {
					if g.w[q] > g.w[j] {
						j = q
					}
				}
				bestBIC, bestBC, bestG, bestJ = bic, bc, g, j
			}
		}
	}
	y := sortedCopy(bestBC.Apply(xs))
	a, b := healthyWindow(bestG, bestJ)
	f := fitTruncated(y, bestBC, a, b)
	if f == nil {
		return &TMLResult{N: n, Candidates: iters, Histogram: []HistBin{}}
	}
	res := &TMLResult{N: n, Lambda: Num(f.bc.Lambda), Shift: Num(shift), Mu: Num(f.mu), Sigma: Num(f.sigma),
		HealthyMean: Num(f.bc.Inv(f.mu)), HealthyShare: Num(f.share), WindowLow: Num(f.bc.Inv(f.a)),
		WindowHigh: Num(f.bc.Inv(f.b)), WindowN: f.nIn, Chi2: Num(f.chi2), DF: f.df, Candidates: iters,
		Components: len(bestG.w),
		Low:        Num(f.bc.Inv(f.mu - z975*f.sigma)), High: Num(f.bc.Inv(f.mu + z975*f.sigma)), Suitable: true}
	res.Histogram = histogram(xs, f)
	return res
}

// healthyWindow — окно усечения вокруг здоровой компоненты j.
func healthyWindow(g gmm, j int) (float64, float64) {
	mu, sd := g.mu[j], g.sd[j]
	a, b := mu-2.576*sd, mu+2.576*sd
	dens := func(q int, x float64) float64 {
		z := (x - g.mu[q]) / g.sd[q]
		return g.w[q] * math.Exp(-0.5*z*z) / g.sd[q]
	}
	other := func(x float64) float64 {
		var s float64
		for q := range g.w {
			if q != j {
				s += dens(q, x)
			}
		}
		return s
	}
	step := sd / 50
	for x := mu; x <= b; x += step {
		if other(x) > dens(j, x) {
			b = x
			break
		}
	}
	for x := mu; x >= a; x -= step {
		if other(x) > dens(j, x) {
			a = x
			break
		}
	}
	return a, b
}

// fitTruncated — МП усечённого нормального в окне [a, b] (y отсортирован) и χ²-согласие.
func fitTruncated(y []float64, bc BoxCox, a, b float64) *tmlFit {
	n := len(y)
	in := y[lowerBound(y, a):upperBound(y, b)]
	nIn := len(in)
	if nIn < 50 || !(b > a) {
		return nil
	}
	m0, sd0 := meanSD(in)
	if !(sd0 > 0) {
		return nil
	}
	nf := float64(nIn)
	var sum, sum2 float64
	for _, v := range in {
		sum += v
		sum2 += v * v
	}
	nll := func(p [2]float64) float64 {
		mu, sg := p[0], math.Exp(p[1])
		pw := normCDF((b-mu)/sg) - normCDF((a-mu)/sg)
		if pw <= 1e-12 {
			return 1e300
		}
		ss := sum2 - 2*mu*sum + nf*mu*mu
		return nf*math.Log(sg) + ss/(2*sg*sg) + nf*math.Log(pw)
	}
	pt, _ := nelderMead(nll, [2]float64{m0, math.Log(sd0)}, [2]float64{0.3 * sd0, 0.3}, 500)
	mu, sg := pt[0], math.Exp(pt[1])
	pw := normCDF((b-mu)/sg) - normCDF((a-mu)/sg)
	if pw <= 0 {
		return nil
	}
	healthy := nf / pw
	share := healthy / float64(n)

	// χ² по гистограмме на шкале Box-Cox
	lo, hi := quantile7(y, 0.001), quantile7(y, 0.999)
	nb := int(math.Round(2 * math.Cbrt(float64(n))))
	if nb < 30 {
		nb = 30
	}
	if nb > 80 {
		nb = 80
	}
	w := (hi - lo) / float64(nb)
	cnt := make([]float64, nb)
	for _, v := range y {
		k := int((v - lo) / w)
		if k >= 0 && k < nb {
			cnt[k]++
		}
	}
	var chi2 float64
	df := 0
	for k := 0; k < nb; k++ {
		l, u := lo+float64(k)*w, lo+float64(k+1)*w
		e := healthy * (normCDF((u-mu)/sg) - normCDF((l-mu)/sg))
		mid := (l + u) / 2
		if mid >= a && mid <= b {
			if e >= 1 {
				chi2 += (cnt[k] - e) * (cnt[k] - e) / e
				df++
			}
		} else if e > cnt[k] && e >= 1 {
			chi2 += (e - cnt[k]) * (e - cnt[k]) / e
		}
	}
	df -= 2
	if df < 1 {
		df = 1
	}
	f := &tmlFit{bc: bc, mu: mu, sigma: sg, share: math.Min(share, 1), a: a, b: b, nIn: nIn, chi2: chi2, df: df, score: chi2 / float64(df)}
	f.pval = stats.ChiSquareSF(chi2, float64(df))
	return f
}

func lowerBound(s []float64, v float64) int {
	lo, hi := 0, len(s)
	for lo < hi {
		m := (lo + hi) / 2
		if s[m] < v {
			lo = m + 1
		} else {
			hi = m
		}
	}
	return lo
}

func upperBound(s []float64, v float64) int {
	lo, hi := 0, len(s)
	for lo < hi {
		m := (lo + hi) / 2
		if s[m] <= v {
			lo = m + 1
		} else {
			hi = m
		}
	}
	return lo
}

// histogram — гистограмма в исходной шкале с ожидаемыми частотами «здоровой» модели.
func histogram(xs []float64, f *tmlFit) []HistBin {
	s := sortedCopy(xs)
	lo, hi := s[0], quantile7(s, 0.995)
	if !(hi > lo) {
		hi = lo + 1
	}
	const nb = 60
	w := (hi - lo) / nb
	bins := make([]HistBin, nb)
	healthy := float64(len(xs)) * f.share
	for i := range bins {
		a, b := lo+float64(i)*w, lo+float64(i+1)*w
		za, zb := (f.bc.Fwd(a)-f.mu)/f.sigma, (f.bc.Fwd(b)-f.mu)/f.sigma
		pa := 0.0
		if !math.IsNaN(za) {
			pa = normCDF(za)
		}
		m := 0.0
		if !math.IsNaN(zb) {
			m = healthy * (normCDF(zb) - pa)
		}
		bins[i] = HistBin{Lo: Num(a), Hi: Num(b), Mid: Num((a + b) / 2), Model: Num(m)}
	}
	for _, v := range s {
		k := int((v - lo) / w)
		if k >= nb {
			if v <= hi {
				k = nb - 1
			} else {
				continue
			}
		}
		bins[k].Count++
	}
	return bins
}
