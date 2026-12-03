package monitoring

import (
	"math"
	"testing"
	"time"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestComputeDescriptive(t *testing.T) {
	cases := []struct {
		name string
		in   []float64
		trim float64
		want DescStat
	}{
		{"один элемент", []float64{5}, 0.05, DescStat{N: 1, Mean: 5, Median: 5, TrimmedMean: 5, SD: 0, IQR: 0, P10: 5, P25: 5, P75: 5, P90: 5, Min: 5, Max: 5}},
		// 1..10: медиана 5.5, P25 = 1+0.25*9 = 3.25, P75 = 7.75, P10 = 1.9, P90 = 9.1, SD = sqrt(82.5/9)
		{"1..10", []float64{10, 9, 8, 7, 6, 5, 4, 3, 2, 1}, 0.1, DescStat{N: 10, Mean: 5.5, Median: 5.5, TrimmedMean: 5.5,
			SD: math.Sqrt(82.5 / 9), IQR: 4.5, P10: 1.9, P25: 3.25, P75: 7.75, P90: 9.1, Min: 1, Max: 10}},
		// усечение 10% от 10 значений отбрасывает по одному с каждого хвоста: среднее 2..9 без выброса 100
		{"выброс", []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 100}, 0.1, DescStat{N: 10, Mean: 14.5, Median: 5.5, TrimmedMean: 5.5,
			SD: 0, IQR: 4.5, P10: 1.9, P25: 3.25, P75: 7.75, P90: 18.1, Min: 1, Max: 100}},
	}
	for _, c := range cases {
		got := ComputeDescriptive(c.in, c.trim)
		w := c.want
		if got.N != w.N || !near(got.Mean, w.Mean) || !near(got.Median, w.Median) || !near(got.TrimmedMean, w.TrimmedMean) ||
			!near(got.IQR, w.IQR) || !near(got.P10, w.P10) || !near(got.P25, w.P25) || !near(got.P75, w.P75) ||
			!near(got.P90, w.P90) || got.Min != w.Min || got.Max != w.Max {
			t.Errorf("%s: получено %+v, ожидалось %+v", c.name, got, w)
		}
		if c.name != "выброс" && !near(got.SD, w.SD) {
			t.Errorf("%s: SD %v, ожидалось %v", c.name, got.SD, w.SD)
		}
	}
	if e := ComputeDescriptive(nil, 0.05); e.N != 0 || !math.IsNaN(e.Median) {
		t.Errorf("пустая выборка: %+v", e)
	}
}

func TestUpdateEWMA(t *testing.T) {
	if got := UpdateEWMA(10, nil, 0.2); got != 10 {
		t.Fatalf("первая точка: %v", got)
	}
	prev := 10.0
	cases := []struct{ x, want float64 }{{15, 11}, {15, 11.8}, {5, 10.44}}
	for _, c := range cases {
		got := UpdateEWMA(c.x, &prev, 0.2)
		if !near(got, c.want) {
			t.Fatalf("x=%v: %v, ожидалось %v", c.x, got, c.want)
		}
		prev = got
	}
}

func TestUpdateCUSUM(t *testing.T) {
	// target=100, sigma=2, k=0.5
	cases := []struct {
		x, pp, pn, wantPos, wantNeg float64
	}{
		{100, 0, 0, 0, 0},     // z=0
		{104, 0, 0, 1.5, 0},   // z=2 → pos=2-0.5
		{104, 1.5, 0, 3, 0},   // накопление
		{96, 3, 0, 0.5, 1.5},  // z=-2 → pos=3-2-0.5, neg=0+2-0.5
		{101, 0, 0.2, 0, 0},   // z=0.5 → pos=0, neg=max(0,0.2-0.5-0.5)
		{90, 0, 4.0, 0, 8.5},  // z=-5
		{110, 0.4, 0, 4.9, 0}, // z=5: 0.4+5-0.5
	}
	for _, c := range cases {
		p, n := UpdateCUSUM(c.x, 100, 2, 0.5, c.pp, c.pn)
		if !near(p, c.wantPos) || !near(n, c.wantNeg) {
			t.Errorf("x=%v: (%v,%v), ожидалось (%v,%v)", c.x, p, n, c.wantPos, c.wantNeg)
		}
	}
	if p, n := UpdateCUSUM(200, 100, 0, 0.5, 1, 2); p != 1 || n != 2 {
		t.Errorf("sigma=0 должен оставлять суммы: %v %v", p, n)
	}
}

func has(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

func TestDetectAlerts(t *testing.T) {
	up := []float64{101, 102, 101, 103, 101, 102, 101}
	a := DetectAlerts(up, 100.5, 6, 0, 5, 100, 2)
	if !has(a, AlertTrendUp) || !has(a, AlertCUSUMPos) || has(a, AlertEWMAHigh) {
		t.Fatalf("тренд вверх + CUSUM+: %v", a)
	}
	a = DetectAlerts([]float64{99, 98, 97}, 95, 0, 6, 5, 100, 2)
	if !has(a, AlertEWMALow) || !has(a, AlertCUSUMNeg) || has(a, AlertTrendDown) {
		t.Fatalf("EWMA низ + CUSUM−: %v", a)
	}
	if a := DetectAlerts([]float64{99, 101, 99, 101, 99, 101, 99}, 100, 1, 1, 5, 100, 2); len(a) != 0 {
		t.Fatalf("нет тревог: %v", a)
	}
	if a := DetectAlerts(up, 200, 100, 100, 5, 100, 0); a != nil {
		t.Fatalf("без σ тревог нет: %v", a)
	}
}

func TestComputePoint(t *testing.T) {
	cfg := Config{ID: 1, Sex: SexBoth, EWMALambda: 0.2, CUSUMk: 0.5, CUSUMh: 5, MinN: 3}
	bl := &SeriesBaseline{Target: 100, Sigma: 2, End: "2026-11-20"}
	k := SeriesKey{Sex: SexMale}
	prevE := 100.0
	prev := []DailyStat{{StatDate: "2026-11-30", N: 10, Median: &prevE, EWMA: &prevE, CUSUMPos: 4, CUSUMNeg: 0}}
	r := ComputePoint(cfg, "2026-12-01", k, []float64{104, 104, 104}, prev, bl, false)
	if r.Stat.N != 3 || !near(*r.Stat.EWMA, 100.8) || !near(r.Stat.CUSUMPos, 5.5) {
		t.Fatalf("точка: %+v", r.Stat)
	}
	if len(r.Alerts) != 1 || r.Alerts[0].AlertType != AlertCUSUMPos {
		t.Fatalf("ожидалась тревога CUSUM+: %+v", r.Alerts)
	}
	// Справочная (сводная по приборам) серия: статистика и CUSUM есть, тревог нет.
	r = ComputePoint(cfg, "2026-12-01", k, []float64{104, 104, 104}, prev, bl, true)
	if !near(r.Stat.CUSUMPos, 5.5) || len(r.Alerts) != 0 {
		t.Fatalf("справочная серия: %+v %+v", r.Stat, r.Alerts)
	}
	// Без базовой линии серии — только EWMA, без CUSUM и тревог.
	r = ComputePoint(cfg, "2026-12-01", k, []float64{104, 104, 104}, prev, nil, false)
	if r.Stat.CUSUMPos != 0 || len(r.Alerts) != 0 || !near(*r.Stat.EWMA, 100.8) {
		t.Fatalf("без базовой линии: %+v %+v", r.Stat, r.Alerts)
	}
	// Предыдущая точка в периоде базовой линии — CUSUM начинается с нуля.
	prev[0].StatDate = "2026-11-15"
	r = ComputePoint(cfg, "2026-12-01", k, []float64{104, 104, 104}, prev, bl, false)
	if !near(r.Stat.CUSUMPos, 1.5) || len(r.Alerts) != 0 {
		t.Fatalf("сброс CUSUM: %+v %+v", r.Stat, r.Alerts)
	}
	// Мало данных: перенос EWMA/CUSUM, тревога low_n только для агрегированной строки.
	prev[0].StatDate = "2026-11-30"
	r = ComputePoint(cfg, "2026-12-01", k, []float64{150}, prev, bl, false)
	if r.Stat.N != 1 || *r.Stat.EWMA != 100 || r.Stat.CUSUMPos != 4 || len(r.Alerts) != 1 || r.Alerts[0].AlertType != AlertLowN {
		t.Fatalf("low_n: %+v %+v", r.Stat, r.Alerts)
	}
	if r = ComputePoint(cfg, "2026-12-01", k, []float64{150}, prev, bl, true); len(r.Alerts) != 0 {
		t.Fatalf("low_n в справочной серии: %+v", r.Alerts)
	}
	age := int64(2)
	if r = ComputePoint(cfg, "2026-12-01", SeriesKey{Sex: SexMale, AgeRangeID: &age}, nil, prev, bl, false); len(r.Alerts) != 0 || r.Stat.Median != nil {
		t.Fatalf("пустая возрастная группа: %+v %+v", r.Stat, r.Alerts)
	}
}

func TestNormalizeEvent(t *testing.T) {
	eq := int64(15)
	in := EventInput{TestCode: " 10-D ", EquipmentID: &eq, EventType: "recalibration", EventDate: "2026-12-01"}
	if err := in.Normalize(time.UTC); err != nil || in.EventType != EventCalibration || in.TestCode != "10-D" || in.Source != "manual" {
		t.Fatalf("%v %+v", err, in)
	}
	at := time.Date(2026, 12, 1, 22, 30, 0, 0, time.UTC)
	ist, _ := time.LoadLocation("Europe/Istanbul")
	in = EventInput{TestCode: "10-D", EventType: EventQC, EventAt: &at, Source: "external"}
	if err := in.Normalize(ist); err != nil || in.EventDate != "2026-12-02" {
		t.Fatalf("дата из eventAt в часовом поясе: %v %+v", err, in)
	}
	for _, bad := range []EventInput{{TestCode: "x", EventType: "zzz"}, {EventType: EventQC}, {TestCode: "x", EventType: EventQC, EventDate: "01.12.2026"}} {
		b := bad
		if err := b.Normalize(time.UTC); err == nil {
			t.Fatalf("ожидалась ошибка: %+v", bad)
		}
	}
}
