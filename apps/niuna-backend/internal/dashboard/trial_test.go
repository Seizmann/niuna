package dashboard

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"
)

// trialHandler builds a handler with an injected star check. The
// fake store's first installation (inst-1) is free and unclaimed;
// inst-2 is stored paid.
func trialHandler(store *fakeStore, starred bool, calls *int) http.Handler {
	return New(Options{
		Store:          store,
		AuthConfigured: true,
		WebBaseURL:     "https://niuna.rexio.pro",
		APIBaseURL:     "https://niuna-api.rexio.pro",
		AllowedOrigins: []string{"https://niuna.rexio.pro"},
		StarCheck: func(_ context.Context, githubUserID int64, _ string) (bool, error) {
			if calls != nil {
				*calls++
			}
			if githubUserID != 1001 {
				return false, nil
			}
			return starred, nil
		},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now: func() time.Time {
			return time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)
		},
	})
}

func claimRequest(t *testing.T, h http.Handler, path string) (int, map[string]any) {
	t.Helper()
	rec := request(t, h, http.MethodPost, path, "", csrfAuthed)
	return rec.Code, decode(t, rec)
}

func TestClaimTrialNotStarred(t *testing.T) {
	h := trialHandler(newFakeStore(), false, nil)
	code, body := claimRequest(t, h, "/api/v1/billing/trial/claim")
	if code != http.StatusForbidden || body["error"] != "star_required" ||
		body["repo_url"] != "https://github.com/Seizmann/niuna" {
		t.Fatalf("not starred: %d %v", code, body)
	}
}

func TestClaimTrialSuccessThenAlreadyClaimed(t *testing.T) {
	store := newFakeStore()
	h := trialHandler(store, true, nil)
	code, body := claimRequest(t, h, "/api/v1/billing/trial/claim")
	trial, _ := body["trial"].(map[string]any)
	if code != http.StatusOK || trial["active"] != true ||
		trial["days_left"] != float64(7) ||
		trial["claimed_at"] != "2026-12-25T08:00:00Z" ||
		trial["ends_at"] != "2027-01-01T08:00:00Z" {
		t.Fatalf("claim success: %d %v", code, body)
	}
	code, body = claimRequest(t, h, "/api/v1/billing/trial/claim")
	if code != http.StatusConflict || body["error"] != "trial_already_claimed" {
		t.Fatalf("second claim: %d %v", code, body)
	}
}

func TestClaimTrialAlreadyPaid(t *testing.T) {
	h := trialHandler(newFakeStore(), true, nil)
	code, body := claimRequest(t, h,
		"/api/v1/billing/trial/claim?installation_id=inst-2")
	if code != http.StatusConflict || body["error"] != "already_paid" {
		t.Fatalf("paid claim: %d %v", code, body)
	}
}

func TestClaimTrialStarCheckCached(t *testing.T) {
	calls := 0
	h := trialHandler(newFakeStore(), false, &calls)
	for range 3 {
		code, _ := claimRequest(t, h, "/api/v1/billing/trial/claim")
		if code != http.StatusForbidden {
			t.Fatalf("cached negative claim: %d", code)
		}
	}
	if calls != 1 {
		t.Fatalf("star check calls = %d, want 1 (60s cache)", calls)
	}
}

func TestClaimTrialNotConfigured(t *testing.T) {
	h, _ := defaultHandler() // no StarCheck wired
	code, _ := claimRequest(t, h, "/api/v1/billing/trial/claim")
	if code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured claim = %d, want 503", code)
	}
}

// TestTrialDisplayInBillingAndOverview: an active trial shows
// effective paid + trial block + paid usage limit while the stored
// plan stays free; eligibility flips off after claiming.
func TestTrialDisplayInBillingAndOverview(t *testing.T) {
	store := newFakeStore()
	claimed := time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)
	ends := claimed.Add(7 * 24 * time.Hour)
	store.installations[0].TrialClaimedAt = &claimed
	store.installations[0].TrialEndsAt = &ends
	h := trialHandler(store, true, nil)

	for _, path := range []string{
		"/api/v1/dashboard/billing", "/api/v1/dashboard/overview",
	} {
		rec := request(t, h, http.MethodGet, path, "", authed)
		body := decode(t, rec)
		trial, _ := body["trial"].(map[string]any)
		if rec.Code != http.StatusOK || body["plan"] != "free" ||
			body["effective_plan"] != "paid" ||
			trial["eligible"] != false || trial["active"] != true ||
			trial["days_left"] != float64(6) ||
			trial["ends_at"] != "2026-12-31T08:00:00Z" ||
			body["usage"].(map[string]any)["limit"] != float64(500) ||
			body["usage"].(map[string]any)["cycle_end"] != "2026-12-31T08:00:00Z" {
			t.Fatalf("%s trial display: %d %v", path, rec.Code, body)
		}
	}
	// Overview repository limit is unlimited during the trial.
	rec := request(t, h, http.MethodGet, "/api/v1/dashboard/overview", "", authed)
	repos := decode(t, rec)["repositories"].(map[string]any)
	if repos["limit"] != nil {
		t.Fatalf("trial repository limit = %v, want nil (unlimited)", repos["limit"])
	}

	// Eligible before claiming.
	store2 := newFakeStore()
	h2 := trialHandler(store2, true, nil)
	rec = request(t, h2, http.MethodGet, "/api/v1/dashboard/billing", "", authed)
	trial := decode(t, rec)["trial"].(map[string]any)
	if trial["eligible"] != true || trial["active"] != false ||
		trial["claimed_at"] != nil || trial["days_left"] != float64(0) {
		t.Fatalf("eligible trial block: %v", trial)
	}
}

// TestClaimTrialVerificationFailureIsRetryable: a GitHub-side
// verification failure (rate limit, outage) answers a clear
// retryable 503, never a bare internal error.
func TestClaimTrialVerificationFailureIsRetryable(t *testing.T) {
	h := New(Options{
		Store:          newFakeStore(),
		AuthConfigured: true,
		WebBaseURL:     "https://niuna.rexio.pro",
		APIBaseURL:     "https://niuna-api.rexio.pro",
		AllowedOrigins: []string{"https://niuna.rexio.pro"},
		StarCheck: func(_ context.Context, _ int64, _ string) (bool, error) {
			return false, errors.New("list stargazers: github returned 403: API rate limit exceeded")
		},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now: func() time.Time {
			return time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)
		},
	})
	code, body := claimRequest(t, h, "/api/v1/billing/trial/claim")
	if code != http.StatusServiceUnavailable ||
		body["error"] != "star_verification_failed" {
		t.Fatalf("verification failure: %d %v", code, body)
	}
}
