package jobs

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"coldchain-event-router/internal/store"
)

type Maintenance struct {
	store    *store.DB
	interval time.Duration
	cancel   context.CancelFunc
	done     chan struct{}
	once     sync.Once
}

func New(database *store.DB, interval time.Duration) *Maintenance {
	return &Maintenance{store: database, interval: interval, done: make(chan struct{})}
}

func (m *Maintenance) Start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	m.cancel = cancel
	go func() {
		defer close(m.done)
		ticker := time.NewTicker(m.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.run(ctx)
			}
		}
	}()
}

func (m *Maintenance) Stop(ctx context.Context) error {
	m.once.Do(func() {
		if m.cancel != nil {
			m.cancel()
		}
	})
	select {
	case <-m.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *Maintenance) run(ctx context.Context) {
	if err := m.store.Checkpoint(ctx); err != nil {
		slog.Warn("WAL checkpoint failed", "error", err)
	}
	removed, err := m.store.CleanupDuplicateAttempts(ctx, time.Now().UTC().Add(-90*24*time.Hour))
	if err != nil {
		slog.Warn("duplicate cleanup failed", "error", err)
		return
	}
	if removed > 0 {
		slog.Info("old duplicate attempts removed", "count", removed)
	}
}
