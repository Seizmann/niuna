package review

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/grants"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/plan"
)

// Context is the database view one review job needs: installation plan
// and status, repository settings, and prior review state. Metadata
// only — no code, diffs, or comment bodies.
type Context struct {
	InstallationID       string // uuid
	GitHubInstallationID int64
	// Plan is the effective plan (internal/plan): "paid" while a
	// star trial or Pro grant is active even when the stored
	// billing plan is free. Model tier, Pro autonomy gates, the repository-limit
	// comment, and the plan shown in comment footers all read it.
	Plan               string
	InstallationStatus string
	// AccountUnlinked is true when no website account is linked to
	// this installation (account-required gate, 2026-12-26): Niuna
	// does no review/command/fix work and posts one signup notice.
	// The zero value means linked, matching test fixtures.
	AccountUnlinked    bool
	RepositoryID       string // uuid
	GitHubRepositoryID int64
	RepoFullName       string
	RepoActive         bool
	RepoEnabled        bool
	RepoRemoved        bool
	Language           string
	IgnorePaths        []string
	CustomInstructions string
	// Autonomy boundaries (2026-12-25): per-repository opt-in
	// toggles, all default false. AutoApprove/AutoMerge additionally
	// require Plan == "paid" at action time.
	AutoFix     bool
	AutoApprove bool
	AutoMerge   bool
	// Prior review state (zero when never reviewed).
	LastReviewedSHA string
	// SummaryCommentID is the one status comment's ID (the summary
	// comment and the status comment are the same comment; the field
	// keeps its historical name). StatusCommentID mirrors it.
	SummaryCommentID int64
	StatusCommentID  int64
	// StatusState is the last recorded status-comment transition
	// (reviewing/reviewed/fixing/fixed/failed/...), metadata only.
	StatusState string
	// StatusHeadSHA is the head the last status transition described;
	// it guards stale triggers from overwriting a newer state.
	StatusHeadSHA string
	ReviewStatus  string
	// Finding counts of the latest completed review (of
	// LastReviewedSHA) and auto-fix state for this PR.
	CriticalCount   int
	WarningCount    int
	SuggestionCount int
	FixAttempts     int
	LastFixSHA      string
}

// FindingCounts is one completed review's severity tally. Counts are
// stored as metadata; finding bodies never are.
type FindingCounts struct {
	Critical   int
	Warning    int
	Suggestion int
}

// Clean reports whether the review has no Critical or Warning
// findings (suggestions do not block approve/merge).
func (c FindingCounts) Clean() bool { return c.Critical == 0 && c.Warning == 0 }

// MaxFixAttempts is the hard per-PR auto-fix cap (also a schema
// check constraint on reviews.fix_attempts).
const MaxFixAttempts = 3

// ModelConfig is one llm_models row: an OpenAI-compatible provider
// endpoint + model for a tier. APIKeyEncrypted is AES-256-GCM
// ciphertext; plaintext keys never leave the engine's memory.
type ModelConfig struct {
	ID              string
	Tier            string
	Label           string
	BaseURL         string
	Model           string
	APIKeyEncrypted []byte
	Priority        int
	Temperature     float64
	MaxOutputTokens int
	TimeoutSeconds  int
}

// Usage claim states stored in usage_events.status. A pending row
// claims one webhook delivery ID before command side effects and is
// not counted; finalizing it to completed makes it the single counted
// usage event for that delivery.
const (
	UsagePending   = "pending"
	UsageCompleted = "completed"
)

// UsageClaimLease is how long one worker exclusively owns a pending
// command claim. The owner renews it while executing (heartbeat), so
// a live owner is never taken over; a crashed owner's claim becomes
// takeable once the lease expires.
const UsageClaimLease = 90 * time.Second

// UsageClaim is the result of claiming a command delivery. Token is
// the exclusive owner token for a pending claim and must be presented
// to renew, release, or finalize it; it is empty when the delivery
// already completed.
type UsageClaim struct {
	Status string
	Token  string
}

// ErrUsageClaimHeld means another worker owns a live pending claim
// for this delivery. It is retryable: the job backs off without any
// model or GitHub side effects, and a later attempt either finds the
// delivery completed or takes over after the lease expires.
var ErrUsageClaimHeld = errors.New("command delivery claim held by another worker")

// ErrUsageClaimLost means the caller's owner token no longer owns the
// pending claim (lease expired and another worker took over, or the
// claim was released). The stale owner must not finalize or release.
var ErrUsageClaimLost = errors.New("command delivery claim no longer owned")

// Store persists review metadata and loads LLM model configuration.
// Implemented by DBStore; faked in handler tests.
type Store interface {
	LoadContext(ctx context.Context, githubInstallationID, githubRepoID int64, prNumber int) (Context, error)
	LoadModels(ctx context.Context, tier string) ([]ModelConfig, error)
	MarkRunning(ctx context.Context, c Context, prNumber int, headSHA string) error
	// MarkCompleted finalizes usage; claimToken must own a pending
	// command claim. counts records the review's finding tally for
	// autonomy decisions; nil preserves the stored counts (partial-
	// failure recovery, where the tally is unknown).
	MarkCompleted(ctx context.Context, c Context, prNumber int, headSHA string, summaryCommentID int64, usageKind, deliveryID, modelName, claimToken string, counts *FindingCounts) error
	// ReserveFixAttempt atomically consumes one auto-fix attempt for
	// the PR, reporting false when the cap of MaxFixAttempts is
	// already reached.
	ReserveFixAttempt(ctx context.Context, c Context, prNumber int, headSHA string) (attempt int, allowed bool, err error)
	// RecordFixCommit stores the Niuna fix commit SHA for loop
	// prevention and partial-failure recovery.
	RecordFixCommit(ctx context.Context, c Context, prNumber int, fixSHA string) error
	// EnqueueAutonomyJob enqueues an autonomy_fix/autonomy_merge job
	// with an IDs-only payload and a dedupe key.
	EnqueueAutonomyJob(ctx context.Context, c Context, jobType string, payload map[string]any, dedupeKey string) error
	// RecordAudit writes one audit_log row for a bot autonomy action
	// (actor null). Metadata holds counts/SHAs only, never code.
	RecordAudit(ctx context.Context, action, targetType, targetID string, metadata map[string]any) error
	// ClaimStatusComment serializes the status comment's
	// create-or-edit step for one PR under a short lease, returning
	// the stored comment ID. Held means another trigger owns the
	// step right now.
	ClaimStatusComment(ctx context.Context, c Context, prNumber int, headSHA, state string) (StatusClaim, error)
	// RecordStatusComment stores the status comment ID/state and
	// clears the claim; only the claim owner may record.
	RecordStatusComment(ctx context.Context, c Context, prNumber int, commentID int64, state, claimToken string) error
	// ReleaseStatusClaim clears the owner's status claim without
	// recording (the update did not happen).
	ReleaseStatusClaim(ctx context.Context, c Context, prNumber int, claimToken string) error
	MarkSkipped(ctx context.Context, c Context, prNumber int, headSHA string) error
	MarkFailed(ctx context.Context, c Context, prNumber int, headSHA string) error
	UsageStatus(ctx context.Context, deliveryID string) (string, error)
	ClaimUsage(ctx context.Context, c Context, prNumber int, usageKind, deliveryID string) (UsageClaim, error)
	RenewUsageClaim(ctx context.Context, deliveryID, claimToken string) error
	ReleaseUsageClaim(ctx context.Context, deliveryID, claimToken string) error
	FinalizeUsage(ctx context.Context, c Context, prNumber int, usageKind, deliveryID, modelName, claimToken string) error
	// RecordUsage inserts the completed (counted) usage row for a
	// delivery whose output is already posted but whose claim was
	// released, so recovery never needs a new limit admission.
	RecordUsage(ctx context.Context, c Context, prNumber int, usageKind, deliveryID string) error
}

// ErrUnknownContext means the installation/repository rows do not exist
// (job enqueued before tracking, or data deleted). The handler treats it
// as a permanent skip.
var ErrUnknownContext = errors.New("installation or repository not tracked")

// DBStore is the Postgres Store. All SQL goes through the production
// pool (db.Connect, simple query protocol for the transaction pooler).
type DBStore struct {
	pool *pgxpool.Pool
}

// NewDBStore builds a DBStore on the given pool.
func NewDBStore(pool *pgxpool.Pool) *DBStore { return &DBStore{pool: pool} }

// LoadContext resolves installation + repository + prior review state.
func (s *DBStore) LoadContext(ctx context.Context, githubInstallationID, githubRepoID int64, prNumber int) (Context, error) {
	var c Context
	var customInstructions *string
	var storedPlan string
	var trialEndsAt, grantEndsAt *time.Time
	err := s.pool.QueryRow(ctx, `
		select i.id, i.github_installation_id, i.plan, i.trial_ends_at,
		       i.grant_ends_at, i.status,
		       r.id, r.github_repo_id, r.full_name, r.is_active, r.is_enabled,
		       r.removed_at is not null, r.language, r.ignore_paths,
		       r.custom_instructions,
		       r.auto_fix, r.auto_approve, r.auto_merge,
		       not exists (select 1 from public.user_installations ui
		                   where ui.installation_id = i.id)
		from public.installations i
		join public.repositories r on r.installation_id = i.id
		where i.github_installation_id = $1 and r.github_repo_id = $2`,
		githubInstallationID, githubRepoID).Scan(
		&c.InstallationID, &c.GitHubInstallationID, &storedPlan, &trialEndsAt,
		&grantEndsAt, &c.InstallationStatus,
		&c.RepositoryID, &c.GitHubRepositoryID, &c.RepoFullName,
		&c.RepoActive, &c.RepoEnabled,
		&c.RepoRemoved, &c.Language, &c.IgnorePaths, &customInstructions,
		&c.AutoFix, &c.AutoApprove, &c.AutoMerge, &c.AccountUnlinked)
	if errors.Is(err, pgx.ErrNoRows) {
		return Context{}, ErrUnknownContext
	}
	if err != nil {
		return Context{}, fmt.Errorf("load review context: %w", err)
	}
	c.Plan = plan.Effective(storedPlan, trialEndsAt, grantEndsAt, time.Now())
	if customInstructions != nil {
		c.CustomInstructions = *customInstructions
	}
	var lastSHA *string
	var commentID *int64
	var statusState *string
	var statusHeadSHA *string
	var lastFixSHA *string
	err = s.pool.QueryRow(ctx, `
		select last_reviewed_sha,
		       coalesce(status_comment_id, summary_comment_id),
		       status_state, status_head_sha, status,
		       critical_count, warning_count, suggestion_count,
		       fix_attempts, last_fix_sha
		from public.reviews
		where repository_id = $1 and pr_number = $2`,
		c.RepositoryID, prNumber).Scan(&lastSHA, &commentID, &statusState,
		&statusHeadSHA, &c.ReviewStatus,
		&c.CriticalCount, &c.WarningCount, &c.SuggestionCount,
		&c.FixAttempts, &lastFixSHA)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Context{}, fmt.Errorf("load prior review: %w", err)
	}
	if lastSHA != nil {
		c.LastReviewedSHA = *lastSHA
	}
	if commentID != nil {
		c.SummaryCommentID = *commentID
		c.StatusCommentID = *commentID
	}
	if statusState != nil {
		c.StatusState = *statusState
	}
	if statusHeadSHA != nil {
		c.StatusHeadSHA = *statusHeadSHA
	}
	if lastFixSHA != nil {
		c.LastFixSHA = *lastFixSHA
	}
	return c, nil
}

// LoadModels returns enabled models for a tier in priority order
// (lower first). Disabled models are never returned.
func (s *DBStore) LoadModels(ctx context.Context, tier string) ([]ModelConfig, error) {
	rows, err := s.pool.Query(ctx, `
		select id, tier, label, base_url, model, api_key_encrypted,
		       priority, temperature, max_output_tokens, timeout_seconds
		from public.llm_models
		where tier = $1 and enabled
		order by priority, created_at`, tier)
	if err != nil {
		return nil, fmt.Errorf("load llm models: %w", err)
	}
	defer rows.Close()
	var models []ModelConfig
	for rows.Next() {
		var m ModelConfig
		if err := rows.Scan(&m.ID, &m.Tier, &m.Label, &m.BaseURL, &m.Model,
			&m.APIKeyEncrypted, &m.Priority, &m.Temperature,
			&m.MaxOutputTokens, &m.TimeoutSeconds); err != nil {
			return nil, fmt.Errorf("scan llm model: %w", err)
		}
		models = append(models, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("load llm models: %w", err)
	}
	return models, nil
}

func (s *DBStore) upsertReview(ctx context.Context, c Context, prNumber int, headSHA, status string, summaryCommentID *int64, reviewed bool) error {
	_, err := s.pool.Exec(ctx, `
		insert into public.reviews
			(installation_id, repository_id, pr_number, head_sha,
			 last_reviewed_sha, status, summary_comment_id, last_reviewed_at)
		values ($1, $2, $3, $4,
			case when $7 then $4 else null end,
			$5, $6,
			case when $7 then now() else null end)
		on conflict (repository_id, pr_number) do update set
			head_sha = excluded.head_sha,
			status = excluded.status,
			last_reviewed_sha = case when $7 then excluded.head_sha
				else public.reviews.last_reviewed_sha end,
			summary_comment_id = coalesce(excluded.summary_comment_id,
				public.reviews.summary_comment_id),
			last_reviewed_at = case when $7 then now()
				else public.reviews.last_reviewed_at end`,
		c.InstallationID, c.RepositoryID, prNumber, headSHA, status,
		summaryCommentID, reviewed)
	if err != nil {
		return fmt.Errorf("upsert review state: %w", err)
	}
	return nil
}

// MarkRunning records that a review of headSHA started.
func (s *DBStore) MarkRunning(ctx context.Context, c Context, prNumber int, headSHA string) error {
	return s.upsertReview(ctx, c, prNumber, headSHA, "running", nil, false)
}

// MarkCompleted records a finished review and finalizes its usage
// event in one transaction. For command reviews this turns the pending
// delivery claim into the single completed usage row; for automatic
// reviews it inserts the completed row directly. Either way the webhook
// delivery ID makes a retried job never double-count.
func (s *DBStore) MarkCompleted(ctx context.Context, c Context, prNumber int, headSHA string, summaryCommentID int64, usageKind, deliveryID, modelName, claimToken string, counts *FindingCounts) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin mark completed: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var commentArg *int64
	if summaryCommentID > 0 {
		commentArg = &summaryCommentID
	}
	var critical, warning, suggestion *int
	if counts != nil {
		critical, warning, suggestion = &counts.Critical, &counts.Warning,
			&counts.Suggestion
	}
	if _, err := tx.Exec(ctx, `
		insert into public.reviews
			(installation_id, repository_id, pr_number, head_sha,
			 last_reviewed_sha, status, summary_comment_id, last_reviewed_at,
			 model_name, critical_count, warning_count, suggestion_count,
			 status_comment_id, status_state, status_head_sha)
		values ($1, $2, $3, $4, $4, 'completed', $5, now(), $6,
		        coalesce($7, 0), coalesce($8, 0), coalesce($9, 0),
		        $5, 'reviewed', $4)
		on conflict (repository_id, pr_number) do update set
			head_sha = excluded.head_sha,
			last_reviewed_sha = excluded.head_sha,
			status = 'completed',
			summary_comment_id = coalesce(excluded.summary_comment_id,
				public.reviews.summary_comment_id),
			status_comment_id = coalesce(excluded.status_comment_id,
				public.reviews.status_comment_id),
			status_state = 'reviewed',
			status_head_sha = excluded.head_sha,
			last_reviewed_at = now(),
			model_name = excluded.model_name,
			critical_count = coalesce($7, public.reviews.critical_count),
			warning_count = coalesce($8, public.reviews.warning_count),
			suggestion_count = coalesce($9, public.reviews.suggestion_count)`,
		c.InstallationID, c.RepositoryID, prNumber, headSHA, commentArg,
		nullableString(modelName), critical, warning, suggestion); err != nil {
		return fmt.Errorf("mark review completed: %w", err)
	}
	var deliveryArg *string
	if deliveryID != "" {
		deliveryArg = &deliveryID
	}
	// A pending command claim may only be finalized by its owner
	// token; an already-completed row stays a no-op, and automatic
	// reviews (empty token) never finalize someone else's claim.
	var tokenArg *string
	if claimToken != "" {
		tokenArg = &claimToken
	}
	tag, err := tx.Exec(ctx, `
		insert into public.usage_events
			(installation_id, repository_id, kind, pr_number, github_delivery_id,
			 model_name, status, completed_at)
		values ($1, $2, $3, $4, $5, $6, 'completed', now())
		on conflict (github_delivery_id) do update set
			status = 'completed',
			completed_at = coalesce(public.usage_events.completed_at, now()),
			model_name = coalesce(excluded.model_name,
				public.usage_events.model_name),
			claim_token = null,
			claim_expires_at = null
		where public.usage_events.status = 'completed'
		   or ($7::text is not null
		       and public.usage_events.claim_token = $7)`,
		c.InstallationID, c.RepositoryID, usageKind, prNumber, deliveryArg,
		nullableString(modelName), tokenArg)
	if err != nil {
		return fmt.Errorf("record usage event: %w", err)
	}
	if deliveryID != "" && tag.RowsAffected() == 0 {
		return ErrUsageClaimLost
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit mark completed: %w", err)
	}
	s.checkReferralMilestone(ctx, c.InstallationID)
	return nil
}

// checkReferralMilestone settles the referral milestone (if any)
// after a usage completion. Best-effort by design: the review work
// is already posted and counted, so a milestone failure must not
// fail the job and risk duplicate output on retry. The milestone
// stays open and the next completion retries it.
func (s *DBStore) checkReferralMilestone(ctx context.Context, installationID string) {
	if _, err := grants.CheckReferralMilestone(
		ctx, s.pool, installationID, time.Now()); err != nil {
		slog.Default().Warn("referral milestone check failed",
			"installation_id", installationID, "error", err)
	}
}

// MarkSkipped records a skipped review (closed/draft/bot PR, inactive
// repo). No usage is counted.
func (s *DBStore) MarkSkipped(ctx context.Context, c Context, prNumber int, headSHA string) error {
	if headSHA == "" {
		return nil
	}
	return s.upsertReview(ctx, c, prNumber, headSHA, "skipped", nil, false)
}

// MarkFailed records a failed review attempt. No usage is counted for a
// failed review (REQUIREMENT.md section 4 DEFAULT).
func (s *DBStore) MarkFailed(ctx context.Context, c Context, prNumber int, headSHA string) error {
	if headSHA == "" {
		return nil
	}
	return s.upsertReview(ctx, c, prNumber, headSHA, "failed", nil, false)
}

// UsageStatus returns the claim state for one webhook delivery ID:
// UsagePending, UsageCompleted, or "" when no row exists yet.
func (s *DBStore) UsageStatus(ctx context.Context, deliveryID string) (string, error) {
	if deliveryID == "" {
		return "", nil
	}
	var status string
	err := s.pool.QueryRow(ctx, `
		select status from public.usage_events
		where github_delivery_id = $1`, deliveryID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("load usage status: %w", err)
	}
	return status, nil
}

// ClaimUsage exclusively claims one delivery ID with a pending usage
// row before model/GitHub side effects, enforcing the plan review
// limit for the current cycle. The installation row lock serializes
// concurrent claims, so the count-and-claim is atomic: completed
// usage in the current cycle plus live pending claims (reservations)
// can never exceed the limit. Expired pending claims do not consume
// quota. A delivery that already holds a pending claim (its own
// retry after lease expiry) is always re-admitted — it was counted
// as a reservation when first claimed — and a completed delivery
// returns UsageCompleted. A live claim owned by another worker
// returns ErrUsageClaimHeld; an exhausted limit returns
// *LimitReachedError and claims nothing.
func (s *DBStore) ClaimUsage(ctx context.Context, c Context, prNumber int, usageKind, deliveryID string) (UsageClaim, error) {
	token, err := newClaimToken()
	if err != nil {
		return UsageClaim{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return UsageClaim{}, fmt.Errorf("begin claim usage: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var storedPlan string
	var cycleAnchor time.Time
	var trialClaimedAt, trialEndsAt, grantEndsAt *time.Time
	if err := tx.QueryRow(ctx, `
		select plan, cycle_started_at, trial_claimed_at, trial_ends_at,
		       grant_ends_at
		from public.installations
		where id = $1 for update`, c.InstallationID).Scan(
		&storedPlan, &cycleAnchor, &trialClaimedAt, &trialEndsAt,
		&grantEndsAt); err != nil {
		return UsageClaim{}, fmt.Errorf("lock installation for claim: %w", err)
	}
	// cycle_started_at stores the install/billing anchor; the current
	// cycle window is derived from it so month-end anchoring survives
	// short months (Jan 31 -> Feb 28 -> Mar 31). The anchor itself is
	// only rewritten on reinstall or by billing (step 7b). UsageWindow
	// applies the star-trial rules on top: trial window + paid limit
	// while the trial runs, trial usage excluded from the free count
	// afterwards (see limits.go).
	cycleStart, cycleEnd, effectivePlan, excludeTrial := UsageWindow(
		storedPlan, trialClaimedAt, trialEndsAt, grantEndsAt,
		cycleAnchor, time.Now().UTC())
	limit := ReviewLimit(effectivePlan)

	var ownStatus string
	var ownLive bool
	err = tx.QueryRow(ctx, `
		select status, coalesce(claim_expires_at > now(), false)
		from public.usage_events
		where github_delivery_id = $1`, deliveryID).Scan(&ownStatus, &ownLive)
	switch {
	case err == nil && ownStatus == UsageCompleted:
		return UsageClaim{Status: UsageCompleted}, nil
	case err == nil && ownStatus == UsagePending && ownLive:
		return UsageClaim{}, ErrUsageClaimHeld
	case err != nil && !errors.Is(err, pgx.ErrNoRows):
		return UsageClaim{}, fmt.Errorf("load own usage claim: %w", err)
	}
	ownPending := err == nil && ownStatus == UsagePending

	if !ownPending {
		// Completed usage claimed in the window (created_at is
		// claim time, so a review claimed before the trial but
		// completed during it never consumes trial quota) plus
		// live pending claims (reservations). When excludeTrial is set, rows created
		// inside the trial window never count (trial usage must not
		// eat the free allowance); created_at is the claim time, so
		// a review claimed during the trial and completed after
		// expiry is still trial usage. $4/$5 are null when there is
		// no trial to exclude, which disables the exclusion.
		var excludeStart, excludeEnd *time.Time
		if excludeTrial {
			excludeStart, excludeEnd = trialClaimedAt, trialEndsAt
		}
		var used int
		if err := tx.QueryRow(ctx, `
			select count(*) from public.usage_events
			where installation_id = $1
			  and ((status = 'completed'
			        and created_at >= $2 and created_at < $3)
			       or (status = 'pending' and claim_expires_at > now()))
			  and ($4::timestamptz is null
			       or created_at < $4 or created_at >= $5)`,
			c.InstallationID, cycleStart, cycleEnd,
			excludeStart, excludeEnd).Scan(&used); err != nil {
			return UsageClaim{}, fmt.Errorf("count cycle usage: %w", err)
		}
		if used >= limit {
			return UsageClaim{}, &LimitReachedError{
				Plan: effectivePlan, Limit: limit,
				CycleStart: cycleStart, CycleEnd: cycleEnd,
			}
		}
	}

	var status, owner string
	err = tx.QueryRow(ctx, `
		insert into public.usage_events
			(installation_id, repository_id, kind, pr_number, github_delivery_id,
			 status, completed_at, claim_token, claim_expires_at)
		values ($1, $2, $3, $4, $5, 'pending', null, $6,
		        now() + make_interval(secs => $7))
		on conflict (github_delivery_id) do update set
			claim_token = excluded.claim_token,
			claim_expires_at = excluded.claim_expires_at
		where public.usage_events.status = 'pending'
		  and public.usage_events.claim_expires_at <= now()
		returning status, claim_token`,
		c.InstallationID, c.RepositoryID, usageKind, prNumber, deliveryID,
		token, UsageClaimLease.Seconds()).Scan(&status, &owner)
	if errors.Is(err, pgx.ErrNoRows) {
		// Lost a race outside the installation lock (same delivery
		// claimed under a different installation row cannot happen;
		// a live claim appeared between check and insert).
		return UsageClaim{}, ErrUsageClaimHeld
	}
	if err != nil {
		return UsageClaim{}, fmt.Errorf("claim usage: %w", err)
	}
	if owner != token {
		return UsageClaim{}, ErrUsageClaimHeld
	}
	if err := tx.Commit(ctx); err != nil {
		return UsageClaim{}, fmt.Errorf("commit claim usage: %w", err)
	}
	return UsageClaim{Status: status, Token: token}, nil
}

// RecordUsage records the completed usage row for a delivery whose
// public output is already posted but whose pending claim was
// released (partial-failure recovery). The work already happened, so
// no limit admission is needed; the delivery ID keeps it idempotent.
func (s *DBStore) RecordUsage(ctx context.Context, c Context, prNumber int, usageKind, deliveryID string) error {
	if _, err := s.pool.Exec(ctx, `
		insert into public.usage_events
			(installation_id, repository_id, kind, pr_number, github_delivery_id,
			 status, completed_at)
		values ($1, $2, $3, $4, $5, 'completed', now())
		on conflict (github_delivery_id) do update set
			status = 'completed',
			completed_at = coalesce(public.usage_events.completed_at, now()),
			claim_token = null,
			claim_expires_at = null`,
		c.InstallationID, c.RepositoryID, usageKind, prNumber, deliveryID); err != nil {
		return fmt.Errorf("record usage: %w", err)
	}
	s.checkReferralMilestone(ctx, c.InstallationID)
	return nil
}

func newClaimToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate claim token: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// RenewUsageClaim extends the owner's lease while it executes. It
// returns ErrUsageClaimLost when the token no longer owns a pending
// claim, so the stale owner can stop before further side effects.
func (s *DBStore) RenewUsageClaim(ctx context.Context, deliveryID, claimToken string) error {
	tag, err := s.pool.Exec(ctx, `
		update public.usage_events
		set claim_expires_at = now() + make_interval(secs => $3)
		where github_delivery_id = $1 and status = 'pending'
		  and claim_token = $2`,
		deliveryID, claimToken, UsageClaimLease.Seconds())
	if err != nil {
		return fmt.Errorf("renew command usage claim: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrUsageClaimLost
	}
	return nil
}

// ReleaseUsageClaim removes a pending claim when its owner permanently
// did not run the command (for example the PR closed or commenting is
// forbidden), so failed/skipped commands never count. Only the owner
// token can release; a stale owner or a completed row is untouched.
func (s *DBStore) ReleaseUsageClaim(ctx context.Context, deliveryID, claimToken string) error {
	if deliveryID == "" || claimToken == "" {
		return nil
	}
	if _, err := s.pool.Exec(ctx, `
		delete from public.usage_events
		where github_delivery_id = $1 and status = 'pending'
		  and claim_token = $2`,
		deliveryID, claimToken); err != nil {
		return fmt.Errorf("release command usage claim: %w", err)
	}
	return nil
}

// FinalizeUsage turns the owner's pending command claim into the
// single completed (counted) usage row after public output has been
// posted. Only the owner token can finalize a pending claim; an
// already-completed delivery is a no-op keeping the original
// completion time and model metadata. A stale owner gets
// ErrUsageClaimLost and changes nothing. The model name is internal
// metadata only, never public output.
func (s *DBStore) FinalizeUsage(ctx context.Context, _ Context, _ int, _, deliveryID, modelName, claimToken string) error {
	var status, installationID string
	err := s.pool.QueryRow(ctx, `
		update public.usage_events
		set status = 'completed',
		    completed_at = coalesce(completed_at, now()),
		    model_name = coalesce($3, model_name),
		    claim_token = null,
		    claim_expires_at = null
		where github_delivery_id = $1
		  and (status = 'completed'
		       or (status = 'pending' and claim_token = $2))
		returning status, installation_id`,
		deliveryID, claimToken, nullableString(modelName)).Scan(
		&status, &installationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUsageClaimLost
	}
	if err != nil {
		return fmt.Errorf("finalize command usage event: %w", err)
	}
	s.checkReferralMilestone(ctx, installationID)
	return nil
}

// ReserveFixAttempt atomically increments reviews.fix_attempts when
// below the cap, creating the review row when needed. Concurrent fix
// flows cannot exceed MaxFixAttempts: the update only matches rows
// under the cap, and the schema check is the backstop.
func (s *DBStore) ReserveFixAttempt(ctx context.Context, c Context, prNumber int, headSHA string) (int, bool, error) {
	var attempt int
	err := s.pool.QueryRow(ctx, `
		insert into public.reviews
			(installation_id, repository_id, pr_number, head_sha,
			 status, fix_attempts)
		values ($1, $2, $3, $4, 'running', 1)
		on conflict (repository_id, pr_number) do update set
			fix_attempts = public.reviews.fix_attempts + 1
		where public.reviews.fix_attempts < $5
		returning fix_attempts`,
		c.InstallationID, c.RepositoryID, prNumber, headSHA,
		MaxFixAttempts).Scan(&attempt)
	if errors.Is(err, pgx.ErrNoRows) {
		return MaxFixAttempts, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("reserve fix attempt: %w", err)
	}
	return attempt, true, nil
}

// RecordFixCommit stores the fix commit SHA on the review row.
func (s *DBStore) RecordFixCommit(ctx context.Context, c Context, prNumber int, fixSHA string) error {
	if _, err := s.pool.Exec(ctx, `
		update public.reviews set last_fix_sha = $3, head_sha = $3
		where repository_id = $1 and pr_number = $2`,
		c.RepositoryID, prNumber, fixSHA); err != nil {
		return fmt.Errorf("record fix commit: %w", err)
	}
	return nil
}

// EnqueueAutonomyJob inserts one autonomy job with delivery-style
// dedupe. Payloads carry IDs only (validated by size here, matching
// the schema cap).
func (s *DBStore) EnqueueAutonomyJob(ctx context.Context, c Context, jobType string, payload map[string]any, dedupeKey string) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal autonomy job payload: %w", err)
	}
	if len(raw) > 8192 {
		return fmt.Errorf("autonomy job payload too large")
	}
	if _, err := s.pool.Exec(ctx, `
		insert into public.jobs
			(type, installation_id, repository_id, payload, dedupe_key)
		values ($1, $2, $3, $4::jsonb, $5)
		on conflict (dedupe_key) do nothing`,
		jobType, c.InstallationID, c.RepositoryID, string(raw),
		dedupeKey); err != nil {
		return fmt.Errorf("enqueue autonomy job: %w", err)
	}
	return nil
}

// RecordAudit writes one audit_log row for a bot autonomy action.
func (s *DBStore) RecordAudit(ctx context.Context, action, targetType, targetID string, metadata map[string]any) error {
	raw, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("marshal audit metadata: %w", err)
	}
	if _, err := s.pool.Exec(ctx, `
		insert into public.audit_log
			(actor_user_id, action, target_type, target_id, metadata)
		values (null, $1, $2, $3, $4::jsonb)`,
		action, targetType, targetID, string(raw)); err != nil {
		return fmt.Errorf("record audit: %w", err)
	}
	return nil
}

// ErrStatusClaimLost means the caller's token no longer owns the
// status-comment claim (lease expired and another trigger took over).
var ErrStatusClaimLost = errors.New("status comment claim no longer owned")

// ClaimStatusComment exclusively claims the status comment's
// create-or-edit step for one PR. The review row is created when
// needed (a fix or status line can precede any completed review),
// then locked: a live claim owned by another trigger reports Held,
// an expired claim is taken over atomically. The stored comment ID
// (status_comment_id, falling back to the legacy summary_comment_id)
// is returned so the owner edits in place instead of searching.
func (s *DBStore) ClaimStatusComment(ctx context.Context, c Context, prNumber int, headSHA, state string) (StatusClaim, error) {
	token, err := newClaimToken()
	if err != nil {
		return StatusClaim{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return StatusClaim{}, fmt.Errorf("begin claim status comment: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
		insert into public.reviews
			(installation_id, repository_id, pr_number, head_sha, status)
		values ($1, $2, $3, $4, 'running')
		on conflict (repository_id, pr_number) do nothing`,
		c.InstallationID, c.RepositoryID, prNumber, headSHA); err != nil {
		return StatusClaim{}, fmt.Errorf("ensure review row for status claim: %w", err)
	}
	var commentID *int64
	var claimToken *string
	var claimLive bool
	if err := tx.QueryRow(ctx, `
		select coalesce(status_comment_id, summary_comment_id),
		       status_claim_token,
		       coalesce(status_claim_expires_at > now(), false)
		from public.reviews
		where repository_id = $1 and pr_number = $2
		for update`, c.RepositoryID, prNumber).Scan(
		&commentID, &claimToken, &claimLive); err != nil {
		return StatusClaim{}, fmt.Errorf("lock review row for status claim: %w", err)
	}
	if claimLive && claimToken != nil && *claimToken != "" {
		return StatusClaim{Held: true}, nil
	}
	if _, err := tx.Exec(ctx, `
		update public.reviews
		set status_claim_token = $3,
		    status_claim_expires_at = now() + make_interval(secs => $4),
		    status_state = $5,
		    status_head_sha = $6
		where repository_id = $1 and pr_number = $2`,
		c.RepositoryID, prNumber, token, StatusClaimLease.Seconds(),
		state, headSHA); err != nil {
		return StatusClaim{}, fmt.Errorf("claim status comment: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return StatusClaim{}, fmt.Errorf("commit claim status comment: %w", err)
	}
	claim := StatusClaim{Token: token}
	if commentID != nil {
		claim.CommentID = *commentID
	}
	return claim, nil
}

// RecordStatusComment stores the status comment ID and state and
// clears the claim. summary_comment_id is mirrored so the summary
// and status comment stay the same comment for every reader. Only
// the claim owner may record; a stale owner gets ErrStatusClaimLost
// and changes nothing (marker adoption recovers the ID later).
func (s *DBStore) RecordStatusComment(ctx context.Context, c Context, prNumber int, commentID int64, state, claimToken string) error {
	tag, err := s.pool.Exec(ctx, `
		update public.reviews
		set status_comment_id = $3,
		    summary_comment_id = $3,
		    status_state = $4,
		    status_claim_token = null,
		    status_claim_expires_at = null
		where repository_id = $1 and pr_number = $2
		  and status_claim_token = $5`,
		c.RepositoryID, prNumber, commentID, state, claimToken)
	if err != nil {
		return fmt.Errorf("record status comment: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrStatusClaimLost
	}
	return nil
}

// ReleaseStatusClaim clears the owner's claim when the update did
// not happen, so the next trigger can claim immediately instead of
// waiting for lease expiry. A stale owner's release is a no-op.
func (s *DBStore) ReleaseStatusClaim(ctx context.Context, c Context, prNumber int, claimToken string) error {
	if claimToken == "" {
		return nil
	}
	if _, err := s.pool.Exec(ctx, `
		update public.reviews
		set status_claim_token = null, status_claim_expires_at = null
		where repository_id = $1 and pr_number = $2
		  and status_claim_token = $3`,
		c.RepositoryID, prNumber, claimToken); err != nil {
		return fmt.Errorf("release status claim: %w", err)
	}
	return nil
}

func nullableString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
