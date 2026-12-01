package ri

import (
	"math"
)

// gmm — смесь нормальных распределений (одномерная).
type gmm struct {
	w, mu, sd []float64
	ll        float64
}

// fitGMM — EM-алгоритм для смеси k нормальных; начальные центры — квантили выборки (детерминированно).
func fitGMM(y []float64, k int) gmm {
	s := sortedCopy(y)
	n := float64(len(y))
	g := gmm{w: make([]float64, k), mu: make([]float64, k), sd: make([]float64, k)}
	_, sd0 := meanSD(y)
	for j := 0; j < k; j++ {
		g.w[j] = 1 / float64(k)
		g.mu[j] = quantile7(s, (float64(j)+0.5)/float64(k))
		g.sd[j] = sd0 / float64(k)
	}
	resp := make([]float64, len(y)*k)
	prev := math.Inf(-1)
	minSD := sd0 * 1e-3
	for it := 0; it < 500; it++ {
		// E-шаг
		var ll float64
		for i, v := range y {
			var tot float64
			for j := 0; j < k; j++ {
				z := (v - g.mu[j]) / g.sd[j]
				p := g.w[j] * math.Exp(-0.5*z*z) / (g.sd[j] * math.Sqrt(2*math.Pi))
				resp[i*k+j] = p
				tot += p
			}
			if tot <= 0 {
				tot = 1e-300
			}
			for j := 0; j < k; j++ {
				resp[i*k+j] /= tot
			}
			ll += math.Log(tot)
		}
		// M-шаг
		for j := 0; j < k; j++ {
			var sw, swx float64
			for i, v := range y {
				r := resp[i*k+j]
				sw += r
				swx += r * v
			}
			if sw < 1e-9 {
				continue
			}
			m := swx / sw
			var ss float64
			for i, v := range y {
				ss += resp[i*k+j] * (v - m) * (v - m)
			}
			g.w[j], g.mu[j], g.sd[j] = sw/n, m, math.Max(math.Sqrt(ss/sw), minSD)
		}
		g.ll = ll
		if math.Abs(ll-prev) < 1e-8*(1+math.Abs(ll)) {
			break
		}
		prev = ll
	}
	return g
}
