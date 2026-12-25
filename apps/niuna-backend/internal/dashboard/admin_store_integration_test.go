package dashboard

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/secretbox"
)

// Integration tests for the admin store (step 9) against real
// PostgreSQL with all migrations applied (including
// 20261225000009 admin console). Gated by TEST_DATABASE_URL like
// the other store integration tests.
func TestAdminStoreIntegration(t *testing.T) {
	_, pool := testStore(t)
	ctx := context.Background()
	admin := NewAdminDBStore(pool.Pool)
	unique := time.Now().UnixNano() % 1_000_000_000
	login := fmt.Sprintf("admin-test-%d", unique)

	var adminID, userID, installationID string
	if err := pool.QueryRow(ctx, `
		insert into public.users (github_user_id, github_login, is_admin)
		values ($1, $2, true) returning id`,
		920_000_000+unique, login).Scan(&adminID); err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		insert into public.users (github_user_id, github_login)
		values ($1, $2) returning id`,
		921_000_000+unique, login+"-user").Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		insert into public.installations
		  (github_installation_id, account_github_id, account_login,
		   account_type, plan)
		values ($1, $2, $3, 'user', 'paid') returning id`,
		922_000_000+unique, 921_000_000+unique, login+"-user").
		Scan(&installationID); err != nil {
		t.Fatalf("seed installation: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `
			delete from public.audit_log
			where actor_user_id in ($1, $2)
			   or target_id in ($1::text, $2::text, $3::text)`,
			adminID, userID, installationID)
		_, _ = pool.Exec(ctx,
			`delete from public.llm_models where label like $1`, login+"%")
		_, _ = pool.Exec(ctx,
			`delete from public.installations where id = $1`, installationID)
		_, _ = pool.Exec(ctx,
			`delete from public.users where id in ($1, $2)`, adminID, userID)
	})

	// Session + admin flag + elevation column.
	tokenHash := hashToken("admin-integration-token-" + login)
	if _, err := pool.Exec(ctx, `
		insert into public.sessions (user_id, token_hash, expires_at)
		values ($1, $2, now() + interval '1 day')`,
		adminID, tokenHash); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	session, err := admin.AdminSessionByHash(ctx, tokenHash)
	if err != nil || !session.IsAdmin || session.TOTPEnabled {
		t.Fatalf("admin session = %+v, err=%v", session, err)
	}

	// Overview + billing answer with consistent shapes.
	now := time.Now().UTC()
	overview, err := admin.Overview(ctx, now)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if len(overview.ReviewsSeries) != 14 || overview.Health.Database != "ok" {
		t.Fatalf("overview shape wrong: %+v", overview)
	}
	billing, err := admin.BillingSummary(ctx, now)
	if err != nil {
		t.Fatalf("billing: %v", err)
	}
	if billing.MRRCents != billing.PaidActiveInstallations*ProPriceCents {
		t.Fatalf("mrr inconsistent: %+v", billing)
	}
	if billing.PaidActiveInstallations < 1 {
		t.Fatal("seeded paid installation not counted in billing")
	}

	// Lists find the seeded rows.
	insts, total, err := admin.ListInstallations(ctx,
		AdminListFilter{Query: login, Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(insts) != 1 {
		t.Fatalf("list installations = %v total=%d err=%v", insts, total, err)
	}
	users, total, err := admin.ListUsers(ctx,
		AdminListFilter{Query: login, Page: 1, PageSize: 10})
	if err != nil || total != 2 || len(users) != 2 {
		t.Fatalf("list users = %v total=%d err=%v", users, total, err)
	}
	detail, err := admin.InstallationDetail(ctx, installationID, now)
	if err != nil || detail.Installation.Plan != "paid" {
		t.Fatalf("installation detail = %+v err=%v", detail, err)
	}

	// Block installation: queued jobs cancelled, audit written.
	if _, err := pool.Exec(ctx, `
		insert into public.jobs (type, installation_id, payload, dedupe_key)
		values ('auto_review', $1, '{}'::jsonb, $2)`,
		installationID, "admin-test-job-"+login); err != nil {
		t.Fatalf("seed job: %v", err)
	}
	blocked, err := admin.SetInstallationBlocked(ctx, adminID, installationID, true)
	if err != nil || blocked.Status != "blocked" {
		t.Fatalf("block installation = %+v err=%v", blocked, err)
	}
	var jobStatus string
	if err := pool.QueryRow(ctx, `
		select status from public.jobs where dedupe_key = $1`,
		"admin-test-job-"+login).Scan(&jobStatus); err != nil {
		t.Fatalf("load job: %v", err)
	}
	if jobStatus != "dead" {
		t.Fatalf("queued job after block = %q, want dead", jobStatus)
	}
	var auditCount int
	if err := pool.QueryRow(ctx, `
		select count(*) from public.audit_log
		where actor_user_id = $1 and action = 'installation_blocked'
		  and target_id = $2`, adminID, installationID).Scan(&auditCount); err != nil {
		t.Fatalf("count audit: %v", err)
	}
	if auditCount != 1 {
		t.Fatalf("installation_blocked audit rows = %d, want 1", auditCount)
	}
	if _, err := admin.SetInstallationBlocked(ctx, adminID, installationID, false); err != nil {
		t.Fatalf("unblock installation: %v", err)
	}

	// Block user: sessions deleted.
	userTokenHash := hashToken("user-integration-token-" + login)
	if _, err := pool.Exec(ctx, `
		insert into public.sessions (user_id, token_hash, expires_at)
		values ($1, $2, now() + interval '1 day')`,
		userID, userTokenHash); err != nil {
		t.Fatalf("seed user session: %v", err)
	}
	if _, err := admin.SetUserBlocked(ctx, adminID, userID, true); err != nil {
		t.Fatalf("block user: %v", err)
	}
	var sessions int
	if err := pool.QueryRow(ctx, `
		select count(*) from public.sessions where user_id = $1`,
		userID).Scan(&sessions); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if sessions != 0 {
		t.Fatalf("blocked user sessions = %d, want 0", sessions)
	}
	if _, err := admin.SetUserBlocked(ctx, adminID, userID, false); err != nil {
		t.Fatalf("unblock user: %v", err)
	}

	// Model CRUD: key stored encrypted, never selected back.
	box, err := secretbox.NewBox(make([]byte, 32))
	if err != nil {
		t.Fatalf("secret box: %v", err)
	}
	encrypted, err := box.Encrypt("sk-integration-secret")
	if err != nil {
		t.Fatalf("encrypt key: %v", err)
	}
	model, err := admin.CreateModel(ctx, adminID, ModelInput{
		Tier: "free", Label: login + "-a",
		BaseURL: "https://ai.example.com/v1", Model: "model-a",
		APIKeyEncrypted: encrypted, Enabled: true,
		Temperature: 0.2, MaxOutputTokens: 4096, TimeoutSeconds: 180,
	})
	if err != nil || !model.KeySet {
		t.Fatalf("create model = %+v err=%v", model, err)
	}
	var storedKey []byte
	if err := pool.QueryRow(ctx, `
		select api_key_encrypted from public.llm_models where id = $1`,
		model.ID).Scan(&storedKey); err != nil {
		t.Fatalf("load stored key: %v", err)
	}
	if strings.Contains(string(storedKey), "sk-integration-secret") {
		t.Fatal("api key stored in plaintext")
	}
	label := login + "-a-renamed"
	updated, err := admin.UpdateModel(ctx, adminID, model.ID,
		ModelPatch{Label: &label})
	if err != nil || updated.Label != label {
		t.Fatalf("update model = %+v err=%v", updated, err)
	}
	second, err := admin.CreateModel(ctx, adminID, ModelInput{
		Tier: "free", Label: login + "-b",
		BaseURL: "https://ai.example.com/v1", Model: "model-b",
		APIKeyEncrypted: encrypted, Enabled: true,
		Temperature: 0.2, MaxOutputTokens: 4096, TimeoutSeconds: 180,
	})
	if err != nil {
		t.Fatalf("create second model: %v", err)
	}
	// Reorder must name exactly the tier's models; other tests may
	// have free models too, so build the full list first.
	all, err := admin.ListModels(ctx)
	if err != nil {
		t.Fatalf("list models: %v", err)
	}
	var freeIDs []string
	for _, m := range all {
		if m.Tier == "free" {
			freeIDs = append(freeIDs, m.ID)
		}
	}
	// Move our second model to the front.
	ordered := []string{second.ID}
	for _, id := range freeIDs {
		if id != second.ID {
			ordered = append(ordered, id)
		}
	}
	reordered, err := admin.ReorderModels(ctx, adminID, "free", ordered)
	if err != nil || len(reordered) != len(ordered) ||
		reordered[0].ID != second.ID || reordered[0].Priority != 10 {
		t.Fatalf("reorder = %+v err=%v", reordered, err)
	}
	if _, err := admin.ReorderModels(ctx, adminID, "free",
		[]string{second.ID}); !errors.Is(err, ErrConflict) {
		t.Fatalf("partial reorder err = %v, want ErrConflict", err)
	}
	if err := admin.DeleteModel(ctx, adminID, model.ID); err != nil {
		t.Fatalf("delete model: %v", err)
	}
	if err := admin.DeleteModel(ctx, adminID, second.ID); err != nil {
		t.Fatalf("delete second model: %v", err)
	}

	// TOTP: pending -> confirm with recovery codes -> consume once,
	// failure lockout counter.
	secret, _, err := generateTOTPSecret()
	if err != nil {
		t.Fatalf("generate secret: %v", err)
	}
	secretEncrypted, err := box.Encrypt(string(secret))
	if err != nil {
		t.Fatalf("encrypt secret: %v", err)
	}
	if err := admin.SetPendingTOTP(ctx, adminID, secretEncrypted); err != nil {
		t.Fatalf("set pending totp: %v", err)
	}
	codes, hashes, err := generateRecoveryCodes(recoveryCodeCount)
	if err != nil {
		t.Fatalf("recovery codes: %v", err)
	}
	step := totpStep(now)
	if err := admin.ApplyTOTPSuccess(ctx, TOTPSuccess{
		UserID: adminID, SessionTokenHash: tokenHash,
		ElevatedUntil: now.Add(AdminElevationLifetime),
		Step:          &step, PromotePending: true,
		RecoveryCodeHashes: hashes,
	}); err != nil {
		t.Fatalf("confirm totp: %v", err)
	}
	state, err := admin.LoadTOTP(ctx, adminID)
	if err != nil || !state.Enabled() || state.LastUsedStep == nil ||
		*state.LastUsedStep != step {
		t.Fatalf("totp state = %+v err=%v", state, err)
	}
	session, err = admin.AdminSessionByHash(ctx, tokenHash)
	if err != nil || !session.TOTPEnabled || !session.Elevated(now) {
		t.Fatalf("elevated session = %+v err=%v", session, err)
	}
	remaining, err := admin.RecoveryCodesRemaining(ctx, adminID)
	if err != nil || remaining != recoveryCodeCount {
		t.Fatalf("recovery remaining = %d err=%v", remaining, err)
	}
	if err := admin.ApplyTOTPSuccess(ctx, TOTPSuccess{
		UserID: adminID, SessionTokenHash: tokenHash,
		ElevatedUntil:       now.Add(AdminElevationLifetime),
		ConsumeRecoveryHash: recoveryCodeHash(codes[0]),
	}); err != nil {
		t.Fatalf("consume recovery code: %v", err)
	}
	if err := admin.ApplyTOTPSuccess(ctx, TOTPSuccess{
		UserID: adminID, SessionTokenHash: tokenHash,
		ElevatedUntil:       now.Add(AdminElevationLifetime),
		ConsumeRecoveryHash: recoveryCodeHash(codes[0]),
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reuse recovery code err = %v, want ErrNotFound", err)
	}
	for i := 1; i <= totpMaxFailures; i++ {
		attempts, lockedUntil, err := admin.RecordTOTPFailure(ctx, adminID, now)
		if err != nil || attempts != i {
			t.Fatalf("record failure %d: attempts=%d err=%v", i, attempts, err)
		}
		if i == totpMaxFailures && (lockedUntil == nil || !lockedUntil.After(now)) {
			t.Fatalf("not locked after %d failures: %v", i, lockedUntil)
		}
	}
}
