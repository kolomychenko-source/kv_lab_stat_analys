package httpapi

// Экспорт журнала во внешнюю систему мониторинга КВАНИТОРИГ (единый pull-контракт экосистемы):
//
//	GET /api/v1/log-export/info    — сведения о системе, уровни, модули, лимиты, схема записи
//	GET /api/v1/log-export/status  — состояние: версия, версия схемы БД, модули, ресурсы
//	GET /api/v1/log-export/logs    — записи журнала newest-first; watermark по id (since_id)
//
// Авторизация: Authorization: Bearer <token> или X-Log-Export-Token: <token>.
// Экспорт выключен → 403; токен не передан или неверен → 401.

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/settings"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/sysinfo"
)

const (
	systemCode = "kv_lab_stat_analys"
	systemName = "КВ ЛабСтат"

	logExportDefaultDays  = 7
	logExportMaxDays      = 90
	logExportDefaultLimit = 100
	logExportMaxLimit     = 1000
)

// extractLogExportToken извлекает токен из Authorization: Bearer или X-Log-Export-Token.
func extractLogExportToken(r *http.Request) string {
	if h := strings.TrimSpace(r.Header.Get("Authorization")); len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return strings.TrimSpace(r.Header.Get("X-Log-Export-Token"))
}

// checkLogExportToken возвращает HTTP-код и машинный код ошибки (0, "" — доступ разрешён).
func checkLogExportToken(enabled bool, expected, got string) (int, string) {
	switch {
	case !enabled:
		return http.StatusForbidden, "log_export_disabled"
	case expected == "":
		return http.StatusForbidden, "log_export_token_not_set"
	case got == "":
		return http.StatusUnauthorized, "log_export_token_required"
	case subtle.ConstantTimeCompare([]byte(expected), []byte(got)) != 1:
		return http.StatusUnauthorized, "log_export_token_invalid"
	}
	return 0, ""
}

func (s *Server) authorizeLogExport(w http.ResponseWriter, r *http.Request) bool {
	cfg, err := s.Settings.All(r.Context())
	if err != nil {
		dbErr(w, err)
		return false
	}
	code, e := checkLogExportToken(settings.Bool(cfg, "log_export_enabled"), cfg["log_export_token"], extractLogExportToken(r))
	if code != 0 {
		if code == http.StatusUnauthorized && extractLogExportToken(r) != "" {
			applog.Warn("log_export", "запрос экспорта журнала с неверным токеном", "ip", clientIP(r), "path", r.URL.Path)
		}
		writeErr(w, code, e)
		return false
	}
	return true
}

// generateLogExportToken — случайный токен "kvl_" + base64url(32 байта).
func generateLogExportToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "kvl_" + base64.RawURLEncoding.EncodeToString(b), nil
}

func (s *Server) systemInfo() map[string]any {
	host, _ := os.Hostname()
	return map[string]any{"code": systemCode, "name": systemName, "version": s.Version, "instance": host,
		"time": time.Now().Format(time.RFC3339)}
}

func (s *Server) buildInfo() map[string]any {
	return map[string]any{"version": s.Version, "go": runtime.Version(), "started_at": s.StartedAt.Format(time.RFC3339),
		"uptime_sec": int64(time.Since(s.StartedAt).Seconds())}
}

func (s *Server) dbVersion(ctx context.Context) int64 {
	var v *int64
	_ = s.DB.QueryRow(ctx, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&v)
	if v == nil {
		return 0
	}
	return *v
}

type moduleStat struct {
	Name        string     `json:"name"`
	Module      string     `json:"module"`
	Status      string     `json:"status"`
	Logs24h     int        `json:"logs_24h"`
	Errors24h   int        `json:"errors_24h"`
	LastErrorAt *time.Time `json:"last_error_at"`
}

func (s *Server) moduleStats(ctx context.Context) []moduleStat {
	m := map[string]*moduleStat{}
	order := []string{}
	for _, name := range applog.Modules {
		m[name] = &moduleStat{Name: name, Module: name, Status: "ok"}
		order = append(order, name)
	}
	rows, err := s.DB.Query(ctx, `SELECT module, count(*), count(*) FILTER (WHERE level IN ('error','critical')),
		max(ts) FILTER (WHERE level IN ('error','critical'))
		FROM system_logs WHERE ts > now() - interval '24 hours' GROUP BY module`)
	if err == nil {
		for rows.Next() {
			var x moduleStat
			if rows.Scan(&x.Module, &x.Logs24h, &x.Errors24h, &x.LastErrorAt) != nil {
				continue
			}
			x.Name = x.Module
			x.Status = "ok"
			if x.Errors24h > 0 {
				x.Status = "degraded"
			}
			if _, ok := m[x.Module]; !ok {
				order = append(order, x.Module)
			}
			cp := x
			m[x.Module] = &cp
		}
		rows.Close()
	}
	out := make([]moduleStat, 0, len(order))
	for _, k := range order {
		out = append(out, *m[k])
	}
	return out
}

func (s *Server) logExportInfo(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeLogExport(w, r) {
		return
	}
	ctx := r.Context()
	subs := []map[string]any{}
	for _, m := range s.moduleStats(ctx) {
		subs = append(subs, map[string]any{"module": m.Module, "logs_24h": m.Logs24h})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"system":     s.systemInfo(),
		"build":      s.buildInfo(),
		"db_version": s.dbVersion(ctx),
		"log_levels": applog.Levels,
		"modules":    applog.Modules,
		"filters": map[string]any{
			"filter":   []string{"all", "debug", "errors"},
			"level":    "минимальный уровень или список через запятую: " + strings.Join(applog.Levels, ","),
			"module":   "модуль (подсистема)",
			"since_id": "вернуть только записи с id > since_id (watermark)",
			"days":     fmt.Sprintf("глубина в днях (1..%d)", logExportMaxDays),
		},
		"limits": map[string]int{"default_days": logExportDefaultDays, "max_days": logExportMaxDays,
			"default_limit": logExportDefaultLimit, "max_limit": logExportMaxLimit},
		"log_schema": map[string]string{
			"id": "integer, монотонно возрастает", "created_at": "RFC3339", "ts": "RFC3339 (синоним created_at)",
			"timestamp": "RFC3339 (синоним created_at)", "level": strings.Join(applog.Levels, "|"), "module": "string",
			"message": "string", "details": "object", "context_json": "string (details в JSON)", "request_id": "string",
			"user_id": "integer|null", "path": "string", "status": "integer (HTTP-код, 0 — не HTTP)",
		},
		"subsystems": subs,
		"endpoints":  []string{"/api/v1/log-export/info", "/api/v1/log-export/status", "/api/v1/log-export/logs"},
	})
}

func (s *Server) logExportStatus(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeLogExport(w, r) {
		return
	}
	ctx := r.Context()
	res := sysinfo.Gather()
	dbOK := s.DB.Ping(ctx) == nil
	var dbSize int64
	var conns int
	_ = s.DB.QueryRow(ctx, `SELECT pg_database_size(current_database()), (SELECT count(*) FROM pg_stat_activity WHERE datname = current_database())`).Scan(&dbSize, &conns)
	dbMB := float64(dbSize) / 1024 / 1024
	status := "ok"
	if !dbOK {
		status = "degraded"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"system":     s.systemInfo(),
		"status":     status,
		"build":      s.buildInfo(),
		"db_version": s.dbVersion(ctx),
		"modules":    s.moduleStats(ctx),
		"resources": map[string]any{
			"cpu":        res.CPU,
			"ram":        res.RAM,
			"disk":       res.Disk,
			"database":   map[string]any{"ok": dbOK, "size_mb": float64(int64(dbMB*10)) / 10, "connections": conns},
			"goroutines": res.Goroutines,
		},
		// Плоские метрики (совместимость с форматом MetricsInput КВАНИТОРИГ).
		"metrics": map[string]any{"cpu_percent": res.CPU.Percent, "ram_percent": res.RAM.Percent, "ram_used_mb": res.RAM.UsedMB,
			"ram_total_mb": res.RAM.TotalMB, "disk_percent": res.Disk.Percent, "db_size_mb": float64(int64(dbMB*10)) / 10},
		"log_buffer_dropped": s.Log.Dropped(),
	})
}

// logExportQuery — разобранные параметры /logs.
type logExportQuery struct {
	SinceID int64
	Days    int
	DaysSet bool
	Limit   int
	Offset  int
	Filter  string
	Levels  []string
	Module  string
}

// parseLogExportQuery разбирает и ограничивает параметры запроса /logs.
func parseLogExportQuery(v url.Values) (logExportQuery, string) {
	q := logExportQuery{Days: logExportDefaultDays, Limit: logExportDefaultLimit, Filter: "all"}
	atoi := func(name string) (int64, bool, bool) {
		s := strings.TrimSpace(v.Get(name))
		if s == "" {
			return 0, false, true
		}
		n, err := strconv.ParseInt(s, 10, 64)
		return n, true, err == nil
	}
	if n, set, ok := atoi("since_id"); !ok || n < 0 {
		return q, "bad_since_id"
	} else if set {
		q.SinceID = n
	}
	if n, set, ok := atoi("days"); !ok {
		return q, "bad_days"
	} else if set {
		q.DaysSet = true
		q.Days = int(min(max(n, 1), logExportMaxDays))
	}
	if n, set, ok := atoi("limit"); !ok {
		return q, "bad_limit"
	} else if set {
		q.Limit = int(min(max(n, 1), logExportMaxLimit))
	}
	if n, set, ok := atoi("offset"); !ok || n < 0 {
		return q, "bad_offset"
	} else if set {
		q.Offset = int(n)
	}
	switch f := strings.ToLower(strings.TrimSpace(v.Get("filter"))); f {
	case "", "all", "debug":
		if f != "" {
			q.Filter = f
		}
	case "errors":
		q.Filter = f
		q.Levels = []string{applog.LevelError, applog.LevelCritical}
	default:
		return q, "bad_filter"
	}
	if lv := splitList(v.Get("level")); len(lv) > 0 {
		var levels []string
		if len(lv) == 1 { // один уровень — минимальный уровень
			n := applog.NormalizeLevel(lv[0])
			if n == "" {
				return q, "bad_level"
			}
			levels = append(levels, applog.Levels[applog.Rank(n):]...)
		} else {
			for _, l := range lv {
				n := applog.NormalizeLevel(l)
				if n == "" {
					return q, "bad_level"
				}
				levels = append(levels, n)
			}
		}
		q.Levels = levels
	}
	q.Module = strings.TrimSpace(v.Get("module"))
	return q, ""
}

// exportLogItem — запись журнала в формате контракта log-export.
func exportLogItem(x logRow) map[string]any {
	ts := x.TS.UTC().Format(time.RFC3339Nano)
	details := x.Details
	if len(details) == 0 {
		details = json.RawMessage(`{}`)
	}
	return map[string]any{
		"id": x.ID, "created_at": ts, "ts": ts, "timestamp": ts, "level": x.Level, "module": x.Module,
		"message": x.Message, "details": details, "context_json": string(details), "request_id": x.RequestID,
		"user_id": x.UserID, "path": x.Path, "status": x.Status,
	}
}

func (s *Server) logExportLogs(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeLogExport(w, r) {
		return
	}
	q, e := parseLogExportQuery(r.URL.Query())
	if e != "" {
		writeErr(w, http.StatusBadRequest, e)
		return
	}
	wh := &sqlWhere{}
	var from *time.Time
	// При since_id без явного days окно по времени не ограничивается (догрузка по watermark).
	if q.SinceID == 0 || q.DaysSet {
		f := time.Now().AddDate(0, 0, -q.Days)
		from = &f
		wh.add("ts >= $%d", f)
	}
	if q.SinceID > 0 {
		wh.add("id > $%d", q.SinceID)
	}
	if len(q.Levels) > 0 {
		wh.add("level = ANY($%d)", q.Levels)
	}
	if q.Module != "" {
		wh.add("module = $%d", q.Module)
	}
	ctx := r.Context()
	var total int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM system_logs WHERE `+wh.sql(), wh.args...).Scan(&total); err != nil {
		dbErr(w, err)
		return
	}
	args := append(wh.args, q.Limit, q.Offset)
	rows, err := s.DB.Query(ctx, fmt.Sprintf(`SELECT id, ts, level, module, message, details, request_id, user_id, path, status
		FROM system_logs WHERE %s ORDER BY id DESC LIMIT $%d OFFSET $%d`, wh.sql(), len(args)-1, len(args)), args...)
	if err != nil {
		dbErr(w, err)
		return
	}
	defer rows.Close()
	logs := []map[string]any{}
	maxID := q.SinceID // watermark не откатывается назад, даже если новых записей нет
	for rows.Next() {
		var x logRow
		if err := rows.Scan(&x.ID, &x.TS, &x.Level, &x.Module, &x.Message, &x.Details, &x.RequestID, &x.UserID, &x.Path, &x.Status); err != nil {
			dbErr(w, err)
			return
		}
		if x.ID > maxID {
			maxID = x.ID
		}
		logs = append(logs, exportLogItem(x))
	}
	writeJSON(w, http.StatusOK, logExportResponse(q, from, total, maxID, logs))
}

func logExportResponse(q logExportQuery, from *time.Time, total int, maxID int64, logs []map[string]any) map[string]any {
	var fromS any
	if from != nil {
		fromS = from.UTC().Format(time.RFC3339)
	}
	level := ""
	if len(q.Levels) > 0 {
		level = strings.Join(q.Levels, ",")
	}
	return map[string]any{
		"system": systemCode, "days": q.Days, "filter": q.Filter, "level": level, "module": q.Module, "since_id": q.SinceID,
		"from": fromS, "limit": q.Limit, "offset": q.Offset, "count": len(logs), "total": total, "max_id": maxID, "logs": logs,
	}
}

// ---------- администрирование экспорта ----------

func (s *Server) logExportConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.Settings.All(r.Context())
	if err != nil {
		dbErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":   settings.Bool(cfg, "log_export_enabled"),
		"hasToken":  cfg["log_export_token"] != "",
		"basePath":  "/api/v1/log-export",
		"endpoints": []string{"/api/v1/log-export/info", "/api/v1/log-export/status", "/api/v1/log-export/logs"},
	})
}

func (s *Server) putLogExportConfig(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	vals := map[string]string{"log_export_enabled": strconv.FormatBool(in.Enabled)}
	cfg, err := s.Settings.All(r.Context())
	if err != nil {
		dbErr(w, err)
		return
	}
	if in.Enabled && cfg["log_export_token"] == "" { // при первом включении токен выпускается автоматически
		tok, err := generateLogExportToken()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "internal_error")
			return
		}
		vals["log_export_token"] = tok
	}
	if err := s.Settings.Update(r.Context(), vals); err != nil {
		dbErr(w, err)
		return
	}
	s.audit(r, "изменено состояние экспорта журнала", "enabled", in.Enabled)
	s.logExportConfig(w, r)
}

func (s *Server) revealLogExportToken(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.Settings.All(r.Context())
	if err != nil {
		dbErr(w, err)
		return
	}
	s.audit(r, "просмотрен токен экспорта журнала")
	writeJSON(w, http.StatusOK, map[string]string{"token": cfg["log_export_token"]})
}

func (s *Server) rotateLogExportToken(w http.ResponseWriter, r *http.Request) {
	tok, err := generateLogExportToken()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := s.Settings.Update(r.Context(), map[string]string{"log_export_token": tok}); err != nil {
		dbErr(w, err)
		return
	}
	s.audit(r, "перевыпущен токен экспорта журнала")
	writeJSON(w, http.StatusOK, map[string]string{"token": tok})
}

// testLogExport — проверка: вызов собственного /api/v1/log-export/status с сохранённым токеном
// через полный стек обработчиков (проверяются включение, токен и формат ответа).
func (s *Server) testLogExport(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.Settings.All(r.Context())
	if err != nil {
		dbErr(w, err)
		return
	}
	if !settings.Bool(cfg, "log_export_enabled") {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "log_export_disabled"})
		return
	}
	if cfg["log_export_token"] == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "log_export_token_not_set"})
		return
	}
	if s.handler == nil {
		writeErr(w, http.StatusInternalServerError, "internal_error")
		return
	}
	start := time.Now()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/log-export/status", nil).WithContext(r.Context())
	req.Header.Set("Authorization", "Bearer "+cfg["log_export_token"])
	req.RemoteAddr = "127.0.0.1:0"
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		var e map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &e)
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "log_export_check_failed", "httpStatus": rec.Code, "details": e["error"]})
		return
	}
	var body struct {
		DBVersion int64          `json:"db_version"`
		Status    string         `json:"status"`
		Modules   []moduleStat   `json:"modules"`
		Resources map[string]any `json:"resources"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "log_export_check_failed", "details": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "httpStatus": rec.Code, "elapsedMs": time.Since(start).Milliseconds(),
		"status": body.Status, "dbVersion": body.DBVersion, "modules": len(body.Modules)})
}
