package dashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/secretbox"
)

// --- fake admin store ---

type fakeAdminStore struct {
	session       AdminSession
	installations map[string]*AdminInstallation
	users         map[string]*AdminUser
	models        []AdminModel
	totp          TOTPState
	recovery      map[string]bool // hash -> used
	audit         []string
	nextModelID   int
	invites       map[string]*CreatorInvite
	inviteHashes  map[string]bool
	nextInviteID  int
}

const (
	adminUserID = "11111111-1111-1111-1111-111111111111"
	adminInstID = "22222222-2222-2222-2222-222222222222"
	adminModel1 = "33333333-3333-3333-3333-333333333333"
	adminModel2 = "44444444-4444-4444-4444-444444444444"
	otherUserID = "55555555-5555-5555-5555-555555555555"
)

func newFakeAdminStore() *fakeAdminStore {
	return &fakeAdminStore{
		session: AdminSession{
			User: User{ID: adminUserID, GitHubUserID: 1001,
				Login: "octo", Status: "active", IsAdmin: true},
			IsAdmin:   true,
			TokenHash: hashToken("good-token"),
		},
		installations: map[string]*AdminInstallation{
			adminInstID: {
				ID: adminInstID, GitHubInstallationID: 2001,
				AccountLogin: "octo", AccountType: "user",
				Plan: "free", Status: "active",
			},
		},
		users: map[string]*AdminUser{
			adminUserID: {ID: adminUserID, Login: "octo",
				IsAdmin: true, Status: "active"},
			otherUserID: {ID: otherUserID, Login: "someone",
				Status: "active"},
		},
		recovery:     map[string]bool{},
		nextModelID:  1,
		invites:      map[string]*CreatorInvite{},
		inviteHashes: map[string]bool{},
		nextInviteID: 1,
	}
}

func (f *fakeAdminStore) AdminSessionByHash(_ context.Context, tokenHash string) (AdminSession, error) {
	if tokenHash != f.session.TokenHash {
		return AdminSession{}, ErrNotFound
	}
	return f.session, nil
}

func (f *fakeAdminStore) Overview(_ context.Context, now time.Time) (AdminOverview, error) {
	var o AdminOverview
	o.GeneratedAt = now
	o.Health.Database = "ok"
	o.Installations.Total = len(f.installations)
	o.ReviewsSeries = []ReviewsDay{}
	o.RecentActivity = []AuditEntry{}
	o.RecentReviews = []AdminRecentReview{}
	return o, nil
}

func (f *fakeAdminStore) ListInstallations(_ context.Context, filter AdminListFilter) ([]AdminInstallation, int, error) {
	items := []AdminInstallation{}
	for _, inst := range f.installations {
		if filter.Status == "" || inst.Status == filter.Status {
			items = append(items, *inst)
		}
	}
	return items, len(items), nil
}

func (f *fakeAdminStore) InstallationDetail(_ context.Context, id string, _ time.Time) (AdminInstallationDetail, error) {
	inst, ok := f.installations[id]
	if !ok {
		return AdminInstallationDetail{}, ErrNotFound
	}
	return AdminInstallationDetail{
		Installation: *inst,
		Repositories: []AdminRepository{},
	}, nil
}

func (f *fakeAdminStore) SetInstallationBlocked(_ context.Context, _, id string, blocked bool) (AdminInstallation, error) {
	inst, ok := f.installations[id]
	if !ok {
		return AdminInstallation{}, ErrNotFound
	}
	target := "active"
	action := "installation_unblocked"
	if blocked {
		target = "blocked"
		action = "installation_blocked"
	}
	if inst.Status != target {
		allowed := (blocked && (inst.Status == "active" || inst.Status == "suspended")) ||
			(!blocked && inst.Status == "blocked")
		if !allowed {
			return AdminInstallation{}, ErrConflict
		}
		inst.Status = target
		f.audit = append(f.audit, action)
	}
	return *inst, nil
}

func (f *fakeAdminStore) ListUsers(_ context.Context, _ AdminListFilter) ([]AdminUser, int, error) {
	items := []AdminUser{}
	for _, user := range f.users {
		items = append(items, *user)
	}
	return items, len(items), nil
}

func (f *fakeAdminStore) SetUserBlocked(_ context.Context, _, id string, blocked bool) (AdminUser, error) {
	user, ok := f.users[id]
	if !ok {
		return AdminUser{}, ErrNotFound
	}
	target := "active"
	action := "user_unblocked"
	if blocked {
		target = "blocked"
		action = "user_blocked"
	}
	if user.Status != target {
		allowed := (blocked && user.Status == "active") ||
			(!blocked && user.Status == "blocked")
		if !allowed {
			return AdminUser{}, ErrConflict
		}
		user.Status = target
		f.audit = append(f.audit, action)
	}
	return *user, nil
}

func (f *fakeAdminStore) BillingSummary(_ context.Context, now time.Time) (AdminBilling, error) {
	var b AdminBilling
	b.Currency = "USD"
	b.GeneratedAt = now
	b.Subscriptions.ByStatus = map[string]int{"active": 1}
	b.Subscriptions.ByPlan = map[string]int{"paid": 1}
	b.InstallationsByPlan = map[string]int{"free": 1, "paid": 1}
	b.PaidActiveInstallations = 1
	b.MRRCents = ProPriceCents
	b.RecentOrders = []AdminOrder{}
	return b, nil
}

func (f *fakeAdminStore) ListModels(_ context.Context) ([]AdminModel, error) {
	return append([]AdminModel{}, f.models...), nil
}

func (f *fakeAdminStore) CreateModel(_ context.Context, _ string, in ModelInput) (AdminModel, error) {
	priority := 10
	if in.Priority != nil {
		priority = *in.Priority
	} else {
		for _, m := range f.models {
			if m.Tier == in.Tier && m.Priority >= priority {
				priority = m.Priority + 10
			}
		}
	}
	model := AdminModel{
		ID:   fmt.Sprintf("66666666-6666-6666-6666-%012d", f.nextModelID),
		Tier: in.Tier, Label: in.Label, BaseURL: in.BaseURL,
		Model: in.Model, KeySet: len(in.APIKeyEncrypted) > 0,
		Priority: priority, Enabled: in.Enabled,
		Temperature: in.Temperature, MaxOutputTokens: in.MaxOutputTokens,
		TimeoutSeconds: in.TimeoutSeconds,
	}
	f.nextModelID++
	f.models = append(f.models, model)
	f.audit = append(f.audit, "llm_model_created")
	return model, nil
}

func (f *fakeAdminStore) UpdateModel(_ context.Context, _, id string, patch ModelPatch) (AdminModel, error) {
	for i := range f.models {
		if f.models[i].ID != id {
			continue
		}
		m := &f.models[i]
		if patch.Tier != nil {
			m.Tier = *patch.Tier
		}
		if patch.Label != nil {
			m.Label = *patch.Label
		}
		if patch.BaseURL != nil {
			m.BaseURL = *patch.BaseURL
		}
		if patch.Model != nil {
			m.Model = *patch.Model
		}
		if patch.Priority != nil {
			m.Priority = *patch.Priority
		}
		if patch.Enabled != nil {
			m.Enabled = *patch.Enabled
		}
		if patch.Temperature != nil {
			m.Temperature = *patch.Temperature
		}
		if patch.MaxOutputTokens != nil {
			m.MaxOutputTokens = *patch.MaxOutputTokens
		}
		if patch.TimeoutSeconds != nil {
			m.TimeoutSeconds = *patch.TimeoutSeconds
		}
		f.audit = append(f.audit, "llm_model_updated")
		return *m, nil
	}
	return AdminModel{}, ErrNotFound
}

func (f *fakeAdminStore) DeleteModel(_ context.Context, _, id string) error {
	for i := range f.models {
		if f.models[i].ID == id {
			f.models = append(f.models[:i], f.models[i+1:]...)
			f.audit = append(f.audit, "llm_model_deleted")
			return nil
		}
	}
	return ErrNotFound
}

func (f *fakeAdminStore) ReorderModels(_ context.Context, _, tier string, ids []string) ([]AdminModel, error) {
	byID := map[string]AdminModel{}
	count := 0
	for _, m := range f.models {
		if m.Tier == tier {
			byID[m.ID] = m
			count++
		}
	}
	if count != len(ids) {
		return nil, ErrConflict
	}
	ordered := []AdminModel{}
	for i, id := range ids {
		m, ok := byID[id]
		if !ok {
			return nil, ErrConflict
		}
		m.Priority = (i + 1) * 10
		ordered = append(ordered, m)
	}
	for i := range f.models {
		for _, m := range ordered {
			if f.models[i].ID == m.ID {
				f.models[i].Priority = m.Priority
			}
		}
	}
	f.audit = append(f.audit, "llm_models_reordered")
	return ordered, nil
}

func (f *fakeAdminStore) LoadTOTP(_ context.Context, _ string) (TOTPState, error) {
	return f.totp, nil
}

func (f *fakeAdminStore) SetPendingTOTP(_ context.Context, _ string, secretEncrypted []byte) error {
	f.totp.PendingSecretEncrypted = secretEncrypted
	f.audit = append(f.audit, "totp_enrollment_started")
	return nil
}

func (f *fakeAdminStore) RecordTOTPFailure(_ context.Context, _ string, now time.Time) (int, *time.Time, error) {
	f.totp.FailedAttempts++
	if f.totp.FailedAttempts >= totpMaxFailures {
		locked := now.Add(totpLockout)
		f.totp.LockedUntil = &locked
	}
	return f.totp.FailedAttempts, f.totp.LockedUntil, nil
}

func (f *fakeAdminStore) ApplyTOTPSuccess(_ context.Context, in TOTPSuccess) error {
	if in.ConsumeRecoveryHash != "" {
		used, ok := f.recovery[in.ConsumeRecoveryHash]
		if !ok || used {
			return ErrNotFound
		}
		f.recovery[in.ConsumeRecoveryHash] = true
	}
	if in.PromotePending {
		if len(f.totp.PendingSecretEncrypted) == 0 {
			return ErrConflict
		}
		f.totp.ActiveSecretEncrypted = f.totp.PendingSecretEncrypted
		now := in.ElevatedUntil.Add(-AdminElevationLifetime)
		f.totp.EnabledAt = &now
		f.session.TOTPEnabled = true
		f.recovery = map[string]bool{}
		for _, hash := range in.RecoveryCodeHashes {
			f.recovery[hash] = false
		}
		f.audit = append(f.audit, "totp_enrolled")
	}
	f.totp.PendingSecretEncrypted = nil
	if in.Step != nil {
		f.totp.LastUsedStep = in.Step
	}
	f.totp.FailedAttempts = 0
	f.totp.LockedUntil = nil
	elevated := in.ElevatedUntil
	f.session.ElevatedUntil = &elevated
	return nil
}

func (f *fakeAdminStore) RecoveryCodesRemaining(_ context.Context, _ string) (int, error) {
	remaining := 0
	for _, used := range f.recovery {
		if !used {
			remaining++
		}
	}
	return remaining, nil
}

func (f *fakeAdminStore) GiftInstallation(_ context.Context, actorID,
	id string, days int, reason string, now time.Time) (
	AdminInstallation, ProGrant, error) {
	inst, ok := f.installations[id]
	if !ok {
		return AdminInstallation{}, ProGrant{}, ErrNotFound
	}
	if inst.Status == "uninstalled" {
		return AdminInstallation{}, ProGrant{}, ErrConflict
	}
	starts := now
	if inst.GrantEndsAt != nil && inst.GrantEndsAt.After(now) {
		starts = *inst.GrantEndsAt
	}
	ends := starts.Add(time.Duration(days) * 24 * time.Hour)
	inst.GrantEndsAt = &ends
	inst.GrantActive = true
	inst.EffectivePlan = "paid"
	f.audit = append(f.audit, "pro_gift_granted")
	return *inst, ProGrant{
		ID: "grant-1", InstallationID: id, Source: "admin_gift",
		StartsAt: starts, EndsAt: ends, Reason: &reason,
		CreatedBy: &actorID, CreatedAt: now,
	}, nil
}

func (f *fakeAdminStore) RevokeInstallationGift(_ context.Context, _,
	id, _ string, _ time.Time) (AdminInstallation, int, error) {
	inst, ok := f.installations[id]
	if !ok {
		return AdminInstallation{}, 0, ErrNotFound
	}
	revoked := 0
	if inst.GrantActive {
		revoked = 1
	}
	inst.GrantEndsAt = nil
	inst.GrantActive = false
	inst.EffectivePlan = inst.Plan
	f.audit = append(f.audit, "pro_gift_revoked")
	return *inst, revoked, nil
}

func (f *fakeAdminStore) ListInvites(_ context.Context,
	now time.Time) ([]CreatorInvite, error) {
	invites := []CreatorInvite{}
	for _, inv := range f.invites {
		copy := *inv
		copy.statusAt(now)
		invites = append(invites, copy)
	}
	return invites, nil
}

func (f *fakeAdminStore) CreateInvite(_ context.Context, actorID,
	label, codeHash string, expiresAt, now time.Time) (CreatorInvite, error) {
	if f.inviteHashes[codeHash] {
		return CreatorInvite{}, ErrConflict
	}
	f.inviteHashes[codeHash] = true
	id := fmt.Sprintf("66666666-6666-6666-6666-%012d", f.nextInviteID)
	f.nextInviteID++
	inv := &CreatorInvite{
		ID: id, Label: label, ExpiresAt: expiresAt,
		CreatedBy: &actorID, CreatedAt: now,
	}
	inv.statusAt(now)
	f.invites[id] = inv
	f.audit = append(f.audit, "creator_invite_created")
	return *inv, nil
}

func (f *fakeAdminStore) RevokeInvite(_ context.Context, _,
	id string, now time.Time) (CreatorInvite, error) {
	inv, ok := f.invites[id]
	if !ok {
		return CreatorInvite{}, ErrNotFound
	}
	if inv.RedeemedAt != nil {
		return CreatorInvite{}, ErrConflict
	}
	if inv.RevokedAt == nil {
		revoked := now
		inv.RevokedAt = &revoked
		f.audit = append(f.audit, "creator_invite_revoked")
	}
	copy := *inv
	copy.statusAt(now)
	return copy, nil
}

// --- handler fixture ---

var adminTestNow = time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)

func adminHandler(t *testing.T, admin *fakeAdminStore) (http.Handler, *secretbox.Box) {
	t.Helper()
	box, err := secretbox.NewBox(make([]byte, 32))
	if err != nil {
		t.Fatalf("secret box: %v", err)
	}
	store := newFakeStore()
	store.user.ID = adminUserID
	store.user.IsAdmin = admin.session.IsAdmin
	h := New(Options{
		Store:          store,
		AdminStore:     admin,
		SecretBox:      box,
		WebBaseURL:     "https://niuna.rexio.pro",
		APIBaseURL:     "https://niuna-api.rexio.pro",
		AllowedOrigins: []string{"https://console.example.com"},
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:            func() time.Time { return adminTestNow },
	})
	return h, box
}

func adminAuthed(req *http.Request) {
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-token"})
	req.Header.Set("Origin", "https://console.example.com")
}

func adminMutate(req *http.Request) {
	adminAuthed(req)
	req.Header.Set(csrfHeader, csrfHeaderValue)
	req.Header.Set("Content-Type", "application/json")
}

func errorCode(t *testing.T, body map[string]any) string {
	t.Helper()
	errObj, _ := body["error"].(map[string]any)
	code, _ := errObj["code"].(string)
	return code
}

// --- TOTP unit tests ---

func TestTOTPCodeMatchesRFC6238Vectors(t *testing.T) {
	secret := []byte("12345678901234567890")
	// RFC 6238 Appendix B (SHA-1, 8 digits): t=59 -> 94287082,
	// t=1111111109 -> 07081804. Six-digit codes are the low digits.
	if got := totpCode(secret, 1); got != "287082" {
		t.Fatalf("step 1 code = %s, want 287082", got)
	}
	if got := totpCode(secret, 1111111109/30); got != "081804" {
		t.Fatalf("t=1111111109 code = %s, want 081804", got)
	}
}

func TestVerifyTOTPCodeWindowAndReplay(t *testing.T) {
	secret := []byte("12345678901234567890")
	now := time.Unix(59, 0).UTC() // step 1
	code := totpCode(secret, 1)
	step, ok := verifyTOTPCode(secret, code, now, nil)
	if !ok || step != 1 {
		t.Fatalf("valid code rejected: step=%d ok=%v", step, ok)
	}
	// ±1 window: previous and next step codes also verify.
	if _, ok := verifyTOTPCode(secret, totpCode(secret, 0), now, nil); !ok {
		t.Fatal("previous-step code rejected")
	}
	if _, ok := verifyTOTPCode(secret, totpCode(secret, 2), now, nil); !ok {
		t.Fatal("next-step code rejected")
	}
	if _, ok := verifyTOTPCode(secret, totpCode(secret, 3), now, nil); ok {
		t.Fatal("code two steps ahead accepted")
	}
	// Replay: the same step at or before lastUsedStep never matches.
	last := int64(1)
	if _, ok := verifyTOTPCode(secret, code, now, &last); ok {
		t.Fatal("replayed code accepted")
	}
	if _, ok := verifyTOTPCode(secret, totpCode(secret, 0), now, &last); ok {
		t.Fatal("older code accepted after newer one")
	}
	for _, bad := range []string{"", "12345", "1234567", "abcdef", "28 7082"} {
		if _, ok := verifyTOTPCode(secret, bad, now, nil); ok {
			t.Fatalf("malformed code %q accepted", bad)
		}
	}
}

func TestRecoveryCodeHashNormalization(t *testing.T) {
	if recoveryCodeHash("abcd-efgh-jkmn") != recoveryCodeHash("ABCDEFGHJKMN") {
		t.Fatal("recovery code normalization mismatch")
	}
	codes, hashes, err := generateRecoveryCodes(recoveryCodeCount)
	if err != nil {
		t.Fatalf("generate recovery codes: %v", err)
	}
	if len(codes) != 8 || len(hashes) != 8 {
		t.Fatalf("expected 8 codes/hashes, got %d/%d", len(codes), len(hashes))
	}
	for i, code := range codes {
		if !looksLikeRecoveryCode(code) {
			t.Fatalf("code %q not recognized as recovery code", code)
		}
		if hashes[i] != recoveryCodeHash(code) {
			t.Fatalf("hash mismatch for %q", code)
		}
	}
	if looksLikeRecoveryCode("287082") {
		t.Fatal("6-digit code mistaken for recovery code")
	}
}

func TestPolarFeeCents(t *testing.T) {
	if got := PolarFeeCents(ProPriceCents); got != 95 {
		t.Fatalf("Polar fee on $9 = %d cents, want 95", got)
	}
}

// --- authorization ---

func TestAdminRequiresSessionAndAdminFlag(t *testing.T) {
	admin := newFakeAdminStore()
	h, _ := adminHandler(t, admin)

	rec := request(t, h, http.MethodGet, "/api/v1/admin/overview", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated overview = %d, want 401", rec.Code)
	}

	admin.session.IsAdmin = false
	rec = request(t, h, http.MethodGet, "/api/v1/admin/overview", "", adminAuthed)
	if rec.Code != http.StatusForbidden || errorCode(t, decode(t, rec)) != "forbidden" {
		t.Fatalf("non-admin overview = %d, want 403 forbidden", rec.Code)
	}

	admin.session.IsAdmin = true
	rec = request(t, h, http.MethodGet, "/api/v1/admin/overview", "", adminAuthed)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin overview (no TOTP yet) = %d, want 200", rec.Code)
	}
	body := decode(t, rec)
	for _, key := range []string{"installations", "active_repositories",
		"users", "reviews", "plans", "reviews_series",
		"recent_activity", "recent_reviews", "health"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("overview missing %q: %v", key, body)
		}
	}
}

func TestAdminRequiresElevationAfterTOTPEnabled(t *testing.T) {
	admin := newFakeAdminStore()
	admin.session.TOTPEnabled = true
	h, _ := adminHandler(t, admin)

	rec := request(t, h, http.MethodGet, "/api/v1/admin/overview", "", adminAuthed)
	if rec.Code != http.StatusForbidden ||
		errorCode(t, decode(t, rec)) != "totp_required" {
		t.Fatalf("unelevated overview = %d, want 403 totp_required", rec.Code)
	}
	// /admin/me and TOTP status stay reachable so the SPA can prompt.
	rec = request(t, h, http.MethodGet, "/api/v1/admin/me", "", adminAuthed)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin me unelevated = %d, want 200", rec.Code)
	}
	body := decode(t, rec)
	if body["totp_enabled"] != true || body["elevated"] != false {
		t.Fatalf("admin me shape wrong: %v", body)
	}

	elevated := adminTestNow.Add(time.Hour)
	admin.session.ElevatedUntil = &elevated
	rec = request(t, h, http.MethodGet, "/api/v1/admin/overview", "", adminAuthed)
	if rec.Code != http.StatusOK {
		t.Fatalf("elevated overview = %d, want 200", rec.Code)
	}
}

// --- TOTP flow ---

func enrollAndCode(t *testing.T, h http.Handler, admin *fakeAdminStore, box *secretbox.Box) (map[string]any, string) {
	t.Helper()
	rec := request(t, h, http.MethodPost, "/api/v1/admin/totp/enroll", "", adminMutate)
	if rec.Code != http.StatusOK {
		t.Fatalf("enroll = %d: %s", rec.Code, rec.Body.String())
	}
	body := decode(t, rec)
	if body["secret"] == "" || !strings.HasPrefix(
		fmt.Sprint(body["otpauth_uri"]), "otpauth://totp/") {
		t.Fatalf("enroll shape wrong: %v", body)
	}
	plaintext, err := box.Decrypt(admin.totp.PendingSecretEncrypted)
	if err != nil {
		t.Fatalf("decrypt pending secret: %v", err)
	}
	return body, totpCode([]byte(plaintext), totpStep(adminTestNow))
}

func TestTOTPEnrollVerifyReplayAndRecovery(t *testing.T) {
	admin := newFakeAdminStore()
	h, box := adminHandler(t, admin)

	_, code := enrollAndCode(t, h, admin, box)
	rec := request(t, h, http.MethodPost, "/api/v1/admin/totp/verify",
		`{"code":"`+code+`"}`, adminMutate)
	if rec.Code != http.StatusOK {
		t.Fatalf("verify enrollment = %d: %s", rec.Code, rec.Body.String())
	}
	body := decode(t, rec)
	codes, _ := body["recovery_codes"].([]any)
	if body["enrolled"] != true || len(codes) != 8 {
		t.Fatalf("enrollment response wrong: %v", body)
	}
	if !admin.session.TOTPEnabled || admin.session.ElevatedUntil == nil {
		t.Fatal("session not enabled/elevated after enrollment")
	}

	// Replay of the same code is rejected.
	rec = request(t, h, http.MethodPost, "/api/v1/admin/totp/verify",
		`{"code":"`+code+`"}`, adminMutate)
	if rec.Code != http.StatusUnauthorized ||
		errorCode(t, decode(t, rec)) != "invalid_totp_code" {
		t.Fatalf("replayed code = %d, want 401 invalid_totp_code", rec.Code)
	}

	// A recovery code elevates once, then is spent.
	recovery := fmt.Sprint(codes[0])
	admin.session.ElevatedUntil = nil
	rec = request(t, h, http.MethodPost, "/api/v1/admin/totp/verify",
		`{"code":"`+recovery+`"}`, adminMutate)
	if rec.Code != http.StatusOK {
		t.Fatalf("recovery verify = %d: %s", rec.Code, rec.Body.String())
	}
	admin.session.ElevatedUntil = nil
	rec = request(t, h, http.MethodPost, "/api/v1/admin/totp/verify",
		`{"code":"`+recovery+`"}`, adminMutate)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("reused recovery code = %d, want 401", rec.Code)
	}
}

func TestTOTPLockoutAfterFiveFailures(t *testing.T) {
	admin := newFakeAdminStore()
	h, box := adminHandler(t, admin)
	_, code := enrollAndCode(t, h, admin, box)
	rec := request(t, h, http.MethodPost, "/api/v1/admin/totp/verify",
		`{"code":"`+code+`"}`, adminMutate)
	if rec.Code != http.StatusOK {
		t.Fatalf("enroll verify = %d", rec.Code)
	}

	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	for i := 1; i <= totpMaxFailures; i++ {
		rec = request(t, h, http.MethodPost, "/api/v1/admin/totp/verify",
			`{"code":"`+wrong+`"}`, adminMutate)
		if i < totpMaxFailures && rec.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d = %d, want 401", i, rec.Code)
		}
	}
	if rec.Code != http.StatusTooManyRequests ||
		errorCode(t, decode(t, rec)) != "totp_locked" {
		t.Fatalf("fifth failure = %d, want 429 totp_locked", rec.Code)
	}
	// Even the correct next-step code is refused while locked.
	plaintext, err := box.Decrypt(admin.totp.ActiveSecretEncrypted)
	if err != nil {
		t.Fatalf("decrypt active secret: %v", err)
	}
	nextCode := totpCode([]byte(plaintext), totpStep(adminTestNow)+1)
	rec = request(t, h, http.MethodPost, "/api/v1/admin/totp/verify",
		`{"code":"`+nextCode+`"}`, adminMutate)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("correct code while locked = %d, want 429", rec.Code)
	}
}

func TestTOTPReenrollRequiresElevation(t *testing.T) {
	admin := newFakeAdminStore()
	admin.session.TOTPEnabled = true
	h, _ := adminHandler(t, admin)
	rec := request(t, h, http.MethodPost, "/api/v1/admin/totp/enroll", "", adminMutate)
	if rec.Code != http.StatusForbidden ||
		errorCode(t, decode(t, rec)) != "totp_required" {
		t.Fatalf("unelevated re-enroll = %d, want 403 totp_required", rec.Code)
	}
}

// --- models ---

func TestAdminModelCRUDNeverReturnsKey(t *testing.T) {
	admin := newFakeAdminStore()
	h, _ := adminHandler(t, admin)
	const apiKey = "sk-test-secret-value-123"

	rec := request(t, h, http.MethodPost, "/api/v1/admin/models",
		`{"tier":"free","label":"Cheap","base_url":"https://ai.example.com/v1",`+
			`"model":"model-a","api_key":"`+apiKey+`"}`, adminMutate)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create model = %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), apiKey) ||
		strings.Contains(rec.Body.String(), `"api_key"`) {
		t.Fatalf("create response leaked the key: %s", rec.Body.String())
	}
	body := decode(t, rec)
	model, _ := body["model"].(map[string]any)
	if model["key_set"] != true || model["priority"] != float64(10) {
		t.Fatalf("created model shape wrong: %v", model)
	}
	modelID := fmt.Sprint(model["id"])

	rec = request(t, h, http.MethodGet, "/api/v1/admin/models", "", adminAuthed)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), apiKey) {
		t.Fatalf("list models leaked or failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = request(t, h, http.MethodPatch, "/api/v1/admin/models/"+modelID,
		`{"label":"Cheaper","api_key":"sk-rotated-secret"}`, adminMutate)
	if rec.Code != http.StatusOK ||
		strings.Contains(rec.Body.String(), "sk-rotated-secret") {
		t.Fatalf("patch model = %d: %s", rec.Code, rec.Body.String())
	}

	// Second model + reorder.
	rec = request(t, h, http.MethodPost, "/api/v1/admin/models",
		`{"tier":"free","label":"Backup","base_url":"https://ai.example.com/v1",`+
			`"model":"model-b","api_key":"`+apiKey+`"}`, adminMutate)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create second model = %d", rec.Code)
	}
	secondID := fmt.Sprint(decode(t, rec)["model"].(map[string]any)["id"])
	rec = request(t, h, http.MethodPost, "/api/v1/admin/models/reorder",
		`{"tier":"free","ids":["`+secondID+`","`+modelID+`"]}`, adminMutate)
	if rec.Code != http.StatusOK {
		t.Fatalf("reorder = %d: %s", rec.Code, rec.Body.String())
	}
	models, _ := decode(t, rec)["models"].([]any)
	if len(models) != 2 ||
		models[0].(map[string]any)["id"] != secondID ||
		models[0].(map[string]any)["priority"] != float64(10) {
		t.Fatalf("reorder result wrong: %v", models)
	}
	// Partial reorder is a conflict, not a silent drop.
	rec = request(t, h, http.MethodPost, "/api/v1/admin/models/reorder",
		`{"tier":"free","ids":["`+secondID+`"]}`, adminMutate)
	if rec.Code != http.StatusConflict {
		t.Fatalf("partial reorder = %d, want 409", rec.Code)
	}

	rec = request(t, h, http.MethodDelete, "/api/v1/admin/models/"+modelID,
		"", adminMutate)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete model = %d", rec.Code)
	}
	rec = request(t, h, http.MethodDelete, "/api/v1/admin/models/"+modelID,
		"", adminMutate)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("delete missing model = %d, want 404", rec.Code)
	}
}

func TestAdminModelValidationAndCSRF(t *testing.T) {
	admin := newFakeAdminStore()
	h, _ := adminHandler(t, admin)

	rec := request(t, h, http.MethodPost, "/api/v1/admin/models",
		`{"tier":"enterprise","label":"X","base_url":"https://x.example.com",`+
			`"model":"m","api_key":"k"}`, adminMutate)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad tier = %d, want 400", rec.Code)
	}
	rec = request(t, h, http.MethodPost, "/api/v1/admin/models",
		`{"tier":"free","label":"X","base_url":"not a url",`+
			`"model":"m","api_key":"k"}`, adminMutate)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad base_url = %d, want 400", rec.Code)
	}
	// Missing CSRF header.
	rec = request(t, h, http.MethodPost, "/api/v1/admin/models",
		`{"tier":"free","label":"X","base_url":"https://x.example.com",`+
			`"model":"m","api_key":"k"}`, adminAuthed)
	if rec.Code != http.StatusForbidden ||
		errorCode(t, decode(t, rec)) != "csrf_check_failed" {
		t.Fatalf("missing CSRF = %d, want 403 csrf_check_failed", rec.Code)
	}
}

// --- block/unblock ---

func TestAdminBlockUnblockInstallationAndUser(t *testing.T) {
	admin := newFakeAdminStore()
	h, _ := adminHandler(t, admin)

	rec := request(t, h, http.MethodPost,
		"/api/v1/admin/installations/"+adminInstID+"/block", "", adminMutate)
	if rec.Code != http.StatusOK {
		t.Fatalf("block installation = %d: %s", rec.Code, rec.Body.String())
	}
	inst := decode(t, rec)["installation"].(map[string]any)
	if inst["status"] != "blocked" {
		t.Fatalf("installation not blocked: %v", inst)
	}
	rec = request(t, h, http.MethodPost,
		"/api/v1/admin/installations/"+adminInstID+"/unblock", "", adminMutate)
	if rec.Code != http.StatusOK ||
		decode(t, rec)["installation"].(map[string]any)["status"] != "active" {
		t.Fatalf("unblock installation = %d", rec.Code)
	}
	rec = request(t, h, http.MethodPost,
		"/api/v1/admin/installations/"+otherUserID+"/block", "", adminMutate)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("block missing installation = %d, want 404", rec.Code)
	}

	rec = request(t, h, http.MethodPost,
		"/api/v1/admin/users/"+otherUserID+"/block", "", adminMutate)
	if rec.Code != http.StatusOK ||
		decode(t, rec)["user"].(map[string]any)["status"] != "blocked" {
		t.Fatalf("block user = %d", rec.Code)
	}
	rec = request(t, h, http.MethodPost,
		"/api/v1/admin/users/"+adminUserID+"/block", "", adminMutate)
	if rec.Code != http.StatusConflict ||
		errorCode(t, decode(t, rec)) != "cannot_block_self" {
		t.Fatalf("self block = %d, want 409 cannot_block_self", rec.Code)
	}

	wantAudit := []string{"installation_blocked", "installation_unblocked",
		"user_blocked"}
	if fmt.Sprint(admin.audit) != fmt.Sprint(wantAudit) {
		t.Fatalf("audit actions = %v, want %v", admin.audit, wantAudit)
	}
}

func TestAdminListAndBillingShapes(t *testing.T) {
	admin := newFakeAdminStore()
	h, _ := adminHandler(t, admin)

	rec := request(t, h, http.MethodGet,
		"/api/v1/admin/installations?status=active&page=1&page_size=10",
		"", adminAuthed)
	if rec.Code != http.StatusOK {
		t.Fatalf("list installations = %d", rec.Code)
	}
	body := decode(t, rec)
	if body["total"] != float64(1) || body["page"] != float64(1) {
		t.Fatalf("list shape wrong: %v", body)
	}
	rec = request(t, h, http.MethodGet,
		"/api/v1/admin/installations?status=nope", "", adminAuthed)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad status filter = %d, want 400", rec.Code)
	}

	rec = request(t, h, http.MethodGet, "/api/v1/admin/billing", "", adminAuthed)
	if rec.Code != http.StatusOK {
		t.Fatalf("billing = %d", rec.Code)
	}
	body = decode(t, rec)
	if body["mrr_cents"] != float64(900) || body["currency"] != "USD" {
		t.Fatalf("billing shape wrong: %v", body)
	}
	raw, _ := json.Marshal(body)
	if !strings.Contains(string(raw), "polar_fee_estimate_cents") {
		t.Fatalf("billing missing fee estimate: %s", raw)
	}
}
