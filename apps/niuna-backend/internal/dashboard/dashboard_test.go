package dashboard

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// --- fakes ---

type fakeStore struct {
	user          User
	installations []Installation
	sessions      map[string]string // token hash -> user ID
	refreshed     []GitHubInstallation
	createdHash   string
	repos         []Repository
	subscription  *Subscription
	usage         int
	attributedRef string
	pendingInvite string
	redeemed      bool
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		user: User{ID: "user-1", GitHubUserID: 1001, Login: "octo", Status: "active"},
		installations: []Installation{
			{
				ID: "inst-1", GitHubInstallationID: 2001,
				AccountLogin: "octo", AccountType: "user", Plan: "free",
				Status: "active", Role: "owner", ActiveRepositories: 2,
				CycleStartedAt: time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC),
			},
			{
				ID: "inst-2", GitHubInstallationID: 2002,
				AccountLogin: "acme", AccountType: "organization", Plan: "paid",
				Status: "active", Role: "member", ActiveRepositories: 5,
				CycleStartedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
			},
		},
		sessions: map[string]string{hashToken("good-token"): "user-1"},
		repos: []Repository{
			{
				ID: "repo-1", GitHubRepoID: 3001, FullName: "octo/one",
				Active: true, Enabled: true, Language: "en",
				IgnorePaths: []string{"dist/**"}, InstallationID: "inst-1",
			},
			{
				ID: "repo-3", GitHubRepoID: 3003, FullName: "octo/three",
				Active: false, Enabled: true, Language: "en",
				IgnorePaths: []string{}, InstallationID: "inst-1",
			},
		},
		usage: 32,
	}
}

func (f *fakeStore) UpsertUser(_ context.Context, gh GitHubUser) (User, error) {
	f.user.GitHubUserID = gh.ID
	f.user.Login = gh.Login
	return f.user, nil
}

func (f *fakeStore) RefreshUserInstallations(_ context.Context, _ User, installs []GitHubInstallation) error {
	f.refreshed = installs
	return nil
}

func (f *fakeStore) CreateSession(_ context.Context, userID, tokenHash string, _ time.Time) error {
	f.createdHash = tokenHash
	f.sessions[tokenHash] = userID
	return nil
}

func (f *fakeStore) UserBySessionHash(_ context.Context, tokenHash string) (User, error) {
	if _, ok := f.sessions[tokenHash]; !ok {
		return User{}, ErrNotFound
	}
	return f.user, nil
}

func (f *fakeStore) DeleteSession(_ context.Context, tokenHash string) error {
	delete(f.sessions, tokenHash)
	return nil
}

func (f *fakeStore) ListUserInstallations(_ context.Context, userID string) ([]Installation, error) {
	if userID != f.user.ID {
		return nil, nil
	}
	return f.installations, nil
}

func (f *fakeStore) UsageCount(_ context.Context, _ string, _, _ time.Time,
	_, _ *time.Time) (int, error) {
	return f.usage, nil
}

func (f *fakeStore) ClaimTrial(_ context.Context, installationID string) (
	time.Time, time.Time, bool, error) {
	for i := range f.installations {
		inst := &f.installations[i]
		if inst.ID != installationID {
			continue
		}
		if inst.Plan != "free" || inst.TrialClaimedAt != nil {
			return time.Time{}, time.Time{}, false, nil
		}
		claimed := time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)
		ends := claimed.Add(7 * 24 * time.Hour)
		inst.TrialClaimedAt = &claimed
		inst.TrialEndsAt = &ends
		return claimed, ends, true, nil
	}
	return time.Time{}, time.Time{}, false, nil
}

func (f *fakeStore) ReferralSummary(_ context.Context, _ string,
	_ time.Time) (ReferralSummary, error) {
	return ReferralSummary{
		Code: "ABCD2345", Link: referralLinkBase + "ABCD2345",
		ReferredCount: 1, MilestonesReached: 0,
		RewardDaysThisMonth: 0, CapDays: 30,
		Referrals: []ReferralEntry{
			{Login: "friend", ReviewsCompleted: 12},
		},
	}, nil
}

func (f *fakeStore) AttributeReferral(_ context.Context, _, code string) error {
	f.attributedRef = code
	return nil
}

func (f *fakeStore) SetPendingInvite(_ context.Context, _, code string) error {
	f.pendingInvite = code
	return nil
}

func (f *fakeStore) RedeemPendingInvite(_ context.Context, _ string) error {
	f.redeemed = true
	return nil
}

func (f *fakeStore) RepositoryCounts(_ context.Context, _ string) (int, int, error) {
	return 2, 4, nil
}

func (f *fakeStore) RecentReviews(_ context.Context, _ string, _ int) ([]RecentReview, error) {
	return []RecentReview{
		{Repository: "octo/one", PRNumber: 14, Status: "completed",
			UpdatedAt: time.Date(2026, 12, 25, 6, 0, 0, 0, time.UTC)},
	}, nil
}

func (f *fakeStore) ListRepositories(_ context.Context, _ string) ([]Repository, error) {
	return f.repos, nil
}

func (f *fakeStore) PatchRepository(_ context.Context, userID, repositoryID string, patch RepositoryPatch) (Repository, error) {
	if userID != f.user.ID {
		return Repository{}, ErrNotFound
	}
	for _, repo := range f.repos {
		if repo.ID != repositoryID {
			continue
		}
		if patch.Active != nil && *patch.Active && !repo.Active {
			return Repository{}, ErrActiveRepoLimit
		}
		plan := ""
		for _, inst := range f.installations {
			if inst.ID == repo.InstallationID {
				plan = inst.EffectivePlanAt(
					time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC))
			}
		}
		if plan != "paid" &&
			((patch.AutoApprove != nil && *patch.AutoApprove && !repo.AutoApprove) ||
				(patch.AutoMerge != nil && *patch.AutoMerge && !repo.AutoMerge)) {
			return Repository{}, ErrProFeatureRequired
		}
		if patch.AutoFix != nil {
			repo.AutoFix = *patch.AutoFix
		}
		if patch.AutoApprove != nil {
			repo.AutoApprove = *patch.AutoApprove
		}
		if patch.AutoMerge != nil {
			repo.AutoMerge = *patch.AutoMerge
		}
		if patch.Enabled != nil {
			repo.Enabled = *patch.Enabled
		}
		if patch.Language != nil {
			repo.Language = *patch.Language
		}
		if patch.IgnorePaths != nil {
			repo.IgnorePaths = *patch.IgnorePaths
		}
		if patch.CustomInstructions != nil {
			repo.CustomInstructions = *patch.CustomInstructions
		}
		return repo, nil
	}
	// Unknown ID and another user's repository look identical.
	return Repository{}, ErrNotFound
}

func (f *fakeStore) Subscription(_ context.Context, _ string) (*Subscription, error) {
	return f.subscription, nil
}

type fakeGitHub struct {
	user     GitHubUser
	installs []GitHubInstallation
	err      error
}

func (f *fakeGitHub) ExchangeCode(_ context.Context, code, _ string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	if code != "good-code" {
		return "", errors.New("bad_verification_code")
	}
	return "user-token-that-must-not-be-stored", nil
}

func (f *fakeGitHub) FetchUser(_ context.Context, _ string) (GitHubUser, error) {
	return f.user, f.err
}

func (f *fakeGitHub) FetchUserInstallations(_ context.Context, _ string) ([]GitHubInstallation, error) {
	return f.installs, f.err
}

func testHandler(store Store, github GitHub) http.Handler {
	return New(Options{
		Store:          store,
		GitHub:         github,
		AuthConfigured: github != nil,
		ClientID:       "client-123",
		WebBaseURL:     "https://niuna.rexio.pro",
		ConsoleOrigin:  "https://console.example.com",
		APIBaseURL:     "https://niuna-api.rexio.pro",
		CookieDomain:   ".rexio.pro",
		SecureCookies:  true,
		AllowedOrigins: []string{"https://niuna.rexio.pro"},
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now: func() time.Time {
			return time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)
		},
	})
}

func defaultHandler() (http.Handler, *fakeStore) {
	store := newFakeStore()
	github := &fakeGitHub{
		user: GitHubUser{ID: 1001, Login: "octo"},
		installs: []GitHubInstallation{
			{ID: 2001, AccountID: 1001, AccountLogin: "octo", AccountType: "user"},
		},
	}
	return testHandler(store, github), store
}

func request(t *testing.T, h http.Handler, method, path string, body string, mutate func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if mutate != nil {
		mutate(req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func authed(req *http.Request) {
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-token"})
	req.Header.Set("Origin", "https://niuna.rexio.pro")
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response body: %v", err)
	}
	return body
}

func findCookie(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	return nil
}

// --- auth flow ---

func TestAuthStartRedirectsToGitHubWithStateCookie(t *testing.T) {
	h, _ := defaultHandler()
	rec := request(t, h, http.MethodGet,
		"/api/v1/auth/github/start?return_to=/dashboard/repositories", "", nil)
	if rec.Code != http.StatusFound {
		t.Fatalf("expected 302, got %d", rec.Code)
	}
	location, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse Location: %v", err)
	}
	if location.Scheme+"://"+location.Host+location.Path !=
		"https://github.com/login/oauth/authorize" {
		t.Fatalf("unexpected authorize URL: %s", location)
	}
	query := location.Query()
	if query.Get("client_id") != "client-123" ||
		query.Get("redirect_uri") !=
			"https://niuna-api.rexio.pro/api/v1/auth/github/callback" {
		t.Fatalf("unexpected authorize params: %v", query)
	}
	state := findCookie(rec, stateCookieName)
	if state == nil || state.Value == "" || state.Value != query.Get("state") {
		t.Fatalf("state cookie does not match redirect state: %+v", state)
	}
	if !state.HttpOnly || !state.Secure || state.SameSite != http.SameSiteLaxMode ||
		state.Domain != "rexio.pro" || state.Path != "/api/v1/auth/github" {
		t.Fatalf("state cookie attributes wrong: %+v", state)
	}
	if got := findCookie(rec, returnCookieName); got == nil ||
		got.Value != "/dashboard/repositories" {
		t.Fatalf("return_to cookie wrong: %+v", got)
	}
}

func TestAuthStartUnconfiguredReturns503(t *testing.T) {
	h := testHandler(newFakeStore(), nil)
	rec := request(t, h, http.MethodGet, "/api/v1/auth/github/start", "", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
	body := decode(t, rec)
	if body["error"].(map[string]any)["code"] != "not_configured" {
		t.Fatalf("unexpected body: %v", body)
	}
}

func TestAuthStartRejectsOpenRedirectReturnTo(t *testing.T) {
	h, _ := defaultHandler()
	for _, returnTo := range []string{
		"https://evil.example/dashboard", "//evil.example",
		"/dashboard/../admin", "/settings", "dashboard",
		"/console/", "/console?next=https://evil.example",
		"/console/../dashboard", "//console.example.com",
	} {
		rec := request(t, h, http.MethodGet,
			"/api/v1/auth/github/start?return_to="+url.QueryEscape(returnTo), "", nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("return_to %q: expected 400, got %d", returnTo, rec.Code)
		}
	}
}

func TestValidReturnTo(t *testing.T) {
	for _, path := range []string{
		"/", "/dashboard", "/dashboard/repositories",
		"/dashboard/billing", "/dashboard/settings", "/console",
	} {
		if !validReturnTo(path) {
			t.Fatalf("expected %q valid", path)
		}
	}
	for _, path := range []string{
		"", "/dashboard/", "/dashboard?x=1", "https://niuna.rexio.pro/dashboard",
		"/console/", "/console?x=1", "/console/settings",
		"https://console.example.com/", "//console.example.com",
	} {
		if validReturnTo(path) {
			t.Fatalf("expected %q invalid", path)
		}
	}
}

func TestAuthStartAcceptsConsoleReturnTo(t *testing.T) {
	h, _ := defaultHandler()
	rec := request(t, h, http.MethodGet,
		"/api/v1/auth/github/start?return_to=%2Fconsole", "", nil)
	if rec.Code != http.StatusFound {
		t.Fatalf("expected 302 to GitHub, got %d", rec.Code)
	}
	if got := findCookie(rec, returnCookieName); got == nil ||
		got.Value != "/console" {
		t.Fatalf("return_to cookie wrong: %+v", got)
	}
}

func TestAuthCallbackConsoleReturnRedirectsToConsoleOrigin(t *testing.T) {
	h, _ := defaultHandler()
	rec := callbackRequest(h, "state-1", "state-1", "/console")
	if rec.Code != http.StatusFound ||
		rec.Header().Get("Location") != "https://console.example.com/" {
		t.Fatalf("unexpected console callback result: %d %s",
			rec.Code, rec.Header().Get("Location"))
	}
	if findCookie(rec, SessionCookieName) == nil {
		t.Fatal("session cookie missing on console sign-in")
	}
	// A tampered return cookie that merely resembles /console must
	// fall back to the dashboard, never leave the website origin.
	rec = callbackRequest(h, "state-1", "state-1", "/console/../admin")
	if rec.Header().Get("Location") != "https://niuna.rexio.pro/dashboard" {
		t.Fatalf("tampered return cookie escaped: %s", rec.Header().Get("Location"))
	}
	// Failures during a console sign-in return to the console login
	// screen with the error code, not the website dashboard.
	rec = callbackRequest(h, "attacker-state", "real-state", "/console")
	if rec.Header().Get("Location") !=
		"https://console.example.com/?auth_error=invalid_state" {
		t.Fatalf("console failure redirect wrong: %s", rec.Header().Get("Location"))
	}
}

func TestConsoleSignInFailsClosedWithoutConsoleOrigin(t *testing.T) {
	store := newFakeStore()
	github := &fakeGitHub{user: GitHubUser{ID: 1001, Login: "octo"}}
	h := New(Options{
		Store:          store,
		GitHub:         github,
		AuthConfigured: true,
		ClientID:       "client-123",
		WebBaseURL:     "https://niuna.rexio.pro",
		APIBaseURL:     "https://niuna-api.rexio.pro",
		AllowedOrigins: []string{"https://niuna.rexio.pro"},
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now: func() time.Time {
			return time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)
		},
	})
	// Starting a console sign-in is refused while unconfigured.
	rec := request(t, h, http.MethodGet,
		"/api/v1/auth/github/start?return_to=%2Fconsole", "", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 without console origin, got %d", rec.Code)
	}
	// A callback carrying /console lands on the website dashboard,
	// never on an unconfigured or guessed console origin.
	rec = callbackRequest(h, "state-1", "state-1", "/console")
	if rec.Header().Get("Location") != "https://niuna.rexio.pro/dashboard" {
		t.Fatalf("console callback did not fail closed: %s",
			rec.Header().Get("Location"))
	}
}

func callbackRequest(h http.Handler, state, cookieState, returnTo string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/auth/github/callback?code=good-code&state="+url.QueryEscape(state), nil)
	req.AddCookie(&http.Cookie{Name: stateCookieName, Value: cookieState})
	req.AddCookie(&http.Cookie{Name: returnCookieName, Value: returnTo})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAuthCallbackCreatesHashedSessionAndRedirects(t *testing.T) {
	h, store := defaultHandler()
	rec := callbackRequest(h, "state-1", "state-1", "/dashboard/repositories")
	if rec.Code != http.StatusFound ||
		rec.Header().Get("Location") != "https://niuna.rexio.pro/dashboard/repositories" {
		t.Fatalf("unexpected callback result: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	session := findCookie(rec, SessionCookieName)
	if session == nil || session.Value == "" {
		t.Fatal("session cookie missing")
	}
	if !session.HttpOnly || !session.Secure ||
		session.SameSite != http.SameSiteLaxMode ||
		session.Domain != "rexio.pro" || session.Path != "/" ||
		session.MaxAge != int(SessionLifetime.Seconds()) {
		t.Fatalf("session cookie attributes wrong: %+v", session)
	}
	// Only the hash is stored, never the token itself.
	if store.createdHash != hashToken(session.Value) ||
		store.createdHash == session.Value {
		t.Fatalf("stored session value is not the token hash: %q", store.createdHash)
	}
	if len(store.refreshed) != 1 || store.refreshed[0].ID != 2001 {
		t.Fatalf("ownership mapping not refreshed: %+v", store.refreshed)
	}
	if cleared := findCookie(rec, stateCookieName); cleared == nil || cleared.MaxAge > 0 {
		t.Fatalf("state cookie not cleared: %+v", cleared)
	}
}

func TestAuthCallbackRejectsBadStateAndDenial(t *testing.T) {
	h, store := defaultHandler()
	rec := callbackRequest(h, "attacker-state", "real-state", "/dashboard")
	if rec.Code != http.StatusFound ||
		!strings.Contains(rec.Header().Get("Location"), "auth_error=invalid_state") {
		t.Fatalf("bad state: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if findCookie(rec, SessionCookieName) != nil || store.createdHash != "" {
		t.Fatal("session created despite bad state")
	}

	rec = request(t, h, http.MethodGet,
		"/api/v1/auth/github/callback?error=access_denied", "", nil)
	if !strings.Contains(rec.Header().Get("Location"), "auth_error=access_denied") {
		t.Fatalf("denial: %s", rec.Header().Get("Location"))
	}
}

// --- session, CORS, CSRF ---

func TestMeRequiresSession(t *testing.T) {
	h, _ := defaultHandler()
	rec := request(t, h, http.MethodGet, "/api/v1/me", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
	rec = request(t, h, http.MethodGet, "/api/v1/me", "", authed)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	body := decode(t, rec)
	if body["user"].(map[string]any)["login"] != "octo" ||
		len(body["installations"].([]any)) != 2 {
		t.Fatalf("unexpected /me body: %v", body)
	}
}

func TestCORSPreflightAndVary(t *testing.T) {
	h, _ := defaultHandler()
	rec := request(t, h, http.MethodOptions, "/api/v1/dashboard/repositories", "",
		func(req *http.Request) {
			req.Header.Set("Origin", "https://niuna.rexio.pro")
			req.Header.Set("Access-Control-Request-Method", "PATCH")
			req.Header.Set("Access-Control-Request-Headers", "x-niuna-request")
		})
	if rec.Code != http.StatusNoContent ||
		rec.Header().Get("Access-Control-Allow-Origin") != "https://niuna.rexio.pro" ||
		rec.Header().Get("Access-Control-Allow-Credentials") != "true" ||
		!strings.Contains(rec.Header().Get("Access-Control-Allow-Headers"), csrfHeader) ||
		!strings.Contains(rec.Header().Get("Vary"), "Origin") {
		t.Fatalf("preflight wrong: %d %v", rec.Code, rec.Header())
	}

	rec = request(t, h, http.MethodOptions, "/api/v1/dashboard/repositories", "",
		func(req *http.Request) {
			req.Header.Set("Origin", "https://evil.example")
			req.Header.Set("Access-Control-Request-Method", "PATCH")
		})
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("disallowed origin got CORS headers: %v", rec.Header())
	}

	rec = request(t, h, http.MethodGet, "/api/v1/me", "", authed)
	if rec.Header().Get("Access-Control-Allow-Origin") != "https://niuna.rexio.pro" ||
		!strings.Contains(rec.Header().Get("Vary"), "Origin") {
		t.Fatalf("credentialed GET missing CORS headers: %v", rec.Header())
	}
}

func TestLogoutRequiresCSRFHeaderAndDeletesSession(t *testing.T) {
	h, store := defaultHandler()
	rec := request(t, h, http.MethodPost, "/api/v1/auth/logout", "", authed)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("logout without CSRF header: expected 403, got %d", rec.Code)
	}

	rec = request(t, h, http.MethodPost, "/api/v1/auth/logout", "",
		func(req *http.Request) {
			authed(req)
			req.Header.Set("Origin", "https://evil.example")
			req.Header.Set(csrfHeader, csrfHeaderValue)
		})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("logout with bad origin: expected 403, got %d", rec.Code)
	}

	rec = request(t, h, http.MethodPost, "/api/v1/auth/logout", "",
		func(req *http.Request) {
			authed(req)
			req.Header.Set(csrfHeader, csrfHeaderValue)
		})
	if rec.Code != http.StatusOK {
		t.Fatalf("logout: expected 200, got %d", rec.Code)
	}
	if _, ok := store.sessions[hashToken("good-token")]; ok {
		t.Fatal("session row not deleted at logout")
	}
	if cleared := findCookie(rec, SessionCookieName); cleared == nil ||
		cleared.MaxAge > 0 || cleared.Domain != "rexio.pro" {
		t.Fatalf("session cookie not cleared: %+v", cleared)
	}
}

// --- dashboard API ---

func TestOverviewDefaultsToFirstInstallation(t *testing.T) {
	h, _ := defaultHandler()
	rec := request(t, h, http.MethodGet, "/api/v1/dashboard/overview", "", authed)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	body := decode(t, rec)
	if body["plan"] != "free" ||
		body["installation"].(map[string]any)["id"] != "inst-1" {
		t.Fatalf("unexpected overview installation: %v", body)
	}
	usage := body["usage"].(map[string]any)
	if usage["used"] != float64(32) || usage["limit"] != float64(50) ||
		usage["resets_at"] != "2027-01-24T10:00:00Z" {
		t.Fatalf("unexpected usage: %v", usage)
	}
	repos := body["repositories"].(map[string]any)
	if repos["active"] != float64(2) || repos["limit"] != float64(2) ||
		repos["total"] != float64(4) {
		t.Fatalf("unexpected repository counts: %v", repos)
	}
	recent := body["recent_reviews"].([]any)
	if len(recent) != 1 ||
		recent[0].(map[string]any)["repository"] != "octo/one" {
		t.Fatalf("unexpected recent reviews: %v", recent)
	}
}

func TestOverviewSelectedPaidInstallationAndIDOR(t *testing.T) {
	h, _ := defaultHandler()
	rec := request(t, h, http.MethodGet,
		"/api/v1/dashboard/overview?installation_id=inst-2", "", authed)
	body := decode(t, rec)
	if rec.Code != http.StatusOK || body["plan"] != "paid" ||
		body["usage"].(map[string]any)["limit"] != float64(500) ||
		body["repositories"].(map[string]any)["limit"] != nil {
		t.Fatalf("paid overview wrong: %d %v", rec.Code, body)
	}

	// An installation outside the user's mapping is a 404, whether
	// it belongs to someone else or does not exist.
	rec = request(t, h, http.MethodGet,
		"/api/v1/dashboard/overview?installation_id=someone-elses", "", authed)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("foreign installation: expected 404, got %d", rec.Code)
	}
}

func TestOverviewWithoutInstallationsIsEmptyState(t *testing.T) {
	store := newFakeStore()
	store.installations = nil
	h := testHandler(store, &fakeGitHub{})
	rec := request(t, h, http.MethodGet, "/api/v1/dashboard/overview", "", authed)
	body := decode(t, rec)
	if rec.Code != http.StatusOK || body["installation"] != nil ||
		body["usage"] != nil || len(body["recent_reviews"].([]any)) != 0 {
		t.Fatalf("empty overview wrong: %d %v", rec.Code, body)
	}
}

func patchRequest(h http.Handler, repoID, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPatch,
		"/api/v1/dashboard/repositories/"+repoID, strings.NewReader(body))
	authed(req)
	req.Header.Set(csrfHeader, csrfHeaderValue)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestPatchRepositoryValidationAndSuccess(t *testing.T) {
	h, _ := defaultHandler()
	invalid := []string{
		`{"language":"fr"}`,
		`{"ignore_paths":[123]}`,
		`{"ignore_paths":null}`,
		`{"custom_instructions":"` + strings.Repeat("x", 2001) + `"}`,
		`{"unknown_field":true}`,
		`{}`,
		`not json`,
	}
	for _, body := range invalid {
		if rec := patchRequest(h, "repo-1", body); rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q: expected 400, got %d", body, rec.Code)
		}
	}

	rec := patchRequest(h, "repo-1",
		`{"enabled":false,"language":"bn","ignore_paths":"dist/**\n*.snap\n\ndist/**","custom_instructions":null}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch: expected 200, got %d (%s)", rec.Code, rec.Body)
	}
	repo := decode(t, rec)["repository"].(map[string]any)
	paths := repo["ignore_paths"].([]any)
	if repo["enabled"] != false || repo["language"] != "bn" ||
		len(paths) != 2 || paths[1] != "*.snap" ||
		repo["custom_instructions"] != nil {
		t.Fatalf("patched repository wrong: %v", repo)
	}
}

func TestPatchRepositoryLimitConflictAndIDOR(t *testing.T) {
	h, _ := defaultHandler()
	rec := patchRequest(h, "repo-3", `{"active":true}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("activating beyond free limit: expected 409, got %d", rec.Code)
	}
	if decode(t, rec)["error"].(map[string]any)["code"] !=
		"active_repository_limit" {
		t.Fatal("unexpected conflict code")
	}

	rec = patchRequest(h, "someone-elses-repo", `{"enabled":false}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("foreign repository: expected 404, got %d", rec.Code)
	}
}

func TestBillingAndSettingsShapes(t *testing.T) {
	h, _ := defaultHandler()
	rec := request(t, h, http.MethodGet, "/api/v1/dashboard/billing", "", authed)
	body := decode(t, rec)
	if rec.Code != http.StatusOK || body["plan"] != "free" ||
		body["subscription"] != nil ||
		body["polar_checkout_available"] != false ||
		body["usage"].(map[string]any)["used"] != float64(32) {
		t.Fatalf("billing wrong: %d %v", rec.Code, body)
	}

	rec = request(t, h, http.MethodGet, "/api/v1/dashboard/settings", "", authed)
	body = decode(t, rec)
	if rec.Code != http.StatusOK ||
		body["user"].(map[string]any)["login"] != "octo" ||
		len(body["installations"].([]any)) != 2 {
		t.Fatalf("settings wrong: %d %v", rec.Code, body)
	}
}

func TestParseIgnorePathsCaps(t *testing.T) {
	paths, message := parseIgnorePaths(
		json.RawMessage(`[" a/** ","b/**","a/**",""]`))
	if message != "" || len(paths) != 2 || paths[0] != "a/**" {
		t.Fatalf("unexpected parse: %v %q", paths, message)
	}
	tooMany := make([]string, 101)
	for i := range tooMany {
		tooMany[i] = "path-" + strings.Repeat("x", i%10) + "-" +
			string(rune('a'+i/10)) + string(rune('a'+i%10))
	}
	raw, _ := json.Marshal(tooMany)
	if _, message := parseIgnorePaths(raw); message == "" {
		t.Fatal("101 ignore paths accepted")
	}
	if _, message := parseIgnorePaths(json.RawMessage(`null`)); message == "" {
		t.Fatal("null ignore_paths accepted")
	}
	if _, message := parseIgnorePaths(
		json.RawMessage(`["bad\u0001path"]`)); message == "" {
		t.Fatal("control character in ignore path accepted")
	}
}

// --- Polar billing (step 7b) ---

type fakeBilling struct{ configured bool }

func (f fakeBilling) Configured() bool { return f.configured }
func (f fakeBilling) CreateCheckout(_ context.Context, inst Installation, _ User) (string, error) {
	return "https://polar.sh/checkout/" + inst.ID, nil
}
func (f fakeBilling) CreatePortalSession(_ context.Context, inst Installation) (string, error) {
	return "https://polar.sh/portal/" + inst.ID, nil
}

func billingHandler(configured bool) http.Handler {
	return New(Options{
		Store:          newFakeStore(),
		AuthConfigured: true,
		WebBaseURL:     "https://niuna.rexio.pro",
		APIBaseURL:     "https://niuna-api.rexio.pro",
		AllowedOrigins: []string{"https://niuna.rexio.pro"},
		Billing:        fakeBilling{configured: configured},
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now: func() time.Time {
			return time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)
		},
	})
}

func csrfAuthed(req *http.Request) {
	authed(req)
	req.Header.Set(csrfHeader, csrfHeaderValue)
}

func TestBillingCheckout(t *testing.T) {
	h := billingHandler(true)

	// Unauthenticated: 401.
	rec := request(t, h, http.MethodPost, "/api/v1/billing/checkout", "", func(req *http.Request) {
		req.Header.Set(csrfHeader, csrfHeaderValue)
	})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated checkout = %d", rec.Code)
	}
	// Owned free installation: checkout URL.
	rec = request(t, h, http.MethodPost,
		"/api/v1/billing/checkout?installation_id=inst-1", "", csrfAuthed)
	if rec.Code != http.StatusOK || decode(t, rec)["checkout_url"] != "https://polar.sh/checkout/inst-1" {
		t.Fatalf("checkout = %d", rec.Code)
	}
	// Someone else's installation: 404, no existence leak.
	rec = request(t, h, http.MethodPost,
		"/api/v1/billing/checkout?installation_id=inst-other", "", csrfAuthed)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("foreign installation checkout = %d", rec.Code)
	}
	// Already paid: 409.
	rec = request(t, h, http.MethodPost,
		"/api/v1/billing/checkout?installation_id=inst-2", "", csrfAuthed)
	if rec.Code != http.StatusConflict {
		t.Fatalf("already-paid checkout = %d", rec.Code)
	}
	// Portal for owned installation.
	rec = request(t, h, http.MethodPost,
		"/api/v1/billing/portal?installation_id=inst-2", "", csrfAuthed)
	if rec.Code != http.StatusOK {
		t.Fatalf("portal = %d", rec.Code)
	}
	// Billing state reports checkout availability.
	rec = request(t, h, http.MethodGet, "/api/v1/dashboard/billing", "", authed)
	if decode(t, rec)["polar_checkout_available"] != true {
		t.Fatal("polar_checkout_available should be true when configured")
	}
}

func TestBillingCheckoutNotConfigured(t *testing.T) {
	h := billingHandler(false)
	rec := request(t, h, http.MethodPost, "/api/v1/billing/checkout", "", csrfAuthed)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured checkout = %d", rec.Code)
	}
}

func TestPatchRepositoryAutonomyTogglesAndProGating(t *testing.T) {
	h, store := defaultHandler()
	// Defaults: all autonomy toggles off in the repository payload.
	rec := request(t, h, http.MethodGet,
		"/api/v1/dashboard/repositories", "", authed)
	repos := decode(t, rec)["repositories"].([]any)
	first := repos[0].(map[string]any)
	if first["auto_fix"] != false || first["auto_approve"] != false ||
		first["auto_merge"] != false {
		t.Fatalf("autonomy defaults must be false: %v", first)
	}
	// Auto-fix is available on the free plan.
	rec = patchRequest(h, "repo-1", `{"auto_fix":true}`)
	if rec.Code != http.StatusOK ||
		decode(t, rec)["repository"].(map[string]any)["auto_fix"] != true {
		t.Fatalf("enable auto_fix on free: %d %s", rec.Code, rec.Body)
	}
	// Auto-approve and auto-merge are Pro only: clear 403 on free.
	for _, body := range []string{
		`{"auto_approve":true}`, `{"auto_merge":true}`,
		`{"auto_fix":true,"auto_merge":true}`,
	} {
		rec = patchRequest(h, "repo-1", body)
		if rec.Code != http.StatusForbidden ||
			decode(t, rec)["error"].(map[string]any)["code"] !=
				"pro_feature_required" {
			t.Fatalf("body %s: expected 403 pro_feature_required, got %d %s",
				body, rec.Code, rec.Body)
		}
	}
	// Disabling is always allowed on free, even for Pro toggles that
	// were enabled before a downgrade.
	store.repos[0].AutoApprove = true
	store.repos[0].AutoMerge = true
	rec = patchRequest(h, "repo-1",
		`{"auto_approve":false,"auto_merge":false,"auto_fix":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable autonomy toggles on free: %d %s", rec.Code, rec.Body)
	}
	repo := decode(t, rec)["repository"].(map[string]any)
	if repo["auto_approve"] != false || repo["auto_merge"] != false ||
		repo["auto_fix"] != false {
		t.Fatalf("toggles not disabled: %v", repo)
	}
	// Paid plan can enable all three.
	store.repos[0].InstallationID = "inst-2" // paid installation
	rec = patchRequest(h, "repo-1",
		`{"auto_fix":true,"auto_approve":true,"auto_merge":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable autonomy toggles on paid: %d %s", rec.Code, rec.Body)
	}
	repo = decode(t, rec)["repository"].(map[string]any)
	if repo["auto_fix"] != true || repo["auto_approve"] != true ||
		repo["auto_merge"] != true {
		t.Fatalf("paid toggles not enabled: %v", repo)
	}
}
