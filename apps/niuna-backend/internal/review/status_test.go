package review

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/githubapp"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/jobs"
)

func TestBannerMarkdownStates(t *testing.T) {
	for state, file := range map[string]string{
		BannerHeader:       "niuna-banner.svg",
		StatusReviewing:    "niuna-status-reviewing.svg",
		StatusFixing:       "niuna-status-fixing.svg",
		StatusReviewed:     "niuna-status-done.svg",
		StatusFixed:        "niuna-status-done.svg",
		StatusApproved:     "niuna-status-done.svg",
		StatusMerged:       "niuna-status-done.svg",
		StatusFailed:       "niuna-status-failed.svg",
		StatusMergeRefused: "niuna-status-failed.svg",
	} {
		banner := BannerMarkdown(state, 640)
		want := "https://raw.githubusercontent.com/Seizmann/niuna/main/assets/" + file
		if !strings.Contains(banner, want) ||
			!strings.Contains(banner, `href="https://niuna.rexio.pro"`) ||
			!strings.Contains(banner, `alt="Niuna.`) ||
			!strings.Contains(banner, `width="640"`) {
			t.Fatalf("banner for %q wrong: %s", state, banner)
		}
	}
}

// Every public Niuna comment header carries the animated banner:
// summary, command output/help/status/progress, limit comments,
// inline findings, and the in-progress/failed/fixed status states.
func TestEveryCommentRendererCarriesBanner(t *testing.T) {
	limitErr := &LimitReachedError{
		Plan: "free", Limit: 50,
		CycleStart: time.Now(), CycleEnd: time.Now().Add(24 * time.Hour),
	}
	bodies := map[string]string{
		"summary": RenderSummary(SummaryInput{
			Language: "en", HeadSHA: headSHA, Plan: "free",
			Result: Result{Summary: "ok"},
		}),
		"reviewing": RenderStatusComment(StatusCommentInput{
			State: StatusReviewing, HeadSHA: headSHA, Plan: "free",
		}),
		"fixing": RenderStatusComment(StatusCommentInput{
			State: StatusFixing, HeadSHA: headSHA, Plan: "free",
		}),
		"failed": RenderStatusComment(StatusCommentInput{
			State: StatusFailed, HeadSHA: headSHA, Plan: "free",
		}),
		"fixed": RenderFixedComment("en", "acme/widgets", "feat/cache",
			"fixcommit123", "Fixed.", []string{"src/main.go"}, 1, "d1", "free"),
		"command summary": RenderCommandComment(CommandCommentInput{
			Command: CommandSummary, HeadSHA: headSHA, Plan: "free",
			Result: CommandResult{Body: "ok"},
		}),
		"command explain": RenderCommandComment(CommandCommentInput{
			Command: CommandExplain, HeadSHA: headSHA, Plan: "free",
			Result: CommandResult{Body: "ok"},
		}),
		"command progress": RenderCommandProgressComment(
			CommandSummary, "en", headSHA, "free"),
		"help": RenderHelpComment("en", headSHA, "free", "d1"),
		"command status": RenderCommandStatusComment(
			"en", CommandReview, openPR(), "free", "d1"),
		"usage limit": RenderUsageLimitComment("en", limitErr),
		"repo limit":  RenderRepoLimitComment("en"),
	}
	for name, body := range bodies {
		if !strings.Contains(body, bannerBaseURL) {
			t.Fatalf("%s comment has no banner header:\n%s", name, body)
		}
		if strings.Contains(body, "model:") {
			t.Fatalf("%s comment exposes a model name/ID:\n%s", name, body)
		}
	}
	inline := InlineComments([]Finding{{
		Path: "a.go", Line: 1, Severity: SeverityWarning,
		Title: "Race", Body: "Guard it.",
	}}, "en")
	if len(inline) != 1 || !strings.Contains(inline[0].Body, bannerBaseURL) {
		t.Fatalf("inline comment has no banner header: %+v", inline)
	}
	// In-progress bodies must never carry a delivery marker: recovery
	// would mistake them for final output and finalize usage.
	for _, name := range []string{"reviewing", "fixing", "failed", "command progress"} {
		if strings.Contains(bodies[name], "rexio-niuna:delivery:") {
			t.Fatalf("%s body carries a delivery marker:\n%s", name, bodies[name])
		}
	}
}

// The full lifecycle on ONE comment: reviewing -> reviewed -> fixing
// (announced at enqueue) -> fixing (fix job starts) -> fixed ->
// reviewing -> reviewed, with exactly one comment ever created.
func TestStatusCommentLifecycleReviewFixRereview(t *testing.T) {
	box := testBox(t)
	rctx := baseContext()
	rctx.AutoFix = true
	gh := &fakeGitHub{
		pr:    autonomyPR(),
		files: []githubapp.PRFile{file("src/main.go", "@@ -1,3 +1,3 @@\n a\n+b\n c", 1)},
		rules: map[string]string{"src/main.go": "package main\n\n// buggy\n"},
	}
	store := &fakeStore{
		ctx: rctx,
		models: map[string][]ModelConfig{
			"free": {modelRow(t, box, "free", "primary", "free-model", 10)},
		},
	}
	fake := &fakeLLM{responses: []string{warningFinding, fixResponse, cleanReview}}
	engine := engineWith(t, gh, store, map[string]*fakeLLM{"primary": fake})

	// Reviewing status must be posted before the model is called.
	reviewingBeforeModel := false
	fake.onComplete = func() {
		if len(gh.createdBodies) == 1 &&
			strings.Contains(gh.createdBodies[0], "review in progress") {
			reviewingBeforeModel = true
		}
		fake.onComplete = nil
	}
	if err := engine.Handle(context.Background(),
		reviewJob(jobs.TypeAutoReview)); err != nil {
		t.Fatalf("handle review: %v", err)
	}
	if !reviewingBeforeModel {
		t.Fatal("reviewing status was not posted before the model call")
	}
	if len(store.enqueued) != 1 {
		t.Fatalf("auto-fix not enqueued: %+v", store.enqueued)
	}

	// Fixing status must be posted before the fix model call.
	fixingBeforeModel := false
	fake.onComplete = func() {
		last := gh.summaryBodies[len(gh.summaryBodies)-1]
		if strings.Contains(last, "fix in progress") {
			fixingBeforeModel = true
		}
		fake.onComplete = nil
	}
	if err := engine.runFix(context.Background(),
		fixJobPayload("delivery-1:auto-fix"), store.ctx,
		autonomyPR(), "auto"); err != nil {
		t.Fatalf("runFix: %v", err)
	}
	if !fixingBeforeModel {
		t.Fatal("fixing status was not posted before the fix model call")
	}

	// Re-review of the fixed head flips the same comment again.
	store.ctx.LastReviewedSHA = headSHA
	store.ctx.ReviewStatus = "completed"
	gh.pr.HeadSHA = "fixcommit1234567890fixcommit1234567890ab"
	gh.compareFiles = gh.files
	payload, _ := json.Marshal(map[string]any{
		"delivery_id":            "delivery-2",
		"github_installation_id": 99,
		"github_repository_id":   1234,
		"repository_full_name":   "acme/widgets",
		"pr_number":              7,
		"head_sha":               gh.pr.HeadSHA,
		"suppress_auto_fix":      true,
	})
	job := jobs.Job{ID: "job-2", Type: jobs.TypeIncrementalReview, Payload: payload}
	if err := engine.Handle(context.Background(), job); err != nil {
		t.Fatalf("handle re-review: %v", err)
	}

	if len(gh.createdBodies) != 1 {
		t.Fatalf("created %d comments, want exactly 1 status comment: %v",
			len(gh.createdBodies), gh.createdBodies)
	}
	transitions := []string{
		"review in progress", // reviewing (created)
		"RexiO Niuna review", // reviewed
		"fix in progress",    // fixing announced at enqueue
		"fix in progress",    // fixing re-posted by the fix job
		"fix complete",       // fixed, with commit link + attempt
		"review in progress", // re-review
		"RexiO Niuna review", // reviewed again
	}
	if len(gh.summaryBodies) != len(transitions) {
		t.Fatalf("transitions = %d, want %d: %v",
			len(gh.summaryBodies), len(transitions), gh.summaryBodies)
	}
	for i, want := range transitions {
		if !strings.Contains(gh.summaryBodies[i], want) {
			t.Fatalf("transition %d missing %q:\n%s", i, want, gh.summaryBodies[i])
		}
		if !strings.Contains(gh.summaryBodies[i], statusMarker) {
			t.Fatalf("transition %d missing status marker:\n%s", i, gh.summaryBodies[i])
		}
	}
	fixed := gh.summaryBodies[4]
	for _, want := range []string{
		"https://github.com/acme/widgets/commit/fixcommit123",
		"attempt 1 of 3", "src/main.go", "niuna-status-done.svg",
	} {
		if !strings.Contains(fixed, want) {
			t.Fatalf("fixed comment missing %q:\n%s", want, fixed)
		}
	}
	if store.statusCommentID == 0 || store.statusState != StatusReviewed {
		t.Fatalf("stored status = id %d state %q, want recorded/reviewed",
			store.statusCommentID, store.statusState)
	}
}

// Adoption: a status comment whose ID was never recorded is found by
// marker; a legacy summary comment is adopted by heading; a deleted
// status comment is recreated and the new ID recorded.
func TestStatusCommentAdoptionAndRecreate(t *testing.T) {
	rctx := baseContext()
	body := RenderStatusComment(StatusCommentInput{
		State: StatusReviewing, HeadSHA: headSHA, Plan: "free",
	})

	t.Run("marker adoption", func(t *testing.T) {
		gh := &fakeGitHub{existing: []githubapp.Comment{
			{ID: 777, Body: statusMarker + "\nold", AuthorBot: true},
		}}
		store := &fakeStore{ctx: rctx}
		engine := &Engine{GitHub: gh, Store: store}
		id, err := engine.upsertStatusComment(context.Background(), rctx,
			99, "acme/widgets", 7, headSHA, StatusReviewing, body, true)
		if err != nil || id != 777 || len(gh.createdBodies) != 0 {
			t.Fatalf("id=%d err=%v created=%d, want adopted 777",
				id, err, len(gh.createdBodies))
		}
		if store.statusCommentID != 777 {
			t.Fatalf("adopted ID not recorded: %d", store.statusCommentID)
		}
	})

	t.Run("legacy summary adoption", func(t *testing.T) {
		gh := &fakeGitHub{existing: []githubapp.Comment{
			{ID: 888, Body: "## 🐾 RexiO Niuna review\n\nold findings", AuthorBot: true},
			{ID: 889, Body: commandMarker(CommandSummary) + "\n## RexiO Niuna summary", AuthorBot: true},
		}}
		store := &fakeStore{ctx: rctx}
		engine := &Engine{GitHub: gh, Store: store}
		id, err := engine.upsertStatusComment(context.Background(), rctx,
			99, "acme/widgets", 7, headSHA, StatusReviewing, body, true)
		if err != nil || id != 888 || len(gh.createdBodies) != 0 {
			t.Fatalf("id=%d err=%v created=%d, want adopted legacy 888",
				id, err, len(gh.createdBodies))
		}
	})

	t.Run("deleted comment recreated", func(t *testing.T) {
		gh := &fakeGitHub{
			existing: []githubapp.Comment{
				{ID: 4242, Body: statusMarker + "\nold", AuthorBot: true},
			},
			deletedIDs:    map[int64]bool{4242: true},
			nextCommentID: 9999,
		}
		store := &fakeStore{ctx: rctx, statusCommentID: 4242}
		engine := &Engine{GitHub: gh, Store: store}
		id, err := engine.upsertStatusComment(context.Background(), rctx,
			99, "acme/widgets", 7, headSHA, StatusReviewing, body, true)
		if err != nil || id == 4242 || len(gh.createdBodies) != 1 {
			t.Fatalf("id=%d err=%v created=%d, want one recreated comment",
				id, err, len(gh.createdBodies))
		}
		if store.statusCommentID != id {
			t.Fatalf("new ID not recorded: stored %d, created %d",
				store.statusCommentID, id)
		}
	})
}

// Concurrent triggers racing to post the status comment create
// exactly one; the database claim serializes create-or-edit.
func TestStatusCommentConcurrentTriggersCreateOnce(t *testing.T) {
	rctx := baseContext()
	gh := &fakeGitHub{}
	store := &fakeStore{ctx: rctx}
	engine := &Engine{GitHub: gh, Store: store}
	body := RenderStatusComment(StatusCommentInput{
		State: StatusReviewing, HeadSHA: headSHA, Plan: "free",
	})
	const triggers = 8
	var wg sync.WaitGroup
	errs := make([]error, triggers)
	for i := 0; i < triggers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = engine.upsertStatusComment(context.Background(),
				rctx, 99, "acme/widgets", 7, headSHA,
				StatusReviewing, body, true)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("trigger %d: %v", i, err)
		}
	}
	if len(gh.createdBodies) != 1 {
		t.Fatalf("created %d status comments, want exactly 1",
			len(gh.createdBodies))
	}
}

// A held claim dedupes in-progress posts: the holder is already
// posting the same state, so the second trigger skips silently.
func TestStatusCommentHeldClaimSkipsInProgress(t *testing.T) {
	rctx := baseContext()
	gh := &fakeGitHub{pr: autonomyPR()}
	store := &fakeStore{ctx: rctx}
	engine := &Engine{GitHub: gh, Store: store}
	claim, err := store.ClaimStatusComment(context.Background(), rctx,
		7, headSHA, StatusReviewing)
	if err != nil || claim.Held {
		t.Fatalf("claim = %+v, %v", claim, err)
	}
	engine.postReviewingStatus(context.Background(), rctx, 99,
		"acme/widgets", autonomyPR())
	if len(gh.createdBodies) != 0 {
		t.Fatalf("held claim must dedupe in-progress post: %v", gh.createdBodies)
	}
	// A non-waiting upsert reports the held claim explicitly.
	_, err = engine.upsertStatusComment(context.Background(), rctx, 99,
		"acme/widgets", 7, headSHA, StatusReviewing, "body", false)
	if !errors.Is(err, ErrStatusCommentHeld) {
		t.Fatalf("err = %v, want ErrStatusCommentHeld", err)
	}
	if err := store.ReleaseStatusClaim(context.Background(), rctx, 7,
		claim.Token); err != nil {
		t.Fatalf("release: %v", err)
	}
	engine.postReviewingStatus(context.Background(), rctx, 99,
		"acme/widgets", autonomyPR())
	if len(gh.createdBodies) != 1 {
		t.Fatalf("after release the status must post: %v", gh.createdBodies)
	}
}

// Fix outcomes that commit nothing still edit the fixing comment
// with the explanation — never silent, never a second comment, and
// no usage counted.
func TestFixOutcomesEditStatusComment(t *testing.T) {
	rctx := baseContext()
	rctx.AutoFix = true

	t.Run("no safe fix", func(t *testing.T) {
		engine, gh, store := fixSetup(t, rctx,
			`{"summary":"Nothing safe.","edits":[]}`)
		if err := engine.runFix(context.Background(),
			fixJobPayload("d-nosafe"), rctx, autonomyPR(), "auto"); err != nil {
			t.Fatalf("runFix: %v", err)
		}
		if len(gh.createdBodies) != 1 || len(store.usage) != 0 {
			t.Fatalf("created=%d usage=%v, want 1/0",
				len(gh.createdBodies), store.usage)
		}
		if !strings.Contains(gh.createdBodies[0], "fix in progress") ||
			!strings.Contains(gh.existing[0].Body, "could fix safely") {
			t.Fatalf("outcome not on status comment: %v", gh.summaryBodies)
		}
	})

	t.Run("model failure", func(t *testing.T) {
		_, gh, store := fixSetup(t, rctx)
		// Force a provider failure through an engine whose model
		// always fails.
		box := testBox(t)
		store.models = map[string][]ModelConfig{
			"free": {modelRow(t, box, "free", "primary", "free-model", 10)},
		}
		engine := engineWith(t, gh, store, map[string]*fakeLLM{
			"primary": {err: errors.New("provider down")},
		})
		if err := engine.runFix(context.Background(),
			fixJobPayload("d-modelfail"), rctx, autonomyPR(), "auto"); err == nil {
			t.Fatal("model failure must return an error for job retry")
		}
		if len(gh.createdBodies) != 1 || len(store.usage) != 0 ||
			!strings.Contains(gh.existing[0].Body, "could not complete") {
			t.Fatalf("failed fix state wrong: created=%d usage=%v body=%v",
				len(gh.createdBodies), store.usage, gh.existing)
		}
	})
}

// Approve and merge outcomes land as a status line on the reviewed
// summary comment, deduped per head, without clobbering the summary.
func TestApproveMergeStatusLine(t *testing.T) {
	rctx := paidContext()
	rctx.AutoApprove = true
	rctx.AutoMerge = true
	rctx.LastReviewedSHA = headSHA
	rctx.ReviewStatus = "completed"
	summary := RenderSummary(SummaryInput{
		Language: "en", HeadSHA: headSHA, Plan: "paid",
		Result: Result{Summary: "Looks good."},
	})
	gh := &fakeGitHub{
		pr: autonomyPR(),
		existing: []githubapp.Comment{
			{ID: 4242, Body: summary, AuthorBot: true},
		},
		combinedStatus: githubapp.CombinedStatus{State: "success", Total: 1},
	}
	store := &fakeStore{ctx: rctx, statusCommentID: 4242}
	engine := autonomyEngine(t, gh, store)

	if err := engine.approvePR(context.Background(), rctx, autonomyPR()); err != nil {
		t.Fatalf("approvePR: %v", err)
	}
	if gh.approvals != 1 || len(gh.approvalBodies) != 1 ||
		!strings.Contains(gh.approvalBodies[0], bannerBaseURL) {
		t.Fatalf("approval body missing banner: %v", gh.approvalBodies)
	}
	body := gh.existing[0].Body
	if !strings.Contains(body, "Looks good.") ||
		!strings.Contains(body, "Approved by") {
		t.Fatalf("approve status line missing or summary clobbered:\n%s", body)
	}
	// Re-approving the same head neither re-approves nor duplicates
	// the status line.
	if err := engine.approvePR(context.Background(), rctx, autonomyPR()); err != nil {
		t.Fatalf("approvePR again: %v", err)
	}
	if gh.approvals != 1 ||
		strings.Count(gh.existing[0].Body, "Approved by") != 1 {
		t.Fatalf("approve dedupe failed: approvals=%d body:\n%s",
			gh.approvals, gh.existing[0].Body)
	}

	merged, err := engine.evaluateMerge(context.Background(), rctx, autonomyPR())
	if err != nil || !merged || gh.merges != 1 {
		t.Fatalf("evaluateMerge merged=%v merges=%d err=%v", merged, gh.merges, err)
	}
	body = gh.existing[0].Body
	if !strings.Contains(body, "Looks good.") ||
		!strings.Contains(body, "Merged by") ||
		strings.Contains(body, "Approved by") {
		t.Fatalf("merge status line must replace approve line, keep summary:\n%s", body)
	}
	if len(gh.createdBodies) != 0 {
		t.Fatalf("status lines must edit, not create: %v", gh.createdBodies)
	}
}

// The committed banner assets are valid XML, SMIL-animated, free of
// scripts/external references, and small.
func TestBannerAssetsValidSMIL(t *testing.T) {
	for _, file := range []string{
		"niuna-banner.svg",
		"niuna-status-reviewing.svg",
		"niuna-status-fixing.svg",
		"niuna-status-done.svg",
		"niuna-status-failed.svg",
	} {
		path := filepath.Join("..", "..", "..", "..", "assets", file)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		if len(raw) > 100_000 {
			t.Fatalf("%s is %d bytes, want < 100KB", file, len(raw))
		}
		var doc struct {
			XMLName xml.Name `xml:"svg"`
		}
		if err := xml.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("%s is not valid XML: %v", file, err)
		}
		text := string(raw)
		if !strings.Contains(text, "<animate") {
			t.Fatalf("%s has no SMIL animation", file)
		}
		for _, banned := range []string{
			"<script", "href=", "xlink:href", "@import", "url(http",
		} {
			if strings.Contains(text, banned) {
				t.Fatalf("%s contains banned external/script reference %q", file, banned)
			}
		}
		// The only http reference allowed is the SVG namespace.
		if strings.Count(text, "http") != 1 ||
			!strings.Contains(text, `xmlns="http://www.w3.org/2000/svg"`) {
			t.Fatalf("%s references an external URL", file)
		}
		for _, want := range []string{"Niuna", "#06100C", "#10B981"} {
			if !strings.Contains(text, want) {
				t.Fatalf("%s missing brand element %q", file, want)
			}
		}
	}
}

// A stale auto-fix job whose announced head has moved must not
// overwrite the newer head's status state (Niuna review, PR #34).
func TestStaleAnnouncedFixDoesNotOverwriteNewerHead(t *testing.T) {
	rctx := baseContext()
	rctx.AutoFix = true
	rctx.StatusState = StatusFixing
	rctx.StatusHeadSHA = "1111111111111111111111111111111111111111"
	engine, gh, store := fixSetup(t, rctx, fixResponse)
	store.statusState = StatusReviewed
	store.statusHeadSHA = headSHA
	payload := fixJobPayload("d-stale")
	payload.HeadSHA = rctx.StatusHeadSHA
	if err := engine.runFix(context.Background(), payload, rctx,
		autonomyPR(), "auto"); err != nil {
		t.Fatalf("runFix stale: %v", err)
	}
	if len(gh.createdBodies) != 0 || len(gh.summaryBodies) != 0 ||
		gh.refSHA != "" || len(store.usage) != 0 {
		t.Fatalf("stale fix must stay silent: created=%v bodies=%v ref=%q usage=%v",
			gh.createdBodies, gh.summaryBodies, gh.refSHA, store.usage)
	}
	// The outcome guard also refuses to overwrite a newer state
	// directly.
	if err := engine.fixOutcome(context.Background(), rctx, autonomyPR(),
		"head-moved", StatusFailed, "stale outcome"); err != nil {
		t.Fatalf("fixOutcome stale: %v", err)
	}
	if len(gh.summaryBodies) != 0 {
		t.Fatalf("fixOutcome overwrote newer state: %v", gh.summaryBodies)
	}
}

// A newer fix announced for a different head also owns the comment:
// a stale outcome must not overwrite its fixing banner.
func TestFixOutcomeSkipsNewerFixingHead(t *testing.T) {
	rctx := baseContext()
	rctx.AutoFix = true
	engine, gh, store := fixSetup(t, rctx, fixResponse)
	store.statusState = StatusFixing
	store.statusHeadSHA = "2222222222222222222222222222222222222222"
	if err := engine.fixOutcome(context.Background(), rctx, autonomyPR(),
		"no-safe-fix", StatusReviewed, "stale outcome"); err != nil {
		t.Fatalf("fixOutcome: %v", err)
	}
	if len(gh.summaryBodies) != 0 {
		t.Fatalf("fixOutcome overwrote newer fixing banner: %v", gh.summaryBodies)
	}
}
