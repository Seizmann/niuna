package githubapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/jobs"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/plan"
)

// DBStore persists installation tracking and enqueues webhook jobs.
// All SQL goes through the production pool (db.Connect, simple query
// protocol for Supabase's transaction-mode pooler); jsonb writes use
// string + ::jsonb via jobs.Enqueue.
type DBStore struct {
	pool       *pgxpool.Pool
	queue      *jobs.Queue
	reconciler installationRepositoriesLister
}

// installationRepositoriesLister is the GitHub API slice used to
// reconcile repository-selection transitions. GitHub documents that
// repositories_removed is empty when repository_selection changes from
// "all" to "selected", and does not guarantee repositories_added is the
// complete selected set, so the complete set comes from the API.
type installationRepositoriesLister interface {
	ListInstallationRepositories(
		ctx context.Context, installationID int64,
	) (InstallationRepositories, error)
}

// NewDBStore builds a DBStore on the given pool.
func NewDBStore(pool *pgxpool.Pool) *DBStore {
	return &DBStore{pool: pool, queue: jobs.NewQueue(pool)}
}

// NewDBStoreWithReconciler builds a DBStore that can reconcile
// all -> selected installation transitions through the GitHub API.
func NewDBStoreWithReconciler(
	pool *pgxpool.Pool, reconciler installationRepositoriesLister,
) *DBStore {
	store := NewDBStore(pool)
	store.reconciler = reconciler
	return store
}

var errUnknownInstallation = errors.New("unknown installation")

type installationRow struct {
	id string
	// plan is the stored billing plan; trialEndsAt/grantEndsAt
	// upgrade the effective plan to paid while a star trial or
	// Pro grant runs.
	plan                        string
	trialEndsAt                 *time.Time
	grantEndsAt                 *time.Time
	status                      string
	repositorySelection         string
	previousRepositorySelection string
	previousStatus              string
	previousUpdatedAt           time.Time
	existed                     bool
}

// effectivePlan is the plan activation/promotion/limit-comment
// decisions must use: paid while a star trial or Pro grant is
// active.
func (inst installationRow) effectivePlan() string {
	return plan.Effective(inst.plan, inst.trialEndsAt, inst.grantEndsAt,
		time.Now())
}

// reconciliationExpectation is the stored installation state observed
// before fetching the complete selected set from the GitHub API. The
// fetch happens outside the tracking transaction, so the state is
// rechecked under lock before the fetched set is applied: if another
// webhook changed the installation in between, the fetched snapshot is
// stale and must not overwrite the newer state. updated_at is part of
// the expectation so metadata- or delta-only concurrent updates are
// detected too, not just selection/status transitions.
//
// A stale snapshot never silently drops the webhook: a mismatch only
// proves the installation changed, not that the newer webhook applied
// this event's repository delta. Callers re-read the current state and
// retry with a fresh API snapshot a bounded number of times, then
// return a retryable error so the delivery can be redelivered.
type reconciliationExpectation struct {
	selection string
	status    string
	updatedAt time.Time
	exists    bool
}

var errStaleReconciliation = errors.New(
	"installation state changed during repository reconciliation")

// maxSelectedReconciliationAttempts bounds fresh-snapshot retries when
// concurrent webhooks keep changing the installation during the API
// fetch. Exhausting the attempts returns an error (HTTP 500) instead
// of acknowledging and dropping the event.
const maxSelectedReconciliationAttempts = 3

func staleReconciliationError() error {
	return fmt.Errorf(
		"%w after %d attempts; webhook delivery can be redelivered",
		errStaleReconciliation, maxSelectedReconciliationAttempts)
}

func (e reconciliationExpectation) matches(inst installationRow) bool {
	if inst.existed != e.exists ||
		inst.previousRepositorySelection != e.selection {
		return false
	}
	if !e.exists {
		return true
	}
	return inst.previousStatus == e.status &&
		inst.previousUpdatedAt.Equal(e.updatedAt)
}

// lockInstallationTx serializes tracking transactions for one GitHub
// installation. Reconciliation rechecks the pre-fetch state inside
// this lock, so a concurrent webhook cannot commit a newer selection
// between the recheck and applying the fetched set.
func lockInstallationTx(
	ctx context.Context, tx pgx.Tx, githubInstallationID int64,
) error {
	if _, err := tx.Exec(ctx, `
		select pg_advisory_xact_lock(
			hashtextextended('niuna-installation:' || $1::text, 0))`,
		githubInstallationID); err != nil {
		return fmt.Errorf("lock installation tracking: %w", err)
	}
	return nil
}

const (
	repositorySelectionAll      = "all"
	repositorySelectionSelected = "selected"
)

func normalizeRepositorySelection(selection string) string {
	switch strings.ToLower(strings.TrimSpace(selection)) {
	case repositorySelectionAll:
		return repositorySelectionAll
	case repositorySelectionSelected:
		return repositorySelectionSelected
	default:
		return ""
	}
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
	selection := normalizeRepositorySelection(ev.Installation.RepositorySelection)
	if ev.Action == "deleted" || ev.Action == "suspend" {
		// Do not record a selection transition while suspended or
		// deleted: the next unsuspend/reinstall must still reconcile
		// a selected set that may have changed in the meantime.
		ev.Installation.RepositorySelection = ""
	} else {
		ev.Installation.RepositorySelection = selection
	}

	// An unsuspend/new-permissions event can be the first event that
	// reveals a selected installation whose stored selection is still
	// "all" or unknown (legacy rows). Reconcile from the API because
	// the payload does not carry a complete selected set.
	if (ev.Action == "unsuspend" || ev.Action == "new_permissions_accepted") &&
		selection == repositorySelectionSelected && status == "active" {
		attempted := false
		for attempt := 1; attempt <= maxSelectedReconciliationAttempts; attempt++ {
			previous, storedStatus, updatedAt, exists, err :=
				s.storedInstallationState(ctx, ev.Installation.ID)
			if err != nil {
				return err
			}
			if attempt == 1 &&
				(!exists || previous == repositorySelectionSelected) {
				break
			}
			if attempt > 1 && (!exists || storedStatus != "active") {
				// The installation changed lifecycle state while
				// the snapshot was being fetched (for example a
				// newer suspend/delete). Applying this older
				// unsuspend now could resurrect it, and silently
				// dropping it could lose the selected set, so
				// fail retryably and let redelivery re-evaluate
				// against the then-current state.
				return staleReconciliationError()
			}
			attempted = true
			expectation := reconciliationExpectation{
				selection: previous, status: storedStatus,
				updatedAt: updatedAt, exists: exists,
			}
			reconciled, err := s.fetchSelectedRepositories(
				ctx, ev.Installation.ID)
			if err != nil {
				return err
			}
			err = s.applyInstallationTx(
				ctx, ev, status, selection, true, reconciled, expectation)
			if errors.Is(err, errStaleReconciliation) {
				// Re-read current state and retry with a fresh
				// snapshot. The newer webhook may only have
				// changed metadata/selection; it does not prove
				// this event's selected set was applied.
				continue
			}
			return err
		}
		if attempted {
			// Every fresh snapshot went stale. Do not acknowledge
			// the event; redelivery can reconcile later.
			return staleReconciliationError()
		}
	}
	return s.applyInstallationTx(
		ctx, ev, status, selection, false, nil, reconciliationExpectation{})
}

func (s *DBStore) applyInstallationTx(
	ctx context.Context, ev installationEvent, status, selection string,
	reconcile bool, reconciled []RepositoryRef,
	expectation reconciliationExpectation,
) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockInstallationTx(ctx, tx, ev.Installation.ID); err != nil {
			return err
		}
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
		if reconcile {
			if !expectation.matches(inst) {
				// A newer webhook changed the installation while
				// the API set was being fetched. Roll back; the
				// caller retries with a fresh snapshot instead
				// of overwriting newer state or dropping the
				// event.
				return errStaleReconciliation
			}
			if err := reconcileRepositorySet(ctx, tx, inst, reconciled); err != nil {
				return err
			}
			return promoteRepositories(ctx, tx, inst, reconciled)
		}
		if ev.Action == "created" && selection != "" {
			// The created payload lists the repositories the
			// installation can access. Treat it as the complete set
			// so a reinstall does not leave stale repositories from a
			// previous selection active.
			if err := reconcileRepositorySet(ctx, tx, inst, ev.Repositories); err != nil {
				return err
			}
			return promoteRepositories(ctx, tx, inst, ev.Repositories)
		}
		if len(ev.Repositories) > 0 {
			if err := upsertRepositories(ctx, tx, inst, ev.Repositories); err != nil {
				return err
			}
		}
		return promoteRepositories(ctx, tx, inst, ev.Repositories)
	})
}

// ApplyRepositories applies an `installation_repositories` event: added
// repositories are upserted (free-plan active limit respected), removed
// repositories are marked removed and inactive, and any capacity freed
// by removals promotes remaining selected repositories. Settings of
// existing repositories are preserved.
func (s *DBStore) ApplyRepositories(ctx context.Context, ev repositoriesEvent) error {
	status := "active"
	if ev.Installation.SuspendedAt != nil {
		status = "suspended"
	}
	selection := normalizeRepositorySelection(ev.RepositorySelection)
	if selection == "" {
		selection = normalizeRepositorySelection(ev.Installation.RepositorySelection)
	}
	if status == "suspended" {
		// Keep the stored selection unchanged while suspended so the
		// unsuspend event reconciles any all -> selected transition.
		ev.Installation.RepositorySelection = ""
	} else {
		ev.Installation.RepositorySelection = selection
	}

	// GitHub documents that repositories_removed is empty when
	// repository_selection changes from "all" to "selected". It does
	// not guarantee repositories_added is the complete selected set,
	// so fetch the complete accessible set from the API whenever the
	// stored selection is "all" or unknown (legacy installations).
	if selection == repositorySelectionSelected && status == "active" {
		attempted := false
		for attempt := 1; attempt <= maxSelectedReconciliationAttempts; attempt++ {
			previous, storedStatus, updatedAt, exists, err :=
				s.storedInstallationState(ctx, ev.Installation.ID)
			if err != nil {
				return err
			}
			if attempt == 1 &&
				(previous == repositorySelectionSelected ||
					(!exists && ev.Installation.Account.ID <= 0)) {
				break
			}
			if attempt > 1 {
				if !exists && ev.Installation.Account.ID <= 0 {
					return staleReconciliationError()
				}
				if exists && storedStatus != "active" {
					// A newer lifecycle event suspended,
					// uninstalled, or blocked the installation
					// while the snapshot was being fetched.
					// Applying this event would resurrect it;
					// dropping it could lose its delta. Fail
					// retryably instead.
					return staleReconciliationError()
				}
			}
			attempted = true
			expectation := reconciliationExpectation{
				selection: previous, status: storedStatus,
				updatedAt: updatedAt, exists: exists,
			}
			reconciled, err := s.fetchSelectedRepositories(
				ctx, ev.Installation.ID)
			if err != nil {
				return err
			}
			err = s.applyRepositoriesTx(
				ctx, ev, status, true, reconciled, expectation)
			if errors.Is(err, errStaleReconciliation) {
				// The concurrent change does not prove this
				// event's added/removed delta was applied.
				// Re-read current state and apply a fresh
				// complete selected set instead of dropping
				// the webhook.
				continue
			}
			return err
		}
		if attempted {
			return staleReconciliationError()
		}
	}
	return s.applyRepositoriesTx(
		ctx, ev, status, false, nil, reconciliationExpectation{})
}

func (s *DBStore) applyRepositoriesTx(
	ctx context.Context, ev repositoriesEvent, status string,
	reconcile bool, reconciled []RepositoryRef,
	expectation reconciliationExpectation,
) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockInstallationTx(ctx, tx, ev.Installation.ID); err != nil {
			return err
		}
		inst, err := upsertInstallation(ctx, tx, ev.Installation, status)
		if err != nil {
			if errors.Is(err, errUnknownInstallation) {
				// Repository events for an installation we never saw
				// created cannot be tracked without account identity.
				return nil
			}
			return err
		}
		if reconcile {
			if !expectation.matches(inst) {
				// A newer webhook changed the installation while
				// the API set was being fetched. Roll back; the
				// caller retries with a fresh snapshot instead
				// of overwriting newer state or dropping the
				// event.
				return errStaleReconciliation
			}
			if err := reconcileRepositorySet(ctx, tx, inst, reconciled); err != nil {
				return err
			}
			// The complete API set is authoritative. Do not apply
			// the webhook delta afterwards: an added repository
			// outside the set would be restored, and a removed
			// repository inside the set would be deactivated.
			return promoteRepositories(ctx, tx, inst, reconciled)
		}
		if len(ev.Added) > 0 {
			if err := upsertRepositories(ctx, tx, inst, ev.Added); err != nil {
				return err
			}
		}
		if err := markRepositoriesRemoved(ctx, tx, inst.id, ev.Removed); err != nil {
			return err
		}
		// Selection changes can free capacity (for example, switching
		// from all repositories to one selected repository). Repositories
		// named as added in this event get first claim on freed slots;
		// other remaining repositories follow in stable order.
		return promoteRepositories(ctx, tx, inst, ev.Added)
	})
}

func repositoryInSet(repos []RepositoryRef, githubRepoID int64) bool {
	for _, repo := range repos {
		if repo.ID == githubRepoID {
			return true
		}
	}
	return false
}

// EnqueueJob resolves the installation/repository rows for a PR or
// comment event and enqueues the IDs-only job with delivery-ID dedupe,
// so duplicate deliveries never double-enqueue (and therefore never
// double-count usage). Work for suspended/uninstalled installations
// and disabled/removed repositories is ignored with a
// machine-readable reason. A PR or command on a free-plan repository
// beyond the active limit enqueues a limit_comment job instead, so
// the bot explains the limit once per PR rather than staying silent.
func (s *DBStore) EnqueueJob(ctx context.Context, req jobRequest) (enqueueResult, error) {
	selection := normalizeRepositorySelection(req.Installation.RepositorySelection)
	req.Installation.RepositorySelection = selection
	if selection == repositorySelectionSelected &&
		req.Installation.SuspendedAt == nil {
		// Heal legacy/stale installations on their next PR or comment:
		// if GitHub says the installation is now "selected" but the
		// stored selection is "all" or unknown, the tracked active
		// repositories may be stale all-repositories leftovers.
		attempted := false
		for attempt := 1; attempt <= maxSelectedReconciliationAttempts; attempt++ {
			previous, storedStatus, updatedAt, exists, err :=
				s.storedInstallationState(ctx, req.Installation.ID)
			if err != nil {
				return enqueueResult{}, err
			}
			if attempt == 1 {
				if !exists || previous == repositorySelectionSelected {
					break
				}
				if storedStatus != "active" {
					// Do not record the transition until the
					// installation is active again and
					// reconciliation can run.
					req.Installation.RepositorySelection = ""
					break
				}
			} else {
				// A stale snapshot only proves the installation
				// changed; it does not prove this PR/comment
				// repository is selected or that the selected
				// set was applied. Ignore the work only when
				// current state proves the installation is
				// truly gone or inactive.
				if !exists {
					return enqueueResult{
						Ignored: true, Reason: "unknown_installation",
					}, nil
				}
				if storedStatus != "active" {
					req.Installation.RepositorySelection = ""
					return enqueueResult{
						Ignored: true, Reason: "installation_not_active",
					}, nil
				}
			}
			attempted = true
			expectation := reconciliationExpectation{
				selection: previous, status: storedStatus,
				updatedAt: updatedAt, exists: exists,
			}
			reconciled, err := s.fetchSelectedRepositories(
				ctx, req.Installation.ID)
			if err != nil {
				return enqueueResult{}, err
			}
			var appliedState reconciliationExpectation
			err = s.inTx(ctx, func(tx pgx.Tx) error {
				if err := lockInstallationTx(
					ctx, tx, req.Installation.ID); err != nil {
					return err
				}
				inst, err := upsertInstallation(ctx, tx, req.Installation, "active")
				if err != nil {
					return err
				}
				if !expectation.matches(inst) {
					// A newer webhook changed the installation
					// while the API set was being fetched. Roll
					// back and retry with a fresh snapshot;
					// never apply the stale set and never
					// silently drop this work.
					return errStaleReconciliation
				}
				// Capture the installation state this snapshot is
				// applied against, after recording the selected
				// transition. If the repository is missing from
				// the set, this state is revalidated before the
				// work is ignored as removed: a concurrent
				// webhook may select the repository again after
				// this transaction commits, and the early return
				// must not skip the recheck the enqueue
				// transaction would have done.
				state, err := currentInstallationStateTx(
					ctx, tx, req.Installation.ID)
				if err != nil {
					return err
				}
				appliedState = state
				if err := reconcileRepositorySet(ctx, tx, inst, reconciled); err != nil {
					return err
				}
				return promoteRepositories(ctx, tx, inst, reconciled)
			})
			if errors.Is(err, errStaleReconciliation) {
				continue
			}
			if err != nil {
				return enqueueResult{}, err
			}
			if !repositoryInSet(reconciled, req.Repository.ID) {
				proven, err := s.repositoryRemovalStillProven(
					ctx, req.Installation.ID, req.Repository.ID,
					appliedState)
				if err != nil {
					return enqueueResult{}, err
				}
				if !proven {
					// The installation changed after the
					// snapshot was applied, so the missing
					// repository may have been selected
					// again. Retry with a fresh snapshot
					// instead of acknowledging freshly
					// selected work as ignored. Exhausting
					// the attempt budget returns a retryable
					// error below, never a silent drop.
					continue
				}
				// The fresh complete set, revalidated against
				// current state, proves this repository is no
				// longer selected. Ignore without letting the
				// enqueue transaction resurrect it.
				return enqueueResult{
					Ignored: true, Reason: "repository_removed",
				}, nil
			}
			attempted = false
			break
		}
		if attempted {
			// Reconciliation could not complete, so the work is
			// not proven inactive. Fail retryably instead of
			// acknowledging and losing the PR/comment event.
			return enqueueResult{}, staleReconciliationError()
		}
	}
	if req.Installation.SuspendedAt != nil {
		req.Installation.RepositorySelection = ""
	}

	var inst installationRow
	var repoID string
	var ignored string
	jobType := req.Type
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockInstallationTx(ctx, tx, req.Installation.ID); err != nil {
			return err
		}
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
		// Account-required gate (owner decision, 2026-12-26): an
		// installation not linked to any website account gets no
		// review, command, or fix work and consumes no quota. PR and
		// command events become a one-per-PR signup notice instead;
		// merge-watcher events are ignored silently. Any linked
		// account counts, so an organization installation is linked
		// once any member signs in.
		var accountLinked bool
		err = tx.QueryRow(ctx, `
			select exists (select 1 from public.user_installations
			               where installation_id = $1)`, inst.id).Scan(&accountLinked)
		if err != nil {
			return fmt.Errorf("check account link for job: %w", err)
		}
		switch {
		case removed:
			ignored = "repository_removed"
		case !isEnabled:
			ignored = "repository_disabled"
		case !accountLinked && jobType == jobs.TypeAutonomyMerge:
			ignored = "account_required"
		case !accountLinked:
			jobType = jobs.TypeSignupNotice
		case !isActive && inst.effectivePlan() != "paid" &&
			jobType != jobs.TypeAutonomyMerge:
			// Beyond the free plan's active repositories: explain
			// the limit on the PR (once) instead of reviewing.
			// Merge-watcher jobs never become limit comments: an
			// inactive repository simply cannot auto-merge.
			jobType = jobs.TypeLimitComment
		case !isActive:
			// Paid (or trial-active) installations never reach this branch for an
			// enabled, non-removed repository: upsertRepositories
			// above promotes it (unlimited capacity). This is a
			// defensive fallback only.
			ignored = "repository_inactive"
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
	dedupeKey := "github-delivery:" + req.DeliveryID + ":" + jobType
	job, created, err := s.queue.Enqueue(ctx, jobs.EnqueueParams{
		Type:           jobType,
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
	selection := normalizeRepositorySelection(ref.RepositorySelection)
	if ref.Account.ID <= 0 {
		var row installationRow
		err := tx.QueryRow(ctx, `
			select id, plan, trial_ends_at, grant_ends_at, status,
			       coalesce(repository_selection, ''), updated_at
			from public.installations
			where github_installation_id = $1 for update`, ref.ID).
			Scan(&row.id, &row.plan, &row.trialEndsAt, &row.grantEndsAt,
				&row.status,
				&row.repositorySelection, &row.previousUpdatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return installationRow{}, errUnknownInstallation
		}
		if err != nil {
			return installationRow{}, fmt.Errorf("load installation: %w", err)
		}
		row.previousRepositorySelection = row.repositorySelection
		row.previousStatus = row.status
		row.existed = true
		if selection != "" && selection != row.repositorySelection {
			if _, err := tx.Exec(ctx, `
				update public.installations
				set repository_selection = $2
				where id = $1`, row.id, selection); err != nil {
				return installationRow{}, fmt.Errorf("update repository selection: %w", err)
			}
			row.repositorySelection = selection
		}
		return row, nil
	}
	accountType, err := normalizeAccountType(ref.Account.Type)
	if err != nil {
		return installationRow{}, err
	}
	var previousSelection, previousStatus string
	var previousUpdatedAt time.Time
	existed := true
	err = tx.QueryRow(ctx, `
		select coalesce(repository_selection, ''), status, updated_at
		from public.installations
		where github_installation_id = $1 for update`, ref.ID).
		Scan(&previousSelection, &previousStatus, &previousUpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		existed = false
	} else if err != nil {
		return installationRow{}, fmt.Errorf("load repository selection: %w", err)
	}
	var row installationRow
	err = tx.QueryRow(ctx, `
		insert into public.installations
			(github_installation_id, account_github_id, account_login,
			 account_type, status, uninstalled_at, repository_selection)
		values ($1, $2, $3, $4, $5,
			case when $5 = 'uninstalled' then now() else null end,
			nullif($6, ''))
		on conflict (github_installation_id) do update set
			account_github_id = excluded.account_github_id,
			account_login = excluded.account_login,
			account_type = excluded.account_type,
			repository_selection = coalesce(
				excluded.repository_selection,
				public.installations.repository_selection),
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
		returning id, plan, trial_ends_at, grant_ends_at, status, coalesce(repository_selection, '')`,
		ref.ID, ref.Account.ID, ref.Account.Login, accountType, status, selection).
		Scan(&row.id, &row.plan, &row.trialEndsAt, &row.grantEndsAt,
			&row.status, &row.repositorySelection)
	if err != nil {
		return installationRow{}, fmt.Errorf("upsert installation: %w", err)
	}
	row.previousRepositorySelection = previousSelection
	row.previousStatus = previousStatus
	row.previousUpdatedAt = previousUpdatedAt
	row.existed = existed
	// Link a personal installation to its owner when that user has
	// already signed in. Without this, the fresh-account flow
	// (sign in, then install) leaves the dashboard showing
	// "Install Niuna on GitHub" until the next login, because the
	// user_installations mapping was only written at login. The
	// dashboard list also reconciles, so either ordering heals.
	// Organization installations are not linked here: membership
	// is proven at login with the user's own token.
	if accountType == "user" && status != "uninstalled" {
		if _, err := tx.Exec(ctx, `
			insert into public.user_installations
			  (user_id, installation_id, github_installation_id,
			   account_login, account_type, role)
			select u.id, $1, $2, $3, 'user', 'owner'
			from public.users u
			where u.github_user_id = $4
			on conflict (user_id, installation_id) do update set
			  github_installation_id = excluded.github_installation_id,
			  account_login = excluded.account_login,
			  account_type = excluded.account_type,
			  role = 'owner'`,
			row.id, ref.ID, ref.Account.Login, ref.Account.ID); err != nil {
			return installationRow{}, fmt.Errorf("link installation owner mapping: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			update public.installations
			set owner_user_id = (
			  select id from public.users where github_user_id = $2)
			where id = $1 and owner_user_id is null`,
			row.id, ref.Account.ID); err != nil {
			return installationRow{}, fmt.Errorf("link installation owner: %w", err)
		}
	}
	// Lock the row for repository activation decisions in this tx.
	if _, err := tx.Exec(ctx,
		`select id from public.installations where id = $1 for update`, row.id); err != nil {
		return installationRow{}, fmt.Errorf("lock installation: %w", err)
	}
	return row, nil
}

// storedInstallationState reads the persisted repository selection,
// status, and updated_at without locking. It decides whether an event
// must reconcile the selected repository set through the GitHub API
// before the tracking transaction starts, and provides the stale
// snapshot expectation rechecked under the advisory lock.
func (s *DBStore) storedInstallationState(
	ctx context.Context, githubInstallationID int64,
) (selection, status string, updatedAt time.Time, exists bool, err error) {
	err = s.pool.QueryRow(ctx, `
		select coalesce(repository_selection, ''), status, updated_at
		from public.installations
		where github_installation_id = $1`, githubInstallationID).
		Scan(&selection, &status, &updatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", time.Time{}, false, nil
	}
	if err != nil {
		return "", "", time.Time{}, false,
			fmt.Errorf("load installation state: %w", err)
	}
	return selection, status, updatedAt, true, nil
}

// currentInstallationStateTx reads the installation state inside an
// existing tracking transaction, in the same shape as a
// reconciliation expectation.
func currentInstallationStateTx(
	ctx context.Context, tx pgx.Tx, githubInstallationID int64,
) (reconciliationExpectation, error) {
	var state reconciliationExpectation
	err := tx.QueryRow(ctx, `
		select coalesce(repository_selection, ''), status, updated_at
		from public.installations
		where github_installation_id = $1`, githubInstallationID).
		Scan(&state.selection, &state.status, &state.updatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return reconciliationExpectation{}, nil
	}
	if err != nil {
		return reconciliationExpectation{},
			fmt.Errorf("load installation state: %w", err)
	}
	state.exists = true
	return state, nil
}

// repositoryRemovalStillProven revalidates, under the per-installation
// advisory lock, that the state a reconciled snapshot was applied
// against is still current before PR/comment work is ignored as
// repository_removed. A concurrent webhook that changed the selection
// again (installation selection/status/updated_at or existence), or
// that selected the repository again without touching the installation
// row (repository row no longer removed), makes the snapshot proof
// stale: the caller retries with a fresh snapshot instead of dropping
// freshly selected work.
func (s *DBStore) repositoryRemovalStillProven(
	ctx context.Context, githubInstallationID, githubRepoID int64,
	applied reconciliationExpectation,
) (bool, error) {
	proven := false
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockInstallationTx(ctx, tx, githubInstallationID); err != nil {
			return err
		}
		current, err := currentInstallationStateTx(
			ctx, tx, githubInstallationID)
		if err != nil {
			return err
		}
		if current.exists != applied.exists ||
			current.selection != applied.selection ||
			current.status != applied.status ||
			!current.updatedAt.Equal(applied.updatedAt) {
			return nil
		}
		var removed bool
		err = tx.QueryRow(ctx, `
			select r.removed_at is not null
			from public.repositories r
			join public.installations i on i.id = r.installation_id
			where i.github_installation_id = $1
			  and r.github_repo_id = $2`,
			githubInstallationID, githubRepoID).Scan(&removed)
		if errors.Is(err, pgx.ErrNoRows) {
			// Never tracked and absent from the complete
			// selected set: removal is still proven.
			proven = true
			return nil
		}
		if err != nil {
			return fmt.Errorf("load repository for removal recheck: %w", err)
		}
		proven = removed
		return nil
	})
	if err != nil {
		return false, err
	}
	return proven, nil
}

// fetchSelectedRepositories returns the complete selected set from the
// GitHub API. The webhook delta alone is not authoritative for an
// all -> selected transition.
func (s *DBStore) fetchSelectedRepositories(
	ctx context.Context, githubInstallationID int64,
) ([]RepositoryRef, error) {
	if s.reconciler == nil {
		return nil, fmt.Errorf(
			"reconcile repository selection: GitHub API client is not configured")
	}
	result, err := s.reconciler.ListInstallationRepositories(ctx, githubInstallationID)
	if err != nil {
		return nil, fmt.Errorf("reconcile repository selection: %w", err)
	}
	if result.Selection != repositorySelectionSelected {
		return nil, fmt.Errorf(
			"reconcile repository selection: GitHub reports selection %q, want %q",
			result.Selection, repositorySelectionSelected)
	}
	return result.Repositories, nil
}

// reconcileRepositorySet makes the tracked repositories match a
// complete accessible set: repositories outside the set are marked
// removed/inactive, repositories inside it are upserted with dashboard
// settings preserved, and previously active selected repositories keep
// first claim on free-plan slots.
func reconcileRepositorySet(
	ctx context.Context, tx pgx.Tx, inst installationRow, repos []RepositoryRef,
) error {
	rows, err := tx.Query(ctx, `
		select github_repo_id from public.repositories
		where installation_id = $1 and is_active and removed_at is null`, inst.id)
	if err != nil {
		return fmt.Errorf("load active repositories: %w", err)
	}
	active := make(map[int64]struct{})
	for rows.Next() {
		var repoID int64
		if err := rows.Scan(&repoID); err != nil {
			rows.Close()
			return fmt.Errorf("load active repositories: %w", err)
		}
		active[repoID] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("load active repositories: %w", err)
	}
	rows.Close()

	ordered := append([]RepositoryRef(nil), repos...)
	sort.SliceStable(ordered, func(i, j int) bool {
		_, iActive := active[ordered[i].ID]
		_, jActive := active[ordered[j].ID]
		return iActive && !jActive
	})

	if _, err := tx.Exec(ctx, `
		update public.repositories
		set is_active = false, removed_at = coalesce(removed_at, now())
		where installation_id = $1`, inst.id); err != nil {
		return fmt.Errorf("mark repositories outside selected set removed: %w", err)
	}
	return upsertRepositories(ctx, tx, inst, ordered)
}

func markRepositoriesRemoved(
	ctx context.Context, tx pgx.Tx, installationID string, repos []RepositoryRef,
) error {
	for _, repo := range repos {
		if _, err := tx.Exec(ctx, `
			update public.repositories
			set is_active = false, removed_at = coalesce(removed_at, now())
			where installation_id = $1 and github_repo_id = $2`,
			installationID, repo.ID); err != nil {
			return fmt.Errorf("mark repository removed: %w", err)
		}
	}
	return nil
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
// Repositories named by the current event become active while capacity
// allows: unlimited on paid (including an active star trial), at most 2 on free (REQUIREMENT.md section
// 2 DEFAULT: the first repositories to receive work are the active
// ones; the dashboard can change selection later). This includes an
// existing inactive repository that is selected again or receives PR
// or comment work after capacity has freed up. Dashboard settings are
// preserved, disabled repositories do not consume an active slot, and
// full_name/private follow renames. Callers hold the installation row
// lock (upsertInstallation), so concurrent activations cannot race
// past the free-plan trigger.
func upsertRepositories(ctx context.Context, tx pgx.Tx, inst installationRow, repos []RepositoryRef) error {
	activeCount, err := countActiveRepositories(ctx, tx, inst.id)
	if err != nil {
		return err
	}
	for _, repo := range repos {
		if repo.ID <= 0 || repo.FullName == "" {
			continue
		}
		var existingActive bool
		var existingEnabled bool
		var existingRemoved bool
		err := tx.QueryRow(ctx, `
			select is_active, is_enabled, removed_at is not null
			from public.repositories
			where installation_id = $1 and github_repo_id = $2`,
			inst.id, repo.ID).Scan(&existingActive, &existingEnabled, &existingRemoved)
		switch {
		case err == nil:
			active := existingActive && !existingRemoved
			if !active && existingEnabled && canActivate(inst, activeCount) {
				// Selected again, re-added after removal, or receiving
				// work while a slot is available.
				active = true
			}
			if _, err := tx.Exec(ctx, `
				update public.repositories
				set full_name = $3, is_private = $4, is_active = $5,
				    removed_at = null
				where installation_id = $1 and github_repo_id = $2`,
				inst.id, repo.ID, repo.FullName, repo.Private, active); err != nil {
				return fmt.Errorf("update repository: %w", err)
			}
			if active && (!existingActive || existingRemoved) {
				activeCount++
			}
		case errors.Is(err, pgx.ErrNoRows):
			active := canActivate(inst, activeCount)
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

const freeActiveRepositoryLimit = 2

func canActivate(inst installationRow, activeCount int) bool {
	return inst.status == "active" &&
		(inst.effectivePlan() == "paid" || activeCount < freeActiveRepositoryLimit)
}

func countActiveRepositories(ctx context.Context, tx pgx.Tx, installationID string) (int, error) {
	var activeCount int
	if err := tx.QueryRow(ctx, `
		select count(*) from public.repositories
		where installation_id = $1 and is_active and removed_at is null`,
		installationID).Scan(&activeCount); err != nil {
		return 0, fmt.Errorf("count active repositories: %w", err)
	}
	return activeCount, nil
}

// promoteRepositories fills any available active slots from remaining
// selected repositories. Repositories named by the current event (for
// example repositories_added in a selection change) are considered
// first, in event order; the rest follow a stable created_at,
// full_name, github_repo_id order. Removed and dashboard-disabled
// repositories never consume a slot. The caller holds the installation
// row lock, and the database trigger remains the final free-plan guard.
func promoteRepositories(ctx context.Context, tx pgx.Tx, inst installationRow, preferred []RepositoryRef) error {
	if inst.status != "active" {
		return nil
	}
	activeCount, err := countActiveRepositories(ctx, tx, inst.id)
	if err != nil {
		return err
	}
	unlimited := inst.effectivePlan() == "paid"
	slots := freeActiveRepositoryLimit - activeCount
	if !unlimited && slots <= 0 {
		return nil
	}

	for _, repo := range preferred {
		if repo.ID <= 0 || (!unlimited && slots <= 0) {
			continue
		}
		tag, err := tx.Exec(ctx, `
			update public.repositories
			set is_active = true
			where installation_id = $1 and github_repo_id = $2
			  and not is_active and is_enabled and removed_at is null`,
			inst.id, repo.ID)
		if err != nil {
			return fmt.Errorf("promote preferred repository: %w", err)
		}
		if tag.RowsAffected() > 0 && !unlimited {
			slots--
		}
	}

	if unlimited {
		if _, err := tx.Exec(ctx, `
			update public.repositories
			set is_active = true
			where installation_id = $1
			  and not is_active and is_enabled and removed_at is null`,
			inst.id); err != nil {
			return fmt.Errorf("promote repositories: %w", err)
		}
		return nil
	}
	if slots <= 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		update public.repositories
		set is_active = true
		where id in (
			select id from public.repositories
			where installation_id = $1
			  and not is_active and is_enabled and removed_at is null
			order by created_at, full_name, github_repo_id
			limit $2
		)`, inst.id, slots); err != nil {
		return fmt.Errorf("promote repositories: %w", err)
	}
	return nil
}
