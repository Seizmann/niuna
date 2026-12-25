package billing

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/db"
)

// Integration tests against real PostgreSQL with all migrations
// applied (including 20261225000008 billing_events), gated by
// TEST_DATABASE_URL like the other store integration tests.
func TestApplyEventIntegration(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping integration test")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url, 4)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()
	store := NewDBStore(pool.Pool)

	unique := time.Now().UnixNano() % 1_000_000_000
	ghID := 920_000_000 + unique
	var instID string
	if err := pool.QueryRow(ctx, `
		insert into public.installations
		  (github_installation_id, account_github_id, account_login,
		   account_type, plan, cycle_started_at)
		values ($1, $2, $3, 'user', 'paid', now() - interval '10 days')
		returning id`, ghID, ghID, fmt.Sprintf("bill-test-%d", unique)).Scan(&instID); err != nil {
		t.Fatalf("seed installation: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `delete from public.installations where id = $1`, instID)
		_, _ = pool.Exec(ctx, `delete from public.billing_events
			where provider_event_id like $1`, fmt.Sprintf("evt-bill-%d%%", unique))
	})
	plan := func() string {
		var p string
		if err := pool.QueryRow(ctx,
			`select plan from public.installations where id = $1`, instID).Scan(&p); err != nil {
			t.Fatalf("read plan: %v", err)
		}
		return p
	}

	// Manually-paid installation (owner/beta): a revoke for a
	// subscription we never recorded must not downgrade it.
	res, err := store.ApplyEvent(ctx, SubscriptionEvent{
		EventID: fmt.Sprintf("evt-bill-%d-foreign-revoke", unique),
		Type:    "subscription.revoked", SubscriptionID: "sub_foreign",
		Status: "canceled", GitHubInstallationID: ghID,
	})
	if err != nil || res != ResultApplied {
		t.Fatalf("foreign revoke res=%q err=%v", res, err)
	}
	if plan() != "paid" {
		t.Fatal("manual paid plan was downgraded by foreign subscription")
	}

	// Real subscription activation, then idempotent redelivery.
	start := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	active := SubscriptionEvent{
		EventID: fmt.Sprintf("evt-bill-%d-active", unique),
		Type:    "subscription.active", SubscriptionID: fmt.Sprintf("sub_%d", unique),
		CustomerID: "cus_1", Status: "active",
		CurrentPeriodStart: &start, GitHubInstallationID: ghID,
	}
	if res, err = store.ApplyEvent(ctx, active); err != nil || res != ResultApplied {
		t.Fatalf("activate res=%q err=%v", res, err)
	}
	if res, err = store.ApplyEvent(ctx, active); err != nil || res != ResultDuplicate {
		t.Fatalf("redelivery res=%q err=%v", res, err)
	}

	// Cancel scheduled: still paid. Revoked: free.
	cancel := active
	cancel.EventID = fmt.Sprintf("evt-bill-%d-cancel", unique)
	cancel.Type, cancel.Status, cancel.CancelAtPeriodEnd = "subscription.canceled", "canceled", true
	if _, err = store.ApplyEvent(ctx, cancel); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if plan() != "paid" {
		t.Fatal("cancel-at-period-end downgraded early")
	}
	revoke := cancel
	revoke.EventID = fmt.Sprintf("evt-bill-%d-revoke", unique)
	revoke.Type = "subscription.revoked"
	if _, err = store.ApplyEvent(ctx, revoke); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if plan() != "free" {
		t.Fatal("revoked subscription did not downgrade to free")
	}

	// Unknown installation: recorded, ignored, no error.
	res, err = store.ApplyEvent(ctx, SubscriptionEvent{
		EventID: fmt.Sprintf("evt-bill-%d-unknown", unique),
		Type:    "subscription.active", SubscriptionID: "sub_x", Status: "active",
		GitHubInstallationID: ghID + 500_000_000,
	})
	if err != nil || res != ResultUnknown {
		t.Fatalf("unknown res=%q err=%v", res, err)
	}
}
