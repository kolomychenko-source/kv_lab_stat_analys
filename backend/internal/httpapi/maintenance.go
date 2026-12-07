package httpapi

import (
        "errors"
        "net/http"

        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/maintenance"
        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/scheduler"
        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/settings"
)

// dbStats — топ-20 самых медленных запросов из pg_stat_statements.
func (s *Server) dbStats(w http.ResponseWriter, r *http.Request) {
        list, ok, err := maintenance.SlowQueries(r.Context(), s.DB, 20)
        if err != nil {
                applog.Error("db", "ошибка чтения pg_stat_statements", "err", err)
                writeErr(w, http.StatusInternalServerError, "db_stats_failed")
                return
        }
        if list == nil {
                list = []maintenance.SlowQuery{}
        }
        writeJSON(w, http.StatusOK, map[string]any{"available": ok, "items": list})
}

// maintenanceStatus — состояние регламентных заданий и сроки хранения.
func (s *Server) maintenanceStatus(w http.ResponseWriter, r *http.Request) {
        cfg, err := s.Settings.All(r.Context())
        if err != nil {
                dbErr(w, err)
                return
        }
        ret := maintenance.RetentionFrom(cfg)
        pgOK, _ := maintenance.PgStatAvailable(r.Context(), s.DB)
        // Задания загрузки данных ЛИС (результаты пациентов и контроль качества) — первыми.
        jobs := []maintenance.JobStatus{}
        if s.Schedules != nil {
                jobs = append(jobs, s.Schedules.DailyStatus(r.Context(), s.SchedulerEnabled)...)
        }
        jobs = append(jobs, s.Maint.Status(r.Context())...)
        writeJSON(w, http.StatusOK, map[string]any{
                "jobs":   jobs,
                "tz":     s.TZ,
                "pgStat": pgOK,
                "settings": map[string]any{
                        "log_retention_days":         ret.Logs,
                        "login_stats_retention_days": ret.Logins,
                        "query_stats_retention_days": ret.Queries,
                        "pg_stat_reset_daily":        settings.Bool(cfg, "pg_stat_reset_daily"),
                        "monitoring_collect_hour":    scheduler.CollectHour(cfg, scheduler.JobCollectMonitoring),
                        "qc_collect_hour":            scheduler.CollectHour(cfg, scheduler.JobCollectQC),
                        "qc_collect_interval_min":    scheduler.QCIntervalMin(cfg),
                },
        })
}

// runMaintenance — ручной запуск регламентного задания (выполняется в фоне, ответ 202).
func (s *Server) runMaintenance(w http.ResponseWriter, r *http.Request) {
        var in struct {
                Job string `json:"job"`
        }
        if err := readJSON(r, &in); err != nil {
                writeErr(w, http.StatusBadRequest, "bad_json")
                return
        }
        by := ""
        if c := claims(r); c != nil {
                by = c.Subject
        }
        var err error
        if s.Schedules != nil && s.Schedules.IsDailyJob(in.Job) {
                if s.Monitoring == nil {
                        writeErr(w, http.StatusServiceUnavailable, "monitoring_unavailable")
                        return
                }
                err = s.Schedules.RunDaily(in.Job, by)
        } else {
                err = s.Maint.RunAsync(in.Job, by)
        }
        switch {
        case errors.Is(err, maintenance.ErrUnknownJob), errors.Is(err, scheduler.ErrUnknownJob):
                writeErr(w, http.StatusBadRequest, "unknown_job")
        case errors.Is(err, maintenance.ErrAlreadyRunning), errors.Is(err, scheduler.ErrAlreadyRunning):
                writeErr(w, http.StatusConflict, "job_already_running")
        case err != nil:
                writeErr(w, http.StatusInternalServerError, "internal_error")
        default:
                applog.Info(maintenance.Module, "регламентное задание запущено вручную", "job", in.Job, "by", by)
                writeJSON(w, http.StatusAccepted, map[string]any{"job": in.Job, "status": "accepted"})
        }
}
