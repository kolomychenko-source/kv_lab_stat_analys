package maintenance

import (
	"testing"
	"time"
)

func TestDue(t *testing.T) {
	loc := time.UTC
	m := map[string]string{}
	// воскресенье 2026-11-29: 01:59 → 02:00 — VACUUM
	from := time.Date(2026, 11, 29, 1, 59, 0, 0, loc)
	got := Due(from, from.Add(time.Minute), m)
	if len(got) != 1 || got[0] != JobVacuumAnalyze {
		t.Fatalf("ожидался vacuum_analyze, получено %v", got)
	}
	// 03:00 — очистка; сброс pg_stat (03:30) выключен по умолчанию
	from = time.Date(2026, 11, 30, 2, 59, 0, 0, loc)
	if got := Due(from, from.Add(time.Minute), m); len(got) != 1 || got[0] != JobCleanupLogs {
		t.Fatalf("ожидался cleanup_logs, получено %v", got)
	}
	from = time.Date(2026, 11, 30, 3, 29, 0, 0, loc)
	if got := Due(from, from.Add(time.Minute), m); len(got) != 0 {
		t.Fatalf("pg_stat_reset не должен запускаться без настройки: %v", got)
	}
	m["pg_stat_reset_daily"] = "true"
	if got := Due(from, from.Add(time.Minute), m); len(got) != 1 || got[0] != JobPgStatReset {
		t.Fatalf("ожидался pg_stat_reset, получено %v", got)
	}
	// будний день 02:00 — ничего
	from = time.Date(2026, 11, 30, 1, 59, 0, 0, loc)
	if got := Due(from, from.Add(time.Minute), m); len(got) != 0 {
		t.Fatalf("в будний день в 02:00 заданий нет: %v", got)
	}
}

func TestRetentionDefaults(t *testing.T) {
	r := RetentionFrom(map[string]string{"log_retention_days": "14", "query_stats_retention_days": "abc"})
	if r.Logs != 14 || r.Logins != 90 || r.Queries != 90 {
		t.Fatalf("неверные сроки: %+v", r)
	}
}

func TestRunAsyncUnknown(t *testing.T) {
	s := New(nil, nil, time.UTC)
	if err := s.RunAsync("nope", ""); err != ErrUnknownJob {
		t.Fatalf("ожидалась ErrUnknownJob, получено %v", err)
	}
}
