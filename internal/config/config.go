package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	Address             string
	DatabasePath        string
	ReadTimeout         time.Duration
	WriteTimeout        time.Duration
	IdleTimeout         time.Duration
	ShutdownTimeout     time.Duration
	MaintenanceInterval time.Duration
	BusyTimeout         time.Duration
	MaxBodyBytes        int64
}

func Load() (Config, error) {
	cfg := Config{
		Address:             "0.0.0.0:8080",
		DatabasePath:        env("ROUTER_DB_PATH", "/data/router.db"),
		ReadTimeout:         10 * time.Second,
		WriteTimeout:        15 * time.Second,
		IdleTimeout:         60 * time.Second,
		ShutdownTimeout:     10 * time.Second,
		MaintenanceInterval: time.Hour,
		BusyTimeout:         5 * time.Second,
		MaxBodyBytes:        64 * 1024,
	}
	var err error
	if cfg.ReadTimeout, err = durationEnv("ROUTER_READ_TIMEOUT", cfg.ReadTimeout); err != nil {
		return Config{}, err
	}
	if cfg.WriteTimeout, err = durationEnv("ROUTER_WRITE_TIMEOUT", cfg.WriteTimeout); err != nil {
		return Config{}, err
	}
	if cfg.IdleTimeout, err = durationEnv("ROUTER_IDLE_TIMEOUT", cfg.IdleTimeout); err != nil {
		return Config{}, err
	}
	if cfg.ShutdownTimeout, err = durationEnv("ROUTER_SHUTDOWN_TIMEOUT", cfg.ShutdownTimeout); err != nil {
		return Config{}, err
	}
	if cfg.MaintenanceInterval, err = durationEnv("ROUTER_MAINTENANCE_INTERVAL", cfg.MaintenanceInterval); err != nil {
		return Config{}, err
	}
	if cfg.BusyTimeout, err = durationEnv("ROUTER_BUSY_TIMEOUT", cfg.BusyTimeout); err != nil {
		return Config{}, err
	}
	if raw := os.Getenv("ROUTER_MAX_BODY_BYTES"); raw != "" {
		cfg.MaxBodyBytes, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || cfg.MaxBodyBytes < 1024 {
			return Config{}, fmt.Errorf("ROUTER_MAX_BODY_BYTES must be an integer >= 1024")
		}
	}
	if cfg.DatabasePath == "" {
		return Config{}, fmt.Errorf("ROUTER_DB_PATH cannot be empty")
	}
	return cfg, nil
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func durationEnv(name string, fallback time.Duration) (time.Duration, error) {
	raw := os.Getenv(name)
	if raw == "" {
		return fallback, nil
	}
	value, err := time.ParseDuration(raw)
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration", name)
	}
	return value, nil
}
