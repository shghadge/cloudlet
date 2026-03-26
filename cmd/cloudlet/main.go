package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/shghadge/cloudlet/internal/config"

	"github.com/shghadge/cloudlet/internal/database"
	"github.com/shghadge/cloudlet/internal/httpapi"
	"github.com/shghadge/cloudlet/internal/instances"
	"github.com/shghadge/cloudlet/internal/jobs"
	"github.com/shghadge/cloudlet/internal/outbox"
	"github.com/shghadge/cloudlet/internal/worker"
)

// main starts the API after database connectivity and schema setup succeed.
func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg := config.Load()
	db, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("connect database", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	// Apply migrations
	if err := database.Migrate(ctx, db); err != nil {
		logger.Error("migrate database", "error", err)
		os.Exit(1)
	}

	instanceRepository := instances.NewRepository(db)
	jobRepository := jobs.NewRepository(db)
	outboxRepository := outbox.NewRepository(db)
	outboxWorker := outbox.NewWorker(outboxRepository, outbox.LogHandler(logger), logger)
	go outboxWorker.Run(ctx)
	lifecycleWorker := worker.New(jobRepository, instanceRepository, logger)
	go lifecycleWorker.Run(ctx)
	api := httpapi.NewServer(db, instanceRepository, logger)
	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           api.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logger.Info("cloudlet api listening", "addr", cfg.Addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("serve http", "error", err)
			stop()
		}
	}()

	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpapi.Shutdown(shutdownCtx, server); err != nil {
		logger.Error("shutdown http", "error", err)
	}
}
