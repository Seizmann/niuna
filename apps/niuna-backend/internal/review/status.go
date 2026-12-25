package review

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/githubapp"
)

// One animated status comment per PR (owner decision, 2026-12-25).
//
// The status comment is the PR's single lifecycle comment — the same
// comment that used to be only the review summary. It is posted as
// soon as work starts (reviewing/fixing banner) and then edited in
// place through every transition:
//
//	reviewing -> reviewed -> fixing -> fixed -> reviewing -> ...
//
// with failed for work that could not complete, and approve/merge
// outcomes appended as a status line on the reviewed summary. There
// is never a second summary or fix-result comment.
//
// Lifecycle correctness:
//   - The comment ID is stored as metadata (reviews.status_comment_id,
//     mirrored to summary_comment_id for compatibility) as soon as the
//     comment is created, so later transitions edit it directly.
//   - A short database claim (status_claim_token + expiry) serializes
//     the create-or-edit step, so concurrent triggers (synchronize +
//     command + fix) cannot create two status comments. In-progress
//     posts skip when another trigger already holds the claim (that
//     trigger is posting the same state); final edits wait for it.
//   - Every status body carries statusMarker, so a comment whose ID
//     was never recorded (crash between create and record) is adopted
//     by marker search instead of duplicated. A legacy pre-status
//     summary comment (no marker) is adopted by its heading.
//   - Editing a deleted comment (404) recreates it and records the
//     new ID.
//   - In-progress bodies deliberately carry NO delivery marker: the
//     delivery marker means "final output posted" for partial-failure
//     recovery, and a reviewing/fixing comment must never be mistaken
//     for completed work (it would finalize usage without a review).

// statusMarker identifies the one status comment on a PR. Invisible
// in rendered Markdown.
const statusMarker = "<!-- rexio-niuna:status -->"

// statusLine markers delimit the appended approve/merge status line
// so a later outcome replaces the previous line instead of stacking.
const (
	statusLineStart = "<!-- rexio-niuna:status-line -->"
	statusLineEnd   = "<!-- /rexio-niuna:status-line -->"
)

var statusLinePattern = regexp.MustCompile(
	`(?s)\n*` + regexp.QuoteMeta(statusLineStart) + `.*?` +
		regexp.QuoteMeta(statusLineEnd) + `\n*`)

// ErrStatusCommentHeld means another trigger is creating/editing the
// status comment right now. In-progress posts treat it as dedupe
// (the holder is posting the same state); final edits wait instead.
var ErrStatusCommentHeld = errors.New("status comment update held by another trigger")

// StatusClaim is the result of claiming the status-comment update
// step for one PR. CommentID is the stored status comment ID (0 when
// none is recorded yet); Token must guard record/release.
type StatusClaim struct {
	CommentID int64
	Token     string
	Held      bool
}

// StatusClaimLease bounds how long one worker owns the create-or-edit
// step. The step is a couple of GitHub calls, so the lease is short;
// a crashed holder's claim becomes takeable on expiry and the marker
// search adopts any comment it managed to create.
const StatusClaimLease = 60 * time.Second

// statusClaimWait bounds how long a final edit polls for the claim
// before giving up and letting the job retry.
const statusClaimWait = 15 * time.Second

var statusClaimPoll = 250 * time.Millisecond

// upsertStatusComment creates or edits the one status comment with
// body, recording its ID and state. When wait is false (in-progress
// posts) a held claim returns ErrStatusCommentHeld immediately; when
// true (final/failed edits) it polls until the claim frees or
// statusClaimWait elapses.
func (e *Engine) upsertStatusComment(ctx context.Context, rctx Context, installationID int64, repo string, prNumber int, headSHA, state, body string, wait bool) (int64, error) {
	claim, err := e.claimStatusComment(ctx, rctx, prNumber, headSHA, state, wait)
	if err != nil {
		return 0, err
	}
	defer e.releaseStatusClaim(ctx, rctx, prNumber, claim.Token)

	commentID := claim.CommentID
	if commentID == 0 {
		found, err := e.findStatusComment(ctx, installationID, repo, prNumber)
		if err != nil {
			return 0, err
		}
		commentID = found
	}
	if commentID > 0 {
		err := e.GitHub.UpdateIssueComment(ctx, installationID, repo, commentID, body)
		if err == nil {
			e.recordStatusComment(ctx, rctx, prNumber, commentID, state, claim.Token)
			return commentID, nil
		}
		if !githubapp.IsNotFound(err) {
			return 0, err
		}
		// Deleted between record and edit: fall through to recreate
		// and record the new ID, so the PR still ends up with one
		// status comment.
	}
	createdID, err := e.GitHub.CreateIssueComment(ctx, installationID, repo, prNumber, body)
	if err != nil {
		return 0, err
	}
	e.recordStatusComment(ctx, rctx, prNumber, createdID, state, claim.Token)
	return createdID, nil
}

// claimStatusComment claims the update step, optionally waiting for a
// concurrent trigger to finish its own update.
func (e *Engine) claimStatusComment(ctx context.Context, rctx Context, prNumber int, headSHA, state string, wait bool) (StatusClaim, error) {
	deadline := time.Now().Add(statusClaimWait)
	for {
		claim, err := e.Store.ClaimStatusComment(ctx, rctx, prNumber, headSHA, state)
		if err != nil {
			return StatusClaim{}, err
		}
		if !claim.Held {
			return claim, nil
		}
		if !wait || time.Now().After(deadline) {
			return StatusClaim{}, ErrStatusCommentHeld
		}
		select {
		case <-ctx.Done():
			return StatusClaim{}, ctx.Err()
		case <-time.After(statusClaimPoll):
		}
	}
}

// recordStatusComment persists the comment ID/state best-effort: the
// comment itself is already posted, and marker adoption recovers the
// ID on the next transition if recording fails.
func (e *Engine) recordStatusComment(ctx context.Context, rctx Context, prNumber int, commentID int64, state, token string) {
	if err := e.Store.RecordStatusComment(ctx, rctx, prNumber, commentID, state, token); err != nil {
		e.logger().Warn("record status comment failed; marker adoption will recover",
			"repo", rctx.RepoFullName, "pr", prNumber, "error", err)
	}
}

func (e *Engine) releaseStatusClaim(ctx context.Context, rctx Context, prNumber int, token string) {
	if err := e.Store.ReleaseStatusClaim(ctx, rctx, prNumber, token); err != nil {
		e.logger().Warn("release status claim failed",
			"repo", rctx.RepoFullName, "pr", prNumber, "error", err)
	}
}

// findStatusComment locates Niuna's status comment by marker, or a
// legacy summary comment by heading, for adoption when no ID is
// recorded. Returns 0 when the PR has no status comment yet.
func (e *Engine) findStatusComment(ctx context.Context, installationID int64, repo string, prNumber int) (int64, error) {
	comments, err := e.GitHub.ListIssueComments(ctx, installationID, repo, prNumber)
	if err != nil {
		return 0, err
	}
	var legacyID int64
	for _, existing := range comments {
		if !existing.AuthorBot {
			continue
		}
		if strings.Contains(existing.Body, statusMarker) {
			return existing.ID, nil
		}
		if legacyID == 0 && isLegacySummaryComment(existing.Body) {
			legacyID = existing.ID
		}
	}
	return legacyID, nil
}

// isLegacySummaryComment matches summary comments posted before the
// status comment existed (heading, no status marker), so the first
// status transition edits that comment instead of posting a second
// summary. Command summary/explain headings deliberately do not match.
func isLegacySummaryComment(body string) bool {
	return strings.Contains(body, "RexiO Niuna review") &&
		!strings.Contains(body, commandMarker(CommandSummary)) &&
		!strings.Contains(body, commandMarker(CommandExplain))
}

// appendStatusLine records an approve/merge outcome on the status
// comment without clobbering the reviewed summary: the line lives in
// a delimited block at the end of the comment and replaces any
// previous status line. dedupeMarker, when already present in the
// comment, makes the call a no-op (once-per-head outcomes). When the
// PR has no status comment yet (or it was deleted), a minimal
// done-banner comment carrying the line is created. Best-effort by
// design: callers log and continue, because the approve/merge itself
// already happened.
func (e *Engine) appendStatusLine(ctx context.Context, rctx Context, pr githubapp.PullRequest, state, dedupeMarker, line string) error {
	installationID := rctx.GitHubInstallationID
	repo := rctx.RepoFullName
	claim, err := e.claimStatusComment(ctx, rctx, pr.Number, pr.HeadSHA, state, true)
	if err != nil {
		return err
	}
	defer e.releaseStatusClaim(ctx, rctx, pr.Number, claim.Token)

	commentID := claim.CommentID
	body := ""
	if commentID > 0 {
		existing, err := e.GitHub.GetIssueComment(ctx, installationID, repo, commentID)
		switch {
		case err == nil:
			body = existing.Body
		case githubapp.IsNotFound(err):
			commentID = 0 // deleted: recreate below
		default:
			return err
		}
	}
	if commentID == 0 {
		found, err := e.findStatusComment(ctx, installationID, repo, pr.Number)
		if err != nil {
			return err
		}
		if found > 0 {
			existing, err := e.GitHub.GetIssueComment(ctx, installationID, repo, found)
			if err != nil && !githubapp.IsNotFound(err) {
				return err
			}
			if err == nil {
				commentID = found
				body = existing.Body
			}
		}
	}
	if dedupeMarker != "" && strings.Contains(body, dedupeMarker) {
		return nil // this outcome is already on the comment
	}
	block := statusLineStart + "\n" + dedupeMarker + "\n" + line + "\n" + statusLineEnd + "\n"
	if body == "" {
		body = statusMarker + "\n" + bannerHeader(state) +
			"## RexiO Niuna\n\n" + block
	} else {
		body = strings.TrimRight(statusLinePattern.ReplaceAllString(body, "\n"), "\n") +
			"\n\n" + block
	}
	if commentID > 0 {
		err := e.GitHub.UpdateIssueComment(ctx, installationID, repo, commentID, body)
		if err == nil {
			e.recordStatusComment(ctx, rctx, pr.Number, commentID, state, claim.Token)
			return nil
		}
		if !githubapp.IsNotFound(err) {
			return err
		}
	}
	createdID, err := e.GitHub.CreateIssueComment(ctx, installationID, repo, pr.Number, body)
	if err != nil {
		return err
	}
	e.recordStatusComment(ctx, rctx, pr.Number, createdID, state, claim.Token)
	return nil
}

// postReviewingStatus flips the status comment to "review in
// progress" before any model work. Best-effort: a held claim means
// another trigger is already posting it, and a posting failure must
// not delay or fail the review itself — the final edit is the
// authoritative transition and adopts by marker if needed.
func (e *Engine) postReviewingStatus(ctx context.Context, rctx Context, installationID int64, repo string, pr githubapp.PullRequest) {
	body := RenderStatusComment(StatusCommentInput{
		Language: rctx.Language, State: StatusReviewing,
		HeadSHA: pr.HeadSHA, Plan: rctx.Plan,
	})
	if _, err := e.upsertStatusComment(ctx, rctx, installationID, repo,
		pr.Number, pr.HeadSHA, StatusReviewing, body, false); err != nil {
		if errors.Is(err, ErrStatusCommentHeld) {
			e.logger().Info("reviewing status already being posted by another trigger",
				"repo", repo, "pr", pr.Number)
			return
		}
		e.logger().Warn("post reviewing status failed; review continues",
			"repo", repo, "pr", pr.Number, "error", err)
	}
}

// postFailedStatus flips the status comment to the failed state so a
// PR never sits on "reviewing/fixing" forever after work stops.
// Best-effort: the job retry (or the next trigger) flips it back.
func (e *Engine) postFailedStatus(ctx context.Context, rctx Context, installationID int64, repo string, pr githubapp.PullRequest, detail string) {
	body := RenderStatusComment(StatusCommentInput{
		Language: rctx.Language, State: StatusFailed,
		HeadSHA: pr.HeadSHA, Plan: rctx.Plan, Detail: detail,
	})
	if _, err := e.upsertStatusComment(ctx, rctx, installationID, repo,
		pr.Number, pr.HeadSHA, StatusFailed, body, true); err != nil {
		e.logger().Warn("post failed status failed",
			"repo", repo, "pr", pr.Number, "error", err)
	}
}

// StatusCommentInput carries what the in-progress/failed status
// renderer needs. Detail is an optional extra paragraph (failure
// explanations); it must never contain model names, secrets, or code.
type StatusCommentInput struct {
	Language string // "en" or "bn"
	State    string // StatusReviewing, StatusFixing, or StatusFailed
	HeadSHA  string
	Plan     string
	Detail   string
}

// RenderStatusComment renders an in-progress or failed status
// comment. It carries the status marker and the animated state
// banner, and deliberately no delivery marker (see the lifecycle
// notes above).
func RenderStatusComment(input StatusCommentInput) string {
	bn := input.Language == "bn"
	var b strings.Builder
	b.WriteString(statusMarker)
	b.WriteString("\n")
	b.WriteString(bannerHeader(input.State))
	switch input.State {
	case StatusFixing:
		if bn {
			b.WriteString("## RexiO Niuna — fix চলছে\n\n")
			b.WriteString("Niuna এই PR-এর findings fix করছে। Fix শেষ হলে এই comment-এই commit-এর link দেওয়া হবে — ততক্ষণ PR branch-এ নিজে fix commit না করাই ভালো, যাতে দুটো fix একে অপরের সঙ্গে ধাক্কা না খায়।\n")
		} else {
			b.WriteString("## RexiO Niuna — fix in progress\n\n")
			b.WriteString("Niuna is fixing the review findings on this pull request. The result and commit link will appear in this comment — please hold off on pushing your own fix to this branch until it lands, so the two fixes do not race.\n")
		}
	case StatusFailed:
		if bn {
			b.WriteString("## RexiO Niuna — সম্পন্ন করা যায়নি\n\n")
			b.WriteString("Niuna এই কাজটা শেষ করতে পারেনি।\n")
		} else {
			b.WriteString("## RexiO Niuna — could not complete\n\n")
			b.WriteString("Niuna could not finish this work.\n")
		}
	default: // reviewing
		if bn {
			b.WriteString("## RexiO Niuna — review চলছে\n\n")
			b.WriteString("Niuna এই PR review করছে। Review শেষ হলে findings এই comment-এই দেওয়া হবে।\n")
		} else {
			b.WriteString("## RexiO Niuna — review in progress\n\n")
			b.WriteString("Niuna is reviewing this pull request. The findings will appear in this comment when the review completes.\n")
		}
	}
	if input.Detail != "" {
		b.WriteString("\n")
		b.WriteString(input.Detail)
		b.WriteString("\n")
	}
	writeCommandFooter(&b, input.HeadSHA, input.Plan, bn)
	return b.String()
}

// RenderFixedComment renders the fixed transition: the same status
// comment edited with the fix result. It carries the status marker,
// the fix command marker, and the delivery marker (final output for
// partial-failure recovery), plus the commit link and attempt count.
func RenderFixedComment(language, repoFullName, headRef, commitSHA, summary string, files []string, attempt int, deliveryID, plan string) string {
	if attempt < 1 {
		attempt = 1
	}
	bn := language == "bn"
	var b strings.Builder
	b.WriteString(statusMarker)
	b.WriteString("\n")
	b.WriteString(commandMarker(CommandFix))
	b.WriteString("\n")
	if deliveryID != "" {
		b.WriteString(deliveryMarker(deliveryID))
		b.WriteString("\n")
	}
	b.WriteString(bannerHeader(StatusFixed))
	if bn {
		b.WriteString("## RexiO Niuna — fix সম্পন্ন\n\n")
	} else {
		b.WriteString("## RexiO Niuna — fix complete\n\n")
	}
	if summary == "" {
		summary = "Applied fixes for the review findings."
	}
	fmt.Fprintf(&b, "%s\n\n", summary)
	commitURL := fmt.Sprintf("https://github.com/%s/commit/%s", repoFullName, commitSHA)
	if bn {
		fmt.Fprintf(&b, "Commit [%s](%s) `%s` branch-এ দেওয়া হয়েছে (attempt %d of %d):\n",
			shortSHA(commitSHA), commitURL, headRef, attempt, MaxFixAttempts)
	} else {
		fmt.Fprintf(&b, "Committed [%s](%s) to `%s` (attempt %d of %d):\n",
			shortSHA(commitSHA), commitURL, headRef, attempt, MaxFixAttempts)
	}
	for _, file := range files {
		fmt.Fprintf(&b, "- `%s`\n", file)
	}
	if bn {
		b.WriteString("\nNiuna নতুন head আবার review করবে; নিজের commit থেকে auto-fix আবার শুরু হয় না।\n")
	} else {
		b.WriteString("\nNiuna will re-review the new head; auto-fix does not retrigger from its own commit.\n")
	}
	writeCommandFooter(&b, commitSHA, plan, bn)
	return b.String()
}

// retryDetail explains a transient failure on the failed status
// comment: the job retries with backoff and flips the comment back
// to reviewing, so no human action is needed.
func retryDetail(language string) string {
	if language == "bn" {
		return "Niuna নিজে থেকেই আবার চেষ্টা করবে — তোমার কিছু করার দরকার নেই। বারবার এমন হলে `@rexio-niuna review` comment করে আবার শুরু করা যাবে।"
	}
	return "Niuna will retry automatically — no action is needed. If this persists, comment `@rexio-niuna review` to start again."
}

// diffInaccessibleDetail explains a permanent skip after the
// reviewing status was already posted.
func diffInaccessibleDetail(language string) string {
	if language == "bn" {
		return "এই PR-এর diff পড়া যাচ্ছে না (access বদলে গেছে হতে পারে), তাই review থামানো হয়েছে।"
	}
	return "This pull request's diff is no longer accessible, so the review was stopped."
}

// limitDetail explains a limit stop on the failed status comment;
// the once-per-cycle limit comment carries the reset date/upgrade.
func limitDetail(language string) string {
	if language == "bn" {
		return "এই cycle-এর review limit শেষ, তাই এই কাজটা চালানো হয়নি। Reset-এর তারিখ limit comment-এ দেওয়া আছে।"
	}
	return "The review limit for this cycle has been reached, so this work was not run. See the limit comment on this pull request for the reset date."
}

// repoOrPayload resolves the repository full name for status posts.
func repoOrPayload(rctx Context, payload jobPayload) string {
	if rctx.RepoFullName != "" {
		return rctx.RepoFullName
	}
	return payload.RepositoryFullName
}
