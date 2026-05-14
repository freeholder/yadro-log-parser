package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/lib/pq"

	"yadro-log-parser/internal/config"
	"yadro-log-parser/internal/httpapi"
	"yadro-log-parser/internal/parser"
	"yadro-log-parser/internal/storage"
)

func main() {
	cfg := config.Load()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))

	db, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		logger.Error("open database", "error", err)
		os.Exit(1)
	}
	defer db.Close()
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)

	startupCtx, cancelStartup := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancelStartup()
	if err := waitForDatabase(startupCtx, db, logger); err != nil {
		logger.Error("database is not available", "error", err)
		os.Exit(1)
	}
	if err := storage.ApplyMigrations(startupCtx, db, cfg.MigrationsDir); err != nil {
		logger.Error("apply migrations", "error", err)
		os.Exit(1)
	}

	store := storage.New(db)
	logParser := parser.New(cfg.DataDir)
	handler := httpapi.New(logParser, store, logger)
	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	shutdownCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Info("server started", "port", cfg.Port, "data_dir", cfg.DataDir)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("serve http", "error", err)
			os.Exit(1)
		}
	}()

	<-shutdownCtx.Done()
	gracefulCtx, cancelGraceful := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelGraceful()
	if err := server.Shutdown(gracefulCtx); err != nil {
		logger.Error("shutdown server", "error", err)
		os.Exit(1)
	}
	logger.Info("server stopped")
}

func waitForDatabase(ctx context.Context, db *sql.DB, logger *slog.Logger) error {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	var lastErr error
	for {
		if err := db.PingContext(ctx); err == nil {
			return nil
		} else {
			lastErr = err
			logger.Warn("waiting for database", "error", err)
		}

		select {
		case <-ctx.Done():
			if lastErr != nil {
				return lastErr
			}
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
