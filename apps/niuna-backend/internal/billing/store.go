package billing

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DBStore applies Polar events to Postgres.
type DBStore struct{ pool *pgxpool.Pool }

// NewDBStore wraps the shared pool.
func NewDBStore(pool *pgxpool.Pool) *DBStore { return &DBStore{pool: pool} }

// planEffect is what an event does to installations.plan.
type planEffect int

const (
	effectNone planEffect = iota
	effectPaid
	effectFree
)

// effectFor maps a Polar event to a plan change. Cancellation keeps
// Pro until the paid period ends (REQUIREMENT.md DEFAULT): Polar
// sends subscription.canceled when cancellation is scheduled and
// subscription.revoked when access actually ends, so only revoked
// (or an expired/canceled status with no period left) downgrades.
// past_due keeps Pro while Polar retries payment.
func effectFor(ev SubscriptionEvent) (planEffect, string) {
	switch ev.Type {
	case "subscription.created", "subscription.active",
		"subscription.uncanceled", "subscription.updated":
		switch ev.Status {
		case "active", "trialing":
			return effectPaid, "active"
		case "past_due":
			return effectPaid, "past_due"
		case "canceled":
			if ev.CancelAtPeriodEnd {
				return effectNone, "cancelled"
			}
			return effectFree, "cancelled"
		case "incomplete", "incomplete_expired", "unpaid":
			return effectNone, "past_due"
		default:
			return effectNone, "active"
		}
	case "subscription.canceled":
		// Cancellation scheduled; Pro runs to period end.
		return effectNone, "cancelled"
	case "subscription.revoked":
		return effectFree, "expired"
	default: // order.* — ledger only, subscription events own plan
		return effectNone, ""
	}
}

// ApplyEvent records the event idempotently and syncs plan state.
//
// Manual-plan protection: a downgrade only applies when a
// subscriptions row for this exact Polar subscription already
// exists for the installation. An owner/beta installation set to
// paid by hand has no such row, so foreign or stale cancel events
// can never downgrade it. Unknown installations are recorded in
// the ledger with no installation link and otherwise ignored.
func (s *DBStore) ApplyEvent(ctx context.Context, ev SubscriptionEvent) (ApplyResult, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("begin billing tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	installationID, err := findInstallation(ctx, tx, ev)
	if err != nil && !errors.Is(err, errNoInstallation) {
		return "", err
	}
	known := err == nil

	var ledgerInstallation any
	if known {
		ledgerInstallation = installationID
	}
	tag, err := tx.Exec(ctx, `
		insert into public.billing_events
			(provider, provider_event_id, event_type, installation_id)
		values ('polar', $1, $2, $3)
		on conflict (provider, provider_event_id) do nothing`,
		ev.EventID, ev.Type, ledgerInstallation)
	if err != nil {
		return "", fmt.Errorf("record billing event: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ResultDuplicate, tx.Commit(ctx)
	}
	if !known {
		return ResultUnknown, tx.Commit(ctx)
	}

	effect, subStatus := effectFor(ev)
	if ev.SubscriptionID != "" && subStatus != "" {
		// Lock the installation row so plan flips serialize with
		// limit enforcement (step 7a).
		var currentPlan string
		err = tx.QueryRow(ctx, `
			select plan from public.installations where id = $1 for update`,
			installationID).Scan(&currentPlan)
		if err != nil {
			return "", fmt.Errorf("lock installation: %w", err)
		}

		var existingID string
		var existingUpdatedAt *time.Time
		err = tx.QueryRow(ctx, `
			select id, provider_updated_at from public.subscriptions
			where provider = 'polar' and provider_subscription_id = $1`,
			ev.SubscriptionID).Scan(&existingID, &existingUpdatedAt)
		subKnown := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", fmt.Errorf("load subscription: %w", err)
		}

		if subKnown && ev.ModifiedAt != nil && existingUpdatedAt != nil &&
			ev.ModifiedAt.Before(*existingUpdatedAt) {
			// Out-of-order delivery: a newer subscription state is
			// already applied; never restore stale plan state.
			return ResultIgnored, tx.Commit(ctx)
		}
		if effect == effectFree && !subKnown {
			// Never downgrade without our own subscription row:
			// protects manually-granted paid plans.
			effect = effectNone
		}

		if subKnown || effect == effectPaid {
			plan := "paid"
			if effect == effectFree {
				plan = "free"
			}
			_, err = tx.Exec(ctx, `
				insert into public.subscriptions
					(installation_id, provider, provider_customer_id,
					 provider_subscription_id, plan, status,
					 current_period_start, current_period_end,
					 cancel_at_period_end, cancelled_at, provider_updated_at)
				values ($1, 'polar', nullif($2, ''), $3, $4, $5, $6, $7, $8,
				        case when $5 = 'cancelled' then now() end, $9)
				on conflict (provider, provider_subscription_id)
					where provider_subscription_id is not null
				do update set
					provider_customer_id = coalesce(
						excluded.provider_customer_id,
						public.subscriptions.provider_customer_id),
					plan = excluded.plan,
					status = excluded.status,
					current_period_start = coalesce(
						excluded.current_period_start,
						public.subscriptions.current_period_start),
					current_period_end = coalesce(
						excluded.current_period_end,
						public.subscriptions.current_period_end),
					cancel_at_period_end = excluded.cancel_at_period_end,
					cancelled_at = coalesce(
						excluded.cancelled_at,
						public.subscriptions.cancelled_at),
					provider_updated_at = coalesce(
						excluded.provider_updated_at,
						public.subscriptions.provider_updated_at)`,
				installationID, ev.CustomerID, ev.SubscriptionID, plan,
				subStatus, ev.CurrentPeriodStart, ev.CurrentPeriodEnd,
				ev.CancelAtPeriodEnd, ev.ModifiedAt)
			if err != nil {
				return "", fmt.Errorf("upsert subscription: %w", err)
			}
		}

		// err may still hold ErrNoRows from the subscription lookup
		// above (unknown subscription); only the plan update below
		// may fail this block.
		err = nil
		switch effect {
		case effectPaid:
			// Anchor the usage cycle on the billing period start.
			_, err = tx.Exec(ctx, `
				update public.installations
				set plan = 'paid',
				    cycle_started_at = coalesce($2, cycle_started_at)
				where id = $1`, installationID, ev.CurrentPeriodStart)
		case effectFree:
			_, err = tx.Exec(ctx, `
				update public.installations
				set plan = 'free', cycle_started_at = now()
				where id = $1`, installationID)
		}
		if err != nil {
			return "", fmt.Errorf("update installation plan: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("commit billing tx: %w", err)
	}
	return ResultApplied, nil
}

func findInstallation(ctx context.Context, tx pgx.Tx, ev SubscriptionEvent) (string, error) {
	var id string
	var err error
	if ev.GitHubInstallationID > 0 {
		err = tx.QueryRow(ctx, `
			select id from public.installations
			where github_installation_id = $1`,
			ev.GitHubInstallationID).Scan(&id)
	} else if isUUID(ev.InstallationID) {
		err = tx.QueryRow(ctx, `
			select id from public.installations where id = $1`,
			ev.InstallationID).Scan(&id)
	} else {
		return "", errNoInstallation
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errNoInstallation
	}
	if err != nil {
		return "", fmt.Errorf("find installation: %w", err)
	}
	return id, nil
}

func isUUID(v string) bool {
	if len(v) != 36 {
		return false
	}
	for i, c := range v {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
				return false
			}
		}
	}
	return true
}
