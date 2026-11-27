package report

import (
	"testing"
	"time"
)

func TestPeriodFor(t *testing.T) {
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC) // среда
	cases := map[string][2]string{
		"prev_week":    {"2026-11-16", "2026-11-22"},
		"prev_month":   {"2026-10-01", "2026-10-31"},
		"last_7_days":  {"2026-11-18", "2026-11-24"},
		"last_30_days": {"2026-10-26", "2026-11-24"},
	}
	for pt, want := range cases {
		f, to, err := PeriodFor(pt, now)
		if err != nil {
			t.Fatal(err)
		}
		if f.Format("2006-01-02") != want[0] || to.Format("2006-01-02") != want[1] {
			t.Errorf("%s: got %s..%s want %v", pt, f.Format("2006-01-02"), to.Format("2006-01-02"), want)
		}
	}
	sun := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	f, to, _ := PeriodFor("prev_week", sun)
	if f.Format("2006-01-02") != "2026-11-16" || to.Format("2006-01-02") != "2026-11-22" {
		t.Errorf("sunday prev_week: %s..%s", f, to)
	}
	if _, _, err := PeriodFor("x", now); err == nil {
		t.Error("expected error")
	}
}
