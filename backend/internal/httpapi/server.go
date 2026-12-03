// Package httpapi — REST API сервиса (chi). Ошибки отдаются машинными кодами: {"error":"<code>"}.
package httpapi

import (
        "context"
        "encoding/json"
        "errors"
        "net/http"
        "strconv"
        "strings"
        "time"

        "github.com/go-chi/chi/v5"
        "github.com/go-chi/chi/v5/middleware"
        "github.com/jackc/pgx/v5"
        "github.com/jackc/pgx/v5/pgconn"
        "github.com/jackc/pgx/v5/pgxpool"

        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/auth"
        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/maintenance"
        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/monitoring"
        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/report"
        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/scheduler"
        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/settings"
)

type Server struct {
        DB        *pgxpool.Pool
        Auth      *auth.Service
        Settings  *settings.Store
        Reports   *report.Service
        Schedules *scheduler.Service
        Maint     *maintenance.Service
        // SchedulerEnabled — планировщик (расписания отчётов и задания загрузки данных ЛИС) запущен.
        SchedulerEnabled bool
        Monitoring       *monitoring.Service // мониторинг PBRTQC (может быть nil)
        Version          string
        Log              *applog.Logger
        StartedAt        time.Time
        TZ               string // часовой пояс для группировки статистики по дням

        handler http.Handler
}

type ctxKey int

const claimsKey ctxKey = 1

func (s *Server) Router() http.Handler {
        if s.StartedAt.IsZero() {
                s.StartedAt = time.Now()
        }
        if s.DB != nil {
                go s.resetStaleRI()
        }
        r := chi.NewRouter()
        r.Use(middleware.RequestID, middleware.RealIP, s.observe)
        r.Use(middleware.Timeout(120 * time.Second))

        r.Get("/health", s.health)
        r.Get("/api/health", s.health)
        r.Post("/api/auth/login", s.login)

        // Экспорт журнала во внешний мониторинг (КВАНИТОРИГ): вне JWT, доступ по токену экспорта.
        r.Get("/api/v1/log-export/info", s.logExportInfo)
        r.Get("/api/v1/log-export/status", s.logExportStatus)
        r.Get("/api/v1/log-export/logs", s.logExportLogs)

        // Приём событий мониторинга (калибровка, новый лот, контроль) из внешних систем: вне JWT, по токену событий.
        r.Post("/api/v1/monitoring/events", s.externalEvents)

        r.Group(func(r chi.Router) {
                r.Use(s.requireAuth)
                r.Get("/api/auth/me", s.me)
                r.Get("/api/me/ui-prefs", s.listUIPrefs)
                r.Get("/api/me/ui-prefs/{key}", s.getUIPref)
                r.Put("/api/me/ui-prefs/{key}", s.putUIPref)
                r.Delete("/api/me/ui-prefs/{key}", s.deleteUIPref)

                r.Get("/api/tests", s.listTests)
                r.Get("/api/age-ranges", s.listAgeRanges)
                r.Get("/api/lis/tests", s.searchLisTests)
                r.Get("/api/lis/equipment", s.listLisEquipment)

                r.Get("/api/reports", s.listReports)
                r.Post("/api/reports", s.createReport)
                r.Get("/api/reports/compare", s.compareReports)
                r.Get("/api/reports/trend", s.trend)
                r.Get("/api/reports/{id}", s.getReport)
                r.Get("/api/reports/{id}/items/{itemId}", s.getReportItem)
                r.Get("/api/reports/{id}/qc", s.reportQC)
                r.Post("/api/reports/{id}/rerun", s.rerunReport)

                r.Get("/api/schedules", s.listSchedules)

                r.Get("/api/ri/studies", s.listRIStudies)
                r.Post("/api/ri/studies", s.createRIStudy)
                r.Get("/api/ri/studies/{id}", s.getRIStudy)
                r.Delete("/api/ri/studies/{id}", s.deleteRIStudy)

                r.Mount("/api/monitoring", s.monitoringRouter())
                r.Mount("/api/qc", s.qcRouter())

                r.Group(func(r chi.Router) {
                        r.Use(s.requireAdmin)
                        r.Post("/api/tests", s.createTest)
                        r.Post("/api/tests/import", s.importTests)
                        r.Post("/api/tests/import-lis", s.importLisTests)
                        r.Put("/api/tests/{id}", s.updateTest)
                        r.Delete("/api/tests/{id}", s.deleteTest)

                        r.Post("/api/age-ranges", s.createAgeRange)
                        r.Put("/api/age-ranges/{id}", s.updateAgeRange)
                        r.Delete("/api/age-ranges/{id}", s.deleteAgeRange)

                        r.Delete("/api/reports/{id}", s.deleteReport)

                        r.Post("/api/schedules", s.createSchedule)
                        r.Put("/api/schedules/{id}", s.updateSchedule)
                        r.Delete("/api/schedules/{id}", s.deleteSchedule)
                        r.Post("/api/schedules/{id}/run", s.runSchedule)

                        r.Get("/api/admin/settings", s.getSettings)
                        r.Put("/api/admin/settings", s.putSettings)
                        r.Post("/api/admin/settings/test-lis", s.testLIS)
                        r.Post("/api/admin/settings/test-ldap", s.testLDAP)

                        r.Get("/api/admin/users", s.listUsers)
                        r.Post("/api/admin/users", s.createUser)
                        r.Put("/api/admin/users/{id}", s.updateUser)
                        r.Delete("/api/admin/users/{id}", s.deleteUser)

                        r.Get("/api/admin/logs", s.listLogs)
                        r.Delete("/api/admin/logs", s.clearLogs)
                        r.Get("/api/admin/logs/meta", s.logsMeta)

                        r.Get("/api/admin/stats/logins", s.loginEvents)
                        r.Get("/api/admin/stats/logins/summary", s.loginSummary)
                        r.Get("/api/admin/stats/queries", s.queryEvents)
                        r.Get("/api/admin/stats/queries/summary", s.querySummary)

                        r.Get("/api/admin/log-export", s.logExportConfig)
                        r.Put("/api/admin/log-export", s.putLogExportConfig)
                        r.Get("/api/admin/log-export/token", s.revealLogExportToken)
                        r.Post("/api/admin/log-export/token/rotate", s.rotateLogExportToken)
                        r.Post("/api/admin/log-export/test", s.testLogExport)

                        r.Get("/api/admin/db/stats", s.dbStats)
                        r.Get("/api/admin/maintenance", s.maintenanceStatus)
                        r.Post("/api/admin/maintenance/run", s.runMaintenance)
                })
        })
        s.handler = r
        return r
}

// ---------- helpers ----------

func writeJSON(w http.ResponseWriter, code int, v any) {
        w.Header().Set("Content-Type", "application/json; charset=utf-8")
        w.WriteHeader(code)
        _ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, errCode string) {
        writeJSON(w, code, map[string]string{"error": errCode})
}

func readJSON(r *http.Request, v any) error {
        dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 5<<20))
        return dec.Decode(v)
}

func idParam(r *http.Request, name string) (int64, bool) {
        v, err := strconv.ParseInt(chi.URLParam(r, name), 10, 64)
        return v, err == nil && v > 0
}

func claims(r *http.Request) *auth.Claims {
        c, _ := r.Context().Value(claimsKey).(*auth.Claims)
        return c
}

// dbErr переводит ошибки БД в HTTP-коды.
func dbErr(w http.ResponseWriter, err error) {
        if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, report.ErrNotFound) {
                writeErr(w, http.StatusNotFound, "not_found")
                return
        }
        var pe *pgconn.PgError
        if errors.As(err, &pe) {
                switch pe.Code {
                case "23505":
                        writeErr(w, http.StatusConflict, "duplicate")
                        return
                case "23503":
                        writeErr(w, http.StatusConflict, "in_use")
                        return
                case "23514", "22P02":
                        writeErr(w, http.StatusBadRequest, "validation_failed")
                        return
                }
        }
        noteErr(w, "db", err)
        writeErr(w, http.StatusInternalServerError, "internal_error")
}

// ---------- middleware ----------

func (s *Server) requireAuth(next http.Handler) http.Handler {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
                h := r.Header.Get("Authorization")
                if !strings.HasPrefix(h, "Bearer ") {
                        writeErr(w, http.StatusUnauthorized, "unauthorized")
                        return
                }
                c, err := s.Auth.Parse(strings.TrimPrefix(h, "Bearer "))
                if err != nil {
                        writeErr(w, http.StatusUnauthorized, "unauthorized")
                        return
                }
                u, err := s.Auth.GetUser(r.Context(), c.UID)
                if err != nil || !u.IsActive {
                        writeErr(w, http.StatusUnauthorized, "unauthorized")
                        return
                }
                c.Role = u.Role // роль берём актуальную из БД
                if ri := requestInfo(r); ri != nil {
                        uid := c.UID
                        ri.uid = &uid
                }
                next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), claimsKey, c)))
        })
}

func (s *Server) requireAdmin(next http.Handler) http.Handler {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
                if c := claims(r); c == nil || c.Role != "admin" {
                        writeErr(w, http.StatusForbidden, "forbidden")
                        return
                }
                next.ServeHTTP(w, r)
        })
}

// ---------- base ----------

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
        ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
        defer cancel()
        dbOK := s.DB.Ping(ctx) == nil
        code := http.StatusOK
        if !dbOK {
                code = http.StatusServiceUnavailable
        }
        writeJSON(w, code, map[string]any{"status": map[bool]string{true: "ok", false: "degraded"}[dbOK], "db": dbOK, "version": s.Version})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
        var in struct {
                Username string `json:"username"`
                Password string `json:"password"`
        }
        ev := applog.LoginEvent{IP: clientIP(r), UserAgent: r.UserAgent()}
        if err := readJSON(r, &in); err != nil || strings.TrimSpace(in.Username) == "" || in.Password == "" {
                if ev.Username = strings.TrimSpace(in.Username); ev.Username != "" {
                        ev.Reason = "credentials_required"
                        ev.AuthSource, ev.UserID = s.Auth.SourceFor(r.Context(), ev.Username)
                        applog.RecordLogin(ev)
                }
                writeErr(w, http.StatusBadRequest, "credentials_required")
                return
        }
        ev.Username = strings.TrimSpace(in.Username)
        u, tok, err := s.Auth.Login(r.Context(), ev.Username, in.Password)
        if err != nil {
                ev.AuthSource, ev.UserID = s.Auth.SourceFor(r.Context(), ev.Username)
                code, status := "invalid_credentials", http.StatusUnauthorized
                switch {
                case errors.Is(err, auth.ErrInvalidCredentials):
                case errors.Is(err, auth.ErrInactive):
                        code, status = "user_inactive", http.StatusForbidden
                case errors.Is(err, auth.ErrLDAPUnavailable):
                        code, status = "ldap_unavailable", http.StatusServiceUnavailable
                default:
                        ev.Reason = "internal_error"
                        applog.Write(applog.Entry{Level: applog.LevelError, Module: "auth", Message: "ошибка входа",
                                Details: map[string]any{"username": ev.Username, "error": err}, RequestID: middleware.GetReqID(r.Context()), Path: r.URL.Path})
                }
                if ev.Reason == "" {
                        ev.Reason = code
                }
                applog.RecordLogin(ev)
                if code == "invalid_credentials" {
                        applog.Write(applog.Entry{Level: applog.LevelWarning, Module: "auth", Message: "неудачная попытка входа",
                                Details: map[string]any{"username": ev.Username, "ip": ev.IP, "reason": ev.Reason}, RequestID: middleware.GetReqID(r.Context()), Path: r.URL.Path})
                }
                writeErr(w, status, code)
                return
        }
        ev.Success, ev.UserID, ev.AuthSource = true, &u.ID, u.AuthSource
        applog.RecordLogin(ev)
        writeJSON(w, http.StatusOK, map[string]any{"token": tok, "user": u})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
        u, err := s.Auth.GetUser(r.Context(), claims(r).UID)
        if err != nil {
                dbErr(w, err)
                return
        }
        writeJSON(w, http.StatusOK, map[string]any{"user": u, "version": s.Version})
}
