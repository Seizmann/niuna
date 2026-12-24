// Command server is the RexiO Niuna backend entry point.
//
// Roadmap steps 3-4: config, structured logging, HTTP server with
// health/readiness endpoints, Postgres pool, job worker skeleton, and
// the GitHub App webhook receiver with installation tracking. The
// review engine and product API arrive in later roadmap steps
// (REQUIREMENT.md section 10).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/buildinfo"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/config"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/db"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/githubapp"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/jobs"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/server"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(runHealthcheck())
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "niuna-backend:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: cfg.LogLevel,
	}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(),
		syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var pool *db.Pool
	var pinger server.Pinger
	if cfg.DatabaseURL != "" {
		pool, err = db.Connect(ctx, cfg.DatabaseURL, cfg.DatabaseMaxConns)
		if err != nil {
			return err
		}
		defer pool.Close()
		pinger = pool
	} else {
		logger.Warn("DATABASE_URL not set; /readyz will report not-ready")
	}

	if cfg.WorkerEnabled {
		// Config validation guarantees a database when the worker is on.
		worker := jobs.NewWorker(jobs.NewQueue(pool.Pool), logger, jobs.WorkerOptions{
			ID:          workerID(),
			Concurrency: cfg.WorkerConcurrency,
		})
		// No handlers yet: they arrive with the webhook receiver and
		// review engine (roadmap steps 4-5). Unknown job types fail
		// safely through retry/dead instead of crashing the process.
		go worker.Run(ctx)
		logger.Info("job worker started", "concurrency", cfg.WorkerConcurrency)
	}

	// GitHub App auth client skeleton (step 4): constructed and validated
	// now so bad credentials fail at startup; product API calls arrive
	// with the review engine (step 5).
	if cfg.GitHubAppConfigured() {
		if _, err := githubapp.NewClient(
			cfg.GitHubAppID, cfg.GitHubAppPrivateKey, githubapp.ClientOptions{},
		); err != nil {
			return fmt.Errorf("github app client: %w", err)
		}
		logger.Info("github app configured",
			"app_id", cfg.GitHubAppID, "slug", cfg.GitHubAppSlug)
	} else {
		logger.Warn("github app not configured; webhook route reports not-configured")
	}
	var webhookHandler http.Handler
	if pool != nil {
		webhookHandler = githubapp.NewWebhookHandler(
			cfg.GitHubWebhookSecret, cfg.GitHubAppSlug,
			githubapp.NewDBStore(pool.Pool), logger)
	} else {
		webhookHandler = githubapp.NewWebhookHandler(
			cfg.GitHubWebhookSecret, cfg.GitHubAppSlug, nil, logger)
	}

	httpServer := server.NewHTTPServer(
		":"+strconv.Itoa(cfg.Port),
		server.New(server.Options{
			Env: cfg.Env, DB: pinger, Webhook: webhookHandler,
			GitHubAppConfigured: cfg.GitHubAppConfigured(), Logger: logger,
		}),
	)

	errCh := make(chan error, 1)
	go func() {
		logger.Info("niuna-backend listening",
			"port", cfg.Port,
			"environment", cfg.Env,
			"version", buildinfo.Version,
			"commit", buildinfo.Commit,
		)
		errCh <- httpServer.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
		logger.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(
			context.Background(), 15*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("graceful shutdown: %w", err)
		}
		return nil
	}
}

func workerID() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "unknown-host"
	}
	return fmt.Sprintf("%s-%d", host, os.Getpid())
}

// runHealthcheck probes the running server; used by the Docker
// HEALTHCHECK. It intentionally reads only PORT so it works even if the
// rest of the configuration is broken.
func runHealthcheck() int {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck failed:", err)
		return 1
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "healthcheck failed: status", resp.Status)
		return 1
	}
	return 0
}
