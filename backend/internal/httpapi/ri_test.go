package httpapi

import (
	"testing"
	"time"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/lis"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/ri"
)

func TestRIMonths(t *testing.T) {
	d := func(s string) time.Time { v, _ := time.Parse("2006-01-02", s); return v }
	m := riMonths(d("2026-01-15"), d("2026-03-10"))
	if len(m) != 3 || !m[0][1].Equal(d("2026-01-31")) || !m[1][0].Equal(d("2026-02-01")) ||
		!m[1][1].Equal(d("2026-02-28")) || !m[2][1].Equal(d("2026-03-10")) {
		t.Fatalf("неверное деление по месяцам: %v", m)
	}
}

func TestValidateRI(t *testing.T) {
	base := func() riCreateIn {
		return riCreateIn{TestCode: "64-01", Sex: 2, PeriodFrom: "2025-01-01", PeriodTo: "2025-12-31",
			AgeGroups: []ri.AgeGroup{{Min: 18, Max: 29}, {Min: 30, Max: 39}}}
	}
	in := base()
	if _, _, c := validateRI(&in); c != "" {
		t.Fatalf("ожидалась корректная заявка, код %s", c)
	}
	cases := map[string]func(*riCreateIn){
		"bad_sex":            func(i *riCreateIn) { i.Sex = 0 },
		"bad_period":         func(i *riCreateIn) { i.PeriodTo = "2027-06-01" },
		"bad_age_groups":     func(i *riCreateIn) { i.AgeGroups = nil },
		"age_groups_overlap": func(i *riCreateIn) { i.AgeGroups[1].Min = 29 },
		"bad_test_code":      func(i *riCreateIn) { i.TestCode = " " },
		"bad_manuf_ref": func(i *riCreateIn) {
			lo, hi := 5.0, 2.0 // нижняя ≥ верхней
			i.AgeGroups[0].ManufLow, i.AgeGroups[0].ManufHigh = &lo, &hi
		},
	}
	for want, mod := range cases {
		in := base()
		mod(&in)
		if _, _, c := validateRI(&in); c != want {
			t.Errorf("ожидался код %s, получен %q", want, c)
		}
	}
}

func TestValidateRIManufBounds(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	in := riCreateIn{TestCode: "64-01", Sex: 2, PeriodFrom: "2025-01-01", PeriodTo: "2025-12-31",
		AgeGroups: []ri.AgeGroup{{Min: 18, Max: 29, ManufHigh: f(2.6)}, {Min: 30, Max: 39, ManufLow: f(0.35), ManufHigh: f(2.6)}}}
	if _, _, c := validateRI(&in); c != "" {
		t.Fatalf("одна или обе границы производителя допустимы, код %s", c)
	}
	in.AgeGroups[0].ManufHigh = f(-1)
	if _, _, c := validateRI(&in); c != "bad_manuf_ref" {
		t.Fatalf("отрицательная граница: ожидался bad_manuf_ref, получен %q", c)
	}
}

func TestValidateRIEquipment(t *testing.T) {
	base := func() riCreateIn {
		return riCreateIn{TestCode: "31-01", Sex: 2, PeriodFrom: "2026-01-01", PeriodTo: "2026-06-30",
			AgeGroups: []ri.AgeGroup{{Min: 18, Max: 50}}}
	}
	in := base()
	in.Equipment = &lis.EquipmentRef{ID: 67097919, Code: " 31 ", Name: " Mindray BS800 "}
	if _, _, c := validateRI(&in); c != "" || in.Analyzer == nil || *in.Analyzer != "Mindray BS800" || in.Equipment.Code != "31" {
		t.Fatalf("код %q, analyzer %v, eq %+v", c, in.Analyzer, in.Equipment)
	}
	in = base()
	in.Equipment = &lis.EquipmentRef{}
	if _, _, c := validateRI(&in); c != "" || in.Equipment != nil || in.Analyzer != nil {
		t.Fatalf("пустой прибор = все: %q %+v", c, in.Equipment)
	}
	in = base()
	in.Equipment = &lis.EquipmentRef{ID: -1, Code: "x"}
	if _, _, c := validateRI(&in); c != "bad_equipment" {
		t.Fatalf("ожидался bad_equipment, получено %q", c)
	}
}
