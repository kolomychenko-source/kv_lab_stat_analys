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

// ClientAdapter приводит *lis.Client к интерфейсам LISClient и QCSource.
type ClientAdapter struct {
	C *lis.Client
	// QCMethod — метод данных контроля (настройка lis_qc_method; пусто — get_lis_qc_data).
	QCMethod string
}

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
	// Вместе с результатами — дозагрузка контроля качества (get_lis_qc_data) по тестам мониторинга.
	if _, err := s.CollectQCDaily(ctx); err != nil {
		errs = append(errs, fmt.Errorf("контроль качества: %w", err))
	}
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
