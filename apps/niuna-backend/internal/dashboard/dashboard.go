// Package dashboard is the authenticated product API behind
// niuna.rexio.pro (roadmap step 8b): GitHub sign-in via the GitHub
// App user-authorization flow, opaque database sessions, and the
// dashboard endpoints (overview, repositories, billing, settings).
//
// Security model:
//   - The GitHub user OAuth token is used once at login (fetch the
//     user and their installations) and then discarded. It is never
//     stored or logged.
//   - Installation ownership is recorded in user_installations at
//     login and refreshed on every login; every dashboard query is
//     scoped through that mapping, so another user's installation or
//     repository IDs answer 404 (no IDOR, no existence leak).
//     Trade-off: GitHub-side access changes take effect at the next
//     login, not instantly.
//   - Sessions are opaque random tokens; only the SHA-256 hash is
//     stored (sessions table), so no SESSION_SECRET exists.
//   - The session cookie is httpOnly, Secure, SameSite=Lax, scoped
//     by COOKIE_DOMAIN when set (e.g. .rexio.pro). Mutations also
//     require the X-Niuna-Request custom header (CSRF) and, when an
//     Origin header is present, an allowlisted origin.
//   - CORS allows only the website origin (plus localhost in
//     development) with credentials.
package dashboard

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/plan"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/secretbox"
)

// ErrNotFound is returned by the store when a row does not exist or
// is not visible to the requesting user.
var ErrNotFound = errors.New("not found")

// ErrActiveRepoLimit is returned when activating a repository would
// exceed the free plan's active-repository limit.
var ErrActiveRepoLimit = errors.New("free plan active repository limit reached")

// ErrProFeatureRequired is returned when enabling a Pro-only autonomy
// toggle (auto-approve or auto-merge) on a free-plan installation.
// Disabling is always allowed, including after a downgrade.
var ErrProFeatureRequired = errors.New("auto-approve and auto-merge require the Pro plan")

// SessionLifetime is how long a dashboard session stays valid.
const SessionLifetime = 30 * 24 * time.Hour

// SessionCookieName is the browser cookie carrying the opaque
// session token.
const SessionCookieName = "niuna_session"

const (
	stateCookieName  = "niuna_oauth_state"
	returnCookieName = "niuna_oauth_return_to"
	// refCookieName / inviteCookieName carry referral and
	// creator-invite attribution codes from sign-in start to the
	// OAuth callback, with the same short lifetime as state.
	refCookieName    = "niuna_oauth_ref"
	inviteCookieName = "niuna_oauth_invite"
	// csrfHeader must be present on every mutation. A custom header
	// forces a CORS preflight cross-origin, which only the website
	// origin passes; same-site form posts cannot set it.
	csrfHeader      = "X-Niuna-Request"
	csrfHeaderValue = "1"
)

// User is a signed-in dashboard user (GitHub identity only).
type User struct {
	ID           string  `json:"id"`
	GitHubUserID int64   `json:"github_user_id"`
	Login        string  `json:"login"`
	DisplayName  *string `json:"display_name"`
	AvatarURL    *string `json:"avatar_url"`
	Email        *string `json:"email"`
	IsAdmin      bool    `json:"is_admin"`
	// Status is active, blocked, or deleted; never sent to clients.
	Status string `json:"-"`
}

// Installation is one GitHub App installation the user may access.
type Installation struct {
	ID                   string `json:"id"`
	GitHubInstallationID int64  `json:"github_installation_id"`
	AccountLogin         string `json:"account_login"`
	AccountType          string `json:"account_type"`
	// Plan is the stored billing plan ("free"/"paid"); Polar and
	// manual grants own it. EffectivePlan is what limits/features
	// use: "paid" while a star trial or Pro grant is active. The
	// handler fills EffectivePlan per request (it is
	// time-dependent).
	Plan               string     `json:"plan"`
	EffectivePlan      string     `json:"effective_plan"`
	Status             string     `json:"status"`
	Role               string     `json:"role"`
	ActiveRepositories int        `json:"active_repositories"`
	TrialClaimedAt     *time.Time `json:"trial_claimed_at"`
	TrialEndsAt        *time.Time `json:"trial_ends_at"`
	// GrantEndsAt is the max end over non-revoked Pro grants
	// (trial/referral/admin gift/creator invite), denormalized
	// on the installation row.
	GrantEndsAt *time.Time `json:"grant_ends_at"`
	// CycleStartedAt anchors the monthly usage cycle; the derived
	// window is what the API returns, not the anchor itself.
	CycleStartedAt time.Time `json:"-"`
}

// EffectivePlanAt resolves the effective plan at now.
func (inst Installation) EffectivePlanAt(now time.Time) string {
	return plan.Effective(inst.Plan, inst.TrialEndsAt, inst.GrantEndsAt, now)
}

// Grant is the Pro-grant block in overview/billing responses: the
// later of the trial end and the grant-ledger end, so a stacked
// gift/reward never appears to shorten Pro.
type Grant struct {
	Active   bool       `json:"active"`
	EndsAt   *time.Time `json:"ends_at"`
	DaysLeft int        `json:"days_left"`
}

// GrantAt builds the grant block for this installation at now.
func (inst Installation) GrantAt(now time.Time) Grant {
	ends := plan.LaterEndsAt(inst.TrialEndsAt, inst.GrantEndsAt)
	return Grant{
		Active:   plan.GrantActive(ends, now),
		EndsAt:   ends,
		DaysLeft: plan.DaysLeft(ends, now),
	}
}

// Trial is the star-trial block in overview/billing responses.
type Trial struct {
	// Eligible: stored plan free and trial never claimed.
	Eligible  bool       `json:"eligible"`
	ClaimedAt *time.Time `json:"claimed_at"`
	EndsAt    *time.Time `json:"ends_at"`
	Active    bool       `json:"active"`
	DaysLeft  int        `json:"days_left"`
}

// TrialAt builds the trial block for this installation at now.
func (inst Installation) TrialAt(now time.Time) Trial {
	return Trial{
		Eligible:  inst.Plan == "free" && inst.TrialClaimedAt == nil,
		ClaimedAt: inst.TrialClaimedAt,
		EndsAt:    inst.TrialEndsAt,
		Active:    plan.TrialActive(inst.TrialEndsAt, now),
		DaysLeft:  plan.DaysLeft(inst.TrialEndsAt, now),
	}
}

// Repository is one installed repository with its dashboard settings.
type Repository struct {
	ID                 string   `json:"id"`
	GitHubRepoID       int64    `json:"github_repo_id"`
	FullName           string   `json:"full_name"`
	IsPrivate          bool     `json:"is_private"`
	Active             bool     `json:"active"`
	Enabled            bool     `json:"enabled"`
	Language           string   `json:"language"`
	IgnorePaths        []string `json:"ignore_paths"`
	CustomInstructions *string  `json:"custom_instructions"`
	InstallationID     string   `json:"installation_id"`
	// Autonomy boundaries (2026-12-25): per-repository opt-in
	// toggles, all default false. AutoFix is Free and Pro;
	// AutoApprove and AutoMerge are Pro only.
	AutoFix     bool `json:"auto_fix"`
	AutoApprove bool `json:"auto_approve"`
	AutoMerge   bool `json:"auto_merge"`
}

// RecentReview is review metadata for the overview list. No comment
// bodies or diffs exist to return (metadata-only rule).
type RecentReview struct {
	Repository     string     `json:"repository"`
	PRNumber       int        `json:"pr_number"`
	Status         string     `json:"status"`
	LastReviewedAt *time.Time `json:"last_reviewed_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// Subscription is the billing state of one installation, if any.
type Subscription struct {
	Provider           string     `json:"provider"`
	Plan               string     `json:"plan"`
	Status             string     `json:"status"`
	CurrentPeriodStart *time.Time `json:"current_period_start"`
	CurrentPeriodEnd   *time.Time `json:"current_period_end"`
	CancelAtPeriodEnd  bool       `json:"cancel_at_period_end"`
}

// RepositoryPatch is a validated partial repository-settings update.
// Nil fields are left unchanged. CustomInstructions uses a double
// pointer so an explicit JSON null (clear) differs from absent.
type RepositoryPatch struct {
	Enabled            *bool
	Active             *bool
	Language           *string
	IgnorePaths        *[]string
	CustomInstructions **string
	AutoFix            *bool
	AutoApprove        *bool
	AutoMerge          *bool
}

// GitHubUser is the identity fetched from GET /user at login.
type GitHubUser struct {
	ID        int64
	Login     string
	Name      *string
	AvatarURL *string
	Email     *string
}

// GitHubInstallation is one entry of GET /user/installations.
type GitHubInstallation struct {
	ID           int64
	AccountID    int64
	AccountLogin string
	AccountType  string // "user" or "organization" (normalized)
}

// GitHub is the user-authorization client used at login. The token
// returned by ExchangeCode is used for the two fetches and then
// discarded by the handler.
type GitHub interface {
	ExchangeCode(ctx context.Context, code, redirectURI string) (string, error)
	FetchUser(ctx context.Context, token string) (GitHubUser, error)
	FetchUserInstallations(ctx context.Context, token string) ([]GitHubInstallation, error)
}

// Store is the dashboard persistence boundary. Every method that
// takes a user ID must scope through user_installations.
type Store interface {
	UpsertUser(ctx context.Context, gh GitHubUser) (User, error)
	// RefreshUserInstallations replaces the user's ownership mapping
	// with the installations GitHub reported, keeping only ones
	// already tracked in the installations table.
	RefreshUserInstallations(ctx context.Context, user User, installs []GitHubInstallation) error
	CreateSession(ctx context.Context, userID, tokenHash string, expiresAt time.Time) error
	UserBySessionHash(ctx context.Context, tokenHash string) (User, error)
	DeleteSession(ctx context.Context, tokenHash string) error
	ListUserInstallations(ctx context.Context, userID string) ([]Installation, error)
	// UsageCount counts completed usage in [start, end), excluding
	// rows created in [excludeStart, excludeEnd) when both are set
	// (star-trial usage never eats the free allowance).
	UsageCount(ctx context.Context, installationID string, start, end time.Time, excludeStart, excludeEnd *time.Time) (int, error)
	// ClaimTrial atomically claims the one-time star trial:
	// claimed=false when the installation is already paid or the
	// trial was already claimed (race-safe conditional update).
	// The trial pro_grants row and grant_ends_at update land in
	// the same transaction.
	ClaimTrial(ctx context.Context, installationID string) (claimedAt, endsAt time.Time, claimed bool, err error)
	// ReferralSummary returns the user's referral code (generated
	// lazily on first read) and referral progress.
	ReferralSummary(ctx context.Context, userID string, now time.Time) (ReferralSummary, error)
	// AttributeReferral records referral attribution from a code
	// presented at sign-in. Invalid, self, already-referred, and
	// already-active (completed reviews exist) cases are silent
	// no-ops, never sign-in failures.
	AttributeReferral(ctx context.Context, userID, code string) error
	// SetPendingInvite records a creator-invite code presented at
	// sign-in as pending redemption. Invalid/expired/revoked/
	// redeemed codes are silent no-ops.
	SetPendingInvite(ctx context.Context, userID, code string) error
	// RedeemPendingInvite redeems the pending invite onto the
	// user's earliest personal installation, exactly once.
	RedeemPendingInvite(ctx context.Context, userID string) error
	RepositoryCounts(ctx context.Context, installationID string) (active, total int, err error)
	RecentReviews(ctx context.Context, installationID string, limit int) ([]RecentReview, error)
	ListRepositories(ctx context.Context, installationID string) ([]Repository, error)
	// PatchRepository updates settings only when the repository's
	// installation is in the user's mapping (else ErrNotFound),
	// returns ErrActiveRepoLimit when activation would exceed the
	// free-plan limit, and ErrProFeatureRequired when enabling
	// auto-approve/auto-merge on the free plan.
	PatchRepository(ctx context.Context, userID, repositoryID string, patch RepositoryPatch) (Repository, error)
	Subscription(ctx context.Context, installationID string) (*Subscription, error)
}

// Billing is the Polar checkout/portal boundary (step 7b),
// implemented by internal/billing in main.
type Billing interface {
	Configured() bool
	CreateCheckout(ctx context.Context, installation Installation, user User) (string, error)
	CreatePortalSession(ctx context.Context, installation Installation) (string, error)
}

// Options configures the dashboard handler.
type Options struct {
	// Store may be nil when DATABASE_URL is unconfigured; every
	// route then answers 503 not_configured.
	Store Store
	// GitHub may be nil when OAuth credentials are unconfigured;
	// the auth start route then answers 503 not_configured and
	// AuthConfigured is false.
	GitHub         GitHub
	AuthConfigured bool
	// ClientID is the GitHub App OAuth client ID for the authorize
	// redirect. The secret lives only inside the GitHub client.
	ClientID string
	// WebBaseURL / APIBaseURL are origins without trailing slash.
	WebBaseURL string
	APIBaseURL string
	// ConsoleOrigin is the admin SPA origin; the exact
	// return_to=/console sign-in flow redirects here. It is private
	// configuration with no committed default: empty disables the
	// /console redirect (fail closed to the website dashboard).
	ConsoleOrigin string
	// CookieDomain scopes auth cookies when set (e.g. ".rexio.pro").
	CookieDomain string
	// SecureCookies sets the Secure attribute. True in production
	// and whenever the API base URL is https.
	SecureCookies bool
	// AllowedOrigins are the exact CORS origins (website origin,
	// plus localhost development origins outside production).
	AllowedOrigins []string
	// Billing may be nil/unconfigured; checkout then answers 503.
	Billing Billing
	// StarCheck verifies the user starred the Niuna repository for
	// the trial claim (githubapp.Client.HasStarred in main). Nil:
	// the claim route answers 503 not_configured.
	StarCheck func(ctx context.Context, githubUserID int64, login string) (bool, error)
	// AdminStore backs /api/v1/admin/* (step 9); nil answers 503.
	AdminStore AdminStore
	// SecretBox encrypts LLM API keys and TOTP secrets at rest
	// (AUTH_ENCRYPTION_KEY). Nil: model key writes and TOTP
	// enrollment/verification answer 503 not_configured.
	SecretBox *secretbox.Box
	Logger    *slog.Logger
	// Now is injectable for tests; nil means time.Now.
	Now func() time.Time
}

type handler struct {
	store          Store
	github         GitHub
	authConfigured bool
	clientID       string
	webBaseURL     string
	apiBaseURL     string
	consoleOrigin  string
	cookieDomain   string
	secureCookies  bool
	allowedOrigins map[string]bool
	billingClient  Billing
	starCheck      func(ctx context.Context, githubUserID int64, login string) (bool, error)
	starCacheMu    sync.Mutex
	starCache      map[int64]starCacheEntry
	adminStore     AdminStore
	secretBox      *secretbox.Box
	logger         *slog.Logger
	now            func() time.Time
}

// New returns the /api/v1 auth + dashboard handler with CORS applied.
// Mount it under /api/v1/ in the root server; /api/v1/meta stays
// with the server package.
func New(opts Options) http.Handler {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	consoleOrigin := strings.TrimSuffix(opts.ConsoleOrigin, "/")
	h := &handler{
		store:          opts.Store,
		github:         opts.GitHub,
		authConfigured: opts.AuthConfigured,
		clientID:       opts.ClientID,
		webBaseURL:     strings.TrimSuffix(opts.WebBaseURL, "/"),
		apiBaseURL:     strings.TrimSuffix(opts.APIBaseURL, "/"),
		consoleOrigin:  consoleOrigin,
		cookieDomain:   opts.CookieDomain,
		secureCookies:  opts.SecureCookies,
		allowedOrigins: make(map[string]bool, len(opts.AllowedOrigins)),
		billingClient:  opts.Billing,
		starCheck:      opts.StarCheck,
		starCache:      make(map[int64]starCacheEntry),
		adminStore:     opts.AdminStore,
		secretBox:      opts.SecretBox,
		logger:         logger,
		now:            now,
	}
	for _, origin := range opts.AllowedOrigins {
		h.allowedOrigins[origin] = true
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/auth/github/start", h.authStart)
	mux.HandleFunc("GET /api/v1/auth/github/callback", h.authCallback)
	mux.Handle("POST /api/v1/auth/logout", h.csrf(h.session(http.HandlerFunc(h.logout))))
	mux.Handle("GET /api/v1/me", h.session(http.HandlerFunc(h.me)))
	mux.Handle("GET /api/v1/dashboard/overview", h.session(http.HandlerFunc(h.overview)))
	mux.Handle("GET /api/v1/dashboard/repositories", h.session(http.HandlerFunc(h.repositories)))
	mux.Handle("PATCH /api/v1/dashboard/repositories/{id}", h.csrf(h.session(http.HandlerFunc(h.patchRepository))))
	mux.Handle("GET /api/v1/dashboard/billing", h.session(http.HandlerFunc(h.billing)))
	mux.Handle("GET /api/v1/dashboard/referral", h.session(http.HandlerFunc(h.referral)))
	mux.Handle("POST /api/v1/billing/checkout", h.csrf(h.session(http.HandlerFunc(h.billingCheckout))))
	mux.Handle("POST /api/v1/billing/trial/claim", h.csrf(h.session(http.HandlerFunc(h.claimTrial))))
	mux.Handle("POST /api/v1/billing/portal", h.csrf(h.session(http.HandlerFunc(h.billingPortal))))
	mux.Handle("GET /api/v1/dashboard/settings", h.session(http.HandlerFunc(h.settings)))
	h.registerAdminRoutes(mux)
	mux.HandleFunc("/api/v1/", h.fallback)

	return h.cors(mux)
}

var repositoryPathPattern = regexp.MustCompile(`^/api/v1/dashboard/repositories/[^/]+$`)

func (h *handler) fallback(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/v1/auth/github/start", "/api/v1/auth/github/callback",
		"/api/v1/auth/logout", "/api/v1/me",
		"/api/v1/dashboard/overview", "/api/v1/dashboard/repositories",
		"/api/v1/dashboard/billing", "/api/v1/dashboard/settings",
		"/api/v1/dashboard/referral",
		"/api/v1/billing/checkout", "/api/v1/billing/portal",
		"/api/v1/billing/trial/claim",
		"/api/v1/admin/me", "/api/v1/admin/totp/status",
		"/api/v1/admin/totp/enroll", "/api/v1/admin/totp/verify",
		"/api/v1/admin/overview", "/api/v1/admin/installations",
		"/api/v1/admin/users", "/api/v1/admin/billing",
		"/api/v1/admin/invites",
		"/api/v1/admin/models", "/api/v1/admin/models/reorder":
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed",
			"method not allowed for this route")
	default:
		if repositoryPathPattern.MatchString(r.URL.Path) ||
			adminPathPattern.MatchString(r.URL.Path) {
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed",
				"method not allowed for this route")
			return
		}
		writeError(w, http.StatusNotFound, "not_found", "route not found")
	}
}

// --- middleware ---

// cors allows credentialed requests from the website origin only.
// Disallowed origins get no CORS headers, so browsers block reads;
// the request itself still runs for non-browser clients, which is
// why session + CSRF checks below are the real boundary.
func (h *handler) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			w.Header().Add("Vary", "Origin")
		}
		allowed := origin != "" && h.allowedOrigins[origin]
		if allowed {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		if r.Method == http.MethodOptions &&
			r.Header.Get("Access-Control-Request-Method") != "" {
			if allowed {
				w.Header().Add("Vary", "Access-Control-Request-Headers")
				w.Header().Set("Access-Control-Allow-Methods",
					"GET, PATCH, POST, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers",
					"Content-Type, "+csrfHeader)
				w.Header().Set("Access-Control-Max-Age", "600")
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// csrf guards mutations: the custom header is required, and an
// Origin header, when present, must be allowlisted. Together with
// SameSite=Lax this blocks cross-site form/fetch forgery.
func (h *handler) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" && !h.allowedOrigins[origin] {
			writeError(w, http.StatusForbidden, "csrf_check_failed",
				"origin is not allowed")
			return
		}
		if r.Header.Get(csrfHeader) != csrfHeaderValue {
			writeError(w, http.StatusForbidden, "csrf_check_failed",
				"missing "+csrfHeader+" header")
			return
		}
		next.ServeHTTP(w, r)
	})
}

type contextKey string

const userContextKey contextKey = "dashboard_user"

// session requires a valid session cookie and puts the user in the
// request context. Expired, unknown, and blocked/deleted users all
// answer the same 401.
func (h *handler) session(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.store == nil {
			writeNotConfigured(w)
			return
		}
		cookie, err := r.Cookie(SessionCookieName)
		if err != nil || cookie.Value == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized",
				"sign in with GitHub to continue")
			return
		}
		user, err := h.store.UserBySessionHash(r.Context(), hashToken(cookie.Value))
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusUnauthorized, "unauthorized",
				"session expired; sign in with GitHub again")
			return
		}
		if err != nil {
			h.logger.Error("session lookup failed", "error", err)
			writeError(w, http.StatusInternalServerError, "internal",
				"internal server error")
			return
		}
		if user.Status != "active" {
			writeError(w, http.StatusUnauthorized, "unauthorized",
				"account is not active")
			return
		}
		ctx := context.WithValue(r.Context(), userContextKey, user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func userFrom(ctx context.Context) User {
	user, _ := ctx.Value(userContextKey).(User)
	return user
}

// --- shared responses ---

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]any{"code": code, "message": message},
	})
}

func writeNotConfigured(w http.ResponseWriter) {
	writeError(w, http.StatusServiceUnavailable, "not_configured",
		"dashboard sign-in is not configured on this server yet")
}

func (h *handler) writeInternal(w http.ResponseWriter, what string, err error) {
	h.logger.Error(what, "error", err)
	writeError(w, http.StatusInternalServerError, "internal",
		"internal server error")
}
