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

func TestQCIntervalMin(t *testing.T) {
        cases := []struct {
                m    map[string]string
                want int
        }{
                {map[string]string{}, DefaultQCIntervalMin},
                {map[string]string{"qc_collect_interval_min": "abc"}, DefaultQCIntervalMin},
                {map[string]string{"qc_collect_interval_min": "0"}, 0},
                {map[string]string{"qc_collect_interval_min": "-5"}, 0},
                {map[string]string{"qc_collect_interval_min": "1"}, MinQCIntervalMin},
                {map[string]string{"qc_collect_interval_min": "15"}, 15},
                {map[string]string{"qc_collect_interval_min": "30"}, 30},
                {map[string]string{"qc_collect_interval_min": "5000"}, MaxQCIntervalMin},
        }
        for _, c := range cases {
                if got := QCIntervalMin(c.m); got != c.want {
                        t.Errorf("QCIntervalMin(%v) = %d, want %d", c.m, got, c.want)
                }
        }
}

func TestNextPeriodic(t *testing.T) {
        loc := time.FixedZone("MSK", 3*3600)
        now := time.Date(2026, 12, 4, 10, 30, 15, 0, loc)
        // интервал выключен — поведение как у nextDaily
        if n := nextPeriodic(now, 2, true, now.Add(-5*time.Minute), 0); !n.Equal(time.Date(2026, 12, 5, 2, 0, 0, 0, loc)) {
                t.Errorf("interval=0: %v", n)
        }
        // последний запуск 5 мин назад, интервал 15 мин → через 10 мин
        last := now.Add(-5 * time.Minute)
        if n := nextPeriodic(now, 2, true, last, 15); !n.Equal(last.Add(15 * time.Minute)) {
                t.Errorf("interval=15: %v", n)
        }
        // ещё не запускалось после старта → ближайший такт
        if n := nextPeriodic(now, 2, true, time.Time{}, 15); !n.Equal(time.Date(2026, 12, 4, 10, 31, 0, 0, loc)) {
                t.Errorf("zero lastPeriodic: %v", n)
        }
        // ежедневная сверка раньше интервала → берётся ежедневная сверка
        if n := nextPeriodic(now, 11, false, now.Add(-5*time.Minute), 60); !n.Equal(time.Date(2026, 12, 4, 11, 0, 0, 0, loc)) {
                t.Errorf("daily earlier than interval: %v", n)
        }
}
