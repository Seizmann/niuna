package review

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/githubapp"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/jobs"
)

// autonomyPR is an open same-repo PR (not a fork).
func autonomyPR() githubapp.PullRequest {
	pr := openPR()
	pr.HeadRef = "feat/cache"
	pr.HeadRepoFullName = "acme/widgets"
	pr.BaseRepoFullName = "acme/widgets"
	return pr
}

func paidContext() Context {
	rctx := baseContext()
	rctx.Plan = "paid"
	return rctx
}

func autonomyEngine(t *testing.T, gh *fakeGitHub, store *fakeStore, responses ...string) *Engine {
	t.Helper()
	box := testBox(t)
	if store.models == nil {
		store.models = map[string][]ModelConfig{
			"free": {modelRow(t, box, "free", "primary", "free-model", 10)},
			"paid": {modelRow(t, box, "paid", "primary", "paid-model", 10)},
		}
	}
	fake := &fakeLLM{responses: responses}
	return engineWith(t, gh, store, map[string]*fakeLLM{"primary": fake})
}

const warningFinding = `{"summary":"Adds caching.","findings":[{"path":"src/main.go","line":2,"severity":"warning","title":"Race","body":"Guard the map."}]}`
const cleanReview = `{"summary":"Looks good.","findings":[]}`
const suggestionOnly = `{"summary":"Minor.","findings":[{"path":"src/main.go","line":2,"severity":"suggestion","title":"Naming","body":"Rename it."}]}`

func TestAutonomyGatesDefaultOffAndPlanGating(t *testing.T) {
	rctx := paidContext()
	clean := FindingCounts{}
	dirty := FindingCounts{Warning: 1}
	// Defaults: every toggle off, nothing runs.
	if shouldAutoApprove(rctx, clean) || shouldAutoMerge(rctx, headSHA) ||
		shouldAutoFix(rctx, dirty, false) {
		t.Fatal("autonomy must default to off")
	}
	rctx.AutoApprove = true
	rctx.AutoMerge = true
	rctx.AutoFix = true
	rctx.LastReviewedSHA = headSHA
	rctx.ReviewStatus = "completed"
	if !shouldAutoApprove(rctx, clean) {
		t.Fatal("paid + toggle + clean must approve")
	}
	if shouldAutoApprove(rctx, dirty) {
		t.Fatal("warning findings must block auto-approve")
	}
	if !shouldAutoMerge(rctx, headSHA) {
		t.Fatal("paid + toggle + clean counts for head must merge-gate pass")
	}
	if shouldAutoMerge(rctx, "other-sha") {
		t.Fatal("stale counts for another head must block auto-merge")
	}
	// Free plan: approve/merge never, fix yes.
	rctx.Plan = "free"
	if shouldAutoApprove(rctx, clean) || shouldAutoMerge(rctx, headSHA) {
		t.Fatal("auto-approve/auto-merge are Pro only")
	}
	if !shouldAutoFix(rctx, dirty, false) {
		t.Fatal("auto-fix is available on Free")
	}
	// Suggestion-only does not auto-fix; suppressed (Niuna's own
	// commit) never auto-fixes; cap blocks.
	if shouldAutoFix(rctx, FindingCounts{Suggestion: 2}, false) {
		t.Fatal("suggestion-only review must not auto-fix")
	}
	if shouldAutoFix(rctx, dirty, true) {
		t.Fatal("suppressed review must not auto-fix (loop prevention)")
	}
	rctx.FixAttempts = MaxFixAttempts
	if shouldAutoFix(rctx, dirty, false) {
		t.Fatal("fix attempt cap must block auto-fix")
	}
	// Blocked/disabled stops everything.
	rctx.FixAttempts = 0
	rctx.InstallationStatus = "blocked"
	if shouldAutoFix(rctx, dirty, false) {
		t.Fatal("blocked installation must not auto-fix")
	}
	rctx.InstallationStatus = "active"
	rctx.RepoEnabled = false
	rctx.Plan = "paid"
	if shouldAutoApprove(rctx, clean) {
		t.Fatal("disabled repository must not auto-approve")
	}
}

func TestAutoApproveAfterCleanReviewPaidOnly(t *testing.T) {
	for _, tc := range []struct {
		name        string
		plan        string
		response    string
		wantApprove int
	}{
		{"paid clean approves", "paid", cleanReview, 1},
		{"paid suggestion-only approves", "paid", suggestionOnly, 1},
		{"free clean never approves", "free", cleanReview, 0},
		{"paid warning never approves", "paid", warningFinding, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rctx := baseContext()
			rctx.Plan = tc.plan
			rctx.AutoApprove = true
			gh := &fakeGitHub{
				pr:    autonomyPR(),
				files: []githubapp.PRFile{file("src/main.go", "@@ -1,3 +1,3 @@\n a\n+b\n c", 1)},
			}
			store := &fakeStore{ctx: rctx}
			engine := autonomyEngine(t, gh, store, tc.response)
			if err := engine.Handle(context.Background(),
				reviewJob(jobs.TypeAutoReview)); err != nil {
				t.Fatalf("handle: %v", err)
			}
			if gh.approvals != tc.wantApprove {
				t.Fatalf("approvals = %d, want %d", gh.approvals, tc.wantApprove)
			}
			if store.lastCounts == nil {
				t.Fatal("finding counts must be recorded for autonomy")
			}
		})
	}
}

func TestAutoFixEnqueuedAfterFindingsNotWhenSuppressedOrFork(t *testing.T) {
	run := func(t *testing.T, mutate func(*Context, *githubapp.PullRequest), suppress bool) *fakeStore {
		t.Helper()
		rctx := baseContext() // free plan: auto-fix allowed
		rctx.AutoFix = true
		pr := autonomyPR()
		if mutate != nil {
			mutate(&rctx, &pr)
		}
		gh := &fakeGitHub{
			pr:    pr,
			files: []githubapp.PRFile{file("src/main.go", "@@ -1,3 +1,3 @@\n a\n+b\n c", 1)},
		}
		store := &fakeStore{ctx: rctx}
		engine := autonomyEngine(t, gh, store, warningFinding)
		job := reviewJob(jobs.TypeAutoReview)
		if suppress {
			var payload map[string]any
			_ = json.Unmarshal(job.Payload, &payload)
			payload["suppress_auto_fix"] = true
			job.Payload, _ = json.Marshal(payload)
		}
		if err := engine.Handle(context.Background(), job); err != nil {
			t.Fatalf("handle: %v", err)
		}
		return store
	}

	store := run(t, nil, false)
	if len(store.enqueued) != 1 ||
		store.enqueued[0].jobType != jobs.TypeAutonomyFix {
		t.Fatalf("expected one autonomy_fix job, got %+v", store.enqueued)
	}
	if store.enqueued[0].payload["trigger"] != "auto" ||
		store.enqueued[0].payload["head_sha"] != headSHA {
		t.Fatalf("fix payload wrong: %+v", store.enqueued[0].payload)
	}
	if store := run(t, nil, true); len(store.enqueued) != 0 {
		t.Fatal("Niuna fix-commit review must not enqueue auto-fix")
	}
	fork := func(_ *Context, pr *githubapp.PullRequest) {
		pr.HeadRepoFullName = "sijan/widgets"
		pr.HeadRepoFork = true
	}
	if store := run(t, fork, false); len(store.enqueued) != 0 {
		t.Fatal("fork PR must not enqueue auto-fix")
	}
	atCap := func(rctx *Context, _ *githubapp.PullRequest) {
		rctx.FixAttempts = MaxFixAttempts
	}
	if store := run(t, atCap, false); len(store.enqueued) != 0 {
		t.Fatal("attempt cap must not enqueue auto-fix")
	}
}

func mergeReadyContext() Context {
	rctx := paidContext()
	rctx.AutoMerge = true
	rctx.LastReviewedSHA = headSHA
	rctx.ReviewStatus = "completed"
	return rctx
}

func TestEvaluateMergeMatrix(t *testing.T) {
	approved := []githubapp.PRReview{
		{State: "APPROVED", Author: "sijan", CommitID: headSHA},
	}
	cases := []struct {
		name      string
		mutate    func(*Context, *fakeGitHub, *githubapp.PullRequest)
		wantMerge int
	}{
		{"all conditions merge", func(_ *Context, gh *fakeGitHub, _ *githubapp.PullRequest) {
			gh.reviews = approved
			gh.combinedStatus = githubapp.CombinedStatus{State: "success", Total: 1}
			gh.checkRuns = []githubapp.CheckRunStatus{
				{Name: "CI", Status: "completed", Conclusion: "success"},
				{Name: "RexiO Niuna", Status: "completed", Conclusion: "neutral", AppSlug: "rexio-niuna"},
			}
		}, 1},
		{"no checks at all merges", func(_ *Context, gh *fakeGitHub, _ *githubapp.PullRequest) {
			gh.reviews = approved
		}, 1},
		{"niuna approval counts", func(_ *Context, gh *fakeGitHub, _ *githubapp.PullRequest) {
			gh.reviews = []githubapp.PRReview{
				{State: "APPROVED", Author: "rexio-niuna[bot]", AuthorBot: true, CommitID: headSHA},
			}
		}, 1},
		{"no approval waits", func(_ *Context, gh *fakeGitHub, _ *githubapp.PullRequest) {}, 0},
		{"changes requested blocks", func(_ *Context, gh *fakeGitHub, _ *githubapp.PullRequest) {
			gh.reviews = append(approved, githubapp.PRReview{
				State: "CHANGES_REQUESTED", Author: "tanisha",
			})
		}, 0},
		{"dismissed approval waits", func(_ *Context, gh *fakeGitHub, _ *githubapp.PullRequest) {
			gh.reviews = append(approved, githubapp.PRReview{
				State: "DISMISSED", Author: "sijan",
			})
		}, 0},
		{"failing check waits", func(_ *Context, gh *fakeGitHub, _ *githubapp.PullRequest) {
			gh.reviews = approved
			gh.checkRuns = []githubapp.CheckRunStatus{
				{Name: "CI", Status: "completed", Conclusion: "failure"},
			}
		}, 0},
		{"pending check waits", func(_ *Context, gh *fakeGitHub, _ *githubapp.PullRequest) {
			gh.reviews = approved
			gh.checkRuns = []githubapp.CheckRunStatus{
				{Name: "CI", Status: "in_progress"},
			}
		}, 0},
		{"legacy success does not mask failing check run", func(_ *Context, gh *fakeGitHub, _ *githubapp.PullRequest) {
			gh.reviews = approved
			gh.combinedStatus = githubapp.CombinedStatus{State: "success", Total: 1}
			gh.checkRuns = []githubapp.CheckRunStatus{
				{Name: "CI", Status: "completed", Conclusion: "failure"},
			}
		}, 0},
		{"impostor niuna-named check still counts", func(_ *Context, gh *fakeGitHub, _ *githubapp.PullRequest) {
			gh.reviews = approved
			gh.checkRuns = []githubapp.CheckRunStatus{
				{Name: "RexiO Niuna", Status: "completed", Conclusion: "failure", AppSlug: "some-other-app"},
			}
		}, 0},
		{"failing legacy status waits", func(_ *Context, gh *fakeGitHub, _ *githubapp.PullRequest) {
			gh.reviews = approved
			gh.combinedStatus = githubapp.CombinedStatus{State: "failure", Total: 2}
		}, 0},
		{"unreadable legacy status fails closed", func(_ *Context, gh *fakeGitHub, _ *githubapp.PullRequest) {
			gh.reviews = approved
			gh.combinedErr = &githubapp.APIError{StatusCode: 403, Op: "get combined status"}
		}, 0},
		{"warning counts block", func(rctx *Context, gh *fakeGitHub, _ *githubapp.PullRequest) {
			rctx.WarningCount = 1
			gh.reviews = approved
		}, 0},
		{"free plan blocks", func(rctx *Context, gh *fakeGitHub, _ *githubapp.PullRequest) {
			rctx.Plan = "free"
			gh.reviews = approved
		}, 0},
		{"toggle off blocks", func(rctx *Context, gh *fakeGitHub, _ *githubapp.PullRequest) {
			rctx.AutoMerge = false
			gh.reviews = approved
		}, 0},
		{"draft blocks", func(_ *Context, gh *fakeGitHub, pr *githubapp.PullRequest) {
			pr.Draft = true
			gh.reviews = approved
		}, 0},
		{"bot PR blocks", func(_ *Context, gh *fakeGitHub, pr *githubapp.PullRequest) {
			pr.AuthorBot = true
			gh.reviews = approved
		}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rctx := mergeReadyContext()
			gh := &fakeGitHub{}
			pr := autonomyPR()
			tc.mutate(&rctx, gh, &pr)
			store := &fakeStore{ctx: rctx}
			engine := autonomyEngine(t, gh, store)
			merged, err := engine.evaluateMerge(context.Background(), rctx, pr)
			if err != nil {
				t.Fatalf("evaluateMerge: %v", err)
			}
			if gh.merges != tc.wantMerge || merged != (tc.wantMerge == 1) {
				t.Fatalf("merges=%d merged=%v, want %d", gh.merges, merged, tc.wantMerge)
			}
		})
	}
}

func TestEvaluateMergeRefusalCommentsOnce(t *testing.T) {
	rctx := mergeReadyContext()
	gh := &fakeGitHub{
		reviews:  []githubapp.PRReview{{State: "APPROVED", Author: "sijan"}},
		mergeErr: &githubapp.APIError{StatusCode: 405, Op: "merge pull request", Message: "not mergeable"},
	}
	store := &fakeStore{ctx: rctx}
	engine := autonomyEngine(t, gh, store)
	pr := autonomyPR()
	for i := 0; i < 2; i++ {
		merged, err := engine.evaluateMerge(context.Background(), rctx, pr)
		if err != nil || merged {
			t.Fatalf("refusal must be a silent no-op: merged=%v err=%v", merged, err)
		}
	}
	refusals := 0
	for _, body := range gh.createdBodies {
		if strings.Contains(body, "merge-refused") {
			refusals++
		}
	}
	if refusals != 1 {
		t.Fatalf("refusal comment posted %d times, want exactly 1", refusals)
	}
}

func TestHandleAutonomyMergeResolvesStatusEventByHeadSHA(t *testing.T) {
	rctx := mergeReadyContext()
	gh := &fakeGitHub{
		pr:      autonomyPR(),
		reviews: []githubapp.PRReview{{State: "APPROVED", Author: "sijan"}},
		openPRs: []githubapp.PullRequest{autonomyPR()},
	}
	store := &fakeStore{ctx: rctx}
	engine := autonomyEngine(t, gh, store)
	payload, _ := json.Marshal(map[string]any{
		"event": "status", "delivery_id": "d-status",
		"github_installation_id": 99, "github_repository_id": 1234,
		"repository_full_name": "acme/widgets", "pr_number": 0,
		"head_sha": headSHA,
	})
	job := jobs.Job{ID: "job-merge", Type: jobs.TypeAutonomyMerge, Payload: payload}
	if err := engine.HandleAutonomyMerge(context.Background(), job); err != nil {
		t.Fatalf("handle merge watcher: %v", err)
	}
	if gh.merges != 1 {
		t.Fatalf("merges = %d, want 1", gh.merges)
	}
}

// --- fix flow ---------------------------------------------------------------

const fixResponse = `{"summary":"Guarded the shared map with a mutex.","edits":[{"path":"src/main.go","content":"package main\n\n// fixed\n"}]}`

func fixSetup(t *testing.T, rctx Context, responses ...string) (*Engine, *fakeGitHub, *fakeStore) {
	t.Helper()
	gh := &fakeGitHub{
		pr:    autonomyPR(),
		files: []githubapp.PRFile{file("src/main.go", "@@ -1,3 +1,3 @@\n a\n+b\n c", 1)},
		rules: map[string]string{"src/main.go": "package main\n\n// buggy\n"},
	}
	store := &fakeStore{ctx: rctx}
	return autonomyEngine(t, gh, store, responses...), gh, store
}

func fixJobPayload(delivery string) jobPayload {
	return jobPayload{
		DeliveryID: delivery, GitHubInstallationID: 99,
		GitHubRepositoryID: 1234, RepositoryFullName: "acme/widgets",
		PRNumber: 7, HeadSHA: headSHA, Trigger: "auto",
	}
}

func TestRunFixCommitsOnceAndCountsUsage(t *testing.T) {
	rctx := baseContext() // free plan
	rctx.AutoFix = true
	engine, gh, store := fixSetup(t, rctx, fixResponse)
	payload := fixJobPayload("delivery-1:auto-fix")
	if err := engine.runFix(context.Background(), payload, rctx,
		autonomyPR(), "auto"); err != nil {
		t.Fatalf("runFix: %v", err)
	}
	if gh.refBranch != "feat/cache" || gh.refSHA != "fixcommit123" {
		t.Fatalf("ref update = %q %q", gh.refBranch, gh.refSHA)
	}
	if len(gh.commitParents) != 1 || gh.commitParents[0] != headSHA {
		t.Fatalf("commit parents = %v, want evaluated head", gh.commitParents)
	}
	if !strings.HasPrefix(gh.commitMessage, "fix: apply RexiO Niuna auto-fix") {
		t.Fatalf("commit message = %q", gh.commitMessage)
	}
	if store.ctx.FixAttempts != 1 || store.fixSHA != "fixcommit123" {
		t.Fatalf("attempts=%d fixSHA=%q", store.ctx.FixAttempts, store.fixSHA)
	}
	if len(store.usage) != 1 ||
		!strings.HasPrefix(store.usage[0], "auto_fix:delivery-1:auto-fix:") {
		t.Fatalf("usage = %v, want one auto_fix", store.usage)
	}
	// Retry of the same delivery: summary marker recovery, no
	// second commit or usage count.
	if err := engine.runFix(context.Background(), payload, store.ctx,
		autonomyPR(), "auto"); err != nil {
		t.Fatalf("runFix retry: %v", err)
	}
	if len(store.usage) != 1 || store.ctx.FixAttempts != 1 {
		t.Fatalf("retry double-counted: usage=%v attempts=%d",
			store.usage, store.ctx.FixAttempts)
	}
}

func TestRunFixCommandToggleOffForkCapAndPermission(t *testing.T) {
	// Toggle off: status comment, no usage, no commit.
	rctx := baseContext()
	engine, gh, store := fixSetup(t, rctx, fixResponse)
	if err := engine.runFix(context.Background(),
		fixJobPayload("d-cmd-1"), rctx, autonomyPR(), "command"); err != nil {
		t.Fatalf("runFix toggle off: %v", err)
	}
	if len(store.usage) != 0 || gh.refSHA != "" ||
		len(gh.createdBodies) != 1 ||
		!strings.Contains(gh.createdBodies[0], "Auto-fix is not enabled") {
		t.Fatalf("toggle off: usage=%v ref=%q bodies=%v",
			store.usage, gh.refSHA, gh.createdBodies)
	}

	// Fork: never pushes.
	rctx.AutoFix = true
	engine, gh, store = fixSetup(t, rctx, fixResponse)
	fork := autonomyPR()
	fork.HeadRepoFullName = "sijan/widgets"
	fork.HeadRepoFork = true
	if err := engine.runFix(context.Background(),
		fixJobPayload("d-cmd-2"), rctx, fork, "command"); err != nil {
		t.Fatalf("runFix fork: %v", err)
	}
	if len(store.usage) != 0 || gh.refSHA != "" {
		t.Fatalf("fork fix must not commit or count: usage=%v ref=%q",
			store.usage, gh.refSHA)
	}

	// Cap: no commit, one explanation.
	rctx.FixAttempts = MaxFixAttempts
	engine, gh, store = fixSetup(t, rctx, fixResponse)
	if err := engine.runFix(context.Background(),
		fixJobPayload("d-auto-cap"), rctx, autonomyPR(), "auto"); err != nil {
		t.Fatalf("runFix cap: %v", err)
	}
	if gh.refSHA != "" || len(store.usage) != 0 {
		t.Fatal("cap must block the fix commit and usage")
	}

	// Permission denied (403 on blob): one comment, no usage, no
	// error (permanent skip, no retry storm).
	rctx.FixAttempts = 0
	engine, gh, store = fixSetup(t, rctx, fixResponse)
	gh.blobErr = &githubapp.APIError{StatusCode: 403, Op: "create blob"}
	if err := engine.runFix(context.Background(),
		fixJobPayload("d-auto-perm"), rctx, autonomyPR(), "auto"); err != nil {
		t.Fatalf("runFix permission: %v", err)
	}
	if len(store.usage) != 0 {
		t.Fatalf("permission failure must not count usage: %v", store.usage)
	}
	// The fixing status comment is edited into the permission
	// explanation — one comment total, never a second one.
	permissionComments := 0
	for _, body := range gh.summaryBodies {
		if strings.Contains(body, "fix-permission") {
			permissionComments++
		}
	}
	if permissionComments != 1 || len(gh.createdBodies) != 1 {
		t.Fatalf("permission explanations = %d created = %d, want 1/1",
			permissionComments, len(gh.createdBodies))
	}
	// A second attempt edits the same status comment again instead
	// of posting a new permission comment.
	engine2, gh2, _ := fixSetup(t, rctx, fixResponse)
	gh2.blobErr = gh.blobErr
	gh2.existing = gh.existing
	if err := engine2.runFix(context.Background(),
		fixJobPayload("d-auto-perm-2"), rctx, autonomyPR(), "auto"); err != nil {
		t.Fatalf("runFix permission again: %v", err)
	}
	if len(gh2.createdBodies) != 0 {
		t.Fatalf("permission comment repeated: %v", gh2.createdBodies)
	}
}

func TestValidateFixEditsBounds(t *testing.T) {
	eligible := map[string]string{
		"src/main.go":              "old",
		".github/workflows/ci.yml": "old",
		".env":                     "old",
		"src/big.go":               "old",
	}
	edits := []fixEdit{
		{Path: "src/main.go", Content: "new"},
		{Path: "src/main.go", Content: "duplicate"},
		{Path: ".github/workflows/ci.yml", Content: "evil"},
		{Path: ".env", Content: "evil"},
		{Path: "not/in/diff.go", Content: "evil"},
		{Path: "src/big.go", Content: strings.Repeat("x", MaxFixFileBytes+1)},
		{Path: "../escape.go", Content: "evil"},
	}
	valid := validateFixEdits(edits, eligible)
	if len(valid) != 1 || valid[0].Path != "src/main.go" {
		t.Fatalf("valid edits = %+v, want only src/main.go", valid)
	}
	if fixPathAllowed(".github/workflows/ci.yml") || fixPathAllowed("a/.env.local") ||
		fixPathAllowed("key.pem") || !fixPathAllowed("src/main.go") {
		t.Fatal("fixPathAllowed boundaries wrong")
	}
}

func TestFixCommandThroughHandleCommand(t *testing.T) {
	rctx := baseContext()
	rctx.AutoFix = true
	gh := &fakeGitHub{
		pr: autonomyPR(),
		triggerComment: githubapp.Comment{
			ID: 9001, Body: "@rexio-niuna fix", Author: "sijan",
		},
		files: []githubapp.PRFile{file("src/main.go", "@@ -1,3 +1,3 @@\n a\n+b\n c", 1)},
		rules: map[string]string{"src/main.go": "package main\n\n// buggy\n"},
	}
	store := &fakeStore{ctx: rctx}
	engine := autonomyEngine(t, gh, store, fixResponse)
	if err := engine.HandleCommand(context.Background(),
		commandJob(CommandFix, "sijan", "issue_comment", "d-fix-cmd")); err != nil {
		t.Fatalf("handle fix command: %v", err)
	}
	if gh.refSHA != "fixcommit123" {
		t.Fatalf("fix command did not commit: ref=%q", gh.refSHA)
	}
	if len(store.usage) != 1 ||
		!strings.HasPrefix(store.usage[0], "command_fix:d-fix-cmd:") {
		t.Fatalf("usage = %v, want one command_fix", store.usage)
	}

	// Unauthorized commander: silently ignored, no commit or usage.
	gh2 := &fakeGitHub{
		pr: autonomyPR(),
		triggerComment: githubapp.Comment{
			ID: 9001, Body: "@rexio-niuna fix", Author: "stranger",
		},
		permission: "none",
	}
	store2 := &fakeStore{ctx: rctx}
	engine2 := autonomyEngine(t, gh2, store2, fixResponse)
	if err := engine2.HandleCommand(context.Background(),
		commandJob(CommandFix, "stranger", "issue_comment", "d-fix-stranger")); err != nil {
		t.Fatalf("handle unauthorized fix: %v", err)
	}
	if gh2.refSHA != "" || len(store2.usage) != 0 {
		t.Fatal("unauthorized fix command must do nothing")
	}
}

func TestHelpCommentListsFixCommand(t *testing.T) {
	body := RenderHelpComment("en", headSHA, "free", "d1")
	if !strings.Contains(body, "@rexio-niuna fix") {
		t.Fatalf("help must list fix command:\n%s", body)
	}
}
