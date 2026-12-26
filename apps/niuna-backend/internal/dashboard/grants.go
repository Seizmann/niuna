package dashboard

// Referral, admin-gift, and creator-invite API (owner decisions
// 2026-12-26). The entitlement ledger itself lives in
// internal/grants; this file is the wire layer:
//
//   - GET  /api/v1/dashboard/referral — the signed-in user's code,
//     link, and progress toward referral rewards.
//   - POST /api/v1/admin/installations/{id}/gift — stack Pro days
//     onto an installation (admin + TOTP elevation + CSRF, audit
//     logged in the store transaction).
//   - POST /api/v1/admin/installations/{id}/gift/revoke — revoke
//     active admin gifts; other grant sources keep running.
//   - GET/POST /api/v1/admin/invites, POST .../invites/{id}/revoke
//     — single-use creator invites. The code is returned exactly
//     once at creation; only its SHA-256 hash is stored.
//
// Attribution arrives through sign-in: auth start accepts ?ref=CODE
// and ?invite=CODE into short-lived cookies (auth.go), and the
// callback records them before the session is created.

import (
	"crypto/rand"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/grants"
)

// ReferralSummary is the GET /api/v1/dashboard/referral payload.
type ReferralSummary struct {
	Code                string          `json:"code"`
	Link                string          `json:"link"`
	ReferredCount       int             `json:"referred_count"`
	MilestonesReached   int             `json:"milestones_reached"`
	RewardDaysThisMonth int             `json:"reward_days_this_month"`
	CapDays             int             `json:"cap_days"`
	Referrals           []ReferralEntry `json:"referrals"`
}

// ReferralEntry is one referred user in the summary list.
type ReferralEntry struct {
	Login            string `json:"login"`
	ReviewsCompleted int    `json:"reviews_completed"`
	MilestoneReached bool   `json:"milestone_reached"`
}

// ProGrant is one pro_grants row on the wire (admin gift response).
type ProGrant struct {
	ID             string     `json:"id"`
	InstallationID string     `json:"installation_id"`
	Source         string     `json:"source"`
	StartsAt       time.Time  `json:"starts_at"`
	EndsAt         time.Time  `json:"ends_at"`
	RevokedAt      *time.Time `json:"revoked_at"`
	Reason         *string    `json:"reason"`
	CreatedBy      *string    `json:"created_by"`
	CreatedAt      time.Time  `json:"created_at"`
}

func proGrantFrom(g grants.Grant) ProGrant {
	return ProGrant{
		ID: g.ID, InstallationID: g.InstallationID, Source: g.Source,
		StartsAt: g.StartsAt, EndsAt: g.EndsAt, RevokedAt: g.RevokedAt,
		Reason: g.Reason, CreatedBy: g.CreatedBy, CreatedAt: g.CreatedAt,
	}
}

// CreatorInvite is one creator_invites row on the wire. The code
// itself never appears here (hash-only storage); Status is derived
// at read time.
type CreatorInvite struct {
	ID                     string     `json:"id"`
	Label                  string     `json:"label"`
	Status                 string     `json:"status"` // active | redeemed | revoked | expired
	ExpiresAt              time.Time  `json:"expires_at"`
	RedeemedByUserID       *string    `json:"redeemed_by_user_id"`
	RedeemedByLogin        *string    `json:"redeemed_by_login"`
	RedeemedInstallationID *string    `json:"redeemed_installation_id"`
	RedeemedAt             *time.Time `json:"redeemed_at"`
	RevokedAt              *time.Time `json:"revoked_at"`
	CreatedBy              *string    `json:"created_by"`
	CreatedAt              time.Time  `json:"created_at"`
}

// statusAt derives the invite status at now.
func (inv *CreatorInvite) statusAt(now time.Time) {
	switch {
	case inv.RedeemedAt != nil:
		inv.Status = "redeemed"
	case inv.RevokedAt != nil:
		inv.Status = "revoked"
	case !inv.ExpiresAt.After(now):
		inv.Status = "expired"
	default:
		inv.Status = "active"
	}
}

// Public link bases (frontend routes built in parallel).
const (
	referralLinkBase = "https://niuna.rexio.pro/r/"
	inviteLinkBase   = "https://niuna.rexio.pro/invite/"
)

// Code alphabets exclude look-alike characters (0/O, 1/I/L) because
// codes travel through links people retype. Referral codes are 8
// chars (users.referral_code check); invite codes are longer since
// they are bearer credentials for 30 Pro days.
const codeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

var (
	referralCodePattern = regexp.MustCompile(`^[A-Z0-9]{8}$`)
	inviteCodePattern   = regexp.MustCompile(`^[A-Z0-9]{8,64}$`)
)

// generateCode returns a random code of length n from codeAlphabet.
func generateCode(n int) (string, error) {
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	var b strings.Builder
	b.Grow(n)
	for _, c := range raw {
		b.WriteByte(codeAlphabet[int(c)%len(codeAlphabet)])
	}
	return b.String(), nil
}

// normalizeReferralCode upper-cases and validates a presented
// referral code; "" means invalid (callers treat it as absent).
func normalizeReferralCode(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if !referralCodePattern.MatchString(code) {
		return ""
	}
	return code
}

// normalizeInviteCode upper-cases and validates a presented invite
// code; "" means invalid.
func normalizeInviteCode(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if !inviteCodePattern.MatchString(code) {
		return ""
	}
	return code
}

// referral handles GET /api/v1/dashboard/referral.
func (h *handler) referral(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r.Context())
	summary, err := h.store.ReferralSummary(r.Context(), user.ID, h.now().UTC())
	if err != nil {
		h.writeInternal(w, "referral summary", err)
		return
	}
	if summary.Referrals == nil {
		summary.Referrals = []ReferralEntry{}
	}
	writeJSON(w, http.StatusOK, summary)
}

// --- admin gifts ---

type giftRequest struct {
	Days   int    `json:"days"`
	Reason string `json:"reason"`
}

type giftRevokeRequest struct {
	Reason string `json:"reason"`
}

// validReason trims and bounds an admin reason (required, so the
// audit trail always says why Pro was granted or revoked).
func validReason(reason string) (string, bool) {
	reason = strings.TrimSpace(reason)
	return reason, reason != "" && len([]rune(reason)) <= 500
}

func (h *handler) adminGiftInstallation(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "installation_not_found", "installation not found")
	if !ok {
		return
	}
	var req giftRequest
	if !decodeAdminBody(w, r, &req) {
		return
	}
	reason, valid := validReason(req.Reason)
	if req.Days < 1 || req.Days > 3650 || !valid {
		writeError(w, http.StatusBadRequest, "validation_failed",
			"days must be between 1 and 3650 and reason is required (max 500 characters)")
		return
	}
	actor := adminFrom(r.Context()).User
	installation, grant, err := h.adminStore.GiftInstallation(
		r.Context(), actor.ID, id, req.Days, reason, h.now().UTC())
	switch {
	case err == ErrNotFound:
		writeError(w, http.StatusNotFound, "installation_not_found",
			"installation not found")
	case err == ErrConflict:
		writeError(w, http.StatusConflict, "invalid_state",
			"cannot gift Pro to an uninstalled installation")
	case err != nil:
		h.writeInternal(w, "gift installation", err)
	default:
		writeJSON(w, http.StatusOK, map[string]any{
			"installation": installation,
			"grant":        grant,
		})
	}
}

func (h *handler) adminRevokeGift(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "installation_not_found", "installation not found")
	if !ok {
		return
	}
	var req giftRevokeRequest
	if !decodeAdminBody(w, r, &req) {
		return
	}
	reason, valid := validReason(req.Reason)
	if !valid {
		writeError(w, http.StatusBadRequest, "validation_failed",
			"reason is required (max 500 characters)")
		return
	}
	actor := adminFrom(r.Context()).User
	installation, revoked, err := h.adminStore.RevokeInstallationGift(
		r.Context(), actor.ID, id, reason, h.now().UTC())
	switch {
	case err == ErrNotFound:
		writeError(w, http.StatusNotFound, "installation_not_found",
			"installation not found")
	case err != nil:
		h.writeInternal(w, "revoke installation gift", err)
	default:
		writeJSON(w, http.StatusOK, map[string]any{
			"installation":  installation,
			"revoked_count": revoked,
		})
	}
}

// --- admin creator invites ---

type inviteCreateRequest struct {
	Label         string `json:"label"`
	ExpiresInDays *int   `json:"expires_in_days"`
}

func (h *handler) adminListInvites(w http.ResponseWriter, r *http.Request) {
	invites, err := h.adminStore.ListInvites(r.Context(), h.now().UTC())
	if err != nil {
		h.writeInternal(w, "list creator invites", err)
		return
	}
	if invites == nil {
		invites = []CreatorInvite{}
	}
	// "invites" is the admin SPA's key; "items"/"total" mirror
	// the other admin list envelopes.
	writeJSON(w, http.StatusOK, map[string]any{
		"invites": invites,
		"items":   invites,
		"total":   len(invites),
	})
}

// adminCreateInvite mints one invite. The plaintext code is in
// this response only — the store keeps its SHA-256 hash — so the
// admin must copy the link now.
func (h *handler) adminCreateInvite(w http.ResponseWriter, r *http.Request) {
	var req inviteCreateRequest
	if !decodeAdminBody(w, r, &req) {
		return
	}
	label := strings.TrimSpace(req.Label)
	expiresInDays := 14
	if req.ExpiresInDays != nil {
		expiresInDays = *req.ExpiresInDays
	}
	if label == "" || len([]rune(label)) > 100 ||
		expiresInDays < 1 || expiresInDays > 365 {
		writeError(w, http.StatusBadRequest, "validation_failed",
			"label is required (max 100 characters) and expires_in_days must be between 1 and 365")
		return
	}
	actor := adminFrom(r.Context()).User
	now := h.now().UTC()
	expiresAt := now.Add(time.Duration(expiresInDays) * 24 * time.Hour)
	// Hash collisions are practically impossible; retry with a
	// fresh code anyway so creation never 500s on one.
	for attempt := 0; attempt < 3; attempt++ {
		code, err := generateCode(16)
		if err != nil {
			h.writeInternal(w, "generate invite code", err)
			return
		}
		invite, err := h.adminStore.CreateInvite(
			r.Context(), actor.ID, label, hashToken(code), expiresAt, now)
		if err == ErrConflict {
			continue
		}
		if err != nil {
			h.writeInternal(w, "create creator invite", err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"id":         invite.ID,
			"label":      invite.Label,
			"code":       code,
			"link":       inviteLinkBase + code,
			"expires_at": invite.ExpiresAt,
		})
		return
	}
	h.writeInternal(w, "create creator invite", ErrConflict)
}

func (h *handler) adminRevokeInvite(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "invite_not_found", "invite not found")
	if !ok {
		return
	}
	actor := adminFrom(r.Context()).User
	invite, err := h.adminStore.RevokeInvite(
		r.Context(), actor.ID, id, h.now().UTC())
	switch {
	case err == ErrNotFound:
		writeError(w, http.StatusNotFound, "invite_not_found",
			"invite not found")
	case err == ErrConflict:
		writeError(w, http.StatusConflict, "invalid_state",
			"a redeemed invite cannot be revoked")
	case err != nil:
		h.writeInternal(w, "revoke creator invite", err)
	default:
		writeJSON(w, http.StatusOK, map[string]any{"invite": invite})
	}
}
