// Сервер kv_lab_stat_analys: REST API, планировщик регулярных отчётов, миграции БД.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/auth"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/config"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/db"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/httpapi"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/maintenance"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/monitoring"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/report"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/scheduler"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/secret"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/settings"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("конфигурация: %v", err)
	}
	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		log.Printf("часовой пояс %q не найден, используется UTC", cfg.Timezone)
		loc = time.UTC
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := db.Migrate(cfg.DatabaseURL); err != nil {
		log.Fatalf("миграции: %v", err)
	}
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("БД: %v", err)
	}
	defer pool.Close()
	lg := applog.Init(pool)
	defer lg.Close(5 * time.Second)

	box, err := secret.New(cfg.SettingsEncKey)
	if err != nil {
		log.Fatalf("ключ шифрования настроек: %v", err)
	}
	st := settings.New(pool, box)
	if m, err := st.All(ctx); err == nil {
		lg.ApplySettings(m)
	}
	lg.StartMaintenance(ctx, st.All)
	as := auth.New(pool, st, cfg.JWTSecret, cfg.JWTTTL)
	if created, err := as.EnsureAdmin(ctx, cfg.AdminInitialPassword); err != nil {
		applog.Warn("auth", "не удалось проверить/создать администратора", "error", err.Error())
	} else if created {
		log.Printf("создан администратор admin (пароль из ADMIN_INITIAL_PASSWORD)")
	}
	rs := report.New(pool, st, loc)
	ss := scheduler.New(pool, rs, loc)
	mon := monitoring.New(pool, func(ctx context.Context) (monitoring.LISClient, error) {
		m, err := st.All(ctx)
		if err != nil {
			return nil, err
		}
		c, err := report.LISClient(m)
		if err != nil {
			return nil, err
		}
		return monitoring.ClientAdapter{C: c, QCMethod: strings.TrimSpace(m["lis_qc_method"])}, nil
	}, loc)
	// Ежедневный сбор мониторинга выполняется планировщиком в час из настройки monitoring_collect_hour.
	ss.SetMonitoring(mon, func(ctx context.Context) int {
		m, _ := st.All(ctx)
		h := settings.Int(m, "monitoring_collect_hour", 2)
		if h < 0 || h > 23 {
			h = 2
		}
		return h
	})
	if cfg.SchedulerEnabled {
		ss.Start(ctx)
		applog.Info("scheduler", "планировщик регулярных отчётов запущен")
	}

	ms := maintenance.New(pool, st.All, loc)
	ms.Start(ctx)
	applog.Info(maintenance.Module, "планировщик регламентных заданий запущен", "jobs", strings.Join(maintenance.Jobs(), ","))

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           (&httpapi.Server{DB: pool, Auth: as, Settings: st, Reports: rs, Schedules: ss, Maint: ms, Monitoring: mon, Version: cfg.AppVersion, Log: lg, StartedAt: time.Now(), TZ: cfg.Timezone}).Router(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		applog.Info("system", "сервер запущен", "version", cfg.AppVersion, "addr", cfg.HTTPAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			applog.Critical("system", "HTTP-сервер завершился с ошибкой", "error", err.Error())
			lg.Close(3 * time.Second)
			log.Fatalf("HTTP: %v", err)
		}
	}()
	<-ctx.Done()
	log.Printf("остановка…")
	sh, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = srv.Shutdown(sh)
}
