package dashboard

// Admin console API (roadmap step 9): /api/v1/admin/* for the
// niuna-admin SPA. Authorization is layered on the dashboard session:
// a valid session (401 otherwise), users.is_admin (403 otherwise),
// and — once the admin has TOTP enabled — a live TOTP elevation on
// the session (403 totp_required otherwise, so the SPA can prompt).
// The TOTP enrollment/verification and /admin/me routes are exempt
// from elevation so the admin can always enroll or elevate.
// Mutations keep the dashboard CSRF rule (X-Niuna-Request header +
// allowlisted Origin). Every mutation writes an audit_log row in the
// same transaction as the change (see admin_store.go).

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/review"
)

// ErrConflict is returned by the admin store when a state transition
// is not allowed from the row's current state (e.g. unblocking a
// suspended installation).
var ErrConflict = errors.New("conflicting state")

// AdminElevationLifetime is how long a TOTP verification elevates
// the session for admin API access.
const AdminElevationLifetime = 12 * time.Hour

// AdminSession is the admin view of a dashboard session.
type AdminSession struct {
	User          User
	IsAdmin       bool
	TOTPEnabled   bool
	ElevatedUntil *time.Time
	// TokenHash identifies the session row for elevation updates.
	TokenHash string
}

// Elevated reports whether the session elevation is live at now.
func (s AdminSession) Elevated(now time.Time) bool {
	return s.ElevatedUntil != nil && s.ElevatedUntil.After(now)
}

// --- wire types (exact JSON field names are the frontend contract) ---

type AdminInstallation struct {
	ID                   string `json:"id"`
	GitHubInstallationID int64  `json:"github_installation_id"`
	AccountLogin         string `json:"account_login"`
	AccountType          string `json:"account_type"`
	// Plan is the stored billing plan; EffectivePlan upgrades it
	// to paid while a star trial is active.
	Plan          string `json:"plan"`
	EffectivePlan string `json:"effective_plan"`
	Status        string `json:"status"`
	// Star trial state (null/false when never claimed).
	TrialClaimedAt *time.Time `json:"trial_claimed_at"`
	TrialEndsAt    *time.Time `json:"trial_ends_at"`
	TrialActive    bool       `json:"trial_active"`
	// Pro-grant state: max non-revoked grant end and whether it
	// is currently covering the installation.
	GrantEndsAt        *time.Time `json:"grant_ends_at"`
	GrantActive        bool       `json:"grant_active"`
	OwnerUserID        *string    `json:"owner_user_id"`
	ActiveRepositories int        `json:"active_repositories"`
	TotalRepositories  int        `json:"total_repositories"`
	ReviewsLast30Days  int        `json:"reviews_last_30_days"`
	CycleStartedAt     time.Time  `json:"cycle_started_at"`
	InstalledAt        time.Time  `json:"installed_at"`
	UninstalledAt      *time.Time `json:"uninstalled_at"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

type AdminRepository struct {
	ID           string `json:"id"`
	GitHubRepoID int64  `json:"github_repo_id"`
	FullName     string `json:"full_name"`
	IsPrivate    bool   `json:"is_private"`
	Active       bool   `json:"active"`
	Enabled      bool   `json:"enabled"`
	Language     string `json:"language"`
	Removed      bool   `json:"removed"`
}

type AdminInstallationDetail struct {
	Installation AdminInstallation `json:"installation"`
	Repositories []AdminRepository `json:"repositories"`
	Usage        AdminUsage        `json:"usage"`
	Subscription *Subscription     `json:"subscription"`
	// raw counts the handler folds into Usage.
	UsageCurrentCycle int `json:"-"`
	UsageLast30Days   int `json:"-"`
	UsageTotal        int `json:"-"`
}

type AdminUsage struct {
	Used       int       `json:"used"`
	Limit      int       `json:"limit"`
	CycleStart time.Time `json:"cycle_start"`
	CycleEnd   time.Time `json:"cycle_end"`
	ResetsAt   time.Time `json:"resets_at"`
	Last30Days int       `json:"last_30_days"`
	Total      int       `json:"total"`
}

type AdminUser struct {
	ID                 string     `json:"id"`
	GitHubUserID       int64      `json:"github_user_id"`
	Login              string     `json:"login"`
	DisplayName        *string    `json:"display_name"`
	AvatarURL          *string    `json:"avatar_url"`
	Email              *string    `json:"email"`
	IsAdmin            bool       `json:"is_admin"`
	Status             string     `json:"status"`
	InstallationsCount int        `json:"installations_count"`
	LastLoginAt        *time.Time `json:"last_login_at"`
	CreatedAt          time.Time  `json:"created_at"`
}

type AuditEntry struct {
	ID          string          `json:"id"`
	ActorUserID *string         `json:"actor_user_id"`
	Action      string          `json:"action"`
	TargetType  string          `json:"target_type"`
	TargetID    *string         `json:"target_id"`
	Metadata    json.RawMessage `json:"metadata"`
	CreatedAt   time.Time       `json:"created_at"`
}

type AdminRecentReview struct {
	Repository     string     `json:"repository"`
	AccountLogin   string     `json:"account_login"`
	PRNumber       int        `json:"pr_number"`
	Status         string     `json:"status"`
	LastReviewedAt *time.Time `json:"last_reviewed_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type ReviewsDay struct {
	Date  string `json:"date"` // UTC calendar date, YYYY-MM-DD
	Count int    `json:"count"`
}

// AdminOverview is the GET /api/v1/admin/overview payload. Review
// counts are completed usage_events (counted reviews/commands);
// "today" and the 14-day series use UTC calendar days; plan mix
// counts installations that are not uninstalled.
type AdminOverview struct {
	Installations struct {
		Total       int `json:"total"`
		Active      int `json:"active"`
		Blocked     int `json:"blocked"`
		Suspended   int `json:"suspended"`
		Uninstalled int `json:"uninstalled"`
	} `json:"installations"`
	ActiveRepositories int `json:"active_repositories"`
	Users              struct {
		Total   int `json:"total"`
		Active  int `json:"active"`
		Blocked int `json:"blocked"`
	} `json:"users"`
	Reviews struct {
		Today      int `json:"today"`
		Last30Days int `json:"last_30_days"`
	} `json:"reviews"`
	// Plans is the effective-plan mix (active star trials and
	// Pro grants count as paid); ActiveTrials and ActiveGrants
	// break those shares out. ActiveGrants counts installations
	// currently covered by a grant (grant_ends_at > now).
	Plans struct {
		Free int `json:"free"`
		Paid int `json:"paid"`
	} `json:"plans"`
	ActiveTrials   int                 `json:"active_trials"`
	ActiveGrants   int                 `json:"active_grants"`
	ReviewsSeries  []ReviewsDay        `json:"reviews_series"`
	RecentActivity []AuditEntry        `json:"recent_activity"`
	RecentReviews  []AdminRecentReview `json:"recent_reviews"`
	Health         struct {
		Database string `json:"database"` // "ok" when the overview queries answered
		Jobs     struct {
			Queued  int `json:"queued"`
			Running int `json:"running"`
			Failed  int `json:"failed"`
			Dead    int `json:"dead"`
		} `json:"jobs"`
	} `json:"health"`
	GeneratedAt time.Time `json:"generated_at"`
}

// AdminBilling is the GET /api/v1/admin/billing payload. Amounts are
// USD cents. The flat Pro price is $9/installation/month; Polar's
// fee estimate is 5% + 50¢ per paid order. billing_events stores no
// amount (metadata only), so order amounts are the $9 list price.
// Fee/payout estimates cover paid/refunded orders in the last 30
// days; MRR is paid+active installations × $9.
type AdminBilling struct {
	Currency      string `json:"currency"`
	Subscriptions struct {
		Total    int            `json:"total"`
		ByStatus map[string]int `json:"by_status"`
		ByPlan   map[string]int `json:"by_plan"`
	} `json:"subscriptions"`
	InstallationsByPlan     map[string]int `json:"installations_by_plan"`
	PaidActiveInstallations int            `json:"paid_active_installations"`
	MRRCents                int            `json:"mrr_cents"`
	RecentOrders            []AdminOrder   `json:"recent_orders"`
	Last30Days              struct {
		PaidOrders            int `json:"paid_orders"`
		RefundedOrders        int `json:"refunded_orders"`
		GrossCents            int `json:"gross_cents"`
		PolarFeeEstimateCents int `json:"polar_fee_estimate_cents"`
		PayoutEstimateCents   int `json:"payout_estimate_cents"`
	} `json:"last_30_days"`
	GeneratedAt time.Time `json:"generated_at"`
}

type AdminOrder struct {
	ID             string    `json:"id"`
	InstallationID *string   `json:"installation_id"`
	AccountLogin   *string   `json:"account_login"`
	EventType      string    `json:"event_type"`
	Status         string    `json:"status"` // created | paid | refunded
	AmountCents    int       `json:"amount_cents"`
	CreatedAt      time.Time `json:"created_at"`
}

// ProPriceCents is the flat paid-plan price (REQUIREMENT.md: $9/mo).
const ProPriceCents = 900

// PolarFeeCents estimates Polar's fee for one paid order: 5% + 50¢.
func PolarFeeCents(amountCents int) int {
	return amountCents*5/100 + 50
}

// AdminListFilter is a validated list query.
type AdminListFilter struct {
	Query    string
	Plan     string
	Status   string
	Page     int
	PageSize int
}

// AdminStore is the admin persistence boundary. Mutations take the
// actor's user ID and write their audit_log row in the same
// transaction. Implemented by AdminDBStore; faked in handler tests.
type AdminStore interface {
	AdminSessionByHash(ctx context.Context, tokenHash string) (AdminSession, error)
	Overview(ctx context.Context, now time.Time) (AdminOverview, error)
	ListInstallations(ctx context.Context, f AdminListFilter) ([]AdminInstallation, int, error)
	InstallationDetail(ctx context.Context, id string, now time.Time) (AdminInstallationDetail, error)
	SetInstallationBlocked(ctx context.Context, actorID, id string, blocked bool) (AdminInstallation, error)
	ListUsers(ctx context.Context, f AdminListFilter) ([]AdminUser, int, error)
	SetUserBlocked(ctx context.Context, actorID, id string, blocked bool) (AdminUser, error)
	BillingSummary(ctx context.Context, now time.Time) (AdminBilling, error)
	// Pro grants + creator invites (grants.go / grants_store.go).
	// GiftInstallation stacks days onto grant_ends_at;
	// RevokeInstallationGift revokes active admin gifts only.
	GiftInstallation(ctx context.Context, actorID, id string, days int, reason string, now time.Time) (AdminInstallation, ProGrant, error)
	RevokeInstallationGift(ctx context.Context, actorID, id, reason string, now time.Time) (AdminInstallation, int, error)
	ListInvites(ctx context.Context, now time.Time) ([]CreatorInvite, error)
	// CreateInvite stores only the code hash; ErrConflict on a
	// hash collision so the handler can regenerate.
	CreateInvite(ctx context.Context, actorID, label, codeHash string, expiresAt, now time.Time) (CreatorInvite, error)
	RevokeInvite(ctx context.Context, actorID, id string, now time.Time) (CreatorInvite, error)
	// LLM models (admin_models.go).
	ListModels(ctx context.Context) ([]AdminModel, error)
	CreateModel(ctx context.Context, actorID string, in ModelInput) (AdminModel, error)
	UpdateModel(ctx context.Context, actorID, id string, patch ModelPatch) (AdminModel, error)
	DeleteModel(ctx context.Context, actorID, id string) error
	ReorderModels(ctx context.Context, actorID, tier string, ids []string) ([]AdminModel, error)
	// TOTP (admin_totp.go).
	LoadTOTP(ctx context.Context, userID string) (TOTPState, error)
	SetPendingTOTP(ctx context.Context, actorID string, secretEncrypted []byte) error
	RecordTOTPFailure(ctx context.Context, userID string, now time.Time) (attempts int, lockedUntil *time.Time, err error)
	ApplyTOTPSuccess(ctx context.Context, in TOTPSuccess) error
	RecoveryCodesRemaining(ctx context.Context, userID string) (int, error)
}

const adminContextKey contextKey = "admin_session"

func adminFrom(ctx context.Context) AdminSession {
	s, _ := ctx.Value(adminContextKey).(AdminSession)
	return s
}

// admin guards an admin route. It runs inside h.session, so the
// caller is already a signed-in active user. requireElevation adds
// the TOTP elevation check (skipped until TOTP is enabled, so the
// admin can bootstrap enrollment).
func (h *handler) admin(requireElevation bool, next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.adminStore == nil {
			writeNotConfigured(w)
			return
		}
		cookie, err := r.Cookie(SessionCookieName)
		if err != nil || cookie.Value == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized",
				"sign in with GitHub to continue")
			return
		}
		session, err := h.adminStore.AdminSessionByHash(r.Context(), hashToken(cookie.Value))
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusUnauthorized, "unauthorized",
				"session expired; sign in with GitHub again")
			return
		}
		if err != nil {
			h.writeInternal(w, "load admin session", err)
			return
		}
		if !session.IsAdmin {
			writeError(w, http.StatusForbidden, "forbidden",
				"admin access required")
			return
		}
		if requireElevation && session.TOTPEnabled && !session.Elevated(h.now()) {
			writeError(w, http.StatusForbidden, "totp_required",
				"verify your authenticator code to continue")
			return
		}
		ctx := context.WithValue(r.Context(), adminContextKey, session)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// registerAdminRoutes mounts /api/v1/admin/* on the dashboard mux.
func (h *handler) registerAdminRoutes(mux *http.ServeMux) {
	guarded := func(next http.HandlerFunc) http.Handler {
		return h.session(h.admin(true, next))
	}
	guardedCSRF := func(next http.HandlerFunc) http.Handler {
		return h.csrf(h.session(h.admin(true, next)))
	}
	// Elevation-exempt: identity + TOTP enrollment/verification.
	open := func(next http.HandlerFunc) http.Handler {
		return h.session(h.admin(false, next))
	}
	openCSRF := func(next http.HandlerFunc) http.Handler {
		return h.csrf(h.session(h.admin(false, next)))
	}

	mux.Handle("GET /api/v1/admin/me", open(h.adminMe))
	mux.Handle("GET /api/v1/admin/totp/status", open(h.totpStatus))
	mux.Handle("POST /api/v1/admin/totp/enroll", openCSRF(h.totpEnroll))
	mux.Handle("POST /api/v1/admin/totp/verify", openCSRF(h.totpVerify))

	mux.Handle("GET /api/v1/admin/overview", guarded(h.adminOverview))
	mux.Handle("GET /api/v1/admin/installations", guarded(h.adminInstallations))
	mux.Handle("GET /api/v1/admin/installations/{id}", guarded(h.adminInstallationDetail))
	mux.Handle("POST /api/v1/admin/installations/{id}/block", guardedCSRF(h.adminBlockInstallation(true)))
	mux.Handle("POST /api/v1/admin/installations/{id}/unblock", guardedCSRF(h.adminBlockInstallation(false)))
	mux.Handle("POST /api/v1/admin/installations/{id}/gift", guardedCSRF(h.adminGiftInstallation))
	mux.Handle("POST /api/v1/admin/installations/{id}/gift/revoke", guardedCSRF(h.adminRevokeGift))
	mux.Handle("GET /api/v1/admin/invites", guarded(h.adminListInvites))
	mux.Handle("POST /api/v1/admin/invites", guardedCSRF(h.adminCreateInvite))
	mux.Handle("POST /api/v1/admin/invites/{id}/revoke", guardedCSRF(h.adminRevokeInvite))
	mux.Handle("GET /api/v1/admin/users", guarded(h.adminUsers))
	mux.Handle("POST /api/v1/admin/users/{id}/block", guardedCSRF(h.adminBlockUser(true)))
	mux.Handle("POST /api/v1/admin/users/{id}/unblock", guardedCSRF(h.adminBlockUser(false)))
	mux.Handle("GET /api/v1/admin/billing", guarded(h.adminBilling))

	// Model routes answer under both /models and /llm-models.
	for _, base := range []string{"/api/v1/admin/models", "/api/v1/admin/llm-models"} {
		mux.Handle("GET "+base, guarded(h.adminListModels))
		mux.Handle("POST "+base, guardedCSRF(h.adminCreateModel))
		mux.Handle("POST "+base+"/reorder", guardedCSRF(h.adminReorderModels))
		mux.Handle("PATCH "+base+"/{id}", guardedCSRF(h.adminUpdateModel))
		mux.Handle("DELETE "+base+"/{id}", guardedCSRF(h.adminDeleteModel))
	}
}

var adminPathPattern = regexp.MustCompile(
	`^/api/v1/admin/(installations|users|models|llm-models|invites)/[^/]+(/block|/unblock|/gift|/gift/revoke|/revoke)?$`)

func (h *handler) adminMe(w http.ResponseWriter, r *http.Request) {
	session := adminFrom(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"user":           session.User,
		"is_admin":       true,
		"totp_enabled":   session.TOTPEnabled,
		"elevated":       session.Elevated(h.now()),
		"elevated_until": session.ElevatedUntil,
	})
}

func (h *handler) adminOverview(w http.ResponseWriter, r *http.Request) {
	overview, err := h.adminStore.Overview(r.Context(), h.now().UTC())
	if err != nil {
		h.writeInternal(w, "admin overview", err)
		return
	}
	writeJSON(w, http.StatusOK, overview)
}

// parseListFilter validates ?q&plan&status&page&page_size against
// the allowed enum values for the list being served.
func parseListFilter(r *http.Request, plans, statuses []string) (AdminListFilter, string) {
	q := r.URL.Query()
	f := AdminListFilter{
		// q is canonical; search is accepted as an alias.
		Query:    strings.TrimSpace(q.Get("q")),
		Plan:     q.Get("plan"),
		Status:   q.Get("status"),
		Page:     1,
		PageSize: 25,
	}
	if f.Query == "" {
		f.Query = strings.TrimSpace(q.Get("search"))
	}
	if len(f.Query) > 100 {
		return f, "q must be at most 100 characters"
	}
	if f.Plan != "" && !contains(plans, f.Plan) {
		return f, "plan filter is not a known plan"
	}
	if f.Status != "" && !contains(statuses, f.Status) {
		return f, "status filter is not a known status"
	}
	if raw := q.Get("page"); raw != "" {
		page, err := strconv.Atoi(raw)
		if err != nil || page < 1 || page > 100000 {
			return f, "page must be a positive integer"
		}
		f.Page = page
	}
	if raw := q.Get("page_size"); raw != "" {
		size, err := strconv.Atoi(raw)
		if err != nil || size < 1 || size > 100 {
			return f, "page_size must be between 1 and 100"
		}
		f.PageSize = size
	}
	return f, ""
}

func contains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

func writeList[T any](w http.ResponseWriter, items []T, total int, f AdminListFilter) {
	if items == nil {
		items = []T{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":     items,
		"total":     total,
		"page":      f.Page,
		"page_size": f.PageSize,
	})
}

var uuidPattern = regexp.MustCompile(
	`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// pathUUID returns the {id} path value, or writes 404 for a
// malformed ID (never a database cast error / 500).
func pathUUID(w http.ResponseWriter, r *http.Request, code, message string) (string, bool) {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		writeError(w, http.StatusNotFound, code, message)
		return "", false
	}
	return id, true
}

func (h *handler) adminInstallations(w http.ResponseWriter, r *http.Request) {
	f, message := parseListFilter(r,
		[]string{"free", "paid"},
		[]string{"active", "suspended", "blocked", "uninstalled"})
	if message != "" {
		writeError(w, http.StatusBadRequest, "validation_failed", message)
		return
	}
	items, total, err := h.adminStore.ListInstallations(r.Context(), f)
	if err != nil {
		h.writeInternal(w, "list admin installations", err)
		return
	}
	writeList(w, items, total, f)
}

func (h *handler) adminInstallationDetail(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "installation_not_found", "installation not found")
	if !ok {
		return
	}
	now := h.now().UTC()
	// The store counts current-cycle usage from the installation's
	// cycle anchor with the same anchored window limit enforcement
	// uses (review.CycleWindow); the handler shapes the usage block.
	detail, err := h.adminStore.InstallationDetail(r.Context(), id, now)
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, "installation_not_found",
			"installation not found")
		return
	}
	if err != nil {
		h.writeInternal(w, "admin installation detail", err)
		return
	}
	start, end, effective, _ := review.UsageWindow(
		detail.Installation.Plan, detail.Installation.TrialClaimedAt,
		detail.Installation.TrialEndsAt, detail.Installation.GrantEndsAt,
		detail.Installation.CycleStartedAt, now)
	detail.Usage = AdminUsage{
		Used:       detail.UsageCurrentCycle,
		Limit:      review.ReviewLimit(effective),
		CycleStart: start,
		CycleEnd:   end,
		ResetsAt:   end,
		Last30Days: detail.UsageLast30Days,
		Total:      detail.UsageTotal,
	}
	if detail.Repositories == nil {
		detail.Repositories = []AdminRepository{}
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *handler) adminBlockInstallation(blocked bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathUUID(w, r, "installation_not_found", "installation not found")
		if !ok {
			return
		}
		actor := adminFrom(r.Context()).User
		installation, err := h.adminStore.SetInstallationBlocked(
			r.Context(), actor.ID, id, blocked)
		switch {
		case errors.Is(err, ErrNotFound):
			writeError(w, http.StatusNotFound, "installation_not_found",
				"installation not found")
		case errors.Is(err, ErrConflict):
			writeError(w, http.StatusConflict, "invalid_state",
				"installation cannot change to that state from its current status")
		case err != nil:
			h.writeInternal(w, "block/unblock installation", err)
		default:
			writeJSON(w, http.StatusOK, map[string]any{
				"installation": installation,
			})
		}
	}
}

func (h *handler) adminUsers(w http.ResponseWriter, r *http.Request) {
	f, message := parseListFilter(r, nil,
		[]string{"active", "blocked", "deleted"})
	if message != "" {
		writeError(w, http.StatusBadRequest, "validation_failed", message)
		return
	}
	items, total, err := h.adminStore.ListUsers(r.Context(), f)
	if err != nil {
		h.writeInternal(w, "list admin users", err)
		return
	}
	writeList(w, items, total, f)
}

func (h *handler) adminBlockUser(blocked bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathUUID(w, r, "user_not_found", "user not found")
		if !ok {
			return
		}
		actor := adminFrom(r.Context()).User
		if blocked && id == actor.ID {
			writeError(w, http.StatusConflict, "cannot_block_self",
				"you cannot block your own account")
			return
		}
		user, err := h.adminStore.SetUserBlocked(r.Context(), actor.ID, id, blocked)
		switch {
		case errors.Is(err, ErrNotFound):
			writeError(w, http.StatusNotFound, "user_not_found", "user not found")
		case errors.Is(err, ErrConflict):
			writeError(w, http.StatusConflict, "invalid_state",
				"user cannot change to that state from its current status")
		case err != nil:
			h.writeInternal(w, "block/unblock user", err)
		default:
			writeJSON(w, http.StatusOK, map[string]any{"user": user})
		}
	}
}

func (h *handler) adminBilling(w http.ResponseWriter, r *http.Request) {
	billing, err := h.adminStore.BillingSummary(r.Context(), h.now().UTC())
	if err != nil {
		h.writeInternal(w, "admin billing summary", err)
		return
	}
	writeJSON(w, http.StatusOK, billing)
}

// decodeAdminBody decodes a JSON mutation body with unknown fields
// rejected, matching the dashboard patch pattern.
func decodeAdminBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body",
			"request body must be a JSON object with known fields")
		return false
	}
	return true
}
