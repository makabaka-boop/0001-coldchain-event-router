package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
)

func (a *App) Run(ctx context.Context) error {
	a.maintenance.Start(ctx)
	serverErrors := make(chan error, 1)
	go func() {
		a.logReady()
		serverErrors <- a.server.ListenAndServe()
	}()
	select {
	case <-ctx.Done():
		slog.Info("shutdown signal received")
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("http server: %w", err)
		}
		return nil
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), a.config.ShutdownTimeout)
	defer cancel()
	if err := a.server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful http shutdown: %w", err)
	}
	if err := a.maintenance.Stop(shutdownCtx); err != nil {
		return fmt.Errorf("stop maintenance task: %w", err)
	}
	return nil
}
