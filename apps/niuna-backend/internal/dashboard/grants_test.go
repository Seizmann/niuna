package dashboard

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestReferralEndpointShape(t *testing.T) {
	h, _ := defaultHandler()
	rec := request(t, h, http.MethodGet, "/api/v1/dashboard/referral",
		"", authed)
	if rec.Code != http.StatusOK {
		t.Fatalf("referral = %d, want 200: %s", rec.Code, rec.Body)
	}
	body := decode(t, rec)
	if body["code"] != "ABCD2345" ||
		body["link"] != "https://niuna.rexio.pro/r/ABCD2345" ||
		body["referred_count"] != float64(1) ||
		body["milestones_reached"] != float64(0) ||
		body["reward_days_this_month"] != float64(0) ||
		body["cap_days"] != float64(30) {
		t.Fatalf("referral body = %v", body)
	}
	referrals, ok := body["referrals"].([]any)
	if !ok || len(referrals) != 1 {
		t.Fatalf("referrals = %v", body["referrals"])
	}
	entry := referrals[0].(map[string]any)
	if entry["login"] != "friend" ||
		entry["reviews_completed"] != float64(12) ||
		entry["milestone_reached"] != false {
		t.Fatalf("referral entry = %v", entry)
	}

	rec = request(t, h, http.MethodGet, "/api/v1/dashboard/referral",
		"", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated referral = %d, want 401", rec.Code)
	}
	rec = request(t, h, http.MethodPost, "/api/v1/dashboard/referral",
		"", authed)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST referral = %d, want 405", rec.Code)
	}
}

// TestAuthStartAttributionCookies: ?ref= and ?invite= ride
// short-lived cookies to the callback; malformed codes are dropped
// and never block sign-in.
func TestAuthStartAttributionCookies(t *testing.T) {
	h, _ := defaultHandler()
	rec := request(t, h, http.MethodGet,
		"/api/v1/auth/github/start?ref=abcd2345&invite=creatorcode12345",
		"", nil)
	if rec.Code != http.StatusFound {
		t.Fatalf("auth start = %d, want 302", rec.Code)
	}
	if ref := findCookie(rec, refCookieName); ref == nil ||
		ref.Value != "ABCD2345" || !ref.HttpOnly {
		t.Fatalf("ref cookie = %+v", ref)
	}
	if invite := findCookie(rec, inviteCookieName); invite == nil ||
		invite.Value != "CREATORCODE12345" || !invite.HttpOnly {
		t.Fatalf("invite cookie = %+v", invite)
	}

	rec = request(t, h, http.MethodGet,
		"/api/v1/auth/github/start?ref=nope!&invite=x", "", nil)
	if rec.Code != http.StatusFound {
		t.Fatalf("auth start bad codes = %d, want 302", rec.Code)
	}
	if findCookie(rec, refCookieName) != nil ||
		findCookie(rec, inviteCookieName) != nil {
		t.Fatal("malformed attribution codes set cookies")
	}
}

// TestAuthCallbackAttribution: the callback records ref/invite
// cookies, redeems the pending invite, and clears both cookies.
func TestAuthCallbackAttribution(t *testing.T) {
	h, store := defaultHandler()
	req, _ := http.NewRequest(http.MethodGet,
		"/api/v1/auth/github/callback?code=good-code&state=state-1", nil)
	req.AddCookie(&http.Cookie{Name: stateCookieName, Value: "state-1"})
	req.AddCookie(&http.Cookie{Name: returnCookieName, Value: "/dashboard"})
	req.AddCookie(&http.Cookie{Name: refCookieName, Value: "ABCD2345"})
	req.AddCookie(&http.Cookie{
		Name: inviteCookieName, Value: "CREATORCODE12345"})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("callback = %d, want 302", rec.Code)
	}
	if store.attributedRef != "ABCD2345" ||
		store.pendingInvite != "CREATORCODE12345" || !store.redeemed {
		t.Fatalf("attribution ref=%q invite=%q redeemed=%v",
			store.attributedRef, store.pendingInvite, store.redeemed)
	}
	for _, name := range []string{refCookieName, inviteCookieName} {
		if cleared := findCookie(rec, name); cleared == nil ||
			cleared.MaxAge > 0 {
			t.Fatalf("%s cookie not cleared: %+v", name, cleared)
		}
	}
}

// TestOverviewAndBillingGrantBlock: an active grant makes the
// effective plan paid and reports the grant block; usage keeps the
// monthly window with the paid limit.
func TestOverviewAndBillingGrantBlock(t *testing.T) {
	store := newFakeStore()
	grantEnds := time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC).
		Add(30 * 24 * time.Hour)
	store.installations[0].GrantEndsAt = &grantEnds
	h := testHandler(store, &fakeGitHub{})

	for _, path := range []string{
		"/api/v1/dashboard/overview", "/api/v1/dashboard/billing",
		"/api/v1/dashboard/repositories"} {
		rec := request(t, h, http.MethodGet, path, "", authed)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d: %s", path, rec.Code, rec.Body)
		}
		body := decode(t, rec)
		if body["plan"] != "free" || body["effective_plan"] != "paid" {
			t.Fatalf("%s plan=%v effective=%v, want free/paid",
				path, body["plan"], body["effective_plan"])
		}
		if path == "/api/v1/dashboard/repositories" {
			continue
		}
		grant, ok := body["grant"].(map[string]any)
		if !ok || grant["active"] != true ||
			grant["days_left"] != float64(30) ||
			grant["ends_at"] == nil {
			t.Fatalf("%s grant = %v", path, body["grant"])
		}
		usage := body["usage"].(map[string]any)
		if usage["limit"] != float64(500) {
			t.Fatalf("%s usage limit = %v, want 500", path, usage["limit"])
		}
		inst := body["installation"].(map[string]any)
		if inst["grant_ends_at"] == nil {
			t.Fatalf("%s installation missing grant_ends_at", path)
		}
	}
}

func adminCSRF(req *http.Request) {
	adminAuthed(req)
	req.Header.Set(csrfHeader, csrfHeaderValue)
}

func TestAdminGiftAndRevokeHandlers(t *testing.T) {
	admin := newFakeAdminStore()
	h, _ := adminHandler(t, admin)
	path := "/api/v1/admin/installations/" + adminInstID + "/gift"

	// Validation: days range and required reason.
	for _, body := range []string{
		`{"days":0,"reason":"x"}`,
		`{"days":3651,"reason":"x"}`,
		`{"days":30,"reason":""}`,
		`{"days":30}`,
	} {
		rec := request(t, h, http.MethodPost, path, body, adminCSRF)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("gift %s = %d, want 400", body, rec.Code)
		}
	}
	// CSRF header is required.
	rec := request(t, h, http.MethodPost, path,
		`{"days":30,"reason":"creator"}`, adminAuthed)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("gift without CSRF = %d, want 403", rec.Code)
	}

	rec = request(t, h, http.MethodPost, path,
		`{"days":30,"reason":"creator"}`, adminCSRF)
	if rec.Code != http.StatusOK {
		t.Fatalf("gift = %d: %s", rec.Code, rec.Body)
	}
	body := decode(t, rec)
	grant := body["grant"].(map[string]any)
	inst := body["installation"].(map[string]any)
	if grant["source"] != "admin_gift" || grant["ends_at"] == nil ||
		inst["effective_plan"] != "paid" || inst["grant_active"] != true ||
		inst["grant_ends_at"] == nil {
		t.Fatalf("gift body = %v", body)
	}

	rec = request(t, h, http.MethodPost, path+"/revoke",
		`{"reason":"mistake"}`, adminCSRF)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke gift = %d: %s", rec.Code, rec.Body)
	}
	body = decode(t, rec)
	inst = body["installation"].(map[string]any)
	if body["revoked_count"] != float64(1) ||
		inst["effective_plan"] != "free" || inst["grant_active"] != false {
		t.Fatalf("revoke body = %v", body)
	}
}

func TestAdminInviteHandlers(t *testing.T) {
	admin := newFakeAdminStore()
	h, _ := adminHandler(t, admin)

	// Validation.
	for _, body := range []string{
		`{"label":""}`,
		`{"label":"x","expires_in_days":0}`,
		`{"label":"x","expires_in_days":366}`,
	} {
		rec := request(t, h, http.MethodPost, "/api/v1/admin/invites",
			body, adminCSRF)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("create invite %s = %d, want 400", body, rec.Code)
		}
	}

	// Create: code shown once, link carries it, default expiry 14d.
	rec := request(t, h, http.MethodPost, "/api/v1/admin/invites",
		`{"label":"creator-x"}`, adminCSRF)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create invite = %d: %s", rec.Code, rec.Body)
	}
	body := decode(t, rec)
	code, _ := body["code"].(string)
	if len(code) != 16 ||
		body["link"] != "https://niuna.rexio.pro/invite/"+code ||
		body["label"] != "creator-x" || body["id"] == nil ||
		body["expires_at"] == nil {
		t.Fatalf("create invite body = %v", body)
	}
	inviteID := body["id"].(string)

	// List never exposes the code or its hash.
	rec = request(t, h, http.MethodGet, "/api/v1/admin/invites",
		"", adminAuthed)
	if rec.Code != http.StatusOK {
		t.Fatalf("list invites = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), code) ||
		strings.Contains(rec.Body.String(), hashToken(code)) {
		t.Fatal("invite list leaks code or hash")
	}
	body = decode(t, rec)
	items := body["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["status"] != "active" {
		t.Fatalf("list invites body = %v", body)
	}

	// Revoke, then revoke again (idempotent).
	for range 2 {
		rec = request(t, h, http.MethodPost,
			"/api/v1/admin/invites/"+inviteID+"/revoke", "", adminCSRF)
		if rec.Code != http.StatusOK {
			t.Fatalf("revoke invite = %d: %s", rec.Code, rec.Body)
		}
	}
	body = decode(t, rec)
	if body["invite"].(map[string]any)["status"] != "revoked" {
		t.Fatalf("revoke invite body = %v", body)
	}

	// Unknown invite 404s; wrong method 405s.
	rec = request(t, h, http.MethodPost,
		"/api/v1/admin/invites/99999999-9999-9999-9999-999999999999/revoke",
		"", adminCSRF)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("revoke unknown invite = %d, want 404", rec.Code)
	}
	rec = request(t, h, http.MethodDelete, "/api/v1/admin/invites",
		"", adminCSRF)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE invites = %d, want 405", rec.Code)
	}
}

func TestCodeNormalization(t *testing.T) {
	if normalizeReferralCode(" abcd2345 ") != "ABCD2345" ||
		normalizeReferralCode("short") != "" ||
		normalizeReferralCode("ABCD23456") != "" ||
		normalizeReferralCode("ABCD-345") != "" {
		t.Fatal("referral code normalization wrong")
	}
	if normalizeInviteCode("creatorcode12345") != "CREATORCODE12345" ||
		normalizeInviteCode("short") != "" ||
		normalizeInviteCode(strings.Repeat("A", 65)) != "" {
		t.Fatal("invite code normalization wrong")
	}
	code, err := generateCode(8)
	if err != nil || len(code) != 8 ||
		normalizeReferralCode(code) != code {
		t.Fatalf("generated code = %q err=%v", code, err)
	}
}
