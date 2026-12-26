// Package grants is the Pro-entitlement ledger logic shared by the
// dashboard (admin gifts, creator invites, referral summary), the
// star-trial claim, and the review engine (referral milestones).
//
// Every non-billing Pro entitlement is a pro_grants row (source:
// trial, referral, admin_gift, creator_invite; migration
// 20261226000013). installations.grant_ends_at is the denormalized
// max ends_at over non-revoked grants and is maintained here, in
// the same transaction as every grant insert or revoke, so
// enforcement paths (internal/plan) read one column.
//
// Grants stack: a new grant starts at max(now, current
// grant_ends_at) when that end is still in the future, so a gift or
// reward landing during a trial extends Pro instead of overlapping
// it. Coverage is therefore always continuous from now to
// grant_ends_at whenever grant_ends_at > now.
package grants

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Grant sources (pro_grants.grant_source check constraint).
const (
	SourceTrial         = "trial"
	SourceReferral      = "referral"
	SourceAdminGift     = "admin_gift"
	SourceCreatorInvite = "creator_invite"
)

// Referral and invite economics (owner decisions 2026-12-26).
const (
	// ReferralMilestoneReviews is the completed-review count the
	// referred user must reach for the referrer to earn a reward.
	ReferralMilestoneReviews = 20
	// ReferralRewardDays is the Pro days one milestone earns.
	ReferralRewardDays = 3
	// ReferralMonthlyCapDays caps referral reward days per
	// referrer per calendar month (UTC, by grant creation time).
	ReferralMonthlyCapDays = 30
	// CreatorInviteDays is the Pro days one redeemed invite grants.
	CreatorInviteDays = 30
)

// Querier is the pgx surface the ledger helpers need; pgx.Tx and
// *pgxpool.Pool both satisfy it.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Grant is one pro_grants row.
type Grant struct {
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

// CreateInput describes one grant to insert. Days is the grant
// length in whole days; stacking decides where it starts.
type CreateInput struct {
	InstallationID string
	Source         string
	Days           int
	Reason         string
	CreatedBy      *string
	Metadata       map[string]any
	// Now is the grant creation instant; zero means time.Now.
	Now time.Time
}

// CreateTx inserts one stacking grant and updates
// installations.grant_ends_at in the caller's transaction. The
// installation row is locked first, so concurrent grants on one
// installation serialize and stacking never loses days. It returns
// pgx.ErrNoRows when the installation does not exist.
func CreateTx(ctx context.Context, tx pgx.Tx, in CreateInput) (Grant, error) {
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()
	var currentEnds *time.Time
	if err := tx.QueryRow(ctx, `
		select grant_ends_at from public.installations
		where id = $1 for update`, in.InstallationID).Scan(&currentEnds); err != nil {
		return Grant{}, err
	}
	starts := now
	if currentEnds != nil && currentEnds.After(now) {
		starts = currentEnds.UTC()
	}
	ends := starts.Add(time.Duration(in.Days) * 24 * time.Hour)

	metadata := in.Metadata
	if metadata == nil {
		metadata = map[string]any{}
	}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return Grant{}, fmt.Errorf("encode grant metadata: %w", err)
	}
	var reason *string
	if in.Reason != "" {
		reason = &in.Reason
	}
	var grant Grant
	err = tx.QueryRow(ctx, `
		insert into public.pro_grants
		  (installation_id, grant_source, starts_at, ends_at, reason,
		   created_by, metadata, created_at)
		values ($1, $2, $3, $4, $5, $6, $7::jsonb, $8)
		returning id, installation_id, grant_source, starts_at, ends_at,
		          revoked_at, reason, created_by, created_at`,
		in.InstallationID, in.Source, starts, ends, reason,
		in.CreatedBy, string(encoded), now).Scan(
		&grant.ID, &grant.InstallationID, &grant.Source,
		&grant.StartsAt, &grant.EndsAt, &grant.RevokedAt,
		&grant.Reason, &grant.CreatedBy, &grant.CreatedAt)
	if err != nil {
		return Grant{}, fmt.Errorf("insert pro grant: %w", err)
	}
	// Stacking guarantees ends >= any previous grant_ends_at, so
	// the new end is the max. The row lock above makes this safe
	// against concurrent grants on the same installation.
	if _, err := tx.Exec(ctx, `
		update public.installations set grant_ends_at = $2
		where id = $1`, in.InstallationID, ends); err != nil {
		return Grant{}, fmt.Errorf("update grant_ends_at: %w", err)
	}
	return grant, nil
}

// RecomputeEndsAtTx rewrites installations.grant_ends_at from the
// ledger (max ends_at over non-revoked grants, null when none) and
// returns the new value. Callers revoke grants under the
// installation row lock, then recompute in the same transaction.
func RecomputeEndsAtTx(ctx context.Context, tx pgx.Tx, installationID string) (*time.Time, error) {
	var ends *time.Time
	err := tx.QueryRow(ctx, `
		update public.installations i
		set grant_ends_at = (
		  select max(g.ends_at) from public.pro_grants g
		  where g.installation_id = i.id and g.revoked_at is null)
		where i.id = $1
		returning i.grant_ends_at`, installationID).Scan(&ends)
	if err != nil {
		return nil, fmt.Errorf("recompute grant_ends_at: %w", err)
	}
	return ends, nil
}

// ownedByUser is the SQL predicate "installation alias i is owned by
// user $n": owner_user_id when reconciled, or a personal
// installation whose GitHub account is the user's own (the same
// ownership link the dashboard reconcile and webhook use, sound
// because the GitHub ID comes from OAuth / HMAC-verified payloads).
func ownedByUser(param int) string {
	return fmt.Sprintf(`(i.owner_user_id = $%d
		or (i.account_type = 'user' and i.account_github_id =
		    (select github_user_id from public.users where id = $%d)))`,
		param, param)
}

// earliestPersonalInstallationTx finds the user's earliest active
// personal installation — the grant target for referral rewards and
// creator invites. Empty string when the user has none yet.
func earliestPersonalInstallationTx(ctx context.Context, tx pgx.Tx, userID string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `
		select i.id from public.installations i
		where i.account_type = 'user' and i.status = 'active'
		  and `+ownedByUser(1)+`
		order by i.installed_at, i.created_at
		limit 1`, userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("find personal installation: %w", err)
	}
	return id, nil
}

// insertAuditTx writes one audit_log row in the caller's
// transaction. Metadata carries IDs/counts only.
func insertAuditTx(ctx context.Context, tx pgx.Tx, actorID *string,
	action, targetType, targetID string, metadata map[string]any) error {
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("encode audit metadata: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		insert into public.audit_log
		  (actor_user_id, action, target_type, target_id, metadata)
		values ($1, $2, $3, $4, $5::jsonb)`,
		actorID, action, targetType, targetID, string(encoded)); err != nil {
		return fmt.Errorf("insert audit log: %w", err)
	}
	return nil
}

// monthWindowUTC returns the [start, end) UTC calendar month
// containing now — the referral cap window.
func monthWindowUTC(now time.Time) (time.Time, time.Time) {
	now = now.UTC()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	return start, start.AddDate(0, 1, 0)
}

// ReferralRewardDaysThisMonth sums the referral reward days already
// granted to the referrer in now's UTC calendar month (by grant
// creation time). The dashboard summary and the milestone cap check
// share this so both always agree.
func ReferralRewardDaysThisMonth(ctx context.Context, q Querier,
	referrerUserID string, now time.Time) (int, error) {
	start, end := monthWindowUTC(now)
	var days int
	err := q.QueryRow(ctx, `
		select coalesce(round(sum(
		  extract(epoch from (g.ends_at - g.starts_at)) / 86400)), 0)::int
		from public.referrals r
		join public.pro_grants g on g.id = r.reward_grant_id
		where r.referrer_user_id = $1 and g.grant_source = 'referral'
		  and g.created_at >= $2 and g.created_at < $3`,
		referrerUserID, start, end).Scan(&days)
	if err != nil {
		return 0, fmt.Errorf("sum referral reward days: %w", err)
	}
	return days, nil
}

// CheckReferralMilestone settles the referral milestone for the
// owner of installationID after a usage completion. It reports
// whether the milestone was reached by this call.
//
// Exactly-once: the referrals row is locked and
// milestone_reached_at is only set while null, so concurrent
// completions settle it once. The referrer's user row is locked
// before the monthly-cap sum, serializing cap checks across that
// referrer's milestones. Lock order is referral row -> referrer
// user row -> installation row (CreateTx), matching invite
// redemption (user -> installation), so no lock cycle exists.
//
// Finance rule: when the referrer's monthly cap is already full the
// milestone is still marked reached with reward_grant_id null
// (reward 0) — it does not roll into next month. When the referrer
// has no active personal installation to grant, the milestone stays
// null and a later completion retries.
func CheckReferralMilestone(ctx context.Context, pool *pgxpool.Pool,
	installationID string, now time.Time) (bool, error) {
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin referral milestone: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// The completed usage must be on an installation owned by a
	// referred user whose milestone is still open.
	var referralID, referrerID, referredID string
	err = tx.QueryRow(ctx, `
		select r.id, r.referrer_user_id, r.referred_user_id
		from public.referrals r
		join public.installations i on i.id = $1
		join public.users u on u.id = r.referred_user_id
		where r.milestone_reached_at is null
		  and (i.owner_user_id = r.referred_user_id
		       or (i.account_type = 'user'
		           and i.account_github_id = u.github_user_id))
		for update of r`, installationID).Scan(
		&referralID, &referrerID, &referredID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load open referral: %w", err)
	}

	var completed int
	if err := tx.QueryRow(ctx, `
		select count(*) from public.usage_events ue
		join public.installations i on i.id = ue.installation_id
		where ue.status = 'completed' and `+ownedByUser(1),
		referredID).Scan(&completed); err != nil {
		return false, fmt.Errorf("count referred reviews: %w", err)
	}
	if completed < ReferralMilestoneReviews {
		return false, nil
	}

	// Serialize this referrer's cap checks, then find the grant
	// target. No active personal installation: leave the milestone
	// open for a later completion to retry.
	var referrerExists bool
	if err := tx.QueryRow(ctx, `
		select true from public.users where id = $1 for update`,
		referrerID).Scan(&referrerExists); err != nil {
		return false, fmt.Errorf("lock referrer: %w", err)
	}
	targetID, err := earliestPersonalInstallationTx(ctx, tx, referrerID)
	if err != nil {
		return false, err
	}
	if targetID == "" {
		return false, nil
	}

	usedDays, err := ReferralRewardDaysThisMonth(ctx, tx, referrerID, now)
	if err != nil {
		return false, err
	}
	rewardDays := ReferralRewardDays
	if remaining := ReferralMonthlyCapDays - usedDays; remaining < rewardDays {
		rewardDays = remaining
	}

	var rewardGrantID *string
	if rewardDays > 0 {
		grant, err := CreateTx(ctx, tx, CreateInput{
			InstallationID: targetID,
			Source:         SourceReferral,
			Days:           rewardDays,
			Reason:         "Referral reward: referred user completed 20 reviews",
			Metadata: map[string]any{
				"referral_id":      referralID,
				"referrer_user_id": referrerID,
				"referred_user_id": referredID,
				"reward_days":      rewardDays,
			},
			Now: now,
		})
		if err != nil {
			return false, err
		}
		rewardGrantID = &grant.ID
	}
	// Cap full (rewardDays <= 0): milestone reached, reward 0,
	// reward_grant_id stays null. Documented finance rule.
	if _, err := tx.Exec(ctx, `
		update public.referrals
		set milestone_reached_at = $2, reward_grant_id = $3
		where id = $1 and milestone_reached_at is null`,
		referralID, now, rewardGrantID); err != nil {
		return false, fmt.Errorf("mark referral milestone: %w", err)
	}
	if err := insertAuditTx(ctx, tx, nil, "referral_milestone_reached",
		"referral", referralID, map[string]any{
			"referrer_user_id": referrerID,
			"referred_user_id": referredID,
			"reward_days":      max(rewardDays, 0),
			"installation_id":  targetID,
		}); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit referral milestone: %w", err)
	}
	return true, nil
}

// RedeemPendingInvite redeems the user's pending creator invite
// onto their earliest active personal installation, granting
// CreatorInviteDays of Pro exactly once. It reports whether a
// redemption happened.
//
// The user row and invite row are locked, and the invite update is
// conditional on still being unredeemed/unrevoked/unexpired, so two
// users holding the same code (or concurrent logins) redeem it
// once; the loser's pending pointer is cleared. A dead invite
// (expired, revoked, or redeemed by someone else) clears the
// pending pointer. With no personal installation yet the invite
// stays pending for the next login/dashboard reconcile.
func RedeemPendingInvite(ctx context.Context, pool *pgxpool.Pool,
	userID string, now time.Time) (bool, error) {
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin invite redemption: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var pendingID *string
	err = tx.QueryRow(ctx, `
		select pending_invite_id from public.users
		where id = $1 for update`, userID).Scan(&pendingID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load pending invite: %w", err)
	}
	if pendingID == nil {
		return false, nil
	}

	var label string
	var expiresAt time.Time
	var redeemedAt, revokedAt *time.Time
	var createdBy *string
	err = tx.QueryRow(ctx, `
		select label, expires_at, redeemed_at, revoked_at, created_by
		from public.creator_invites where id = $1 for update`,
		*pendingID).Scan(&label, &expiresAt, &redeemedAt, &revokedAt,
		&createdBy)
	if errors.Is(err, pgx.ErrNoRows) {
		// Invite row deleted under us; the FK would have nulled
		// the pointer, so this is only a race guard.
		return false, clearPendingInvite(ctx, tx, userID)
	}
	if err != nil {
		return false, fmt.Errorf("load creator invite: %w", err)
	}
	if redeemedAt != nil || revokedAt != nil || !expiresAt.After(now) {
		// Dead invite: clear the pointer, grant nothing.
		return false, clearPendingInvite(ctx, tx, userID)
	}

	targetID, err := earliestPersonalInstallationTx(ctx, tx, userID)
	if err != nil {
		return false, err
	}
	if targetID == "" {
		// No personal installation yet; stay pending.
		return false, nil
	}

	tag, err := tx.Exec(ctx, `
		update public.creator_invites
		set redeemed_by_user_id = $2,
		    redeemed_installation_id = $3,
		    redeemed_at = $4
		where id = $1 and redeemed_at is null
		  and revoked_at is null and expires_at > $4`,
		*pendingID, userID, targetID, now)
	if err != nil {
		return false, fmt.Errorf("redeem creator invite: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return false, clearPendingInvite(ctx, tx, userID)
	}
	grant, err := CreateTx(ctx, tx, CreateInput{
		InstallationID: targetID,
		Source:         SourceCreatorInvite,
		Days:           CreatorInviteDays,
		Reason:         "Creator invite redeemed",
		CreatedBy:      createdBy,
		Metadata: map[string]any{
			"invite_id": *pendingID,
			"label":     label,
		},
		Now: now,
	})
	if err != nil {
		return false, err
	}
	if err := clearPendingInviteTx(ctx, tx, userID); err != nil {
		return false, err
	}
	if err := insertAuditTx(ctx, tx, nil, "creator_invite_redeemed",
		"creator_invite", *pendingID, map[string]any{
			"user_id":         userID,
			"installation_id": targetID,
			"grant_id":        grant.ID,
			"days":            CreatorInviteDays,
		}); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit invite redemption: %w", err)
	}
	return true, nil
}

// clearPendingInviteTx nulls the pending pointer inside tx.
func clearPendingInviteTx(ctx context.Context, tx pgx.Tx, userID string) error {
	if _, err := tx.Exec(ctx, `
		update public.users set pending_invite_id = null
		where id = $1`, userID); err != nil {
		return fmt.Errorf("clear pending invite: %w", err)
	}
	return nil
}

// clearPendingInvite clears the pointer and commits (dead-invite
// paths, where nothing else changed).
func clearPendingInvite(ctx context.Context, tx pgx.Tx, userID string) error {
	if err := clearPendingInviteTx(ctx, tx, userID); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit clear pending invite: %w", err)
	}
	return nil
}
