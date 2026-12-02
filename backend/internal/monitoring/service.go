package monitoring

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/lis"
)

// Module — модуль журнала.
const Module = "monitoring"

// MaxRunDays — максимальный период ручного сбора/пересчёта базовой линии за один запрос.
const MaxRunDays = 92

// MinBaselineDays — минимум суток с n ≥ min_n для расчёта базовой линии.
const MinBaselineDays = 5

// LISClient — источник результатов ЛИС (метод get_lis_test_stats_by_sex_age); интерфейс для тестов.
type LISClient interface {
	GetTestStatsBySexAge(ctx context.Context, q lis.Query) (*lis.Response, error)
}

// LISFactory создаёт клиент ЛИС по текущим настройкам (адрес/ключ могут меняться во время работы).
type LISFactory func(ctx context.Context) (LISClient, error)

// ClientAdapter приводит *lis.Client к интерфейсу LISClient.
type ClientAdapter struct{ C *lis.Client }

func (a ClientAdapter) GetTestStatsBySexAge(ctx context.Context, q lis.Query) (*lis.Response, error) {
	r, _, err := a.C.Fetch(ctx, q)
	return r, err
}

// Service — сбор и расчёт мониторинга.
type Service struct {
	db     *pgxpool.Pool
	newLIS LISFactory
	store  *Store
	loc    *time.Location
}

func New(db *pgxpool.Pool, newLIS LISFactory, loc *time.Location) *Service {
	if loc == nil {
		loc = time.UTC
	}
	return &Service{db: db, newLIS: newLIS, store: NewStore(db), loc: loc}
}

// Store — доступ к хранилищу (для HTTP-слоя).
func (s *Service) Store() *Store { return s.store }

// Location — часовой пояс сервиса.
func (s *Service) Location() *time.Location { return s.loc }

func (s *Service) lisClient(ctx context.Context) (LISClient, error) {
	if s.newLIS == nil {
		return nil, errors.New("lis_url_not_set")
	}
	return s.newLIS(ctx)
}

// Yesterday — вчерашняя дата в часовом поясе сервиса.
func (s *Service) Yesterday() time.Time {
	n := time.Now().In(s.loc)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, s.loc).AddDate(0, 0, -1)
}

// CollectAll запускает CollectForDate для всех активных конфигураций за вчерашнюю дату.
// Вызывается планировщиком. Ошибка одной конфигурации не прерывает остальные.
func (s *Service) CollectAll(ctx context.Context) error {
	cfgs, err := s.store.ListConfigs(ctx, true)
	if err != nil {
		return err
	}
	date := s.Yesterday()
	var errs []error
	ok := 0
	for _, c := range cfgs {
		if err := s.CollectForDate(ctx, c, date); err != nil {
			errs = append(errs, fmt.Errorf("конфигурация %d (%s): %w", c.ID, c.TestCode, err))
			applog.Error(Module, "ошибка сбора мониторинга", "config", c.ID, "test", c.TestCode, "date", date.Format("2006-01-02"), "error", err.Error())
			continue
		}
		ok++
	}
	applog.Info(Module, "суточный сбор мониторинга завершён", "date", date.Format("2006-01-02"), "configs", len(cfgs), "ok", ok, "failed", len(errs))
	return errors.Join(errs...)
}

// CollectRange собирает статистику за период по возрастанию дат (EWMA/CUSUM строятся цепочкой).
func (s *Service) CollectRange(ctx context.Context, cfg Config, from, to time.Time) (int, error) {
	if to.Before(from) {
		return 0, errors.New("bad_period")
	}
	if int(to.Sub(from).Hours()/24)+1 > MaxRunDays {
		return 0, errors.New("period_too_long")
	}
	n := 0
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		if err := s.CollectForDate(ctx, cfg, d); err != nil {
			return n, fmt.Errorf("%s: %w", d.Format("2006-01-02"), err)
		}
		n++
	}
	return n, nil
}

// RecalcBaseline пересчитывает μ0 (медиана суточных медиан) и σ (SD суточных медиан) за период
// по данным ЛИС, сохраняет их в конфигурацию и добавляет событие baseline_reset.
// Учитываются только сутки с n ≥ min_n. CUSUM после пересчёта начинается заново (см. CollectForDate).
func (s *Service) RecalcBaseline(ctx context.Context, cfgID int, from, to time.Time) (*Config, error) {
	if to.Before(from) {
		return nil, errors.New("bad_period")
	}
	if int(to.Sub(from).Hours()/24)+1 > MaxRunDays {
		return nil, errors.New("period_too_long")
	}
	cfg, err := s.store.GetConfig(ctx, cfgID)
	if err != nil {
		return nil, err
	}
	ranges, err := s.store.AgeRanges(ctx, cfg.AgeRangeIDs)
	if err != nil {
		return nil, err
	}
	vals, err := s.fetch(ctx, *cfg, from, to)
	if err != nil {
		return nil, err
	}
	byDate := map[string][]float64{}
	for _, v := range vals {
		if len(cfg.AgeRangeIDs) > 0 && !inAnyRange(v.age, ranges) {
			continue
		}
		byDate[v.date] = append(byDate[v.date], v.value)
	}
	var medians []float64
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		xs := byDate[d.Format("2006-01-02")]
		if len(xs) >= cfg.MinN {
			medians = append(medians, ComputeDescriptive(xs, 0).Median)
		}
	}
	if len(medians) < MinBaselineDays {
		return nil, errors.New("baseline_insufficient_data")
	}
	target, sigma, ok := Baseline(medians)
	if !ok {
		return nil, errors.New("baseline_zero_sigma")
	}
	if err := s.store.SetBaseline(ctx, cfg.ID, from, to, target, sigma); err != nil {
		return nil, err
	}
	id := cfg.ID
	_, _, _ = s.store.CreateEvent(ctx, EventInput{ConfigID: &id, EventType: EventBaselineReset, Source: "system",
		EventDate: to.Format("2006-01-02"),
		Description: fmt.Sprintf("Базовая линия пересчитана за %s — %s: μ0=%.4g, σ=%.4g (суток: %d)",
			from.Format("02.01.2006"), to.Format("02.01.2006"), target, sigma, len(medians))}, nil)
	applog.Info(Module, "базовая линия пересчитана", "config", cfg.ID, "target", target, "sigma", sigma, "days", len(medians))
	return s.store.GetConfig(ctx, cfg.ID)
}

func inAnyRange(age int, rs []AgeRange) bool {
	for _, r := range rs {
		if age >= r.From && age <= r.To {
			return true
		}
	}
	return false
}
