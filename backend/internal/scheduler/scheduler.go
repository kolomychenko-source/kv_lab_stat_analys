// Package scheduler — регулярные отчёты (расписания) и фоновый исполнитель.
package scheduler

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/robfig/cron/v3"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/monitoring"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/report"
)

var parser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

// NextRun — следующий запуск по cron-выражению в часовом поясе loc.
func NextRun(expr string, from time.Time, loc *time.Location) (time.Time, error) {
	sch, err := parser.Parse(expr)
	if err != nil {
		return time.Time{}, fmt.Errorf("bad_cron")
	}
	return sch.Next(from.In(loc)), nil
}

type Schedule struct {
	ID           int64      `json:"id"`
	Name         string     `json:"name"`
	TestID       int64      `json:"testId"`
	TestCode     string     `json:"testCode"`
	TestName     string     `json:"testName"`
	Sex          int        `json:"sex"`
	AgeRangeIDs  []int64    `json:"ageRangeIds"`
	PeriodType   string     `json:"periodType"`
	CronExpr     string     `json:"cronExpr"`
	IsActive     bool       `json:"isActive"`
	NextRunAt    *time.Time `json:"nextRunAt"`
	LastRunAt    *time.Time `json:"lastRunAt"`
	LastStatus   string     `json:"lastStatus"`
	LastReportID *int64     `json:"lastReportId"`
	CreatedAt    time.Time  `json:"createdAt"`
}

const cols = `s.id, s.name, s.test_id, t.code, t.name, s.sex, s.age_range_ids, s.period_type, s.cron_expr, s.is_active,
	s.next_run_at, s.last_run_at, s.last_status, s.last_report_id, s.created_at`

func scan(r pgx.Row) (*Schedule, error) {
	var x Schedule
	err := r.Scan(&x.ID, &x.Name, &x.TestID, &x.TestCode, &x.TestName, &x.Sex, &x.AgeRangeIDs, &x.PeriodType, &x.CronExpr, &x.IsActive,
		&x.NextRunAt, &x.LastRunAt, &x.LastStatus, &x.LastReportID, &x.CreatedAt)
	if x.AgeRangeIDs == nil {
		x.AgeRangeIDs = []int64{}
	}
	return &x, err
}

type Service struct {
	db      *pgxpool.Pool
	reports *report.Service
	loc     *time.Location

	// Регламентное задание collect_monitoring: ежедневный сбор мониторинга PBRTQC за вчера.
	monitoring  *monitoring.Service
	collectHour func(ctx context.Context) int
	lastCollect string // дата (YYYY-MM-DD) последнего запуска collect_monitoring
	collecting  atomic.Bool
}

// JobCollectMonitoring — имя регламентного задания сбора мониторинга.
const JobCollectMonitoring = "collect_monitoring"

// SetMonitoring подключает задание collect_monitoring. hour возвращает час запуска (0–23,
// по умолчанию 2:00 в часовом поясе сервиса); nil — всегда 2.
func (s *Service) SetMonitoring(m *monitoring.Service, hour func(ctx context.Context) int) {
	s.monitoring, s.collectHour = m, hour
}

func New(db *pgxpool.Pool, rs *report.Service, loc *time.Location) *Service {
	return &Service{db: db, reports: rs, loc: loc}
}

func (s *Service) List(ctx context.Context) ([]Schedule, error) {
	rows, err := s.db.Query(ctx, `SELECT `+cols+` FROM schedules s JOIN tests_catalog t ON t.id=s.test_id ORDER BY s.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Schedule{}
	for rows.Next() {
		x, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *x)
	}
	return out, rows.Err()
}

func (s *Service) Get(ctx context.Context, id int64) (*Schedule, error) {
	x, err := scan(s.db.QueryRow(ctx, `SELECT `+cols+` FROM schedules s JOIN tests_catalog t ON t.id=s.test_id WHERE s.id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, report.ErrNotFound
	}
	return x, err
}

type Input struct {
	Name        string  `json:"name"`
	TestID      int64   `json:"testId"`
	Sex         int     `json:"sex"`
	AgeRangeIDs []int64 `json:"ageRangeIds"`
	PeriodType  string  `json:"periodType"`
	CronExpr    string  `json:"cronExpr"`
	IsActive    bool    `json:"isActive"`
}

func (s *Service) validate(in *Input) (*time.Time, error) {
	if in.Name == "" {
		return nil, fmt.Errorf("name_required")
	}
	if in.Sex < 0 || in.Sex > 2 {
		return nil, fmt.Errorf("bad_sex")
	}
	if _, _, err := report.PeriodFor(in.PeriodType, time.Now()); err != nil {
		return nil, fmt.Errorf("bad_period_type")
	}
	if in.CronExpr == "" {
		in.CronExpr = "0 6 * * 1"
	}
	if in.AgeRangeIDs == nil {
		in.AgeRangeIDs = []int64{}
	}
	if !in.IsActive {
		return nil, nil
	}
	n, err := NextRun(in.CronExpr, time.Now(), s.loc)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

func (s *Service) Create(ctx context.Context, in Input, by *int64) (int64, error) {
	next, err := s.validate(&in)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.db.QueryRow(ctx, `INSERT INTO schedules (name, test_id, sex, age_range_ids, period_type, cron_expr, is_active, next_run_at, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, in.Name, in.TestID, in.Sex, in.AgeRangeIDs, in.PeriodType, in.CronExpr, in.IsActive, next, by).Scan(&id)
	return id, err
}

func (s *Service) Update(ctx context.Context, id int64, in Input) error {
	next, err := s.validate(&in)
	if err != nil {
		return err
	}
	ct, err := s.db.Exec(ctx, `UPDATE schedules SET name=$2, test_id=$3, sex=$4, age_range_ids=$5, period_type=$6, cron_expr=$7, is_active=$8,
		next_run_at=$9, updated_at=now() WHERE id=$1`, id, in.Name, in.TestID, in.Sex, in.AgeRangeIDs, in.PeriodType, in.CronExpr, in.IsActive, next)
	if err == nil && ct.RowsAffected() == 0 {
		return report.ErrNotFound
	}
	return err
}

func (s *Service) Delete(ctx context.Context, id int64) error {
	ct, err := s.db.Exec(ctx, `DELETE FROM schedules WHERE id=$1`, id)
	if err == nil && ct.RowsAffected() == 0 {
		return report.ErrNotFound
	}
	return err
}

// RunNow создаёт отчёт по расписанию (период — относительно текущего момента) и выполняет его.
func (s *Service) RunNow(ctx context.Context, id int64) (int64, error) {
	sc, err := s.Get(ctx, id)
	if err != nil {
		return 0, err
	}
	df, dt, err := report.PeriodFor(sc.PeriodType, time.Now().In(s.loc))
	if err != nil {
		return 0, err
	}
	sid := sc.ID
	rid, err := s.reports.Create(ctx, report.CreateRequest{TestID: sc.TestID, Sex: sc.Sex, DateFrom: df.Format("2006-01-02"),
		DateTo: dt.Format("2006-01-02"), AgeRangeIDs: sc.AgeRangeIDs, Title: sc.Name + " " + df.Format("02.01.2006") + " — " + dt.Format("02.01.2006"),
		Source: "scheduled", ScheduleID: &sid})
	params := map[string]any{"scheduleId": id, "periodType": sc.PeriodType, "dateFrom": df.Format("2006-01-02"), "dateTo": dt.Format("2006-01-02")}
	if err != nil {
		_, _ = s.db.Exec(ctx, `UPDATE schedules SET last_run_at=now(), last_status=$2 WHERE id=$1`, id, "error: "+err.Error())
		applog.Error("scheduler", "не удалось создать отчёт по расписанию", "schedule", id, "name", sc.Name, "err", err)
		applog.RecordQuery(applog.QueryEvent{Kind: "schedule", TestCode: sc.TestCode, Params: params, Success: false, Error: err.Error()})
		return 0, err
	}
	params["reportId"] = rid
	_, _ = s.db.Exec(ctx, `UPDATE schedules SET last_run_at=now(), last_status='running', last_report_id=$2 WHERE id=$1`, id, rid)
	go func() {
		bg, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		start := time.Now()
		res, err := s.reports.Run(bg, rid)
		st := res.Status
		ev := applog.QueryEvent{Kind: "schedule", TestCode: sc.TestCode, Params: params, Duration: time.Since(start), Rows: res.Rows, Success: err == nil && st != "error"}
		if err != nil {
			st = "error"
			ev.Error = err.Error()
			applog.Error("scheduler", "ошибка выполнения отчёта по расписанию", "schedule", id, "report", rid, "err", err)
		} else if st == "error" {
			ev.Error = res.Error
			applog.Error("scheduler", "отчёт по расписанию завершился ошибкой", "schedule", id, "report", rid, "err", res.Error)
		}
		applog.RecordQuery(ev)
		_, _ = s.db.Exec(bg, `UPDATE schedules SET last_status=$2 WHERE id=$1`, id, st)
	}()
	return rid, nil
}

// Start запускает фоновую проверку просроченных расписаний раз в минуту.
func (s *Service) Start(ctx context.Context) {
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		s.tick(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.tick(ctx)
			}
		}
	}()
}

// tickMonitoring запускает collect_monitoring раз в сутки после наступления часа запуска.
// Сбор идемпотентен (точки перезаписываются), поэтому повтор после перезапуска сервиса безопасен.
func (s *Service) tickMonitoring(ctx context.Context) {
	if s.monitoring == nil || s.collecting.Load() {
		return
	}
	now := time.Now().In(s.loc)
	hour := 2
	if s.collectHour != nil {
		hour = s.collectHour(ctx)
	}
	today := now.Format("2006-01-02")
	if now.Hour() < hour || s.lastCollect == today {
		return
	}
	s.lastCollect = today
	s.collecting.Store(true)
	go func() {
		defer s.collecting.Store(false)
		start := time.Now()
		applog.Info(monitoring.Module, "запуск регламентного задания", "job", JobCollectMonitoring)
		if err := s.monitoring.CollectAll(ctx); err != nil {
			applog.Error(monitoring.Module, "задание завершено с ошибками", "job", JobCollectMonitoring, "duration_ms", time.Since(start).Milliseconds(), "error", err.Error())
		}
	}()
}

func (s *Service) tick(ctx context.Context) {
	s.tickMonitoring(ctx)
	rows, err := s.db.Query(ctx, `SELECT id, cron_expr FROM schedules WHERE is_active AND next_run_at IS NOT NULL AND next_run_at <= now()`)
	if err != nil {
		applog.Error("scheduler", "ошибка выборки расписаний", "err", err)
		return
	}
	type due struct {
		id   int64
		expr string
	}
	var list []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.id, &d.expr); err == nil {
			list = append(list, d)
		}
	}
	rows.Close()
	for _, d := range list {
		next, err := NextRun(d.expr, time.Now(), s.loc)
		var np *time.Time
		if err == nil {
			np = &next
		}
		// Сначала сдвигаем next_run_at, чтобы не запустить повторно.
		ct, err := s.db.Exec(ctx, `UPDATE schedules SET next_run_at=$2 WHERE id=$1 AND next_run_at <= now()`, d.id, np)
		if err != nil || ct.RowsAffected() == 0 {
			continue
		}
		if rid, err := s.RunNow(ctx, d.id); err != nil {
			applog.Error("scheduler", "ошибка запуска расписания", "schedule", d.id, "err", err)
		} else {
			applog.Info("scheduler", "отчёт по расписанию создан", "schedule", d.id, "report", rid)
		}
	}
}
