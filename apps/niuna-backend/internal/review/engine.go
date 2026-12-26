package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"sync"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/githubapp"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/jobs"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/llm"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/secretbox"
)

// GitHub is the slice of the GitHub App client the engine uses.
type GitHub interface {
	GetPullRequest(ctx context.Context, installationID int64, repoFullName string, number int) (githubapp.PullRequest, error)
	ListPullRequestFiles(ctx context.Context, installationID int64, repoFullName string, number int) ([]githubapp.PRFile, error)
	CompareFiles(ctx context.Context, installationID int64, repoFullName, baseSHA, headSHA string) ([]githubapp.PRFile, error)
	GetFileContent(ctx context.Context, installationID int64, repoFullName, path, ref string, maxBytes int) (string, bool, error)
	CreateIssueComment(ctx context.Context, installationID int64, repoFullName string, number int, body string) (int64, error)
	UpdateIssueComment(ctx context.Context, installationID int64, repoFullName string, commentID int64, body string) error
	CreateReview(ctx context.Context, installationID int64, repoFullName string, number int, commitSHA string, comments []githubapp.InlineComment) error
	CreateCheckRun(ctx context.Context, installationID int64, repoFullName, headSHA string) (githubapp.CheckRun, error)
	CompleteCheckRun(ctx context.Context, installationID int64, repoFullName string, checkRunID int64, conclusion, title, summary string) error
	GetIssueComment(ctx context.Context, installationID int64, repoFullName string, commentID int64) (githubapp.Comment, error)
	GetReviewComment(ctx context.Context, installationID int64, repoFullName string, commentID int64) (githubapp.Comment, error)
	ListIssueComments(ctx context.Context, installationID int64, repoFullName string, number int) ([]githubapp.Comment, error)
	RepositoryPermission(ctx context.Context, installationID int64, repoFullName, username string) (string, error)
	// Autonomy boundaries (2026-12-25): approval, merge evaluation,
	// and Git Data commits for auto-fix.
	CreateApprovalReview(ctx context.Context, installationID int64, repoFullName string, number int, commitSHA, body string) error
	ListPullRequestReviews(ctx context.Context, installationID int64, repoFullName string, number int) ([]githubapp.PRReview, error)
	GetCombinedStatus(ctx context.Context, installationID int64, repoFullName, ref string) (githubapp.CombinedStatus, error)
	ListCheckRuns(ctx context.Context, installationID int64, repoFullName, ref string) ([]githubapp.CheckRunStatus, error)
	MergePullRequest(ctx context.Context, installationID int64, repoFullName string, number int, headSHA, method string) (githubapp.MergeResult, error)
	ListOpenPullRequests(ctx context.Context, installationID int64, repoFullName string) ([]githubapp.PullRequest, error)
	GetCommitTreeSHA(ctx context.Context, installationID int64, repoFullName, commitSHA string) (string, error)
	CreateBlob(ctx context.Context, installationID int64, repoFullName, content string) (string, error)
	CreateTree(ctx context.Context, installationID int64, repoFullName, baseTreeSHA string, entries []githubapp.TreeEntry) (string, error)
	CreateCommit(ctx context.Context, installationID int64, repoFullName, message, treeSHA string, parents []string) (string, error)
	UpdateBranchRef(ctx context.Context, installationID int64, repoFullName, branch, sha string) error
}

// LLM is the slice of the LLM client the engine uses.
type LLM interface {
	Complete(ctx context.Context, model string, messages []llm.Message, params llm.Params) (string, error)
}

// Engine runs auto_review and incremental_review jobs. LLM provider and
// model configuration is database-based (llm_models): each tier has a
// priority-ordered list of models, tried in order until one succeeds.
// Config is cached briefly so admin-panel changes apply without restart.
type Engine struct {
	GitHub GitHub
	Store  Store
	// Box decrypts stored LLM API keys (master key from env).
	Box *secretbox.Box
	// NewLLMClient builds a client for one model row. Tests inject
	// fakes; nil uses the real OpenAI-compatible client.
	NewLLMClient func(baseURL, apiKey string, timeout time.Duration) (LLM, error)
	// ModelCacheTTL bounds how long llm_models rows are cached.
	// Zero means 45 seconds.
	ModelCacheTTL time.Duration
	Logger        *slog.Logger

	mu       sync.Mutex
	models   map[string][]ModelConfig
	modelsAt map[string]time.Time
}

// jobPayload mirrors the IDs-only payload the webhook enqueues.
type jobPayload struct {
	Event                string `json:"event"`
	DeliveryID           string `json:"delivery_id"`
	GitHubInstallationID int64  `json:"github_installation_id"`
	GitHubRepositoryID   int64  `json:"github_repository_id"`
	RepositoryFullName   string `json:"repository_full_name"`
	PRNumber             int    `json:"pr_number"`
	HeadSHA              string `json:"head_sha"`
	// Command jobs only. The triggering comment body is never stored;
	// the handler re-fetches it by ID.
	CommentID   int64  `json:"comment_id"`
	Command     string `json:"command"`
	SenderLogin string `json:"sender_login"`
	// SuppressAutoFix is set on the incremental review triggered by
	// Niuna's own auto-fix commit: the fixed head is re-reviewed (so
	// approve/merge can proceed on fresh counts) but auto-fix never
	// retriggers from its own commit.
	SuppressAutoFix bool `json:"suppress_auto_fix"`
	// Trigger distinguishes autonomy_fix origins: "auto" (after a
	// review with findings) or "command" (@rexio-niuna fix).
	Trigger string `json:"trigger"`
}

var shaPattern = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

// reviewOptions controls one review run. The review command forces a
// fresh full review (forceFull) even when the head SHA was already
// reviewed, and records usage as command_review.
type reviewOptions struct {
	forceFull bool
	usageKind string
	// command marks a review-command run whose delivery ID was
	// claimed as pending usage before execution; claimToken is the
	// exclusive owner token guarding finalize/release.
	command    bool
	claimToken string
}

// Handle processes one auto/incremental review job.
func (e *Engine) Handle(ctx context.Context, job jobs.Job) error {
	return e.handleReview(ctx, job, reviewOptions{})
}

// handleReview processes one review job. Returning an error retries the
// job with queue backoff (transient GitHub/LLM failures); permanent
// skips (closed/draft/bot PR, inactive repo, already-reviewed SHA for
// automatic reviews) return nil without counting usage. Error text is
// stored in jobs.last_error and must never contain secrets, prompts, or
// user code.
func (e *Engine) handleReview(ctx context.Context, job jobs.Job, opts reviewOptions) error {
	var payload jobPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return fmt.Errorf("parse review job payload: %w", err)
	}
	if payload.GitHubInstallationID <= 0 || payload.GitHubRepositoryID <= 0 || payload.PRNumber <= 0 {
		return fmt.Errorf("review job payload missing ids")
	}
	log := e.logger().With(
		"job_id", job.ID, "job_type", job.Type,
		"installation_id", payload.GitHubInstallationID,
		"repo", payload.RepositoryFullName, "pr", payload.PRNumber)

	rctx, err := e.Store.LoadContext(ctx,
		payload.GitHubInstallationID, payload.GitHubRepositoryID, payload.PRNumber)
	if errors.Is(err, ErrUnknownContext) {
		log.Warn("review skipped: installation or repository not tracked")
		if opts.command {
			e.releaseCommandClaim(ctx, payload.DeliveryID, opts.claimToken)
		}
		return nil
	}
	if err != nil {
		return err
	}
	if rctx.AccountUnlinked && rctx.InstallationStatus == "active" &&
		!rctx.RepoRemoved && rctx.RepoEnabled {
		// Account-required gate: no review and no quota until a
		// website account is linked. Covers jobs enqueued before
		// the gate shipped or before an unlink.
		if opts.command {
			e.releaseCommandClaim(ctx, payload.DeliveryID, opts.claimToken)
		}
		repo := rctx.RepoFullName
		if repo == "" {
			repo = payload.RepositoryFullName
		}
		pr, err := e.GitHub.GetPullRequest(ctx, payload.GitHubInstallationID, repo, payload.PRNumber)
		if err != nil {
			if githubapp.IsNotFound(err) || githubapp.IsForbidden(err) {
				return nil
			}
			return err
		}
		if pr.State != "open" || (!opts.command && (pr.Draft || pr.AuthorBot)) {
			return nil
		}
		return e.postSignupNotice(ctx, rctx, payload)
	}
	if rctx.InstallationStatus != "active" || rctx.RepoRemoved ||
		!rctx.RepoActive || !rctx.RepoEnabled {
		if opts.command {
			e.releaseCommandClaim(ctx, payload.DeliveryID, opts.claimToken)
		}
		if !opts.command && repoLimitEligible(rctx) {
			// Beyond the free plan's active repositories: explain
			// once per PR instead of silently ignoring. Draft/bot
			// PRs were filtered at the webhook; re-check here in
			// case state changed after enqueue.
			repo := rctx.RepoFullName
			if repo == "" {
				repo = payload.RepositoryFullName
			}
			pr, err := e.GitHub.GetPullRequest(ctx, payload.GitHubInstallationID, repo, payload.PRNumber)
			if err != nil {
				if githubapp.IsNotFound(err) || githubapp.IsForbidden(err) {
					return nil
				}
				return err
			}
			if pr.State != "open" || pr.Draft || pr.AuthorBot {
				return nil
			}
			return e.postRepoLimitComment(ctx, rctx, payload)
		}
		log.Info("review skipped: installation or repository inactive",
			"installation_status", rctx.InstallationStatus)
		return nil
	}
	repo := rctx.RepoFullName
	if repo == "" {
		repo = payload.RepositoryFullName
	}
	installationID := payload.GitHubInstallationID

	pr, err := e.GitHub.GetPullRequest(ctx, installationID, repo, payload.PRNumber)
	if err != nil {
		if githubapp.IsNotFound(err) || githubapp.IsForbidden(err) {
			log.Warn("review skipped: pull request not accessible", "error", err)
			if opts.command {
				e.releaseCommandClaim(ctx, payload.DeliveryID, opts.claimToken)
			}
			return nil
		}
		return err
	}
	// Closed/merged before the queued review ran: skip, no usage
	// (REQUIREMENT.md section 4 DEFAULT). Draft/bot re-checked here in
	// case state changed after the webhook.
	if pr.State != "open" || pr.Draft || pr.AuthorBot {
		log.Info("review skipped", "state", pr.State, "draft", pr.Draft, "bot", pr.AuthorBot)
		if shaPattern.MatchString(pr.HeadSHA) {
			_ = e.Store.MarkSkipped(ctx, rctx, payload.PRNumber, pr.HeadSHA)
		}
		if opts.command {
			e.releaseCommandClaim(ctx, payload.DeliveryID, opts.claimToken)
		}
		return nil
	}

	// Partial-failure recovery: the summary for this delivery is
	// already posted but MarkCompleted (review state + usage
	// finalize) failed. Finalize only — never force a second review,
	// duplicate inline comments, count usage twice, or demand a new
	// limit admission for work already done.
	if payload.DeliveryID != "" {
		existing, found, err := e.findDeliveryComment(ctx, installationID, repo,
			payload.PRNumber, payload.DeliveryID)
		if err != nil {
			if githubapp.IsNotFound(err) || githubapp.IsForbidden(err) {
				log.Warn("review skipped: comments not accessible", "error", err)
				e.releaseCommandClaim(ctx, payload.DeliveryID, opts.claimToken)
				return nil
			}
			return err
		}
		if found {
			headSHA, ok := parseReviewDeliveryMarker(existing.Body, payload.DeliveryID)
			if !ok {
				headSHA = pr.HeadSHA
			}
			recoveryKind := opts.usageKind
			if recoveryKind == "" {
				recoveryKind = jobs.TypeAutoReview
				if job.Type == jobs.TypeIncrementalReview {
					recoveryKind = jobs.TypeIncrementalReview
				}
			}
			token := opts.claimToken
			if !opts.command {
				var err error
				token, err = e.claimForRecovery(ctx, rctx, payload.PRNumber,
					recoveryKind, payload.DeliveryID)
				if err != nil {
					return err
				}
			}
			if err := e.Store.MarkCompleted(ctx, rctx, payload.PRNumber, headSHA,
				existing.ID, recoveryKind, payload.DeliveryID, "", token, nil); err != nil {
				if token != "" {
					e.releaseCommandClaim(ctx, payload.DeliveryID, token)
				}
				return err
			}
			log.Info("review completed: finalized previously posted summary",
				"head_sha", headSHA)
			return nil
		}
	}
	// Idempotency: this exact head was already reviewed (duplicate
	// delivery, redelivery, or a synchronize that changed nothing).
	if !opts.forceFull && rctx.LastReviewedSHA != "" &&
		rctx.LastReviewedSHA == pr.HeadSHA && rctx.ReviewStatus == "completed" {
		log.Info("review skipped: head already reviewed", "head_sha", pr.HeadSHA)
		return nil
	}

	// Plan limit admission for automatic reviews: claim the delivery
	// as a pending usage reservation before model/GitHub side
	// effects, exactly like commands. An exhausted limit posts the
	// once-per-cycle upgrade comment and counts nothing. Command
	// reviews claimed earlier in HandleCommand.
	claimToken := opts.claimToken
	releaseClaim := false
	if !opts.command && payload.DeliveryID != "" {
		usageKind := jobs.TypeAutoReview
		if job.Type == jobs.TypeIncrementalReview {
			usageKind = jobs.TypeIncrementalReview
		}
		claim, err := e.Store.ClaimUsage(ctx, rctx, payload.PRNumber,
			usageKind, payload.DeliveryID)
		if limitErr, ok := AsLimitReached(err); ok {
			// Do not leave an earlier trigger's reviewing/fixing
			// banner up when the limit stops this review.
			if rctx.StatusState == StatusReviewing ||
				rctx.StatusState == StatusFixing {
				e.postFailedStatus(ctx, rctx, installationID, repo, pr,
					limitDetail(rctx.Language))
			}
			return e.postUsageLimitComment(ctx, rctx, payload, limitErr)
		}
		if err != nil {
			return err
		}
		if claim.Status == UsageCompleted {
			log.Info("review skipped: delivery already completed")
			return nil
		}
		claimToken = claim.Token
		releaseClaim = true
		var stopHeartbeat func()
		ctx, stopHeartbeat = e.withClaimHeartbeat(ctx, payload.DeliveryID, claimToken)
		defer stopHeartbeat()
		// Release the reservation unless MarkCompleted finalizes it,
		// so permanent skips and failures never consume quota and a
		// retry can claim immediately. Marker recovery above covers
		// output already posted.
		defer func() {
			if releaseClaim {
				e.releaseCommandClaim(context.WithoutCancel(ctx),
					payload.DeliveryID, claimToken)
			}
		}()
	}

	// Animated status comment: flip the PR's one status comment to
	// "review in progress" immediately — after eligibility, duplicate,
	// recovery, and limit checks, but before diff/model work — so the
	// PR shows Niuna is on it within seconds of opening. The final
	// review edits this same comment. Best-effort (see
	// postReviewingStatus): the review never waits on it.
	e.postReviewingStatus(ctx, rctx, installationID, repo, pr)

	incremental := !opts.forceFull && job.Type == jobs.TypeIncrementalReview &&
		rctx.LastReviewedSHA != "" && rctx.LastReviewedSHA != pr.HeadSHA
	fallback := false
	var files []githubapp.PRFile
	if incremental {
		files, err = e.GitHub.CompareFiles(ctx, installationID, repo,
			rctx.LastReviewedSHA, pr.HeadSHA)
		if err != nil {
			if githubapp.IsNotFound(err) || githubapp.IsValidation(err) {
				// Force-push/rebase: base unreachable, full review.
				log.Info("incremental base unreachable; falling back to full review")
				incremental = false
				fallback = true
				files, err = e.GitHub.ListPullRequestFiles(ctx, installationID, repo, payload.PRNumber)
			}
		}
	} else {
		files, err = e.GitHub.ListPullRequestFiles(ctx, installationID, repo, payload.PRNumber)
	}
	if err != nil {
		if githubapp.IsNotFound(err) || githubapp.IsForbidden(err) {
			log.Warn("review skipped: diff not accessible", "error", err)
			e.postFailedStatus(ctx, rctx, installationID, repo, pr,
				diffInaccessibleDetail(rctx.Language))
			if opts.command {
				e.releaseCommandClaim(ctx, payload.DeliveryID, opts.claimToken)
			}
			return nil
		}
		return err
	}

	diff := PrepareDiff(files, rctx.IgnorePaths)
	if len(diff.Files) == 0 {
		// Nothing reviewable (only lockfiles/binaries/removed files).
		// Still post/update the summary so the PR shows the bot ran,
		// and count the review: the engine did the work of checking.
		log.Info("review: no reviewable files",
			"ignored", diff.IgnoredCount, "no_patch", diff.NoPatchCount)
	}

	if err := e.Store.MarkRunning(ctx, rctx, payload.PRNumber, pr.HeadSHA); err != nil {
		return err
	}
	checkRun, checkErr := e.GitHub.CreateCheckRun(ctx, installationID, repo, pr.HeadSHA)
	if checkErr != nil {
		// Check runs are status reporting, not the product: never fail
		// a review because the check could not be created.
		log.Warn("create check run failed", "error", checkErr)
	}

	result, model, err := e.runModel(ctx, rctx, pr, diff, incremental)
	if err != nil {
		_ = e.Store.MarkFailed(ctx, rctx, payload.PRNumber, pr.HeadSHA)
		e.postFailedStatus(ctx, rctx, installationID, repo, pr,
			retryDetail(rctx.Language))
		e.completeCheck(ctx, log, installationID, repo, checkRun, "neutral",
			"Review could not complete",
			"Niuna could not complete this review (model provider error). It will retry automatically; no action is needed.")
		return err
	}

	// Inline comments first (one COMMENT review), then the summary,
	// which discloses if inline posting failed. A 422 drops the inline
	// comments and keeps the summary with findings listed.
	inlinePosted := true
	if len(result.Findings) > 0 {
		err := e.GitHub.CreateReview(ctx, installationID, repo, payload.PRNumber,
			pr.HeadSHA, InlineComments(result.Findings, rctx.Language))
		if err != nil {
			if githubapp.IsValidation(err) || githubapp.IsNotFound(err) {
				log.Warn("inline review rejected; findings go in summary", "error", err)
				inlinePosted = false
			} else {
				_ = e.Store.MarkFailed(ctx, rctx, payload.PRNumber, pr.HeadSHA)
				e.postFailedStatus(ctx, rctx, installationID, repo, pr,
					retryDetail(rctx.Language))
				e.completeCheck(ctx, log, installationID, repo, checkRun, "neutral",
					"Review could not complete",
					"Niuna could not post this review. It will retry automatically; no action is needed.")
				return err
			}
		}
	}

	summaryInput := SummaryInput{
		Language: rctx.Language, Result: result, Diff: diff,
		Incremental: incremental, FallbackFullReview: fallback,
		HeadSHA: pr.HeadSHA, Plan: rctx.Plan,
		InlinePosted: inlinePosted,
	}
	summaryInput.DeliveryID = payload.DeliveryID
	summary := RenderSummary(summaryInput)
	// Edit the reviewing status comment into the final review — the
	// same one comment, never a second summary.
	commentID, err := e.upsertStatusComment(ctx, rctx, installationID, repo,
		payload.PRNumber, pr.HeadSHA, StatusReviewed, summary, true)
	if err != nil {
		if githubapp.IsNotFound(err) || githubapp.IsForbidden(err) {
			log.Warn("summary comment not postable; skipping", "error", err)
			if opts.command {
				e.releaseCommandClaim(ctx, payload.DeliveryID, opts.claimToken)
			}
			_ = e.Store.MarkSkipped(ctx, rctx, payload.PRNumber, pr.HeadSHA)
			e.completeCheck(ctx, log, installationID, repo, checkRun, "neutral",
				"Review skipped", "Niuna could not comment on this pull request.")
			return nil
		}
		_ = e.Store.MarkFailed(ctx, rctx, payload.PRNumber, pr.HeadSHA)
		return err
	}

	usageKind := opts.usageKind
	if usageKind == "" {
		usageKind = jobs.TypeAutoReview
		if job.Type == jobs.TypeIncrementalReview {
			usageKind = jobs.TypeIncrementalReview
		}
	}
	critical, warning, suggestion := SeverityCounts(result.Findings)
	counts := FindingCounts{
		Critical: critical, Warning: warning, Suggestion: suggestion,
	}
	if err := e.Store.MarkCompleted(ctx, rctx, payload.PRNumber, pr.HeadSHA,
		commentID, usageKind, payload.DeliveryID, model, claimToken,
		&counts); err != nil {
		return err
	}
	releaseClaim = false
	e.completeCheck(ctx, log, installationID, repo, checkRun, "success",
		"Review complete",
		fmt.Sprintf("Niuna reviewed this pull request: %d critical, %d warning, %d suggestion finding(s). See the summary comment for details.",
			critical, warning, suggestion))
	log.Info("review completed",
		"head_sha", pr.HeadSHA, "incremental", incremental,
		"files_reviewed", len(diff.Files), "files_skipped", len(diff.SkippedNames),
		"critical", critical, "warning", warning, "suggestion", suggestion,
		"model", model)
	// Autonomy boundaries: approve/merge on a clean review, or
	// enqueue one fix flow when findings remain. Best effort — the
	// review itself is complete and counted; autonomy failures are
	// logged and re-evaluated by later webhook events, never by
	// retrying (and duplicating) this review.
	e.afterReviewAutonomy(ctx, rctx, payload, pr, counts)
	return nil
}

// fetchRules reads repository rules files as untrusted style context.
// Best-effort: a fetch failure never blocks the job itself.
func (e *Engine) fetchRules(ctx context.Context, rctx Context, headSHA string) map[string]string {
	rules := map[string]string{}
	for _, rulesPath := range RulesFiles {
		content, found, err := e.GitHub.GetFileContent(ctx, rctx.GitHubInstallationID,
			rctx.RepoFullName, rulesPath, headSHA, MaxRulesChars)
		if err != nil {
			e.logger().Warn("rules file fetch failed", "path", rulesPath, "error", err)
			continue
		}
		if found && content != "" {
			rules[rulesPath] = content
		}
	}
	return rules
}

// runStructured tries the tier's enabled models in priority order until
// one returns output parse accepts. Provider errors, timeouts, and
// malformed JSON (after one repair retry on the same model) fall
// through to the next model. The succeeding model name is returned only
// for internal metadata/logging, never for public GitHub output.
func runStructured[T any](e *Engine, ctx context.Context, rctx Context,
	messages []llm.Message, repairInstruction string,
	parse func(string) (T, error)) (T, string, error) {
	var zero T
	models, err := e.loadModels(ctx, rctx.Plan)
	if err != nil {
		return zero, "", err
	}
	if len(models) == 0 {
		return zero, "", fmt.Errorf(
			"no enabled LLM model configured for tier %q (add one with: server llm-model add --tier %s ...)",
			rctx.Plan, rctx.Plan)
	}
	var lastErr error
	for _, model := range models {
		result, err := e.tryModel(ctx, model, messages, repairInstruction, parse)
		if err == nil {
			return result, model.Model, nil
		}
		if ctx.Err() != nil {
			return zero, "", ctx.Err()
		}
		e.logger().Warn("llm model failed; trying next",
			"tier", rctx.Plan, "label", model.Label, "model", model.Model, "error", err)
		lastErr = err
	}
	return zero, "", fmt.Errorf("all %d LLM model(s) for tier %q failed: %w",
		len(models), rctx.Plan, lastErr)
}

// runModel builds the review prompt and runs it through runStructured.
func (e *Engine) runModel(ctx context.Context, rctx Context, pr githubapp.PullRequest, diff PreparedDiff, incremental bool) (Result, string, error) {
	if len(diff.Files) == 0 {
		summary := "This change only touches files Niuna does not review (lockfiles, generated code, binaries, or ignored paths), so there is nothing to review."
		if rctx.Language == "bn" {
			summary = "এই পরিবর্তনে শুধু এমন file আছে যেগুলো Niuna review করে না (lockfile, generated code, binary, বা ignore করা path), তাই review করার কিছু নেই।"
		}
		return Result{Summary: summary}, "", nil
	}
	messages := BuildMessages(PromptInput{
		Language: rctx.Language, PRTitle: pr.Title, PRBody: pr.Body,
		Incremental: incremental, CustomInstructions: rctx.CustomInstructions,
		RulesFiles: e.fetchRules(ctx, rctx, pr.HeadSHA), Diff: diff,
	})
	return runStructured(e, ctx, rctx, messages,
		`That was not valid JSON in the required shape. Respond again with ONLY the JSON object: {"summary": "...", "findings": [{"path": "...", "line": 1, "severity": "warning", "title": "...", "body": "..."}]}`,
		func(raw string) (Result, error) { return ParseResult(raw, diff) })
}

// tryModel runs one model: decrypt key, complete, parse, one JSON
// repair retry on the same model.
func (e *Engine) tryModel[T any](ctx context.Context, model ModelConfig,
	messages []llm.Message, repairInstruction string,
	parse func(string) (T, error)) (T, error) {
	var zero T
	if e.Box == nil {
		return zero, fmt.Errorf("AUTH_ENCRYPTION_KEY is not configured; cannot decrypt LLM API keys")
	}
	apiKey, err := e.Box.Decrypt(model.APIKeyEncrypted)
	if err != nil {
		return zero, fmt.Errorf("model %q: %w", model.Label, err)
	}
	client, err := e.newLLMClient(model.BaseURL, apiKey,
		time.Duration(model.TimeoutSeconds)*time.Second)
	if err != nil {
		return zero, err
	}
	params := llm.Params{
		Temperature:     model.Temperature,
		MaxOutputTokens: model.MaxOutputTokens,
	}
	raw, err := client.Complete(ctx, model.Model, messages, params)
	if err != nil {
		return zero, err
	}
	result, err := parse(raw)
	if err != nil {
		repair := append(append([]llm.Message{}, messages...),
			llm.Message{Role: "assistant", Content: raw},
			llm.Message{Role: "user", Content: repairInstruction})
		raw, err = client.Complete(ctx, model.Model, repair, params)
		if err != nil {
			return zero, err
		}
		result, err = parse(raw)
		if err != nil {
			return zero, fmt.Errorf("model returned unusable output: %w", err)
		}
	}
	return result, nil
}

func (e *Engine) newLLMClient(baseURL, apiKey string, timeout time.Duration) (LLM, error) {
	if e.NewLLMClient != nil {
		return e.NewLLMClient(baseURL, apiKey, timeout)
	}
	if timeout <= 0 {
		timeout = 180 * time.Second
	}
	return llm.NewClient(baseURL, apiKey, llm.Options{
		HTTPClient: &http.Client{Timeout: timeout},
	})
}

// loadModels returns enabled models for a tier, cached for
// ModelCacheTTL so admin changes apply without a restart.
func (e *Engine) loadModels(ctx context.Context, tier string) ([]ModelConfig, error) {
	ttl := e.ModelCacheTTL
	if ttl <= 0 {
		ttl = 45 * time.Second
	}
	e.mu.Lock()
	if e.models != nil && time.Since(e.modelsAt[tier]) < ttl {
		models := e.models[tier]
		e.mu.Unlock()
		return models, nil
	}
	e.mu.Unlock()

	models, err := e.Store.LoadModels(ctx, tier)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	if e.models == nil {
		e.models = map[string][]ModelConfig{}
		e.modelsAt = map[string]time.Time{}
	}
	e.models[tier] = models
	e.modelsAt[tier] = time.Now()
	e.mu.Unlock()
	return models, nil
}

func (e *Engine) completeCheck(ctx context.Context, log *slog.Logger, installationID int64, repo string, checkRun githubapp.CheckRun, conclusion, title, summary string) {
	if checkRun.ID == 0 {
		return
	}
	if err := e.GitHub.CompleteCheckRun(ctx, installationID, repo, checkRun.ID,
		conclusion, title, summary); err != nil {
		log.Warn("complete check run failed", "error", err)
	}
}

func (e *Engine) logger() *slog.Logger {
	if e.Logger != nil {
		return e.Logger
	}
	return slog.Default()
}
