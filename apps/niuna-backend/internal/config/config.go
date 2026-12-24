// Package config loads and validates backend configuration from the
// environment. Secrets come only from environment variables (entered by
// the project owner on the server) and are never logged.
package config

import (
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Config is the validated backend configuration.
type Config struct {
	// Env is the deployment environment: development, test, or production.
	Env string
	// Port is the HTTP listen port.
	Port int
	// DatabaseURL is the Supabase Postgres connection string. Optional in
	// development (the server starts and /readyz reports not-ready),
	// required in production.
	DatabaseURL string
	// DatabaseMaxConns caps the pgx connection pool.
	DatabaseMaxConns int32
	// LogLevel is the structured-logging level.
	LogLevel slog.Level
	// WorkerEnabled starts the background job worker. It stays off until
	// real job handlers land (roadmap steps 4-5), so queued jobs are not
	// burned by a worker with no handlers.
	WorkerEnabled bool
	// WorkerConcurrency is how many jobs the worker runs at once.
	WorkerConcurrency int
}

// IsProduction reports whether the server runs in production mode.
func (c Config) IsProduction() bool { return c.Env == "production" }

// Load reads configuration from the process environment.
func Load() (Config, error) {
	return loadFrom(os.Getenv)
}

func loadFrom(getenv func(string) string) (Config, error) {
	cfg := Config{
		Env:               "development",
		Port:              8080,
		DatabaseMaxConns:  10,
		LogLevel:          slog.LevelInfo,
		WorkerConcurrency: 2,
	}

	if v := strings.TrimSpace(getenv("APP_ENV")); v != "" {
		switch v {
		case "development", "test", "production":
			cfg.Env = v
		default:
			return Config{}, fmt.Errorf("APP_ENV must be development, test, or production, got %q", v)
		}
	}

	if v := strings.TrimSpace(getenv("PORT")); v != "" {
		port, err := strconv.Atoi(v)
		if err != nil || port < 1 || port > 65535 {
			return Config{}, fmt.Errorf("PORT must be an integer between 1 and 65535, got %q", v)
		}
		cfg.Port = port
	}

	cfg.DatabaseURL = strings.TrimSpace(getenv("DATABASE_URL"))
	if cfg.DatabaseURL != "" {
		u, err := url.Parse(cfg.DatabaseURL)
		if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Host == "" {
			// Never echo the value: it contains credentials.
			return Config{}, fmt.Errorf("DATABASE_URL must be a valid postgres:// connection URL")
		}
	}
	if cfg.IsProduction() && cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required when APP_ENV=production")
	}

	if v := strings.TrimSpace(getenv("DATABASE_MAX_CONNS")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			return Config{}, fmt.Errorf("DATABASE_MAX_CONNS must be an integer between 1 and 100, got %q", v)
		}
		cfg.DatabaseMaxConns = int32(n)
	}

	if v := strings.TrimSpace(getenv("LOG_LEVEL")); v != "" {
		switch strings.ToLower(v) {
		case "debug":
			cfg.LogLevel = slog.LevelDebug
		case "info":
			cfg.LogLevel = slog.LevelInfo
		case "warn", "warning":
			cfg.LogLevel = slog.LevelWarn
		case "error":
			cfg.LogLevel = slog.LevelError
		default:
			return Config{}, fmt.Errorf("LOG_LEVEL must be debug, info, warn, or error, got %q", v)
		}
	}

	if v := strings.TrimSpace(getenv("WORKER_ENABLED")); v != "" {
		enabled, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("WORKER_ENABLED must be true or false, got %q", v)
		}
		cfg.WorkerEnabled = enabled
	}
	if cfg.WorkerEnabled && cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("WORKER_ENABLED=true requires DATABASE_URL (jobs live in Postgres)")
	}

	if v := strings.TrimSpace(getenv("WORKER_CONCURRENCY")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 32 {
			return Config{}, fmt.Errorf("WORKER_CONCURRENCY must be an integer between 1 and 32, got %q", v)
		}
		cfg.WorkerConcurrency = n
	}

	return cfg, nil
}
