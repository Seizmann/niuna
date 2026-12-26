// Command server is the RexiO Niuna backend entry point.
//
// Roadmap steps 3-8b: config, structured logging, HTTP server with
// health/readiness endpoints, Postgres pool, GitHub App webhook receiver
// with installation tracking, the review/command worker, plan limits,
// and GitHub sign-in with the dashboard API. Billing checkout arrives
// in step 7b (REQUIREMENT.md section 10).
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
	"strings"
	"syscall"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/billing"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/buildinfo"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/config"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/dashboard"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/db"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/githubapp"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/jobs"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/review"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/secretbox"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/server"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(runHealthcheck())
	}
	if len(os.Args) > 1 && os.Args[1] == "llm-model" {
		os.Exit(runLLMModel(os.Args[2:]))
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

	// GitHub App client: constructed and validated now so bad
	// credentials fail at startup. The webhook receiver needs only the
	// secret; the review engine uses installation tokens.
	var ghClient *githubapp.Client
	if cfg.GitHubAppConfigured() {
		var err error
		ghClient, err = githubapp.NewClient(
			cfg.GitHubAppID, cfg.GitHubAppPrivateKey, githubapp.ClientOptions{},
		)
		if err != nil {
			return fmt.Errorf("github app client: %w", err)
		}
		logger.Info("github app configured",
			"app_id", cfg.GitHubAppID, "slug", cfg.GitHubAppSlug)
	} else {
		logger.Warn("github app not configured; webhook route reports not-configured")
	}

	if cfg.WorkerEnabled {
		// Config validation guarantees database, GitHub App, and the
		// AUTH_ENCRYPTION_KEY master key when the worker is on. LLM
		// provider/model config itself lives in llm_models. Review and
		// command job types are registered; limit_comment stays queued
		// for step 7.
		box, err := secretbox.NewBox(cfg.AuthEncryptionKey)
		if err != nil {
			return fmt.Errorf("secret box: %w", err)
		}
		engine := &review.Engine{
			GitHub: ghClient,
			Store:  review.NewDBStore(pool.Pool),
			Box:    box,
			Logger: logger,
		}
		worker := jobs.NewWorker(jobs.NewQueue(pool.Pool), logger, jobs.WorkerOptions{
			ID:          workerID(),
			Concurrency: cfg.WorkerConcurrency,
		})
		worker.Register(jobs.TypeAutoReview, engine.Handle)
		worker.Register(jobs.TypeIncrementalReview, engine.Handle)
		worker.Register(jobs.TypeCommand, engine.HandleCommand)
		worker.Register(jobs.TypeLimitComment, engine.HandleLimitComment)
		worker.Register(jobs.TypeAutonomyFix, engine.HandleAutonomyFix)
		worker.Register(jobs.TypeAutonomyMerge, engine.HandleAutonomyMerge)
		worker.Register(jobs.TypeSignupNotice, engine.HandleSignupNotice)
		go worker.Run(ctx)
		logger.Info("review/command/limit worker started", "concurrency", cfg.WorkerConcurrency)
	} else {
		logger.Info("worker disabled (WORKER_ENABLED=false); webhook-only mode")
	}
	var webhookHandler http.Handler
	if pool != nil {
		store := githubapp.NewDBStore(pool.Pool)
		if ghClient != nil {
			store = githubapp.NewDBStoreWithReconciler(pool.Pool, ghClient)
		}
		webhookHandler = githubapp.NewWebhookHandler(
			cfg.GitHubWebhookSecret, cfg.GitHubAppSlug, store, logger)
	} else {
		webhookHandler = githubapp.NewWebhookHandler(
			cfg.GitHubWebhookSecret, cfg.GitHubAppSlug, nil, logger)
	}

	// Dashboard API (step 8b). It is mounted even when sign-in or
	// the database is unconfigured: routes then answer 503
	// not_configured and /api/v1/meta reports auth_configured, so
	// the owner can deploy first and set the OAuth client secret
	// afterwards.
	var dashboardStore dashboard.Store
	if pool != nil {
		dashboardStore = dashboard.NewDBStore(pool.Pool)
	}
	var oauthClient dashboard.GitHub
	if cfg.AuthConfigured() {
		oauthClient = dashboard.NewOAuthClient(
			cfg.GitHubOAuthClientID, cfg.GitHubOAuthClientSecret)
		logger.Info("github dashboard sign-in configured")
	} else {
		logger.Warn("github dashboard sign-in not configured; " +
			"set GITHUB_OAUTH_CLIENT_ID and GITHUB_OAUTH_CLIENT_SECRET to enable it")
	}
	// Website + console origins (step 9). The website origin is
	// public and stays allowlisted; the console origin is private,
	// has no committed default, and is allowlisted only when the
	// owner sets CONSOLE_ORIGIN in the server environment.
	allowedOrigins := []string{cfg.WebBaseURL, "https://niuna.rexio.pro"}
	if cfg.ConsoleOrigin != "" {
		allowedOrigins = append(allowedOrigins, cfg.ConsoleOrigin)
	} else if cfg.IsProduction() {
		logger.Warn("CONSOLE_ORIGIN is not set; console CORS and " +
			"the /console sign-in redirect are disabled")
	}
	if !cfg.IsProduction() {
		allowedOrigins = append(allowedOrigins,
			"http://localhost:3000", "http://127.0.0.1:3000",
			"http://localhost:5173", "http://127.0.0.1:5173")
	}
	// Admin store + secret box (step 9). The box exists whenever
	// AUTH_ENCRYPTION_KEY is set, independent of the worker: the
	// admin API encrypts LLM keys and TOTP secrets with it.
	var adminStore dashboard.AdminStore
	if pool != nil {
		adminStore = dashboard.NewAdminDBStore(pool.Pool)
	}
	var secretBox *secretbox.Box
	if len(cfg.AuthEncryptionKey) > 0 {
		secretBox, err = secretbox.NewBox(cfg.AuthEncryptionKey)
		if err != nil {
			return fmt.Errorf("secret box: %w", err)
		}
	} else {
		logger.Warn("AUTH_ENCRYPTION_KEY not set; admin model key " +
			"writes and TOTP enrollment will report not_configured")
	}
	// Polar billing (step 7b). Unconfigured is graceful: checkout
	// answers 503 and meta reports billing_configured=false until
	// the owner sets the Polar env values.
	polarClient := &billing.Client{
		AccessToken: cfg.PolarAccessToken,
		ProductID:   cfg.PolarProductIDPro,
	}
	if cfg.BillingConfigured() {
		logger.Info("polar billing configured")
	} else {
		logger.Warn("polar billing not configured; " +
			"set POLAR_ACCESS_TOKEN and POLAR_PRODUCT_ID_PRO to enable checkout")
	}
	var polarWebhook http.Handler
	if pool != nil && cfg.PolarWebhookConfigured() {
		polarWebhook = billing.NewWebhookHandler(
			cfg.PolarWebhookSecret, billing.NewDBStore(pool.Pool), logger)
	} else {
		polarWebhook = billing.NewWebhookHandler(cfg.PolarWebhookSecret, nil, logger)
	}
	// Star-trial verification reuses the GitHub App client. It must
	// not use the claimant's installation token (scoped to their
	// repositories, so the trial repository is inaccessible); see
	// githubapp.Client.HasStarred. Unconfigured GitHub App: the
	// claim route answers 503.
	var starCheck func(ctx context.Context, githubUserID int64, login string) (bool, error)
	if ghClient != nil {
		starCheck = func(ctx context.Context, githubUserID int64, login string) (bool, error) {
			return ghClient.HasStarred(ctx, dashboard.TrialRepoFullName,
				githubUserID, login)
		}
	}
	dashboardAPI := dashboard.New(dashboard.Options{
		Store:          dashboardStore,
		GitHub:         oauthClient,
		AuthConfigured: cfg.AuthConfigured(),
		ClientID:       cfg.GitHubOAuthClientID,
		WebBaseURL:     cfg.WebBaseURL,
		APIBaseURL:     cfg.APIBaseURL,
		ConsoleOrigin:  cfg.ConsoleOrigin,
		CookieDomain:   cfg.CookieDomain,
		SecureCookies: cfg.IsProduction() ||
			strings.HasPrefix(cfg.APIBaseURL, "https://"),
		AllowedOrigins: allowedOrigins,
		Billing:        polarBilling{client: polarClient, webBaseURL: cfg.WebBaseURL},
		StarCheck:      starCheck,
		AdminStore:     adminStore,
		SecretBox:      secretBox,
		Logger:         logger,
	})

	httpServer := server.NewHTTPServer(
		":"+strconv.Itoa(cfg.Port),
		server.New(server.Options{
			Env: cfg.Env, DB: pinger, Webhook: webhookHandler,
			GitHubAppConfigured: cfg.GitHubAppConfigured(),
			AuthConfigured:      cfg.AuthConfigured(),
			PolarWebhook:        polarWebhook,
			BillingConfigured:   cfg.BillingConfigured(),
			API:                 dashboardAPI,
			Logger:              logger,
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

// polarBilling adapts internal/billing to the dashboard boundary,
// building the success/return URLs from the website origin.
type polarBilling struct {
	client     *billing.Client
	webBaseURL string
}

func (b polarBilling) Configured() bool { return b.client.Configured() }

func (b polarBilling) CreateCheckout(
	ctx context.Context, installation dashboard.Installation, user dashboard.User,
) (string, error) {
	email := ""
	if user.Email != nil {
		email = *user.Email
	}
	return b.client.CreateCheckout(ctx, billing.CheckoutRequest{
		InstallationID:       installation.ID,
		GitHubInstallationID: installation.GitHubInstallationID,
		UserID:               user.ID,
		CustomerEmail:        email,
		SuccessURL:           b.webBaseURL + "/dashboard/billing?checkout=success",
		ReturnURL:            b.webBaseURL + "/dashboard/billing",
	})
}

func (b polarBilling) CreatePortalSession(
	ctx context.Context, installation dashboard.Installation,
) (string, error) {
	return b.client.CreatePortalSession(ctx, installation.ID)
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
