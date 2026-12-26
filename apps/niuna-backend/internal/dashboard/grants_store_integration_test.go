package dashboard

// Integration tests for referrals, admin gifts, creator invites,
// and the trial grant row (2026-12-26) against real PostgreSQL
// with all migrations applied, gated by TEST_DATABASE_URL like the
// other store integration tests.

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/db"
)

var grantSeedCounter int64

// seedGrantUser inserts a user plus (optionally) their personal
// free installation, with unique GitHub IDs and cleanup.
func seedGrantUser(t *testing.T, pool *db.Pool,
	withInstallation bool) (userID, installationID string, githubUserID int64) {
	t.Helper()
	ctx := context.Background()
	grantSeedCounter++
	unique := time.Now().UnixNano()%100_000_000 + grantSeedCounter*1000
	githubUserID = 700_000_000 + unique
	login := fmt.Sprintf("grant-dash-%d", unique)
	if err := pool.QueryRow(ctx, `
		insert into public.users (github_user_id, github_login)
		values ($1, $2) returning id`,
		githubUserID, login).Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if withInstallation {
		if err := pool.QueryRow(ctx, `
			insert into public.installations
			  (github_installation_id, account_github_id,
			   account_login, account_type, plan, owner_user_id)
			values ($1, $2, $3, 'user', 'free', $4)
			returning id`,
			githubUserID+100_000_000, githubUserID, login,
			userID).Scan(&installationID); err != nil {
			t.Fatalf("seed installation: %v", err)
		}
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `
			delete from public.audit_log
			where actor_user_id = $1 or target_id = $2::text`,
			userID, installationID)
		_, _ = pool.Exec(context.Background(),
			`delete from public.installations
			 where account_github_id = $1`, githubUserID)
		_, _ = pool.Exec(context.Background(),
			`delete from public.users where id = $1`, userID)
	})
	return userID, installationID, githubUserID
}

func TestIntegrationReferralAttributionAndSummary(t *testing.T) {
	store, pool := testStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	referrerID, _, _ := seedGrantUser(t, pool, true)
	referredID, referredInstID, _ := seedGrantUser(t, pool, true)
	activeID, activeInstID, _ := seedGrantUser(t, pool, true)

	// Code is generated lazily and stable across reads.
	summary, err := store.ReferralSummary(ctx, referrerID, now)
	if err != nil {
		t.Fatalf("referral summary: %v", err)
	}
	if len(summary.Code) != 8 ||
		summary.Link != referralLinkBase+summary.Code ||
		summary.CapDays != 30 || summary.ReferredCount != 0 {
		t.Fatalf("summary = %+v", summary)
	}
	again, err := store.ReferralSummary(ctx, referrerID, now)
	if err != nil || again.Code != summary.Code {
		t.Fatalf("code not stable: %q vs %q err=%v",
			again.Code, summary.Code, err)
	}

	// Self-referral and unknown codes are silent no-ops.
	if err := store.AttributeReferral(ctx, referrerID, summary.Code); err != nil {
		t.Fatalf("self attribution: %v", err)
	}
	if err := store.AttributeReferral(ctx, referredID, "ZZZZ9999"); err != nil {
		t.Fatalf("unknown code attribution: %v", err)
	}
	summary, err = store.ReferralSummary(ctx, referrerID, now)
	if err != nil || summary.ReferredCount != 0 {
		t.Fatalf("after no-ops referred_count = %d err=%v",
			summary.ReferredCount, err)
	}

	// Valid attribution, then a second attempt (already referred)
	// stays one row.
	if err := store.AttributeReferral(ctx, referredID, summary.Code); err != nil {
		t.Fatalf("attribute: %v", err)
	}
	if err := store.AttributeReferral(ctx, referredID, summary.Code); err != nil {
		t.Fatalf("re-attribute: %v", err)
	}

	// An already-active account (completed reviews exist) cannot
	// be retroactively attributed.
	if _, err := pool.Exec(ctx, `
		insert into public.usage_events
		  (installation_id, kind, status, completed_at)
		values ($1, 'auto_review', 'completed', now())`,
		activeInstID); err != nil {
		t.Fatalf("seed active usage: %v", err)
	}
	if err := store.AttributeReferral(ctx, activeID, summary.Code); err != nil {
		t.Fatalf("active attribution: %v", err)
	}

	// Referred progress shows in the summary.
	if _, err := pool.Exec(ctx, `
		insert into public.usage_events
		  (installation_id, kind, status, completed_at)
		values ($1, 'auto_review', 'completed', now()),
		       ($1, 'auto_review', 'completed', now())`,
		referredInstID); err != nil {
		t.Fatalf("seed referred usage: %v", err)
	}
	summary, err = store.ReferralSummary(ctx, referrerID, now)
	if err != nil {
		t.Fatalf("summary after attribution: %v", err)
	}
	if summary.ReferredCount != 1 || summary.MilestonesReached != 0 ||
		len(summary.Referrals) != 1 ||
		summary.Referrals[0].ReviewsCompleted != 2 ||
		summary.Referrals[0].MilestoneReached {
		t.Fatalf("summary = %+v referrals=%+v", summary, summary.Referrals)
	}
}

func TestIntegrationAdminGiftStackAndRevoke(t *testing.T) {
	_, pool := testStore(t)
	ctx := context.Background()
	admin := NewAdminDBStore(pool.Pool)
	now := time.Now().UTC().Truncate(time.Second)
	adminID, _, _ := seedGrantUser(t, pool, false)
	_, instID, _ := seedGrantUser(t, pool, true)

	// First gift: 10 days from now, effective paid.
	inst, grant, err := admin.GiftInstallation(ctx, adminID, instID,
		10, "beta tester", now)
	if err != nil {
		t.Fatalf("gift: %v", err)
	}
	if !grant.StartsAt.Equal(now) ||
		!grant.EndsAt.Equal(now.Add(10*24*time.Hour)) ||
		inst.EffectivePlan != "paid" || !inst.GrantActive ||
		inst.GrantEndsAt == nil || !inst.GrantEndsAt.Equal(grant.EndsAt) {
		t.Fatalf("gift grant=%+v inst=%+v", grant, inst)
	}

	// Second gift stacks on the first gift's end.
	inst, grant2, err := admin.GiftInstallation(ctx, adminID, instID,
		5, "extension", now)
	if err != nil {
		t.Fatalf("stack gift: %v", err)
	}
	if !grant2.StartsAt.Equal(now.Add(10*24*time.Hour)) ||
		!grant2.EndsAt.Equal(now.Add(15*24*time.Hour)) ||
		inst.GrantEndsAt == nil ||
		!inst.GrantEndsAt.Equal(now.Add(15*24*time.Hour)) {
		t.Fatalf("stacked grant=%+v inst grant_ends=%v", grant2, inst.GrantEndsAt)
	}

	// Overview and plan filter see the grant as paid.
	overview, err := admin.Overview(ctx, now)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if overview.ActiveGrants < 1 {
		t.Fatalf("active_grants = %d, want >= 1", overview.ActiveGrants)
	}
	paid, _, err := admin.ListInstallations(ctx,
		AdminListFilter{Plan: "paid", Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("list paid: %v", err)
	}
	found := false
	for _, item := range paid {
		if item.ID == instID {
			found = true
		}
	}
	if !found {
		t.Fatal("gifted installation missing from effective-paid filter")
	}

	// Revoke: both gifts revoked, grant_ends_at recomputed to nil,
	// effective plan back to free, audit rows written.
	inst, revoked, err := admin.RevokeInstallationGift(ctx, adminID,
		instID, "gifted by mistake", now)
	if err != nil {
		t.Fatalf("revoke gift: %v", err)
	}
	if revoked != 2 || inst.GrantEndsAt != nil || inst.GrantActive ||
		inst.EffectivePlan != "free" {
		t.Fatalf("after revoke revoked=%d inst=%+v", revoked, inst)
	}
	var auditCount int
	if err := pool.QueryRow(ctx, `
		select count(*) from public.audit_log
		where target_id = $1
		  and action in ('pro_gift_granted', 'pro_gift_revoked')`,
		instID).Scan(&auditCount); err != nil {
		t.Fatalf("count audit: %v", err)
	}
	if auditCount != 3 {
		t.Fatalf("audit rows = %d, want 3 (2 grants + 1 revoke)", auditCount)
	}

	// Unknown installation answers ErrNotFound.
	if _, _, err := admin.GiftInstallation(ctx, adminID,
		"99999999-9999-9999-9999-999999999999", 1, "x", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("gift unknown err = %v, want ErrNotFound", err)
	}
}

func TestIntegrationTrialClaimGrantRow(t *testing.T) {
	store, pool := testStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	admin := NewAdminDBStore(pool.Pool)
	adminID, _, _ := seedGrantUser(t, pool, false)
	userID, instID, _ := seedGrantUser(t, pool, true)

	// Gift first (30 days), then claim the trial: the trial grant
	// row spans the trial window and grant_ends_at stays at the
	// later gift end.
	if _, _, err := admin.GiftInstallation(ctx, adminID, instID,
		30, "creator", now); err != nil {
		t.Fatalf("gift: %v", err)
	}
	claimedAt, endsAt, claimed, err := store.ClaimTrial(ctx, instID)
	if err != nil || !claimed {
		t.Fatalf("claim trial: claimed=%v err=%v", claimed, err)
	}
	var trialGrants int
	var grantEnds *time.Time
	if err := pool.QueryRow(ctx, `
		select (select count(*) from public.pro_grants
		        where installation_id = $1 and grant_source = 'trial'
		          and starts_at = $2 and ends_at = $3),
		       (select grant_ends_at from public.installations
		        where id = $1)`,
		instID, claimedAt, endsAt).Scan(&trialGrants, &grantEnds); err != nil {
		t.Fatalf("load trial grant: %v", err)
	}
	if trialGrants != 1 {
		t.Fatalf("trial grants = %d, want 1", trialGrants)
	}
	if grantEnds == nil || !grantEnds.After(endsAt) {
		t.Fatalf("grant_ends_at = %v, want gift end after trial end %v",
			grantEnds, endsAt)
	}

	// Second claim: no-op, still one trial grant.
	if _, _, claimed, err := store.ClaimTrial(ctx, instID); err != nil || claimed {
		t.Fatalf("second claim: claimed=%v err=%v", claimed, err)
	}

	// Dashboard list carries grant_ends_at and effective paid.
	installations, err := store.ListUserInstallations(ctx, userID)
	if err != nil || len(installations) != 1 {
		t.Fatalf("list installations: %v %+v", err, installations)
	}
	inst := installations[0]
	if inst.GrantEndsAt == nil ||
		inst.EffectivePlanAt(now) != "paid" ||
		!inst.GrantAt(now).Active || inst.GrantAt(now).DaysLeft < 29 {
		t.Fatalf("installation = %+v grant=%+v", inst, inst.GrantAt(now))
	}
}

func TestIntegrationCreatorInviteLifecycle(t *testing.T) {
	store, pool := testStore(t)
	ctx := context.Background()
	admin := NewAdminDBStore(pool.Pool)
	now := time.Now().UTC()
	adminID, _, _ := seedGrantUser(t, pool, false)
	userID, instID, _ := seedGrantUser(t, pool, true)

	code := "CREATORCODE12345"
	invite, err := admin.CreateInvite(ctx, adminID, "creator-x",
		hashToken(code), now.Add(14*24*time.Hour), now)
	if err != nil {
		t.Fatalf("create invite: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(),
			`delete from public.creator_invites where id = $1`, invite.ID)
	})
	if invite.Status != "active" {
		t.Fatalf("invite status = %q, want active", invite.Status)
	}
	// Only the hash is stored.
	var storedHash string
	if err := pool.QueryRow(ctx, `
		select code_hash from public.creator_invites where id = $1`,
		invite.ID).Scan(&storedHash); err != nil {
		t.Fatalf("load code hash: %v", err)
	}
	if storedHash == code || storedHash != hashToken(code) {
		t.Fatalf("stored hash = %q, want sha256 of code", storedHash)
	}

	// Presenting the code at sign-in sets pending; the dashboard
	// list reconcile redeems it onto the personal installation.
	if err := store.SetPendingInvite(ctx, userID, code); err != nil {
		t.Fatalf("set pending invite: %v", err)
	}
	installations, err := store.ListUserInstallations(ctx, userID)
	if err != nil || len(installations) != 1 {
		t.Fatalf("list installations: %v %+v", err, installations)
	}
	if installations[0].GrantEndsAt == nil ||
		installations[0].EffectivePlanAt(now) != "paid" {
		t.Fatalf("after redeem installation = %+v", installations[0])
	}
	invites, err := admin.ListInvites(ctx, now)
	if err != nil {
		t.Fatalf("list invites: %v", err)
	}
	var listed *CreatorInvite
	for i := range invites {
		if invites[i].ID == invite.ID {
			listed = &invites[i]
		}
	}
	if listed == nil || listed.Status != "redeemed" ||
		listed.RedeemedInstallationID == nil ||
		*listed.RedeemedInstallationID != instID {
		t.Fatalf("listed invite = %+v", listed)
	}
	// Redeemed invites cannot be revoked.
	if _, err := admin.RevokeInvite(ctx, adminID, invite.ID, now); !errors.Is(err, ErrConflict) {
		t.Fatalf("revoke redeemed err = %v, want ErrConflict", err)
	}

	// Revoking a live invite clears pending pointers.
	code2 := "CREATORCODE67890"
	invite2, err := admin.CreateInvite(ctx, adminID, "creator-y",
		hashToken(code2), now.Add(14*24*time.Hour), now)
	if err != nil {
		t.Fatalf("create invite 2: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(),
			`delete from public.creator_invites where id = $1`, invite2.ID)
	})
	otherID, _, _ := seedGrantUser(t, pool, true)
	if err := store.SetPendingInvite(ctx, otherID, code2); err != nil {
		t.Fatalf("set pending invite 2: %v", err)
	}
	revoked, err := admin.RevokeInvite(ctx, adminID, invite2.ID, now)
	if err != nil || revoked.Status != "revoked" {
		t.Fatalf("revoke invite: %+v err=%v", revoked, err)
	}
	var pending *string
	if err := pool.QueryRow(ctx, `
		select pending_invite_id from public.users where id = $1`,
		otherID).Scan(&pending); err != nil {
		t.Fatalf("load pending: %v", err)
	}
	if pending != nil {
		t.Fatal("pending pointer not cleared on invite revoke")
	}
	// Presenting a revoked code sets nothing.
	if err := store.SetPendingInvite(ctx, otherID, code2); err != nil {
		t.Fatalf("set pending revoked: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		select pending_invite_id from public.users where id = $1`,
		otherID).Scan(&pending); err != nil {
		t.Fatalf("load pending: %v", err)
	}
	if pending != nil {
		t.Fatal("revoked code became pending")
	}
}
