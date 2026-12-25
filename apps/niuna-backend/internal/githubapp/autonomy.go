package githubapp

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Autonomy client methods (owner decisions, 2026-12-25): opt-in
// per-repository auto-fix (commit to the PR branch), auto-approve,
// and auto-merge. Every method here is only called after the review
// engine has checked the repository toggles, plan, and safety rules;
// the client itself stays a thin GitHub API wrapper.
//
// Permission notes for the GitHub App registration:
//   - CreateApprovalReview / ListPullRequestReviews /
//     MergePullRequest / ListOpenPullRequests need Pull requests
//     read/write (already registered).
//   - ListCheckRuns needs Checks read (registered as read/write);
//     GetCombinedStatus needs Commit statuses read — without it the
//     call answers 403 and the merge evaluator treats legacy statuses
//     as unknown and does not merge (fail closed).
//   - The Git Data methods (blob/tree/commit/ref) need Contents
//     write. The App was registered with Contents read-only, so
//     auto-fix answers 403 until the owner upgrades the permission
//     and installations re-approve; the engine comments once and
//     stops instead of retrying.

// AppSlug is the registered GitHub App slug. It is the trusted
// identity for Niuna's own check runs and bot author; never identify
// Niuna by display name alone.
const AppSlug = "rexio-niuna"

// PRReview is one submitted pull-request review.
type PRReview struct {
	ID          int64
	State       string // APPROVED, CHANGES_REQUESTED, COMMENTED, DISMISSED, PENDING
	CommitID    string
	Author      string
	AuthorBot   bool
	SubmittedAt time.Time
}

// CreateApprovalReview submits an APPROVE review for commitSHA. Only
// called when auto-approve is enabled, the plan is paid, and the
// latest Niuna review has no Critical/Warning findings.
func (c *Client) CreateApprovalReview(ctx context.Context, installationID int64, repoFullName string, number int, commitSHA, body string) error {
	path := fmt.Sprintf("%s/pulls/%d/reviews", repoPath(repoFullName), number)
	return c.do(ctx, installationID, "create approval review", http.MethodPost, path, map[string]any{
		"commit_id": commitSHA,
		"event":     "APPROVE",
		"body":      body,
	}, nil)
}

const maxPRReviews = 1000

// ListPullRequestReviews returns submitted reviews oldest first,
// following pagination up to maxPRReviews. Used to avoid duplicate
// Niuna approvals and to evaluate whether the PR is approved.
func (c *Client) ListPullRequestReviews(ctx context.Context, installationID int64, repoFullName string, number int) ([]PRReview, error) {
	var all []PRReview
	for page := 1; ; page++ {
		var raw []struct {
			ID          int64     `json:"id"`
			State       string    `json:"state"`
			CommitID    string    `json:"commit_id"`
			SubmittedAt time.Time `json:"submitted_at"`
			User        struct {
				Login string `json:"login"`
				Type  string `json:"type"`
			} `json:"user"`
		}
		path := fmt.Sprintf("%s/pulls/%d/reviews?per_page=100&page=%d",
			repoPath(repoFullName), number, page)
		if err := c.do(ctx, installationID, "list pull request reviews",
			http.MethodGet, path, nil, &raw); err != nil {
			return nil, err
		}
		for _, item := range raw {
			all = append(all, PRReview{
				ID: item.ID, State: item.State, CommitID: item.CommitID,
				Author: item.User.Login, AuthorBot: item.User.Type == "Bot",
				SubmittedAt: item.SubmittedAt,
			})
		}
		if len(raw) < 100 || len(all) >= maxPRReviews {
			return all, nil
		}
	}
}

// CombinedStatus is the legacy commit-status rollup for one ref.
type CombinedStatus struct {
	State string // success, pending, failure
	Total int
}

// GetCombinedStatus returns the combined legacy status for a commit.
func (c *Client) GetCombinedStatus(ctx context.Context, installationID int64, repoFullName, ref string) (CombinedStatus, error) {
	var raw struct {
		State      string `json:"state"`
		TotalCount int    `json:"total_count"`
	}
	path := fmt.Sprintf("%s/commits/%s/status", repoPath(repoFullName),
		url.PathEscape(ref))
	if err := c.do(ctx, installationID, "get combined status",
		http.MethodGet, path, nil, &raw); err != nil {
		return CombinedStatus{}, err
	}
	return CombinedStatus{State: raw.State, Total: raw.TotalCount}, nil
}

// CheckRunStatus is one check run on a commit.
type CheckRunStatus struct {
	Name       string
	Status     string // queued, in_progress, completed
	Conclusion string // success, failure, neutral, cancelled, skipped, timed_out, action_required, stale
	AppSlug    string
}

const maxCheckRuns = 1000

// ListCheckRuns returns check runs for a commit, following pagination
// up to maxCheckRuns.
func (c *Client) ListCheckRuns(ctx context.Context, installationID int64, repoFullName, ref string) ([]CheckRunStatus, error) {
	var all []CheckRunStatus
	for page := 1; ; page++ {
		var raw struct {
			TotalCount int `json:"total_count"`
			CheckRuns  []struct {
				Name       string `json:"name"`
				Status     string `json:"status"`
				Conclusion string `json:"conclusion"`
				App        struct {
					Slug string `json:"slug"`
				} `json:"app"`
			} `json:"check_runs"`
		}
		path := fmt.Sprintf("%s/commits/%s/check-runs?per_page=100&page=%d",
			repoPath(repoFullName), url.PathEscape(ref), page)
		if err := c.do(ctx, installationID, "list check runs",
			http.MethodGet, path, nil, &raw); err != nil {
			return nil, err
		}
		for _, item := range raw.CheckRuns {
			all = append(all, CheckRunStatus{
				Name: item.Name, Status: item.Status,
				Conclusion: item.Conclusion, AppSlug: item.App.Slug,
			})
		}
		if len(raw.CheckRuns) < 100 || len(all) >= maxCheckRuns ||
			len(all) >= raw.TotalCount {
			return all, nil
		}
	}
}

// MergeResult is a successful pull-request merge.
type MergeResult struct {
	SHA     string
	Merged  bool
	Message string
}

// MergePullRequest merges a PR with the given method ("squash" for
// auto-merge). headSHA pins the merge to the evaluated head: GitHub
// refuses when the head moved. Branch protection is never bypassed —
// a refusal (403/405/409) is returned for the caller to report once.
func (c *Client) MergePullRequest(ctx context.Context, installationID int64, repoFullName string, number int, headSHA, method string) (MergeResult, error) {
	var raw struct {
		SHA     string `json:"sha"`
		Merged  bool   `json:"merged"`
		Message string `json:"message"`
	}
	path := fmt.Sprintf("%s/pulls/%d/merge", repoPath(repoFullName), number)
	err := c.do(ctx, installationID, "merge pull request", http.MethodPut, path, map[string]any{
		"sha":          headSHA,
		"merge_method": method,
	}, &raw)
	if err != nil {
		return MergeResult{}, err
	}
	return MergeResult{SHA: raw.SHA, Merged: raw.Merged, Message: raw.Message}, nil
}

const maxOpenPullRequests = 300

// ListOpenPullRequests returns open PRs (number, head SHA/ref, draft,
// author) following pagination up to maxOpenPullRequests. The merge
// watcher uses it to resolve `status` webhook events, which carry a
// commit SHA but no PR number.
func (c *Client) ListOpenPullRequests(ctx context.Context, installationID int64, repoFullName string) ([]PullRequest, error) {
	var all []PullRequest
	for page := 1; ; page++ {
		var raw []struct {
			Number int  `json:"number"`
			Draft  bool `json:"draft"`
			User   struct {
				Login string `json:"login"`
				Type  string `json:"type"`
			} `json:"user"`
			Head struct {
				SHA  string `json:"sha"`
				Ref  string `json:"ref"`
				Repo *struct {
					FullName string `json:"full_name"`
					Fork     bool   `json:"fork"`
				} `json:"repo"`
			} `json:"head"`
			Base struct {
				Ref  string `json:"ref"`
				Repo *struct {
					FullName string `json:"full_name"`
				} `json:"repo"`
			} `json:"base"`
		}
		path := fmt.Sprintf("%s/pulls?state=open&per_page=100&page=%d",
			repoPath(repoFullName), page)
		if err := c.do(ctx, installationID, "list open pull requests",
			http.MethodGet, path, nil, &raw); err != nil {
			return nil, err
		}
		for _, item := range raw {
			pr := PullRequest{
				Number: item.Number, State: "open", Draft: item.Draft,
				Author: item.User.Login, AuthorBot: item.User.Type == "Bot",
				HeadSHA: item.Head.SHA, HeadRef: item.Head.Ref,
				BaseRef: item.Base.Ref,
			}
			if item.Head.Repo != nil {
				pr.HeadRepoFullName = item.Head.Repo.FullName
				pr.HeadRepoFork = item.Head.Repo.Fork
			}
			if item.Base.Repo != nil {
				pr.BaseRepoFullName = item.Base.Repo.FullName
			}
			all = append(all, pr)
		}
		if len(raw) < 100 || len(all) >= maxOpenPullRequests {
			return all, nil
		}
	}
}

// --- Git Data API (auto-fix commits) ---------------------------------------

// GetCommitTreeSHA returns the tree SHA of one commit, the base tree
// for an auto-fix commit.
func (c *Client) GetCommitTreeSHA(ctx context.Context, installationID int64, repoFullName, commitSHA string) (string, error) {
	var raw struct {
		Tree struct {
			SHA string `json:"sha"`
		} `json:"tree"`
	}
	path := fmt.Sprintf("%s/git/commits/%s", repoPath(repoFullName),
		url.PathEscape(commitSHA))
	if err := c.do(ctx, installationID, "get commit", http.MethodGet, path, nil, &raw); err != nil {
		return "", err
	}
	return raw.Tree.SHA, nil
}

// CreateBlob uploads one file's full new content and returns its SHA.
// Content lives in memory only; it is never stored by Niuna.
func (c *Client) CreateBlob(ctx context.Context, installationID int64, repoFullName, content string) (string, error) {
	var raw struct {
		SHA string `json:"sha"`
	}
	path := repoPath(repoFullName) + "/git/blobs"
	err := c.do(ctx, installationID, "create blob", http.MethodPost, path, map[string]any{
		"content":  content,
		"encoding": "utf-8",
	}, &raw)
	return raw.SHA, err
}

// TreeEntry is one entry of a Git tree creation.
type TreeEntry struct {
	Path string
	Mode string // "100644" for regular files
	Type string // "blob"
	SHA  string
}

// CreateTree creates a tree on top of baseTreeSHA with the given
// entries replaced/added.
func (c *Client) CreateTree(ctx context.Context, installationID int64, repoFullName, baseTreeSHA string, entries []TreeEntry) (string, error) {
	type entryJSON struct {
		Path string `json:"path"`
		Mode string `json:"mode"`
		Type string `json:"type"`
		SHA  string `json:"sha"`
	}
	list := make([]entryJSON, 0, len(entries))
	for _, entry := range entries {
		list = append(list, entryJSON(entry))
	}
	var raw struct {
		SHA string `json:"sha"`
	}
	path := repoPath(repoFullName) + "/git/trees"
	err := c.do(ctx, installationID, "create tree", http.MethodPost, path, map[string]any{
		"base_tree": baseTreeSHA,
		"tree":      list,
	}, &raw)
	return raw.SHA, err
}

// CreateCommit creates one commit with the given parents. The caller
// passes the current PR head as the single parent, so the auto-fix
// commit is a fast-forward on the PR branch.
func (c *Client) CreateCommit(ctx context.Context, installationID int64, repoFullName, message, treeSHA string, parents []string) (string, error) {
	var raw struct {
		SHA string `json:"sha"`
	}
	path := repoPath(repoFullName) + "/git/commits"
	err := c.do(ctx, installationID, "create commit", http.MethodPost, path, map[string]any{
		"message": message,
		"tree":    treeSHA,
		"parents": parents,
	}, &raw)
	return raw.SHA, err
}

// UpdateBranchRef moves refs/heads/<branch> to sha without force.
// GitHub refuses a non-fast-forward update, so a head that moved
// since evaluation fails instead of being overwritten.
func (c *Client) UpdateBranchRef(ctx context.Context, installationID int64, repoFullName, branch, sha string) error {
	segments := strings.Split(branch, "/")
	for i, segment := range segments {
		segments[i] = url.PathEscape(segment)
	}
	path := fmt.Sprintf("%s/git/refs/heads/%s", repoPath(repoFullName),
		strings.Join(segments, "/"))
	return c.do(ctx, installationID, "update branch ref", http.MethodPatch, path, map[string]any{
		"sha":   sha,
		"force": false,
	}, nil)
}
