package monitoring

import "testing"

func TestSexesOf(t *testing.T) {
	if g := sexesOf(SexBoth); len(g) != 2 || g[0] != SexMale || g[1] != SexFemale {
		t.Fatalf("both: %v", g)
	}
	if g := sexesOf(SexFemale); len(g) != 1 || g[0] != SexFemale {
		t.Fatalf("F: %v", g)
	}
}

func TestGroupValues(t *testing.T) {
	lo, hi := 3.0, 6.0
	ranges := []AgeRange{{ID: 1, From: 18, To: 40}, {ID: 2, From: 41, To: 99}}
	vals := []obs{
		{date: "2026-11-01", age: 30, sex: SexMale, value: 4, refLow: &lo, refHigh: &hi},
		{date: "2026-11-01", age: 50, sex: SexMale, value: 5},
		{date: "2026-11-01", age: 10, sex: SexMale, value: 9}, // вне групп
	}
	all, by, raw := groupValues(Config{ID: 7, AgeRangeIDs: []int64{1, 2}}, ranges, vals)
	if len(all) != 2 || len(by[0]) != 1 || len(by[1]) != 1 || len(raw) != 2 {
		t.Fatalf("all=%v by=%v raw=%d", all, by, len(raw))
	}
	if raw[0].AgeRangeID == nil || *raw[0].AgeRangeID != 1 || raw[0].RefLow == nil || raw[0].Sex != SexMale || raw[0].ConfigID != 7 {
		t.Fatalf("raw[0]=%+v", raw[0])
	}
	// без групп в конфигурации — все значения, age_range_id для значения вне групп = nil
	all, _, raw = groupValues(Config{ID: 7}, ranges, vals)
	if len(all) != 3 || len(raw) != 3 || raw[2].AgeRangeID != nil {
		t.Fatalf("без групп: all=%v raw=%+v", all, raw)
	}
}

func TestGroupInputNormalize(t *testing.T) {
	in := GroupInput{Name: "  "}
	if err := in.Normalize(); err == nil || err.Error() != "group_name_required" {
		t.Fatalf("пустое имя: %v", err)
	}
	in = GroupInput{Name: " Биохимия "}
	if err := in.Normalize(); err != nil || in.Name != "Биохимия" || in.SortOrder == nil || *in.SortOrder != 0 {
		t.Fatalf("%+v %v", in, err)
	}
}
