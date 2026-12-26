package dashboard

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/url"
	"time"
)

// authorizeURL is GitHub's user-authorization endpoint. For a GitHub
// App this grants the app's own permissions; no scope parameter is
// sent (scopes belong to OAuth Apps).
const authorizeURL = "https://github.com/login/oauth/authorize"

// validReturnTo is the post-login redirect allowlist: exact paths
// only, never absolute or protocol-relative URLs, so the callback
// cannot be turned into an open redirect. Dashboard paths land on
// the website origin; the exact "/console" sentinel lands on the
// Niuna Console origin (see postLoginRedirect).
func validReturnTo(path string) bool {
	switch path {
	case "/", "/dashboard", "/dashboard/repositories",
		"/dashboard/billing", "/dashboard/settings", "/console":
		return true
	}
	return false
}

// postLoginRedirect maps a validated return_to to its absolute
// target. Only the exact "/console" value crosses to the console
// origin; every other allowlisted path stays on the website.
func (h *handler) postLoginRedirect(returnTo string) string {
	if returnTo == "/console" && h.consoleOrigin != "" {
		return h.consoleOrigin + "/"
	}
	if returnTo == "/console" {
		// Console origin not configured: fail closed to the
		// website dashboard instead of redirecting anywhere else.
		return h.webBaseURL + "/dashboard"
	}
	return h.webBaseURL + returnTo
}

func (h *handler) redirectURI() string {
	return h.apiBaseURL + "/api/v1/auth/github/callback"
}

// authStart begins GitHub sign-in: it sets the CSRF state cookie
// (and the validated return path) and redirects to GitHub. When
// OAuth credentials are not configured yet it answers 503 JSON so
// the deployment degrades gracefully until the owner sets them.
func (h *handler) authStart(w http.ResponseWriter, r *http.Request) {
	if !h.authConfigured || h.github == nil || h.store == nil {
		writeNotConfigured(w)
		return
	}
	returnTo := r.URL.Query().Get("return_to")
	if returnTo == "" {
		returnTo = "/dashboard"
	}
	if !validReturnTo(returnTo) {
		writeError(w, http.StatusBadRequest, "invalid_return_to",
			"return_to must be a dashboard path or /console")
		return
	}
	if returnTo == "/console" && h.consoleOrigin == "" {
		writeNotConfigured(w)
		return
	}
	state, err := randomToken()
	if err != nil {
		h.writeInternal(w, "generate oauth state", err)
		return
	}
	h.setAuthCookie(w, stateCookieName, state, 10*time.Minute)
	h.setAuthCookie(w, returnCookieName, returnTo, 10*time.Minute)
	// Referral / creator-invite attribution codes ride the same
	// short-lived cookie channel as state/return_to. Invalid
	// shapes are dropped here; validity (known code, not self,
	// not expired/redeemed) is decided at the callback, and a bad
	// code never blocks sign-in.
	if ref := normalizeReferralCode(r.URL.Query().Get("ref")); ref != "" {
		h.setAuthCookie(w, refCookieName, ref, 10*time.Minute)
	}
	if invite := normalizeInviteCode(r.URL.Query().Get("invite")); invite != "" {
		h.setAuthCookie(w, inviteCookieName, invite, 10*time.Minute)
	}

	authorize := authorizeURL + "?" + url.Values{
		"client_id":    {h.clientID},
		"redirect_uri": {h.redirectURI()},
		"state":        {state},
	}.Encode()
	http.Redirect(w, r, authorize, http.StatusFound)
}

// authCallback completes sign-in. Browser-facing failures redirect
// back to the dashboard with an auth_error code the sign-in prompt
// renders; nothing sensitive (code, token, state) is ever logged.
func (h *handler) authCallback(w http.ResponseWriter, r *http.Request) {
	if !h.authConfigured || h.github == nil || h.store == nil {
		writeNotConfigured(w)
		return
	}
	returnTo := "/dashboard"
	if cookie, err := r.Cookie(returnCookieName); err == nil &&
		validReturnTo(cookie.Value) {
		returnTo = cookie.Value
	}
	// State cookies are single-use whatever happens next.
	h.clearAuthCookie(w, stateCookieName)
	h.clearAuthCookie(w, returnCookieName)
	h.clearAuthCookie(w, refCookieName)
	h.clearAuthCookie(w, inviteCookieName)

	fail := func(code string) {
		target := h.webBaseURL + "/dashboard?auth_error=" + url.QueryEscape(code)
		if returnTo == "/console" && h.consoleOrigin != "" {
			target = h.consoleOrigin + "/?auth_error=" + url.QueryEscape(code)
		}
		http.Redirect(w, r, target, http.StatusFound)
	}

	query := r.URL.Query()
	if query.Get("error") != "" {
		// The user declined on GitHub (access_denied) or GitHub
		// rejected the request; either way, no session.
		fail("access_denied")
		return
	}
	stateCookie, err := r.Cookie(stateCookieName)
	if err != nil || stateCookie.Value == "" ||
		subtle.ConstantTimeCompare(
			[]byte(stateCookie.Value), []byte(query.Get("state"))) != 1 {
		fail("invalid_state")
		return
	}
	code := query.Get("code")
	if code == "" {
		fail("missing_code")
		return
	}

	ctx := r.Context()
	token, err := h.github.ExchangeCode(ctx, code, h.redirectURI())
	if err != nil {
		h.logger.Warn("github oauth code exchange failed", "error", err)
		fail("github_sign_in_failed")
		return
	}
	// The user token lives only for these two calls. It is never
	// stored, logged, or returned; installation ownership is what
	// persists (user_installations, refreshed every login).
	ghUser, err := h.github.FetchUser(ctx, token)
	if err != nil {
		h.logger.Warn("github oauth user fetch failed", "error", err)
		fail("github_sign_in_failed")
		return
	}
	installs, err := h.github.FetchUserInstallations(ctx, token)
	if err != nil {
		h.logger.Warn("github oauth installations fetch failed", "error", err)
		fail("github_sign_in_failed")
		return
	}

	user, err := h.store.UpsertUser(ctx, ghUser)
	if err != nil {
		h.writeInternal(w, "upsert user at login", err)
		return
	}
	if user.Status != "active" {
		fail("account_not_active")
		return
	}
	// Referral/invite attribution (2026-12-26): best-effort, a
	// bad or stale code never fails sign-in. The store decides
	// validity (unknown/self/already-referred/already-active
	// referrals and dead invites are silent no-ops).
	if cookie, err := r.Cookie(refCookieName); err == nil {
		if ref := normalizeReferralCode(cookie.Value); ref != "" {
			if err := h.store.AttributeReferral(ctx, user.ID, ref); err != nil {
				h.logger.Warn("referral attribution failed", "error", err)
			}
		}
	}
	if cookie, err := r.Cookie(inviteCookieName); err == nil {
		if invite := normalizeInviteCode(cookie.Value); invite != "" {
			if err := h.store.SetPendingInvite(ctx, user.ID, invite); err != nil {
				h.logger.Warn("set pending invite failed", "error", err)
			}
		}
	}
	if err := h.store.RefreshUserInstallations(ctx, user, installs); err != nil {
		h.writeInternal(w, "refresh user installations at login", err)
		return
	}
	// Redeem a pending invite immediately when the user already
	// has a personal installation; otherwise it stays pending
	// until the dashboard reconcile sees one.
	if err := h.store.RedeemPendingInvite(ctx, user.ID); err != nil {
		h.logger.Warn("pending invite redemption failed", "error", err)
	}

	sessionToken, err := randomToken()
	if err != nil {
		h.writeInternal(w, "generate session token", err)
		return
	}
	expiresAt := h.now().Add(SessionLifetime)
	if err := h.store.CreateSession(ctx, user.ID, hashToken(sessionToken), expiresAt); err != nil {
		h.writeInternal(w, "create session at login", err)
		return
	}
	http.SetCookie(w, h.sessionCookie(sessionToken, expiresAt))
	h.logger.Info("dashboard sign-in completed",
		"user_id", user.ID, "login", user.Login,
		"installations", len(installs))
	http.Redirect(w, r, h.postLoginRedirect(returnTo), http.StatusFound)
}

// logout deletes the session row and clears the cookie. It runs
// behind the session + CSRF middleware.
func (h *handler) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(SessionCookieName); err == nil && cookie.Value != "" {
		if err := h.store.DeleteSession(r.Context(), hashToken(cookie.Value)); err != nil {
			h.writeInternal(w, "delete session at logout", err)
			return
		}
	}
	expired := h.sessionCookie("", h.now().Add(-time.Hour))
	expired.MaxAge = -1
	http.SetCookie(w, expired)
	writeJSON(w, http.StatusOK, map[string]any{"status": "signed_out"})
}

// me returns the signed-in user and their installations; the
// dashboard shell uses it for the account chip and switcher.
func (h *handler) me(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r.Context())
	installations, err := h.store.ListUserInstallations(r.Context(), user.ID)
	if err != nil {
		h.writeInternal(w, "list installations for /me", err)
		return
	}
	now := h.now()
	for i := range installations {
		installations[i].EffectivePlan = installations[i].EffectivePlanAt(now)
	}
	body := map[string]any{
		"user":          user,
		"installations": nonNilInstallations(installations),
	}
	// Admin SPA gate state, best-effort: omitted (not an error) if
	// the admin store is unconfigured or migration 20261225000009
	// has not landed yet, so /me never breaks for regular users.
	if user.IsAdmin && h.adminStore != nil {
		if cookie, err := r.Cookie(SessionCookieName); err == nil {
			if session, err := h.adminStore.AdminSessionByHash(
				r.Context(), hashToken(cookie.Value)); err == nil {
				body["totp_enabled"] = session.TOTPEnabled
				body["totp_enrolled"] = session.TOTPEnabled
				body["elevated"] = session.Elevated(h.now())
				body["elevated_until"] = session.ElevatedUntil
			}
		}
	}
	writeJSON(w, http.StatusOK, body)
}

// --- cookies and tokens ---

func (h *handler) sessionCookie(value string, expires time.Time) *http.Cookie {
	return &http.Cookie{
		Name:     SessionCookieName,
		Value:    value,
		Path:     "/",
		Domain:   h.cookieDomain,
		Expires:  expires,
		MaxAge:   int(SessionLifetime.Seconds()),
		HttpOnly: true,
		Secure:   h.secureCookies,
		SameSite: http.SameSiteLaxMode,
	}
}

// setAuthCookie sets a short-lived OAuth flow cookie. Path is
// scoped to the auth routes; SameSite=Lax still sends it on the
// top-level GET redirect back from GitHub, which the state check
// depends on.
func (h *handler) setAuthCookie(w http.ResponseWriter, name, value string, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/api/v1/auth/github",
		Domain:   h.cookieDomain,
		Expires:  h.now().Add(ttl),
		MaxAge:   int(ttl.Seconds()),
		HttpOnly: true,
		Secure:   h.secureCookies,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *handler) clearAuthCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     "/api/v1/auth/github",
		Domain:   h.cookieDomain,
		Expires:  h.now().Add(-time.Hour),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.secureCookies,
		SameSite: http.SameSiteLaxMode,
	})
}

// randomToken returns 32 random bytes, base64url-encoded.
func randomToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// hashToken is the stored form of a session token: SHA-256 hex.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func nonNilInstallations(installations []Installation) []Installation {
	if installations == nil {
		return []Installation{}
	}
	return installations
}
