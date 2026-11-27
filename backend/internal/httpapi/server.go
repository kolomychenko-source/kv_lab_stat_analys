// Package httpapi — REST API сервиса (chi). Ошибки отдаются машинными кодами: {"error":"<code>"}.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/auth"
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
	Version   string
}

type ctxKey int

const claimsKey ctxKey = 1

func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.RealIP, middleware.Recoverer)
	r.Use(middleware.Timeout(120 * time.Second))

	r.Get("/health", s.health)
	r.Get("/api/health", s.health)
	r.Post("/api/auth/login", s.login)

	r.Group(func(r chi.Router) {
		r.Use(s.requireAuth)
		r.Get("/api/auth/me", s.me)

		r.Get("/api/tests", s.listTests)
		r.Get("/api/age-ranges", s.listAgeRanges)
		r.Get("/api/lis/tests", s.searchLisTests)

		r.Get("/api/reports", s.listReports)
		r.Post("/api/reports", s.createReport)
		r.Get("/api/reports/compare", s.compareReports)
		r.Get("/api/reports/trend", s.trend)
		r.Get("/api/reports/{id}", s.getReport)
		r.Get("/api/reports/{id}/items/{itemId}", s.getReportItem)
		r.Post("/api/reports/{id}/rerun", s.rerunReport)

		r.Get("/api/schedules", s.listSchedules)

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
		})
	})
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
	log.Printf("ошибка БД: %v", err)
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
	if err := readJSON(r, &in); err != nil || strings.TrimSpace(in.Username) == "" || in.Password == "" {
		writeErr(w, http.StatusBadRequest, "credentials_required")
		return
	}
	u, tok, err := s.Auth.Login(r.Context(), strings.TrimSpace(in.Username), in.Password)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrInvalidCredentials):
			writeErr(w, http.StatusUnauthorized, "invalid_credentials")
		case errors.Is(err, auth.ErrInactive):
			writeErr(w, http.StatusForbidden, "user_inactive")
		default:
			log.Printf("ошибка входа: %v", err)
			writeErr(w, http.StatusUnauthorized, "invalid_credentials")
		}
		return
	}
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
