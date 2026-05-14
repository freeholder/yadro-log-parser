package config

import (
	"log/slog"
	"os"
	"strings"
)

type Config struct {
	DatabaseURL   string
	Port          string
	LogLevel      slog.Level
	DataDir       string
	MigrationsDir string
}

func Load() Config {
	return Config{
		DatabaseURL:   env("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/logparser?sslmode=disable"),
		Port:          env("PORT", "8080"),
		LogLevel:      parseLevel(env("LOG_LEVEL", "info")),
		DataDir:       env("DATA_DIR", "data"),
		MigrationsDir: env("MIGRATIONS_DIR", "migrations"),
	}
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func parseLevel(value string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
