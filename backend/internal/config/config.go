// Package config читает конфигурацию сервиса из переменных окружения.
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	HTTPAddr             string
	DatabaseURL          string
	JWTSecret            string
	JWTTTL               time.Duration
	SettingsEncKey       string // 32 байта в hex/base64 или произвольная строка (будет захеширована SHA-256)
	AdminInitialPassword string
	Timezone             string
	SchedulerEnabled     bool
	AppVersion           string
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func Load() (*Config, error) {
	ttlHours, _ := strconv.Atoi(getenv("JWT_TTL_HOURS", "12"))
	if ttlHours <= 0 {
		ttlHours = 12
	}
	c := &Config{
		HTTPAddr:             getenv("HTTP_ADDR", ":8080"),
		DatabaseURL:          os.Getenv("DATABASE_URL"),
		JWTSecret:            os.Getenv("JWT_SECRET"),
		JWTTTL:               time.Duration(ttlHours) * time.Hour,
		SettingsEncKey:       os.Getenv("SETTINGS_ENC_KEY"),
		AdminInitialPassword: os.Getenv("ADMIN_INITIAL_PASSWORD"),
		Timezone:             getenv("APP_TIMEZONE", "Europe/Moscow"),
		SchedulerEnabled:     getenv("SCHEDULER_ENABLED", "true") == "true",
		AppVersion:           getenv("APP_VERSION", "dev"),
	}
	if c.DatabaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL не задан")
	}
	if len(c.JWTSecret) < 16 {
		return nil, fmt.Errorf("JWT_SECRET не задан или короче 16 символов")
	}
	if len(c.SettingsEncKey) < 16 {
		return nil, fmt.Errorf("SETTINGS_ENC_KEY не задан или короче 16 символов")
	}
	return c, nil
}
