package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/db"
)

// Integration tests against real PostgreSQL with the step 2 migrations
// applied. Gated by TEST_DATABASE_URL; the "Integration tests against
// real PostgreSQL" CI job sets it after applying migrations.
//
// The pool is built via db.Connect — the exact production configuration,
// including pgx's simple query protocol for Supabase's transaction-mode
// pooler. Testing through a default pgxpool would use the extended
// protocol and miss pooler-only failures such as []byte arguments being
// sent as bytea literals to jsonb columns.
func testQueue(t *testing.T) (*Queue, *db.Pool) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping integration test")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url, 4)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(pool.Close)
	if mode := pool.Config().ConnConfig.DefaultQueryExecMode; mode != pgx.QueryExecModeSimpleProtocol {
		t.Fatalf("expected simple query protocol (production pooler config), got %v", mode)
	}
	return NewQueue(pool.Pool), pool
}

func uniqueKey(t *testing.T, label string) *string {
	t.Helper()
	key := fmt.Sprintf("integration-%s-%d", label, time.Now().UnixNano())
	return &key
}

func cleanupJobs(t *testing.T, pool *db.Pool, dedupeKey *string) {
	t.Helper()
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(),
			`delete from public.jobs where dedupe_key = $1`, *dedupeKey)
	})
}

func TestIntegrationEnqueueClaimComplete(t *testing.T) {
	queue, pool := testQueue(t)
	ctx := context.Background()
	key := uniqueKey(t, "complete")
	cleanupJobs(t, pool, key)

	job, created, err := queue.Enqueue(ctx, EnqueueParams{
		Type:      TypeCommand,
		Payload:   json.RawMessage(`{"pr_number": 42}`),
		DedupeKey: key,
	})
	if err != nil || !created {
		t.Fatalf("enqueue: created=%v err=%v", created, err)
	}
	// The jsonb payload must round-trip through the simple protocol.
	var roundTrip struct {
		PRNumber int `json:"pr_number"`
	}
	if err := json.Unmarshal(job.Payload, &roundTrip); err != nil || roundTrip.PRNumber != 42 {
		t.Fatalf("payload round-trip: payload=%s err=%v", job.Payload, err)
	}

	// Duplicate enqueue with the same dedupe key returns the same job.
	dup, created, err := queue.Enqueue(ctx, EnqueueParams{
		Type:      TypeCommand,
		Payload:   json.RawMessage(`{"pr_number": 42}`),
		DedupeKey: key,
	})
	if err != nil || created || dup.ID != job.ID {
		t.Fatalf("dedupe enqueue: created=%v dup=%v err=%v", created, dup.ID, err)
	}

	claimed, ok, err := queue.Claim(ctx, "integration-worker", []string{TypeCommand, TypeAutoReview})
	if err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	if claimed.ID != job.ID || claimed.Status != "running" || claimed.Attempts != 1 {
		t.Fatalf("unexpected claimed job: %+v", claimed)
	}

	if err := queue.Complete(ctx, claimed.ID, "integration-worker"); err != nil {
		t.Fatalf("complete: %v", err)
	}
	var status string
	if err := pool.QueryRow(ctx,
		`select status from public.jobs where id = $1`, job.ID).Scan(&status); err != nil {
		t.Fatalf("read status: %v", err)
	}
	if status != "completed" {
		t.Fatalf("expected completed, got %q", status)
	}
}

func TestIntegrationFailRetriesThenDead(t *testing.T) {
	queue, pool := testQueue(t)
	ctx := context.Background()
	key := uniqueKey(t, "fail")
	cleanupJobs(t, pool, key)

	job, _, err := queue.Enqueue(ctx, EnqueueParams{
		Type:        TypeAutoReview,
		DedupeKey:   key,
		MaxAttempts: 2,
	})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	claimed, ok, err := queue.Claim(ctx, "integration-worker", []string{TypeCommand, TypeAutoReview})
	if err != nil || !ok || claimed.ID != job.ID {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	if err := queue.Fail(ctx, claimed, "integration-worker",
		errors.New("temporary failure")); err != nil {
		t.Fatalf("fail: %v", err)
	}
	var status string
	var runAfter time.Time
	if err := pool.QueryRow(ctx,
		`select status, run_after from public.jobs where id = $1`, job.ID).
		Scan(&status, &runAfter); err != nil {
		t.Fatalf("read after fail: %v", err)
	}
	if status != "queued" || !runAfter.After(time.Now()) {
		t.Fatalf("expected queued with future run_after, got %q %v", status, runAfter)
	}

	// Make it due again, claim second attempt, fail -> dead.
	if _, err := pool.Exec(ctx,
		`update public.jobs set run_after = now() where id = $1`, job.ID); err != nil {
		t.Fatalf("make due: %v", err)
	}
	claimed, ok, err = queue.Claim(ctx, "integration-worker", []string{TypeCommand, TypeAutoReview})
	if err != nil || !ok || claimed.Attempts != 2 {
		t.Fatalf("second claim: ok=%v attempts=%d err=%v", ok, claimed.Attempts, err)
	}
	if err := queue.Fail(ctx, claimed, "integration-worker",
		errors.New("still failing")); err != nil {
		t.Fatalf("second fail: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`select status from public.jobs where id = $1`, job.ID).Scan(&status); err != nil {
		t.Fatalf("read final status: %v", err)
	}
	if status != "dead" {
		t.Fatalf("expected dead, got %q", status)
	}
}

func TestIntegrationEnqueueRejectsBadPayload(t *testing.T) {
	queue, _ := testQueue(t)
	if _, _, err := queue.Enqueue(context.Background(), EnqueueParams{
		Type:    TypeCommand,
		Payload: json.RawMessage(`"raw diff text must never be stored"`),
	}); err == nil {
		t.Fatal("expected non-object payload to be rejected")
	}
	if _, _, err := queue.Enqueue(context.Background(), EnqueueParams{
		Type: "unknown_type",
	}); err == nil {
		t.Fatal("expected unknown job type to be rejected")
	}
}
