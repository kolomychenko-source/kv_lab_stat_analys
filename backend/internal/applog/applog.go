// Package applog — журнал событий и ошибок системы.
//
// Каждая запись пишется в stdout (docker logs) и асинхронно — в таблицу system_logs
// (через буферизованный канал; при переполнении записи в БД отбрасываются, а не блокируют
// обработку запросов). Тем же фоновым писателем сохраняются события входа (login_events)
// и построения запросов (query_events).
package applog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Уровни журнала (совместимы с контрактом log-export).
const (
	LevelDebug    = "debug"
	LevelInfo     = "info"
	LevelWarning  = "warning"
	LevelError    = "error"
	LevelCritical = "critical"
)

// Levels — все уровни по возрастанию важности.
var Levels = []string{LevelDebug, LevelInfo, LevelWarning, LevelError, LevelCritical}

// Modules — известные модули (подсистемы) журнала.
var Modules = []string{"system", "http", "db", "auth", "ldap", "lis", "report", "scheduler", "admin", "log_export"}

// Rank возвращает порядковый номер уровня (неизвестный = info).
func Rank(level string) int {
	for i, l := range Levels {
		if l == level {
			return i
		}
	}
	return 1
}

// NormalizeLevel приводит уровень к одному из Levels (warn → warning, fatal → critical).
func NormalizeLevel(l string) string {
	switch strings.ToLower(strings.TrimSpace(l)) {
	case "debug", "trace":
		return LevelDebug
	case "warn", "warning":
		return LevelWarning
	case "error", "err":
		return LevelError
	case "critical", "fatal", "panic":
		return LevelCritical
	case "info", "":
		return LevelInfo
	}
	return ""
}

// Entry — запись журнала.
type Entry struct {
	Level     string
	Module    string
	Message   string
	Details   map[string]any
	RequestID string
	UserID    *int64
	Path      string
	Status    int
}

// LoginEvent — попытка входа.
type LoginEvent struct {
	Username   string
	UserID     *int64
	Success    bool
	Reason     string
	AuthSource string
	IP         string
	UserAgent  string
}

// QueryEvent — построение запроса (вызов ЛИС, отчёт, сравнение, тренд, расписание).
type QueryEvent struct {
	UserID   *int64
	Kind     string
	TestCode string
	Params   map[string]any
	Duration time.Duration
	Rows     int
	Success  bool
	Error    string
}

type job func(ctx context.Context, db *pgxpool.Pool) error

// Logger — фоновый писатель журнала.
type Logger struct {
	db       *pgxpool.Pool
	ch       chan job
	mu       sync.RWMutex
	closed   bool
	done     chan struct{}
	minLevel atomic.Int32
	dropped  atomic.Int64
}

var std atomic.Pointer[Logger]

// Init создаёт глобальный журнал с записью в БД и запускает фонового писателя.
func Init(db *pgxpool.Pool) *Logger {
	l := &Logger{db: db, ch: make(chan job, 2048), done: make(chan struct{})}
	l.minLevel.Store(int32(Rank(LevelInfo)))
	go l.loop()
	std.Store(l)
	return l
}

// Default — текущий глобальный журнал (nil — только stdout).
func Default() *Logger { return std.Load() }

func (l *Logger) loop() {
	defer close(l.done)
	for j := range l.ch {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := j(ctx, l.db); err != nil {
			log.Printf("[applog] ошибка записи в БД: %v", err)
		}
		cancel()
	}
}

// Close прекращает приём записей и дожидается записи буфера (не дольше timeout).
func (l *Logger) Close(timeout time.Duration) {
	if l == nil {
		return
	}
	l.mu.Lock()
	if !l.closed {
		l.closed = true
		close(l.ch)
	}
	l.mu.Unlock()
	select {
	case <-l.done:
	case <-time.After(timeout):
	}
	std.CompareAndSwap(l, nil)
}

// Dropped — сколько записей отброшено из-за переполнения буфера.
func (l *Logger) Dropped() int64 {
	if l == nil {
		return 0
	}
	return l.dropped.Load()
}

// SetMinLevel задаёт минимальный уровень записей, сохраняемых в БД.
func (l *Logger) SetMinLevel(level string) {
	if l == nil {
		return
	}
	if n := NormalizeLevel(level); n != "" {
		l.minLevel.Store(int32(Rank(n)))
	}
}

func (l *Logger) enqueue(j job) bool {
	if l == nil || l.db == nil {
		return false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.closed {
		return false
	}
	select {
	case l.ch <- j:
		return true
	default:
		l.dropped.Add(1)
		return false
	}
}

const maxMessage = 4000

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// KV собирает details из пар ключ/значение; ошибки превращаются в строки.
func KV(kv ...any) map[string]any {
	if len(kv) == 0 {
		return nil
	}
	m := make(map[string]any, len(kv)/2+1)
	for i := 0; i < len(kv); i += 2 {
		k, ok := kv[i].(string)
		if !ok {
			k = fmt.Sprint(kv[i])
		}
		if i+1 >= len(kv) {
			m[k] = nil
			break
		}
		m[k] = clean(kv[i+1])
	}
	return m
}

func clean(v any) any {
	switch t := v.(type) {
	case error:
		if t == nil {
			return nil
		}
		return truncate(t.Error(), maxMessage)
	case fmt.Stringer:
		return t.String()
	case string:
		return truncate(t, maxMessage)
	}
	return v
}

// Write записывает запись: в stdout всегда, в БД — если уровень не ниже минимального.
func (l *Logger) Write(e Entry) {
	e.Level = NormalizeLevel(e.Level)
	if e.Level == "" {
		e.Level = LevelInfo
	}
	if e.Module == "" {
		e.Module = "system"
	}
	e.Message = truncate(strings.TrimSpace(e.Message), maxMessage)
	for k, v := range e.Details {
		e.Details[k] = clean(v)
	}
	var dj []byte
	if len(e.Details) > 0 {
		dj, _ = json.Marshal(e.Details)
	}
	if len(dj) > 0 {
		log.Printf("[%s] %s: %s %s", strings.ToUpper(e.Level), e.Module, e.Message, dj)
	} else {
		log.Printf("[%s] %s: %s", strings.ToUpper(e.Level), e.Module, e.Message)
	}
	if l == nil || int32(Rank(e.Level)) < l.minLevel.Load() {
		return
	}
	if dj == nil {
		dj = []byte("{}")
	}
	l.enqueue(func(ctx context.Context, db *pgxpool.Pool) error {
		_, err := db.Exec(ctx, `INSERT INTO system_logs (level, module, message, details, request_id, user_id, path, status)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, e.Level, e.Module, e.Message, dj, e.RequestID, e.UserID, truncate(e.Path, 500), e.Status)
		return err
	})
}

// RecordLogin сохраняет попытку входа.
func (l *Logger) RecordLogin(e LoginEvent) {
	l.enqueue(func(ctx context.Context, db *pgxpool.Pool) error {
		_, err := db.Exec(ctx, `INSERT INTO login_events (username, user_id, success, reason, auth_source, ip, user_agent)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`, truncate(e.Username, 200), e.UserID, e.Success, e.Reason, e.AuthSource,
			truncate(e.IP, 100), truncate(e.UserAgent, 500))
		return err
	})
}

// RecordQuery сохраняет событие построения запроса.
func (l *Logger) RecordQuery(e QueryEvent) {
	pj := []byte("{}")
	if len(e.Params) > 0 {
		pj, _ = json.Marshal(e.Params)
	}
	l.enqueue(func(ctx context.Context, db *pgxpool.Pool) error {
		_, err := db.Exec(ctx, `INSERT INTO query_events (user_id, kind, test_code, params, duration_ms, rows, success, error)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, e.UserID, e.Kind, e.TestCode, pj, e.Duration.Milliseconds(), e.Rows, e.Success,
			truncate(e.Error, 2000))
		return err
	})
}

// ---------- глобальные помощники ----------

func logf(level, module, msg string, kv []any) {
	Default().Write(Entry{Level: level, Module: module, Message: msg, Details: KV(kv...)})
}

func Debug(module, msg string, kv ...any) { logf(LevelDebug, module, msg, kv) }
func Info(module, msg string, kv ...any)  { logf(LevelInfo, module, msg, kv) }
func Warn(module, msg string, kv ...any)  { logf(LevelWarning, module, msg, kv) }
func Error(module, msg string, kv ...any) { logf(LevelError, module, msg, kv) }
func Critical(module, msg string, kv ...any) {
	logf(LevelCritical, module, msg, kv)
}

// Write — запись в глобальный журнал.
func Write(e Entry) { Default().Write(e) }

// RecordLogin — запись попытки входа в глобальный журнал.
func RecordLogin(e LoginEvent) { Default().RecordLogin(e) }

// RecordQuery — запись события запроса в глобальный журнал.
func RecordQuery(e QueryEvent) { Default().RecordQuery(e) }

// ---------- контекст пользователя ----------

type ctxKey int

const userKey ctxKey = 1

// WithUser сохраняет ID пользователя-инициатора в контексте (для фоновых задач).
func WithUser(ctx context.Context, uid *int64) context.Context {
	if uid == nil {
		return ctx
	}
	v := *uid
	return context.WithValue(ctx, userKey, v)
}

// UserFrom возвращает ID пользователя из контекста.
func UserFrom(ctx context.Context) *int64 {
	if v, ok := ctx.Value(userKey).(int64); ok {
		return &v
	}
	return nil
}

// ---------- обслуживание ----------

// SettingsFunc возвращает текущие настройки.
type SettingsFunc func(ctx context.Context) (map[string]string, error)

// StartMaintenance раз в час применяет уровень журнала из настроек и удаляет старые записи
// (system_logs — старше log_retention_days, login_events/query_events — старше stats_retention_days).
func (l *Logger) StartMaintenance(ctx context.Context, get SettingsFunc) {
	if l == nil || l.db == nil {
		return
	}
	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		l.maintain(ctx, get)
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				l.maintain(ctx, get)
			}
		}
	}()
}

// ApplySettings применяет уровень журнала из настроек (вызывается и после сохранения настроек).
func (l *Logger) ApplySettings(m map[string]string) {
	if v := m["log_db_min_level"]; v != "" {
		l.SetMinLevel(v)
	}
}

func intSetting(m map[string]string, k string, def int) int {
	var n int
	if _, err := fmt.Sscan(strings.TrimSpace(m[k]), &n); err == nil && n > 0 {
		return n
	}
	return def
}

func (l *Logger) maintain(ctx context.Context, get SettingsFunc) {
	m, err := get(ctx)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			log.Printf("[applog] настройки недоступны: %v", err)
		}
		return
	}
	l.ApplySettings(m)
	logDays := intSetting(m, "log_retention_days", 30)
	statDays := intSetting(m, "stats_retention_days", 365)
	c, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var total int64
	for _, q := range []struct {
		sql  string
		days int
	}{
		{`DELETE FROM system_logs WHERE ts < now() - make_interval(days => $1)`, logDays},
		{`DELETE FROM login_events WHERE ts < now() - make_interval(days => $1)`, statDays},
		{`DELETE FROM query_events WHERE ts < now() - make_interval(days => $1)`, statDays},
	} {
		ct, err := l.db.Exec(c, q.sql, q.days)
		if err != nil {
			Error("system", "очистка журнала: ошибка", "err", err)
			return
		}
		total += ct.RowsAffected()
	}
	if total > 0 {
		Info("system", "очистка журнала и статистики выполнена", "deleted", total, "log_retention_days", logDays, "stats_retention_days", statDays)
	}
}
