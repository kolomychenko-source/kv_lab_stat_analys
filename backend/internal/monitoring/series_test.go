package monitoring

import (
	"math"
	"testing"
	"time"
)

func eqp(v int64) *int64 { return &v }

func mkObs(date, sex string, age int, v float64, eq *int64, name string) obs {
	return obs{date: date, sex: sex, age: age, value: v, equipID: eq, equipName: name}
}

func TestSplitByEquipment(t *testing.T) {
	vals := []obs{
		mkObs("2026-12-01", SexMale, 30, 5, eqp(20), "B"),
		mkObs("2026-12-01", SexMale, 31, 6, eqp(10), "A"),
		mkObs("2026-12-01", SexMale, 32, 7, eqp(20), "B"),
		mkObs("2026-12-01", SexMale, 33, 8, nil, "Неизвестный"),
	}
	devs, comb, with := splitByEquipment(Config{}, vals)
	if !with || len(comb) != 4 || len(devs) != 2 {
		t.Fatalf("все анализаторы: devs=%d comb=%d with=%v", len(devs), len(comb), with)
	}
	if *devs[0].id != 10 || devs[0].name != "A" || len(devs[0].vals) != 1 || *devs[1].id != 20 || len(devs[1].vals) != 2 {
		t.Fatalf("группы приборов: %+v", devs)
	}
	// Прибор задан в конфигурации: одна серия, без сводной, даже без значений.
	cfg := Config{EquipmentID: eqp(20)}
	devs, comb, with = splitByEquipment(cfg, nil)
	if with || comb != nil || len(devs) != 1 || *devs[0].id != 20 {
		t.Fatalf("прибор конфигурации: %+v %v %v", devs, comb, with)
	}
	// Недавно работавший прибор без данных за сутки получает пустую группу.
	devs, _, _ = splitByEquipment(Config{}, vals[:1])
	devs = addMissingEquipment(devs, map[int64]string{10: "A", 20: "B"})
	if len(devs) != 2 || *devs[0].id != 10 || len(devs[0].vals) != 0 || devs[0].name != "A" {
		t.Fatalf("пропавший прибор: %+v", devs)
	}
}

// TestShiftNotDiluted — сдвиг одного из трёх приборов виден в его серии и размывается в сводной.
func TestShiftNotDiluted(t *testing.T) {
	var vals []obs
	for i := 0; i < 30; i++ {
		vals = append(vals, mkObs("2026-12-01", SexMale, 30, 100, eqp(1), "A"))
		vals = append(vals, mkObs("2026-12-01", SexMale, 30, 100, eqp(2), "B"))
		vals = append(vals, mkObs("2026-12-01", SexMale, 30, 110, eqp(3), "C")) // C сдвинут на 10%
	}
	devs, comb, _ := splitByEquipment(Config{}, vals)
	cfg := Config{EWMALambda: 0.2, CUSUMk: 0.5, CUSUMh: 5, MinN: 20}
	bl := &SeriesBaseline{Target: 100, Sigma: 1, End: "2026-11-01"}
	alerts := 0
	for _, g := range devs {
		all, _, _ := groupValues(cfg, nil, g.vals)
		r := ComputePoint(cfg, "2026-12-01", SeriesKey{Sex: SexMale, EquipmentID: g.id}, all, nil, bl, false)
		if *g.id == 3 {
			if *r.Stat.Median != 110 || len(r.Alerts) == 0 {
				t.Fatalf("сдвинутый прибор: медиана %v, тревоги %+v", *r.Stat.Median, r.Alerts)
			}
		} else if len(r.Alerts) != 0 {
			t.Fatalf("прибор %d без сдвига дал тревоги: %+v", *g.id, r.Alerts)
		}
		alerts += len(r.Alerts)
	}
	all, _, _ := groupValues(cfg, nil, comb)
	r := ComputePoint(cfg, "2026-12-01", SeriesKey{Sex: SexMale}, all, nil, bl, true)
	if *r.Stat.Median != 100 || len(r.Alerts) != 0 {
		t.Fatalf("сводная: медиана %v (сдвиг размыт), тревоги %+v", *r.Stat.Median, r.Alerts)
	}
	if alerts == 0 {
		t.Fatal("нет тревог по сдвинутому прибору")
	}
}

func TestBaselineSeries(t *testing.T) {
	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 5)
	var vals []obs
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		ds := d.Format("2006-01-02")
		shift := float64(d.Day()%3) * 0.1
		for i := 0; i < 5; i++ {
			vals = append(vals, mkObs(ds, SexMale, 30, 5+shift, eqp(1), "A"))
			vals = append(vals, mkObs(ds, SexMale, 70, 7+shift, eqp(2), "B"))
		}
		// прибор 3 — мало дней
		if d.Day() < 3 {
			for i := 0; i < 5; i++ {
				vals = append(vals, mkObs(ds, SexMale, 30, 9, eqp(3), "C"))
			}
		}
	}
	ranges := []AgeRange{{ID: 11, From: 18, To: 59}, {ID: 12, From: 60, To: 120}}
	cfg := Config{ID: 7, MinN: 3}
	res, save := computeBaselines(cfg, baselineSeries(cfg, ranges, vals), from, to)
	byKey := map[string]BaselineSeriesResult{}
	for _, r := range res {
		byKey[SeriesKey{Sex: r.Sex, AgeRangeID: r.AgeRangeID, EquipmentID: r.EquipmentID}.id()] = r
	}
	a := byKey[SeriesKey{Sex: SexMale, EquipmentID: eqp(1)}.id()]
	b := byKey[SeriesKey{Sex: SexMale, EquipmentID: eqp(2)}.id()]
	c := byKey[SeriesKey{Sex: SexMale, EquipmentID: eqp(3)}.id()]
	if a.Status != BaselineOK || b.Status != BaselineOK || c.Status != BaselineInsufficient {
		t.Fatalf("статусы: A=%s B=%s C=%s", a.Status, b.Status, c.Status)
	}
	if *a.Target >= 6 || *b.Target <= 6 || a.EquipmentName != "A" {
		t.Fatalf("μ0 приборов не смешаны: A=%v B=%v", *a.Target, *b.Target)
	}
	// возрастная группа 18–59 у прибора 2 — нет значений, серии нет
	if _, ok := byKey[SeriesKey{Sex: SexMale, AgeRangeID: eqp(11), EquipmentID: eqp(2)}.id()]; ok {
		t.Fatal("лишняя серия возрастной группы")
	}
	if r, ok := byKey[SeriesKey{Sex: SexMale, AgeRangeID: eqp(12), EquipmentID: eqp(2)}.id()]; !ok || r.Status != BaselineOK {
		t.Fatalf("серия возрастной группы прибора B: %+v", r)
	}
	if comb := byKey[SeriesKey{Sex: SexMale}.id()]; comb.Status != BaselineOK || comb.EquipmentID != nil {
		t.Fatalf("сводная серия: %+v", comb)
	}
	if res[len(res)-1].EquipmentID != nil {
		t.Fatal("сводные серии должны быть в конце списка")
	}
	for _, s := range save {
		if s.Start != "2026-11-01" || s.End != "2026-11-06" || s.ConfigID != 7 || s.Sigma <= 0 {
			t.Fatalf("сохраняемая базовая линия: %+v", s)
		}
	}
	// Прибор в конфигурации — сводных серий нет.
	cfg.EquipmentID = eqp(1)
	res, _ = computeBaselines(cfg, baselineSeries(cfg, nil, vals[:0]), from, to)
	if len(res) != 0 {
		t.Fatalf("пустые данные: %+v", res)
	}
}

// TestChainRecompute — пересчёт цепочки из сохранённых точек совпадает с расчётом при сборе.
func TestChainRecompute(t *testing.T) {
	cfg := Config{EWMALambda: 0.2, CUSUMk: 0.5, CUSUMh: 5, MinN: 3}
	bl := &SeriesBaseline{Target: 100, Sigma: 2, End: "2026-11-30"}
	k := SeriesKey{Sex: SexFemale, EquipmentID: eqp(5)}
	days := [][]float64{{101, 101, 101}, {103, 103, 103}, {1}, {104, 104, 104}}
	var prev, stored []DailyStat
	for i, xs := range days {
		r := ComputePoint(cfg, time.Date(2026, 12, i+1, 0, 0, 0, 0, time.UTC).Format("2006-01-02"), k, xs, prev, bl, false)
		prev = append([]DailyStat{r.Stat}, prev...)
		stored = append(stored, r.Stat)
	}
	prev = nil
	for i, st := range stored {
		st.EWMA, st.CUSUMPos = nil, 99 // испорченная цепочка
		r := chainPoint(cfg, st, prev, bl, false)
		if !near(r.Stat.CUSUMPos, stored[i].CUSUMPos) || !near(*r.Stat.EWMA, *stored[i].EWMA) {
			t.Fatalf("точка %d: %+v ≠ %+v", i, r.Stat, stored[i])
		}
		prev = append([]DailyStat{r.Stat}, prev...)
	}
}

func TestAfterPeriodWarning(t *testing.T) {
	cases := []struct{ last, to, want string }{
		{"", "2026-11-30", WarnNoDataAfterPeriod},
		{"2026-11-30", "2026-11-30", WarnNoDataAfterPeriod},
		{"2026-11-01", "2026-11-30", WarnNoDataAfterPeriod},
		{"2026-12-01", "2026-11-30", ""},
	}
	for _, c := range cases {
		if got := afterPeriodWarning(c.last, c.to); got != c.want {
			t.Errorf("afterPeriodWarning(%q,%q)=%q, want %q", c.last, c.to, got, c.want)
		}
	}
}

func TestChartLimitsNormalize(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	ok := ChartLimits{Compare: map[string]Limit{"M": {Min: f(1), Max: f(2)}, "F": {}}, Median: map[string]Limit{"F": {Max: f(5)}}}
	if err := ok.Normalize(); err != nil {
		t.Fatal(err)
	}
	if _, has := ok.Compare["F"]; has || len(ok.Median) != 1 {
		t.Fatalf("пустые границы не удалены: %+v", ok)
	}
	for _, bad := range []ChartLimits{
		{Compare: map[string]Limit{"X": {Min: f(1)}}},
		{Median: map[string]Limit{"M": {Min: f(3), Max: f(2)}}},
		{Median: map[string]Limit{"M": {Min: f(math.NaN())}}},
	} {
		if err := bad.Normalize(); err != ErrBadLimits {
			t.Fatalf("ждали ErrBadLimits для %+v, получили %v", bad, err)
		}
	}
}
