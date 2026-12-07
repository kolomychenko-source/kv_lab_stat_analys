// Package maintenance — регламентные задания: очистка журнала и статистики, VACUUM ANALYZE, REINDEX,
// сброс pg_stat_statements. Задания запускаются по расписанию (cron) и вручную из UI администратора.
package maintenance

import (
        "context"
        "errors"
        "fmt"
        "strconv"
        "strings"
        "sync"
        "time"

        "github.com/jackc/pgx/v5"
        "github.com/jackc/pgx/v5/pgxpool"
        "github.com/robfig/cron/v3"

        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
)

// Коды заданий.
const (
        JobCleanupLogs   = "cleanup_logs"
        JobVacuumAnalyze = "vacuum_analyze"
        JobReindex       = "reindex"
        JobPgStatReset   = "pg_stat_reset"
)

// Module — модуль журнала для записей регламентных заданий.
const Module = "db-maintenance"

// ErrUnknownJob — неизвестный код задания.
var ErrUnknownJob = errors.New("unknown_job")

// ErrAlreadyRunning — задание уже выполняется.
var ErrAlreadyRunning = errors.New("job_already_running")

// SettingsFunc возвращает текущие настройки.
type SettingsFunc func(ctx context.Context) (map[string]string, error)

// jobDef — описание задания и его расписание.
type jobDef struct {
        code string
        cron string
        run  func(s *Service, ctx context.Context, m map[string]string) (string, error)
        // enabled — задание активно по настройкам (nil — всегда).
        enabled func(m map[string]string) bool
}

// JobStatus — состояние задания для UI.
type JobStatus struct {
        Job        string     `json:"job"`
        Cron       string     `json:"cron"`
        Enabled    bool       `json:"enabled"`
        NextRunAt  *time.Time `json:"nextRunAt"`
        Running    bool       `json:"running"`
        LastRunAt  *time.Time `json:"lastRunAt"`
        LastStatus string     `json:"lastStatus"`
        LastMsg    string     `json:"lastMessage"`
        DurationMs int64      `json:"durationMs"`
        // Hour — час ежедневного запуска (только для заданий загрузки данных ЛИС; расписание задаётся настройкой).
        Hour *int `json:"hour,omitempty"`
        // IntervalMin — интервал внутридневного запуска в минутах (для collect_qc; 0 или nil — только раз в сутки).
        IntervalMin *int `json:"intervalMin,omitempty"`
}

var parser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

var jobs = []jobDef{
        {code: JobCleanupLogs, cron: "0 3 * * *", run: (*Service).cleanup},
        {code: JobVacuumAnalyze, cron: "0 2 * * 0", run: (*Service).vacuum},
        {code: JobReindex, cron: "30 2 * * 0", run: (*Service).reindex},
        {code: JobPgStatReset, cron: "30 3 * * *", run: (*Service).pgStatReset,
                enabled: func(m map[string]string) bool { return boolSetting(m, "pg_stat_reset_daily") }},
}

// Service — исполнитель регламентных заданий.
type Service struct {
        db  *pgxpool.Pool
        get SettingsFunc
        loc *time.Location

        mu    sync.Mutex
        state map[string]*JobStatus
}

// New создаёт сервис регламентных заданий.
func New(db *pgxpool.Pool, get SettingsFunc, loc *time.Location) *Service {
        if loc == nil {
                loc = time.Local
        }
        s := &Service{db: db, get: get, loc: loc, state: map[string]*JobStatus{}}
        for _, j := range jobs {
                s.state[j.code] = &JobStatus{Job: j.code, Cron: j.cron, Enabled: j.enabled == nil}
        }
        return s
}

// Jobs возвращает коды всех заданий.
func Jobs() []string {
        out := make([]string, 0, len(jobs))
        for _, j := range jobs {
                out = append(out, j.code)
        }
        return out
}

func find(code string) (jobDef, bool) {
        for _, j := range jobs {
                if j.code == code {
                        return j, true
                }
        }
        return jobDef{}, false
}

// Status возвращает состояние всех заданий с расчётом следующего запуска.
func (s *Service) Status(ctx context.Context) []JobStatus {
        m, _ := s.get(ctx)
        now := time.Now().In(s.loc)
        s.mu.Lock()
        defer s.mu.Unlock()
        out := make([]JobStatus, 0, len(jobs))
        for _, j := range jobs {
                st := *s.state[j.code]
                st.Enabled = j.enabled == nil || j.enabled(m)
                if sch, err := parser.Parse(j.cron); err == nil && st.Enabled {
                        n := sch.Next(now)
                        st.NextRunAt = &n
                }
                out = append(out, st)
        }
        return out
}

// RunAsync запускает задание в фоне. Возвращает ошибку, если задание неизвестно или уже выполняется.
func (s *Service) RunAsync(code, by string) error {
        j, ok := find(code)
        if !ok {
                return ErrUnknownJob
        }
        if !s.begin(code) {
                return ErrAlreadyRunning
        }
        go func() {
                ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
                defer cancel()
                s.execute(ctx, j, "manual", by)
        }()
        return nil
}

func (s *Service) begin(code string) bool {
        s.mu.Lock()
        defer s.mu.Unlock()
        st := s.state[code]
        if st.Running {
                return false
        }
        st.Running = true
        return true
}

// execute выполняет задание (флаг Running должен быть уже выставлен) и пишет результат в журнал.
func (s *Service) execute(ctx context.Context, j jobDef, trigger, by string) {
        start := time.Now()
        m, err := s.get(ctx)
        var msg string
        if err == nil {
                msg, err = j.run(s, ctx, m)
        }
        d := time.Since(start)
        now := time.Now()
        s.mu.Lock()
        st := s.state[j.code]
        st.Running = false
        st.LastRunAt = &now
        st.DurationMs = d.Milliseconds()
        if err != nil {
                st.LastStatus, st.LastMsg = "error", err.Error()
        } else {
                st.LastStatus, st.LastMsg = "ok", msg
        }
        s.mu.Unlock()
        if err != nil {
                applog.Error(Module, "регламентное задание завершилось ошибкой", "job", j.code, "trigger", trigger, "by", by,
                        "duration_ms", d.Milliseconds(), "err", err)
                return
        }
        applog.Info(Module, "регламентное задание выполнено", "job", j.code, "trigger", trigger, "by", by,
                "duration_ms", d.Milliseconds(), "result", msg)
}

// Start запускает проверку расписаний раз в минуту.
func (s *Service) Start(ctx context.Context) {
        go func() {
                last := time.Now().In(s.loc)
                t := time.NewTicker(time.Minute)
                defer t.Stop()
                for {
                        select {
                        case <-ctx.Done():
                                return
                        case now := <-t.C:
                                now = now.In(s.loc)
                                s.tick(ctx, last, now)
                                last = now
                        }
                }
        }()
}

// tick запускает задания, у которых момент запуска попал в интервал (from, to].
func (s *Service) tick(ctx context.Context, from, to time.Time) {
        m, err := s.get(ctx)
        if err != nil {
                return
        }
        for _, j := range Due(from, to, m) {
                jd, _ := find(j)
                if !s.begin(j) {
                        continue
                }
                go s.execute(ctx, jd, "schedule", "")
        }
}

// Due возвращает задания, которые должны быть запущены в интервале (from, to].
func Due(from, to time.Time, m map[string]string) []string {
        var out []string
        for _, j := range jobs {
                if j.enabled != nil && !j.enabled(m) {
                        continue
                }
                sch, err := parser.Parse(j.cron)
                if err != nil {
                        continue
                }
                if n := sch.Next(from); !n.After(to) {
                        out = append(out, j.code)
                }
        }
        return out
}

// ---------- задания ----------

func intSetting(m map[string]string, k string, def int) int {
        if n, err := strconv.Atoi(strings.TrimSpace(m[k])); err == nil && n > 0 {
                return n
        }
        return def
}

func boolSetting(m map[string]string, k string) bool {
        v := strings.ToLower(strings.TrimSpace(m[k]))
        return v == "true" || v == "1" || v == "yes"
}

// Retention — сроки хранения (дни) из настроек.
type Retention struct{ Logs, Logins, Queries int }

// RetentionFrom читает сроки хранения из настроек с значениями по умолчанию 30/90/90.
func RetentionFrom(m map[string]string) Retention {
        return Retention{
                Logs:    intSetting(m, "log_retention_days", 30),
                Logins:  intSetting(m, "login_stats_retention_days", 90),
                Queries: intSetting(m, "query_stats_retention_days", 90),
        }
}

func (s *Service) cleanup(ctx context.Context, m map[string]string) (string, error) {
        r := RetentionFrom(m)
        parts := []string{}
        for _, q := range []struct {
                table string
                days  int
        }{{"system_logs", r.Logs}, {"login_events", r.Logins}, {"query_events", r.Queries}} {
                ct, err := s.db.Exec(ctx, `DELETE FROM `+pgx.Identifier{q.table}.Sanitize()+` WHERE ts < now() - make_interval(days => $1)`, q.days)
                if err != nil {
                        return strings.Join(parts, "; "), fmt.Errorf("%s: %w", q.table, err)
                }
                applog.Info(Module, "очистка таблицы выполнена", "table", q.table, "retention_days", q.days, "deleted", ct.RowsAffected())
                parts = append(parts, fmt.Sprintf("%s: удалено %d (хранение %d дн.)", q.table, ct.RowsAffected(), q.days))
        }
        return strings.Join(parts, "; "), nil
}

// Tables — пользовательские таблицы схемы public (основные таблицы приложения).
func (s *Service) Tables(ctx context.Context) ([]string, error) {
        rows, err := s.db.Query(ctx, `SELECT relname FROM pg_stat_user_tables WHERE schemaname='public' ORDER BY relname`)
        if err != nil {
                return nil, err
        }
        defer rows.Close()
        var out []string
        for rows.Next() {
                var n string
                if err := rows.Scan(&n); err != nil {
                        return nil, err
                }
                out = append(out, n)
        }
        return out, rows.Err()
}

// perTable выполняет команду для каждой таблицы вне транзакции (VACUUM и REINDEX CONCURRENTLY
// нельзя выполнять внутри транзакции; Exec без параметров использует простой протокол).
func (s *Service) perTable(ctx context.Context, op string, stmt func(ident string) string) (string, error) {
        tables, err := s.Tables(ctx)
        if err != nil {
                return "", err
        }
        var failed []string
        for _, t := range tables {
                start := time.Now()
                _, err := s.db.Exec(ctx, stmt(pgx.Identifier{t}.Sanitize()))
                if err != nil {
                        failed = append(failed, t)
                        applog.Error(Module, op+": ошибка", "table", t, "duration_ms", time.Since(start).Milliseconds(), "err", err)
                        if ctx.Err() != nil {
                                break
                        }
                        continue
                }
                applog.Debug(Module, op+": таблица обработана", "table", t, "duration_ms", time.Since(start).Milliseconds())
        }
        msg := fmt.Sprintf("таблиц обработано: %d из %d", len(tables)-len(failed), len(tables))
        if len(failed) > 0 {
                return msg, fmt.Errorf("%s; ошибки: %s", msg, strings.Join(failed, ", "))
        }
        return msg, nil
}

func (s *Service) vacuum(ctx context.Context, _ map[string]string) (string, error) {
        return s.perTable(ctx, "VACUUM ANALYZE", func(t string) string { return "VACUUM (ANALYZE) " + t })
}

func (s *Service) reindex(ctx context.Context, _ map[string]string) (string, error) {
        return s.perTable(ctx, "REINDEX", func(t string) string { return "REINDEX TABLE CONCURRENTLY " + t })
}

func (s *Service) pgStatReset(ctx context.Context, _ map[string]string) (string, error) {
        ok, err := PgStatAvailable(ctx, s.db)
        if err != nil {
                return "", err
        }
        if !ok {
                return "расширение pg_stat_statements недоступно — пропущено", nil
        }
        if _, err := s.db.Exec(ctx, `SELECT pg_stat_statements_reset()`); err != nil {
                return "", err
        }
        return "статистика pg_stat_statements сброшена", nil
}

// ---------- pg_stat_statements ----------

// SlowQuery — строка pg_stat_statements.
type SlowQuery struct {
        Query         string  `json:"query"`
        Calls         int64   `json:"calls"`
        MeanExecTime  float64 `json:"mean_exec_time"`
        TotalExecTime float64 `json:"total_exec_time"`
        StddevExec    float64 `json:"stddev_exec_time"`
        Rows          int64   `json:"rows"`
}

// PgStatAvailable — установлено ли расширение pg_stat_statements в текущей БД.
func PgStatAvailable(ctx context.Context, db *pgxpool.Pool) (bool, error) {
        var ok bool
        err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname='pg_stat_statements')`).Scan(&ok)
        return ok, err
}

// SlowQueries возвращает топ-N запросов текущей БД по среднему времени выполнения.
// available=false, если расширение не установлено или не загружено (shared_preload_libraries).
func SlowQueries(ctx context.Context, db *pgxpool.Pool, limit int) (list []SlowQuery, available bool, err error) {
        ok, err := PgStatAvailable(ctx, db)
        if err != nil || !ok {
                return nil, false, err
        }
        rows, err := db.Query(ctx, `SELECT query, calls, mean_exec_time, total_exec_time, stddev_exec_time, rows
                FROM pg_stat_statements
                WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database())
                ORDER BY mean_exec_time DESC LIMIT $1`, limit)
        if err != nil {
                // например, «pg_stat_statements must be loaded via shared_preload_libraries»
                return nil, false, nil
        }
        defer rows.Close()
        list = []SlowQuery{}
        for rows.Next() {
                var q SlowQuery
                if err := rows.Scan(&q.Query, &q.Calls, &q.MeanExecTime, &q.TotalExecTime, &q.StddevExec, &q.Rows); err != nil {
                        return nil, false, err
                }
                q.MeanExecTime = round3(q.MeanExecTime)
                q.TotalExecTime = round3(q.TotalExecTime)
                q.StddevExec = round3(q.StddevExec)
                list = append(list, q)
        }
        return list, true, rows.Err()
}

func round3(v float64) float64 { return float64(int64(v*1000+0.5)) / 1000 }
