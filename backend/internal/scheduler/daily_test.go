package scheduler

import (
	"testing"
	"time"
)

func TestCollectHour(t *testing.T) {
	cases := []struct {
		m    map[string]string
		job  string
		want int
	}{
		{map[string]string{}, JobCollectQC, DefaultCollectHour},
		{map[string]string{"qc_collect_hour": "5"}, JobCollectQC, 5},
		{map[string]string{"qc_collect_hour": "5"}, JobCollectMonitoring, DefaultCollectHour},
		{map[string]string{"monitoring_collect_hour": "0"}, JobCollectMonitoring, 0},
		{map[string]string{"monitoring_collect_hour": "24"}, JobCollectMonitoring, DefaultCollectHour},
		{map[string]string{"monitoring_collect_hour": "-1"}, JobCollectMonitoring, DefaultCollectHour},
	}
	for _, c := range cases {
		if got := CollectHour(c.m, c.job); got != c.want {
			t.Errorf("CollectHour(%v, %s) = %d, want %d", c.m, c.job, got, c.want)
		}
	}
}

func TestNextDaily(t *testing.T) {
	loc := time.FixedZone("MSK", 3*3600)
	now := time.Date(2026, 12, 4, 10, 30, 15, 0, loc)
	if n := nextDaily(now, 12, false); !n.Equal(time.Date(2026, 12, 4, 12, 0, 0, 0, loc)) {
		t.Errorf("час ещё не наступил: %v", n)
	}
	if n := nextDaily(now, 2, true); !n.Equal(time.Date(2026, 12, 5, 2, 0, 0, 0, loc)) {
		t.Errorf("уже запускалось сегодня: %v", n)
	}
	if n := nextDaily(now, 2, false); !n.Equal(time.Date(2026, 12, 4, 10, 31, 0, 0, loc)) {
		t.Errorf("час прошёл, но не запускалось — ближайший такт: %v", n)
	}
}
