package review

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/githubapp"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/jobs"
)

func commandJob(command, sender, event, delivery string) jobs.Job {
	payload, _ := json.Marshal(map[string]any{
		"event":                  event,
		"delivery_id":            delivery,
		"github_installation_id": 99,
		"github_repository_id":   1234,
		"repository_full_name":   "acme/widgets",
		"pr_number":              7,
		"comment_id":             9001,
		"command":                command,
		"sender_login":           sender,
	})
	return jobs.Job{ID: "job-cmd", Type: jobs.TypeCommand, Payload: payload}
}

func commandSetup(t *testing.T, gh *fakeGitHub, store *fakeStore, llms map[string]*fakeLLM) *Engine {
	t.Helper()
	if gh.pr.Number == 0 {
		gh.pr = openPR() // author "sijan"
	}
	if len(gh.files) == 0 {
		gh.files = []githubapp.PRFile{file("src/main.go", simplePatch, 3)}
	}
	if store.ctx.InstallationID == "" {
		store.ctx = baseContext()
	}
	if store.models == nil {
		box := testBox(t)
		store.models = map[string][]ModelConfig{
			"free": {modelRow(t, box, "free", "primary", "free-model", 10)},
		}
	}
	if llms == nil {
		llms = map[string]*fakeLLM{"primary": {responses: []string{
			`{"body":"Adds a cache layer.","bullets":["src/main.go: cache lookup","Risk: stale entries"]}`,
		}}}
	}
	return engineWith(t, gh, store, llms)
}

func TestCommandSummaryByAuthor(t *testing.T) {
	gh := &fakeGitHub{triggerComment: githubapp.Comment{
		ID: 9001, Body: "@rexio-niuna summary", Author: "sijan",
	}}
	store := &fakeStore{}
	fake := &fakeLLM{responses: []string{
		`{"body":"Adds a cache layer.","bullets":["src/main.go: cache lookup","Risk: stale entries"]}`,
		`{"body":"Adds a cache layer, refreshed.","bullets":["src/main.go: cache lookup"]}`,
	}}
	engine := commandSetup(t, gh, store, map[string]*fakeLLM{"primary": fake})
	job := commandJob(CommandSummary, "sijan", "issue_comment", "delivery-s1")
	if err := engine.HandleCommand(context.Background(), job); err != nil {
		t.Fatalf("handle: %v", err)
	}
	// One marker comment: created as in-progress, edited into the
	// final summary.
	if len(gh.createdBodies) != 1 || len(gh.updatedIDs) != 1 ||
		!strings.Contains(gh.createdBodies[0], "summarizing") {
		t.Fatalf("created %d updated %v bodies %v",
			len(gh.createdBodies), gh.updatedIDs, gh.createdBodies)
	}
	body := gh.existing[0].Body
	for _, want := range []string{
		commandMarker(CommandSummary), "RexiO Niuna summary",
		"Adds a cache layer.", "- src/main.go: cache lookup",
		"[RexiO Niuna](https://niuna.rexio.pro)",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("summary comment missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "free-model") || strings.Contains(body, "model:") {
		t.Fatalf("public comment exposes model:\n%s", body)
	}
	if len(store.usage) != 1 || store.usage[0] != "command_summary:delivery-s1:free-model" {
		t.Fatalf("usage = %v", store.usage)
	}
	if len(gh.permissionFor) != 0 {
		t.Fatalf("PR author must not need collaborator check: %v", gh.permissionFor)
	}

	// Same delivery again (job-ack failure retry): completed usage
	// makes it a no-op — no model call, no comment mutation, no
	// second usage event.
	if err := engine.HandleCommand(context.Background(), job); err != nil {
		t.Fatalf("handle duplicate delivery: %v", err)
	}
	if fake.calls != 1 || len(gh.createdBodies) != 1 || len(gh.updatedIDs) != 1 {
		t.Fatalf("duplicate delivery must skip: calls=%d created=%d updated=%v",
			fake.calls, len(gh.createdBodies), gh.updatedIDs)
	}
	if len(store.usage) != 1 {
		t.Fatalf("duplicate delivery usage = %v, want exactly 1", store.usage)
	}

	// A new delivery of the same command edits the marker comment in
	// place and counts as a new command.
	job2 := commandJob(CommandSummary, "sijan", "issue_comment", "delivery-s2")
	if err := engine.HandleCommand(context.Background(), job2); err != nil {
		t.Fatalf("handle repeat command: %v", err)
	}
	if len(gh.createdBodies) != 1 || len(gh.updatedIDs) != 3 {
		t.Fatalf("repeat must edit in place: created=%d updated=%v",
			len(gh.createdBodies), gh.updatedIDs)
	}
	if len(store.usage) != 2 {
		t.Fatalf("repeat command usage = %v, want 2", store.usage)
	}
}

func TestCommandExplainByCollaboratorWithQuestionAndContext(t *testing.T) {
	gh := &fakeGitHub{
		permission: "write",
		triggerComment: githubapp.Comment{
			ID: 9001, Author: "tanisha",
			Body:     "@rexio-niuna explain why is this cache safe?\nmore chat",
			Path:     "src/main.go",
			Line:     2,
			DiffHunk: "@@ -1,3 +1,3 @@\n context\n+new\n tail",
		},
	}
	store := &fakeStore{}
	fake := &fakeLLM{responses: []string{
		`{"body":"The cache is keyed by ID, so entries cannot collide.","bullets":["Impact: fewer DB reads"]}`,
	}}
	engine := commandSetup(t, gh, store, map[string]*fakeLLM{"primary": fake})
	job := commandJob(CommandExplain, "tanisha", "pull_request_review_comment", "delivery-e1")
	if err := engine.HandleCommand(context.Background(), job); err != nil {
		t.Fatalf("handle: %v", err)
	}
	if len(gh.createdBodies) != 1 || len(gh.updatedIDs) != 1 ||
		!strings.Contains(gh.existing[0].Body, commandMarker(CommandExplain)) ||
		!strings.Contains(gh.existing[0].Body, "Context: `src/main.go` line 2") {
		t.Fatalf("explain comment wrong: %v", gh.createdBodies)
	}
	if len(store.usage) != 1 || !strings.HasPrefix(store.usage[0], "command_explain:") {
		t.Fatalf("usage = %v", store.usage)
	}
	prompt := fake.messages[0].Content + fake.messages[1].Content
	for _, want := range []string{"why is this cache safe?", "src/main.go", "UNTRUSTED"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q", want)
		}
	}
	if strings.Contains(prompt, "more chat") {
		t.Fatal("only the first question line may be sent")
	}
}

func TestCommandAuthorization(t *testing.T) {
	cases := []struct {
		name       string
		comment    githubapp.Comment
		permission string
		permErr    error
		wantErr    bool
	}{
		{"non-collaborator", githubapp.Comment{Author: "mallory", Body: "@rexio-niuna summary"}, "none", nil, false},
		{"read collaborator", githubapp.Comment{Author: "reader", Body: "@rexio-niuna summary"}, "read", nil, false},
		{"bot commander", githubapp.Comment{Author: "rexio-niuna[bot]", AuthorBot: true, Body: "@rexio-niuna summary"}, "admin", nil, false},
		{"deleted user", githubapp.Comment{Author: "ghost", Body: "@rexio-niuna summary"}, "admin", nil, false},
		{"permission api error", githubapp.Comment{Author: "tanisha", Body: "@rexio-niuna summary"}, "", errors.New("github 500"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gh := &fakeGitHub{triggerComment: tc.comment, permission: tc.permission, permissionErr: tc.permErr}
			store := &fakeStore{}
			engine := commandSetup(t, gh, store, nil)
			sender := tc.comment.Author
			err := engine.HandleCommand(context.Background(),
				commandJob(CommandSummary, sender, "issue_comment", "delivery-a"))
			if tc.wantErr && err == nil {
				t.Fatal("expected retryable error")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("handle: %v", err)
			}
			authorized := tc.name == "read collaborator"
			if authorized && len(gh.createdBodies) != 1 {
				t.Fatalf("authorized collaborator got no comment")
			}
			if !authorized && (len(gh.createdBodies) != 0 || len(store.usage) != 0) {
				t.Fatalf("unauthorized must be silent, created=%v usage=%v",
					gh.createdBodies, store.usage)
			}
		})
	}

	// Sender/comment-author mismatch fails closed.
	gh := &fakeGitHub{
		permission:     "admin",
		triggerComment: githubapp.Comment{Author: "mallory", Body: "@rexio-niuna summary"},
	}
	store := &fakeStore{}
	engine := commandSetup(t, gh, store, nil)
	if err := engine.HandleCommand(context.Background(),
		commandJob(CommandSummary, "sijan", "issue_comment", "delivery-m")); err != nil {
		t.Fatalf("handle mismatch: %v", err)
	}
	if len(gh.createdBodies) != 0 {
		t.Fatal("sender mismatch must be ignored")
	}
}

func TestCommandUnknownHelp(t *testing.T) {
	gh := &fakeGitHub{triggerComment: githubapp.Comment{
		Author: "sijan", Body: "@rexio-niuna fix it",
	}}
	store := &fakeStore{}
	engine := commandSetup(t, gh, store, nil)
	if err := engine.HandleCommand(context.Background(),
		commandJob(CommandUnknown, "sijan", "issue_comment", "delivery-u1")); err != nil {
		t.Fatalf("handle: %v", err)
	}
	if len(gh.createdBodies) != 1 ||
		!strings.Contains(gh.createdBodies[0], "`@rexio-niuna review`") ||
		!strings.Contains(gh.createdBodies[0], "`@rexio-niuna explain`") ||
		!strings.Contains(gh.createdBodies[0], "`@rexio-niuna summary`") {
		t.Fatalf("help comment wrong: %v", gh.createdBodies)
	}
	if len(store.usage) != 0 {
		t.Fatalf("unknown command must not count usage: %v", store.usage)
	}
}

func TestCommandReviewForcesFullReviewSameSHA(t *testing.T) {
	box := testBox(t)
	rctx := baseContext()
	rctx.LastReviewedSHA = headSHA
	rctx.ReviewStatus = "completed"
	rctx.SummaryCommentID = 4242
	gh := &fakeGitHub{
		triggerComment: githubapp.Comment{Author: "sijan", Body: "@rexio-niuna review"},
		files:          []githubapp.PRFile{file("src/main.go", "@@ -1,3 +1,3 @@\n a\n+b\n c", 1)},
	}
	store := &fakeStore{
		ctx: rctx,
		models: map[string][]ModelConfig{
			"free": {modelRow(t, box, "free", "primary", "free-model", 10)},
		},
	}
	fake := &fakeLLM{responses: []string{
		`{"summary":"Fresh look.","findings":[{"path":"src/main.go","line":2,"severity":"warning","title":"Race","body":"Guard it."}]}`,
	}}
	engine := commandSetup(t, gh, store, map[string]*fakeLLM{"primary": fake})
	if err := engine.HandleCommand(context.Background(),
		commandJob(CommandReview, "sijan", "issue_comment", "delivery-r1")); err != nil {
		t.Fatalf("handle: %v", err)
	}
	if fake.calls != 1 || gh.inlineCount != 1 {
		t.Fatalf("force review calls=%d inline=%d", fake.calls, gh.inlineCount)
	}
	if len(gh.createdBodies) != 0 || len(gh.updatedIDs) != 2 ||
		gh.updatedIDs[0] != 4242 || gh.updatedIDs[1] != 4242 {
		t.Fatalf("status comment must edit in place: created=%d updated=%v",
			len(gh.createdBodies), gh.updatedIDs)
	}
	if store.usageKind != "command_review" {
		t.Fatalf("usage kind = %q, want command_review", store.usageKind)
	}
	if gh.checkDone != "success" {
		t.Fatalf("check = %q", gh.checkDone)
	}
}

func TestCommandStateHandling(t *testing.T) {
	// Draft: review replies with status, no usage; summary still works.
	draft := openPR()
	draft.Draft = true
	gh := &fakeGitHub{
		pr:             draft,
		triggerComment: githubapp.Comment{Author: "sijan", Body: "@rexio-niuna review"},
	}
	store := &fakeStore{}
	engine := commandSetup(t, gh, store, nil)
	if err := engine.HandleCommand(context.Background(),
		commandJob(CommandReview, "sijan", "issue_comment", "delivery-d1")); err != nil {
		t.Fatalf("draft review: %v", err)
	}
	if len(gh.createdBodies) != 1 ||
		!strings.Contains(gh.createdBodies[0], "still a draft") ||
		len(store.usage) != 0 || store.usageKind != "" {
		t.Fatalf("draft review status wrong: %v usage=%v", gh.createdBodies, store.usage)
	}
	gh.triggerComment.Body = "@rexio-niuna summary"
	if err := engine.HandleCommand(context.Background(),
		commandJob(CommandSummary, "sijan", "issue_comment", "delivery-d2")); err != nil {
		t.Fatalf("draft summary: %v", err)
	}
	if len(store.usage) != 1 {
		t.Fatalf("draft summary should count usage: %v", store.usage)
	}

	// Closed: brief status, no usage, no model call.
	closed := openPR()
	closed.State = "closed"
	gh = &fakeGitHub{
		pr:             closed,
		triggerComment: githubapp.Comment{Author: "sijan", Body: "@rexio-niuna summary"},
	}
	store = &fakeStore{}
	fake := &fakeLLM{}
	engine = commandSetup(t, gh, store, map[string]*fakeLLM{"primary": fake})
	if err := engine.HandleCommand(context.Background(),
		commandJob(CommandSummary, "sijan", "issue_comment", "delivery-c1")); err != nil {
		t.Fatalf("closed summary: %v", err)
	}
	if fake.calls != 0 || len(store.usage) != 0 ||
		len(gh.createdBodies) != 1 ||
		!strings.Contains(gh.createdBodies[0], "is closed") {
		t.Fatalf("closed handling wrong: calls=%d usage=%v bodies=%v",
			fake.calls, store.usage, gh.createdBodies)
	}
}

func TestCommandModelRepairAndFallback(t *testing.T) {
	box := testBox(t)
	gh := &fakeGitHub{triggerComment: githubapp.Comment{
		Author: "sijan", Body: "@rexio-niuna summary",
	}}
	store := &fakeStore{
		ctx: baseContext(),
		models: map[string][]ModelConfig{
			"free": {
				modelRow(t, box, "free", "primary", "model-a", 10),
				modelRow(t, box, "free", "backup", "model-b", 20),
			},
		},
	}
	primary := &fakeLLM{responses: []string{"not json", "still not json"}}
	backup := &fakeLLM{responses: []string{
		`{"body":"From backup.","bullets":[]}`,
	}}
	engine := commandSetup(t, gh, store, map[string]*fakeLLM{
		"primary": primary, "backup": backup,
	})
	if err := engine.HandleCommand(context.Background(),
		commandJob(CommandSummary, "sijan", "issue_comment", "delivery-f1")); err != nil {
		t.Fatalf("handle: %v", err)
	}
	if primary.calls != 2 || backup.calls != 1 {
		t.Fatalf("repair+fallback calls primary=%d backup=%d", primary.calls, backup.calls)
	}
	if len(store.usage) != 1 || !strings.HasSuffix(store.usage[0], ":model-b") {
		t.Fatalf("usage model = %v", store.usage)
	}
	if strings.Contains(gh.createdBodies[0], "model-b") {
		t.Fatal("public comment exposes fallback model")
	}
}

func TestCommandBanglaSummary(t *testing.T) {
	rctx := baseContext()
	rctx.Language = "bn"
	gh := &fakeGitHub{triggerComment: githubapp.Comment{
		Author: "sijan", Body: "@rexio-niuna summary",
	}}
	store := &fakeStore{ctx: rctx}
	fake := &fakeLLM{responses: []string{
		`{"body":"এই PR-এ cache যোগ করা হয়েছে।","bullets":["src/main.go: cache lookup"]}`,
	}}
	engine := commandSetup(t, gh, store, map[string]*fakeLLM{"primary": fake})
	if err := engine.HandleCommand(context.Background(),
		commandJob(CommandSummary, "sijan", "issue_comment", "delivery-b1")); err != nil {
		t.Fatalf("handle: %v", err)
	}
	body := gh.existing[0].Body
	if !strings.Contains(body, "cache যোগ") ||
		!strings.Contains(body, "enable করা থাকলেই") ||
		!strings.Contains(body, "[RexiO Niuna](https://niuna.rexio.pro)") {
		t.Fatalf("bangla summary wrong:\n%s", body)
	}
	if !strings.Contains(fake.messages[0].Content, "Bangla") {
		t.Fatal("prompt must request Bangla")
	}
}

func TestCommandDescribeFinalizeFailureRetryDoesNotRepeatWork(t *testing.T) {
	gh := &fakeGitHub{triggerComment: githubapp.Comment{
		Author: "sijan", Body: "@rexio-niuna summary",
	}}
	store := &fakeStore{finalizeErrOnce: errors.New("db unavailable")}
	fake := &fakeLLM{responses: []string{
		`{"body":"Adds a cache layer.","bullets":[]}`,
	}}
	engine := commandSetup(t, gh, store, map[string]*fakeLLM{"primary": fake})
	job := commandJob(CommandSummary, "sijan", "issue_comment", "delivery-fin1")
	if err := engine.HandleCommand(context.Background(), job); err == nil {
		t.Fatal("finalize failure must return an error for job retry")
	}
	if fake.calls != 1 || len(gh.createdBodies) != 1 || len(store.usage) != 0 {
		t.Fatalf("after finalize failure calls=%d created=%d usage=%v",
			fake.calls, len(gh.createdBodies), store.usage)
	}
	// Retry finds the delivery marker and only finalizes usage.
	if err := engine.HandleCommand(context.Background(), job); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if fake.calls != 1 || len(gh.createdBodies) != 1 || len(gh.updatedIDs) != 1 {
		t.Fatalf("retry repeated work: calls=%d created=%d updated=%v",
			fake.calls, len(gh.createdBodies), gh.updatedIDs)
	}
	if len(store.usage) != 1 {
		t.Fatalf("usage after retry = %v, want exactly 1", store.usage)
	}
}

func TestCommandDescribeModelFailureThenRetryCountsOnce(t *testing.T) {
	gh := &fakeGitHub{triggerComment: githubapp.Comment{
		Author: "sijan", Body: "@rexio-niuna explain",
	}}
	store := &fakeStore{}
	fake := &fakeLLM{err: errors.New("provider down")}
	engine := commandSetup(t, gh, store, map[string]*fakeLLM{"primary": fake})
	job := commandJob(CommandExplain, "sijan", "issue_comment", "delivery-mf1")
	if err := engine.HandleCommand(context.Background(), job); err == nil {
		t.Fatal("model failure must return an error for job retry")
	}
	// The progress comment flips to the failed banner; usage does
	// not count for the failed command.
	if len(gh.createdBodies) != 1 || len(store.usage) != 0 ||
		!strings.Contains(gh.existing[0].Body, "could not finish") {
		t.Fatalf("failed command state wrong: created=%v usage=%v body=%v",
			gh.createdBodies, store.usage, gh.existing)
	}
	fake.err = nil
	fake.responses = []string{`{"body":"Explained.","bullets":[]}`}
	if err := engine.HandleCommand(context.Background(), job); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if len(gh.createdBodies) != 1 || len(store.usage) != 1 ||
		!strings.Contains(gh.existing[0].Body, "Explained.") {
		t.Fatalf("after retry created=%d usage=%v body=%v, want 1/1 explained",
			len(gh.createdBodies), store.usage, gh.existing)
	}
}

func TestCommandReviewMarkCompletedFailureRetryDoesNotRerun(t *testing.T) {
	box := testBox(t)
	rctx := baseContext()
	rctx.SummaryCommentID = 4242
	gh := &fakeGitHub{
		triggerComment: githubapp.Comment{Author: "sijan", Body: "@rexio-niuna review"},
		files:          []githubapp.PRFile{file("src/main.go", "@@ -1,3 +1,3 @@\n a\n+b\n c", 1)},
		existing: []githubapp.Comment{
			{ID: 4242, Body: "old summary", Author: "rexio-niuna[bot]", AuthorBot: true},
		},
	}
	store := &fakeStore{
		ctx:                  rctx,
		markCompletedErrOnce: errors.New("db unavailable"),
		models: map[string][]ModelConfig{
			"free": {modelRow(t, box, "free", "primary", "free-model", 10)},
		},
	}
	fake := &fakeLLM{responses: []string{
		`{"summary":"Fresh look.","findings":[{"path":"src/main.go","line":2,"severity":"warning","title":"Race","body":"Guard it."}]}`,
	}}
	engine := commandSetup(t, gh, store, map[string]*fakeLLM{"primary": fake})
	job := commandJob(CommandReview, "sijan", "issue_comment", "delivery-rc1")
	if err := engine.HandleCommand(context.Background(), job); err == nil {
		t.Fatal("MarkCompleted failure must return an error for job retry")
	}
	if fake.calls != 1 || gh.inlineCount != 1 || len(store.usage) != 0 {
		t.Fatalf("after failure calls=%d inline=%d usage=%v",
			fake.calls, gh.inlineCount, store.usage)
	}
	updated := len(gh.updatedIDs)
	// Retry finalizes from the summary delivery marker only.
	if err := engine.HandleCommand(context.Background(), job); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if fake.calls != 1 || gh.inlineCount != 1 || len(gh.updatedIDs) != updated {
		t.Fatalf("retry reran review: calls=%d inline=%d updated=%v",
			fake.calls, gh.inlineCount, gh.updatedIDs)
	}
	if len(store.usage) != 1 || len(store.completed) != 1 {
		t.Fatalf("usage=%v completed=%v, want exactly 1 each",
			store.usage, store.completed)
	}
	// A further duplicate delivery is a completed no-op.
	if err := engine.HandleCommand(context.Background(), job); err != nil {
		t.Fatalf("duplicate delivery: %v", err)
	}
	if fake.calls != 1 || len(store.usage) != 1 {
		t.Fatalf("duplicate delivery reran: calls=%d usage=%v", fake.calls, store.usage)
	}
}

func TestCommandCompletedDeliverySkipsBeforeGitHub(t *testing.T) {
	gh := &fakeGitHub{
		prErr:          errors.New("github must not be called"),
		triggerComment: githubapp.Comment{Author: "sijan", Body: "@rexio-niuna summary"},
	}
	store := &fakeStore{usageStatus: map[string]string{
		"delivery-done": UsageCompleted,
	}}
	engine := commandSetup(t, gh, store, nil)
	if err := engine.HandleCommand(context.Background(),
		commandJob(CommandSummary, "sijan", "issue_comment", "delivery-done")); err != nil {
		t.Fatalf("completed delivery must skip cleanly: %v", err)
	}
	if len(gh.createdBodies) != 0 || len(store.usage) != 0 {
		t.Fatalf("completed delivery had side effects: created=%v usage=%v",
			gh.createdBodies, store.usage)
	}
}

func TestCommandHeldClaimHasNoSideEffects(t *testing.T) {
	gh := &fakeGitHub{triggerComment: githubapp.Comment{
		Author: "sijan", Body: "@rexio-niuna summary",
	}}
	store := &fakeStore{
		usageStatus: map[string]string{"delivery-held": UsagePending},
		claimToken:  map[string]string{"delivery-held": "other-owner"},
		claimExpiry: map[string]time.Time{
			"delivery-held": time.Now().Add(UsageClaimLease),
		},
	}
	fake := &fakeLLM{responses: []string{
		`{"body":"Adds a cache layer.","bullets":["src/main.go: cache lookup"]}`,
	}}
	engine := commandSetup(t, gh, store, map[string]*fakeLLM{"primary": fake})
	job := commandJob(CommandSummary, "sijan", "issue_comment", "delivery-held")
	err := engine.HandleCommand(context.Background(), job)
	if !errors.Is(err, ErrUsageClaimHeld) {
		t.Fatalf("held claim err = %v, want ErrUsageClaimHeld", err)
	}
	if fake.calls != 0 || len(gh.createdBodies) != 0 ||
		len(gh.updatedIDs) != 0 || len(store.usage) != 0 {
		t.Fatalf("held claim had side effects: calls=%d created=%v updated=%v usage=%v",
			fake.calls, gh.createdBodies, gh.updatedIDs, store.usage)
	}
	// Once the lease expires, the retry takes over and executes once.
	store.claimExpiry["delivery-held"] = time.Now().Add(-time.Second)
	if err := engine.HandleCommand(context.Background(), job); err != nil {
		t.Fatalf("expired-lease takeover: %v", err)
	}
	if fake.calls != 1 || len(gh.createdBodies) != 1 || len(store.usage) != 1 {
		t.Fatalf("takeover execution: calls=%d created=%d usage=%v",
			fake.calls, len(gh.createdBodies), store.usage)
	}
}

func TestCommandHelpAndStatusRetryDoNotSpam(t *testing.T) {
	gh := &fakeGitHub{triggerComment: githubapp.Comment{
		Author: "sijan", Body: "@rexio-niuna fix it",
	}}
	store := &fakeStore{}
	engine := commandSetup(t, gh, store, nil)
	job := commandJob(CommandUnknown, "sijan", "issue_comment", "delivery-h1")
	for i := 0; i < 2; i++ {
		if err := engine.HandleCommand(context.Background(), job); err != nil {
			t.Fatalf("help %d: %v", i, err)
		}
	}
	if len(gh.createdBodies) != 1 || len(gh.updatedIDs) != 0 || len(store.usage) != 0 {
		t.Fatalf("help retry spammed: created=%d updated=%v usage=%v",
			len(gh.createdBodies), gh.updatedIDs, store.usage)
	}

	closed := openPR()
	closed.State = "closed"
	gh = &fakeGitHub{
		pr:             closed,
		triggerComment: githubapp.Comment{Author: "sijan", Body: "@rexio-niuna summary"},
	}
	store = &fakeStore{}
	engine = commandSetup(t, gh, store, nil)
	job = commandJob(CommandSummary, "sijan", "issue_comment", "delivery-st1")
	for i := 0; i < 2; i++ {
		if err := engine.HandleCommand(context.Background(), job); err != nil {
			t.Fatalf("status %d: %v", i, err)
		}
	}
	if len(gh.createdBodies) != 1 || len(gh.updatedIDs) != 0 || len(store.usage) != 0 {
		t.Fatalf("status retry spammed: created=%d updated=%v usage=%v",
			len(gh.createdBodies), gh.updatedIDs, store.usage)
	}
}

func TestParseCommandResultAndQuestion(t *testing.T) {
	result, err := ParseCommandResult("prose {\"body\":\" ok \",\"bullets\":[\" a \",\"\"]} tail")
	if err != nil || result.Body != "ok" || len(result.Bullets) != 1 {
		t.Fatalf("parse = %+v, %v", result, err)
	}
	if _, err := ParseCommandResult(`{"body":"","bullets":[]}`); err == nil {
		t.Fatal("empty body must fail")
	}
	if got := explainQuestion(CommandExplain, "@rexio-niuna explain why?\nsecond line"); got != "why?" {
		t.Fatalf("question = %q", got)
	}
	if got := explainQuestion(CommandSummary, "@rexio-niuna summary please"); got != "" {
		t.Fatalf("summary extra text must be ignored, got %q", got)
	}
}
