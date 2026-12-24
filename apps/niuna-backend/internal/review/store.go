package review

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Context is the database view one review job needs: installation plan
// and status, repository settings, and prior review state. Metadata
// only — no code, diffs, or comment bodies.
type Context struct {
	InstallationID       string // uuid
	GitHubInstallationID int64
	Plan                 string
	InstallationStatus   string
	RepositoryID         string // uuid
	RepoFullName         string
	RepoActive           bool
	RepoEnabled          bool
	RepoRemoved          bool
	Language             string
	IgnorePaths          []string
	CustomInstructions   string
	// Prior review state (zero when never reviewed).
	LastReviewedSHA  string
	SummaryCommentID int64
	ReviewStatus     string
}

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

// Store persists review metadata and loads LLM model configuration.
// Implemented by DBStore; faked in handler tests.
type Store interface {
	LoadContext(ctx context.Context, githubInstallationID, githubRepoID int64, prNumber int) (Context, error)
	LoadModels(ctx context.Context, tier string) ([]ModelConfig, error)
	MarkRunning(ctx context.Context, c Context, prNumber int, headSHA string) error
	MarkCompleted(ctx context.Context, c Context, prNumber int, headSHA string, summaryCommentID int64, usageKind, deliveryID, modelName string) error
	MarkSkipped(ctx context.Context, c Context, prNumber int, headSHA string) error
	MarkFailed(ctx context.Context, c Context, prNumber int, headSHA string) error
	RecordUsage(ctx context.Context, c Context, prNumber int, usageKind, deliveryID, modelName string) error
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
	err := s.pool.QueryRow(ctx, `
		select i.id, i.github_installation_id, i.plan, i.status,
		       r.id, r.full_name, r.is_active, r.is_enabled,
		       r.removed_at is not null, r.language, r.ignore_paths,
		       r.custom_instructions
		from public.installations i
		join public.repositories r on r.installation_id = i.id
		where i.github_installation_id = $1 and r.github_repo_id = $2`,
		githubInstallationID, githubRepoID).Scan(
		&c.InstallationID, &c.GitHubInstallationID, &c.Plan, &c.InstallationStatus,
		&c.RepositoryID, &c.RepoFullName, &c.RepoActive, &c.RepoEnabled,
		&c.RepoRemoved, &c.Language, &c.IgnorePaths, &customInstructions)
	if errors.Is(err, pgx.ErrNoRows) {
		return Context{}, ErrUnknownContext
	}
	if err != nil {
		return Context{}, fmt.Errorf("load review context: %w", err)
	}
	if customInstructions != nil {
		c.CustomInstructions = *customInstructions
	}
	var lastSHA *string
	var commentID *int64
	err = s.pool.QueryRow(ctx, `
		select last_reviewed_sha, summary_comment_id, status
		from public.reviews
		where repository_id = $1 and pr_number = $2`,
		c.RepositoryID, prNumber).Scan(&lastSHA, &commentID, &c.ReviewStatus)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Context{}, fmt.Errorf("load prior review: %w", err)
	}
	if lastSHA != nil {
		c.LastReviewedSHA = *lastSHA
	}
	if commentID != nil {
		c.SummaryCommentID = *commentID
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

// MarkCompleted records a finished review and one usage event. The
// usage insert is idempotent on the webhook delivery ID, so a retried
// job never double-counts (limit enforcement itself is step 7; counting
// starts here so history is complete).
func (s *DBStore) MarkCompleted(ctx context.Context, c Context, prNumber int, headSHA string, summaryCommentID int64, usageKind, deliveryID, modelName string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin mark completed: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var commentArg *int64
	if summaryCommentID > 0 {
		commentArg = &summaryCommentID
	}
	if _, err := tx.Exec(ctx, `
		insert into public.reviews
			(installation_id, repository_id, pr_number, head_sha,
			 last_reviewed_sha, status, summary_comment_id, last_reviewed_at,
			 model_name)
		values ($1, $2, $3, $4, $4, 'completed', $5, now(), $6)
		on conflict (repository_id, pr_number) do update set
			head_sha = excluded.head_sha,
			last_reviewed_sha = excluded.head_sha,
			status = 'completed',
			summary_comment_id = coalesce(excluded.summary_comment_id,
				public.reviews.summary_comment_id),
			last_reviewed_at = now(),
			model_name = excluded.model_name`,
		c.InstallationID, c.RepositoryID, prNumber, headSHA, commentArg,
		nullableString(modelName)); err != nil {
		return fmt.Errorf("mark review completed: %w", err)
	}
	var deliveryArg *string
	if deliveryID != "" {
		deliveryArg = &deliveryID
	}
	if _, err := tx.Exec(ctx, `
		insert into public.usage_events
			(installation_id, repository_id, kind, pr_number, github_delivery_id,
			 model_name)
		values ($1, $2, $3, $4, $5, $6)
		on conflict (github_delivery_id) do nothing`,
		c.InstallationID, c.RepositoryID, usageKind, prNumber, deliveryArg,
		nullableString(modelName)); err != nil {
		return fmt.Errorf("record usage event: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit mark completed: %w", err)
	}
	return nil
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

// RecordUsage inserts one usage event for a completed command
// (command_review / command_explain / command_summary). Idempotent on
// the webhook delivery ID, so a retried job never double-counts. The
// model name is internal metadata only, never public output.
func (s *DBStore) RecordUsage(ctx context.Context, c Context, prNumber int, usageKind, deliveryID, modelName string) error {
	var deliveryArg *string
	if deliveryID != "" {
		deliveryArg = &deliveryID
	}
	if _, err := s.pool.Exec(ctx, `
		insert into public.usage_events
			(installation_id, repository_id, kind, pr_number, github_delivery_id,
			 model_name)
		values ($1, $2, $3, $4, $5, $6)
		on conflict (github_delivery_id) do nothing`,
		c.InstallationID, c.RepositoryID, usageKind, prNumber, deliveryArg,
		nullableString(modelName)); err != nil {
		return fmt.Errorf("record command usage event: %w", err)
	}
	return nil
}

func nullableString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
