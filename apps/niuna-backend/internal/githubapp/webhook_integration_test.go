package githubapp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/db"
)

// Integration tests against real PostgreSQL with step 2 migrations
// applied, gated by TEST_DATABASE_URL (CI integration job). The pool is
// built via db.Connect — production configuration, including pgx simple
// query protocol for Supabase's transaction-mode pooler.
func TestIntegrationWebhookInstallationLifecycle(t *testing.T) {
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
	installationID := unique % 1_000_000_000
	repoBase := installationID * 10
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(),
			`delete from public.installations where github_installation_id = $1`,
			installationID)
	})

	handler := NewWebhookHandler(testSecret, "rexio-niuna", NewDBStore(pool.Pool),
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	send := func(event, delivery, body string) map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/webhooks/github", strings.NewReader(body))
		req.Header.Set("X-GitHub-Event", event)
		req.Header.Set("X-GitHub-Delivery", delivery)
		req.Header.Set("X-Hub-Signature-256", SignatureForTest(testSecret, []byte(body)))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var decoded map[string]any
		if err := json.NewDecoder(rec.Body).Decode(&decoded); err != nil {
			t.Fatalf("%s decode: %v", event, err)
		}
		if rec.Code != http.StatusAccepted {
			t.Fatalf("%s %s: status %d body %v", event, delivery, rec.Code, decoded)
		}
		return decoded
	}
	repoJSON := func(n int64, name string) string {
		return fmt.Sprintf(
			`{"id":%d,"name":%q,"full_name":"octo-org/%s","private":false}`,
			repoBase+n, name, name)
	}

	created := fmt.Sprintf(`{
		"action":"created",
		"installation":{"id":%d,"account":{"id":%d,"login":"octo-org","type":"Organization"}},
		"repositories":[%s,%s,%s],
		"sender":{"id":7,"login":"octocat","type":"User"}}`,
		installationID, installationID+1,
		repoJSON(1, "alpha"), repoJSON(2, "beta"), repoJSON(3, "gamma"))
	delivery := fmt.Sprintf("integration-%d-created", unique)
	send("installation", delivery, created)
	// Duplicate delivery is idempotent.
	send("installation", delivery, created)

	var repoCount, activeCount int
	if err := pool.QueryRow(ctx, `
		select count(*), count(*) filter (where r.is_active)
		from public.repositories r
		join public.installations i on i.id = r.installation_id
		where i.github_installation_id = $1`, installationID).
		Scan(&repoCount, &activeCount); err != nil {
		t.Fatalf("count repositories: %v", err)
	}
	if repoCount != 3 || activeCount != 2 {
		t.Fatalf("free plan: repos=%d active=%d, want 3 repos / 2 active", repoCount, activeCount)
	}

	// PR opened enqueues one IDs-only job; duplicate delivery dedupes.
	pr := fmt.Sprintf(`{
		"action":"opened",
		"installation":{"id":%d},
		"repository":%s,
		"pull_request":{"number":12,"draft":false,"title":"do not store","body":"do not store",
			"head":{"sha":"0123456789abcdef0123456789abcdef01234567"},
			"user":{"id":7,"login":"octocat","type":"User"}},
		"sender":{"id":7,"login":"octocat","type":"User"}}`,
		installationID, repoJSON(1, "alpha"))
	prDelivery := fmt.Sprintf("integration-%d-pr", unique)
	first := send("pull_request", prDelivery, pr)
	second := send("pull_request", prDelivery, pr)
	if first["status"] != "accepted" || second["status"] != "duplicate" {
		t.Fatalf("pr delivery dedupe: first=%v second=%v", first, second)
	}
	var jobCount int
	var payload []byte
	if err := pool.QueryRow(ctx, `
		select count(*), max(payload::text)::bytea from public.jobs j
		join public.installations i on i.id = j.installation_id
		where i.github_installation_id = $1`, installationID).
		Scan(&jobCount, &payload); err != nil {
		t.Fatalf("load jobs: %v", err)
	}
	if jobCount != 1 {
		t.Fatalf("expected exactly 1 job after duplicate delivery, got %d", jobCount)
	}
	var payloadObj map[string]any
	if err := json.Unmarshal(payload, &payloadObj); err != nil {
		t.Fatalf("payload json: %v", err)
	}
	for _, forbidden := range []string{"title", "body", "diff"} {
		if _, ok := payloadObj[forbidden]; ok {
			t.Fatalf("job payload must not contain %q: %s", forbidden, payload)
		}
	}
	if payloadObj["pr_number"] != float64(12) {
		t.Fatalf("payload missing pr_number: %s", payload)
	}

	// Removing an active repo frees capacity and immediately promotes
	// the remaining selected repo (gamma). A repo added afterwards
	// stays inactive because beta and gamma now fill the free slots.
	removed := fmt.Sprintf(`{
		"action":"removed",
		"installation":{"id":%d,"account":{"id":%d,"login":"octo-org","type":"Organization"}},
		"repositories_added":[],"repositories_removed":[%s],
		"sender":{"id":7,"login":"octocat","type":"User"}}`,
		installationID, installationID+1, repoJSON(1, "alpha"))
	send("installation_repositories", fmt.Sprintf("integration-%d-removed", unique), removed)
	added := fmt.Sprintf(`{
		"action":"added",
		"installation":{"id":%d,"account":{"id":%d,"login":"octo-org","type":"Organization"}},
		"repositories_added":[%s],"repositories_removed":[],
		"sender":{"id":7,"login":"octocat","type":"User"}}`,
		installationID, installationID+1, repoJSON(4, "delta"))
	send("installation_repositories", fmt.Sprintf("integration-%d-added", unique), added)

	var gammaActive, deltaActive, alphaRemoved bool
	if err := pool.QueryRow(ctx, `
		select
			(select is_active from public.repositories where github_repo_id = $1),
			(select is_active from public.repositories where github_repo_id = $2),
			(select removed_at is not null from public.repositories where github_repo_id = $3)`,
		repoBase+3, repoBase+4, repoBase+1).
		Scan(&gammaActive, &deltaActive, &alphaRemoved); err != nil {
		t.Fatalf("load repo states: %v", err)
	}
	if !gammaActive || deltaActive || !alphaRemoved {
		t.Fatalf("gamma active=%v delta active=%v alpha removed=%v, want true/false/true",
			gammaActive, deltaActive, alphaRemoved)
	}

	// Uninstall: status flips, repos deactivate, queued jobs die, rows stay
	// for the deletion grace period.
	deleted := fmt.Sprintf(`{
		"action":"deleted",
		"installation":{"id":%d,"account":{"id":%d,"login":"octo-org","type":"Organization"}},
		"repositories":[],
		"sender":{"id":7,"login":"octocat","type":"User"}}`,
		installationID, installationID+1)
	send("installation", fmt.Sprintf("integration-%d-deleted", unique), deleted)

	var status string
	var stillActive, queued int
	if err := pool.QueryRow(ctx, `
		select i.status,
			(select count(*) from public.repositories r
			 where r.installation_id = i.id and r.is_active),
			(select count(*) from public.jobs j
			 where j.installation_id = i.id and j.status in ('queued','running'))
		from public.installations i
		where i.github_installation_id = $1`, installationID).
		Scan(&status, &stillActive, &queued); err != nil {
		t.Fatalf("load after uninstall: %v", err)
	}
	if status != "uninstalled" || stillActive != 0 || queued != 0 {
		t.Fatalf("after uninstall: status=%q active=%d queued=%d", status, stillActive, queued)
	}
}

// TestIntegrationRepositoryActivationPromotion covers the live beta
// failure: an all-repositories install activated the first two payload
// repositories, the desired repository stayed inactive, and changing
// the GitHub selection to only that repository never promoted it.
func TestIntegrationRepositoryActivationPromotion(t *testing.T) {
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
	installationID := unique % 1_000_000_000
	repoBase := installationID * 10
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(),
			`delete from public.installations where github_installation_id = $1`,
			installationID)
	})

	handler := NewWebhookHandler(testSecret, "rexio-niuna", NewDBStore(pool.Pool),
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	send := func(event, delivery, body string) map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/webhooks/github", strings.NewReader(body))
		req.Header.Set("X-GitHub-Event", event)
		req.Header.Set("X-GitHub-Delivery", delivery)
		req.Header.Set("X-Hub-Signature-256", SignatureForTest(testSecret, []byte(body)))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var decoded map[string]any
		if err := json.NewDecoder(rec.Body).Decode(&decoded); err != nil {
			t.Fatalf("%s decode: %v", event, err)
		}
		if rec.Code != http.StatusAccepted {
			t.Fatalf("%s %s: status %d body %v", event, delivery, rec.Code, decoded)
		}
		return decoded
	}
	repoJSON := func(n int64, name string) string {
		return fmt.Sprintf(
			`{"id":%d,"name":%q,"full_name":"octo-org/%s","private":false}`,
			repoBase+n, name, name)
	}
	assertRepo := func(n int64, wantActive, wantRemoved bool) {
		t.Helper()
		var active, removed bool
		if err := pool.QueryRow(ctx, `
			select is_active, removed_at is not null
			from public.repositories where github_repo_id = $1`,
			repoBase+n).Scan(&active, &removed); err != nil {
			t.Fatalf("load repository %d: %v", n, err)
		}
		if active != wantActive || removed != wantRemoved {
			t.Fatalf("repository %d active=%v removed=%v, want active=%v removed=%v",
				n, active, removed, wantActive, wantRemoved)
		}
	}
	jobCount := func() int {
		t.Helper()
		var count int
		if err := pool.QueryRow(ctx, `
			select count(*) from public.jobs j
			join public.installations i on i.id = j.installation_id
			where i.github_installation_id = $1`, installationID).
			Scan(&count); err != nil {
			t.Fatalf("count jobs: %v", err)
		}
		return count
	}
	openPR := func(n int64, name string, number int, delivery string) map[string]any {
		t.Helper()
		body := fmt.Sprintf(`{
			"action":"opened",
			"installation":{"id":%d},
			"repository":%s,
			"pull_request":{"number":%d,"draft":false,
				"head":{"sha":"0123456789abcdef0123456789abcdef01234567"},
				"user":{"id":7,"login":"octocat","type":"User"}},
			"sender":{"id":7,"login":"octocat","type":"User"}}`,
			installationID, repoJSON(n, name), number)
		return send("pull_request", delivery, body)
	}
	repositoriesEvent := func(action, added, removed, delivery string) {
		t.Helper()
		body := fmt.Sprintf(`{
			"action":%q,
			"installation":{"id":%d,"account":{"id":%d,"login":"octo-org","type":"Organization"}},
			"repositories_added":[%s],"repositories_removed":[%s],
			"sender":{"id":7,"login":"octocat","type":"User"}}`,
			action, installationID, installationID+1, added, removed)
		send("installation_repositories", delivery, body)
	}

	created := fmt.Sprintf(`{
		"action":"created",
		"installation":{"id":%d,"account":{"id":%d,"login":"octo-org","type":"Organization"}},
		"repositories":[%s,%s,%s],
		"sender":{"id":7,"login":"octocat","type":"User"}}`,
		installationID, installationID+1,
		repoJSON(1, "alpha"), repoJSON(2, "beta"), repoJSON(3, "gamma"))
	send("installation", fmt.Sprintf("promotion-%d-created", unique), created)
	assertRepo(1, true, false)
	assertRepo(2, true, false)
	assertRepo(3, false, false)

	// Capacity is full: work for the inactive repository stays ignored.
	resp := openPR(3, "gamma", 21, fmt.Sprintf("promotion-%d-gamma-full", unique))
	if resp["status"] != "ignored" || resp["reason"] != "repository_inactive" {
		t.Fatalf("gamma PR with full capacity: %v", resp)
	}
	if got := jobCount(); got != 0 {
		t.Fatalf("ignored PR created %d jobs, want 0", got)
	}

	// A selection change that adds delta and removes alpha gives delta
	// first claim on the freed slot, ahead of older inactive gamma.
	repositoriesEvent("added", repoJSON(4, "delta"), repoJSON(1, "alpha"),
		fmt.Sprintf("promotion-%d-select-delta", unique))
	assertRepo(1, false, true)
	assertRepo(2, true, false)
	assertRepo(3, false, false)
	assertRepo(4, true, false)

	// Removing the active repositories promotes the only remaining
	// selected repository, as in the live only-niuna selection change.
	repositoriesEvent("removed", "",
		repoJSON(2, "beta")+","+repoJSON(4, "delta"),
		fmt.Sprintf("promotion-%d-only-gamma", unique))
	assertRepo(2, false, true)
	assertRepo(3, true, false)
	assertRepo(4, false, true)

	// Legacy/manual inactive state with capacity available: receiving
	// PR work promotes the repository and enqueues the review.
	if _, err := pool.Exec(ctx, `
		update public.repositories set is_active = false
		where github_repo_id = $1`, repoBase+3); err != nil {
		t.Fatalf("deactivate gamma: %v", err)
	}
	resp = openPR(3, "gamma", 22, fmt.Sprintf("promotion-%d-gamma-work", unique))
	if resp["status"] != "accepted" {
		t.Fatalf("gamma PR with available capacity: %v", resp)
	}
	assertRepo(3, true, false)
	if got := jobCount(); got != 1 {
		t.Fatalf("accepted PR jobs=%d, want 1", got)
	}

	// Paid upgrade: an inactive repository beyond the free limit
	// promotes on its next PR instead of staying ignored forever.
	repositoriesEvent("added",
		repoJSON(5, "epsilon")+","+repoJSON(6, "zeta"), "",
		fmt.Sprintf("promotion-%d-add-more", unique))
	assertRepo(5, true, false)
	assertRepo(6, false, false)
	resp = openPR(6, "zeta", 23, fmt.Sprintf("promotion-%d-zeta-free", unique))
	if resp["status"] != "ignored" || resp["reason"] != "repository_inactive" {
		t.Fatalf("zeta PR on free plan: %v", resp)
	}
	if _, err := pool.Exec(ctx, `
		update public.installations set plan = 'paid'
		where github_installation_id = $1`, installationID); err != nil {
		t.Fatalf("upgrade installation to paid: %v", err)
	}
	resp = openPR(6, "zeta", 24, fmt.Sprintf("promotion-%d-zeta-paid", unique))
	if resp["status"] != "accepted" {
		t.Fatalf("zeta PR on paid plan: %v", resp)
	}
	assertRepo(6, true, false)
	if got := jobCount(); got != 2 {
		t.Fatalf("paid PR jobs=%d, want 2", got)
	}
}

type fakeInstallationRepositories struct {
	result InstallationRepositories
	err    error
	calls  int
	// onList runs during the API fetch, before the tracking
	// transaction starts, to simulate a concurrent webhook changing
	// the installation state in that gap.
	onList func()
}

func (f *fakeInstallationRepositories) ListInstallationRepositories(
	_ context.Context, _ int64,
) (InstallationRepositories, error) {
	f.calls++
	if f.onList != nil {
		f.onList()
	}
	return f.result, f.err
}

// TestIntegrationRepositorySelectionReconciliation covers the live beta
// failure after PR #9: GitHub sends an empty repositories_removed when
// repository_selection changes from all to selected, so stale active
// repositories from the all-repositories install kept the free-plan
// slots and the only selected repository stayed inactive.
func TestIntegrationRepositorySelectionReconciliation(t *testing.T) {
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
	installationID := unique % 1_000_000_000
	repoBase := installationID * 10
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(),
			`delete from public.installations where github_installation_id = $1`,
			installationID)
	})

	reconciler := &fakeInstallationRepositories{}
	handler := NewWebhookHandler(testSecret, "rexio-niuna",
		NewDBStoreWithReconciler(pool.Pool, reconciler),
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	send := func(event, delivery, body string) map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/webhooks/github", strings.NewReader(body))
		req.Header.Set("X-GitHub-Event", event)
		req.Header.Set("X-GitHub-Delivery", delivery)
		req.Header.Set("X-Hub-Signature-256", SignatureForTest(testSecret, []byte(body)))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var decoded map[string]any
		if err := json.NewDecoder(rec.Body).Decode(&decoded); err != nil {
			t.Fatalf("%s decode: %v", event, err)
		}
		if rec.Code != http.StatusAccepted {
			t.Fatalf("%s %s: status %d body %v", event, delivery, rec.Code, decoded)
		}
		return decoded
	}
	repoRef := func(n int64, name string) RepositoryRef {
		return RepositoryRef{
			ID: repoBase + n, Name: name,
			FullName: "octo-org/" + name, Private: false,
		}
	}
	repoJSON := func(n int64, name string) string {
		return fmt.Sprintf(
			`{"id":%d,"name":%q,"full_name":"octo-org/%s","private":false}`,
			repoBase+n, name, name)
	}
	assertRepo := func(n int64, wantActive, wantRemoved bool) {
		t.Helper()
		var active, removed bool
		if err := pool.QueryRow(ctx, `
			select is_active, removed_at is not null
			from public.repositories where github_repo_id = $1`,
			repoBase+n).Scan(&active, &removed); err != nil {
			t.Fatalf("load repository %d: %v", n, err)
		}
		if active != wantActive || removed != wantRemoved {
			t.Fatalf("repository %d active=%v removed=%v, want active=%v removed=%v",
				n, active, removed, wantActive, wantRemoved)
		}
	}
	assertSelection := func(want string) {
		t.Helper()
		var selection string
		if err := pool.QueryRow(ctx, `
			select coalesce(repository_selection, '')
			from public.installations where github_installation_id = $1`,
			installationID).Scan(&selection); err != nil {
			t.Fatalf("load repository selection: %v", err)
		}
		if selection != want {
			t.Fatalf("repository_selection=%q, want %q", selection, want)
		}
	}
	repositoriesEvent := func(action, selection, added, removed, delivery string) {
		t.Helper()
		body := fmt.Sprintf(`{
			"action":%q,
			"installation":{"id":%d,"repository_selection":%q,
				"account":{"id":%d,"login":"octo-org","type":"Organization"}},
			"repositories_added":[%s],"repositories_removed":[%s],
			"repository_selection":%q,
			"sender":{"id":7,"login":"octocat","type":"User"}}`,
			action, installationID, selection, installationID+1,
			added, removed, selection)
		send("installation_repositories", delivery, body)
	}

	created := fmt.Sprintf(`{
		"action":"created",
		"installation":{"id":%d,"repository_selection":"all",
			"account":{"id":%d,"login":"octo-org","type":"Organization"}},
		"repositories":[%s,%s,%s],
		"sender":{"id":7,"login":"octocat","type":"User"}}`,
		installationID, installationID+1,
		repoJSON(1, "alpha"), repoJSON(2, "beta"), repoJSON(3, "gamma"))
	send("installation", fmt.Sprintf("selection-%d-created", unique), created)
	assertSelection("all")
	assertRepo(1, true, false)
	assertRepo(2, true, false)
	assertRepo(3, false, false)

	// Live case: all -> selected with empty repositories_removed. The
	// complete selected set comes from the API, not repositories_added.
	// The webhook delta deliberately contradicts the API set (alpha
	// added, gamma removed): when reconciling, only the authoritative
	// API set may be applied, so alpha must stay removed and gamma
	// must stay active.
	reconciler.result = InstallationRepositories{
		Selection: "selected", TotalCount: 1,
		Repositories: []RepositoryRef{repoRef(3, "gamma")},
	}
	repositoriesEvent("added", "selected",
		repoJSON(1, "alpha")+","+repoJSON(3, "gamma"), repoJSON(3, "gamma"),
		fmt.Sprintf("selection-%d-all-to-selected", unique))
	if reconciler.calls != 1 {
		t.Fatalf("reconciler calls=%d, want 1", reconciler.calls)
	}
	assertSelection("selected")
	assertRepo(1, false, true)
	assertRepo(2, false, true)
	assertRepo(3, true, false)

	// Normal selected -> selected delta does not need API reconciliation.
	reconciler.err = fmt.Errorf("must not be called")
	repositoriesEvent("added", "selected", repoJSON(4, "delta"), repoJSON(3, "gamma"),
		fmt.Sprintf("selection-%d-selected-delta", unique))
	if reconciler.calls != 1 {
		t.Fatalf("selected delta reconciler calls=%d, want still 1", reconciler.calls)
	}
	assertSelection("selected")
	assertRepo(3, false, true)
	assertRepo(4, true, false)

	// Selected -> all applies the added delta and records the new
	// selection without breaking free-plan activation.
	repositoriesEvent("added", "all",
		repoJSON(5, "epsilon")+","+repoJSON(6, "zeta"), "",
		fmt.Sprintf("selection-%d-selected-to-all", unique))
	assertSelection("all")
	assertRepo(3, false, true)
	assertRepo(4, true, false)
	assertRepo(5, true, false)
	assertRepo(6, false, false)

	// Reconciliation race: while the complete selected set is being
	// fetched, a newer webhook applies a different selected set
	// (delta only). The fetched snapshot is stale, so the event must
	// be skipped instead of overwriting the newer state.
	reconciler.err = nil
	reconciler.result = InstallationRepositories{
		Selection: "selected", TotalCount: 1,
		Repositories: []RepositoryRef{repoRef(3, "gamma")},
	}
	reconciler.onList = func() {
		if _, err := pool.Exec(ctx, `
			update public.installations
			set repository_selection = 'selected'
			where github_installation_id = $1`, installationID); err != nil {
			t.Fatalf("apply newer selection during fetch: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			update public.repositories
			set is_active = false, removed_at = now()
			where github_repo_id in ($1, $2, $3)`,
			repoBase+3, repoBase+5, repoBase+6); err != nil {
			t.Fatalf("apply newer selected set during fetch: %v", err)
		}
	}
	repositoriesEvent("added", "selected", repoJSON(3, "gamma"), "",
		fmt.Sprintf("selection-%d-stale-reconcile", unique))
	reconciler.onList = nil
	if reconciler.calls != 2 {
		t.Fatalf("stale reconcile calls=%d, want 2", reconciler.calls)
	}
	assertSelection("selected")
	assertRepo(3, false, true)
	assertRepo(4, true, false)
	assertRepo(5, false, true)
	assertRepo(6, false, true)

	// Legacy unknown selection: a selected event reconciles even when
	// repositories_added and repositories_removed are both empty.
	if _, err := pool.Exec(ctx, `
		update public.installations set repository_selection = null
		where github_installation_id = $1`, installationID); err != nil {
		t.Fatalf("reset selection to unknown: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		update public.repositories
		set is_active = false
		where github_repo_id in ($1, $2)`, repoBase+4, repoBase+5); err != nil {
		t.Fatalf("deactivate delta/epsilon: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		update public.repositories
		set is_active = true, removed_at = null
		where github_repo_id in ($1, $2)`, repoBase+1, repoBase+2); err != nil {
		t.Fatalf("restore stale active repositories: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		update public.repositories set removed_at = null
		where github_repo_id = $1`, repoBase+3); err != nil {
		t.Fatalf("restore gamma: %v", err)
	}
	reconciler.err = nil
	reconciler.result = InstallationRepositories{
		Selection: "selected", TotalCount: 1,
		Repositories: []RepositoryRef{repoRef(3, "gamma")},
	}
	repositoriesEvent("added", "selected", "", "",
		fmt.Sprintf("selection-%d-unknown-to-selected", unique))
	if reconciler.calls != 3 {
		t.Fatalf("unknown selection reconciler calls=%d, want 3", reconciler.calls)
	}
	assertSelection("selected")
	assertRepo(1, false, true)
	assertRepo(2, false, true)
	assertRepo(3, true, false)

	// Legacy live installation heal on PR work: stored selection is
	// unknown and stale repositories hold both free slots, but the PR
	// payload reports selected. Reconciliation runs before enqueue.
	if _, err := pool.Exec(ctx, `
		update public.installations set repository_selection = null
		where github_installation_id = $1`, installationID); err != nil {
		t.Fatalf("reset selection to unknown for PR heal: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		update public.repositories set is_active = false
		where github_repo_id = $1`, repoBase+3); err != nil {
		t.Fatalf("deactivate gamma for PR heal: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		update public.repositories
		set is_active = true, removed_at = null
		where github_repo_id in ($1, $2)`, repoBase+1, repoBase+2); err != nil {
		t.Fatalf("restore stale active repositories for PR heal: %v", err)
	}
	pr := fmt.Sprintf(`{
		"action":"opened",
		"installation":{"id":%d,"repository_selection":"selected"},
		"repository":%s,
		"pull_request":{"number":31,"draft":false,
			"head":{"sha":"0123456789abcdef0123456789abcdef01234567"},
			"user":{"id":7,"login":"octocat","type":"User"}},
		"sender":{"id":7,"login":"octocat","type":"User"}}`,
		installationID, repoJSON(3, "gamma"))
	resp := send("pull_request", fmt.Sprintf("selection-%d-pr-heal", unique), pr)
	if resp["status"] != "accepted" {
		t.Fatalf("PR heal response: %v", resp)
	}
	if reconciler.calls != 4 {
		t.Fatalf("PR heal reconciler calls=%d, want 4", reconciler.calls)
	}
	assertSelection("selected")
	assertRepo(1, false, true)
	assertRepo(2, false, true)
	assertRepo(3, true, false)
	var jobCount int
	if err := pool.QueryRow(ctx, `
		select count(*) from public.jobs j
		join public.installations i on i.id = j.installation_id
		where i.github_installation_id = $1`, installationID).
		Scan(&jobCount); err != nil {
		t.Fatalf("count jobs: %v", err)
	}
	if jobCount != 1 {
		t.Fatalf("PR heal jobs=%d, want 1", jobCount)
	}
}
