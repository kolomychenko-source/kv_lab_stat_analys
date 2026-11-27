// Сервер kv_lab_stat_analys: REST API, планировщик регулярных отчётов, миграции БД.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/auth"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/config"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/db"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/httpapi"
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

	box, err := secret.New(cfg.SettingsEncKey)
	if err != nil {
		log.Fatalf("ключ шифрования настроек: %v", err)
	}
	st := settings.New(pool, box)
	as := auth.New(pool, st, cfg.JWTSecret, cfg.JWTTTL)
	if created, err := as.EnsureAdmin(ctx, cfg.AdminInitialPassword); err != nil {
		log.Printf("ВНИМАНИЕ: %v", err)
	} else if created {
		log.Printf("создан администратор admin (пароль из ADMIN_INITIAL_PASSWORD)")
	}
	rs := report.New(pool, st, loc)
	ss := scheduler.New(pool, rs, loc)
	if cfg.SchedulerEnabled {
		ss.Start(ctx)
		log.Printf("планировщик регулярных отчётов запущен")
	}

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           (&httpapi.Server{DB: pool, Auth: as, Settings: st, Reports: rs, Schedules: ss, Version: cfg.AppVersion}).Router(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		log.Printf("kv_lab_stat_analys %s слушает %s", cfg.AppVersion, cfg.HTTPAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTP: %v", err)
		}
	}()
	<-ctx.Done()
	log.Printf("остановка…")
	sh, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = srv.Shutdown(sh)
}
