package review

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/githubapp"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/jobs"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/llm"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/secretbox"
)

// --- fakes -----------------------------------------------------------------

type fakeGitHub struct {
	mu            sync.Mutex
	pr            githubapp.PullRequest
	prErr         error
	files         []githubapp.PRFile
	compareFiles  []githubapp.PRFile
	compareErr    error
	rules         map[string]string
	reviewErr     error
	summaryBodies []string
	updatedIDs    []int64
	inlineCount   int
	inlineBodies  []string
	checkCreated  bool
	checkDone     string // conclusion
	checkTitle    string
	checkSummary  string
	nextCommentID int64
	// command fakes
	triggerComment githubapp.Comment
	commentErr     error
	permission     string
	permissionErr  error
	permissionFor  []string
	existing       []githubapp.Comment
	createdBodies  []string
	// autonomy fakes
	reviews        []githubapp.PRReview
	approvals      int
	approveErr     error
	combinedStatus githubapp.CombinedStatus
	combinedErr    error
	checkRuns      []githubapp.CheckRunStatus
	merges         int
	mergeErr       error
	openPRs        []githubapp.PullRequest
	blobErr        error
	refErr         error
	refBranch      string
	refSHA         string
	commitMessage  string
	commitParents  []string
	treeEntries    []githubapp.TreeEntry
	blobContents   []string
	// deletedIDs simulates comments deleted on GitHub: updating one
	// returns 404, and it disappears from listings.
	deletedIDs     map[int64]bool
	approvalBodies []string
}

func (f *fakeGitHub) GetPullRequest(context.Context, int64, string, int) (githubapp.PullRequest, error) {
	return f.pr, f.prErr
}
func (f *fakeGitHub) ListPullRequestFiles(context.Context, int64, string, int) ([]githubapp.PRFile, error) {
	return f.files, nil
}
func (f *fakeGitHub) CompareFiles(context.Context, int64, string, string, string) ([]githubapp.PRFile, error) {
	return f.compareFiles, f.compareErr
}
func (f *fakeGitHub) GetFileContent(_ context.Context, _ int64, _, path, _ string, _ int) (string, bool, error) {
	content, ok := f.rules[path]
	return content, ok, nil
}
func (f *fakeGitHub) CreateIssueComment(_ context.Context, _ int64, _ string, _ int, body string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.summaryBodies = append(f.summaryBodies, body)
	f.createdBodies = append(f.createdBodies, body)
	if f.nextCommentID == 0 {
		f.nextCommentID = 4242
	}
	id := f.nextCommentID
	f.nextCommentID++
	f.existing = append(f.existing, githubapp.Comment{
		ID: id, Body: body, Author: "rexio-niuna[bot]", AuthorBot: true,
	})
	return id, nil
}
func (f *fakeGitHub) UpdateIssueComment(_ context.Context, _ int64, _ string, commentID int64, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deletedIDs[commentID] {
		return &githubapp.APIError{StatusCode: 404, Message: "Not Found", Op: "update comment"}
	}
	f.updatedIDs = append(f.updatedIDs, commentID)
	f.summaryBodies = append(f.summaryBodies, body)
	for i := range f.existing {
		if f.existing[i].ID == commentID {
			f.existing[i].Body = body
		}
	}
	return nil
}
func (f *fakeGitHub) GetIssueComment(_ context.Context, _ int64, _ string, commentID int64) (githubapp.Comment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deletedIDs[commentID] {
		return githubapp.Comment{}, &githubapp.APIError{StatusCode: 404, Message: "Not Found", Op: "get comment"}
	}
	for _, existing := range f.existing {
		if existing.ID == commentID {
			return existing, nil
		}
	}
	return f.triggerComment, f.commentErr
}
func (f *fakeGitHub) GetReviewComment(context.Context, int64, string, int64) (githubapp.Comment, error) {
	return f.triggerComment, f.commentErr
}
func (f *fakeGitHub) ListIssueComments(context.Context, int64, string, int) ([]githubapp.Comment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var visible []githubapp.Comment
	for _, existing := range f.existing {
		if !f.deletedIDs[existing.ID] {
			visible = append(visible, existing)
		}
	}
	return visible, nil
}
func (f *fakeGitHub) RepositoryPermission(_ context.Context, _ int64, _, username string) (string, error) {
	f.permissionFor = append(f.permissionFor, username)
	if f.permission == "" {
		return "none", f.permissionErr
	}
	return f.permission, f.permissionErr
}
func (f *fakeGitHub) CreateReview(_ context.Context, _ int64, _ string, _ int, _ string, comments []githubapp.InlineComment) error {
	f.inlineCount += len(comments)
	for _, comment := range comments {
		f.inlineBodies = append(f.inlineBodies, comment.Body)
	}
	return f.reviewErr
}
func (f *fakeGitHub) CreateCheckRun(context.Context, int64, string, string) (githubapp.CheckRun, error) {
	f.checkCreated = true
	return githubapp.CheckRun{ID: 55}, nil
}
func (f *fakeGitHub) CompleteCheckRun(_ context.Context, _ int64, _ string, _ int64, conclusion, title, summary string) error {
	f.checkDone = conclusion
	f.checkTitle = title
	f.checkSummary = summary
	return nil
}
func (f *fakeGitHub) CreateApprovalReview(_ context.Context, _ int64, _ string, _ int, commitSHA, body string) error {
	if f.approveErr != nil {
		return f.approveErr
	}
	f.approvals++
	f.approvalBodies = append(f.approvalBodies, body)
	f.reviews = append(f.reviews, githubapp.PRReview{
		State: "APPROVED", CommitID: commitSHA,
		Author: "rexio-niuna[bot]", AuthorBot: true,
	})
	return nil
}
func (f *fakeGitHub) ListPullRequestReviews(context.Context, int64, string, int) ([]githubapp.PRReview, error) {
	return f.reviews, nil
}
func (f *fakeGitHub) GetCombinedStatus(context.Context, int64, string, string) (githubapp.CombinedStatus, error) {
	return f.combinedStatus, f.combinedErr
}
func (f *fakeGitHub) ListCheckRuns(context.Context, int64, string, string) ([]githubapp.CheckRunStatus, error) {
	return f.checkRuns, nil
}
func (f *fakeGitHub) MergePullRequest(_ context.Context, _ int64, _ string, _ int, _, method string) (githubapp.MergeResult, error) {
	if f.mergeErr != nil {
		return githubapp.MergeResult{}, f.mergeErr
	}
	if method != "squash" {
		return githubapp.MergeResult{}, fmt.Errorf("merge method %q, want squash", method)
	}
	f.merges++
	return githubapp.MergeResult{SHA: "merge-sha", Merged: true}, nil
}
func (f *fakeGitHub) ListOpenPullRequests(context.Context, int64, string) ([]githubapp.PullRequest, error) {
	return f.openPRs, nil
}
func (f *fakeGitHub) GetCommitTreeSHA(context.Context, int64, string, string) (string, error) {
	return "tree-base", nil
}
func (f *fakeGitHub) CreateBlob(_ context.Context, _ int64, _, content string) (string, error) {
	if f.blobErr != nil {
		return "", f.blobErr
	}
	f.blobContents = append(f.blobContents, content)
	return fmt.Sprintf("blob-%d", len(f.blobContents)), nil
}
func (f *fakeGitHub) CreateTree(_ context.Context, _ int64, _, _ string, entries []githubapp.TreeEntry) (string, error) {
	f.treeEntries = entries
	return "tree-new", nil
}
func (f *fakeGitHub) CreateCommit(_ context.Context, _ int64, _, message, _ string, parents []string) (string, error) {
	f.commitMessage = message
	f.commitParents = parents
	return "fixcommit123", nil
}
func (f *fakeGitHub) UpdateBranchRef(_ context.Context, _ int64, _, branch, sha string) error {
	if f.refErr != nil {
		return f.refErr
	}
	f.refBranch = branch
	f.refSHA = sha
	return nil
}

type fakeStore struct {
	ctx       Context
	models    map[string][]ModelConfig
	completed []string // model names
	usageKind string
	usage     []string // finalized only: "kind:delivery:model"
	skipped   bool
	failed    bool
	loadCalls int
	// usage claim state by delivery ID, mirroring usage_events.status.
	usageStatus map[string]string
	usageModel  map[string]string
	claimToken  map[string]string
	claimExpiry map[string]time.Time
	claimSeq    int
	// one-shot failure injection for partial-failure retry tests.
	finalizeErrOnce      error
	markCompletedErrOnce error
	// claimLimitErr, when set, makes ClaimUsage fail with it for
	// deliveries that do not already hold a pending claim.
	claimLimitErr error
	// autonomy fakes
	enqueued   []enqueuedJob
	audits     []string
	lastCounts *FindingCounts
	fixSHA     string
	// status comment claim state, mirroring reviews.status_*.
	statusMu        sync.Mutex
	statusCommentID int64
	statusState     string
	statusHeadSHA   string
	statusToken     string
	statusExpiry    time.Time
	statusSeq       int
}

type enqueuedJob struct {
	jobType string
	payload map[string]any
	dedupe  string
}

func (f *fakeStore) LoadContext(context.Context, int64, int64, int) (Context, error) {
	f.statusMu.Lock()
	defer f.statusMu.Unlock()
	ctx := f.ctx
	if f.statusCommentID > 0 {
		ctx.SummaryCommentID = f.statusCommentID
		ctx.StatusCommentID = f.statusCommentID
	}
	if f.statusState != "" {
		ctx.StatusState = f.statusState
	}
	if f.statusHeadSHA != "" {
		ctx.StatusHeadSHA = f.statusHeadSHA
	}
	return ctx, nil
}

func (f *fakeStore) ClaimStatusComment(_ context.Context, c Context, _ int, headSHA, state string) (StatusClaim, error) {
	f.statusMu.Lock()
	defer f.statusMu.Unlock()
	if f.statusToken != "" && f.statusExpiry.After(time.Now()) {
		return StatusClaim{Held: true}, nil
	}
	f.statusSeq++
	token := fmt.Sprintf("status-token-%d", f.statusSeq)
	f.statusToken = token
	f.statusExpiry = time.Now().Add(StatusClaimLease)
	f.statusState = state
	f.statusHeadSHA = headSHA
	commentID := f.statusCommentID
	if commentID == 0 {
		commentID = c.StatusCommentID
	}
	if commentID == 0 {
		commentID = c.SummaryCommentID
	}
	return StatusClaim{CommentID: commentID, Token: token}, nil
}

func (f *fakeStore) RecordStatusComment(_ context.Context, _ Context, _ int, commentID int64, state, claimToken string) error {
	f.statusMu.Lock()
	defer f.statusMu.Unlock()
	if f.statusToken != claimToken {
		return ErrStatusClaimLost
	}
	f.statusCommentID = commentID
	f.statusState = state
	f.statusToken = ""
	f.statusExpiry = time.Time{}
	f.ctx.SummaryCommentID = commentID
	f.ctx.StatusCommentID = commentID
	f.ctx.StatusState = state
	return nil
}

func (f *fakeStore) ReleaseStatusClaim(_ context.Context, _ Context, _ int, claimToken string) error {
	f.statusMu.Lock()
	defer f.statusMu.Unlock()
	if f.statusToken == claimToken {
		f.statusToken = ""
		f.statusExpiry = time.Time{}
	}
	return nil
}
func (f *fakeStore) LoadModels(_ context.Context, tier string) ([]ModelConfig, error) {
	f.loadCalls++
	return f.models[tier], nil
}
func (f *fakeStore) MarkRunning(context.Context, Context, int, string) error { return nil }
func (f *fakeStore) ensureUsageMaps() {
	if f.usageStatus == nil {
		f.usageStatus = map[string]string{}
	}
	if f.usageModel == nil {
		f.usageModel = map[string]string{}
	}
	if f.claimToken == nil {
		f.claimToken = map[string]string{}
	}
	if f.claimExpiry == nil {
		f.claimExpiry = map[string]time.Time{}
	}
}

func (f *fakeStore) finalizeUsage(usageKind, deliveryID, modelName string) {
	f.ensureUsageMaps()
	if f.usageStatus[deliveryID] == UsageCompleted {
		return
	}
	if modelName == "" {
		modelName = f.usageModel[deliveryID]
	}
	f.usageStatus[deliveryID] = UsageCompleted
	f.usageModel[deliveryID] = modelName
	delete(f.claimToken, deliveryID)
	delete(f.claimExpiry, deliveryID)
	f.usage = append(f.usage, usageKind+":"+deliveryID+":"+modelName)
	f.usageKind = usageKind
}

func (f *fakeStore) MarkCompleted(_ context.Context, _ Context, _ int, _ string, summaryCommentID int64, usageKind, deliveryID, modelName, claimToken string, counts *FindingCounts) error {
	f.lastCounts = counts
	if summaryCommentID > 0 {
		f.statusMu.Lock()
		f.statusCommentID = summaryCommentID
		f.statusState = StatusReviewed
		f.ctx.SummaryCommentID = summaryCommentID
		f.ctx.StatusCommentID = summaryCommentID
		f.statusMu.Unlock()
	}
	if f.markCompletedErrOnce != nil {
		err := f.markCompletedErrOnce
		f.markCompletedErrOnce = nil
		return err
	}
	f.ensureUsageMaps()
	if f.usageStatus[deliveryID] == UsagePending &&
		f.claimToken[deliveryID] != claimToken {
		return ErrUsageClaimLost
	}
	already := f.usageStatus[deliveryID] == UsageCompleted
	f.finalizeUsage(usageKind, deliveryID, modelName)
	if !already {
		if modelName == "" {
			modelName = f.usageModel[deliveryID]
		}
		f.completed = append(f.completed, modelName)
	}
	return nil
}
func (f *fakeStore) UsageStatus(_ context.Context, deliveryID string) (string, error) {
	f.ensureUsageMaps()
	return f.usageStatus[deliveryID], nil
}
func (f *fakeStore) ClaimUsage(_ context.Context, _ Context, _ int, _ string, deliveryID string) (UsageClaim, error) {
	f.ensureUsageMaps()
	if f.claimLimitErr != nil && f.usageStatus[deliveryID] != UsagePending &&
		f.usageStatus[deliveryID] != UsageCompleted {
		return UsageClaim{}, f.claimLimitErr
	}
	if f.usageStatus[deliveryID] == UsageCompleted {
		return UsageClaim{Status: UsageCompleted}, nil
	}
	if f.usageStatus[deliveryID] == UsagePending &&
		f.claimExpiry[deliveryID].After(time.Now()) {
		return UsageClaim{}, ErrUsageClaimHeld
	}
	f.claimSeq++
	token := fmt.Sprintf("claim-%d", f.claimSeq)
	f.usageStatus[deliveryID] = UsagePending
	f.claimToken[deliveryID] = token
	f.claimExpiry[deliveryID] = time.Now().Add(UsageClaimLease)
	return UsageClaim{Status: UsagePending, Token: token}, nil
}
func (f *fakeStore) RenewUsageClaim(_ context.Context, deliveryID, claimToken string) error {
	f.ensureUsageMaps()
	if f.usageStatus[deliveryID] != UsagePending ||
		f.claimToken[deliveryID] != claimToken {
		return ErrUsageClaimLost
	}
	f.claimExpiry[deliveryID] = time.Now().Add(UsageClaimLease)
	return nil
}
func (f *fakeStore) ReleaseUsageClaim(_ context.Context, deliveryID, claimToken string) error {
	f.ensureUsageMaps()
	if f.usageStatus[deliveryID] == UsagePending &&
		f.claimToken[deliveryID] == claimToken {
		delete(f.usageStatus, deliveryID)
		delete(f.usageModel, deliveryID)
		delete(f.claimToken, deliveryID)
		delete(f.claimExpiry, deliveryID)
	}
	return nil
}
func (f *fakeStore) FinalizeUsage(_ context.Context, _ Context, _ int, usageKind, deliveryID, modelName, claimToken string) error {
	if f.finalizeErrOnce != nil {
		err := f.finalizeErrOnce
		f.finalizeErrOnce = nil
		return err
	}
	f.ensureUsageMaps()
	if f.usageStatus[deliveryID] == UsageCompleted {
		return nil
	}
	if f.usageStatus[deliveryID] != UsagePending ||
		f.claimToken[deliveryID] != claimToken {
		return ErrUsageClaimLost
	}
	f.finalizeUsage(usageKind, deliveryID, modelName)
	return nil
}
func (f *fakeStore) MarkSkipped(context.Context, Context, int, string) error {
	f.skipped = true
	return nil
}
func (f *fakeStore) MarkFailed(context.Context, Context, int, string) error {
	f.failed = true
	return nil
}
func (f *fakeStore) ReserveFixAttempt(context.Context, Context, int, string) (int, bool, error) {
	if f.ctx.FixAttempts >= MaxFixAttempts {
		return MaxFixAttempts, false, nil
	}
	f.ctx.FixAttempts++
	return f.ctx.FixAttempts, true, nil
}
func (f *fakeStore) RecordFixCommit(_ context.Context, _ Context, _ int, fixSHA string) error {
	f.fixSHA = fixSHA
	f.ctx.LastFixSHA = fixSHA
	return nil
}
func (f *fakeStore) EnqueueAutonomyJob(_ context.Context, _ Context, jobType string, payload map[string]any, dedupeKey string) error {
	for _, existing := range f.enqueued {
		if existing.dedupe == dedupeKey {
			return nil
		}
	}
	f.enqueued = append(f.enqueued, enqueuedJob{jobType, payload, dedupeKey})
	return nil
}
func (f *fakeStore) RecordAudit(_ context.Context, action, _, _ string, _ map[string]any) error {
	f.audits = append(f.audits, action)
	return nil
}

type fakeLLM struct {
	responses []string
	err       error
	calls     int
	models    []string
	messages  []llm.Message
	// onComplete, when set, runs inside Complete so tests can assert
	// what was already posted before the model was called.
	onComplete func()
}

func (f *fakeLLM) Complete(_ context.Context, model string, messages []llm.Message, _ llm.Params) (string, error) {
	if f.onComplete != nil {
		f.onComplete()
	}
	f.calls++
	f.models = append(f.models, model)
	f.messages = messages
	if f.err != nil {
		return "", f.err
	}
	if len(f.responses) == 0 {
		return `{"summary":"ok","findings":[]}`, nil
	}
	resp := f.responses[0]
	f.responses = f.responses[1:]
	return resp, nil
}

// --- helpers ---------------------------------------------------------------

func testBox(t *testing.T) *secretbox.Box {
	t.Helper()
	box, err := secretbox.NewBox(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatalf("box: %v", err)
	}
	return box
}

func modelRow(t *testing.T, box *secretbox.Box, tier, label, model string, priority int) ModelConfig {
	t.Helper()
	encrypted, err := box.Encrypt("sk-test-" + label)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	return ModelConfig{
		ID: label + "-id", Tier: tier, Label: label,
		BaseURL: "https://llm.example.test/v1", Model: model,
		APIKeyEncrypted: encrypted, Priority: priority,
		Temperature: 0.2, MaxOutputTokens: 4096, TimeoutSeconds: 30,
	}
}

func baseContext() Context {
	return Context{
		InstallationID: "inst-uuid", GitHubInstallationID: 99,
		Plan: "free", InstallationStatus: "active",
		RepositoryID: "repo-uuid", GitHubRepositoryID: 1234,
		RepoFullName: "acme/widgets",
		RepoActive:   true, RepoEnabled: true, Language: "en",
	}
}

func reviewJob(jobType string) jobs.Job {
	payload, _ := json.Marshal(map[string]any{
		"delivery_id":            "delivery-1",
		"github_installation_id": 99,
		"github_repository_id":   1234,
		"repository_full_name":   "acme/widgets",
		"pr_number":              7,
		"head_sha":               "abcdef1234567890abcdef1234567890abcdef12",
	})
	return jobs.Job{ID: "job-1", Type: jobType, Payload: payload}
}

const headSHA = "abcdef1234567890abcdef1234567890abcdef12"

func openPR() githubapp.PullRequest {
	return githubapp.PullRequest{
		Number: 7, State: "open", Title: "Add cache", Author: "sijan",
		HeadSHA: headSHA, BaseSHA: "1111111111111111111111111111111111111111",
	}
}

func engineWith(t *testing.T, gh *fakeGitHub, store *fakeStore, llmByLabel map[string]*fakeLLM) *Engine {
	t.Helper()
	return &Engine{
		GitHub: gh,
		Store:  store,
		Box:    testBox(t),
		NewLLMClient: func(baseURL, apiKey string, timeout time.Duration) (LLM, error) {
			label := strings.TrimPrefix(apiKey, "sk-test-")
			fake, ok := llmByLabel[label]
			if !ok {
				return nil, fmt.Errorf("no fake llm for label %q", label)
			}
			return fake, nil
		},
	}
}

// --- tests -----------------------------------------------------------------

func TestEngineAutoReviewFlow(t *testing.T) {
	box := testBox(t)
	gh := &fakeGitHub{
		pr:    openPR(),
		files: []githubapp.PRFile{file("src/main.go", "@@ -1,3 +1,3 @@\n a\n+b\n c", 1)},
		rules: map[string]string{"AGENTS.md": "Be kind."},
	}
	store := &fakeStore{
		ctx: baseContext(),
		models: map[string][]ModelConfig{
			"free": {modelRow(t, box, "free", "primary", "free-model", 10)},
		},
	}
	fake := &fakeLLM{responses: []string{
		`{"summary":"Adds caching.","findings":[{"path":"src/main.go","line":2,"severity":"warning","title":"Race","body":"Guard the map."}]}`,
	}}
	engine := engineWith(t, gh, store, map[string]*fakeLLM{"primary": fake})
	if err := engine.Handle(context.Background(), reviewJob(jobs.TypeAutoReview)); err != nil {
		t.Fatalf("handle: %v", err)
	}
	if gh.inlineCount != 1 {
		t.Fatalf("inline comments = %d, want 1", gh.inlineCount)
	}
	// One status comment: created as "reviewing", edited into the
	// final review — never a second summary comment.
	if len(gh.createdBodies) != 1 || len(gh.summaryBodies) != 2 ||
		!strings.Contains(gh.summaryBodies[0], "review in progress") ||
		!strings.Contains(gh.summaryBodies[1], "Adds caching") {
		t.Fatalf("status lifecycle = created %d bodies %v",
			len(gh.createdBodies), gh.summaryBodies)
	}
	publicOutput := strings.Join(append([]string{gh.summaryBodies[1], gh.checkTitle, gh.checkSummary}, gh.inlineBodies...), "\n")
	if strings.Contains(publicOutput, "free-model") || strings.Contains(publicOutput, "model:") {
		t.Fatalf("public GitHub output must not expose the configured model:\n%s", publicOutput)
	}
	if !strings.Contains(gh.summaryBodies[1], "[RexiO Niuna](https://niuna.rexio.pro)") {
		t.Fatalf("summary footer missing public site link:\n%s", gh.summaryBodies[1])
	}
	if !gh.checkCreated || gh.checkDone != "success" {
		t.Fatalf("check created=%v done=%q", gh.checkCreated, gh.checkDone)
	}
	if len(store.completed) != 1 || store.completed[0] != "free-model" ||
		store.usageKind != jobs.TypeAutoReview {
		t.Fatalf("completed=%v usage=%q", store.completed, store.usageKind)
	}
}

func TestEngineFallsBackToNextModel(t *testing.T) {
	box := testBox(t)
	gh := &fakeGitHub{
		pr:    openPR(),
		files: []githubapp.PRFile{file("a.go", simplePatch, 1)},
	}
	store := &fakeStore{
		ctx: baseContext(),
		models: map[string][]ModelConfig{
			"free": {
				modelRow(t, box, "free", "primary", "model-a", 10),
				modelRow(t, box, "free", "backup", "model-b", 20),
			},
			"paid": {modelRow(t, box, "paid", "paidonly", "model-p", 10)},
		},
	}
	primary := &fakeLLM{err: errors.New("provider 500")}
	backup := &fakeLLM{responses: []string{`{"summary":"from backup","findings":[]}`}}
	engine := engineWith(t, gh, store, map[string]*fakeLLM{
		"primary": primary, "backup": backup,
	})
	if err := engine.Handle(context.Background(), reviewJob(jobs.TypeAutoReview)); err != nil {
		t.Fatalf("handle: %v", err)
	}
	if len(store.completed) != 1 || store.completed[0] != "model-b" {
		t.Fatalf("completed model = %v, want model-b fallback", store.completed)
	}
	if !strings.Contains(gh.summaryBodies[len(gh.summaryBodies)-1], "from backup") {
		t.Fatalf("summary not from backup: %v", gh.summaryBodies)
	}
}

func TestEngineAllModelsFailRetriesJob(t *testing.T) {
	box := testBox(t)
	gh := &fakeGitHub{pr: openPR(), files: []githubapp.PRFile{file("a.go", simplePatch, 1)}}
	store := &fakeStore{
		ctx: baseContext(),
		models: map[string][]ModelConfig{
			"free": {modelRow(t, box, "free", "primary", "model-a", 10)},
		},
	}
	engine := engineWith(t, gh, store, map[string]*fakeLLM{
		"primary": {err: errors.New("provider down")},
	})
	err := engine.Handle(context.Background(), reviewJob(jobs.TypeAutoReview))
	if err == nil {
		t.Fatal("expected error for job retry path")
	}
	// The reviewing status comment flips to the failed banner so the
	// PR never sits on "review in progress" after work stops; usage
	// still does not count for the failed review.
	if len(gh.createdBodies) != 1 ||
		!strings.Contains(gh.summaryBodies[len(gh.summaryBodies)-1], "could not complete") {
		t.Fatalf("failed status missing: %v", gh.summaryBodies)
	}
	if gh.checkDone != "neutral" {
		t.Fatalf("check conclusion = %q, want neutral", gh.checkDone)
	}
	if !store.failed || len(store.completed) != 0 {
		t.Fatalf("failed=%v completed=%v", store.failed, store.completed)
	}
}

func TestEngineNoModelsConfigured(t *testing.T) {
	gh := &fakeGitHub{pr: openPR(), files: []githubapp.PRFile{file("a.go", simplePatch, 1)}}
	store := &fakeStore{ctx: baseContext(), models: map[string][]ModelConfig{}}
	engine := engineWith(t, gh, store, nil)
	err := engine.Handle(context.Background(), reviewJob(jobs.TypeAutoReview))
	if err == nil || !strings.Contains(err.Error(), "llm-model add") {
		t.Fatalf("expected actionable no-model error, got %v", err)
	}
}

func TestEngineIncrementalAndDuplicateSkip(t *testing.T) {
	box := testBox(t)
	rctx := baseContext()
	rctx.LastReviewedSHA = "1111111111111111111111111111111111111111"
	rctx.SummaryCommentID = 4242
	rctx.ReviewStatus = "completed"
	gh := &fakeGitHub{
		pr:           openPR(),
		compareFiles: []githubapp.PRFile{file("a.go", simplePatch, 1)},
		files:        []githubapp.PRFile{file("full.go", simplePatch, 1)},
	}
	store := &fakeStore{
		ctx: rctx,
		models: map[string][]ModelConfig{
			"free": {modelRow(t, box, "free", "primary", "free-model", 10)},
		},
	}
	engine := engineWith(t, gh, store, map[string]*fakeLLM{"primary": {}})
	if err := engine.Handle(context.Background(), reviewJob(jobs.TypeIncrementalReview)); err != nil {
		t.Fatalf("handle incremental: %v", err)
	}
	// Reviewing then reviewed: both transitions edit the same
	// status comment in place, nothing new is created.
	if len(gh.createdBodies) != 0 || len(gh.updatedIDs) != 2 ||
		gh.updatedIDs[0] != 4242 || gh.updatedIDs[1] != 4242 {
		t.Fatalf("status comment not edited in place: created=%d updated=%v",
			len(gh.createdBodies), gh.updatedIDs)
	}
	if !strings.Contains(gh.summaryBodies[0], "review in progress") ||
		!strings.Contains(gh.summaryBodies[1], "Incremental re-review") {
		t.Fatalf("incremental lifecycle wrong: %v", gh.summaryBodies)
	}
	if store.usageKind != jobs.TypeIncrementalReview {
		t.Fatalf("usage kind = %q", store.usageKind)
	}

	// Same head already reviewed: skip without calling the model.
	rctx.LastReviewedSHA = headSHA
	store.ctx = rctx
	fake := &fakeLLM{}
	engine = engineWith(t, gh, store, map[string]*fakeLLM{"primary": fake})
	if err := engine.Handle(context.Background(), reviewJob(jobs.TypeIncrementalReview)); err != nil {
		t.Fatalf("handle duplicate: %v", err)
	}
	if fake.calls != 0 {
		t.Fatalf("model called %d times for duplicate head", fake.calls)
	}
}

func TestEngineIncrementalForcePushFallback(t *testing.T) {
	box := testBox(t)
	rctx := baseContext()
	rctx.LastReviewedSHA = "1111111111111111111111111111111111111111"
	rctx.ReviewStatus = "completed"
	gh := &fakeGitHub{
		pr:         openPR(),
		compareErr: &githubapp.APIError{StatusCode: 404, Message: "Not Found", Op: "compare"},
		files:      []githubapp.PRFile{file("a.go", simplePatch, 1)},
	}
	store := &fakeStore{
		ctx: rctx,
		models: map[string][]ModelConfig{
			"free": {modelRow(t, box, "free", "primary", "free-model", 10)},
		},
	}
	engine := engineWith(t, gh, store, map[string]*fakeLLM{"primary": {}})
	if err := engine.Handle(context.Background(), reviewJob(jobs.TypeIncrementalReview)); err != nil {
		t.Fatalf("handle: %v", err)
	}
	if !strings.Contains(gh.summaryBodies[len(gh.summaryBodies)-1], "force-push") {
		t.Fatalf("fallback note missing: %v", gh.summaryBodies)
	}
}

func TestEngineSkipsClosedDraftBot(t *testing.T) {
	for name, pr := range map[string]githubapp.PullRequest{
		"closed": {Number: 7, State: "closed", HeadSHA: headSHA},
		"draft":  {Number: 7, State: "open", Draft: true, HeadSHA: headSHA},
		"bot":    {Number: 7, State: "open", AuthorBot: true, HeadSHA: headSHA},
	} {
		t.Run(name, func(t *testing.T) {
			gh := &fakeGitHub{pr: pr}
			store := &fakeStore{ctx: baseContext()}
			engine := engineWith(t, gh, store, nil)
			if err := engine.Handle(context.Background(), reviewJob(jobs.TypeAutoReview)); err != nil {
				t.Fatalf("handle: %v", err)
			}
			if len(gh.summaryBodies) != 0 || len(store.completed) != 0 {
				t.Fatal("skipped PR must not comment or count usage")
			}
		})
	}
}

func TestEngineModelCache(t *testing.T) {
	box := testBox(t)
	gh := &fakeGitHub{pr: openPR(), files: []githubapp.PRFile{file("a.go", simplePatch, 1)}}
	store := &fakeStore{
		ctx: baseContext(),
		models: map[string][]ModelConfig{
			"free": {modelRow(t, box, "free", "primary", "free-model", 10)},
		},
	}
	engine := engineWith(t, gh, store, map[string]*fakeLLM{"primary": {}})
	engine.ModelCacheTTL = time.Minute
	for i := 0; i < 2; i++ {
		// Reset review state so the second run is not a duplicate skip.
		store.ctx.LastReviewedSHA = ""
		store.ctx.ReviewStatus = ""
		if err := engine.Handle(context.Background(), reviewJob(jobs.TypeAutoReview)); err != nil {
			t.Fatalf("handle %d: %v", i, err)
		}
	}
	if store.loadCalls != 1 {
		t.Fatalf("LoadModels called %d times, want 1 (cached)", store.loadCalls)
	}
}

func (f *fakeStore) RecordUsage(_ context.Context, _ Context, _ int, usageKind, deliveryID string) error {
	f.finalizeUsage(usageKind, deliveryID, "")
	return nil
}
