package grants

// Integration tests against real PostgreSQL with all migrations
// applied (including 20261226000013 pro grants/referrals/invites),
// gated by TEST_DATABASE_URL like the other store integration
// tests. The pool uses db.Connect — production configuration with
// pgx's simple query protocol for Supabase's transaction pooler.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/db"
)

func testPool(t *testing.T) *db.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping integration test")
	}
	pool, err := db.Connect(context.Background(), url, 4)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// seedUser inserts one user and (when withInstallation) their
// personal free installation. GitHub IDs are unique per call.
type seeded struct {
	userID         string
	githubUserID   int64
	installationID string
	login          string
}

var seedCounter int64

func seedUser(t *testing.T, pool *db.Pool, withInstallation bool) seeded {
	t.Helper()
	ctx := context.Background()
	seedCounter++
	unique := time.Now().UnixNano()%100_000_000 + seedCounter*1000
	s := seeded{
		githubUserID: 800_000_000 + unique,
		login:        fmt.Sprintf("grant-test-%d", unique),
	}
	if err := pool.QueryRow(ctx, `
		insert into public.users (github_user_id, github_login)
		values ($1, $2) returning id`,
		s.githubUserID, s.login).Scan(&s.userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if withInstallation {
		s.installationID = seedInstallation(t, pool, s)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(),
			`delete from public.installations
			 where account_github_id = $1`, s.githubUserID)
		_, _ = pool.Exec(context.Background(),
			`delete from public.users where id = $1`, s.userID)
	})
	return s
}

func seedInstallation(t *testing.T, pool *db.Pool, s seeded) string {
	t.Helper()
	var id string
	if err := pool.QueryRow(context.Background(), `
		insert into public.installations
		  (github_installation_id, account_github_id, account_login,
		   account_type, plan, owner_user_id)
		values ($1, $2, $3, 'user', 'free', $4)
		returning id`,
		s.githubUserID+500_000_000, s.githubUserID, s.login,
		s.userID).Scan(&id); err != nil {
		t.Fatalf("seed installation: %v", err)
	}
	return id
}

func seedCompletedUsage(t *testing.T, pool *db.Pool,
	installationID string, count int) {
	t.Helper()
	for i := range count {
		if _, err := pool.Exec(context.Background(), `
			insert into public.usage_events
			  (installation_id, kind, pr_number, github_delivery_id,
			   status, completed_at)
			values ($1, 'auto_review', $2, $3, 'completed', now())`,
			installationID, i+1,
			fmt.Sprintf("grant-test-%s-%d-%d", installationID,
				time.Now().UnixNano(), i)); err != nil {
			t.Fatalf("seed usage %d: %v", i, err)
		}
	}
}

func seedReferral(t *testing.T, pool *db.Pool, referrer, referred seeded) string {
	t.Helper()
	var id string
	if err := pool.QueryRow(context.Background(), `
		insert into public.referrals (referrer_user_id, referred_user_id)
		values ($1, $2) returning id`,
		referrer.userID, referred.userID).Scan(&id); err != nil {
		t.Fatalf("seed referral: %v", err)
	}
	return id
}

// seedRewardGrant records a past referral reward of days for the
// referrer, created at createdAt, for cap tests.
func seedRewardGrant(t *testing.T, pool *db.Pool, referrer seeded,
	days int, createdAt time.Time) {
	t.Helper()
	ctx := context.Background()
	other := seedUser(t, pool, false)
	referralID := seedReferral(t, pool, referrer, other)
	var grantID string
	if err := pool.QueryRow(ctx, `
		insert into public.pro_grants
		  (installation_id, grant_source, starts_at, ends_at, created_at)
		values ($1, 'referral', $2::timestamptz, $2::timestamptz + make_interval(days => $3), $2::timestamptz)
		returning id`,
		referrer.installationID, createdAt, days).Scan(&grantID); err != nil {
		t.Fatalf("seed reward grant: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		update public.referrals
		set milestone_reached_at = $2, reward_grant_id = $3
		where id = $1`, referralID, createdAt, grantID); err != nil {
		t.Fatalf("link reward grant: %v", err)
	}
}

func grantEndsAt(t *testing.T, pool *db.Pool, installationID string) *time.Time {
	t.Helper()
	var ends *time.Time
	if err := pool.QueryRow(context.Background(), `
		select grant_ends_at from public.installations where id = $1`,
		installationID).Scan(&ends); err != nil {
		t.Fatalf("load grant_ends_at: %v", err)
	}
	return ends
}

func TestIntegrationReferralMilestone(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	now := time.Now().UTC()
	referrer := seedUser(t, pool, true)
	referred := seedUser(t, pool, true)
	referralID := seedReferral(t, pool, referrer, referred)

	// 19 completed reviews: no milestone yet.
	seedCompletedUsage(t, pool, referred.installationID, 19)
	reached, err := CheckReferralMilestone(ctx, pool.Pool,
		referred.installationID, now)
	if err != nil || reached {
		t.Fatalf("19 reviews: reached=%v err=%v, want false/nil", reached, err)
	}

	// The 20th settles it: 3-day grant on the referrer's
	// installation, grant_ends_at updated, milestone recorded.
	seedCompletedUsage(t, pool, referred.installationID, 1)
	reached, err = CheckReferralMilestone(ctx, pool.Pool,
		referred.installationID, now)
	if err != nil || !reached {
		t.Fatalf("20 reviews: reached=%v err=%v, want true/nil", reached, err)
	}
	ends := grantEndsAt(t, pool, referrer.installationID)
	wantEnds := now.Add(ReferralRewardDays * 24 * time.Hour)
	if ends == nil || ends.Sub(wantEnds) > time.Second ||
		wantEnds.Sub(*ends) > time.Second {
		t.Fatalf("grant_ends_at = %v, want ~%v", ends, wantEnds)
	}
	var milestone *time.Time
	var rewardGrantID *string
	if err := pool.QueryRow(ctx, `
		select milestone_reached_at, reward_grant_id
		from public.referrals where id = $1`,
		referralID).Scan(&milestone, &rewardGrantID); err != nil {
		t.Fatalf("load referral: %v", err)
	}
	if milestone == nil || rewardGrantID == nil {
		t.Fatalf("milestone=%v reward=%v, want both set",
			milestone, rewardGrantID)
	}

	// Exactly once: further completions never re-grant.
	seedCompletedUsage(t, pool, referred.installationID, 5)
	reached, err = CheckReferralMilestone(ctx, pool.Pool,
		referred.installationID, now)
	if err != nil || reached {
		t.Fatalf("repeat check: reached=%v err=%v, want false/nil",
			reached, err)
	}
	var grantCount int
	if err := pool.QueryRow(ctx, `
		select count(*) from public.pro_grants
		where installation_id = $1 and grant_source = 'referral'`,
		referrer.installationID).Scan(&grantCount); err != nil {
		t.Fatalf("count reward grants: %v", err)
	}
	if grantCount != 1 {
		t.Fatalf("reward grants = %d, want exactly 1", grantCount)
	}
	days, err := ReferralRewardDaysThisMonth(ctx, pool.Pool,
		referrer.userID, now)
	if err != nil || days != ReferralRewardDays {
		t.Fatalf("reward days this month = %d err=%v, want %d",
			days, err, ReferralRewardDays)
	}
}

func TestIntegrationReferralMilestoneCap(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	now := time.Now().UTC()

	// 29 of 30 cap days used: the milestone grants only 1 day.
	referrer := seedUser(t, pool, true)
	seedRewardGrant(t, pool, referrer, 29, now)
	referred := seedUser(t, pool, true)
	seedReferral(t, pool, referrer, referred)
	seedCompletedUsage(t, pool, referred.installationID,
		ReferralMilestoneReviews)
	reached, err := CheckReferralMilestone(ctx, pool.Pool,
		referred.installationID, now)
	if err != nil || !reached {
		t.Fatalf("capped milestone: reached=%v err=%v", reached, err)
	}
	days, err := ReferralRewardDaysThisMonth(ctx, pool.Pool,
		referrer.userID, now)
	if err != nil || days != ReferralMonthlyCapDays {
		t.Fatalf("reward days = %d err=%v, want cap %d",
			days, err, ReferralMonthlyCapDays)
	}

	// Cap already full: milestone marked, reward 0 (finance rule).
	full := seedUser(t, pool, true)
	seedRewardGrant(t, pool, full, ReferralMonthlyCapDays, now)
	referred2 := seedUser(t, pool, true)
	referralID := seedReferral(t, pool, full, referred2)
	seedCompletedUsage(t, pool, referred2.installationID,
		ReferralMilestoneReviews)
	reached, err = CheckReferralMilestone(ctx, pool.Pool,
		referred2.installationID, now)
	if err != nil || !reached {
		t.Fatalf("full-cap milestone: reached=%v err=%v", reached, err)
	}
	var milestone *time.Time
	var rewardGrantID *string
	if err := pool.QueryRow(ctx, `
		select milestone_reached_at, reward_grant_id
		from public.referrals where id = $1`,
		referralID).Scan(&milestone, &rewardGrantID); err != nil {
		t.Fatalf("load referral: %v", err)
	}
	if milestone == nil || rewardGrantID != nil {
		t.Fatalf("full cap: milestone=%v reward=%v, want set/null",
			milestone, rewardGrantID)
	}
	if ends := grantEndsAt(t, pool, full.installationID); ends != nil {
		t.Fatalf("full cap grant_ends_at = %v, want nil (seeded grant bypassed ledger)", ends)
	}
}

func TestIntegrationReferralMilestoneNoReferrerInstallation(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	now := time.Now().UTC()
	referrer := seedUser(t, pool, false) // no installation yet
	referred := seedUser(t, pool, true)
	referralID := seedReferral(t, pool, referrer, referred)
	seedCompletedUsage(t, pool, referred.installationID,
		ReferralMilestoneReviews)

	reached, err := CheckReferralMilestone(ctx, pool.Pool,
		referred.installationID, now)
	if err != nil || reached {
		t.Fatalf("no referrer installation: reached=%v err=%v, want false/nil",
			reached, err)
	}
	var milestone *time.Time
	if err := pool.QueryRow(ctx, `
		select milestone_reached_at from public.referrals where id = $1`,
		referralID).Scan(&milestone); err != nil {
		t.Fatalf("load referral: %v", err)
	}
	if milestone != nil {
		t.Fatal("milestone must stay open until the referrer can be granted")
	}

	// Once the referrer installs, the next completion settles it.
	referrer.installationID = seedInstallation(t, pool, referrer)
	seedCompletedUsage(t, pool, referred.installationID, 1)
	reached, err = CheckReferralMilestone(ctx, pool.Pool,
		referred.installationID, now)
	if err != nil || !reached {
		t.Fatalf("after referrer installs: reached=%v err=%v", reached, err)
	}
	if ends := grantEndsAt(t, pool, referrer.installationID); ends == nil {
		t.Fatal("grant_ends_at not set after deferred milestone")
	}
}

func hashCode(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

func seedInvite(t *testing.T, pool *db.Pool, code string,
	expiresAt time.Time, revoked bool) string {
	t.Helper()
	var id string
	label := fmt.Sprintf("grant-test-invite-%d", time.Now().UnixNano())
	if err := pool.QueryRow(context.Background(), `
		insert into public.creator_invites
		  (code_hash, label, expires_at, revoked_at, created_at)
		values ($1, $2, $3, case when $4 then now() else null end,
		        $3::timestamptz - interval '14 days')
		returning id`,
		hashCode(code), label, expiresAt, revoked).Scan(&id); err != nil {
		t.Fatalf("seed invite: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(),
			`delete from public.creator_invites where id = $1`, id)
	})
	return id
}

func setPending(t *testing.T, pool *db.Pool, userID, inviteID string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `
		update public.users set pending_invite_id = $2 where id = $1`,
		userID, inviteID); err != nil {
		t.Fatalf("set pending invite: %v", err)
	}
}

func pendingInvite(t *testing.T, pool *db.Pool, userID string) *string {
	t.Helper()
	var pending *string
	if err := pool.QueryRow(context.Background(), `
		select pending_invite_id from public.users where id = $1`,
		userID).Scan(&pending); err != nil {
		t.Fatalf("load pending invite: %v", err)
	}
	return pending
}

func TestIntegrationInviteRedemption(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	now := time.Now().UTC()
	user := seedUser(t, pool, false) // installs after sign-in
	inviteID := seedInvite(t, pool, "INVITECODE123456",
		now.Add(14*24*time.Hour), false)
	setPending(t, pool, user.userID, inviteID)

	// No personal installation yet: stays pending, no grant.
	redeemed, err := RedeemPendingInvite(ctx, pool.Pool, user.userID, now)
	if err != nil || redeemed {
		t.Fatalf("no installation: redeemed=%v err=%v, want false/nil",
			redeemed, err)
	}
	if pendingInvite(t, pool, user.userID) == nil {
		t.Fatal("pending invite cleared before redemption was possible")
	}

	// Installation appears: redeems exactly once for 30 days.
	user.installationID = seedInstallation(t, pool, user)
	redeemed, err = RedeemPendingInvite(ctx, pool.Pool, user.userID, now)
	if err != nil || !redeemed {
		t.Fatalf("redeem: redeemed=%v err=%v, want true/nil", redeemed, err)
	}
	ends := grantEndsAt(t, pool, user.installationID)
	wantEnds := now.Add(CreatorInviteDays * 24 * time.Hour)
	if ends == nil || ends.Sub(wantEnds) > time.Second ||
		wantEnds.Sub(*ends) > time.Second {
		t.Fatalf("grant_ends_at = %v, want ~%v", ends, wantEnds)
	}
	if pendingInvite(t, pool, user.userID) != nil {
		t.Fatal("pending invite not cleared after redemption")
	}
	redeemed, err = RedeemPendingInvite(ctx, pool.Pool, user.userID, now)
	if err != nil || redeemed {
		t.Fatalf("second redeem: redeemed=%v err=%v, want false/nil",
			redeemed, err)
	}
	var grantCount int
	if err := pool.QueryRow(ctx, `
		select count(*) from public.pro_grants
		where installation_id = $1 and grant_source = 'creator_invite'`,
		user.installationID).Scan(&grantCount); err != nil {
		t.Fatalf("count invite grants: %v", err)
	}
	if grantCount != 1 {
		t.Fatalf("invite grants = %d, want exactly 1", grantCount)
	}

	// A second user holding the same code gets nothing; their
	// pending pointer is cleared.
	other := seedUser(t, pool, true)
	setPending(t, pool, other.userID, inviteID)
	redeemed, err = RedeemPendingInvite(ctx, pool.Pool, other.userID, now)
	if err != nil || redeemed {
		t.Fatalf("same code second user: redeemed=%v err=%v", redeemed, err)
	}
	if pendingInvite(t, pool, other.userID) != nil {
		t.Fatal("dead pending invite not cleared for second user")
	}
	if ends := grantEndsAt(t, pool, other.installationID); ends != nil {
		t.Fatalf("second user grant_ends_at = %v, want nil", ends)
	}
}

func TestIntegrationInviteExpiredAndRevoked(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	now := time.Now().UTC()

	expiredUser := seedUser(t, pool, true)
	expiredID := seedInvite(t, pool, "EXPIREDCODE12345",
		now.Add(-time.Hour), false)
	setPending(t, pool, expiredUser.userID, expiredID)
	redeemed, err := RedeemPendingInvite(ctx, pool.Pool,
		expiredUser.userID, now)
	if err != nil || redeemed {
		t.Fatalf("expired invite: redeemed=%v err=%v", redeemed, err)
	}
	if pendingInvite(t, pool, expiredUser.userID) != nil {
		t.Fatal("expired pending invite not cleared")
	}
	if ends := grantEndsAt(t, pool, expiredUser.installationID); ends != nil {
		t.Fatalf("expired invite grant_ends_at = %v, want nil", ends)
	}

	revokedUser := seedUser(t, pool, true)
	revokedID := seedInvite(t, pool, "REVOKEDCODE12345",
		now.Add(24*time.Hour), true)
	setPending(t, pool, revokedUser.userID, revokedID)
	redeemed, err = RedeemPendingInvite(ctx, pool.Pool,
		revokedUser.userID, now)
	if err != nil || redeemed {
		t.Fatalf("revoked invite: redeemed=%v err=%v", redeemed, err)
	}
	if pendingInvite(t, pool, revokedUser.userID) != nil {
		t.Fatal("revoked pending invite not cleared")
	}
}
