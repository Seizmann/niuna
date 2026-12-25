package dashboard

import (
	"context"
	"net/http"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/plan"
)

// Star trial (owner decision 2026-12-25): starring the public Niuna
// repository grants one free installation 7 days of Pro, no card,
// once per installation ever. Unstarring afterwards does not revoke
// it. The stored billing plan stays "free"; the effective plan
// (internal/plan) is "paid" until trial_ends_at.
const (
	// TrialRepoFullName is the repository that must be starred.
	TrialRepoFullName = "Seizmann/niuna"
	// TrialRepoURL is where the user goes to star it.
	TrialRepoURL = "https://github.com/Seizmann/niuna"
	// starCacheTTL caches star verification (positive and negative)
	// per GitHub user, so claim retries cannot hammer the
	// stargazers pagination. A user who stars right after a failed
	// claim may need to wait out the TTL before retrying.
	starCacheTTL = 60 * time.Second
)

type starCacheEntry struct {
	starred   bool
	expiresAt time.Time
}

// writeTrialError answers claim failures in the flat shape the
// billing UI consumes: {"error": "<code>", "message": "..."} plus
// repo_url for star_required.
func writeTrialError(w http.ResponseWriter, status int, code, message string) {
	body := map[string]any{"error": code, "message": message}
	if code == "star_required" {
		body["repo_url"] = TrialRepoURL
	}
	writeJSON(w, status, body)
}

// claimTrial handles POST /api/v1/billing/trial/claim. The
// installation resolves exactly like checkout (installation_id query
// parameter, ownership-scoped; default the user's first).
func (h *handler) claimTrial(w http.ResponseWriter, r *http.Request) {
	if h.starCheck == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured",
			"star trial verification is not configured on this server yet")
		return
	}
	installation, _, ok := h.resolveInstallation(w, r)
	if !ok {
		return
	}
	if installation == nil {
		writeError(w, http.StatusNotFound, "installation_not_found",
			"install RexiO Niuna on GitHub first")
		return
	}
	// Stored plan decides eligibility, never the effective plan.
	if installation.Plan == "paid" {
		writeTrialError(w, http.StatusConflict, "already_paid",
			"Pro is already active on this installation")
		return
	}
	if installation.TrialClaimedAt != nil {
		writeTrialError(w, http.StatusConflict, "trial_already_claimed",
			"the star trial was already claimed for this installation")
		return
	}
	user := userFrom(r.Context())
	starred, err := h.hasStarred(r.Context(), user.GitHubUserID, user.Login)
	if err != nil {
		// GitHub-side verification failures (rate limit, API
		// outage, incomplete scan) are expected, retryable
		// outcomes — never a bare internal error.
		h.logger.Error("verify repository star", "error", err)
		writeTrialError(w, http.StatusServiceUnavailable,
			"star_verification_failed",
			"could not verify your star on GitHub right now; please retry in a minute")
		return
	}
	if !starred {
		writeTrialError(w, http.StatusForbidden, "star_required",
			"star "+TrialRepoFullName+" on GitHub, then claim your 7 days of Pro")
		return
	}
	claimedAt, endsAt, claimed, err := h.store.ClaimTrial(r.Context(), installation.ID)
	if err != nil {
		h.writeInternal(w, "claim star trial", err)
		return
	}
	if !claimed {
		// Lost a race: a concurrent claim (or a purchase) landed
		// between the checks above and the atomic update.
		writeTrialError(w, http.StatusConflict, "trial_already_claimed",
			"the star trial was already claimed for this installation")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"trial": map[string]any{
			"claimed_at": claimedAt,
			"ends_at":    endsAt,
			"active":     true,
			"days_left":  plan.DaysLeft(&endsAt, h.now()),
		},
	})
}

// hasStarred checks the 60s in-memory cache (keyed by GitHub user
// ID, positive and negative results) before calling the injected
// stargazer verification.
func (h *handler) hasStarred(ctx context.Context,
	githubUserID int64, login string) (bool, error) {
	now := h.now()
	h.starCacheMu.Lock()
	if entry, ok := h.starCache[githubUserID]; ok && now.Before(entry.expiresAt) {
		h.starCacheMu.Unlock()
		return entry.starred, nil
	}
	h.starCacheMu.Unlock()

	starred, err := h.starCheck(ctx, githubUserID, login)
	if err != nil {
		return false, err
	}
	h.starCacheMu.Lock()
	if h.starCache == nil {
		h.starCache = make(map[int64]starCacheEntry)
	}
	h.starCache[githubUserID] = starCacheEntry{
		starred:   starred,
		expiresAt: now.Add(starCacheTTL),
	}
	h.starCacheMu.Unlock()
	return starred, nil
}
