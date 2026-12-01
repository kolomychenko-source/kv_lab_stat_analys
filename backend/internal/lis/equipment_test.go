package lis

import (
	"math"
	"os"
	"testing"
)

func loadEquipmentFixture(t *testing.T) *Response {
	t.Helper()
	body, err := os.ReadFile("testdata/kvapi_stats_31-01_equipment.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Parse(body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return r
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// Текущий формат KVAPI: byEquipment, values[].equipment, filterParams — объект, normLow отсутствует.
func TestParseEquipmentFormat(t *testing.T) {
	r := loadEquipmentFixture(t)
	if r.Count != 364 || r.HighCount != 144 || len(r.Values) != 12 || len(r.ByEquipment) != 3 {
		t.Fatalf("count=%d high=%d values=%d byEquipment=%d", r.Count, r.HighCount, len(r.Values), len(r.ByEquipment))
	}
	e := r.ByEquipment[0]
	if e.EquipmentID != 67097919 || e.Equipment != "Mindray BS800" || e.Count != 317 || e.HighCount != 127 || *e.MedianValue != 4.87 {
		t.Fatalf("bad byEquipment[0]: %+v", e)
	}
	ids := r.EquipmentIDs()
	if len(ids) != 3 || ids["Mindray BS800"] != 67097919 || ids["Mindray BS800."] != 103842204 || ids["Mindray Cl2000Bs800"] != 102557306 {
		t.Fatalf("bad ids: %v", ids)
	}
	v := r.Values[0]
	if v.EquipmentName() != "Mindray Cl2000Bs800" || v.NormLow != nil || v.NormHigh == nil || *v.NormHigh != 5.2 || v.Analyzer != nil {
		t.Fatalf("bad value: %+v", v)
	}
	fp := r.Filter()
	if fp.TestCode != "31-01" || fp.Sex == nil || *fp.Sex != 2 || *fp.AgeFrom != 10 || *fp.AgeTo != 50 || fp.DateFrom != "2026-11-25" || fp.TestName != "" {
		t.Fatalf("bad filter: %+v", fp)
	}
}

func TestEquipmentNameFallsBackToAnalyzer(t *testing.T) {
	old, cur, empty := "Old", "New", " "
	if (Value{Analyzer: &old}).EquipmentName() != "Old" || (Value{Equipment: &cur, Analyzer: &old}).EquipmentName() != "New" ||
		(Value{Equipment: &empty, Analyzer: &old}).EquipmentName() != "Old" || (Value{}).EquipmentName() != "" {
		t.Fatal("bad fallback")
	}
}

func TestFilterParamsStringForm(t *testing.T) {
	r, err := Parse([]byte(`{"filterParams":"TestCode=10-D&Sex=1;AgeFrom=18, AgeTo=60","count":0,"values":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	fp := r.Filter()
	if fp.TestCode != "10-D" || *fp.Sex != 1 || *fp.AgeFrom != 18 || *fp.AgeTo != 60 {
		t.Fatalf("bad filter: %+v", fp)
	}
	if (&Response{}).Filter().TestCode != "" {
		t.Fatal("empty filter")
	}
}

// Merge (Sex=1 + Sex=2): byEquipment объединяется по equipmentId, avg/median — по values прибора.
func TestMergeEquipment(t *testing.T) {
	women := loadEquipmentFixture(t)
	name := "Mindray BS800"
	f := func(x float64) *float64 { return &x }
	men := &Response{Count: 3, NormalCount: 2, HighCount: 1,
		ByEquipment: []EquipmentStats{
			{EquipmentID: 67097919, Equipment: name, Count: 2, MinValue: f(5), MaxValue: f(9.5), AvgValue: f(7.25), MedianValue: f(7.25), NormalCount: 1, HighCount: 1},
			{EquipmentID: 777, Equipment: "Sysmex", Count: 1, MinValue: f(1), MaxValue: f(1), AvgValue: f(1), MedianValue: f(1), NormalCount: 1},
		},
		Values: []Value{{Sex: 1, Value: f(5), Equipment: &name}, {Sex: 1, Value: f(9.5), Equipment: &name}},
	}
	m := Merge(women, men)
	if m.Count != 367 || len(m.Values) != 14 || len(m.ByEquipment) != 4 {
		t.Fatalf("count=%d values=%d byEquipment=%d", m.Count, len(m.Values), len(m.ByEquipment))
	}
	bs := m.ByEquipment[0]
	// values прибора: 3.92, 3.91, 3.72, 3.52 (жен.) + 5, 9.5 (муж.)
	if bs.EquipmentID != 67097919 || bs.Count != 319 || bs.NormalCount != 191 || bs.HighCount != 128 ||
		*bs.MinValue != 1.93 || *bs.MaxValue != 9.5 || !near(*bs.MedianValue, 3.915) || !near(*bs.AvgValue, (3.92+3.91+3.72+3.52+5+9.5)/6) {
		t.Fatalf("bad merged BS800: %+v min=%v max=%v avg=%v med=%v", bs, *bs.MinValue, *bs.MaxValue, *bs.AvgValue, *bs.MedianValue)
	}
	// прибор только из одного ответа и без values — агрегаты сохраняются
	sy := m.ByEquipment[3]
	if sy.EquipmentID != 777 || sy.Count != 1 || *sy.AvgValue != 1 || *sy.MedianValue != 1 {
		t.Fatalf("bad Sysmex: %+v", sy)
	}
	// «Mindray BS800.» — отдельный прибор, не сливается с «Mindray BS800»
	if m.ByEquipment[2].EquipmentID != 103842204 || m.ByEquipment[2].Count != 13 {
		t.Fatalf("bad BS800.: %+v", m.ByEquipment[2])
	}
}

// Одинаковое название у разных приборов — название неоднозначно, id по нему не определяется.
func TestEquipmentIDsAmbiguousName(t *testing.T) {
	r := &Response{ByEquipment: []EquipmentStats{{EquipmentID: 1, Equipment: "A"}, {EquipmentID: 2, Equipment: "A"}, {EquipmentID: 3, Equipment: "B"}}}
	ids := r.EquipmentIDs()
	if _, ok := ids["A"]; ok || ids["B"] != 3 {
		t.Fatalf("ids=%v", ids)
	}
}

// Старый формат без byEquipment — Merge не создаёт byEquipment.
func TestMergeOldFormatNoEquipment(t *testing.T) {
	f := 1.0
	m := Merge(&Response{Count: 1, Values: []Value{{Value: &f}}}, &Response{Count: 1, Values: []Value{{Value: &f}}})
	if m.ByEquipment != nil || m.Count != 2 || *m.MedianValue != 1 {
		t.Fatalf("bad: %+v", m)
	}
}
