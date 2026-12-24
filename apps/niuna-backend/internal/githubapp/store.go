package githubapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/jobs"
)

// DBStore persists installation tracking and enqueues webhook jobs.
// All SQL goes through the production pool (db.Connect, simple query
// protocol for Supabase's transaction-mode pooler); jsonb writes use
// string + ::jsonb via jobs.Enqueue.
type DBStore struct {
	pool  *pgxpool.Pool
	queue *jobs.Queue
}

// NewDBStore builds a DBStore on the given pool.
func NewDBStore(pool *pgxpool.Pool) *DBStore {
	return &DBStore{pool: pool, queue: jobs.NewQueue(pool)}
}

var errUnknownInstallation = errors.New("unknown installation")

type installationRow struct {
	id     string
	plan   string
	status string
}

// ApplyInstallation applies an `installation` lifecycle event
// synchronously and idempotently: duplicate deliveries upsert the same
// rows. Uninstall marks the installation uninstalled and deactivates its
// repositories without hard-deleting data (grace period per
// REQUIREMENT.md section 7 DEFAULT); queued jobs are moved to dead so a
// removed installation never gets reviewed.
func (s *DBStore) ApplyInstallation(ctx context.Context, ev installationEvent) error {
	status := "active"
	switch ev.Action {
	case "deleted":
		status = "uninstalled"
	case "suspend":
		status = "suspended"
	case "created", "unsuspend", "new_permissions_accepted":
		if ev.Installation.SuspendedAt != nil {
			status = "suspended"
		}
	}
	return s.inTx(ctx, func(tx pgx.Tx) error {
		inst, err := upsertInstallation(ctx, tx, ev.Installation, status)
		if err != nil {
			return err
		}
		if ev.Action == "deleted" {
			if _, err := tx.Exec(ctx, `
				update public.repositories
				set is_active = false, removed_at = coalesce(removed_at, now())
				where installation_id = $1`, inst.id); err != nil {
				return fmt.Errorf("deactivate repositories on uninstall: %w", err)
			}
			if _, err := tx.Exec(ctx, `
				update public.jobs
				set status = 'dead', locked_at = null, locked_by = null,
				    last_error = 'installation deleted'
				where installation_id = $1 and status in ('queued', 'running')`,
				inst.id); err != nil {
				return fmt.Errorf("cancel jobs on uninstall: %w", err)
			}
			return nil
		}
		if len(ev.Repositories) > 0 {
			return upsertRepositories(ctx, tx, inst, ev.Repositories)
		}
		return nil
	})
}

// ApplyRepositories applies an `installation_repositories` event: added
// repositories are upserted (free-plan active limit respected), removed
// repositories are marked removed and inactive. Settings of existing
// repositories are preserved.
func (s *DBStore) ApplyRepositories(ctx context.Context, ev repositoriesEvent) error {
	status := "active"
	if ev.Installation.SuspendedAt != nil {
		status = "suspended"
	}
	return s.inTx(ctx, func(tx pgx.Tx) error {
		inst, err := upsertInstallation(ctx, tx, ev.Installation, status)
		if err != nil {
			if errors.Is(err, errUnknownInstallation) {
				// Repository events for an installation we never saw
				// created cannot be tracked without account identity.
				return nil
			}
			return err
		}
		if len(ev.Added) > 0 {
			if err := upsertRepositories(ctx, tx, inst, ev.Added); err != nil {
				return err
			}
		}
		for _, repo := range ev.Removed {
			if _, err := tx.Exec(ctx, `
				update public.repositories
				set is_active = false, removed_at = coalesce(removed_at, now())
				where installation_id = $1 and github_repo_id = $2`,
				inst.id, repo.ID); err != nil {
				return fmt.Errorf("mark repository removed: %w", err)
			}
		}
		return nil
	})
}

// EnqueueJob resolves the installation/repository rows for a PR or
// comment event and enqueues the IDs-only job with delivery-ID dedupe,
// so duplicate deliveries never double-enqueue (and therefore never
// double-count usage in later steps). Work for suspended/uninstalled
// installations and inactive/disabled/removed repositories is ignored
// with a machine-readable reason; the limit-reached comment for
// over-limit repositories arrives with plans/limits (step 7).
func (s *DBStore) EnqueueJob(ctx context.Context, req jobRequest) (enqueueResult, error) {
	var inst installationRow
	var repoID string
	var ignored string
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		status := "active"
		if req.Installation.SuspendedAt != nil {
			status = "suspended"
		}
		row, err := upsertInstallation(ctx, tx, req.Installation, status)
		if err != nil {
			if errors.Is(err, errUnknownInstallation) {
				ignored = "unknown_installation"
				return nil
			}
			return err
		}
		inst = row
		if inst.status != "active" {
			ignored = "installation_not_active"
			return nil
		}
		if err := upsertRepositories(ctx, tx, inst, []RepositoryRef{req.Repository}); err != nil {
			return err
		}
		var isActive, isEnabled bool
		var removed bool
		err = tx.QueryRow(ctx, `
			select id, is_active, is_enabled, removed_at is not null
			from public.repositories
			where installation_id = $1 and github_repo_id = $2`,
			inst.id, req.Repository.ID).Scan(&repoID, &isActive, &isEnabled, &removed)
		if err != nil {
			return fmt.Errorf("load repository for job: %w", err)
		}
		switch {
		case removed:
			ignored = "repository_removed"
		case !isActive:
			ignored = "repository_inactive"
		case !isEnabled:
			ignored = "repository_disabled"
		}
		return nil
	})
	if err != nil {
		return enqueueResult{}, err
	}
	if ignored != "" {
		return enqueueResult{Ignored: true, Reason: ignored}, nil
	}
	payload, err := json.Marshal(req.Payload)
	if err != nil {
		return enqueueResult{}, fmt.Errorf("marshal job payload: %w", err)
	}
	dedupeKey := "github-delivery:" + req.DeliveryID + ":" + req.Type
	job, created, err := s.queue.Enqueue(ctx, jobs.EnqueueParams{
		Type:           req.Type,
		InstallationID: &inst.id,
		RepositoryID:   &repoID,
		Payload:        payload,
		DedupeKey:      &dedupeKey,
	})
	if err != nil {
		return enqueueResult{}, err
	}
	return enqueueResult{JobID: job.ID, Created: created}, nil
}

func (s *DBStore) inTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

// upsertInstallation inserts or updates the installation row and locks it
// for the rest of the transaction (the free-repo trigger requires the
// backend to lock the installation row when activating repositories).
// Reinstalling after uninstall restarts the usage cycle. Payloads without
// account identity (pull_request/comment events carry only the
// installation ID) can only resolve an existing row.
func upsertInstallation(ctx context.Context, tx pgx.Tx, ref InstallationRef, status string) (installationRow, error) {
	if ref.ID <= 0 {
		return installationRow{}, fmt.Errorf("installation id must be positive")
	}
	if ref.Account.ID <= 0 {
		var row installationRow
		err := tx.QueryRow(ctx, `
			select id, plan, status from public.installations
			where github_installation_id = $1 for update`, ref.ID).
			Scan(&row.id, &row.plan, &row.status)
		if errors.Is(err, pgx.ErrNoRows) {
			return installationRow{}, errUnknownInstallation
		}
		if err != nil {
			return installationRow{}, fmt.Errorf("load installation: %w", err)
		}
		return row, nil
	}
	accountType, err := normalizeAccountType(ref.Account.Type)
	if err != nil {
		return installationRow{}, err
	}
	var row installationRow
	err = tx.QueryRow(ctx, `
		insert into public.installations
			(github_installation_id, account_github_id, account_login,
			 account_type, status, uninstalled_at)
		values ($1, $2, $3, $4, $5,
			case when $5 = 'uninstalled' then now() else null end)
		on conflict (github_installation_id) do update set
			account_github_id = excluded.account_github_id,
			account_login = excluded.account_login,
			account_type = excluded.account_type,
			status = case
				when public.installations.status = 'blocked'
					then public.installations.status
				else excluded.status
			end,
			uninstalled_at = case
				when excluded.status = 'uninstalled'
					then coalesce(public.installations.uninstalled_at, now())
				else null
			end,
			cycle_started_at = case
				when public.installations.status = 'uninstalled'
					and excluded.status = 'active' then now()
				else public.installations.cycle_started_at
			end,
			installed_at = case
				when public.installations.status = 'uninstalled'
					and excluded.status = 'active' then now()
				else public.installations.installed_at
			end
		returning id, plan, status`,
		ref.ID, ref.Account.ID, ref.Account.Login, accountType, status).
		Scan(&row.id, &row.plan, &row.status)
	if err != nil {
		return installationRow{}, fmt.Errorf("upsert installation: %w", err)
	}
	// Lock the row for repository activation decisions in this tx.
	if _, err := tx.Exec(ctx,
		`select id from public.installations where id = $1 for update`, row.id); err != nil {
		return installationRow{}, fmt.Errorf("lock installation: %w", err)
	}
	return row, nil
}

func normalizeAccountType(t string) (string, error) {
	switch strings.ToLower(t) {
	case "user":
		return "user", nil
	case "organization":
		return "organization", nil
	default:
		return "", fmt.Errorf("unknown installation account type %q", t)
	}
}

// upsertRepositories inserts/updates repositories for an installation.
// New (or re-added) repositories become active while capacity allows:
// unlimited on paid, first 2 on free (REQUIREMENT.md section 2 DEFAULT:
// the first repositories to receive work are the active ones; the
// dashboard can change selection later). Existing active flags and
// dashboard settings are preserved; full_name/private follow renames.
func upsertRepositories(ctx context.Context, tx pgx.Tx, inst installationRow, repos []RepositoryRef) error {
	var activeCount int
	if err := tx.QueryRow(ctx, `
		select count(*) from public.repositories
		where installation_id = $1 and is_active and removed_at is null`,
		inst.id).Scan(&activeCount); err != nil {
		return fmt.Errorf("count active repositories: %w", err)
	}
	for _, repo := range repos {
		if repo.ID <= 0 || repo.FullName == "" {
			continue
		}
		var existingActive bool
		var existingRemoved bool
		err := tx.QueryRow(ctx, `
			select is_active, removed_at is not null
			from public.repositories
			where installation_id = $1 and github_repo_id = $2`,
			inst.id, repo.ID).Scan(&existingActive, &existingRemoved)
		switch {
		case err == nil:
			active := existingActive && !existingRemoved
			if existingRemoved {
				// Re-added after removal: capacity decides again.
				active = inst.status == "active" &&
					(inst.plan == "paid" || activeCount < 2)
			}
			if _, err := tx.Exec(ctx, `
				update public.repositories
				set full_name = $3, is_private = $4, is_active = $5,
				    removed_at = null
				where installation_id = $1 and github_repo_id = $2`,
				inst.id, repo.ID, repo.FullName, repo.Private, active); err != nil {
				return fmt.Errorf("update repository: %w", err)
			}
			if active && !(existingActive && !existingRemoved) {
				activeCount++
			}
		case errors.Is(err, pgx.ErrNoRows):
			active := inst.status == "active" &&
				(inst.plan == "paid" || activeCount < 2)
			if _, err := tx.Exec(ctx, `
				insert into public.repositories
					(installation_id, github_repo_id, full_name, is_private, is_active)
				values ($1, $2, $3, $4, $5)`,
				inst.id, repo.ID, repo.FullName, repo.Private, active); err != nil {
				return fmt.Errorf("insert repository: %w", err)
			}
			if active {
				activeCount++
			}
		default:
			return fmt.Errorf("load repository: %w", err)
		}
	}
	return nil
}
