package review

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/db"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/secretbox"
)

// Integration tests against real PostgreSQL with all migrations applied,
// gated by TEST_DATABASE_URL (CI integration job). The pool is built via
// db.Connect — production configuration, including pgx simple query
// protocol for Supabase's transaction-mode pooler. The bytea ciphertext
// column is exercised here specifically: under simple protocol []byte
// arguments travel as bytea hex literals, which must round-trip.
func TestIntegrationReviewStoreAndModels(t *testing.T) {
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

	unique := time.Now().UnixNano()
	installationGitHubID := unique % 1_000_000_000
	repoGitHubID := installationGitHubID*10 + 1
	label := fmt.Sprintf("integration-%d", unique)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(),
			`delete from public.installations where github_installation_id = $1`,
			installationGitHubID)
		_, _ = pool.Exec(context.Background(),
			`delete from public.llm_models where label like $1`, label+"%")
	})

	var installationID, repoID string
	if err := pool.QueryRow(ctx, `
		insert into public.installations
			(github_installation_id, account_github_id, account_login, account_type, plan)
		values ($1, $2, 'acme', 'organization', 'free')
		returning id`, installationGitHubID, installationGitHubID+1).Scan(&installationID); err != nil {
		t.Fatalf("insert installation: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		insert into public.repositories
			(installation_id, github_repo_id, full_name, is_active, language)
		values ($1, $2, 'acme/widgets', true, 'bn')
		returning id`, installationID, repoGitHubID).Scan(&repoID); err != nil {
		t.Fatalf("insert repository: %v", err)
	}

	box, err := secretbox.NewBox(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatalf("box: %v", err)
	}
	insertModel := func(tier, suffix string, priority int, enabled bool) {
		t.Helper()
		encrypted, err := box.Encrypt("sk-plaintext-" + suffix)
		if err != nil {
			t.Fatalf("encrypt: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			insert into public.llm_models
				(tier, label, base_url, model, api_key_encrypted, priority, enabled)
			values ($1, $2, 'https://llm.example.test/v1', $3, $4, $5, $6)`,
			tier, label+suffix, "model-"+suffix, encrypted, priority, enabled); err != nil {
			t.Fatalf("insert llm model: %v", err)
		}
	}
	insertModel("free", "-backup", 20, true)
	insertModel("free", "-primary", 10, true)
	insertModel("free", "-disabled", 1, false)
	insertModel("paid", "-paid", 10, true)

	store := NewDBStore(pool.Pool)
	models, err := store.LoadModels(ctx, "free")
	if err != nil {
		t.Fatalf("load models: %v", err)
	}
	// Only this test's rows are asserted by label; other rows may exist.
	var ours []ModelConfig
	for _, m := range models {
		if len(m.Label) >= len(label) && m.Label[:len(label)] == label {
			ours = append(ours, m)
		}
	}
	if len(ours) != 2 || ours[0].Model != "model--primary" || ours[1].Model != "model--backup" {
		t.Fatalf("priority order / disabled filtering wrong: %+v", ours)
	}
	// Ciphertext round-trips through bytea + simple protocol, and the
	// stored bytes never contain the plaintext key.
	if bytes.Contains(ours[0].APIKeyEncrypted, []byte("sk-plaintext")) {
		t.Fatal("stored ciphertext contains plaintext key")
	}
	decrypted, err := box.Decrypt(ours[0].APIKeyEncrypted)
	if err != nil || decrypted != "sk-plaintext--primary" {
		t.Fatalf("decrypt stored key = %q, %v", decrypted, err)
	}

	rctx, err := store.LoadContext(ctx, installationGitHubID, repoGitHubID, 7)
	if err != nil {
		t.Fatalf("load context: %v", err)
	}
	if rctx.Plan != "free" || rctx.Language != "bn" || rctx.RepoFullName != "acme/widgets" {
		t.Fatalf("unexpected context: %+v", rctx)
	}

	delivery := fmt.Sprintf("delivery-%d", unique)
	if err := store.MarkRunning(ctx, rctx, 7, headSHA); err != nil {
		t.Fatalf("mark running: %v", err)
	}
	if err := store.MarkCompleted(ctx, rctx, 7, headSHA, 4242,
		"auto_review", delivery, "model--primary"); err != nil {
		t.Fatalf("mark completed: %v", err)
	}
	// Idempotent usage: same delivery again must not double-count.
	if err := store.MarkCompleted(ctx, rctx, 7, headSHA, 4242,
		"auto_review", delivery, "model--primary"); err != nil {
		t.Fatalf("mark completed again: %v", err)
	}
	var usageCount int
	var modelName string
	if err := pool.QueryRow(ctx, `
		select count(*), coalesce(max(model_name), '')
		from public.usage_events where installation_id = $1`,
		installationID).Scan(&usageCount, &modelName); err != nil {
		t.Fatalf("count usage: %v", err)
	}
	if usageCount != 1 || modelName != "model--primary" {
		t.Fatalf("usage count=%d model=%q, want 1 / model--primary", usageCount, modelName)
	}

	// Command usage claim/finalize: pending is not counted, finalize
	// counts exactly once, and a completed delivery stays completed.
	commandDelivery := fmt.Sprintf("command-delivery-%d", unique)
	status, err := store.ClaimUsage(ctx, rctx, 7, "command_summary", commandDelivery)
	if err != nil || status != UsagePending {
		t.Fatalf("claim command usage = %q, %v", status, err)
	}
	if status, err := store.UsageStatus(ctx, commandDelivery); err != nil || status != UsagePending {
		t.Fatalf("pending usage status = %q, %v", status, err)
	}
	var pendingCount int
	if err := pool.QueryRow(ctx, `
		select count(*) from public.usage_events
		where installation_id = $1 and kind = 'command_summary'
		  and status = 'completed'`,
		installationID).Scan(&pendingCount); err != nil {
		t.Fatalf("count completed command usage while pending: %v", err)
	}
	if pendingCount != 0 {
		t.Fatalf("pending command usage counted %d times, want 0", pendingCount)
	}
	for i := 0; i < 2; i++ {
		if err := store.FinalizeUsage(ctx, rctx, 7,
			"command_summary", commandDelivery, "model--primary"); err != nil {
			t.Fatalf("finalize command usage %d: %v", i, err)
		}
	}
	if status, err := store.ClaimUsage(ctx, rctx, 7, "command_summary", commandDelivery); err != nil || status != UsageCompleted {
		t.Fatalf("claim completed delivery = %q, %v", status, err)
	}
	// Releasing must never delete a completed row.
	if err := store.ReleaseUsageClaim(ctx, commandDelivery); err != nil {
		t.Fatalf("release completed claim: %v", err)
	}
	var commandUsage int
	if err := pool.QueryRow(ctx, `
		select count(*) from public.usage_events
		where installation_id = $1 and kind = 'command_summary'
		  and status = 'completed' and completed_at is not null`,
		installationID).Scan(&commandUsage); err != nil {
		t.Fatalf("count command usage: %v", err)
	}
	if commandUsage != 1 {
		t.Fatalf("command usage count=%d, want 1 (delivery dedupe)", commandUsage)
	}

	// Releasing a pending claim removes it so a failed/skipped command
	// never counts and can be claimed again by a later delivery retry.
	releasedDelivery := fmt.Sprintf("command-released-%d", unique)
	if _, err := store.ClaimUsage(ctx, rctx, 7, "command_explain", releasedDelivery); err != nil {
		t.Fatalf("claim released delivery: %v", err)
	}
	if err := store.ReleaseUsageClaim(ctx, releasedDelivery); err != nil {
		t.Fatalf("release pending claim: %v", err)
	}
	if status, err := store.UsageStatus(ctx, releasedDelivery); err != nil || status != "" {
		t.Fatalf("released usage status = %q, %v", status, err)
	}

	rctx, err = store.LoadContext(ctx, installationGitHubID, repoGitHubID, 7)
	if err != nil {
		t.Fatalf("reload context: %v", err)
	}
	if rctx.LastReviewedSHA != headSHA || rctx.SummaryCommentID != 4242 ||
		rctx.ReviewStatus != "completed" {
		t.Fatalf("prior review state wrong: %+v", rctx)
	}
}
