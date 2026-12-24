// Package config loads and validates backend configuration from the
// environment. Secrets come only from environment variables (entered by
// the project owner on the server) and are never logged.
package config

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/secretbox"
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
	// WorkerEnabled starts the background job worker (review engine,
	// roadmap step 5). It requires the database, GitHub App credentials,
	// and LLM configuration; the server without the worker still starts
	// for webhook-only mode.
	WorkerEnabled bool
	// WorkerConcurrency is how many jobs the worker runs at once.
	WorkerConcurrency int
	// GitHubAppID is the numeric GitHub App ID (0 when unconfigured).
	GitHubAppID int64
	// GitHubAppPrivateKey is the app RSA private key PEM, normalized from
	// escaped-newline env form. Secret: never logged or echoed.
	GitHubAppPrivateKey string
	// GitHubWebhookSecret verifies webhook HMAC signatures. Secret.
	GitHubWebhookSecret string
	// GitHubAppSlug is the app slug used for @mentions (rexio-niuna).
	GitHubAppSlug string
	// AuthEncryptionKey is the decoded 32-byte master key that encrypts
	// LLM provider API keys at rest in the llm_models table. It is the
	// only LLM-related env secret: provider/model config itself lives in
	// the database (admin-panel managed, step 9). Secret: never logged.
	AuthEncryptionKey []byte
}

// GitHubAppConfigured reports whether app auth credentials are present.
func (c Config) GitHubAppConfigured() bool {
	return c.GitHubAppID > 0 && c.GitHubAppPrivateKey != ""
}

// WebhookConfigured reports whether webhook deliveries can be verified.
func (c Config) WebhookConfigured() bool { return c.GitHubWebhookSecret != "" }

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
		GitHubAppSlug:     "rexio-niuna",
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

	if v := strings.TrimSpace(getenv("GITHUB_APP_ID")); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			return Config{}, fmt.Errorf("GITHUB_APP_ID must be a positive integer")
		}
		cfg.GitHubAppID = id
	}
	if v := strings.TrimSpace(getenv("GITHUB_APP_PRIVATE_KEY")); v != "" {
		normalized := strings.ReplaceAll(v, `\n`, "\n")
		if err := validateRSAPrivateKeyPEM(normalized); err != nil {
			// Never echo key material.
			return Config{}, fmt.Errorf("GITHUB_APP_PRIVATE_KEY must be a valid RSA private key PEM")
		}
		cfg.GitHubAppPrivateKey = normalized
	}
	if (cfg.GitHubAppID > 0) != (cfg.GitHubAppPrivateKey != "") {
		return Config{}, fmt.Errorf(
			"GITHUB_APP_ID and GITHUB_APP_PRIVATE_KEY must be set together")
	}
	cfg.GitHubWebhookSecret = strings.TrimSpace(getenv("GITHUB_WEBHOOK_SECRET"))
	if v := strings.TrimSpace(getenv("GITHUB_APP_SLUG")); v != "" {
		if !regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`).MatchString(v) {
			return Config{}, fmt.Errorf("GITHUB_APP_SLUG must be a lowercase slug")
		}
		cfg.GitHubAppSlug = v
	}
	// LLM provider/model configuration is database-based (llm_models
	// table, DECISION 2026-12-24) so the admin panel can change it
	// without a redeploy. The only LLM-related env secret is the master
	// key encrypting stored API keys. Webhook-only mode starts without
	// it; the worker requires it.
	if v := strings.TrimSpace(getenv("AUTH_ENCRYPTION_KEY")); v != "" {
		key, err := secretbox.ParseMasterKey(v)
		if err != nil {
			return Config{}, err
		}
		cfg.AuthEncryptionKey = key
	}
	if cfg.WorkerEnabled {
		if !cfg.GitHubAppConfigured() {
			return Config{}, fmt.Errorf(
				"WORKER_ENABLED=true requires GITHUB_APP_ID and GITHUB_APP_PRIVATE_KEY (review engine calls the GitHub API)")
		}
		if len(cfg.AuthEncryptionKey) == 0 {
			return Config{}, fmt.Errorf(
				"WORKER_ENABLED=true requires AUTH_ENCRYPTION_KEY (decrypts LLM API keys stored in the database; generate with: openssl rand -base64 32)")
		}
	}

	if cfg.IsProduction() {
		// Production serves real webhooks: unverifiable deliveries and
		// missing app auth are startup errors, not runtime surprises.
		if !cfg.WebhookConfigured() {
			return Config{}, fmt.Errorf(
				"GITHUB_WEBHOOK_SECRET is required when APP_ENV=production")
		}
		if !cfg.GitHubAppConfigured() {
			return Config{}, fmt.Errorf(
				"GITHUB_APP_ID and GITHUB_APP_PRIVATE_KEY are required when APP_ENV=production")
		}
	}

	return cfg, nil
}

// validateRSAPrivateKeyPEM checks PEM structure without exposing material.
func validateRSAPrivateKeyPEM(pemText string) error {
	block, _ := pem.Decode([]byte(pemText))
	if block == nil {
		return fmt.Errorf("not PEM")
	}
	if _, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return err
	}
	if _, ok := parsed.(*rsa.PrivateKey); !ok {
		return fmt.Errorf("not RSA")
	}
	return nil
}
