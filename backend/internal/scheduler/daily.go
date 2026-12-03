package scheduler

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/maintenance"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/monitoring"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/settings"
)

// Регламентные задания загрузки данных ЛИС.
const (
	// JobCollectMonitoring — результаты пациентов за вчера по активным конфигурациям мониторинга (PBRTQC).
	JobCollectMonitoring = "collect_monitoring"
	// JobCollectQC — точки контроля качества (get_lis_qc_data) за последние QCWindowDays дней по тестам мониторинга.
	JobCollectQC = "collect_qc"
)

// HourSettings — настройки часа запуска заданий (0–23, часовой пояс сервиса).
var HourSettings = map[string]string{
	JobCollectMonitoring: "monitoring_collect_hour",
	JobCollectQC:         "qc_collect_hour",
}

// DefaultCollectHour — час запуска по умолчанию.
const DefaultCollectHour = 2

// ErrUnknownJob — задание не относится к планировщику загрузки данных.
var ErrUnknownJob = errors.New("unknown_job")

// ErrAlreadyRunning — задание уже выполняется.
var ErrAlreadyRunning = errors.New("job_already_running")

// dailyJob — задание «раз в сутки после наступления часа запуска». Повтор после перезапуска сервиса безопасен:
// сбор идемпотентен (данные перезаписываются).
type dailyJob struct {
	code string
	run  func(ctx context.Context) (string, error)

	mu      sync.Mutex
	lastDay string // день (YYYY-MM-DD) последнего планового запуска
	st      maintenance.JobStatus
}

// CollectHour — час запуска задания из настроек (вне 0–23 или не задан — по умолчанию).
func CollectHour(m map[string]string, job string) int {
	h := settings.Int(m, HourSettings[job], DefaultCollectHour)
	if h < 0 || h > 23 {
		return DefaultCollectHour
	}
	return h
}

// SetMonitoring подключает задания collect_monitoring и collect_qc; get возвращает текущие настройки
// (час запуска читается на каждом такте, изменение применяется без перезапуска).
func (s *Service) SetMonitoring(m *monitoring.Service, get func(ctx context.Context) (map[string]string, error)) {
	s.monitoring, s.settings = m, get
	s.daily = []*dailyJob{
		{code: JobCollectMonitoring, run: func(ctx context.Context) (string, error) {
			ok, total, err := m.CollectAll(ctx)
			return fmt.Sprintf("конфигураций: %d, успешно: %d", total, ok), err
		}},
		{code: JobCollectQC, run: func(ctx context.Context) (string, error) {
			res, err := m.CollectQCDaily(ctx)
			return fmt.Sprintf("тестов: %d, точек: %d, ошибок: %d", res.Tests, res.Points, len(res.Errors)), err
		}},
	}
	for _, j := range s.daily {
		j.st = maintenance.JobStatus{Job: j.code, Enabled: true}
	}
}

func (s *Service) find(code string) *dailyJob {
	for _, j := range s.daily {
		if j.code == code {
			return j
		}
	}
	return nil
}

func (s *Service) conf(ctx context.Context) map[string]string {
	if s.settings == nil {
		return map[string]string{}
	}
	m, err := s.settings(ctx)
	if err != nil {
		return map[string]string{}
	}
	return m
}

// nextDaily — ближайший момент запуска для часа hour после now (если сегодня уже запускалось — завтра).
func nextDaily(now time.Time, hour int, ranToday bool) time.Time {
	t := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, now.Location())
	if ranToday {
		return t.AddDate(0, 0, 1)
	}
	if t.After(now) {
		return t
	}
	// час уже наступил, но сегодня задание ещё не запускалось — запустится на ближайшем такте
	return now.Truncate(time.Minute).Add(time.Minute)
}

// tickDaily запускает задания, у которых наступил час запуска и которые сегодня ещё не запускались.
func (s *Service) tickDaily(ctx context.Context) {
	if s.monitoring == nil || len(s.daily) == 0 {
		return
	}
	m := s.conf(ctx)
	now := time.Now().In(s.loc)
	today := now.Format("2006-01-02")
	for _, j := range s.daily {
		if now.Hour() < CollectHour(m, j.code) {
			continue
		}
		j.mu.Lock()
		due := j.lastDay != today && !j.st.Running
		if due {
			j.lastDay = today
			j.st.Running = true
		}
		j.mu.Unlock()
		if due {
			go s.execute(ctx, j, "schedule", "")
		}
	}
}

func (s *Service) execute(ctx context.Context, j *dailyJob, trigger, by string) {
	start := time.Now()
	applog.Info(monitoring.Module, "запуск регламентного задания", "job", j.code, "trigger", trigger, "by", by)
	msg, err := j.run(ctx)
	d := time.Since(start)
	now := time.Now()
	j.mu.Lock()
	j.st.Running = false
	j.st.LastRunAt = &now
	j.st.DurationMs = d.Milliseconds()
	if err != nil {
		j.st.LastStatus, j.st.LastMsg = "error", msg+"; "+err.Error()
	} else {
		j.st.LastStatus, j.st.LastMsg = "ok", msg
	}
	j.mu.Unlock()
	if err != nil {
		applog.Error(monitoring.Module, "задание завершено с ошибками", "job", j.code, "trigger", trigger,
			"duration_ms", d.Milliseconds(), "result", msg, "error", err.Error())
		return
	}
	applog.Info(monitoring.Module, "регламентное задание выполнено", "job", j.code, "trigger", trigger,
		"duration_ms", d.Milliseconds(), "result", msg)
}

// DailyStatus — состояние заданий загрузки данных ЛИС для страницы «Обслуживание».
// enabled=false, если планировщик выключен (SCHEDULER_ENABLED) — ручной запуск при этом доступен.
func (s *Service) DailyStatus(ctx context.Context, enabled bool) []maintenance.JobStatus {
	m := s.conf(ctx)
	now := time.Now().In(s.loc)
	today := now.Format("2006-01-02")
	out := make([]maintenance.JobStatus, 0, len(s.daily))
	for _, j := range s.daily {
		h := CollectHour(m, j.code)
		j.mu.Lock()
		st := j.st
		ran := j.lastDay == today
		j.mu.Unlock()
		st.Enabled = enabled
		st.Hour = &h
		if enabled {
			n := nextDaily(now, h, ran)
			st.NextRunAt = &n
		}
		out = append(out, st)
	}
	return out
}

// IsDailyJob — относится ли код к заданиям загрузки данных ЛИС.
func (s *Service) IsDailyJob(code string) bool { return s.find(code) != nil }

// RunDaily — ручной запуск задания загрузки данных (в фоне).
func (s *Service) RunDaily(code, by string) error {
	j := s.find(code)
	if j == nil {
		return ErrUnknownJob
	}
	j.mu.Lock()
	if j.st.Running {
		j.mu.Unlock()
		return ErrAlreadyRunning
	}
	j.st.Running = true
	j.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
		defer cancel()
		s.execute(ctx, j, "manual", by)
	}()
	return nil
}
