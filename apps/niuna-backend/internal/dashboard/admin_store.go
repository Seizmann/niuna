package dashboard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/plan"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/review"
)

// AdminDBStore is the Postgres implementation of AdminStore. Every
// mutation writes its audit_log row in the same transaction, so the
// audit trail can never claim a change that rolled back (or miss
// one that committed). Audit metadata carries statuses/labels only —
// never PII, API keys, or TOTP material.
type AdminDBStore struct {
	pool *pgxpool.Pool
}

// NewAdminDBStore builds the admin store on the shared pool.
func NewAdminDBStore(pool *pgxpool.Pool) *AdminDBStore {
	return &AdminDBStore{pool: pool}
}

func insertAudit(ctx context.Context, tx pgx.Tx, actorID, action,
	targetType, targetID string, metadata map[string]any) error {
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

func (s *AdminDBStore) AdminSessionByHash(ctx context.Context, tokenHash string) (AdminSession, error) {
	var session AdminSession
	session.TokenHash = tokenHash
	err := s.pool.QueryRow(ctx, `
		select u.id, u.github_user_id, u.github_login, u.display_name,
		       u.avatar_url, u.email, u.status, u.is_admin,
		       u.totp_enabled_at is not null
		         and u.totp_secret_encrypted is not null,
		       s.admin_elevated_until
		from public.sessions s
		join public.users u on u.id = s.user_id
		where s.token_hash = $1 and s.expires_at > now()`,
		tokenHash).Scan(
		&session.User.ID, &session.User.GitHubUserID, &session.User.Login,
		&session.User.DisplayName, &session.User.AvatarURL,
		&session.User.Email, &session.User.Status, &session.IsAdmin,
		&session.TOTPEnabled, &session.ElevatedUntil)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminSession{}, ErrNotFound
	}
	if err != nil {
		return AdminSession{}, fmt.Errorf("load admin session: %w", err)
	}
	session.User.IsAdmin = session.IsAdmin
	return session, nil
}

func (s *AdminDBStore) Overview(ctx context.Context, now time.Time) (AdminOverview, error) {
	var o AdminOverview
	o.GeneratedAt = now
	o.Health.Database = "ok"

	err := s.pool.QueryRow(ctx, `
		select count(*),
		       count(*) filter (where status = 'active'),
		       count(*) filter (where status = 'blocked'),
		       count(*) filter (where status = 'suspended'),
		       count(*) filter (where status = 'uninstalled'),
		       count(*) filter (where status <> 'uninstalled'
		         and plan = 'free'
		         and (trial_ends_at is null or trial_ends_at <= $1)
		         and (grant_ends_at is null or grant_ends_at <= $1)),
		       count(*) filter (where status <> 'uninstalled'
		         and (plan = 'paid' or trial_ends_at > $1
		              or grant_ends_at > $1)),
		       count(*) filter (where status <> 'uninstalled'
		         and trial_ends_at > $1),
		       count(*) filter (where status <> 'uninstalled'
		         and grant_ends_at > $1)
		from public.installations`, now).Scan(
		&o.Installations.Total, &o.Installations.Active,
		&o.Installations.Blocked, &o.Installations.Suspended,
		&o.Installations.Uninstalled, &o.Plans.Free, &o.Plans.Paid,
		&o.ActiveTrials, &o.ActiveGrants)
	if err != nil {
		return o, fmt.Errorf("overview installations: %w", err)
	}
	if err := s.pool.QueryRow(ctx, `
		select count(*) from public.repositories
		where is_active and removed_at is null`).Scan(&o.ActiveRepositories); err != nil {
		return o, fmt.Errorf("overview repositories: %w", err)
	}
	if err := s.pool.QueryRow(ctx, `
		select count(*),
		       count(*) filter (where status = 'active'),
		       count(*) filter (where status = 'blocked')
		from public.users`).Scan(
		&o.Users.Total, &o.Users.Active, &o.Users.Blocked); err != nil {
		return o, fmt.Errorf("overview users: %w", err)
	}
	// Completed usage = counted reviews/commands. Today is the UTC
	// calendar day containing now.
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if err := s.pool.QueryRow(ctx, `
		select count(*) filter (where completed_at >= $1),
		       count(*)
		from public.usage_events
		where status = 'completed' and completed_at >= $2`,
		dayStart, now.AddDate(0, 0, -30)).Scan(
		&o.Reviews.Today, &o.Reviews.Last30Days); err != nil {
		return o, fmt.Errorf("overview reviews: %w", err)
	}
	if err := s.pool.QueryRow(ctx, `
		select count(*) filter (where status = 'queued'),
		       count(*) filter (where status = 'running'),
		       count(*) filter (where status = 'failed'),
		       count(*) filter (where status = 'dead')
		from public.jobs`).Scan(
		&o.Health.Jobs.Queued, &o.Health.Jobs.Running,
		&o.Health.Jobs.Failed, &o.Health.Jobs.Dead); err != nil {
		return o, fmt.Errorf("overview jobs: %w", err)
	}

	// 14-day UTC series ending today, zero-filled.
	seriesStart := dayStart.AddDate(0, 0, -13)
	counts := make(map[string]int, 14)
	rows, err := s.pool.Query(ctx, `
		select (completed_at at time zone 'utc')::date, count(*)
		from public.usage_events
		where status = 'completed' and completed_at >= $1
		group by 1`, seriesStart)
	if err != nil {
		return o, fmt.Errorf("overview reviews series: %w", err)
	}
	for rows.Next() {
		var day time.Time
		var count int
		if err := rows.Scan(&day, &count); err != nil {
			rows.Close()
			return o, fmt.Errorf("scan reviews series: %w", err)
		}
		counts[day.Format("2006-01-02")] = count
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return o, fmt.Errorf("overview reviews series: %w", err)
	}
	o.ReviewsSeries = make([]ReviewsDay, 0, 14)
	for i := range 14 {
		date := seriesStart.AddDate(0, 0, i).Format("2006-01-02")
		o.ReviewsSeries = append(o.ReviewsSeries,
			ReviewsDay{Date: date, Count: counts[date]})
	}

	o.RecentActivity, err = s.recentAudit(ctx, 10)
	if err != nil {
		return o, err
	}
	o.RecentReviews, err = s.recentReviews(ctx, 10)
	if err != nil {
		return o, err
	}
	return o, nil
}

func (s *AdminDBStore) recentAudit(ctx context.Context, limit int) ([]AuditEntry, error) {
	rows, err := s.pool.Query(ctx, `
		select id, actor_user_id, action, target_type, target_id,
		       metadata, created_at
		from public.audit_log
		order by created_at desc
		limit $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("list recent audit: %w", err)
	}
	defer rows.Close()
	entries := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.ID, &e.ActorUserID, &e.Action,
			&e.TargetType, &e.TargetID, &e.Metadata, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan audit entry: %w", err)
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list recent audit: %w", err)
	}
	return entries, nil
}

func (s *AdminDBStore) recentReviews(ctx context.Context, limit int) ([]AdminRecentReview, error) {
	rows, err := s.pool.Query(ctx, `
		select r.full_name, i.account_login, rv.pr_number, rv.status,
		       rv.last_reviewed_at, rv.updated_at
		from public.reviews rv
		join public.repositories r on r.id = rv.repository_id
		join public.installations i on i.id = rv.installation_id
		order by rv.updated_at desc
		limit $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("list recent reviews: %w", err)
	}
	defer rows.Close()
	reviews := []AdminRecentReview{}
	for rows.Next() {
		var entry AdminRecentReview
		if err := rows.Scan(&entry.Repository, &entry.AccountLogin,
			&entry.PRNumber, &entry.Status, &entry.LastReviewedAt,
			&entry.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan recent review: %w", err)
		}
		reviews = append(reviews, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list recent reviews: %w", err)
	}
	return reviews, nil
}

// escapeLike escapes a user search term for ILIKE ... ESCAPE '\'.
func escapeLike(term string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + replacer.Replace(term) + "%"
}

const adminInstallationColumns = `
	i.id, i.github_installation_id, i.account_login, i.account_type,
	i.plan, i.status, i.owner_user_id,
	i.trial_claimed_at, i.trial_ends_at, i.grant_ends_at,
	(select count(*) from public.repositories r
	 where r.installation_id = i.id and r.is_active
	   and r.removed_at is null),
	(select count(*) from public.repositories r
	 where r.installation_id = i.id and r.removed_at is null),
	(select count(*) from public.usage_events ue
	 where ue.installation_id = i.id and ue.status = 'completed'
	   and ue.completed_at >= now() - interval '30 days'),
	i.cycle_started_at, i.installed_at, i.uninstalled_at,
	i.created_at, i.updated_at`

func scanAdminInstallation(row pgx.Row) (AdminInstallation, error) {
	var inst AdminInstallation
	err := row.Scan(&inst.ID, &inst.GitHubInstallationID,
		&inst.AccountLogin, &inst.AccountType, &inst.Plan, &inst.Status,
		&inst.OwnerUserID, &inst.TrialClaimedAt, &inst.TrialEndsAt,
		&inst.GrantEndsAt,
		&inst.ActiveRepositories,
		&inst.TotalRepositories, &inst.ReviewsLast30Days,
		&inst.CycleStartedAt, &inst.InstalledAt, &inst.UninstalledAt,
		&inst.CreatedAt, &inst.UpdatedAt)
	if err == nil {
		now := time.Now()
		inst.EffectivePlan = plan.Effective(inst.Plan, inst.TrialEndsAt,
			inst.GrantEndsAt, now)
		inst.TrialActive = plan.TrialActive(inst.TrialEndsAt, now)
		inst.GrantActive = plan.GrantActive(inst.GrantEndsAt, now)
	}
	return inst, err
}

func (s *AdminDBStore) ListInstallations(ctx context.Context, f AdminListFilter) ([]AdminInstallation, int, error) {
	var where []string
	var args []any
	add := func(clause string, arg any) {
		args = append(args, arg)
		where = append(where, fmt.Sprintf(clause, len(args)))
	}
	if f.Query != "" {
		add(`(i.account_login ilike $%d escape '\'
		      or i.github_installation_id::text = $%d)`, escapeLike(f.Query))
		// The clause references the same placeholder twice; the
		// exact-ID comparison needs the raw term, so bind it next
		// and rewrite the second reference.
		args = append(args, f.Query)
		where[len(where)-1] = fmt.Sprintf(
			`(i.account_login ilike $%d escape '\'
			  or i.github_installation_id::text = $%d)`,
			len(args)-1, len(args))
	}
	switch f.Plan {
	case "paid":
		// Effective plan: stored paid, active star trial, or
		// active Pro grant.
		where = append(where, "(i.plan = 'paid' or i.trial_ends_at > now() or i.grant_ends_at > now())")
	case "free":
		where = append(where,
			"(i.plan = 'free' and (i.trial_ends_at is null or i.trial_ends_at <= now()) and (i.grant_ends_at is null or i.grant_ends_at <= now()))")
	}
	if f.Status != "" {
		add("i.status = $%d", f.Status)
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " where " + strings.Join(where, " and ")
	}

	var total int
	if err := s.pool.QueryRow(ctx,
		`select count(*) from public.installations i`+whereSQL,
		args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count admin installations: %w", err)
	}
	rows, err := s.pool.Query(ctx, `
		select `+adminInstallationColumns+`
		from public.installations i`+whereSQL+`
		order by i.created_at desc, i.account_login
		limit $`+fmt.Sprint(len(args)+1)+` offset $`+fmt.Sprint(len(args)+2),
		append(args, f.PageSize, (f.Page-1)*f.PageSize)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list admin installations: %w", err)
	}
	defer rows.Close()
	items := []AdminInstallation{}
	for rows.Next() {
		inst, err := scanAdminInstallation(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan admin installation: %w", err)
		}
		items = append(items, inst)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("list admin installations: %w", err)
	}
	return items, total, nil
}

func (s *AdminDBStore) InstallationDetail(ctx context.Context, id string, now time.Time) (AdminInstallationDetail, error) {
	var detail AdminInstallationDetail
	inst, err := scanAdminInstallation(s.pool.QueryRow(ctx, `
		select `+adminInstallationColumns+`
		from public.installations i where i.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return detail, ErrNotFound
	}
	if err != nil {
		return detail, fmt.Errorf("load admin installation: %w", err)
	}
	detail.Installation = inst

	rows, err := s.pool.Query(ctx, `
		select id, github_repo_id, full_name, is_private, is_active,
		       is_enabled, language, removed_at is not null
		from public.repositories
		where installation_id = $1
		order by (removed_at is null) desc, full_name`, id)
	if err != nil {
		return detail, fmt.Errorf("list admin repositories: %w", err)
	}
	defer rows.Close()
	detail.Repositories = []AdminRepository{}
	for rows.Next() {
		var repo AdminRepository
		if err := rows.Scan(&repo.ID, &repo.GitHubRepoID, &repo.FullName,
			&repo.IsPrivate, &repo.Active, &repo.Enabled, &repo.Language,
			&repo.Removed); err != nil {
			return detail, fmt.Errorf("scan admin repository: %w", err)
		}
		detail.Repositories = append(detail.Repositories, repo)
	}
	if err := rows.Err(); err != nil {
		return detail, fmt.Errorf("list admin repositories: %w", err)
	}

	start, end, _, excludeTrial := review.UsageWindow(
		inst.Plan, inst.TrialClaimedAt, inst.TrialEndsAt,
		inst.GrantEndsAt, inst.CycleStartedAt, now)
	var excludeStart, excludeEnd *time.Time
	if excludeTrial {
		excludeStart, excludeEnd = inst.TrialClaimedAt, inst.TrialEndsAt
	}
	if err := s.pool.QueryRow(ctx, `
		select count(*) filter (where created_at >= $2
		                          and created_at < $3
		                          and ($5::timestamptz is null
		                               or created_at < $5
		                               or created_at >= $6)),
		       count(*) filter (where completed_at >= $4),
		       count(*)
		from public.usage_events
		where installation_id = $1 and status = 'completed'`,
		id, start, end, now.AddDate(0, 0, -30),
		excludeStart, excludeEnd).Scan(
		&detail.UsageCurrentCycle, &detail.UsageLast30Days,
		&detail.UsageTotal); err != nil {
		return detail, fmt.Errorf("count admin installation usage: %w", err)
	}

	subscription, err := (&DBStore{pool: s.pool}).Subscription(ctx, id)
	if err != nil {
		return detail, err
	}
	detail.Subscription = subscription
	return detail, nil
}

// SetInstallationBlocked flips installations.status between blocked
// and active. Blocked installations stop receiving reviews: the
// webhook enqueue path ignores non-active installations, the review
// engine skips them, and the installation upsert preserves blocked
// across GitHub events (all pre-existing). Queued jobs are cancelled
// here so nothing already waiting runs after the block.
func (s *AdminDBStore) SetInstallationBlocked(ctx context.Context, actorID, id string, blocked bool) (AdminInstallation, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AdminInstallation{}, fmt.Errorf("begin block installation: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status string
	err = tx.QueryRow(ctx, `
		select status from public.installations
		where id = $1 for update`, id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminInstallation{}, ErrNotFound
	}
	if err != nil {
		return AdminInstallation{}, fmt.Errorf("lock installation: %w", err)
	}

	target := "active"
	action := "installation_unblocked"
	if blocked {
		target = "blocked"
		action = "installation_blocked"
	}
	if status != target {
		allowed := (blocked && (status == "active" || status == "suspended")) ||
			(!blocked && status == "blocked")
		if !allowed {
			return AdminInstallation{}, ErrConflict
		}
		if _, err := tx.Exec(ctx, `
			update public.installations set status = $2 where id = $1`,
			id, target); err != nil {
			return AdminInstallation{}, fmt.Errorf("update installation status: %w", err)
		}
		var cancelled int64
		if blocked {
			tag, err := tx.Exec(ctx, `
				update public.jobs
				set status = 'dead', locked_at = null, locked_by = null,
				    last_error = 'installation blocked by admin'
				where installation_id = $1 and status = 'queued'`, id)
			if err != nil {
				return AdminInstallation{}, fmt.Errorf("cancel queued jobs on block: %w", err)
			}
			cancelled = tag.RowsAffected()
		}
		if err := insertAudit(ctx, tx, actorID, action, "installation", id,
			map[string]any{
				"previous_status":       status,
				"new_status":            target,
				"queued_jobs_cancelled": cancelled,
			}); err != nil {
			return AdminInstallation{}, err
		}
	}
	inst, err := scanAdminInstallation(tx.QueryRow(ctx, `
		select `+adminInstallationColumns+`
		from public.installations i where i.id = $1`, id))
	if err != nil {
		return AdminInstallation{}, fmt.Errorf("reload installation: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return AdminInstallation{}, fmt.Errorf("commit block installation: %w", err)
	}
	return inst, nil
}

const adminUserColumns = `
	u.id, u.github_user_id, u.github_login, u.display_name,
	u.avatar_url, u.email, u.is_admin, u.status,
	(select count(*) from public.user_installations ui
	 where ui.user_id = u.id),
	u.last_login_at, u.created_at`

func scanAdminUser(row pgx.Row) (AdminUser, error) {
	var user AdminUser
	err := row.Scan(&user.ID, &user.GitHubUserID, &user.Login,
		&user.DisplayName, &user.AvatarURL, &user.Email, &user.IsAdmin,
		&user.Status, &user.InstallationsCount, &user.LastLoginAt,
		&user.CreatedAt)
	return user, err
}

func (s *AdminDBStore) ListUsers(ctx context.Context, f AdminListFilter) ([]AdminUser, int, error) {
	var where []string
	var args []any
	if f.Query != "" {
		args = append(args, escapeLike(f.Query))
		where = append(where, fmt.Sprintf(
			`(u.github_login ilike $%d escape '\'
			  or coalesce(u.display_name, '') ilike $%d escape '\'
			  or coalesce(u.email, '') ilike $%d escape '\')`,
			len(args), len(args), len(args)))
	}
	if f.Status != "" {
		args = append(args, f.Status)
		where = append(where, fmt.Sprintf("u.status = $%d", len(args)))
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " where " + strings.Join(where, " and ")
	}
	var total int
	if err := s.pool.QueryRow(ctx,
		`select count(*) from public.users u`+whereSQL,
		args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count admin users: %w", err)
	}
	rows, err := s.pool.Query(ctx, `
		select `+adminUserColumns+`
		from public.users u`+whereSQL+`
		order by u.created_at desc, u.github_login
		limit $`+fmt.Sprint(len(args)+1)+` offset $`+fmt.Sprint(len(args)+2),
		append(args, f.PageSize, (f.Page-1)*f.PageSize)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list admin users: %w", err)
	}
	defer rows.Close()
	items := []AdminUser{}
	for rows.Next() {
		user, err := scanAdminUser(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan admin user: %w", err)
		}
		items = append(items, user)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("list admin users: %w", err)
	}
	return items, total, nil
}

// SetUserBlocked flips users.status between blocked and active.
// Blocking also deletes the user's sessions; sign-in and the session
// middleware already reject non-active users, so a blocked user can
// neither sign in nor use an existing session.
func (s *AdminDBStore) SetUserBlocked(ctx context.Context, actorID, id string, blocked bool) (AdminUser, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AdminUser{}, fmt.Errorf("begin block user: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status string
	err = tx.QueryRow(ctx, `
		select status from public.users where id = $1 for update`,
		id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminUser{}, ErrNotFound
	}
	if err != nil {
		return AdminUser{}, fmt.Errorf("lock user: %w", err)
	}
	target := "active"
	action := "user_unblocked"
	if blocked {
		target = "blocked"
		action = "user_blocked"
	}
	if status != target {
		allowed := (blocked && status == "active") ||
			(!blocked && status == "blocked")
		if !allowed {
			return AdminUser{}, ErrConflict
		}
		if _, err := tx.Exec(ctx, `
			update public.users set status = $2 where id = $1`,
			id, target); err != nil {
			return AdminUser{}, fmt.Errorf("update user status: %w", err)
		}
		if blocked {
			if _, err := tx.Exec(ctx, `
				delete from public.sessions where user_id = $1`, id); err != nil {
				return AdminUser{}, fmt.Errorf("delete blocked user sessions: %w", err)
			}
		}
		if err := insertAudit(ctx, tx, actorID, action, "user", id,
			map[string]any{
				"previous_status": status,
				"new_status":      target,
			}); err != nil {
			return AdminUser{}, err
		}
	}
	user, err := scanAdminUser(tx.QueryRow(ctx, `
		select `+adminUserColumns+`
		from public.users u where u.id = $1`, id))
	if err != nil {
		return AdminUser{}, fmt.Errorf("reload user: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return AdminUser{}, fmt.Errorf("commit block user: %w", err)
	}
	return user, nil
}

func (s *AdminDBStore) BillingSummary(ctx context.Context, now time.Time) (AdminBilling, error) {
	var b AdminBilling
	b.Currency = "USD"
	b.GeneratedAt = now
	b.Subscriptions.ByStatus = map[string]int{
		"active": 0, "past_due": 0, "paused": 0, "cancelled": 0, "expired": 0,
	}
	b.Subscriptions.ByPlan = map[string]int{"free": 0, "paid": 0}
	b.InstallationsByPlan = map[string]int{"free": 0, "paid": 0}
	b.RecentOrders = []AdminOrder{}

	rows, err := s.pool.Query(ctx, `
		select status, plan, count(*) from public.subscriptions
		group by status, plan`)
	if err != nil {
		return b, fmt.Errorf("billing subscription counts: %w", err)
	}
	for rows.Next() {
		var status, plan string
		var count int
		if err := rows.Scan(&status, &plan, &count); err != nil {
			rows.Close()
			return b, fmt.Errorf("scan subscription counts: %w", err)
		}
		b.Subscriptions.Total += count
		b.Subscriptions.ByStatus[status] += count
		b.Subscriptions.ByPlan[plan] += count
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return b, fmt.Errorf("billing subscription counts: %w", err)
	}

	var freeInstallations, paidInstallations int
	if err := s.pool.QueryRow(ctx, `
		select count(*) filter (where status <> 'uninstalled' and plan = 'free'),
		       count(*) filter (where status <> 'uninstalled' and plan = 'paid'),
		       count(*) filter (where status = 'active' and plan = 'paid')
		from public.installations`).Scan(
		&freeInstallations, &paidInstallations,
		&b.PaidActiveInstallations); err != nil {
		return b, fmt.Errorf("billing installation counts: %w", err)
	}
	b.InstallationsByPlan["free"] = freeInstallations
	b.InstallationsByPlan["paid"] = paidInstallations
	b.MRRCents = b.PaidActiveInstallations * ProPriceCents

	orderRows, err := s.pool.Query(ctx, `
		select be.id, be.installation_id, i.account_login,
		       be.event_type, be.created_at
		from public.billing_events be
		left join public.installations i on i.id = be.installation_id
		where be.event_type like 'order.%'
		order by be.created_at desc
		limit 20`)
	if err != nil {
		return b, fmt.Errorf("billing recent orders: %w", err)
	}
	defer orderRows.Close()
	for orderRows.Next() {
		var order AdminOrder
		if err := orderRows.Scan(&order.ID, &order.InstallationID,
			&order.AccountLogin, &order.EventType, &order.CreatedAt); err != nil {
			return b, fmt.Errorf("scan billing order: %w", err)
		}
		order.Status = strings.TrimPrefix(order.EventType, "order.")
		order.AmountCents = ProPriceCents
		if order.Status == "refunded" {
			order.AmountCents = -ProPriceCents
		}
		b.RecentOrders = append(b.RecentOrders, order)
	}
	if err := orderRows.Err(); err != nil {
		return b, fmt.Errorf("billing recent orders: %w", err)
	}

	if err := s.pool.QueryRow(ctx, `
		select count(*) filter (where event_type = 'order.paid'),
		       count(*) filter (where event_type = 'order.refunded')
		from public.billing_events
		where created_at >= $1`, now.AddDate(0, 0, -30)).Scan(
		&b.Last30Days.PaidOrders, &b.Last30Days.RefundedOrders); err != nil {
		return b, fmt.Errorf("billing last-30-days orders: %w", err)
	}
	b.Last30Days.GrossCents =
		(b.Last30Days.PaidOrders - b.Last30Days.RefundedOrders) * ProPriceCents
	b.Last30Days.PolarFeeEstimateCents =
		b.Last30Days.PaidOrders * PolarFeeCents(ProPriceCents)
	b.Last30Days.PayoutEstimateCents =
		b.Last30Days.GrossCents - b.Last30Days.PolarFeeEstimateCents
	return b, nil
}

// --- LLM models ---

const adminModelColumns = `
	id, tier, label, base_url, model,
	api_key_encrypted is not null, priority, enabled, temperature,
	max_output_tokens, timeout_seconds, created_at, updated_at`

func scanAdminModel(row pgx.Row) (AdminModel, error) {
	var m AdminModel
	err := row.Scan(&m.ID, &m.Tier, &m.Label, &m.BaseURL, &m.Model,
		&m.KeySet, &m.Priority, &m.Enabled, &m.Temperature,
		&m.MaxOutputTokens, &m.TimeoutSeconds, &m.CreatedAt, &m.UpdatedAt)
	return m, err
}

func listModelsTx(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, tier string) ([]AdminModel, error) {
	query := `select ` + adminModelColumns + ` from public.llm_models`
	var args []any
	if tier != "" {
		query += ` where tier = $1`
		args = append(args, tier)
	}
	query += ` order by tier, priority, created_at`
	rows, err := q.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list llm models: %w", err)
	}
	defer rows.Close()
	models := []AdminModel{}
	for rows.Next() {
		m, err := scanAdminModel(rows)
		if err != nil {
			return nil, fmt.Errorf("scan llm model: %w", err)
		}
		models = append(models, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list llm models: %w", err)
	}
	return models, nil
}

func (s *AdminDBStore) ListModels(ctx context.Context) ([]AdminModel, error) {
	return listModelsTx(ctx, s.pool, "")
}

func (s *AdminDBStore) CreateModel(ctx context.Context, actorID string, in ModelInput) (AdminModel, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AdminModel{}, fmt.Errorf("begin create model: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	priority := 10
	if in.Priority != nil {
		priority = *in.Priority
	} else if err := tx.QueryRow(ctx, `
		select coalesce(max(priority), 0) + 10
		from public.llm_models where tier = $1`, in.Tier).Scan(&priority); err != nil {
		return AdminModel{}, fmt.Errorf("assign model priority: %w", err)
	}
	model, err := scanAdminModel(tx.QueryRow(ctx, `
		insert into public.llm_models
		  (tier, label, base_url, model, api_key_encrypted, priority,
		   enabled, temperature, max_output_tokens, timeout_seconds)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		returning `+adminModelColumns,
		in.Tier, in.Label, in.BaseURL, in.Model, in.APIKeyEncrypted,
		priority, in.Enabled, in.Temperature, in.MaxOutputTokens,
		in.TimeoutSeconds))
	if err != nil {
		return AdminModel{}, fmt.Errorf("insert llm model: %w", err)
	}
	if err := insertAudit(ctx, tx, actorID, "llm_model_created",
		"llm_model", model.ID, map[string]any{
			"tier": model.Tier, "label": model.Label, "model": model.Model,
		}); err != nil {
		return AdminModel{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return AdminModel{}, fmt.Errorf("commit create model: %w", err)
	}
	return model, nil
}

func (s *AdminDBStore) UpdateModel(ctx context.Context, actorID, id string, patch ModelPatch) (AdminModel, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AdminModel{}, fmt.Errorf("begin update model: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	if err := tx.QueryRow(ctx, `
		select true from public.llm_models where id = $1 for update`,
		id).Scan(&exists); errors.Is(err, pgx.ErrNoRows) {
		return AdminModel{}, ErrNotFound
	} else if err != nil {
		return AdminModel{}, fmt.Errorf("lock llm model: %w", err)
	}
	model, err := scanAdminModel(tx.QueryRow(ctx, `
		update public.llm_models set
		  tier = coalesce($2, tier),
		  label = coalesce($3, label),
		  base_url = coalesce($4, base_url),
		  model = coalesce($5, model),
		  api_key_encrypted = coalesce($6, api_key_encrypted),
		  priority = coalesce($7, priority),
		  enabled = coalesce($8, enabled),
		  temperature = coalesce($9, temperature),
		  max_output_tokens = coalesce($10, max_output_tokens),
		  timeout_seconds = coalesce($11, timeout_seconds)
		where id = $1
		returning `+adminModelColumns,
		id, patch.Tier, patch.Label, patch.BaseURL, patch.Model,
		patch.APIKeyEncrypted, patch.Priority, patch.Enabled,
		patch.Temperature, patch.MaxOutputTokens, patch.TimeoutSeconds))
	if err != nil {
		return AdminModel{}, fmt.Errorf("update llm model: %w", err)
	}
	fields := []string{}
	for name, set := range map[string]bool{
		"tier": patch.Tier != nil, "label": patch.Label != nil,
		"base_url": patch.BaseURL != nil, "model": patch.Model != nil,
		"api_key":           patch.APIKeyEncrypted != nil,
		"priority":          patch.Priority != nil,
		"enabled":           patch.Enabled != nil,
		"temperature":       patch.Temperature != nil,
		"max_output_tokens": patch.MaxOutputTokens != nil,
		"timeout_seconds":   patch.TimeoutSeconds != nil,
	} {
		if set {
			fields = append(fields, name)
		}
	}
	if err := insertAudit(ctx, tx, actorID, "llm_model_updated",
		"llm_model", model.ID, map[string]any{
			"tier": model.Tier, "label": model.Label,
			"model": model.Model, "fields": fields,
		}); err != nil {
		return AdminModel{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return AdminModel{}, fmt.Errorf("commit update model: %w", err)
	}
	return model, nil
}

func (s *AdminDBStore) DeleteModel(ctx context.Context, actorID, id string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin delete model: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var tier, label, model string
	err = tx.QueryRow(ctx, `
		delete from public.llm_models where id = $1
		returning tier, label, model`, id).Scan(&tier, &label, &model)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("delete llm model: %w", err)
	}
	if err := insertAudit(ctx, tx, actorID, "llm_model_deleted",
		"llm_model", id, map[string]any{
			"tier": tier, "label": label, "model": model,
		}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit delete model: %w", err)
	}
	return nil
}

func (s *AdminDBStore) ReorderModels(ctx context.Context, actorID, tier string, ids []string) ([]AdminModel, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin reorder models: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		select id from public.llm_models where tier = $1 for update`, tier)
	if err != nil {
		return nil, fmt.Errorf("lock tier models: %w", err)
	}
	current := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan tier model id: %w", err)
		}
		current[id] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("lock tier models: %w", err)
	}
	if len(current) != len(ids) {
		return nil, ErrConflict
	}
	for _, id := range ids {
		if !current[id] {
			return nil, ErrConflict
		}
	}
	for i, id := range ids {
		if _, err := tx.Exec(ctx, `
			update public.llm_models set priority = $2 where id = $1`,
			id, (i+1)*10); err != nil {
			return nil, fmt.Errorf("reorder llm model: %w", err)
		}
	}
	if err := insertAudit(ctx, tx, actorID, "llm_models_reordered",
		"llm_model", tier, map[string]any{
			"tier": tier, "count": len(ids),
		}); err != nil {
		return nil, err
	}
	models, err := listModelsTx(ctx, tx, tier)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit reorder models: %w", err)
	}
	return models, nil
}

// --- TOTP ---

func (s *AdminDBStore) LoadTOTP(ctx context.Context, userID string) (TOTPState, error) {
	var state TOTPState
	err := s.pool.QueryRow(ctx, `
		select totp_secret_encrypted, totp_pending_secret_encrypted,
		       totp_enabled_at, totp_last_used_step,
		       totp_failed_attempts, totp_locked_until
		from public.users where id = $1`, userID).Scan(
		&state.ActiveSecretEncrypted, &state.PendingSecretEncrypted,
		&state.EnabledAt, &state.LastUsedStep, &state.FailedAttempts,
		&state.LockedUntil)
	if errors.Is(err, pgx.ErrNoRows) {
		return state, ErrNotFound
	}
	if err != nil {
		return state, fmt.Errorf("load totp state: %w", err)
	}
	return state, nil
}

func (s *AdminDBStore) SetPendingTOTP(ctx context.Context, actorID string, secretEncrypted []byte) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin totp enrollment: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		update public.users
		set totp_pending_secret_encrypted = $2
		where id = $1`, actorID, secretEncrypted)
	if err != nil {
		return fmt.Errorf("store pending totp secret: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := insertAudit(ctx, tx, actorID, "totp_enrollment_started",
		"user", actorID, map[string]any{}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit totp enrollment: %w", err)
	}
	return nil
}

func (s *AdminDBStore) RecordTOTPFailure(ctx context.Context, userID string, now time.Time) (int, *time.Time, error) {
	var attempts int
	var lockedUntil *time.Time
	err := s.pool.QueryRow(ctx, `
		update public.users set
		  totp_failed_attempts = totp_failed_attempts + 1,
		  totp_locked_until = case
		    when totp_failed_attempts + 1 >= $3 then $2::timestamptz
		    else totp_locked_until end
		where id = $1
		returning totp_failed_attempts, totp_locked_until`,
		userID, now.Add(totpLockout), totpMaxFailures).Scan(
		&attempts, &lockedUntil)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, ErrNotFound
	}
	if err != nil {
		return 0, nil, fmt.Errorf("record totp failure: %w", err)
	}
	return attempts, lockedUntil, nil
}

func (s *AdminDBStore) ApplyTOTPSuccess(ctx context.Context, in TOTPSuccess) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin totp success: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Lock the user row so concurrent verifications serialize on
	// replay/recovery consumption.
	var pending []byte
	err = tx.QueryRow(ctx, `
		select totp_pending_secret_encrypted from public.users
		where id = $1 for update`, in.UserID).Scan(&pending)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lock user for totp: %w", err)
	}
	if in.PromotePending && len(pending) == 0 {
		return ErrConflict
	}

	if in.ConsumeRecoveryHash != "" {
		tag, err := tx.Exec(ctx, `
			update public.user_recovery_codes
			set used_at = now()
			where user_id = $1 and code_hash = $2 and used_at is null`,
			in.UserID, in.ConsumeRecoveryHash)
		if err != nil {
			return fmt.Errorf("consume recovery code: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
	}

	if _, err := tx.Exec(ctx, `
		update public.users set
		  totp_secret_encrypted = case when $2
		    then totp_pending_secret_encrypted
		    else totp_secret_encrypted end,
		  totp_enabled_at = case when $2 then now()
		    else totp_enabled_at end,
		  totp_pending_secret_encrypted = null,
		  totp_last_used_step = coalesce($3, totp_last_used_step),
		  totp_failed_attempts = 0,
		  totp_locked_until = null
		where id = $1`,
		in.UserID, in.PromotePending, in.Step); err != nil {
		return fmt.Errorf("apply totp success: %w", err)
	}

	if in.RecoveryCodeHashes != nil {
		if _, err := tx.Exec(ctx, `
			delete from public.user_recovery_codes where user_id = $1`,
			in.UserID); err != nil {
			return fmt.Errorf("replace recovery codes: %w", err)
		}
		for _, hash := range in.RecoveryCodeHashes {
			if _, err := tx.Exec(ctx, `
				insert into public.user_recovery_codes (user_id, code_hash)
				values ($1, $2)`, in.UserID, hash); err != nil {
				return fmt.Errorf("insert recovery code: %w", err)
			}
		}
	}

	tag, err := tx.Exec(ctx, `
		update public.sessions set admin_elevated_until = $3
		where token_hash = $1 and user_id = $2`,
		in.SessionTokenHash, in.UserID, in.ElevatedUntil)
	if err != nil {
		return fmt.Errorf("elevate admin session: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	if in.PromotePending {
		if err := insertAudit(ctx, tx, in.UserID, "totp_enrolled",
			"user", in.UserID, map[string]any{
				"recovery_codes_issued": len(in.RecoveryCodeHashes),
			}); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit totp success: %w", err)
	}
	return nil
}

func (s *AdminDBStore) RecoveryCodesRemaining(ctx context.Context, userID string) (int, error) {
	var remaining int
	err := s.pool.QueryRow(ctx, `
		select count(*) from public.user_recovery_codes
		where user_id = $1 and used_at is null`, userID).Scan(&remaining)
	if err != nil {
		return 0, fmt.Errorf("count recovery codes: %w", err)
	}
	return remaining, nil
}
