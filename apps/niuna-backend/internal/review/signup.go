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

// Account-required gate (owner decision, 2026-12-26): installing the
// GitHub App alone does not start Niuna. Until a website account is
// linked to the installation (a user_installations row, created at
// sign-in), Niuna runs no reviews, commands, or fixes and consumes
// no quota; it posts one animated signup notice per PR instead. Any
// linked account counts, so an organization installation is linked
// once any member signs in. Once linked, the next PR event or
// command flows normally.

// signupMarker identifies the signup notice comment, posted at most
// once per PR. Invisible in rendered Markdown.
const signupMarker = "<!-- rexio-niuna:signup-required -->"

// RenderSignupComment renders the account-required notice.
func RenderSignupComment(language string) string {
	var b strings.Builder
	b.WriteString(signupMarker)
	b.WriteString("\n" + bannerHeader(StatusSignup) + "## RexiO Niuna\n\n")
	if language == "bn" {
		b.WriteString("Niuna এখনো এই installation-এর জন্য চালু হয়নি — আগে একটা free account খুলতে হবে।\n\n" +
			"1. [niuna.rexio.pro](https://niuna.rexio.pro)-তে যাও\n" +
			"2. GitHub দিয়ে sign in করো (এই installation-টা তখনই link হয়ে যাবে)\n" +
			"3. এরপর থেকে Niuna প্রতিটা PR review করবে — free plan-এ 2টা repository, মাসে 50টা review\n\n" +
			"Account link না হওয়া পর্যন্ত Niuna কোনো review, command বা fix চালাবে না, আর কোনো quota-ও খরচ হবে না।\n")
	} else {
		b.WriteString("Niuna isn't active for this installation yet — create your free account first.\n\n" +
			"1. Go to [niuna.rexio.pro](https://niuna.rexio.pro)\n" +
			"2. Sign in with GitHub (this installation links to your account automatically)\n" +
			"3. From then on Niuna reviews every pull request — the free plan covers 2 repositories and 50 reviews a month\n\n" +
			"Until an account is linked, Niuna runs no reviews, commands, or fixes, and consumes no quota. " +
			"Already signed in? Open your [dashboard](https://niuna.rexio.pro/dashboard) and push a new commit or comment `@rexio-niuna review`.\n")
	}
	return b.String()
}

// postSignupNotice posts the once-per-PR signup comment. The caller
// has already established the installation is unlinked.
func (e *Engine) postSignupNotice(ctx context.Context, rctx Context, payload jobPayload) error {
	repo := rctx.RepoFullName
	if repo == "" {
		repo = payload.RepositoryFullName
	}
	e.logger().Info("account required; posting signup notice",
		"repo", repo, "pr", payload.PRNumber)
	return e.postLimitCommentOnce(ctx, payload.GitHubInstallationID, repo,
		payload.PRNumber, signupMarker, RenderSignupComment(rctx.Language))
}

// HandleSignupNotice processes a signup_notice job, enqueued instead
// of review/command work when the installation has no linked
// website account. If an account was linked after enqueue, the job
// is a silent no-op and normal flow takes over on the next event.
// Command-triggered jobs keep command authorization so strangers
// cannot make the bot comment.
func (e *Engine) HandleSignupNotice(ctx context.Context, job jobs.Job) error {
	var payload jobPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return fmt.Errorf("parse signup notice job payload: %w", err)
	}
	if payload.GitHubInstallationID <= 0 || payload.GitHubRepositoryID <= 0 ||
		payload.PRNumber <= 0 {
		return fmt.Errorf("signup notice job payload missing ids")
	}
	rctx, err := e.Store.LoadContext(ctx,
		payload.GitHubInstallationID, payload.GitHubRepositoryID, payload.PRNumber)
	if errors.Is(err, ErrUnknownContext) {
		return nil
	}
	if err != nil {
		return err
	}
	if !rctx.AccountUnlinked || rctx.InstallationStatus != "active" ||
		rctx.RepoRemoved || !rctx.RepoEnabled {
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
		return nil
	}
	return e.postSignupNotice(ctx, rctx, payload)
}
