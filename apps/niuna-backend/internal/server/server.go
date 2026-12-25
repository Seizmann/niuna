// Package server is the backend HTTP layer: routing, middleware
// (request IDs, structured access logs, panic recovery), the
// foundation endpoints, and mounting the authenticated dashboard
// API (internal/dashboard, roadmap step 8b) under /api/v1/.
package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/buildinfo"
)

// Pinger reports database reachability for /readyz.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Options configures the HTTP handler.
type Options struct {
	// Env is the deployment environment name, shown by /api/v1/meta.
	Env string
	// DB may be nil when DATABASE_URL is not configured (development).
	// /readyz then reports not-ready instead of pretending to be ready.
	DB Pinger
	// Webhook is the GitHub App webhook handler (POST /webhooks/github).
	// When nil, the route answers 503 not_configured.
	Webhook http.Handler
	// GitHubAppConfigured is reported by /api/v1/meta (boolean only).
	GitHubAppConfigured bool
	// AuthConfigured is reported by /api/v1/meta (boolean only):
	// whether GitHub dashboard sign-in credentials are set.
	AuthConfigured bool
	// PolarWebhook is the Polar billing webhook handler
	// (POST /webhooks/polar, step 7b). When nil, 503.
	PolarWebhook http.Handler
	// BillingConfigured is reported by /api/v1/meta (boolean only).
	BillingConfigured bool
	// API is the auth + dashboard handler mounted under /api/v1/
	// (except /api/v1/meta, which stays here). When nil, those
	// routes answer the JSON 404.
	API    http.Handler
	Logger *slog.Logger
}

type handler struct {
	env                 string
	db                  Pinger
	webhook             http.Handler
	githubAppConfigured bool
	authConfigured      bool
	polarWebhook        http.Handler
	billingConfigured   bool
	api                 http.Handler
	logger              *slog.Logger
}

// New returns the root HTTP handler with middleware applied.
func New(opts Options) http.Handler {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	h := &handler{
		env: opts.Env, db: opts.DB, webhook: opts.Webhook,
		githubAppConfigured: opts.GitHubAppConfigured,
		authConfigured:      opts.AuthConfigured,
		polarWebhook:        opts.PolarWebhook,
		billingConfigured:   opts.BillingConfigured,
		api:                 opts.API, logger: logger,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.healthz)
	mux.HandleFunc("GET /readyz", h.readyz)
	mux.HandleFunc("GET /api/v1/meta", h.meta)
	if h.api != nil {
		// The dashboard handler owns its subroutes, CORS, CSRF, and
		// session checks; the exact /api/v1/meta pattern above wins
		// over this subtree pattern.
		mux.Handle("/api/v1/", h.api)
	}
	mux.HandleFunc("POST /webhooks/github", h.githubWebhook)
	mux.HandleFunc("POST /webhooks/polar", h.polarWebhookRoute)
	mux.HandleFunc("/", h.fallback)

	return h.recoverPanic(h.requestID(h.accessLog(mux)))
}

// NewHTTPServer builds an http.Server with conservative timeouts.
func NewHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

func (h *handler) healthz(w http.ResponseWriter, r *http.Request) {
	// Liveness only: no database check, so orchestrators do not restart
	// the process while the database is briefly unreachable.
	writeJSON(w, http.StatusOK, map[string]any{
		"service": "niuna-backend",
		"status":  "ok",
		"version": buildinfo.Version,
	})
}

func (h *handler) readyz(w http.ResponseWriter, r *http.Request) {
	if h.db == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"service":  "niuna-backend",
			"status":   "not_ready",
			"database": "not_configured",
		})
		return
	}
	if err := h.db.Ping(r.Context()); err != nil {
		h.logger.Warn("readiness check failed", "error", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"service":  "niuna-backend",
			"status":   "not_ready",
			"database": "unreachable",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"service":  "niuna-backend",
		"status":   "ready",
		"database": "ok",
	})
}

func (h *handler) meta(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"service":               "niuna-backend",
		"name":                  "RexiO Niuna",
		"status":                "ok",
		"version":               buildinfo.Version,
		"commit":                buildinfo.Commit,
		"environment":           h.env,
		"github_app_configured": h.githubAppConfigured,
		"auth_configured":       h.authConfigured,
		"billing_configured":    h.billingConfigured,
	})
}

func (h *handler) githubWebhook(w http.ResponseWriter, r *http.Request) {
	if h.webhook == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"status": "not_configured",
			"error":  "github app webhook is not configured",
		})
		return
	}
	h.webhook.ServeHTTP(w, r)
}

func (h *handler) polarWebhookRoute(w http.ResponseWriter, r *http.Request) {
	if h.polarWebhook == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"status": "not_configured",
			"error":  "polar billing webhook is not configured",
		})
		return
	}
	h.polarWebhook.ServeHTTP(w, r)
}

func (h *handler) fallback(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/healthz", "/readyz", "/api/v1/meta", "/webhooks/github", "/webhooks/polar":
		writeError(w, r, http.StatusMethodNotAllowed, "method_not_allowed",
			"method not allowed for this route")
	default:
		writeError(w, r, http.StatusNotFound, "not_found", "route not found")
	}
}

func writeJSON(w http.ResponseWriter, status int, body map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]any{
			"code":    code,
			"message": message,
		},
		"request_id": requestIDFrom(r.Context()),
	})
}

// --- middleware ---

type contextKey string

const requestIDKey contextKey = "request_id"

func requestIDFrom(ctx context.Context) string {
	if v, ok := ctx.Value(requestIDKey).(string); ok {
		return v
	}
	return ""
}

// requestID accepts a sane inbound X-Request-ID or generates one, echoes
// it in the response, and stores it in the request context for logs.
func (h *handler) requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if len(id) == 0 || len(id) > 128 {
			id = newRequestID()
		}
		w.Header().Set("X-Request-ID", id)
		ctx := context.WithValue(r.Context(), requestIDKey, id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func newRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "unknown"
	}
	return hex.EncodeToString(b[:])
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(status int) {
	s.status = status
	s.ResponseWriter.WriteHeader(status)
}

// accessLog logs one structured line per request: method, path, status,
// duration, request ID. Bodies, query strings, and headers are never
// logged (they can carry secrets).
func (h *handler) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		h.logger.Info("http request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
			"request_id", requestIDFrom(r.Context()),
		)
	})
}

// recoverPanic turns handler panics into a JSON 500 instead of a dropped
// connection.
func (h *handler) recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				h.logger.Error("handler panic",
					"panic", rec,
					"path", r.URL.Path,
					"request_id", requestIDFrom(r.Context()),
				)
				writeError(w, r, http.StatusInternalServerError, "internal",
					"internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
