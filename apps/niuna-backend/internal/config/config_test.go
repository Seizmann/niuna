package config

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"log/slog"
	"strings"
	"testing"
)

func testKeyPEM(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{
		Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key),
	}))
}

func envGetter(env map[string]string) func(string) string {
	return func(key string) string { return env[key] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := loadFrom(envGetter(nil))
	if err != nil {
		t.Fatalf("load defaults: %v", err)
	}
	if cfg.Env != "development" || cfg.Port != 8080 || cfg.DatabaseURL != "" ||
		cfg.LogLevel != slog.LevelInfo || cfg.WorkerEnabled || cfg.WorkerConcurrency != 2 ||
		cfg.GitHubAppSlug != "rexio-niuna" || cfg.GitHubAppConfigured() || cfg.WebhookConfigured() {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadProductionRequiresDatabase(t *testing.T) {
	_, err := loadFrom(envGetter(map[string]string{"APP_ENV": "production"}))
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL is required") {
		t.Fatalf("expected DATABASE_URL requirement, got %v", err)
	}
}

func TestLoadProductionOK(t *testing.T) {
	cfg, err := loadFrom(envGetter(map[string]string{
		"APP_ENV":                "production",
		"DATABASE_URL":           "postgres://user:pass@localhost:5432/niuna",
		"PORT":                   "18080",
		"LOG_LEVEL":              "debug",
		"WORKER_ENABLED":         "true",
		"WORKER_CONCURRENCY":     "4",
		"GITHUB_APP_ID":          "12345",
		"GITHUB_APP_PRIVATE_KEY": strings.ReplaceAll(strings.TrimSpace(testKeyPEM(t)), "\n", `\n`),
		"GITHUB_WEBHOOK_SECRET":  "test-secret",
		"AUTH_ENCRYPTION_KEY":    "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	}))
	if err != nil {
		t.Fatalf("load production: %v", err)
	}
	if !cfg.IsProduction() || cfg.Port != 18080 || cfg.LogLevel != slog.LevelDebug ||
		!cfg.WorkerEnabled || cfg.WorkerConcurrency != 4 ||
		!cfg.GitHubAppConfigured() || !cfg.WebhookConfigured() ||
		len(cfg.AuthEncryptionKey) != 32 ||
		!strings.Contains(cfg.GitHubAppPrivateKey, "\n") {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	cases := map[string]map[string]string{
		"bad env":        {"APP_ENV": "staging"},
		"bad port":       {"PORT": "99999"},
		"non-numeric":    {"PORT": "http"},
		"bad log level":  {"LOG_LEVEL": "verbose"},
		"bad worker":     {"WORKER_ENABLED": "yes-please"},
		"worker no db":   {"WORKER_ENABLED": "true"},
		"bad db url":     {"DATABASE_URL": "mysql://localhost/db"},
		"bad max conns":  {"DATABASE_MAX_CONNS": "0"},
		"bad concurreny": {"WORKER_CONCURRENCY": "100"},
		"bad app id":     {"GITHUB_APP_ID": "abc"},
		"app id no key":  {"GITHUB_APP_ID": "123"},
		"bad slug":       {"GITHUB_APP_SLUG": "Not A Slug"},
		"bad key":        {"GITHUB_APP_ID": "123", "GITHUB_APP_PRIVATE_KEY": "nope"},
		"bad master key": {"AUTH_ENCRYPTION_KEY": "too-short"},
		"worker no key":  {"WORKER_ENABLED": "true", "DATABASE_URL": "postgres://u:p@localhost:5432/db"},
		"worker no app":  {"WORKER_ENABLED": "true", "DATABASE_URL": "postgres://u:p@localhost:5432/db", "AUTH_ENCRYPTION_KEY": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="},
	}
	for name, env := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := loadFrom(envGetter(env)); err == nil {
				t.Fatalf("expected error for %v", env)
			}
		})
	}
}

func TestLoadErrorNeverEchoesDatabaseURL(t *testing.T) {
	_, err := loadFrom(envGetter(map[string]string{
		"DATABASE_URL": "postgres://user:super-secret-value@",
	}))
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "super-secret-value") {
		t.Fatalf("error leaked credentials: %v", err)
	}
}

func TestLoadProductionRequiresGitHubApp(t *testing.T) {
	base := map[string]string{
		"APP_ENV":      "production",
		"DATABASE_URL": "postgres://user:pass@localhost:5432/db",
	}
	if _, err := loadFrom(envGetter(base)); err == nil ||
		!strings.Contains(err.Error(), "GITHUB_WEBHOOK_SECRET") {
		t.Fatalf("expected webhook secret requirement, got %v", err)
	}
	base["GITHUB_WEBHOOK_SECRET"] = "s"
	if _, err := loadFrom(envGetter(base)); err == nil ||
		!strings.Contains(err.Error(), "GITHUB_APP_ID") {
		t.Fatalf("expected app credentials requirement, got %v", err)
	}
}

func TestLoadErrorNeverEchoesPrivateKey(t *testing.T) {
	_, err := loadFrom(envGetter(map[string]string{
		"GITHUB_APP_ID":          "123",
		"GITHUB_APP_PRIVATE_KEY": "super-secret-key-material",
	}))
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "super-secret-key-material") {
		t.Fatalf("error leaked key material: %v", err)
	}
}

// Webhook-only mode: production server starts without AUTH_ENCRYPTION_KEY as long
// as the worker stays off.
func TestLoadProductionWebhookOnlyWithoutLLM(t *testing.T) {
	cfg, err := loadFrom(envGetter(map[string]string{
		"APP_ENV":                "production",
		"DATABASE_URL":           "postgres://u:p@localhost:5432/db",
		"GITHUB_APP_ID":          "12345",
		"GITHUB_APP_PRIVATE_KEY": strings.ReplaceAll(strings.TrimSpace(testKeyPEM(t)), "\n", `\n`),
		"GITHUB_WEBHOOK_SECRET":  "test-secret",
	}))
	if err != nil {
		t.Fatalf("webhook-only production load: %v", err)
	}
	if len(cfg.AuthEncryptionKey) != 0 || cfg.WorkerEnabled {
		t.Fatalf("expected no master key and worker off: %+v", cfg)
	}
}

func TestLoadDashboardAuthDefaultsUnconfigured(t *testing.T) {
	cfg, err := loadFrom(envGetter(nil))
	if err != nil {
		t.Fatalf("load defaults: %v", err)
	}
	if cfg.AuthConfigured() || cfg.CookieDomain != "" ||
		cfg.WebBaseURL != "https://niuna.rexio.pro" ||
		cfg.ConsoleOrigin != "https://niuna-admin.rexio.pro" ||
		cfg.APIBaseURL != "https://niuna-api.rexio.pro" {
		t.Fatalf("unexpected dashboard defaults: %+v", cfg)
	}
}

func TestLoadDashboardAuthConfigured(t *testing.T) {
	cfg, err := loadFrom(envGetter(map[string]string{
		"GITHUB_OAUTH_CLIENT_ID":     "client-123",
		"GITHUB_OAUTH_CLIENT_SECRET": "secret-value",
		"COOKIE_DOMAIN":              ".rexio.pro",
		"WEB_BASE_URL":               "https://niuna.rexio.pro/",
		"CONSOLE_ORIGIN":             "http://localhost:5173/",
		"API_BASE_URL":               "http://localhost:8080",
	}))
	if err != nil {
		t.Fatalf("load dashboard auth: %v", err)
	}
	if !cfg.AuthConfigured() || cfg.CookieDomain != ".rexio.pro" ||
		cfg.WebBaseURL != "https://niuna.rexio.pro" ||
		cfg.ConsoleOrigin != "http://localhost:5173" ||
		cfg.APIBaseURL != "http://localhost:8080" {
		t.Fatalf("unexpected dashboard config: %+v", cfg)
	}
}

func TestLoadDashboardAuthRejectsPartialOrInvalid(t *testing.T) {
	cases := map[string]map[string]string{
		"client id only":     {"GITHUB_OAUTH_CLIENT_ID": "client-123"},
		"client secret only": {"GITHUB_OAUTH_CLIENT_SECRET": "secret-value"},
		"bad cookie domain":  {"COOKIE_DOMAIN": "https://rexio.pro"},
		"cookie domain path": {"COOKIE_DOMAIN": ".rexio.pro/path"},
		"web url with path":  {"WEB_BASE_URL": "https://niuna.rexio.pro/dashboard"},
		"console with path":  {"CONSOLE_ORIGIN": "https://niuna-admin.rexio.pro/settings"},
		"api url no scheme":  {"API_BASE_URL": "niuna-api.rexio.pro"},
		"api url with query": {"API_BASE_URL": "https://niuna-api.rexio.pro?x=1"},
	}
	for name, env := range cases {
		if _, err := loadFrom(envGetter(env)); err == nil {
			t.Fatalf("%s: expected error, got nil", name)
		} else if strings.Contains(err.Error(), "secret-value") {
			t.Fatalf("%s: error echoes the client secret: %v", name, err)
		}
	}
}
