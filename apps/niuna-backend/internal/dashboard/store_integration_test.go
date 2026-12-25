package dashboard

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/db"
)

// Integration tests against real PostgreSQL with all migrations
// applied (including 20261225000007 sessions/user_installations).
// Gated by TEST_DATABASE_URL; the "Integration tests against real
// PostgreSQL" CI job sets it. The pool uses db.Connect — the exact
// production configuration with pgx's simple query protocol for
// Supabase's transaction-mode pooler — so pooler-only failures
// (array literals, casts) are caught here, not in production.
func testStore(t *testing.T) (*DBStore, *db.Pool) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping integration test")
	}
	pool, err := db.Connect(context.Background(), url, 4)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(pool.Close)
	return NewDBStore(pool.Pool), pool
}

// seedDashboard inserts a user, a free installation with three
// repositories (two active), one usage event, and one review, all
// with unique GitHub IDs. Cleanup deletes the rows (cascades cover
// sessions, mappings, repositories, usage, and reviews).
func seedDashboard(t *testing.T, pool *db.Pool) (userID, installationID string, repoIDs []string, githubIDs struct{ user, installation int64 }) {
	t.Helper()
	ctx := context.Background()
	unique := time.Now().UnixNano() % 1_000_000_000
	githubIDs.user = 900_000_000 + unique
	githubIDs.installation = 910_000_000 + unique
	login := fmt.Sprintf("dash-test-%d", unique)

	if err := pool.QueryRow(ctx, `
		insert into public.users (github_user_id, github_login)
		values ($1, $2) returning id`, githubIDs.user, login).Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		insert into public.installations
		  (github_installation_id, account_github_id, account_login,
		   account_type, plan, cycle_started_at)
		values ($1, $2, $3, 'user', 'free', now() - interval '1 day')
		returning id`, githubIDs.installation, githubIDs.user, login).Scan(&installationID); err != nil {
		t.Fatalf("seed installation: %v", err)
	}
	for i, active := range []bool{true, true, false} {
		var repoID string
		if err := pool.QueryRow(ctx, `
			insert into public.repositories
			  (installation_id, github_repo_id, full_name, is_active)
			values ($1, $2, $3, $4) returning id`,
			installationID, githubIDs.installation+int64(i)+1,
			fmt.Sprintf("%s/repo-%d", login, i), active).Scan(&repoID); err != nil {
			t.Fatalf("seed repository %d: %v", i, err)
		}
		repoIDs = append(repoIDs, repoID)
	}
	if _, err := pool.Exec(ctx, `
		insert into public.usage_events
		  (installation_id, repository_id, kind, pr_number, github_delivery_id)
		values ($1, $2, 'auto_review', 7, $3)`,
		installationID, repoIDs[0],
		fmt.Sprintf("dash-test-delivery-%d", unique)); err != nil {
		t.Fatalf("seed usage: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		insert into public.reviews
		  (installation_id, repository_id, pr_number, head_sha, status,
		   last_reviewed_at)
		values ($1, $2, 7, '0123456789abcdef0123456789abcdef01234567',
		        'completed', now())`,
		installationID, repoIDs[0]); err != nil {
		t.Fatalf("seed review: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(),
			`delete from public.installations where id = $1`, installationID)
		_, _ = pool.Exec(context.Background(),
			`delete from public.users where id = $1`, userID)
	})
	return userID, installationID, repoIDs, githubIDs
}

func TestIntegrationDashboardStore(t *testing.T) {
	store, pool := testStore(t)
	ctx := context.Background()
	userID, installationID, repoIDs, githubIDs := seedDashboard(t, pool)

	// Upsert keeps the seeded row and refreshes identity fields.
	name := "Dash Test"
	user, err := store.UpsertUser(ctx, GitHubUser{
		ID: githubIDs.user, Login: "dash-test-renamed", Name: &name,
	})
	if err != nil || user.ID != userID || user.Login != "dash-test-renamed" ||
		user.Status != "active" {
		t.Fatalf("upsert user: %+v err=%v", user, err)
	}

	// Ownership mapping: the tracked installation maps as owner; an
	// installation GitHub reports but the webhook never tracked is
	// skipped without error.
	err = store.RefreshUserInstallations(ctx, user, []GitHubInstallation{
		{ID: githubIDs.installation, AccountID: githubIDs.user,
			AccountLogin: "dash-test-renamed", AccountType: "user"},
		{ID: githubIDs.installation + 999_999, AccountID: githubIDs.user,
			AccountLogin: "dash-test-renamed", AccountType: "user"},
	})
	if err != nil {
		t.Fatalf("refresh installations: %v", err)
	}
	installations, err := store.ListUserInstallations(ctx, userID)
	if err != nil || len(installations) != 1 ||
		installations[0].ID != installationID ||
		installations[0].Role != "owner" ||
		installations[0].ActiveRepositories != 2 {
		t.Fatalf("list installations: %+v err=%v", installations, err)
	}

	// Session lifecycle: hash lookup, expiry, delete.
	hash := hashToken("integration-session-token")
	if err := store.CreateSession(ctx, userID, hash,
		time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if got, err := store.UserBySessionHash(ctx, hash); err != nil || got.ID != userID {
		t.Fatalf("session lookup: %+v err=%v", got, err)
	}
	expiredHash := hashToken("integration-expired-token")
	if _, err := pool.Exec(ctx, `
		insert into public.sessions (user_id, token_hash, expires_at, created_at)
		values ($1, $2, now() - interval '1 hour', now() - interval '2 hours')`,
		userID, expiredHash); err != nil {
		t.Fatalf("seed expired session: %v", err)
	}
	if _, err := store.UserBySessionHash(ctx, expiredHash); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired session: expected ErrNotFound, got %v", err)
	}
	if err := store.DeleteSession(ctx, hash); err != nil {
		t.Fatalf("delete session: %v", err)
	}
	if _, err := store.UserBySessionHash(ctx, hash); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted session: expected ErrNotFound, got %v", err)
	}

	// Usage, counts, recent reviews, repositories, subscription.
	now := time.Now().UTC()
	used, err := store.UsageCount(ctx, installationID,
		now.Add(-48*time.Hour), now.Add(time.Hour), nil, nil)
	if err != nil || used != 1 {
		t.Fatalf("usage count: %d err=%v", used, err)
	}
	active, total, err := store.RepositoryCounts(ctx, installationID)
	if err != nil || active != 2 || total != 3 {
		t.Fatalf("repository counts: %d/%d err=%v", active, total, err)
	}
	recent, err := store.RecentReviews(ctx, installationID, 10)
	if err != nil || len(recent) != 1 || recent[0].PRNumber != 7 ||
		recent[0].Status != "completed" {
		t.Fatalf("recent reviews: %+v err=%v", recent, err)
	}
	repos, err := store.ListRepositories(ctx, installationID)
	if err != nil || len(repos) != 3 {
		t.Fatalf("list repositories: %d err=%v", len(repos), err)
	}
	if sub, err := store.Subscription(ctx, installationID); err != nil || sub != nil {
		t.Fatalf("subscription: %+v err=%v", sub, err)
	}

	// Settings patch round-trips through the simple protocol,
	// including ignore paths needing array-literal escaping.
	enabled := false
	language := "bn"
	paths := []string{"dist/**", `weird"name`, `back\slash`}
	instructions := "Focus on security."
	instructionsPtr := &instructions
	patched, err := store.PatchRepository(ctx, userID, repoIDs[0], RepositoryPatch{
		Enabled: &enabled, Language: &language, IgnorePaths: &paths,
		CustomInstructions: &instructionsPtr,
	})
	if err != nil || patched.Enabled || patched.Language != "bn" ||
		len(patched.IgnorePaths) != 3 || patched.IgnorePaths[1] != `weird"name` ||
		patched.CustomInstructions == nil ||
		*patched.CustomInstructions != instructions {
		t.Fatalf("patch repository: %+v err=%v", patched, err)
	}
	repos, err = store.ListRepositories(ctx, installationID)
	if err != nil {
		t.Fatalf("relist repositories: %v", err)
	}
	for _, repo := range repos {
		if repo.ID == repoIDs[0] &&
			(len(repo.IgnorePaths) != 3 || repo.IgnorePaths[2] != `back\slash`) {
			t.Fatalf("ignore paths did not round-trip: %v", repo.IgnorePaths)
		}
	}

	// Free limit: a third active repository conflicts.
	activate := true
	if _, err := store.PatchRepository(ctx, userID, repoIDs[2],
		RepositoryPatch{Active: &activate}); !errors.Is(err, ErrActiveRepoLimit) {
		t.Fatalf("third active repo: expected ErrActiveRepoLimit, got %v", err)
	}
	// Deactivating one frees the slot.
	deactivate := false
	if _, err := store.PatchRepository(ctx, userID, repoIDs[1],
		RepositoryPatch{Active: &deactivate}); err != nil {
		t.Fatalf("deactivate repository: %v", err)
	}
	if _, err := store.PatchRepository(ctx, userID, repoIDs[2],
		RepositoryPatch{Active: &activate}); err != nil {
		t.Fatalf("activate after freeing slot: %v", err)
	}

	// Autonomy toggles: default off, auto-fix free, auto-approve /
	// auto-merge Pro-gated, disabling always allowed, audit written.
	for _, repo := range repos {
		if repo.AutoFix || repo.AutoApprove || repo.AutoMerge {
			t.Fatalf("autonomy toggles must default off: %+v", repo)
		}
	}
	on := true
	patched, err = store.PatchRepository(ctx, userID, repoIDs[0],
		RepositoryPatch{AutoFix: &on})
	if err != nil || !patched.AutoFix {
		t.Fatalf("enable auto_fix on free: %+v err=%v", patched, err)
	}
	if _, err := store.PatchRepository(ctx, userID, repoIDs[0],
		RepositoryPatch{AutoApprove: &on}); !errors.Is(err, ErrProFeatureRequired) {
		t.Fatalf("enable auto_approve on free: expected ErrProFeatureRequired, got %v", err)
	}
	if _, err := store.PatchRepository(ctx, userID, repoIDs[0],
		RepositoryPatch{AutoMerge: &on}); !errors.Is(err, ErrProFeatureRequired) {
		t.Fatalf("enable auto_merge on free: expected ErrProFeatureRequired, got %v", err)
	}
	off := false
	patched, err = store.PatchRepository(ctx, userID, repoIDs[0],
		RepositoryPatch{AutoFix: &off, AutoApprove: &off, AutoMerge: &off})
	if err != nil || patched.AutoFix || patched.AutoApprove || patched.AutoMerge {
		t.Fatalf("disable autonomy toggles: %+v err=%v", patched, err)
	}
	var auditCount int
	if err := pool.QueryRow(ctx, `
		select count(*) from public.audit_log
		where action = 'autonomy_settings_changed' and target_id = $1`,
		repoIDs[0]).Scan(&auditCount); err != nil || auditCount != 2 {
		t.Fatalf("autonomy audit rows = %d err=%v, want 2", auditCount, err)
	}

	// IDOR: another user cannot patch (or see) this repository.
	var otherUserID string
	otherGitHubID := githubIDs.user + 500_000_000
	if err := pool.QueryRow(ctx, `
		insert into public.users (github_user_id, github_login)
		values ($1, 'dash-test-other') returning id`,
		otherGitHubID).Scan(&otherUserID); err != nil {
		t.Fatalf("seed other user: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(),
			`delete from public.users where id = $1`, otherUserID)
	})
	if _, err := store.PatchRepository(ctx, otherUserID, repoIDs[0],
		RepositoryPatch{Enabled: &activate}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign patch: expected ErrNotFound, got %v", err)
	}
	if list, err := store.ListUserInstallations(ctx, otherUserID); err != nil || len(list) != 0 {
		t.Fatalf("foreign installations: %+v err=%v", list, err)
	}

	// Refresh with an empty GitHub list revokes the mapping. The
	// installation is marked uninstalled first, as the webhook
	// does on a real uninstall: a still-active personal
	// installation re-links on list (install-after-login healing),
	// an uninstalled one never does.
	if _, err := pool.Exec(ctx, `
		update public.installations
		set status = 'uninstalled', uninstalled_at = now()
		where id = $1`, installationID); err != nil {
		t.Fatalf("mark uninstalled: %v", err)
	}
	if err := store.RefreshUserInstallations(ctx, user, nil); err != nil {
		t.Fatalf("clear installations: %v", err)
	}
	if list, err := store.ListUserInstallations(ctx, userID); err != nil || len(list) != 0 {
		t.Fatalf("mapping not cleared: %+v err=%v", list, err)
	}
}

// TestIntegrationStarTrialClaim covers the atomic trial claim, the
// Pro/active-slot gates during the trial (including the database
// trigger), and trial-usage exclusion in UsageCount.
func TestIntegrationStarTrialClaim(t *testing.T) {
	store, pool := testStore(t)
	ctx := context.Background()
	userID, installationID, repoIDs, _ := seedDashboard(t, pool)
	if err := store.RefreshUserInstallations(ctx,
		User{ID: userID, GitHubUserID: 1},
		[]GitHubInstallation{}); err != nil {
		t.Fatalf("refresh mapping: %v", err)
	}
	// Map the user to the installation directly (owner).
	if _, err := pool.Exec(ctx, `
		insert into public.user_installations
		  (user_id, installation_id, github_installation_id,
		   account_login, account_type, role)
		select $1, i.id, i.github_installation_id, i.account_login,
		       i.account_type, 'owner'
		from public.installations i where i.id = $2`,
		userID, installationID); err != nil {
		t.Fatalf("map user installation: %v", err)
	}

	claimedAt, endsAt, claimed, err := store.ClaimTrial(ctx, installationID)
	if err != nil || !claimed {
		t.Fatalf("claim trial: claimed=%v err=%v", claimed, err)
	}
	if diff := endsAt.Sub(claimedAt); diff != 7*24*time.Hour {
		t.Fatalf("trial length = %v, want 7 days", diff)
	}
	// Once per installation: the second claim updates zero rows.
	if _, _, claimed, err := store.ClaimTrial(ctx, installationID); err != nil || claimed {
		t.Fatalf("second claim: claimed=%v err=%v", claimed, err)
	}

	// During the trial: Pro toggle and a third active repository
	// (past the free cap, trigger included) both succeed.
	yes := true
	if _, err := store.PatchRepository(ctx, userID, repoIDs[0],
		RepositoryPatch{AutoApprove: &yes}); err != nil {
		t.Fatalf("enable auto-approve during trial: %v", err)
	}
	if _, err := store.PatchRepository(ctx, userID, repoIDs[2],
		RepositoryPatch{Active: &yes}); err != nil {
		t.Fatalf("activate third repository during trial: %v", err)
	}

	// Usage created inside the trial window is excluded when the
	// exclusion window is passed, counted otherwise.
	now := time.Now().UTC()
	usedAll, err := store.UsageCount(ctx, installationID,
		now.Add(-48*time.Hour), now.Add(time.Hour), nil, nil)
	if err != nil {
		t.Fatalf("usage count all: %v", err)
	}
	usedExcluded, err := store.UsageCount(ctx, installationID,
		now.Add(-48*time.Hour), now.Add(time.Hour), &claimedAt, &endsAt)
	if err != nil {
		t.Fatalf("usage count excluded: %v", err)
	}
	// The seeded usage row predates the claim, so both counts agree;
	// add one in-trial row and only the unexcluded count grows.
	if _, err := pool.Exec(ctx, `
		insert into public.usage_events
		  (installation_id, repository_id, kind, pr_number,
		   github_delivery_id, status, completed_at)
		values ($1, $2, 'auto_review', 8, $3, 'completed', now())`,
		installationID, repoIDs[0],
		fmt.Sprintf("trial-usage-%d", time.Now().UnixNano())); err != nil {
		t.Fatalf("seed trial usage: %v", err)
	}
	usedAllAfter, _ := store.UsageCount(ctx, installationID,
		now.Add(-48*time.Hour), now.Add(time.Hour), nil, nil)
	usedExcludedAfter, _ := store.UsageCount(ctx, installationID,
		now.Add(-48*time.Hour), now.Add(time.Hour), &claimedAt, &endsAt)
	if usedAllAfter != usedAll+1 || usedExcludedAfter != usedExcluded {
		t.Fatalf("trial exclusion: all %d->%d, excluded %d->%d",
			usedAll, usedAllAfter, usedExcluded, usedExcludedAfter)
	}
}

// Regression: fresh account signs in first, then installs the app.
// The webhook tracks the installation but no user_installations
// mapping exists (mapping was login-only), so the dashboard kept
// showing "Install Niuna on GitHub". Listing must self-heal the
// personal-installation link without a re-login, must not link an
// uninstalled installation, and must not link an organization
// installation by account ID alone.
func TestIntegrationListInstallationsHealsInstallAfterLogin(t *testing.T) {
	store, pool := testStore(t)
	ctx := context.Background()
	userID, installationID, _, githubIDs := seedDashboard(t, pool)

	// No mapping yet: this is the install-after-login state.
	var mappings int
	if err := pool.QueryRow(ctx, `
		select count(*) from public.user_installations
		where user_id = $1`, userID).Scan(&mappings); err != nil {
		t.Fatalf("count mappings: %v", err)
	}
	if mappings != 0 {
		t.Fatalf("seed unexpectedly has %d mappings", mappings)
	}

	installations, err := store.ListUserInstallations(ctx, userID)
	if err != nil || len(installations) != 1 ||
		installations[0].ID != installationID ||
		installations[0].Role != "owner" {
		t.Fatalf("healed list: %+v err=%v", installations, err)
	}
	var ownerID *string
	if err := pool.QueryRow(ctx, `
		select owner_user_id from public.installations where id = $1`,
		installationID).Scan(&ownerID); err != nil {
		t.Fatalf("load owner: %v", err)
	}
	if ownerID == nil || *ownerID != userID {
		t.Fatalf("owner_user_id = %v, want %s", ownerID, userID)
	}

	// Uninstalled installations are never re-linked: drop the
	// mapping, mark uninstalled, and listing stays empty.
	if _, err := pool.Exec(ctx, `
		delete from public.user_installations where user_id = $1`,
		userID); err != nil {
		t.Fatalf("drop mapping: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		update public.installations
		set status = 'uninstalled', uninstalled_at = now()
		where id = $1`, installationID); err != nil {
		t.Fatalf("mark uninstalled: %v", err)
	}
	if list, err := store.ListUserInstallations(ctx, userID); err != nil ||
		len(list) != 0 {
		t.Fatalf("uninstalled list: %+v err=%v", list, err)
	}

	// An organization installation whose account ID equals the
	// user's GitHub ID must not link by ID alone.
	if _, err := pool.Exec(ctx, `
		update public.installations
		set status = 'active', uninstalled_at = null,
		    account_type = 'organization'
		where id = $1`, installationID); err != nil {
		t.Fatalf("mark organization: %v", err)
	}
	_ = githubIDs
	if list, err := store.ListUserInstallations(ctx, userID); err != nil ||
		len(list) != 0 {
		t.Fatalf("organization list: %+v err=%v", list, err)
	}
}
