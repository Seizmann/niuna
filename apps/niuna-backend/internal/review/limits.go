package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/githubapp"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/jobs"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/plan"
)

// Plan review limits per monthly cycle (REQUIREMENT.md section 2
// DECISION). Every auto review, incremental re-review, and command
// counts as 1. Enforcement reads the effective plan: the stored
// billing plan, upgraded to paid while a star trial is active
// (internal/plan).
const (
	FreeReviewLimit = 50
	PaidReviewLimit = 500
	// FreeRepositoryLimit mirrors the free-plan active-repository cap
	// enforced at installation tracking time.
	FreeRepositoryLimit = 2
)

// ReviewLimit returns the monthly review limit for a plan. Unknown
// plans fail closed to the free limit.
func ReviewLimit(plan string) int {
	if plan == "paid" {
		return PaidReviewLimit
	}
	return FreeReviewLimit
}

// UsageWindow resolves the counting window, limit, and effective
// plan for one installation at now, shared by limit enforcement
// (ClaimUsage) and the dashboard usage display so both always agree.
//
// Star-trial rules (owner decision 2026-12-25):
//   - While the trial is active, the window is the trial itself,
//     [trial_claimed_at, trial_ends_at), with the paid limit (500).
//     Usage before the claim does not consume trial quota.
//   - Otherwise the window is the monthly anchored cycle, but usage
//     created inside [trial_claimed_at, trial_ends_at) is excluded
//     (excludeTrial=true): trial usage never eats the free allowance,
//     including in the cycle the trial started in and after expiry.
//     A stored-paid installation that once trialled keeps the same
//     exclusion; it only ever widens quota, never narrows it.
//
// Pro-grant rules (owner decisions 2026-12-26): an active grant
// (referral reward, admin gift, creator invite) makes the effective
// plan paid with the 500 limit, but the counting window stays the
// monthly anchored cycle — a grant never moves the cycle anchor or
// resets the window, so usage earlier in the cycle still counts and
// there is no window-reset exploit. The trial window above still
// wins while the trial itself runs (a grant stacked during the
// trial extends grant_ends_at past trial_ends_at and takes over on
// the monthly window when the trial ends).
func UsageWindow(stored string, trialClaimedAt, trialEndsAt,
	grantEndsAt *time.Time,
	cycleAnchor, now time.Time) (start, end time.Time, effective string, excludeTrial bool) {
	effective = plan.Effective(stored, trialEndsAt, grantEndsAt, now)
	if trialClaimedAt != nil && plan.TrialActive(trialEndsAt, now) {
		return trialClaimedAt.UTC(), trialEndsAt.UTC(), effective, false
	}
	start, end = CycleWindow(cycleAnchor.UTC(), now.UTC())
	return start, end, effective, trialClaimedAt != nil && trialEndsAt != nil
}

// LimitReachedError means the installation has exhausted its review
// limit for the current cycle. It is permanent for this cycle: the
// job posts (at most once per PR per cycle) an upgrade comment and
// completes without counting usage or retrying.
type LimitReachedError struct {
	Plan       string
	Limit      int
	CycleStart time.Time
	CycleEnd   time.Time
}

func (e *LimitReachedError) Error() string {
	return fmt.Sprintf("plan limit reached: %s plan allows %d reviews per cycle (cycle ends %s)",
		e.Plan, e.Limit, e.CycleEnd.Format(time.RFC3339))
}

// AsLimitReached extracts a *LimitReachedError from err, if present.
func AsLimitReached(err error) (*LimitReachedError, bool) {
	var limitErr *LimitReachedError
	if errors.As(err, &limitErr) {
		return limitErr, true
	}
	return nil, false
}

// CycleWindow returns the [start, end) monthly cycle containing now,
// anchored on the install/billing date. The anchor day is preserved
// across short months: a Jan 31 anchor yields Feb 28 (Feb 29 in leap
// years) and then Mar 31 again, because each boundary is computed
// from the original anchor rather than from the previous boundary.
// Time of day and location come from the anchor; callers pass UTC.
func CycleWindow(anchor, now time.Time) (start, end time.Time) {
	if now.Before(anchor) {
		return anchor, addMonthsAnchored(anchor, 1)
	}
	months := (now.Year()-anchor.Year())*12 + int(now.Month()) - int(anchor.Month())
	start = addMonthsAnchored(anchor, months)
	if start.After(now) {
		months--
		start = addMonthsAnchored(anchor, months)
	}
	return start, addMonthsAnchored(anchor, months+1)
}

// addMonthsAnchored adds whole months to anchor, clamping the day to
// the target month's length while keeping the anchor day for later
// additions computed from the same anchor.
func addMonthsAnchored(anchor time.Time, months int) time.Time {
	year, month, day := anchor.Date()
	total := int(month) - 1 + months
	year += total / 12
	month = time.Month(total%12 + 1)
	if last := daysInMonth(year, month); day > last {
		day = last
	}
	hour, min, sec := anchor.Clock()
	return time.Date(year, month, day, hour, min, sec,
		anchor.Nanosecond(), anchor.Location())
}

func daysInMonth(year int, month time.Month) int {
	// Day 0 of the next month is the last day of this month.
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// usageLimitMarker identifies the usage-limit comment for one cycle,
// so it is posted at most once per PR per cycle and again (as a new
// comment) in a later cycle. Invisible in rendered Markdown.
func usageLimitMarker(cycleStart time.Time) string {
	return fmt.Sprintf("<!-- rexio-niuna:limit:usage:%d -->", cycleStart.Unix())
}

// repoLimitMarker identifies the free-repository-limit comment, posted
// at most once per PR.
const repoLimitMarker = "<!-- rexio-niuna:limit:repository -->"

// RenderUsageLimitComment renders the upgrade prompt posted when the
// monthly review limit is exhausted. It never exposes model names.
func RenderUsageLimitComment(language string, limitErr *LimitReachedError) string {
	var b strings.Builder
	b.WriteString(usageLimitMarker(limitErr.CycleStart))
	b.WriteString("\n" + bannerHeader(BannerHeader) + "## RexiO Niuna\n\n")
	reset := limitErr.CycleEnd.UTC().Format("2 January 2006")
	if language == "bn" {
		fmt.Fprintf(&b, "এই cycle-এর review limit শেষ — %s plan-এ প্রতি মাসে %dটা review থাকে। "+
			"Limit reset হবে %s-এ। ততদিন Niuna নতুন review বা command চালাবে না; "+
			"আগে থেকে চলতে থাকা কাজ শেষ হবে।\n\n"+
			"আরও review আর unlimited repository-র জন্য [RexiO Niuna](https://niuna.rexio.pro)-তে upgrade করো।\n",
			limitErr.Plan, limitErr.Limit, reset)
	} else {
		fmt.Fprintf(&b, "You've used all %d reviews included in the %s plan for this cycle. "+
			"Niuna won't run new reviews or commands until the limit resets on %s; "+
			"work already in progress will finish.\n\n"+
			"For more reviews and unlimited repositories, upgrade at [RexiO Niuna](https://niuna.rexio.pro).\n",
			limitErr.Limit, limitErr.Plan, reset)
	}
	return b.String()
}

// RenderRepoLimitComment renders the prompt posted on a repository
// beyond the free plan's active-repository limit.
func RenderRepoLimitComment(language string) string {
	var b strings.Builder
	b.WriteString(repoLimitMarker)
	b.WriteString("\n" + bannerHeader(BannerHeader) + "## RexiO Niuna\n\n")
	if language == "bn" {
		fmt.Fprintf(&b, "এই repository-টা এখন review করা হচ্ছে না — free plan-এ %dটা active repository থাকে, "+
			"আর সেই slotগুলো অন্য repository ব্যবহার করছে।\n\n"+
			"Unlimited repository আর প্রতি মাসে %dটা review-এর জন্য [RexiO Niuna](https://niuna.rexio.pro)-তে upgrade করো, "+
			"অথবা installation settings থেকে কোন repository active থাকবে বেছে নাও।\n",
			FreeRepositoryLimit, PaidReviewLimit)
	} else {
		fmt.Fprintf(&b, "This repository isn't being reviewed right now — the free plan covers %d active repositories, "+
			"and those slots are used by other repositories.\n\n"+
			"For unlimited repositories and %d reviews a month, upgrade at [RexiO Niuna](https://niuna.rexio.pro), "+
			"or choose which repositories stay active in the installation settings.\n",
			FreeRepositoryLimit, PaidReviewLimit)
	}
	return b.String()
}

// postLimitCommentOnce creates the marker comment unless Niuna already
// posted one with the same marker on this PR. Searching by marker
// keeps the database metadata-only. A comment that cannot be posted
// (deleted PR, revoked access) is a silent permanent skip.
func (e *Engine) postLimitCommentOnce(ctx context.Context, installationID int64, repo string, prNumber int, marker, body string) error {
	comments, err := e.GitHub.ListIssueComments(ctx, installationID, repo, prNumber)
	if err != nil {
		if githubapp.IsNotFound(err) || githubapp.IsForbidden(err) {
			e.logger().Warn("limit comment skipped: comments not accessible", "error", err)
			return nil
		}
		return err
	}
	for _, existing := range comments {
		if existing.AuthorBot && strings.Contains(existing.Body, marker) {
			return nil
		}
	}
	if _, err := e.GitHub.CreateIssueComment(ctx, installationID, repo, prNumber, body); err != nil {
		if githubapp.IsNotFound(err) || githubapp.IsForbidden(err) {
			e.logger().Warn("limit comment not postable; skipping", "error", err)
			return nil
		}
		return err
	}
	return nil
}

// postUsageLimitComment posts the once-per-PR-per-cycle upgrade prompt
// for an exhausted review limit. No usage is counted.
func (e *Engine) postUsageLimitComment(ctx context.Context, rctx Context, payload jobPayload, limitErr *LimitReachedError) error {
	repo := rctx.RepoFullName
	if repo == "" {
		repo = payload.RepositoryFullName
	}
	e.logger().Info("plan limit reached; posting upgrade comment",
		"plan", limitErr.Plan, "limit", limitErr.Limit,
		"cycle_end", limitErr.CycleEnd, "repo", repo, "pr", payload.PRNumber)
	return e.postLimitCommentOnce(ctx, payload.GitHubInstallationID, repo,
		payload.PRNumber, usageLimitMarker(limitErr.CycleStart),
		RenderUsageLimitComment(rctx.Language, limitErr))
}

// repoLimitEligible reports whether an inactive repository should get
// the free-repository-limit comment instead of a silent skip:
// installation active, repository enabled and not removed, free plan,
// but not active because the active slots are taken. Disabled,
// removed, and suspended cases stay silent.
func repoLimitEligible(rctx Context) bool {
	return rctx.InstallationStatus == "active" && !rctx.RepoRemoved &&
		rctx.RepoEnabled && !rctx.RepoActive && rctx.Plan != "paid"
}

// postRepoLimitComment posts the once-per-PR repository-limit prompt.
func (e *Engine) postRepoLimitComment(ctx context.Context, rctx Context, payload jobPayload) error {
	repo := rctx.RepoFullName
	if repo == "" {
		repo = payload.RepositoryFullName
	}
	e.logger().Info("repository beyond free-plan active limit; posting upgrade comment",
		"repo", repo, "pr", payload.PRNumber)
	return e.postLimitCommentOnce(ctx, payload.GitHubInstallationID, repo,
		payload.PRNumber, repoLimitMarker, RenderRepoLimitComment(rctx.Language))
}

// HandleLimitComment processes a limit_comment job, enqueued when a PR
// or command arrives on a repository beyond the free plan's active
// limit. Command-triggered jobs keep command authorization: only the
// PR author or a collaborator can make Niuna comment. If the
// repository has become active (or disabled/removed, or the plan
// upgraded) since enqueue, the job is a silent no-op and normal
// review flow takes over on the next event.
func (e *Engine) HandleLimitComment(ctx context.Context, job jobs.Job) error {
	var payload jobPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return fmt.Errorf("parse limit comment job payload: %w", err)
	}
	if payload.GitHubInstallationID <= 0 || payload.GitHubRepositoryID <= 0 ||
		payload.PRNumber <= 0 {
		return fmt.Errorf("limit comment job payload missing ids")
	}
	rctx, err := e.Store.LoadContext(ctx,
		payload.GitHubInstallationID, payload.GitHubRepositoryID, payload.PRNumber)
	if errors.Is(err, ErrUnknownContext) {
		return nil
	}
	if err != nil {
		return err
	}
	if !repoLimitEligible(rctx) {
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
			return nil
		}
		return err
	}
	if pr.State != "open" {
		return nil
	}
	if payload.Command != "" {
		// Command-triggered: same authorization as commands, so
		// strangers cannot make the bot comment. Draft/bot PRs keep
		// command semantics (summary/explain would run there), so
		// only the authorization gate applies.
		comment, err := e.fetchTriggerComment(ctx, installationID, repo, payload)
		if err != nil {
			if githubapp.IsNotFound(err) || githubapp.IsForbidden(err) {
				return nil
			}
			return err
		}
		authorized, err := e.authorizeCommand(ctx, installationID, repo, pr, payload, comment)
		if err != nil {
			return err
		}
		if !authorized {
			return nil
		}
	} else if pr.Draft || pr.AuthorBot {
		// PR-event-triggered: draft and bot PRs stay silent, matching
		// auto-review behavior.
		return nil
	}
	return e.postRepoLimitComment(ctx, rctx, payload)
}

// claimForRecovery re-admits a delivery whose output is already
// posted. An existing pending claim is taken over (it already holds
// a reservation); when no claim exists and the limit is exhausted,
// recovery proceeds without a claim because the work already
// happened and must be counted, not blocked. The returned token is
// empty in that case, which is safe: the limit path inserted no row.
func (e *Engine) claimForRecovery(ctx context.Context, rctx Context, prNumber int, usageKind, deliveryID string) (string, error) {
	claim, err := e.Store.ClaimUsage(ctx, rctx, prNumber, usageKind, deliveryID)
	if _, ok := AsLimitReached(err); ok {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if claim.Status == UsageCompleted {
		return "", nil
	}
	return claim.Token, nil
}
