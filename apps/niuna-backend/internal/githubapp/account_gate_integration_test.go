package githubapp

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/db"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/jobs"
)

// Account-required gate (owner decision, 2026-12-26): unlinked
// installations enqueue signup_notice instead of review/command
// work, merge-watcher events are ignored, and linking any account
// (an organization member counts) restores normal enqueueing.
func TestIntegrationAccountRequiredGate(t *testing.T) {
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

	unique := time.Now().UnixNano()
	installationID := unique%1_000_000_000 + 7
	repoID := installationID*10 + 1
	store := NewDBStore(pool.Pool)
	inst := InstallationRef{
		ID: installationID,
		Account: Account{
			ID: installationID + 500_000_000, Login: "gate-org",
			Type: "Organization",
		},
	}
	repo := RepositoryRef{
		ID: repoID, Name: "widgets", FullName: "gate-org/widgets",
	}
	if err := store.ApplyInstallation(ctx, installationEvent{
		Action: "created", Installation: inst,
		Repositories: []RepositoryRef{repo},
	}); err != nil {
		t.Fatalf("apply installation: %v", err)
	}
	var userID string
	login := fmt.Sprintf("gate-member-%d", installationID)
	if err := pool.QueryRow(ctx, `
		insert into public.users (github_user_id, github_login)
		values ($1, $2) returning id`,
		installationID+600_000_000, login).Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(),
			`delete from public.installations where github_installation_id = $1`,
			installationID)
		_, _ = pool.Exec(context.Background(),
			`delete from public.users where id = $1`, userID)
	})

	enqueue := func(jobType, delivery string) enqueueResult {
		t.Helper()
		res, err := store.EnqueueJob(ctx, jobRequest{
			Type: jobType, DeliveryID: delivery,
			Installation: inst, Repository: repo,
			Payload: map[string]any{
				"delivery_id":            delivery,
				"github_installation_id": installationID,
				"github_repository_id":   repoID,
				"repository_full_name":   repo.FullName,
				"pr_number":              7,
			},
		})
		if err != nil {
			t.Fatalf("EnqueueJob(%s): %v", jobType, err)
		}
		return res
	}
	jobTypeOf := func(jobID string) string {
		t.Helper()
		var typ string
		if err := pool.QueryRow(ctx,
			`select type from public.jobs where id = $1`, jobID).Scan(&typ); err != nil {
			t.Fatalf("load job type: %v", err)
		}
		return typ
	}

	// Unlinked: review and command become signup notices.
	for _, typ := range []string{jobs.TypeAutoReview, jobs.TypeCommand} {
		res := enqueue(typ, fmt.Sprintf("gate-%d-%s", unique, typ))
		if res.Ignored || jobTypeOf(res.JobID) != jobs.TypeSignupNotice {
			t.Fatalf("unlinked %s: ignored=%v job type=%q, want signup_notice",
				typ, res.Ignored, jobTypeOf(res.JobID))
		}
	}
	// Unlinked: merge watcher is ignored silently.
	res := enqueue(jobs.TypeAutonomyMerge, fmt.Sprintf("gate-%d-merge", unique))
	if !res.Ignored || res.Reason != "account_required" {
		t.Fatalf("unlinked merge watcher: %+v, want ignored account_required", res)
	}
	// No quota was consumed.
	var usage int
	if err := pool.QueryRow(ctx, `
		select count(*) from public.usage_events ue
		join public.installations i on i.id = ue.installation_id
		where i.github_installation_id = $1`, installationID).Scan(&usage); err != nil {
		t.Fatalf("count usage: %v", err)
	}
	if usage != 0 {
		t.Fatalf("usage events for gated installation = %d, want 0", usage)
	}

	// Link an organization member account: normal flow resumes.
	if _, err := pool.Exec(ctx, `
		insert into public.user_installations
			(user_id, installation_id, github_installation_id, account_login, account_type, role)
		select $1, id, github_installation_id, account_login, account_type, 'member'
		from public.installations
		where github_installation_id = $2`, userID, installationID); err != nil {
		t.Fatalf("link member: %v", err)
	}
	res = enqueue(jobs.TypeAutoReview, fmt.Sprintf("gate-%d-linked", unique))
	if res.Ignored || jobTypeOf(res.JobID) != jobs.TypeAutoReview {
		t.Fatalf("linked review: ignored=%v job type=%q, want auto_review",
			res.Ignored, jobTypeOf(res.JobID))
	}
}
