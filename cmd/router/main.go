package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"coldchain-event-router/internal/app"
	"coldchain-event-router/internal/config"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	cfg, err := config.Load()
	if err != nil {
		slog.Error("invalid configuration", "error", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	application, err := app.New(ctx, cfg)
	if err != nil {
		slog.Error("startup failed", "error", err)
		os.Exit(1)
	}
	defer application.Close()
	if err := application.Run(ctx); err != nil {
		slog.Error("service stopped with error", "error", err)
		os.Exit(1)
	}
}
