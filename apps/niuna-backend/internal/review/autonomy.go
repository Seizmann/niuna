package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/githubapp"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/jobs"
)

// Autonomy boundaries (owner decisions, 2026-12-25). Per-repository
// toggles, all default OFF, individually enabled in the dashboard:
//
//   - auto_fix (Free + Pro): commit fixes for Critical/Warning
//     findings directly to the PR branch, automatically after a
//     review with findings and via the @rexio-niuna fix command.
//     Each fix counts 1 review. Never on fork, draft, or
//     bot-authored PRs; at most MaxFixAttempts per PR; Niuna's own
//     fix commit re-reviews with auto-fix suppressed, so it can
//     never retrigger itself.
//   - auto_approve (Pro only): submit an APPROVE review only when
//     the latest completed review has no Critical/Warning findings.
//   - auto_merge (Pro only): squash-merge only when all CI checks
//     pass, the latest review of the current head is clean, and the
//     PR is approved (by Niuna or a human) with no outstanding
//     changes-requested. Branch protection is respected: a GitHub
//     refusal is reported once and never bypassed or forced.
//
// Every path re-checks installation status (active, not blocked or
// suspended), repository active/enabled/not-removed, and plan at
// action time, so disabling a toggle, blocking an installation, or
// downgrading to Free stops autonomy immediately.

// autonomyBaseEligible reports whether any autonomy action may run
// for this installation/repository right now.
func autonomyBaseEligible(rctx Context) bool {
	return rctx.InstallationStatus == "active" && !rctx.RepoRemoved &&
		rctx.RepoActive && rctx.RepoEnabled && !rctx.AccountUnlinked
}

// shouldAutoApprove is the auto-approve gate: toggle on, paid plan,
// clean latest review.
func shouldAutoApprove(rctx Context, counts FindingCounts) bool {
	return autonomyBaseEligible(rctx) && rctx.AutoApprove &&
		rctx.Plan == "paid" && counts.Clean()
}

// shouldAutoMerge is the stored-state auto-merge gate: toggle on,
// paid plan, clean counts recorded for exactly the current head.
// Live checks/approvals are evaluated separately in evaluateMerge.
func shouldAutoMerge(rctx Context, headSHA string) bool {
	counts := FindingCounts{
		Critical: rctx.CriticalCount, Warning: rctx.WarningCount,
		Suggestion: rctx.SuggestionCount,
	}
	return autonomyBaseEligible(rctx) && rctx.AutoMerge &&
		rctx.Plan == "paid" && counts.Clean() &&
		rctx.LastReviewedSHA != "" && rctx.LastReviewedSHA == headSHA &&
		rctx.ReviewStatus == "completed"
}

// shouldAutoFix is the automatic fix trigger gate. Suggestion-only
// reviews do not auto-fix (nothing actionable to commit); the fix
// command remains available. Fork/draft/bot and attempt-cap checks
// need the live PR and run in the fix flow itself.
func shouldAutoFix(rctx Context, counts FindingCounts, suppress bool) bool {
	return autonomyBaseEligible(rctx) && rctx.AutoFix && !suppress &&
		(counts.Critical > 0 || counts.Warning > 0) &&
		rctx.FixAttempts < MaxFixAttempts
}

// afterReviewAutonomy runs once a review has completed and counted:
// approve and/or merge-evaluate a clean review, or enqueue one fix
// flow for a review with Critical/Warning findings. Best effort by
// design — failures are logged, and later webhook events (checks,
// approvals, new commits) re-evaluate merge conditions.
func (e *Engine) afterReviewAutonomy(ctx context.Context, rctx Context, payload jobPayload, pr githubapp.PullRequest, counts FindingCounts) {
	if pr.State != "open" || pr.Draft || pr.AuthorBot {
		return
	}
	// Action-time recheck: the review may have taken long enough for
	// the owner to disable a toggle, block the installation, or
	// downgrade the plan. Reload settings immediately before any
	// autonomy side effect; fail closed when they cannot be read.
	fresh, err := e.Store.LoadContext(ctx, payload.GitHubInstallationID,
		payload.GitHubRepositoryID, pr.Number)
	if err != nil {
		e.logger().Warn("autonomy skipped: reload context failed",
			"repo", rctx.RepoFullName, "pr", pr.Number, "error", err)
		return
	}
	rctx = fresh
	if !autonomyBaseEligible(rctx) {
		return
	}
	// Fresh counts for this head, for the merge gate.
	rctx.CriticalCount = counts.Critical
	rctx.WarningCount = counts.Warning
	rctx.SuggestionCount = counts.Suggestion
	rctx.LastReviewedSHA = pr.HeadSHA
	rctx.ReviewStatus = "completed"

	if counts.Clean() {
		if shouldAutoApprove(rctx, counts) {
			if err := e.approvePR(ctx, rctx, pr); err != nil {
				e.logger().Warn("auto-approve failed",
					"repo", rctx.RepoFullName, "pr", pr.Number, "error", err)
			}
		}
		if shouldAutoMerge(rctx, pr.HeadSHA) {
			if _, err := e.evaluateMerge(ctx, rctx, pr); err != nil {
				e.logger().Warn("auto-merge evaluation failed",
					"repo", rctx.RepoFullName, "pr", pr.Number, "error", err)
			}
		}
		return
	}
	if !shouldAutoFix(rctx, counts, payload.SuppressAutoFix) || pr.IsFork() {
		return
	}
	deliveryID := payload.DeliveryID + ":auto-fix"
	if payload.DeliveryID == "" {
		deliveryID = fmt.Sprintf("auto-fix:%s:%d:%s",
			rctx.RepositoryID, pr.Number, pr.HeadSHA)
	}
	err = e.Store.EnqueueAutonomyJob(ctx, rctx, jobs.TypeAutonomyFix,
		map[string]any{
			"event":                  "autonomy_fix",
			"trigger":                "auto",
			"delivery_id":            deliveryID,
			"github_installation_id": payload.GitHubInstallationID,
			"github_repository_id":   payload.GitHubRepositoryID,
			"repository_full_name":   rctx.RepoFullName,
			"pr_number":              pr.Number,
			"head_sha":               pr.HeadSHA,
		},
		// One auto-fix per reviewed head, however often that head is
		// re-reviewed.
		fmt.Sprintf("autonomy-fix:%s:%d:%s", rctx.RepositoryID,
			pr.Number, pr.HeadSHA))
	if err != nil {
		e.logger().Warn("enqueue auto-fix failed",
			"repo", rctx.RepoFullName, "pr", pr.Number, "error", err)
		return
	}
	// Never silent: announce the queued fix on the status comment
	// right away, so a human does not race it with their own fix
	// while the job waits in the queue. The fix flow re-posts the
	// same state when it starts and edits the comment with the
	// result; if it cannot run, it flips the comment to the
	// explanation. Best-effort: the fix job itself re-announces.
	fixingBody := RenderStatusComment(StatusCommentInput{
		Language: rctx.Language, State: StatusFixing,
		HeadSHA: pr.HeadSHA, Plan: rctx.Plan,
	})
	if _, err := e.upsertStatusComment(ctx, rctx, rctx.GitHubInstallationID,
		rctx.RepoFullName, pr.Number, pr.HeadSHA, StatusFixing,
		fixingBody, false); err != nil {
		e.logger().Warn("announce queued auto-fix failed; fix job will announce",
			"repo", rctx.RepoFullName, "pr", pr.Number, "error", err)
	}
}

// approveMarker identifies Niuna's auto-approval for one head SHA.
func approveMarker(headSHA string) string {
	return "<!-- rexio-niuna:autonomy:approve:" + headSHA + " -->"
}

// approvePR submits an APPROVE review for the current head unless a
// bot approval for this exact head already exists.
func (e *Engine) approvePR(ctx context.Context, rctx Context, pr githubapp.PullRequest) error {
	installationID := rctx.GitHubInstallationID
	reviews, err := e.GitHub.ListPullRequestReviews(ctx, installationID,
		rctx.RepoFullName, pr.Number)
	if err != nil {
		return err
	}
	alreadyApproved := false
	for _, review := range reviews {
		if review.AuthorBot && review.State == "APPROVED" &&
			review.CommitID == pr.HeadSHA {
			alreadyApproved = true
			break
		}
	}
	if !alreadyApproved {
		body := approveMarker(pr.HeadSHA) + "\n" +
			bannerHeader(StatusApproved) +
			"Approved by [RexiO Niuna](https://niuna.rexio.pro): the latest " +
			"review of this commit found no critical or warning issues, and " +
			"auto-approve is enabled for this repository.\n"
		if err := e.GitHub.CreateApprovalReview(ctx, installationID,
			rctx.RepoFullName, pr.Number, pr.HeadSHA, body); err != nil {
			return err
		}
		e.audit(ctx, "autonomy_approved", rctx, pr, map[string]any{
			"head_sha": pr.HeadSHA,
		})
		e.logger().Info("auto-approved pull request",
			"repo", rctx.RepoFullName, "pr", pr.Number, "head_sha", pr.HeadSHA)
	}
	// Status line on the one status comment (deduped per head, so a
	// retry after a partial failure still lands it exactly once).
	// Best-effort: the approval itself already happened.
	line := "**Status:** ✅ Approved by [RexiO Niuna](https://niuna.rexio.pro) — " +
		"the latest review of `" + shortSHA(pr.HeadSHA) + "` found no critical " +
		"or warning issues, and auto-approve is enabled for this repository."
	if err := e.appendStatusLine(ctx, rctx, pr, StatusApproved,
		approveMarker(pr.HeadSHA), line); err != nil {
		e.logger().Warn("approve status line failed",
			"repo", rctx.RepoFullName, "pr", pr.Number, "error", err)
	}
	return nil
}

// audit records one autonomy action in audit_log, best effort:
// auditing must never block or fail the action itself.
func (e *Engine) audit(ctx context.Context, action string, rctx Context, pr githubapp.PullRequest, metadata map[string]any) {
	metadata["repository"] = rctx.RepoFullName
	metadata["pr_number"] = pr.Number
	metadata["plan"] = rctx.Plan
	if err := e.Store.RecordAudit(ctx, action, "repository",
		rctx.RepositoryID, metadata); err != nil {
		e.logger().Warn("record autonomy audit failed",
			"action", action, "error", err)
	}
}

// checksVerdict is the CI gate outcome for one head commit.
type checksVerdict string

const (
	checksPass    checksVerdict = "pass"
	checksPending checksVerdict = "pending"
	checksFail    checksVerdict = "fail"
	checksUnknown checksVerdict = "unknown"
)

// evaluateChecks combines legacy commit statuses and check runs.
// No checks at all passes (nothing to wait for). Niuna's own check
// run is excluded: it reports review status, not CI. A combined
// status that cannot be read (missing Commit statuses permission)
// is unknown and fails closed.
func evaluateChecks(status githubapp.CombinedStatus, statusErr error, runs []githubapp.CheckRunStatus) checksVerdict {
	if statusErr != nil {
		return checksUnknown
	}
	if status.Total > 0 {
		switch status.State {
		case "success":
		case "pending":
			return checksPending
		default:
			return checksFail
		}
	}
	pending := false
	for _, run := range runs {
		// Exclude only Niuna's own check run, identified by the
		// GitHub App slug — never by name, which another app or
		// workflow could reuse to mask a failing CI check.
		if run.AppSlug == githubapp.AppSlug {
			continue
		}
		if run.Status != "completed" {
			pending = true
			continue
		}
		switch run.Conclusion {
		case "success", "neutral", "skipped":
		default:
			return checksFail
		}
	}
	if pending {
		return checksPending
	}
	return checksPass
}

// approvalVerdict reduces the review list to the latest decision per
// author (COMMENTED/PENDING do not change a decision, DISMISSED
// clears it). Approved means at least one standing approval and no
// outstanding changes-requested — from Niuna or a human.
func approvalVerdict(reviews []githubapp.PRReview) (approved bool, changesRequested bool) {
	latest := map[string]string{}
	for _, review := range reviews {
		author := strings.ToLower(review.Author)
		switch review.State {
		case "APPROVED", "CHANGES_REQUESTED":
			latest[author] = review.State
		case "DISMISSED":
			delete(latest, author)
		}
	}
	for _, state := range latest {
		switch state {
		case "APPROVED":
			approved = true
		case "CHANGES_REQUESTED":
			changesRequested = true
		}
	}
	return approved && !changesRequested, changesRequested
}

// mergeRefusedMarker identifies the once-per-head merge-refusal
// status comment.
func mergeRefusedMarker(headSHA string) string {
	return "<!-- rexio-niuna:autonomy:merge-refused:" + headSHA + " -->"
}

// evaluateMerge re-checks every auto-merge condition against live
// GitHub state and squash-merges when all hold. Conditions not yet
// met (checks pending/failing, no approval, stale counts) are a
// silent no-op: a later check/approval event re-evaluates. A GitHub
// refusal at merge time (branch protection, head moved) posts one
// status comment per head and is never retried by force.
func (e *Engine) evaluateMerge(ctx context.Context, rctx Context, pr githubapp.PullRequest) (bool, error) {
	if pr.State != "open" || pr.Draft || pr.AuthorBot ||
		!shouldAutoMerge(rctx, pr.HeadSHA) {
		return false, nil
	}
	installationID := rctx.GitHubInstallationID
	repo := rctx.RepoFullName

	reviews, err := e.GitHub.ListPullRequestReviews(ctx, installationID,
		repo, pr.Number)
	if err != nil {
		return false, err
	}
	if approved, _ := approvalVerdict(reviews); !approved {
		return false, nil
	}

	status, statusErr := e.GitHub.GetCombinedStatus(ctx, installationID,
		repo, pr.HeadSHA)
	runs, err := e.GitHub.ListCheckRuns(ctx, installationID, repo, pr.HeadSHA)
	if err != nil {
		return false, err
	}
	if verdict := evaluateChecks(status, statusErr, runs); verdict != checksPass {
		e.logger().Info("auto-merge waiting on checks",
			"repo", repo, "pr", pr.Number, "verdict", string(verdict))
		return false, nil
	}

	result, err := e.GitHub.MergePullRequest(ctx, installationID, repo,
		pr.Number, pr.HeadSHA, "squash")
	if err != nil {
		if githubapp.IsForbidden(err) || githubapp.IsValidation(err) ||
			githubapp.IsMethodNotAllowed(err) ||
			githubapp.IsNotFound(err) || isConflict(err) {
			// Branch protection or a moved head refused the merge.
			// Report once for this head on the status comment;
			// never bypass or force.
			line := "**Status:** ⚠️ Auto-merge is enabled and every Niuna " +
				"condition passed (clean review, approval, CI), but GitHub " +
				"refused the merge — branch protection or a changed head " +
				"commit is the usual cause. Niuna never bypasses branch " +
				"protection, so this pull request needs a human to merge " +
				"it or adjust the protection rules."
			if cerr := e.appendStatusLine(ctx, rctx, pr, StatusMergeRefused,
				mergeRefusedMarker(pr.HeadSHA), line); cerr != nil {
				e.logger().Warn("merge refusal status line failed", "error", cerr)
			}
			e.audit(ctx, "autonomy_merge_refused", rctx, pr,
				map[string]any{"head_sha": pr.HeadSHA})
			return false, nil
		}
		return false, err
	}
	if !result.Merged {
		return false, nil
	}
	e.audit(ctx, "autonomy_merged", rctx, pr, map[string]any{
		"head_sha": pr.HeadSHA, "merge_sha": result.SHA, "method": "squash",
	})
	e.logger().Info("auto-merged pull request",
		"repo", repo, "pr", pr.Number, "head_sha", pr.HeadSHA)
	// Status line on the one status comment. Best-effort: the merge
	// already happened and the comment stays editable after merge.
	line := "**Status:** ✅ Merged by [RexiO Niuna](https://niuna.rexio.pro) — " +
		"squash merge `" + shortSHA(result.SHA) + "` after a clean review, " +
		"approval, and passing CI, with auto-merge enabled for this repository."
	if err := e.appendStatusLine(ctx, rctx, pr, StatusMerged,
		"<!-- rexio-niuna:autonomy:merged:"+pr.HeadSHA+" -->", line); err != nil {
		e.logger().Warn("merge status line failed",
			"repo", repo, "pr", pr.Number, "error", err)
	}
	return true, nil
}

// isConflict reports a GitHub 409 (merge conflict / head moved).
func isConflict(err error) bool {
	var apiErr *githubapp.APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == 409
}

// HandleAutonomyMerge processes one autonomy_merge job, enqueued by
// check_suite/status/pull_request_review webhooks. Status events
// carry no PR number; those jobs resolve open PRs by head SHA.
func (e *Engine) HandleAutonomyMerge(ctx context.Context, job jobs.Job) error {
	var payload jobPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return fmt.Errorf("parse autonomy merge job payload: %w", err)
	}
	if payload.GitHubInstallationID <= 0 || payload.GitHubRepositoryID <= 0 {
		return fmt.Errorf("autonomy merge job payload missing ids")
	}
	prNumbers := []int{}
	if payload.PRNumber > 0 {
		prNumbers = append(prNumbers, payload.PRNumber)
	} else {
		// status event: resolve by head SHA.
		repo := payload.RepositoryFullName
		open, err := e.GitHub.ListOpenPullRequests(ctx,
			payload.GitHubInstallationID, repo)
		if err != nil {
			if githubapp.IsNotFound(err) || githubapp.IsForbidden(err) {
				return nil
			}
			return err
		}
		for _, pr := range open {
			if payload.HeadSHA == "" || pr.HeadSHA == payload.HeadSHA {
				prNumbers = append(prNumbers, pr.Number)
			}
		}
	}
	for _, prNumber := range prNumbers {
		rctx, err := e.Store.LoadContext(ctx, payload.GitHubInstallationID,
			payload.GitHubRepositoryID, prNumber)
		if err != nil {
			if err == ErrUnknownContext {
				continue
			}
			return err
		}
		if !autonomyBaseEligible(rctx) || !rctx.AutoMerge ||
			rctx.Plan != "paid" {
			continue
		}
		repo := rctx.RepoFullName
		if repo == "" {
			repo = payload.RepositoryFullName
			rctx.RepoFullName = repo
		}
		pr, err := e.GitHub.GetPullRequest(ctx,
			payload.GitHubInstallationID, repo, prNumber)
		if err != nil {
			if githubapp.IsNotFound(err) || githubapp.IsForbidden(err) {
				continue
			}
			return err
		}
		if _, err := e.evaluateMerge(ctx, rctx, pr); err != nil {
			return err
		}
	}
	return nil
}
