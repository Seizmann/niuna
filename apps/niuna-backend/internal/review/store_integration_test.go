package review

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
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
		"auto_review", delivery, "model--primary", "",
		&FindingCounts{Critical: 1, Warning: 2}); err != nil {
		t.Fatalf("mark completed: %v", err)
	}
	// Idempotent usage: same delivery again must not double-count.
	if err := store.MarkCompleted(ctx, rctx, 7, headSHA, 4242,
		"auto_review", delivery, "model--primary", "",
		&FindingCounts{Critical: 1, Warning: 2}); err != nil {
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

	// Autonomy state: finding counts recorded by MarkCompleted,
	// toggles loaded, fix attempts capped, autonomy job + audit.
	reloaded, err := store.LoadContext(ctx,
		rctx.GitHubInstallationID, repoGitHubID, 7)
	if err != nil {
		t.Fatalf("reload context: %v", err)
	}
	if reloaded.CriticalCount != 1 || reloaded.WarningCount != 2 ||
		reloaded.AutoFix || reloaded.AutoApprove || reloaded.AutoMerge {
		t.Fatalf("autonomy context wrong: %+v", reloaded)
	}
	for want := 1; want <= MaxFixAttempts; want++ {
		attempt, allowed, err := store.ReserveFixAttempt(ctx, rctx, 7, headSHA)
		if err != nil || !allowed || attempt != want {
			t.Fatalf("reserve fix attempt %d: attempt=%d allowed=%v err=%v",
				want, attempt, allowed, err)
		}
	}
	if _, allowed, err := store.ReserveFixAttempt(ctx, rctx, 7, headSHA); err != nil || allowed {
		t.Fatalf("fix attempt cap: allowed=%v err=%v", allowed, err)
	}
	if err := store.RecordFixCommit(ctx, rctx, 7, headSHA); err != nil {
		t.Fatalf("record fix commit: %v", err)
	}
	dedupe := fmt.Sprintf("autonomy-fix-test-%d", unique)
	for i := 0; i < 2; i++ {
		if err := store.EnqueueAutonomyJob(ctx, rctx, "autonomy_fix",
			map[string]any{"pr_number": 7}, dedupe); err != nil {
			t.Fatalf("enqueue autonomy job: %v", err)
		}
	}
	var jobCount int
	if err := pool.QueryRow(ctx, `
		select count(*) from public.jobs where dedupe_key = $1`,
		dedupe).Scan(&jobCount); err != nil || jobCount != 1 {
		t.Fatalf("autonomy jobs = %d err=%v, want 1 (deduped)", jobCount, err)
	}
	if err := store.RecordAudit(ctx, "autonomy_fix_committed",
		"repository", rctx.RepositoryID,
		map[string]any{"pr_number": 7}); err != nil {
		t.Fatalf("record audit: %v", err)
	}

	// Command usage claim/finalize: pending is not counted, finalize
	// counts exactly once, and a completed delivery stays completed.
	commandDelivery := fmt.Sprintf("command-delivery-%d", unique)
	claim, err := store.ClaimUsage(ctx, rctx, 7, "command_summary", commandDelivery)
	if err != nil || claim.Status != UsagePending || claim.Token == "" {
		t.Fatalf("claim command usage = %+v, %v", claim, err)
	}
	// A second claimant while the lease is live is held, not owner.
	if _, err := store.ClaimUsage(ctx, rctx, 7,
		"command_summary", commandDelivery); !errors.Is(err, ErrUsageClaimHeld) {
		t.Fatalf("concurrent claim err = %v, want ErrUsageClaimHeld", err)
	}
	// A non-owner token can neither finalize nor release the claim.
	if err := store.FinalizeUsage(ctx, rctx, 7,
		"command_summary", commandDelivery, "model--primary",
		"not-the-owner"); !errors.Is(err, ErrUsageClaimLost) {
		t.Fatalf("non-owner finalize err = %v, want ErrUsageClaimLost", err)
	}
	if err := store.ReleaseUsageClaim(ctx, commandDelivery,
		"not-the-owner"); err != nil {
		t.Fatalf("non-owner release: %v", err)
	}
	if status, err := store.UsageStatus(ctx, commandDelivery); err != nil ||
		status != UsagePending {
		t.Fatalf("claim after non-owner attempts = %q, %v", status, err)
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
			"command_summary", commandDelivery, "model--primary",
			claim.Token); err != nil {
			t.Fatalf("finalize command usage %d: %v", i, err)
		}
	}
	if done, err := store.ClaimUsage(ctx, rctx, 7,
		"command_summary", commandDelivery); err != nil ||
		done.Status != UsageCompleted || done.Token != "" {
		t.Fatalf("claim completed delivery = %+v, %v", done, err)
	}
	// Releasing must never delete a completed row.
	if err := store.ReleaseUsageClaim(ctx, commandDelivery, claim.Token); err != nil {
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
	releasedClaim, err := store.ClaimUsage(ctx, rctx, 7, "command_explain", releasedDelivery)
	if err != nil {
		t.Fatalf("claim released delivery: %v", err)
	}
	if err := store.ReleaseUsageClaim(ctx, releasedDelivery, releasedClaim.Token); err != nil {
		t.Fatalf("release pending claim: %v", err)
	}
	if status, err := store.UsageStatus(ctx, releasedDelivery); err != nil || status != "" {
		t.Fatalf("released usage status = %q, %v", status, err)
	}

	// Exclusive claim under concurrency: exactly one winner, every
	// other claimant held. After the lease expires a takeover wins
	// atomically, and the stale owner can no longer renew, finalize,
	// or release.
	raceDelivery := fmt.Sprintf("command-race-%d", unique)
	const claimants = 8
	claims := make([]UsageClaim, claimants)
	claimErrs := make([]error, claimants)
	var wg sync.WaitGroup
	for i := 0; i < claimants; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			claims[i], claimErrs[i] = store.ClaimUsage(ctx, rctx, 7,
				"command_review", raceDelivery)
		}(i)
	}
	wg.Wait()
	var winner UsageClaim
	winners, held := 0, 0
	for i := range claims {
		switch {
		case claimErrs[i] == nil && claims[i].Token != "":
			winners++
			winner = claims[i]
		case errors.Is(claimErrs[i], ErrUsageClaimHeld):
			held++
		default:
			t.Fatalf("claimant %d = %+v, %v", i, claims[i], claimErrs[i])
		}
	}
	if winners != 1 || held != claimants-1 {
		t.Fatalf("concurrent claims winners=%d held=%d, want 1/%d",
			winners, held, claimants-1)
	}
	if err := store.RenewUsageClaim(ctx, raceDelivery, winner.Token); err != nil {
		t.Fatalf("owner renew: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		update public.usage_events
		set claim_expires_at = now() - interval '1 second'
		where github_delivery_id = $1`, raceDelivery); err != nil {
		t.Fatalf("expire claim lease: %v", err)
	}
	takeover, err := store.ClaimUsage(ctx, rctx, 7, "command_review", raceDelivery)
	if err != nil || takeover.Token == "" || takeover.Token == winner.Token {
		t.Fatalf("expired-lease takeover = %+v, %v", takeover, err)
	}
	if err := store.RenewUsageClaim(ctx, raceDelivery,
		winner.Token); !errors.Is(err, ErrUsageClaimLost) {
		t.Fatalf("stale owner renew err = %v, want ErrUsageClaimLost", err)
	}
	if err := store.FinalizeUsage(ctx, rctx, 7, "command_review",
		raceDelivery, "model--primary",
		winner.Token); !errors.Is(err, ErrUsageClaimLost) {
		t.Fatalf("stale owner finalize err = %v, want ErrUsageClaimLost", err)
	}
	if err := store.ReleaseUsageClaim(ctx, raceDelivery, winner.Token); err != nil {
		t.Fatalf("stale owner release: %v", err)
	}
	if status, err := store.UsageStatus(ctx, raceDelivery); err != nil ||
		status != UsagePending {
		t.Fatalf("takeover claim after stale attempts = %q, %v", status, err)
	}
	if err := store.FinalizeUsage(ctx, rctx, 7, "command_review",
		raceDelivery, "model--primary", takeover.Token); err != nil {
		t.Fatalf("takeover finalize: %v", err)
	}

	// Status comment claim: one owner serializes create-or-edit,
	// concurrent claimants are held, only the owner records, and the
	// recorded ID/state load back as the summary/status comment.
	statusClaim, err := store.ClaimStatusComment(ctx, rctx, 7, headSHA,
		StatusReviewing)
	if err != nil || statusClaim.Held || statusClaim.Token == "" ||
		statusClaim.CommentID != 4242 {
		t.Fatalf("claim status comment = %+v, %v", statusClaim, err)
	}
	heldClaim, err := store.ClaimStatusComment(ctx, rctx, 7, headSHA,
		StatusFixing)
	if err != nil || !heldClaim.Held {
		t.Fatalf("concurrent status claim = %+v, %v, want held", heldClaim, err)
	}
	if err := store.RecordStatusComment(ctx, rctx, 7, 5555,
		StatusReviewed, "not-the-owner"); !errors.Is(err, ErrStatusClaimLost) {
		t.Fatalf("non-owner record err = %v, want ErrStatusClaimLost", err)
	}
	if err := store.RecordStatusComment(ctx, rctx, 7, 5555,
		StatusReviewed, statusClaim.Token); err != nil {
		t.Fatalf("record status comment: %v", err)
	}
	// After recording, the claim is free and returns the new ID.
	nextClaim, err := store.ClaimStatusComment(ctx, rctx, 7, headSHA,
		StatusFixing)
	if err != nil || nextClaim.Held || nextClaim.CommentID != 5555 {
		t.Fatalf("claim after record = %+v, %v", nextClaim, err)
	}
	if err := store.ReleaseStatusClaim(ctx, rctx, 7,
		nextClaim.Token); err != nil {
		t.Fatalf("release status claim: %v", err)
	}

	rctx, err = store.LoadContext(ctx, installationGitHubID, repoGitHubID, 7)
	if err != nil {
		t.Fatalf("reload context: %v", err)
	}
	if rctx.LastReviewedSHA != headSHA || rctx.SummaryCommentID != 5555 ||
		rctx.StatusCommentID != 5555 || rctx.StatusState != StatusFixing ||
		rctx.ReviewStatus != "completed" {
		t.Fatalf("prior review state wrong: %+v", rctx)
	}
}

// TestIntegrationClaimUsageLimitEnforcement verifies race-safe plan
// limit admission against real PostgreSQL: completed usage in the
// current cycle plus live pending reservations never exceed the
// limit, expired claims do not consume quota, a delivery's own
// expired claim is re-admitted at the limit, and previous-cycle usage
// does not count.
func TestIntegrationClaimUsageLimitEnforcement(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping integration test")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url, 8)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(pool.Close)

	unique := time.Now().UnixNano()
	installationGitHubID := unique % 1_000_000_000
	repoGitHubID := installationGitHubID*10 + 2
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(),
			`delete from public.installations where github_installation_id = $1`,
			installationGitHubID)
	})
	var installationID, repoID string
	if err := pool.QueryRow(ctx, `
		insert into public.installations
			(github_installation_id, account_github_id, account_login, account_type, plan,
			 cycle_started_at)
		values ($1, $2, 'acme', 'organization', 'free', now() - interval '1 day')
		returning id`, installationGitHubID, installationGitHubID+1).Scan(&installationID); err != nil {
		t.Fatalf("insert installation: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		insert into public.repositories
			(installation_id, github_repo_id, full_name, is_active, language)
		values ($1, $2, 'acme/limits', true, 'en')
		returning id`, installationID, repoGitHubID).Scan(&repoID); err != nil {
		t.Fatalf("insert repository: %v", err)
	}
	rctx := Context{
		InstallationID: installationID, RepositoryID: repoID, Plan: "free",
	}
	store := NewDBStore(pool.Pool)
	seedCompleted := func(delivery string, completedAgo string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `
			insert into public.usage_events
				(installation_id, repository_id, kind, pr_number, github_delivery_id,
				 status, completed_at, created_at)
			values ($1, $2, 'auto_review', 7, $3, 'completed',
			        now() - $4::interval, now() - $4::interval)`,
			installationID, repoID, delivery, completedAgo); err != nil {
			t.Fatalf("seed completed %s: %v", delivery, err)
		}
	}
	// Previous-cycle usage must not count.
	for i := 0; i < FreeReviewLimit; i++ {
		seedCompleted(fmt.Sprintf("limit-prev-%d-%d", unique, i), "40 days")
	}
	// 49 completed in the current cycle: one slot remains.
	for i := 0; i < FreeReviewLimit-1; i++ {
		seedCompleted(fmt.Sprintf("limit-cur-%d-%d", unique, i), "1 hour")
	}
	// An expired pending claim must not consume the last slot.
	if _, err := pool.Exec(ctx, `
		insert into public.usage_events
			(installation_id, repository_id, kind, pr_number, github_delivery_id,
			 status, completed_at, claim_token, claim_expires_at)
		values ($1, $2, 'auto_review', 7, $3, 'pending', null, 'stale-token',
		        now() - interval '1 minute')`,
		installationID, repoID, fmt.Sprintf("limit-stale-%d", unique)); err != nil {
		t.Fatalf("seed expired pending: %v", err)
	}

	// Four concurrent claims race for the last slot: exactly one wins,
	// the rest get LimitReachedError.
	const racers = 4
	errs := make([]error, racers)
	var wg sync.WaitGroup
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = store.ClaimUsage(ctx, rctx, 7, "auto_review",
				fmt.Sprintf("limit-race-%d-%d", unique, i))
		}(i)
	}
	wg.Wait()
	wins, limited := 0, 0
	for _, err := range errs {
		switch err {
		case nil:
			wins++
		default:
			if _, ok := AsLimitReached(err); ok {
				limited++
			} else {
				t.Fatalf("unexpected claim error: %v", err)
			}
		}
	}
	if wins != 1 || limited != racers-1 {
		t.Fatalf("concurrent claims at boundary: wins=%d limited=%d, want 1/%d",
			wins, limited, racers-1)
	}

	// At the limit, a fresh delivery is refused...
	if _, err := store.ClaimUsage(ctx, rctx, 7, "auto_review",
		fmt.Sprintf("limit-over-%d", unique)); err == nil {
		t.Fatal("claim over limit succeeded")
	} else if _, ok := AsLimitReached(err); !ok {
		t.Fatalf("claim over limit error = %v, want LimitReachedError", err)
	}
	// ...but the stale delivery's own expired claim is re-admitted
	// (it held a reservation from before), even at the limit.
	claim, err := store.ClaimUsage(ctx, rctx, 7, "auto_review",
		fmt.Sprintf("limit-stale-%d", unique))
	if err != nil {
		t.Fatalf("own expired claim re-admission: %v", err)
	}
	if claim.Token == "" || claim.Token == "stale-token" {
		t.Fatalf("own claim takeover token = %q", claim.Token)
	}
}

// TestIntegrationClaimUsageStarTrial verifies trial admission rules
// against real PostgreSQL: pre-trial free usage does not consume
// trial quota, the trial window caps at the paid limit, expired
// trial usage never eats the free allowance, and LoadContext reports
// the effective plan.
func TestIntegrationClaimUsageStarTrial(t *testing.T) {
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
	store := NewDBStore(pool.Pool)
	unique := time.Now().UnixNano()

	seed := func(suffix, cycleAgo, trialClaimedAgo, trialEndsIn string) (
		installationID, repoID string, githubInstID, githubRepoID int64) {
		t.Helper()
		githubInstID = (unique % 1_000_000_000) + int64(len(suffix))*7
		githubRepoID = githubInstID*10 + 3
		t.Cleanup(func() {
			_, _ = pool.Exec(context.Background(),
				`delete from public.installations where github_installation_id = $1`,
				githubInstID)
		})
		if err := pool.QueryRow(ctx, `
			insert into public.installations
				(github_installation_id, account_github_id, account_login,
				 account_type, plan, cycle_started_at,
				 trial_claimed_at, trial_ends_at)
			values ($1, $2, 'acme', 'organization', 'free',
			        now() - $3::interval,
			        case when $4 = '' then null
			             else now() - $4::interval end,
			        case when $4 = '' then null
			             else now() - $4::interval + $5::interval end)
			returning id`,
			githubInstID, githubInstID+1, cycleAgo,
			trialClaimedAgo, trialEndsIn).Scan(&installationID); err != nil {
			t.Fatalf("seed installation %s: %v", suffix, err)
		}
		if err := pool.QueryRow(ctx, `
			insert into public.repositories
				(installation_id, github_repo_id, full_name, is_active, language)
			values ($1, $2, 'acme/trial', true, 'en')
			returning id`, installationID, githubRepoID).Scan(&repoID); err != nil {
			t.Fatalf("seed repository %s: %v", suffix, err)
		}
		return installationID, repoID, githubInstID, githubRepoID
	}
	seedUsage := func(installationID, repoID, prefix string, n int, ago string) {
		t.Helper()
		for i := 0; i < n; i++ {
			if _, err := pool.Exec(ctx, `
				insert into public.usage_events
					(installation_id, repository_id, kind, pr_number,
					 github_delivery_id, status, completed_at, created_at)
				values ($1, $2, 'auto_review', 7, $3, 'completed',
				        now() - $4::interval, now() - $4::interval)`,
				installationID, repoID,
				fmt.Sprintf("%s-%d-%d", prefix, unique, i), ago); err != nil {
				t.Fatalf("seed usage %s: %v", prefix, err)
			}
		}
	}

	// Active trial claimed just now; free allowance already exhausted
	// before the claim (50 in the current cycle, created pre-trial).
	instID, repoID, ghInst, ghRepo := seed("active", "1 day", "1 minute", "7 days")
	seedUsage(instID, repoID, "trial-pre", FreeReviewLimit, "2 hours")
	rctx, err := store.LoadContext(ctx, ghInst, ghRepo, 7)
	if err != nil {
		t.Fatalf("load context: %v", err)
	}
	if rctx.Plan != "paid" {
		t.Fatalf("effective plan during trial = %q, want paid", rctx.Plan)
	}
	if _, err := store.ClaimUsage(ctx, rctx, 7, "auto_review",
		fmt.Sprintf("trial-first-%d", unique)); err != nil {
		t.Fatalf("claim during trial after free exhaustion: %v", err)
	}
	// Fill the trial window to the paid limit: next claim refused
	// as paid/500.
	seedUsage(instID, repoID, "trial-in", PaidReviewLimit, "30 seconds")
	_, err = store.ClaimUsage(ctx, rctx, 7, "auto_review",
		fmt.Sprintf("trial-over-%d", unique))
	limitErr, ok := AsLimitReached(err)
	if !ok || limitErr.Plan != "paid" || limitErr.Limit != PaidReviewLimit {
		t.Fatalf("trial limit error = %v, want paid/%d", err, PaidReviewLimit)
	}

	// Expired trial inside the current free cycle: 60 trial-window
	// rows must not eat the 50 free allowance.
	instID2, repoID2, ghInst2, ghRepo2 := seed("expired", "10 days", "8 days", "7 days")
	seedUsage(instID2, repoID2, "trial-expired", 60, "5 days")
	rctx2, err := store.LoadContext(ctx, ghInst2, ghRepo2, 7)
	if err != nil {
		t.Fatalf("load context expired: %v", err)
	}
	if rctx2.Plan != "free" {
		t.Fatalf("effective plan after trial = %q, want free", rctx2.Plan)
	}
	if _, err := store.ClaimUsage(ctx, rctx2, 7, "auto_review",
		fmt.Sprintf("trial-after-%d", unique)); err != nil {
		t.Fatalf("claim after trial with trial usage excluded: %v", err)
	}
}
