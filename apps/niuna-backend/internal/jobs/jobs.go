// Package jobs is the Postgres-backed async job queue (REQUIREMENT.md
// section 7; no Redis in v1). It works on the jobs table from roadmap
// step 2 (supabase/migrations).
//
// METADATA ONLY: payloads carry IDs only — never user code, diffs, or
// comment bodies. The schema enforces an 8 KB payload cap; Enqueue
// enforces the same limit before insert.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Job types, matching the check constraint on jobs.type. Review handlers
// arrive in step 5; command/limit handlers in steps 6-7.
const (
	TypeAutoReview        = "auto_review"
	TypeIncrementalReview = "incremental_review"
	TypeCommand           = "command"
	TypeLimitComment      = "limit_comment"
	// Autonomy boundaries (owner decisions, 2026-12-25): one fix flow
	// after a review with findings, and merge re-evaluation when
	// checks or approvals change.
	TypeAutonomyFix   = "autonomy_fix"
	TypeAutonomyMerge = "autonomy_merge"
	// Account-required gate (owner decision, 2026-12-26): one signup
	// notice comment per PR for installations not linked to a website
	// account. Never counts usage.
	TypeSignupNotice = "signup_notice"
)

// MaxPayloadBytes mirrors the schema cap: pg_column_size(payload) <= 8192.
const MaxPayloadBytes = 8192

// Job is one row of the jobs table.
type Job struct {
	ID             string
	Type           string
	InstallationID *string
	RepositoryID   *string
	Payload        json.RawMessage
	DedupeKey      *string
	Status         string
	Attempts       int
	MaxAttempts    int
	RunAfter       time.Time
	LockedAt       *time.Time
	LockedBy       *string
	LastError      *string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// EnqueueParams describes a job to enqueue. Payload must be a JSON object
// containing IDs only.
type EnqueueParams struct {
	Type           string
	InstallationID *string
	RepositoryID   *string
	Payload        json.RawMessage
	// DedupeKey makes enqueue idempotent (e.g. webhook delivery + type).
	// Enqueueing the same key twice returns the existing job.
	DedupeKey   *string
	MaxAttempts int // 0 means schema default (5)
	RunAfter    time.Time
}

// ValidType reports whether t is a known job type.
func ValidType(t string) bool {
	switch t {
	case TypeAutoReview, TypeIncrementalReview, TypeCommand, TypeLimitComment,
		TypeAutonomyFix, TypeAutonomyMerge, TypeSignupNotice:
		return true
	}
	return false
}

// ValidatePayload enforces the IDs-only payload rules: a JSON object of
// at most MaxPayloadBytes. Empty means {}.
func ValidatePayload(payload json.RawMessage) (json.RawMessage, error) {
	if len(payload) == 0 {
		return json.RawMessage(`{}`), nil
	}
	if len(payload) > MaxPayloadBytes {
		return nil, fmt.Errorf("job payload is %d bytes, limit is %d", len(payload), MaxPayloadBytes)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(payload, &obj); err != nil || obj == nil {
		return nil, fmt.Errorf("job payload must be a JSON object containing IDs only")
	}
	return payload, nil
}

// Backoff returns the retry delay after the given attempt count
// (1-based): 30s doubling, capped at 15 minutes.
func Backoff(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	delay := 30 * time.Second
	for i := 1; i < attempts && delay < 15*time.Minute; i++ {
		delay *= 2
	}
	if delay > 15*time.Minute {
		delay = 15 * time.Minute
	}
	return delay
}

// Store is the job queue persistence interface, implemented by Queue and
// faked in worker tests.
type Store interface {
	Enqueue(ctx context.Context, params EnqueueParams) (job Job, created bool, err error)
	// Claim takes the oldest due queued job whose type is in types.
	// Types without a registered handler are never claimed, so jobs for
	// later roadmap steps (e.g. command jobs before step 6) stay queued
	// untouched instead of being burned through retry/dead.
	Claim(ctx context.Context, workerID string, types []string) (job Job, ok bool, err error)
	Complete(ctx context.Context, jobID, workerID string) error
	Fail(ctx context.Context, job Job, workerID string, cause error) error
	RequeueStale(ctx context.Context, olderThan time.Duration) (int64, error)
}

// Queue is the Postgres-backed Store.
type Queue struct {
	pool *pgxpool.Pool
}

// NewQueue returns a Queue using the given pool.
func NewQueue(pool *pgxpool.Pool) *Queue {
	return &Queue{pool: pool}
}

const jobColumns = `id, type, installation_id, repository_id, payload,
	dedupe_key, status, attempts, max_attempts, run_after, locked_at,
	locked_by, last_error, created_at, updated_at`

func scanJob(row pgx.Row) (Job, error) {
	var j Job
	err := row.Scan(&j.ID, &j.Type, &j.InstallationID, &j.RepositoryID,
		&j.Payload, &j.DedupeKey, &j.Status, &j.Attempts, &j.MaxAttempts,
		&j.RunAfter, &j.LockedAt, &j.LockedBy, &j.LastError, &j.CreatedAt,
		&j.UpdatedAt)
	return j, err
}

// Enqueue inserts a job. With a DedupeKey, a duplicate enqueue returns
// the existing job with created=false instead of inserting a second row.
func (q *Queue) Enqueue(ctx context.Context, params EnqueueParams) (Job, bool, error) {
	if !ValidType(params.Type) {
		return Job{}, false, fmt.Errorf("unknown job type %q", params.Type)
	}
	payload, err := ValidatePayload(params.Payload)
	if err != nil {
		return Job{}, false, err
	}
	maxAttempts := params.MaxAttempts
	if maxAttempts == 0 {
		maxAttempts = 5
	}
	if maxAttempts < 0 {
		return Job{}, false, fmt.Errorf("max_attempts must be positive")
	}
	runAfter := params.RunAfter
	if runAfter.IsZero() {
		runAfter = time.Now()
	}

	// The pool uses pgx's simple query protocol for Supabase's
	// transaction-mode pooler (see internal/db). Under that protocol a
	// raw []byte argument is sent as a bytea hex literal, which the
	// jsonb payload column rejects — pass the payload as string with an
	// explicit ::jsonb cast instead.
	row := q.pool.QueryRow(ctx, `
		insert into public.jobs
			(type, installation_id, repository_id, payload, dedupe_key,
			 max_attempts, run_after)
		values ($1, $2, $3, $4::jsonb, $5, $6, $7)
		on conflict (dedupe_key) do nothing
		returning `+jobColumns,
		params.Type, params.InstallationID, params.RepositoryID, string(payload),
		params.DedupeKey, maxAttempts, runAfter)
	job, err := scanJob(row)
	if errors.Is(err, pgx.ErrNoRows) && params.DedupeKey != nil {
		existing, ferr := scanJob(q.pool.QueryRow(ctx,
			`select `+jobColumns+` from public.jobs where dedupe_key = $1`,
			*params.DedupeKey))
		if ferr != nil {
			return Job{}, false, fmt.Errorf("load deduplicated job: %w", ferr)
		}
		return existing, false, nil
	}
	if err != nil {
		return Job{}, false, fmt.Errorf("enqueue job: %w", err)
	}
	return job, true, nil
}

// Claim atomically takes the oldest due queued job of one of types for
// workerID using FOR UPDATE SKIP LOCKED, so concurrent workers never
// claim the same job. ok=false means no job of those types was due. The
// type list is expanded into placeholders (not an array parameter) so it
// works under pgx's simple query protocol on the transaction pooler.
func (q *Queue) Claim(ctx context.Context, workerID string, types []string) (Job, bool, error) {
	if len(types) == 0 {
		return Job{}, false, nil
	}
	placeholders := make([]string, len(types))
	args := make([]any, 0, len(types)+1)
	args = append(args, workerID)
	for i, typ := range types {
		if !ValidType(typ) {
			return Job{}, false, fmt.Errorf("unknown job type %q", typ)
		}
		placeholders[i] = fmt.Sprintf("$%d", i+2)
		args = append(args, typ)
	}
	row := q.pool.QueryRow(ctx, `
		update public.jobs
		set status = 'running', locked_at = now(), locked_by = $1,
			attempts = attempts + 1
		where id = (
			select id from public.jobs
			where status = 'queued' and run_after <= now()
			  and type in (`+strings.Join(placeholders, ", ")+`)
			order by run_after, created_at
			for update skip locked
			limit 1
		)
		returning `+jobColumns, args...)
	job, err := scanJob(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, false, nil
	}
	if err != nil {
		return Job{}, false, fmt.Errorf("claim job: %w", err)
	}
	return job, true, nil
}

// Complete marks a claimed job completed. Only the claiming worker may
// complete it.
func (q *Queue) Complete(ctx context.Context, jobID, workerID string) error {
	tag, err := q.pool.Exec(ctx, `
		update public.jobs
		set status = 'completed', locked_at = null, locked_by = null,
			last_error = null
		where id = $1 and status = 'running' and locked_by = $2`,
		jobID, workerID)
	if err != nil {
		return fmt.Errorf("complete job: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("complete job %s: not running under worker %s", jobID, workerID)
	}
	return nil
}

// Fail records a handler failure: the job is requeued with exponential
// backoff, or moved to dead once attempts reach max_attempts. The error
// text is truncated to the schema limit and must never contain secrets
// or user code — handlers are responsible for safe error messages.
func (q *Queue) Fail(ctx context.Context, job Job, workerID string, cause error) error {
	msg := cause.Error()
	if len(msg) > 2000 {
		msg = msg[:2000]
	}
	status := "queued"
	runAfter := time.Now().Add(Backoff(job.Attempts))
	if job.Attempts >= job.MaxAttempts {
		status = "dead"
		runAfter = time.Now()
	}
	tag, err := q.pool.Exec(ctx, `
		update public.jobs
		set status = $3, run_after = $4, locked_at = null, locked_by = null,
			last_error = $5
		where id = $1 and status = 'running' and locked_by = $2`,
		job.ID, workerID, status, runAfter, msg)
	if err != nil {
		return fmt.Errorf("fail job: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("fail job %s: not running under worker %s", job.ID, workerID)
	}
	return nil
}

// RequeueStale returns running jobs whose lock is older than olderThan
// (worker crashed or hung) to the queue. Attempts already counted at
// claim time, so a repeatedly crashing job still reaches dead.
func (q *Queue) RequeueStale(ctx context.Context, olderThan time.Duration) (int64, error) {
	tag, err := q.pool.Exec(ctx, `
		update public.jobs
		set status = case when attempts >= max_attempts then 'dead' else 'queued' end,
			run_after = now(), locked_at = null, locked_by = null,
			last_error = coalesce(last_error, 'worker lock expired')
		where status = 'running'
		  and locked_at < now() - make_interval(secs => $1)`,
		olderThan.Seconds())
	if err != nil {
		return 0, fmt.Errorf("requeue stale jobs: %w", err)
	}
	return tag.RowsAffected(), nil
}
