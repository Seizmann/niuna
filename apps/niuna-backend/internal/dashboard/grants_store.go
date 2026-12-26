package dashboard

// Postgres implementations for referrals, admin gifts, and creator
// invites. Ledger mechanics (stacking, grant_ends_at maintenance,
// milestone/invite settlement) live in internal/grants; this file
// owns the dashboard/admin queries and audit rows. Every admin
// mutation writes its audit_log row in the same transaction.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/grants"
)

// --- referrals (dashboard store) ---

// ReferralSummary returns the user's referral code and progress.
// The code is generated lazily on first read: 8 chars, unique,
// retrying on the (rare) collision or a concurrent first read.
func (s *DBStore) ReferralSummary(ctx context.Context, userID string,
	now time.Time) (ReferralSummary, error) {
	code, err := s.ensureReferralCode(ctx, userID)
	if err != nil {
		return ReferralSummary{}, err
	}
	summary := ReferralSummary{
		Code:      code,
		Link:      referralLinkBase + code,
		CapDays:   grants.ReferralMonthlyCapDays,
		Referrals: []ReferralEntry{},
	}
	if err := s.pool.QueryRow(ctx, `
		select count(*),
		       count(*) filter (where milestone_reached_at is not null)
		from public.referrals
		where referrer_user_id = $1`, userID).Scan(
		&summary.ReferredCount, &summary.MilestonesReached); err != nil {
		return ReferralSummary{}, fmt.Errorf("count referrals: %w", err)
	}
	summary.RewardDaysThisMonth, err =
		grants.ReferralRewardDaysThisMonth(ctx, s.pool, userID, now)
	if err != nil {
		return ReferralSummary{}, err
	}
	// Most recent 100 referred users; the counts above stay exact
	// totals even past the list cap.
	rows, err := s.pool.Query(ctx, `
		select u.github_login,
		       r.milestone_reached_at is not null,
		       (select count(*) from public.usage_events ue
		        join public.installations i
		          on i.id = ue.installation_id
		        where ue.status = 'completed'
		          and (i.owner_user_id = r.referred_user_id
		               or (i.account_type = 'user'
		                   and i.account_github_id = u.github_user_id)))
		from public.referrals r
		join public.users u on u.id = r.referred_user_id
		where r.referrer_user_id = $1
		order by r.created_at desc
		limit 100`, userID)
	if err != nil {
		return ReferralSummary{}, fmt.Errorf("list referrals: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var entry ReferralEntry
		if err := rows.Scan(&entry.Login, &entry.MilestoneReached,
			&entry.ReviewsCompleted); err != nil {
			return ReferralSummary{}, fmt.Errorf("scan referral: %w", err)
		}
		summary.Referrals = append(summary.Referrals, entry)
	}
	if err := rows.Err(); err != nil {
		return ReferralSummary{}, fmt.Errorf("list referrals: %w", err)
	}
	return summary, nil
}

func (s *DBStore) ensureReferralCode(ctx context.Context, userID string) (string, error) {
	for attempt := 0; attempt < 5; attempt++ {
		var code *string
		err := s.pool.QueryRow(ctx, `
			select referral_code from public.users where id = $1`,
			userID).Scan(&code)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		if err != nil {
			return "", fmt.Errorf("load referral code: %w", err)
		}
		if code != nil {
			return *code, nil
		}
		generated, err := generateCode(8)
		if err != nil {
			return "", fmt.Errorf("generate referral code: %w", err)
		}
		var stored string
		err = s.pool.QueryRow(ctx, `
			update public.users set referral_code = $2
			where id = $1 and referral_code is null
			returning referral_code`, userID, generated).Scan(&stored)
		if errors.Is(err, pgx.ErrNoRows) {
			continue // concurrent first read set it; re-read
		}
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				continue // code collision; generate another
			}
			return "", fmt.Errorf("store referral code: %w", err)
		}
		return stored, nil
	}
	return "", fmt.Errorf("generate referral code: too many collisions")
}

// AttributeReferral records attribution for a code presented at
// sign-in. Silent no-op when the code is unknown, the referrer is
// the user themself, the user was already referred (unique
// referred_user_id), or the user already has completed reviews —
// referral rewards are for bringing in new users, so an
// already-active account cannot be retroactively attributed and
// farmed for the milestone.
func (s *DBStore) AttributeReferral(ctx context.Context, userID, code string) error {
	if _, err := s.pool.Exec(ctx, `
		insert into public.referrals (referrer_user_id, referred_user_id)
		select referrer.id, $1
		from public.users referrer
		where referrer.referral_code = $2
		  and referrer.id <> $1
		  and not exists (
		    select 1 from public.usage_events ue
		    join public.installations i on i.id = ue.installation_id
		    where ue.status = 'completed'
		      and (i.owner_user_id = $1
		           or (i.account_type = 'user'
		               and i.account_github_id =
		                   (select github_user_id from public.users
		                    where id = $1))))
		on conflict (referred_user_id) do nothing`,
		userID, code); err != nil {
		return fmt.Errorf("attribute referral: %w", err)
	}
	return nil
}

// SetPendingInvite stores a presented invite code as pending
// redemption. Only a live invite (unredeemed, unrevoked,
// unexpired) is recorded; anything else is a silent no-op so a bad
// code never breaks sign-in. A newer invite replaces an older
// pending one (the older code stays redeemable by whoever holds
// it).
func (s *DBStore) SetPendingInvite(ctx context.Context, userID, code string) error {
	if _, err := s.pool.Exec(ctx, `
		update public.users u
		set pending_invite_id = ci.id
		from public.creator_invites ci
		where u.id = $1 and ci.code_hash = $2
		  and ci.redeemed_at is null
		  and ci.revoked_at is null
		  and ci.expires_at > now()`,
		userID, hashToken(code)); err != nil {
		return fmt.Errorf("set pending invite: %w", err)
	}
	return nil
}

// RedeemPendingInvite settles the pending invite if the user now
// has a personal installation (see grants.RedeemPendingInvite).
func (s *DBStore) RedeemPendingInvite(ctx context.Context, userID string) error {
	_, err := grants.RedeemPendingInvite(ctx, s.pool, userID, time.Now())
	return err
}

// --- admin gifts ---

// GiftInstallation stacks days of Pro onto an installation:
// starts at max(now, current grant_ends_at), so a gift during a
// trial or another grant extends instead of overlapping.
func (s *AdminDBStore) GiftInstallation(ctx context.Context, actorID,
	id string, days int, reason string, now time.Time) (
	AdminInstallation, ProGrant, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AdminInstallation{}, ProGrant{},
			fmt.Errorf("begin gift installation: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status string
	err = tx.QueryRow(ctx, `
		select status from public.installations
		where id = $1 for update`, id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminInstallation{}, ProGrant{}, ErrNotFound
	}
	if err != nil {
		return AdminInstallation{}, ProGrant{},
			fmt.Errorf("lock installation for gift: %w", err)
	}
	if status == "uninstalled" {
		return AdminInstallation{}, ProGrant{}, ErrConflict
	}
	grant, err := grants.CreateTx(ctx, tx, grants.CreateInput{
		InstallationID: id,
		Source:         grants.SourceAdminGift,
		Days:           days,
		Reason:         reason,
		CreatedBy:      &actorID,
		Metadata:       map[string]any{"days": days},
		Now:            now,
	})
	if err != nil {
		return AdminInstallation{}, ProGrant{}, err
	}
	if err := insertAudit(ctx, tx, actorID, "pro_gift_granted",
		"installation", id, map[string]any{
			"grant_id":  grant.ID,
			"days":      days,
			"reason":    reason,
			"starts_at": grant.StartsAt.Format(time.RFC3339),
			"ends_at":   grant.EndsAt.Format(time.RFC3339),
		}); err != nil {
		return AdminInstallation{}, ProGrant{}, err
	}
	inst, err := scanAdminInstallation(tx.QueryRow(ctx, `
		select `+adminInstallationColumns+`
		from public.installations i where i.id = $1`, id))
	if err != nil {
		return AdminInstallation{}, ProGrant{},
			fmt.Errorf("reload gifted installation: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return AdminInstallation{}, ProGrant{},
			fmt.Errorf("commit gift installation: %w", err)
	}
	return inst, proGrantFrom(grant), nil
}

// RevokeInstallationGift revokes the installation's active admin
// gifts (current and future-stacked, ends_at > now) and recomputes
// grant_ends_at from the remaining ledger — trial, referral, and
// invite grants keep running. Already-expired gifts are history
// and stay untouched.
func (s *AdminDBStore) RevokeInstallationGift(ctx context.Context,
	actorID, id, reason string, now time.Time) (
	AdminInstallation, int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AdminInstallation{}, 0,
			fmt.Errorf("begin revoke gift: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	err = tx.QueryRow(ctx, `
		select true from public.installations
		where id = $1 for update`, id).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminInstallation{}, 0, ErrNotFound
	}
	if err != nil {
		return AdminInstallation{}, 0,
			fmt.Errorf("lock installation for gift revoke: %w", err)
	}
	tag, err := tx.Exec(ctx, `
		update public.pro_grants
		set revoked_at = $2,
		    metadata = metadata ||
		      jsonb_build_object('revoke_reason', $3::text)
		where installation_id = $1
		  and grant_source = 'admin_gift'
		  and revoked_at is null
		  and ends_at > $2`, id, now, reason)
	if err != nil {
		return AdminInstallation{}, 0,
			fmt.Errorf("revoke admin gifts: %w", err)
	}
	revoked := int(tag.RowsAffected())
	ends, err := grants.RecomputeEndsAtTx(ctx, tx, id)
	if err != nil {
		return AdminInstallation{}, 0, err
	}
	var endsText any
	if ends != nil {
		endsText = ends.Format(time.RFC3339)
	}
	if err := insertAudit(ctx, tx, actorID, "pro_gift_revoked",
		"installation", id, map[string]any{
			"revoked_count": revoked,
			"reason":        reason,
			"grant_ends_at": endsText,
		}); err != nil {
		return AdminInstallation{}, 0, err
	}
	inst, err := scanAdminInstallation(tx.QueryRow(ctx, `
		select `+adminInstallationColumns+`
		from public.installations i where i.id = $1`, id))
	if err != nil {
		return AdminInstallation{}, 0,
			fmt.Errorf("reload installation after gift revoke: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return AdminInstallation{}, 0,
			fmt.Errorf("commit revoke gift: %w", err)
	}
	return inst, revoked, nil
}

// --- admin creator invites ---

const creatorInviteColumns = `
	ci.id, ci.label, ci.expires_at, ci.redeemed_by_user_id,
	u.github_login, ci.redeemed_installation_id, ci.redeemed_at,
	ci.revoked_at, ci.created_by, ci.created_at`

func scanCreatorInvite(row pgx.Row, now time.Time) (CreatorInvite, error) {
	var inv CreatorInvite
	err := row.Scan(&inv.ID, &inv.Label, &inv.ExpiresAt,
		&inv.RedeemedByUserID, &inv.RedeemedByLogin,
		&inv.RedeemedInstallationID, &inv.RedeemedAt, &inv.RevokedAt,
		&inv.CreatedBy, &inv.CreatedAt)
	if err == nil {
		inv.statusAt(now)
	}
	return inv, err
}

func (s *AdminDBStore) ListInvites(ctx context.Context,
	now time.Time) ([]CreatorInvite, error) {
	rows, err := s.pool.Query(ctx, `
		select `+creatorInviteColumns+`
		from public.creator_invites ci
		left join public.users u on u.id = ci.redeemed_by_user_id
		order by ci.created_at desc
		limit 200`)
	if err != nil {
		return nil, fmt.Errorf("list creator invites: %w", err)
	}
	defer rows.Close()
	invites := []CreatorInvite{}
	for rows.Next() {
		inv, err := scanCreatorInvite(rows, now)
		if err != nil {
			return nil, fmt.Errorf("scan creator invite: %w", err)
		}
		invites = append(invites, inv)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list creator invites: %w", err)
	}
	return invites, nil
}

// CreateInvite inserts one invite by code hash. The plaintext code
// never reaches the store. ErrConflict signals a hash collision so
// the handler regenerates.
func (s *AdminDBStore) CreateInvite(ctx context.Context, actorID,
	label, codeHash string, expiresAt, now time.Time) (CreatorInvite, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CreatorInvite{}, fmt.Errorf("begin create invite: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var inv CreatorInvite
	err = tx.QueryRow(ctx, `
		insert into public.creator_invites
		  (code_hash, label, expires_at, created_by, created_at)
		values ($1, $2, $3, $4, $5)
		returning id, label, expires_at, redeemed_by_user_id,
		          redeemed_installation_id, redeemed_at, revoked_at,
		          created_by, created_at`,
		codeHash, label, expiresAt, actorID, now).Scan(
		&inv.ID, &inv.Label, &inv.ExpiresAt, &inv.RedeemedByUserID,
		&inv.RedeemedInstallationID, &inv.RedeemedAt, &inv.RevokedAt,
		&inv.CreatedBy, &inv.CreatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return CreatorInvite{}, ErrConflict
		}
		return CreatorInvite{}, fmt.Errorf("insert creator invite: %w", err)
	}
	inv.statusAt(now)
	if err := insertAudit(ctx, tx, actorID, "creator_invite_created",
		"creator_invite", inv.ID, map[string]any{
			"label":      label,
			"expires_at": expiresAt.Format(time.RFC3339),
		}); err != nil {
		return CreatorInvite{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return CreatorInvite{}, fmt.Errorf("commit create invite: %w", err)
	}
	return inv, nil
}

// RevokeInvite revokes an unredeemed invite and clears any pending
// pointers to it. Redeemed invites answer ErrConflict; revoking an
// already-revoked invite is an idempotent no-op.
func (s *AdminDBStore) RevokeInvite(ctx context.Context, actorID,
	id string, now time.Time) (CreatorInvite, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CreatorInvite{}, fmt.Errorf("begin revoke invite: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Lock order matches RedeemPendingInvite (user rows first, then
	// the invite) so concurrent revoke/redeem cannot deadlock.
	if _, err := tx.Exec(ctx, `
		select id from public.users
		where pending_invite_id = $1 for update`, id); err != nil {
		return CreatorInvite{}, fmt.Errorf("lock pending invite users: %w", err)
	}
	var redeemedAt, revokedAt *time.Time
	err = tx.QueryRow(ctx, `
		select redeemed_at, revoked_at from public.creator_invites
		where id = $1 for update`, id).Scan(&redeemedAt, &revokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return CreatorInvite{}, ErrNotFound
	}
	if err != nil {
		return CreatorInvite{}, fmt.Errorf("lock creator invite: %w", err)
	}
	if redeemedAt != nil {
		return CreatorInvite{}, ErrConflict
	}
	if revokedAt == nil {
		if _, err := tx.Exec(ctx, `
			update public.creator_invites set revoked_at = $2
			where id = $1`, id, now); err != nil {
			return CreatorInvite{}, fmt.Errorf("revoke creator invite: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			update public.users set pending_invite_id = null
			where pending_invite_id = $1`, id); err != nil {
			return CreatorInvite{}, fmt.Errorf("clear pending invite: %w", err)
		}
		if err := insertAudit(ctx, tx, actorID, "creator_invite_revoked",
			"creator_invite", id, map[string]any{}); err != nil {
			return CreatorInvite{}, err
		}
	}
	inv, err := scanCreatorInvite(tx.QueryRow(ctx, `
		select `+creatorInviteColumns+`
		from public.creator_invites ci
		left join public.users u on u.id = ci.redeemed_by_user_id
		where ci.id = $1`, id), now)
	if err != nil {
		return CreatorInvite{}, fmt.Errorf("reload creator invite: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return CreatorInvite{}, fmt.Errorf("commit revoke invite: %w", err)
	}
	return inv, nil
}
