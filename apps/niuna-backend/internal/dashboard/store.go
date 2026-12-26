package dashboard

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/plan"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/review"
)

// DBStore is the Postgres implementation of Store. All dashboard
// reads/writes scope through user_installations; there is no query
// path from a user ID to an installation outside that mapping.
type DBStore struct {
	pool *pgxpool.Pool
}

// NewDBStore builds the store on the shared pool.
func NewDBStore(pool *pgxpool.Pool) *DBStore { return &DBStore{pool: pool} }

func (s *DBStore) UpsertUser(ctx context.Context, gh GitHubUser) (User, error) {
	var user User
	err := s.pool.QueryRow(ctx, `
		insert into public.users
		  (github_user_id, github_login, display_name, avatar_url, email, last_login_at)
		values ($1, $2, $3, $4, $5, now())
		on conflict (github_user_id) do update set
		  github_login = excluded.github_login,
		  display_name = excluded.display_name,
		  avatar_url = excluded.avatar_url,
		  email = excluded.email,
		  last_login_at = now()
		returning id, github_user_id, github_login, display_name,
		          avatar_url, email, status, is_admin`,
		gh.ID, gh.Login, gh.Name, gh.AvatarURL, gh.Email).Scan(
		&user.ID, &user.GitHubUserID, &user.Login, &user.DisplayName,
		&user.AvatarURL, &user.Email, &user.Status, &user.IsAdmin)
	if err != nil {
		return User{}, fmt.Errorf("upsert dashboard user: %w", err)
	}
	return user, nil
}

func (s *DBStore) RefreshUserInstallations(ctx context.Context, user User, installs []GitHubInstallation) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin refresh user installations: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	for _, install := range installs {
		role := "member"
		if install.AccountType == "user" && install.AccountID == user.GitHubUserID {
			role = "owner"
		}
		// Insert-select against installations: installations GitHub
		// reports but the webhook has not tracked yet are skipped
		// (they appear after the next login once tracked), and the
		// foreign key can never be violated.
		if _, err := tx.Exec(ctx, `
			insert into public.user_installations
			  (user_id, installation_id, github_installation_id,
			   account_login, account_type, role)
			select $1, i.id, $2, $3, $4, $5
			from public.installations i
			where i.github_installation_id = $2
			on conflict (user_id, installation_id) do update set
			  github_installation_id = excluded.github_installation_id,
			  account_login = excluded.account_login,
			  account_type = excluded.account_type,
			  role = excluded.role`,
			user.ID, install.ID, install.AccountLogin,
			install.AccountType, role); err != nil {
			return fmt.Errorf("upsert user installation mapping: %w", err)
		}
	}

	// Drop mappings GitHub no longer reports for this user, so
	// revoked access ends at this login.
	if len(installs) == 0 {
		if _, err := tx.Exec(ctx, `
			delete from public.user_installations where user_id = $1`,
			user.ID); err != nil {
			return fmt.Errorf("clear user installation mapping: %w", err)
		}
	} else {
		placeholders := make([]string, len(installs))
		args := make([]any, 0, len(installs)+1)
		args = append(args, user.ID)
		for i, install := range installs {
			placeholders[i] = fmt.Sprintf("$%d", i+2)
			args = append(args, install.ID)
		}
		if _, err := tx.Exec(ctx, `
			delete from public.user_installations
			where user_id = $1
			  and github_installation_id not in (`+
			strings.Join(placeholders, ", ")+`)`, args...); err != nil {
			return fmt.Errorf("prune user installation mapping: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit refresh user installations: %w", err)
	}
	return nil
}

func (s *DBStore) CreateSession(ctx context.Context, userID, tokenHash string, expiresAt time.Time) error {
	if _, err := s.pool.Exec(ctx, `
		insert into public.sessions (user_id, token_hash, expires_at)
		values ($1, $2, $3)`, userID, tokenHash, expiresAt); err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	return nil
}

func (s *DBStore) UserBySessionHash(ctx context.Context, tokenHash string) (User, error) {
	var user User
	err := s.pool.QueryRow(ctx, `
		select u.id, u.github_user_id, u.github_login, u.display_name,
		       u.avatar_url, u.email, u.status, u.is_admin
		from public.sessions s
		join public.users u on u.id = s.user_id
		where s.token_hash = $1 and s.expires_at > now()`,
		tokenHash).Scan(
		&user.ID, &user.GitHubUserID, &user.Login, &user.DisplayName,
		&user.AvatarURL, &user.Email, &user.Status, &user.IsAdmin)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("load session user: %w", err)
	}
	return user, nil
}

func (s *DBStore) DeleteSession(ctx context.Context, tokenHash string) error {
	if _, err := s.pool.Exec(ctx, `
		delete from public.sessions where token_hash = $1`, tokenHash); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

func (s *DBStore) ListUserInstallations(ctx context.Context, userID string) ([]Installation, error) {
	// Self-heal the ownership mapping for the user's personal
	// installation. The mapping is refreshed from GitHub at login,
	// but a user who signs in first and installs the app afterwards
	// (the normal fresh-account flow) would otherwise see "Install
	// Niuna on GitHub" until they sign out and back in: the webhook
	// tracks the installation, yet nothing links it to the already
	// signed-in user. The webhook payload is HMAC-verified and the
	// user's GitHub ID comes from OAuth, so matching
	// account_github_id to github_user_id for a personal ('user')
	// installation is a sound ownership link. Uninstalled
	// installations are never re-linked. Organization installations
	// still link only through the login refresh, which proves
	// membership with the user's own token. Role 'owner' is
	// definitionally correct here: the select only matches a
	// personal installation whose account ID is the user's own.
	if _, err := s.pool.Exec(ctx, `
		insert into public.user_installations
		  (user_id, installation_id, github_installation_id,
		   account_login, account_type, role)
		select u.id, i.id, i.github_installation_id,
		       i.account_login, i.account_type, 'owner'
		from public.users u
		join public.installations i
		  on i.account_github_id = u.github_user_id
		 and i.account_type = 'user'
		 and i.status <> 'uninstalled'
		where u.id = $1
		on conflict (user_id, installation_id) do update set
		  github_installation_id = excluded.github_installation_id,
		  account_login = excluded.account_login,
		  account_type = excluded.account_type,
		  role = 'owner'`, userID); err != nil {
		return nil, fmt.Errorf("reconcile personal installation mapping: %w", err)
	}
	if _, err := s.pool.Exec(ctx, `
		update public.installations i
		set owner_user_id = u.id
		from public.users u
		where u.id = $1
		  and i.account_github_id = u.github_user_id
		  and i.account_type = 'user'
		  and i.owner_user_id is null`, userID); err != nil {
		return nil, fmt.Errorf("reconcile installation owner: %w", err)
	}
	// Redeem a pending creator invite now that the personal
	// installation mapping is reconciled (the sign-in-then-install
	// flow). Best-effort: a redemption failure must not break the
	// dashboard, and the pending pointer makes the next list or
	// login retry it. Exactly-once lives in internal/grants.
	if err := s.RedeemPendingInvite(ctx, userID); err != nil {
		slog.Default().Warn("pending invite redemption failed",
			"user_id", userID, "error", err)
	}
	rows, err := s.pool.Query(ctx, `
		select i.id, i.github_installation_id, i.account_login,
		       i.account_type, i.plan, i.status, ui.role,
		       i.cycle_started_at, i.trial_claimed_at, i.trial_ends_at,
		       i.grant_ends_at,
		       (select count(*) from public.repositories r
		        where r.installation_id = i.id
		          and r.is_active and r.removed_at is null)
		from public.user_installations ui
		join public.installations i on i.id = ui.installation_id
		where ui.user_id = $1
		order by (i.status = 'active') desc, i.account_login,
		         i.github_installation_id`, userID)
	if err != nil {
		return nil, fmt.Errorf("list user installations: %w", err)
	}
	defer rows.Close()
	var installations []Installation
	for rows.Next() {
		var inst Installation
		if err := rows.Scan(&inst.ID, &inst.GitHubInstallationID,
			&inst.AccountLogin, &inst.AccountType, &inst.Plan,
			&inst.Status, &inst.Role, &inst.CycleStartedAt,
			&inst.TrialClaimedAt, &inst.TrialEndsAt, &inst.GrantEndsAt,
			&inst.ActiveRepositories); err != nil {
			return nil, fmt.Errorf("scan user installation: %w", err)
		}
		installations = append(installations, inst)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list user installations: %w", err)
	}
	return installations, nil
}

func (s *DBStore) UsageCount(ctx context.Context, installationID string,
	start, end time.Time, excludeStart, excludeEnd *time.Time) (int, error) {
	var used int
	// Completed usage only, counted by claim time (created_at)
	// to match ClaimUsage: a review claimed before the trial but
	// completed during it does not consume trial quota. Pending
	// claims are reservations, not counted reviews. Rows created inside the
	// star-trial window are excluded when excludeStart/excludeEnd
	// are set, matching ClaimUsage: trial usage never eats the
	// free allowance.
	err := s.pool.QueryRow(ctx, `
		select count(*) from public.usage_events
		where installation_id = $1
		  and status = 'completed'
		  and created_at >= $2 and created_at < $3
		  and ($4::timestamptz is null
		       or created_at < $4 or created_at >= $5)`,
		installationID, start, end, excludeStart, excludeEnd).Scan(&used)
	if err != nil {
		return 0, fmt.Errorf("count cycle usage: %w", err)
	}
	return used, nil
}

// ClaimTrial atomically claims the one-time star trial. The
// conditional update is the race guard: concurrent claims, a claim
// racing a Polar purchase, and repeat claims all update zero rows.
// The trial pro_grants row lands in the same transaction and
// grant_ends_at becomes max(existing grant end, trial end), so a
// trial claimed during an admin gift never shortens Pro. The trial
// grant itself spans exactly [claimed_at, trial_ends_at) — unlike
// gifts/rewards it does not stack past the trial window, whose
// usage rules are fixed (review.UsageWindow).
func (s *DBStore) ClaimTrial(ctx context.Context, installationID string) (
	claimedAt, endsAt time.Time, claimed bool, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return time.Time{}, time.Time{}, false,
			fmt.Errorf("begin claim star trial: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	err = tx.QueryRow(ctx, `
		update public.installations
		set trial_claimed_at = now(),
		    trial_ends_at = now() + interval '7 days'
		where id = $1 and trial_claimed_at is null and plan = 'free'
		returning trial_claimed_at, trial_ends_at`,
		installationID).Scan(&claimedAt, &endsAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, time.Time{}, false,
			fmt.Errorf("claim star trial: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		insert into public.pro_grants
		  (installation_id, grant_source, starts_at, ends_at, reason)
		values ($1, 'trial', $2, $3, 'Star trial')`,
		installationID, claimedAt, endsAt); err != nil {
		return time.Time{}, time.Time{}, false,
			fmt.Errorf("insert trial grant: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		update public.installations
		set grant_ends_at = greatest(
		      coalesce(grant_ends_at, $2::timestamptz), $2::timestamptz)
		where id = $1`, installationID, endsAt); err != nil {
		return time.Time{}, time.Time{}, false,
			fmt.Errorf("update grant_ends_at for trial: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return time.Time{}, time.Time{}, false,
			fmt.Errorf("commit claim star trial: %w", err)
	}
	return claimedAt, endsAt, true, nil
}

func (s *DBStore) RepositoryCounts(ctx context.Context, installationID string) (int, int, error) {
	var active, total int
	err := s.pool.QueryRow(ctx, `
		select count(*) filter (where is_active), count(*)
		from public.repositories
		where installation_id = $1 and removed_at is null`,
		installationID).Scan(&active, &total)
	if err != nil {
		return 0, 0, fmt.Errorf("count repositories: %w", err)
	}
	return active, total, nil
}

func (s *DBStore) RecentReviews(ctx context.Context, installationID string, limit int) ([]RecentReview, error) {
	rows, err := s.pool.Query(ctx, `
		select r.full_name, rv.pr_number, rv.status,
		       rv.last_reviewed_at, rv.updated_at
		from public.reviews rv
		join public.repositories r on r.id = rv.repository_id
		where rv.installation_id = $1
		order by rv.updated_at desc
		limit $2`, installationID, limit)
	if err != nil {
		return nil, fmt.Errorf("list recent reviews: %w", err)
	}
	defer rows.Close()
	var recent []RecentReview
	for rows.Next() {
		var entry RecentReview
		if err := rows.Scan(&entry.Repository, &entry.PRNumber,
			&entry.Status, &entry.LastReviewedAt, &entry.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan recent review: %w", err)
		}
		recent = append(recent, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list recent reviews: %w", err)
	}
	return recent, nil
}

const repositoryColumns = `
	r.id, r.github_repo_id, r.full_name, r.is_private, r.is_active,
	r.is_enabled, r.language, r.ignore_paths, r.custom_instructions,
	r.installation_id, r.auto_fix, r.auto_approve, r.auto_merge`

func scanRepository(row pgx.Row) (Repository, error) {
	var repo Repository
	err := row.Scan(&repo.ID, &repo.GitHubRepoID, &repo.FullName,
		&repo.IsPrivate, &repo.Active, &repo.Enabled, &repo.Language,
		&repo.IgnorePaths, &repo.CustomInstructions, &repo.InstallationID,
		&repo.AutoFix, &repo.AutoApprove, &repo.AutoMerge)
	return repo, err
}

func (s *DBStore) ListRepositories(ctx context.Context, installationID string) ([]Repository, error) {
	rows, err := s.pool.Query(ctx, `
		select `+repositoryColumns+`
		from public.repositories r
		where r.installation_id = $1 and r.removed_at is null
		order by r.full_name`, installationID)
	if err != nil {
		return nil, fmt.Errorf("list repositories: %w", err)
	}
	defer rows.Close()
	var repos []Repository
	for rows.Next() {
		repo, err := scanRepository(rows)
		if err != nil {
			return nil, fmt.Errorf("scan repository: %w", err)
		}
		repos = append(repos, repo)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list repositories: %w", err)
	}
	return repos, nil
}

func (s *DBStore) PatchRepository(ctx context.Context, userID, repositoryID string, patch RepositoryPatch) (Repository, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Repository{}, fmt.Errorf("begin patch repository: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Ownership check and installation lock in one query: the repo
	// is visible only through the user's mapping, and locking the
	// installation row serializes active-slot changes (the same
	// lock discipline as usage claiming) so concurrent activations
	// cannot race past the free limit. The schema trigger is the
	// backstop.
	var installationID, storedPlan string
	var trialEndsAt, grantEndsAt *time.Time
	err = tx.QueryRow(ctx, `
		select i.id, i.plan, i.trial_ends_at, i.grant_ends_at
		from public.repositories r
		join public.installations i on i.id = r.installation_id
		join public.user_installations ui
		  on ui.installation_id = i.id and ui.user_id = $1
		where r.id = $2 and r.removed_at is null
		for update of i`, userID, repositoryID).Scan(
		&installationID, &storedPlan, &trialEndsAt, &grantEndsAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Repository{}, ErrNotFound
	}
	if err != nil {
		return Repository{}, fmt.Errorf("load repository for patch: %w", err)
	}
	// Active-slot and Pro-toggle gates read the effective plan: an
	// active star trial or Pro grant is Pro. The audit row below
	// records it too.
	effectivePlan := plan.Effective(storedPlan, trialEndsAt, grantEndsAt,
		time.Now())

	current, err := scanRepository(tx.QueryRow(ctx, `
		select `+repositoryColumns+`
		from public.repositories r
		where r.id = $1`, repositoryID))
	if err != nil {
		return Repository{}, fmt.Errorf("load current repository settings: %w", err)
	}

	if patch.Active != nil && *patch.Active && !current.Active &&
		effectivePlan != "paid" {
		var activeOthers int
		if err := tx.QueryRow(ctx, `
			select count(*) from public.repositories
			where installation_id = $1 and is_active
			  and removed_at is null and id <> $2`,
			installationID, repositoryID).Scan(&activeOthers); err != nil {
			return Repository{}, fmt.Errorf("count active repositories: %w", err)
		}
		if activeOthers >= review.FreeRepositoryLimit {
			return Repository{}, ErrActiveRepoLimit
		}
	}

	// Pro gating: enabling auto-approve or auto-merge on the free
	// plan is rejected; disabling (or re-sending an already-enabled
	// value after a downgrade) is always allowed.
	if effectivePlan != "paid" &&
		((patch.AutoApprove != nil && *patch.AutoApprove && !current.AutoApprove) ||
			(patch.AutoMerge != nil && *patch.AutoMerge && !current.AutoMerge)) {
		return Repository{}, ErrProFeatureRequired
	}

	updated := current
	if patch.Enabled != nil {
		updated.Enabled = *patch.Enabled
	}
	if patch.Active != nil {
		updated.Active = *patch.Active
	}
	if patch.Language != nil {
		updated.Language = *patch.Language
	}
	if patch.IgnorePaths != nil {
		updated.IgnorePaths = *patch.IgnorePaths
	}
	if patch.CustomInstructions != nil {
		updated.CustomInstructions = *patch.CustomInstructions
	}
	if patch.AutoFix != nil {
		updated.AutoFix = *patch.AutoFix
	}
	if patch.AutoApprove != nil {
		updated.AutoApprove = *patch.AutoApprove
	}
	if patch.AutoMerge != nil {
		updated.AutoMerge = *patch.AutoMerge
	}

	// ignore_paths goes as a text[] literal: under pgx's simple
	// query protocol (Supabase transaction pooler) a []string
	// argument is not reliably typed, an explicit cast is.
	if _, err := tx.Exec(ctx, `
		update public.repositories set
		  is_enabled = $2,
		  is_active = $3,
		  language = $4,
		  ignore_paths = $5::text[],
		  custom_instructions = $6,
		  auto_fix = $7,
		  auto_approve = $8,
		  auto_merge = $9
		where id = $1`,
		repositoryID, updated.Enabled, updated.Active, updated.Language,
		textArrayLiteral(updated.IgnorePaths), updated.CustomInstructions,
		updated.AutoFix, updated.AutoApprove, updated.AutoMerge); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23514" {
			// The free-plan trigger fired despite the count check
			// (plan/trial changed concurrently): same outcome.
			return Repository{}, ErrActiveRepoLimit
		}
		return Repository{}, fmt.Errorf("update repository settings: %w", err)
	}
	if updated.AutoFix != current.AutoFix ||
		updated.AutoApprove != current.AutoApprove ||
		updated.AutoMerge != current.AutoMerge {
		// Audit autonomy boundary changes (metadata only).
		if _, err := tx.Exec(ctx, `
			insert into public.audit_log
			  (actor_user_id, action, target_type, target_id, metadata)
			values ($1, 'autonomy_settings_changed', 'repository', $2,
			        jsonb_build_object(
			          'auto_fix', $3::boolean,
			          'auto_approve', $4::boolean,
			          'auto_merge', $5::boolean,
			          'plan', $6::text))`,
			userID, repositoryID, updated.AutoFix, updated.AutoApprove,
			updated.AutoMerge, effectivePlan); err != nil {
			return Repository{}, fmt.Errorf("audit autonomy settings: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Repository{}, fmt.Errorf("commit patch repository: %w", err)
	}
	return updated, nil
}

func (s *DBStore) Subscription(ctx context.Context, installationID string) (*Subscription, error) {
	var sub Subscription
	err := s.pool.QueryRow(ctx, `
		select provider, plan, status, current_period_start,
		       current_period_end, cancel_at_period_end
		from public.subscriptions
		where installation_id = $1
		order by (status = 'active') desc, created_at desc
		limit 1`, installationID).Scan(
		&sub.Provider, &sub.Plan, &sub.Status, &sub.CurrentPeriodStart,
		&sub.CurrentPeriodEnd, &sub.CancelAtPeriodEnd)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load subscription: %w", err)
	}
	return &sub, nil
}

// textArrayLiteral renders a Postgres text[] literal with every
// element double-quoted and backslash/quote escaped.
func textArrayLiteral(values []string) string {
	if len(values) == 0 {
		return "{}"
	}
	quoted := make([]string, len(values))
	for i, value := range values {
		escaped := strings.ReplaceAll(value, `\`, `\\`)
		escaped = strings.ReplaceAll(escaped, `"`, `\"`)
		quoted[i] = `"` + escaped + `"`
	}
	return "{" + strings.Join(quoted, ",") + "}"
}
