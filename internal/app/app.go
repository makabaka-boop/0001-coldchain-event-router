package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"coldchain-event-router/internal/api"
	"coldchain-event-router/internal/config"
	"coldchain-event-router/internal/jobs"
	"coldchain-event-router/internal/service"
	"coldchain-event-router/internal/store"
	"coldchain-event-router/internal/web"
)

type App struct {
	config      config.Config
	store       *store.DB
	maintenance *jobs.Maintenance
	server      *http.Server
}

func New(ctx context.Context, cfg config.Config) (*App, error) {
	database, err := store.Open(ctx, cfg.DatabasePath, cfg.BusyTimeout)
	if err != nil {
		return nil, fmt.Errorf("initialize database: %w", err)
	}
	svc := service.New(database)
	handler := api.New(svc, cfg.MaxBodyBytes, web.Handler()).Handler()
	server := api.NewHTTPServer(cfg.Address, handler, cfg.ReadTimeout, cfg.WriteTimeout, cfg.IdleTimeout)
	return &App{
		config: cfg, store: database, maintenance: jobs.New(database, cfg.MaintenanceInterval), server: server,
	}, nil
}

func (a *App) Close() error {
	return a.store.Close()
}

func (a *App) logReady() {
	slog.Info("cold-chain event router ready", "address", a.server.Addr, "database", a.config.DatabasePath)
}
