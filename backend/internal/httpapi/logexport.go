package httpapi

// Экспорт журнала во внешнюю систему мониторинга КВАНИТОРИГ (единый pull-контракт экосистемы):
//
//      GET /api/v1/log-export/info    — сведения о системе, уровни, модули, лимиты, схема записи
//      GET /api/v1/log-export/status  — состояние: версия, версия схемы БД, модули, ресурсы
//      GET /api/v1/log-export/logs    — записи журнала newest-first; watermark по id (since_id)
//
// Авторизация: Authorization: Bearer <token> или X-Log-Export-Token: <token>.
// Экспорт выключен → 403; токен не передан или неверен → 401.

import (
        "context"
        "crypto/rand"
        "crypto/subtle"
        "encoding/hex"
        "encoding/json"
        "fmt"
        "net/http"
        "net/http/httptest"
        "net/url"
        "os"
        "runtime"
        "sort"
        "strconv"
        "strings"
        "time"

        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/maintenance"
        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/settings"
        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/sysinfo"
        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/migrations"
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

// generateLogExportToken — случайный токен: 32 байта в hex (64 символа), как в других системах экосистемы.
func generateLogExportToken() (string, error) {
        b := make([]byte, 32)
        if _, err := rand.Read(b); err != nil {
                return "", err
        }
        return hex.EncodeToString(b), nil
}

// exportLevel переводит внутренний уровень в уровень контракта: DEBUG|INFO|WARN|ERROR|FATAL.
func exportLevel(l string) string {
        switch l {
        case applog.LevelDebug:
                return "DEBUG"
        case applog.LevelWarning:
                return "WARN"
        case applog.LevelError:
                return "ERROR"
        case applog.LevelCritical:
                return "FATAL"
        }
        return "INFO"
}

// exportLevels — уровни контракта в порядке возрастания важности.
var exportLevels = []string{"DEBUG", "INFO", "WARN", "ERROR", "FATAL"}

func (s *Server) systemRef() map[string]any {
        host, _ := os.Hostname()
        return map[string]any{"code": systemCode, "name": systemName, "instance": host}
}

func (s *Server) systemInfo() map[string]any {
        m := s.systemRef()
        m["version"] = s.Version
        m["time"] = time.Now().UTC().Format(time.RFC3339)
        return m
}

func (s *Server) buildInfo() map[string]any {
        return map[string]any{"version": s.Version, "commit": envOr("APP_COMMIT", "unknown"), "built_at": envOr("APP_BUILT_AT", "unknown"),
                "go_version": runtime.Version(), "started_at": s.StartedAt.UTC().Format(time.RFC3339),
                "uptime_sec": int64(time.Since(s.StartedAt).Seconds())}
}

func envOr(k, def string) string {
        if v := strings.TrimSpace(os.Getenv(k)); v != "" {
                return v
        }
        return def
}

// dbVersion — версия схемы БД по таблице миграций goose.
func (s *Server) dbVersion(ctx context.Context) map[string]any {
        var ver, cnt int64
        var at *time.Time
        _ = s.DB.QueryRow(ctx, `SELECT COALESCE(max(version_id),0), count(*) FILTER (WHERE version_id > 0), max(tstamp)
                FROM goose_db_version WHERE is_applied`).Scan(&ver, &cnt, &at)
        mig := migrationName(ver)
        out := map[string]any{"schema_version": ver, "applied_count": cnt, "migration": mig, "latest": mig}
        if at != nil {
                ts := at.UTC().Format(time.RFC3339)
                out["applied_at"], out["updated_at"] = ts, ts
        }
        return out
}

// migrationName ищет имя файла миграции по номеру версии во встроенных миграциях.
func migrationName(ver int64) string {
        ents, err := migrations.FS.ReadDir(".")
        if err != nil {
                return ""
        }
        prefix := fmt.Sprintf("%05d_", ver)
        for _, e := range ents {
                if strings.HasPrefix(e.Name(), prefix) {
                        return e.Name()
                }
        }
        return ""
}

// subsystems — число записей журнала за 24 ч по модулям (все известные модули + встретившиеся).
func (s *Server) subsystems(ctx context.Context) []map[string]any {
        counts := map[string]int{}
        rows, err := s.DB.Query(ctx, `SELECT module, count(*) FROM system_logs WHERE ts > now() - interval '24 hours' GROUP BY module`)
        if err == nil {
                for rows.Next() {
                        var m string
                        var n int
                        if rows.Scan(&m, &n) == nil {
                                counts[m] = n
                        }
                }
                rows.Close()
        }
        out := []map[string]any{}
        seen := map[string]bool{}
        for _, m := range applog.Modules {
                seen[m] = true
                out = append(out, map[string]any{"module": m, "logs_24h": counts[m]})
        }
        for m, n := range counts {
                if !seen[m] {
                        out = append(out, map[string]any{"module": m, "logs_24h": n})
                }
        }
        sort.SliceStable(out, func(i, j int) bool { return out[i]["logs_24h"].(int) > out[j]["logs_24h"].(int) })
        return out
}

// settingModules описывает группировку настроек по модулям для /status (секреты маскируются).
var settingModules = []struct {
        Module, Prefix, EnabledKey string
}{
        {"lis", "lis_", ""},
        {"ldap", "ldap_", "ldap_enabled"},
        {"analysis", "analysis_", ""},
        {"log_export", "log_export_", "log_export_enabled"},
        {"logging", "log_", ""},
        {"stats", "stats_", ""},
        {"login_stats", "login_stats_", ""},
        {"query_stats", "query_stats_", ""},
        {"db_maintenance", "pg_stat_", ""},
        {"qc", "qc_", ""},
        {"reagents", "reagent_", "reagent_stock_check_enabled"},
}

var settingDescriptions = map[string]string{
        "lis_api_url":                   "Адрес API ЛИС",
        "lis_api_key":                   "Ключ API ЛИС (секрет)",
        "lis_api_method":                "Метод статистики по полу/возрасту",
        "lis_tests_method":              "Метод получения списка тестов",
        "lis_equipment_method":          "Метод справочника приборов",
        "lis_qc_method":                 "Метод данных контроля качества",
        "qc_westgard_rules":             "Правила Вестгарда (JSON)",
        "qc_collect_hour":               "Час ежедневной загрузки контроля качества",
        "qc_collect_interval_min":       "Интервал внутридневной дозагрузки контроля качества, мин",
        "monitoring_collect_hour":       "Час ежедневного сбора результатов мониторинга",
        "lis_timeout_sec":               "Таймаут запроса к ЛИС, с",
        "lis_test_code":                 "Код теста для проверки соединения",
        "ldap_enabled":                  "Вход через LDAP/AD включён",
        "ldap_host":                     "Сервер LDAP",
        "ldap_port":                     "Порт LDAP",
        "ldap_use_tls":                  "LDAPS (TLS)",
        "ldap_base_dn":                  "Base DN",
        "ldap_bind_dn":                  "Сервисная учётная запись (bind DN)",
        "ldap_bind_password":            "Пароль сервисной учётной записи (секрет)",
        "ldap_user_filter":              "Фильтр поиска пользователя",
        "ldap_auto_create":              "Автосоздание пользователей LDAP",
        "analysis_min_n":                "Минимальное число наблюдений",
        "analysis_bias_index_threshold": "Порог индекса смещения",
        "analysis_shift_threshold_pct":  "Порог сдвига медианы, %",
        "analysis_p_value":              "Уровень значимости",
        "analysis_ewma_lambda":          "Параметр сглаживания EWMA",
        "analysis_baseline_points":      "Точек базового периода",
        "log_retention_days":            "Хранение журнала событий, дней",
        "log_db_min_level":              "Минимальный уровень записи журнала в БД",
        "login_stats_retention_days":    "Хранение статистики входов, дней",
        "query_stats_retention_days":    "Хранение статистики запросов, дней",
        "pg_stat_reset_daily":           "Ежедневный сброс pg_stat_statements",
        "log_export_enabled":            "Экспорт журнала в КВАНИТОРИГ включён",
        "log_export_token":              "Токен экспорта журнала (секрет)",
        "qc_max_gap_hours":              "Максимальный интервал между постановками контроля, ч",
        "reagent_stock_check_enabled":   "Проверка остатков предыдущего лота на складе включена",
        "reagent_stock_check_url":       "Адрес API складской системы",
        "reagent_stock_check_token":     "Токен API складской системы (секрет)",
        "reagent_photo_max_mb":          "Максимальный размер фото реагента, МБ",
        "reagent_stock_check_extra_params":    "Дополнительные параметры URL запроса к складу",
        "reagent_stock_check_lot_param":       "Параметр поиска лота в запросе к складу",
        "reagent_stock_check_field_quantity":  "Путь к полю количества в ответе склада",
        "reagent_stock_check_field_available": "Путь к полю доступности в ответе склада",
        "reagent_stock_check_method":          "HTTP-метод запроса к складу",
        "reagent_stock_check_params_in":       "Место передачи параметров запроса к складу",
        "reagent_stock_check_auth_type":       "Способ аутентификации на складе",
        "reagent_stock_check_auth_header":     "Заголовок аутентификации склада",
        "reagent_stock_check_auth_login":      "Логин Basic Auth склада",
}

func (s *Server) settingsModules(ctx context.Context) []map[string]any {
        items, err := s.Settings.Public(ctx)
        if err != nil {
                return []map[string]any{}
        }
        out := []map[string]any{}
        used := map[string]bool{}
        for _, g := range settingModules {
                params := []map[string]any{}
                enabled := ""
                for _, it := range items {
                        if used[it.Key] || !strings.HasPrefix(it.Key, g.Prefix) {
                                continue
                        }
                        used[it.Key] = true
                        if it.Key == g.EnabledKey {
                                enabled = it.Value
                        }
                        params = append(params, map[string]any{"key": it.Key, "value": it.Value, "description": settingDescriptions[it.Key]})
                }
                if len(params) == 0 {
                        continue
                }
                m := map[string]any{"module": g.Module, "params": params}
                if g.EnabledKey != "" {
                        m["enabled"] = enabled == "true"
                }
                out = append(out, m)
        }
        return out
}

func (s *Server) logExportInfo(w http.ResponseWriter, r *http.Request) {
        if !s.authorizeLogExport(w, r) {
                return
        }
        ctx := r.Context()
        field := func(f, t, d string) map[string]string {
                return map[string]string{"field": f, "type": t, "description": d}
        }
        writeJSON(w, http.StatusOK, map[string]any{
                "system":     s.systemInfo(),
                "build":      s.buildInfo(),
                "db_version": s.dbVersion(ctx),
                "log_levels": exportLevels,
                "filters": []map[string]any{
                        {"name": "all", "description": "все уровни логов", "levels": []string{}},
                        {"name": "debug", "description": "только отладочные записи (DEBUG)", "levels": []string{"DEBUG"}},
                        {"name": "errors", "description": "ошибки и предупреждения (WARN, ERROR, FATAL)", "levels": []string{"WARN", "ERROR", "FATAL"}},
                },
                "limits": map[string]int{"default_days": logExportDefaultDays, "max_days": logExportMaxDays,
                        "default_limit": logExportDefaultLimit, "max_limit": logExportMaxLimit},
                "log_schema": []map[string]string{
                        field("id", "integer", "уникальный идентификатор записи (монотонно возрастает)"),
                        field("created_at", "string (RFC3339)", "время события (UTC)"),
                        field("level", "string", "уровень: DEBUG|INFO|WARN|ERROR|FATAL"),
                        field("module", "string", "подсистема-источник (см. subsystems)"),
                        field("message", "string", "текст сообщения (секреты не пишутся в журнал)"),
                        field("context_json", "object", "структурированный контекст события (может отсутствовать)"),
                        field("trace_id", "string", "идентификатор запроса (может отсутствовать)"),
                        field("user_id", "integer", "пользователь (может отсутствовать)"),
                },
                "subsystems": s.subsystems(ctx),
                "endpoints": map[string]any{
                        "info":   map[string]string{"method": "GET", "path": "/api/v1/log-export/info"},
                        "status": map[string]string{"method": "GET", "path": "/api/v1/log-export/status"},
                        "logs": map[string]any{"method": "GET", "path": "/api/v1/log-export/logs", "query": map[string]string{
                                "days":     fmt.Sprintf("число, 1..%d (по умолчанию %d)", logExportMaxDays, logExportDefaultDays),
                                "filter":   "all | debug | errors (по умолчанию all)",
                                "limit":    fmt.Sprintf("число, 1..%d (по умолчанию %d)", logExportMaxLimit, logExportDefaultLimit),
                                "offset":   "число, смещение для постраничной выгрузки",
                                "module":   "необязательно: код подсистемы для сужения выборки",
                                "level":    "необязательно: минимальный уровень (DEBUG|INFO|WARN|ERROR|FATAL) или список через запятую",
                                "since_id": "необязательно: только записи с id > since_id (инкрементальная выгрузка)",
                        }},
                },
        })
}

// dbResources — сведения о БД в формате эталона (size_mb, size_pretty, stats, activity, tables).
func (s *Server) dbResources(ctx context.Context) map[string]any {
        out := map[string]any{"ok": s.DB.Ping(ctx) == nil}
        var sizeMB int64
        var pretty string
        if s.DB.QueryRow(ctx, `SELECT pg_database_size(current_database())/(1024*1024), pg_size_pretty(pg_database_size(current_database()))`).Scan(&sizeMB, &pretty) == nil {
                out["size_mb"], out["size_pretty"] = sizeMB, pretty
        }
        var ver string
        var started *time.Time
        var backends, deadlocks, tempFiles int64
        var commit, rollback, read, hit, ret, fetched, ins, upd, del, tempBytes, conflicts int64
        if s.DB.QueryRow(ctx, `SELECT current_setting('server_version'), pg_postmaster_start_time(), numbackends, xact_commit, xact_rollback,
                blks_read, blks_hit, tup_returned, tup_fetched, tup_inserted, tup_updated, tup_deleted, conflicts, temp_files, temp_bytes, deadlocks
                FROM pg_stat_database WHERE datname = current_database()`).Scan(&ver, &started, &backends, &commit, &rollback, &read, &hit,
                &ret, &fetched, &ins, &upd, &del, &conflicts, &tempFiles, &tempBytes, &deadlocks) == nil {
                hitPct := 100.0
                if read+hit > 0 {
                        hitPct = float64(int64(10000*float64(hit)/float64(read+hit))) / 100
                }
                st := map[string]any{"server_version": ver, "backends": backends, "xact_commit": commit, "xact_rollback": rollback,
                        "blks_read": read, "blks_hit": hit, "cache_hit_percent": hitPct, "tup_returned": ret, "tup_fetched": fetched,
                        "tup_inserted": ins, "tup_updated": upd, "tup_deleted": del, "conflicts": conflicts, "temp_files": tempFiles,
                        "temp_bytes": tempBytes, "deadlocks": deadlocks}
                if started != nil {
                        st["started_at"] = started.UTC().Format(time.RFC3339Nano)
                }
                out["stats"] = st
        }
        var maxConn, total, active, idle, idleTx, idleTxAb, waiting int64
        var longest, longestIdleTx float64
        if s.DB.QueryRow(ctx, `SELECT current_setting('max_connections')::int, count(*),
                count(*) FILTER (WHERE state = 'active'), count(*) FILTER (WHERE state = 'idle'),
                count(*) FILTER (WHERE state = 'idle in transaction'), count(*) FILTER (WHERE state = 'idle in transaction (aborted)'),
                count(*) FILTER (WHERE wait_event_type = 'Lock'),
                COALESCE(max(EXTRACT(EPOCH FROM now() - query_start)) FILTER (WHERE state = 'active' AND pid <> pg_backend_pid()), 0),
                COALESCE(max(EXTRACT(EPOCH FROM now() - xact_start)) FILTER (WHERE state LIKE 'idle in transaction%'), 0)
                FROM pg_stat_activity WHERE datname = current_database()`).Scan(&maxConn, &total, &active, &idle, &idleTx, &idleTxAb, &waiting,
                &longest, &longestIdleTx) == nil {
                usage := int64(0)
                if maxConn > 0 {
                        usage = total * 100 / maxConn
                }
                out["activity"] = map[string]any{"max_connections": maxConn, "total": total, "active": active, "idle": idle,
                        "idle_in_transaction": idleTx, "idle_in_transaction_aborted": idleTxAb, "waiting_on_lock": waiting,
                        "longest_query_sec": int64(longest), "longest_idle_in_transaction_sec": int64(longestIdleTx), "usage_percent": usage}
        }
        tables := []map[string]any{}
        if rows, err := s.DB.Query(ctx, `SELECT schemaname, relname, n_live_tup, n_dead_tup, seq_scan, seq_tup_read,
                COALESCE(idx_scan,0), COALESCE(idx_tup_fetch,0), n_tup_ins, n_tup_upd, n_tup_del, pg_total_relation_size(relid)
                FROM pg_stat_user_tables ORDER BY pg_total_relation_size(relid) DESC LIMIT 30`); err == nil {
                for rows.Next() {
                        var sch, tbl string
                        var live, dead, seq, seqRead, idx, idxFetch, tins, tupd, tdel, size int64
                        if rows.Scan(&sch, &tbl, &live, &dead, &seq, &seqRead, &idx, &idxFetch, &tins, &tupd, &tdel, &size) != nil {
                                continue
                        }
                        tables = append(tables, map[string]any{"schema": sch, "table": tbl, "live_tuples": live, "dead_tuples": dead,
                                "seq_scan": seq, "seq_tup_read": seqRead, "idx_scan": idx, "idx_tup_fetch": idxFetch, "total_scans": seq + idx,
                                "tup_inserted": tins, "tup_updated": tupd, "tup_deleted": tdel, "size_bytes": size})
                }
                rows.Close()
        }
        out["tables"] = tables
        // Топ-5 медленных запросов из pg_stat_statements; null, если расширение недоступно.
        if sq, ok, err := maintenance.SlowQueries(ctx, s.DB, 5); err == nil && ok {
                out["slow_queries"] = sq
        } else {
                out["slow_queries"] = nil
        }
        return out
}

func (s *Server) logExportStatus(w http.ResponseWriter, r *http.Request) {
        if !s.authorizeLogExport(w, r) {
                return
        }
        ctx := r.Context()
        res := sysinfo.Gather()
        db := s.dbResources(ctx)
        status := "ok"
        if ok, _ := db["ok"].(bool); !ok {
                status = "degraded"
        }
        writeJSON(w, http.StatusOK, map[string]any{
                "system":     s.systemInfo(),
                "status":     status,
                "build":      s.buildInfo(),
                "builds":     map[string]any{"backend": []map[string]any{{"component": "backend", "version": s.Version, "commit": envOr("APP_COMMIT", "unknown"), "built_at": envOr("APP_BUILT_AT", "unknown")}}},
                "db_version": s.dbVersion(ctx),
                "modules":    s.settingsModules(ctx),
                "subsystems": s.subsystems(ctx),
                "resources": map[string]any{
                        "cpu":        res.CPU,
                        "ram":        res.RAM,
                        "disk":       res.Disk,
                        "database":   db,
                        "goroutines": res.Goroutines,
                },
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
                q.Levels = []string{applog.LevelWarning, applog.LevelError, applog.LevelCritical}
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

// exportLogItem — запись журнала в формате контракта log-export (как в эталоне КВАНИТОРИГ).
func exportLogItem(x logRow) map[string]any {
        ts := x.TS.UTC().Format(time.RFC3339Nano)
        var ctxObj map[string]any
        if len(x.Details) > 0 {
                _ = json.Unmarshal(x.Details, &ctxObj)
        }
        if ctxObj == nil {
                ctxObj = map[string]any{}
        }
        if x.Path != "" {
                ctxObj["path"] = x.Path
        }
        if x.Status != 0 {
                ctxObj["status"] = x.Status
        }
        m := map[string]any{"id": x.ID, "created_at": ts, "level": exportLevel(x.Level), "module": x.Module,
                "message": x.Message, "context_json": ctxObj}
        if x.RequestID != "" {
                m["trace_id"] = x.RequestID
        }
        if x.UserID != nil {
                m["user_id"] = *x.UserID
        }
        return m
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
        now := time.Now()
        var from *time.Time
        // При since_id без явного days окно по времени не ограничивается (догрузка по watermark).
        if q.SinceID == 0 || q.DaysSet {
                f := now.AddDate(0, 0, -q.Days)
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
        writeJSON(w, http.StatusOK, logExportResponse(s.systemRef(), q, from, now, total, maxID, logs))
}

func logExportResponse(system map[string]any, q logExportQuery, from *time.Time, to time.Time, total int, maxID int64, logs []map[string]any) map[string]any {
        var fromS any
        if from != nil {
                fromS = from.UTC().Format(time.RFC3339)
        }
        out := map[string]any{
                "system": system, "days": q.Days, "filter": q.Filter, "from": fromS, "to": to.UTC().Format(time.RFC3339),
                "limit": q.Limit, "offset": q.Offset, "count": len(logs), "total": total, "max_id": maxID, "logs": logs,
        }
        if len(q.Levels) > 0 {
                lv := make([]string, len(q.Levels))
                for i, l := range q.Levels {
                        lv[i] = exportLevel(l)
                }
                out["level"] = strings.Join(lv, ",")
        }
        if q.Module != "" {
                out["module"] = q.Module
        }
        if q.SinceID > 0 {
                out["since_id"] = q.SinceID
        }
        return out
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
                DBVersion struct {
                        SchemaVersion int64 `json:"schema_version"`
                } `json:"db_version"`
                Status    string           `json:"status"`
                Modules   []map[string]any `json:"modules"`
                Resources map[string]any   `json:"resources"`
        }
        if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
                writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "log_export_check_failed", "details": err.Error()})
                return
        }
        writeJSON(w, http.StatusOK, map[string]any{"ok": true, "httpStatus": rec.Code, "elapsedMs": time.Since(start).Milliseconds(),
                "status": body.Status, "dbVersion": body.DBVersion.SchemaVersion, "modules": len(body.Modules)})
}
