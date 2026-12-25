package githubapp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// APIError is a non-2xx GitHub API response. It carries the status code
// and GitHub's short message only — never tokens or response bodies.
type APIError struct {
	StatusCode int
	Message    string
	Op         string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s: github returned %d: %s", e.Op, e.StatusCode, e.Message)
}

// IsNotFound reports whether err is a GitHub 404 (repo/PR/comment gone or
// access revoked — GitHub hides private resources behind 404).
func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}

// IsValidation reports whether err is a GitHub 422 (e.g. an inline review
// comment whose line is not part of the diff).
func IsValidation(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusUnprocessableEntity
}

// IsMethodNotAllowed reports whether err is a GitHub 405. The merge
// endpoint answers 405 when a PR is not mergeable (branch protection
// requirements unmet, conflicts, or checks still required).
func IsMethodNotAllowed(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) &&
		apiErr.StatusCode == http.StatusMethodNotAllowed
}

// IsForbidden reports whether err is a GitHub 403 (access revoked or
// rate limited; the message distinguishes them).
func IsForbidden(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden
}

// IsRateLimited reports whether err is a GitHub rate-limit response
// (429, or 403 whose message names the rate limit).
func IsRateLimited(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.StatusCode == http.StatusTooManyRequests ||
		(apiErr.StatusCode == http.StatusForbidden &&
			strings.Contains(strings.ToLower(apiErr.Message), "rate limit"))
}

// PullRequest is the review engine's view of a PR. Title/body are
// untrusted input, held in memory only, never stored or logged.
type PullRequest struct {
	Number    int
	State     string // "open" or "closed"
	Draft     bool
	Merged    bool
	Title     string
	Body      string
	Author    string
	AuthorBot bool
	HeadSHA   string
	HeadRef   string
	BaseSHA   string
	BaseRef   string
	// HeadRepoFullName is empty when the head repository was deleted.
	// A head repo different from the base repo means a fork PR, which
	// auto-fix must never push to (autonomy boundaries, 2026-12-25).
	HeadRepoFullName string
	HeadRepoFork     bool
	BaseRepoFullName string
	MergeableState   string
}

// IsFork reports whether the PR head lives in a different repository
// than the base (or the head repository is gone, which fails closed).
func (pr PullRequest) IsFork() bool {
	return pr.HeadRepoFork || pr.HeadRepoFullName == "" ||
		(pr.BaseRepoFullName != "" &&
			!strings.EqualFold(pr.HeadRepoFullName, pr.BaseRepoFullName))
}

// PRFile is one changed file with its unified-diff patch (empty for
// binary files and files GitHub considers too large).
type PRFile struct {
	Filename         string
	PreviousFilename string
	Status           string // added, modified, removed, renamed, copied, changed, unchanged
	Additions        int
	Deletions        int
	Changes          int
	Patch            string
}

// InlineComment is one review comment anchored to a diff line. Side is
// always RIGHT (the new version) in the review engine.
type InlineComment struct {
	Path string
	Line int
	Body string
}

// CheckRun is a created/updated check run.
type CheckRun struct {
	ID      int64
	HTMLURL string
}

// maxAPIResponseBytes caps GitHub API response reads.
const maxAPIResponseBytes = 32 << 20

// do performs one installation-authenticated API request and decodes the
// JSON response into out (when non-nil). Transient failures (network,
// 429, 5xx) are retried with bounded backoff; other 4xx return at once.
func (c *Client) do(ctx context.Context, installationID int64, op, method, path string, body any, out any) error {
	token, err := c.InstallationToken(ctx, installationID)
	if err != nil {
		return err
	}
	var payload []byte
	if body != nil {
		payload, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("%s: marshal request: %w", op, err)
		}
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt) * time.Second):
			}
		}
		status, respBody, err := c.doOnce(ctx, token, method, path, payload)
		if err != nil {
			lastErr = fmt.Errorf("%s: %w", op, err)
			continue
		}
		if status >= 200 && status < 300 {
			if out != nil && len(respBody) > 0 {
				if err := json.Unmarshal(respBody, out); err != nil {
					return fmt.Errorf("%s: parse response: %w", op, err)
				}
			}
			return nil
		}
		apiErr := &APIError{StatusCode: status, Message: githubErrorMessage(respBody), Op: op}
		if status == http.StatusTooManyRequests || status >= 500 {
			lastErr = apiErr
			continue
		}
		return apiErr
	}
	return lastErr
}

func (c *Client) doOnce(ctx context.Context, token, method, path string, payload []byte) (int, []byte, error) {
	var reader io.Reader
	if payload != nil {
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return 0, nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", c.userAgent)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxAPIResponseBytes))
	if err != nil {
		return 0, nil, fmt.Errorf("read response: %w", err)
	}
	return resp.StatusCode, respBody, nil
}

func repoPath(fullName string) string {
	owner, repo, _ := strings.Cut(fullName, "/")
	return "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo)
}

// GetPullRequest fetches one PR.
func (c *Client) GetPullRequest(ctx context.Context, installationID int64, repoFullName string, number int) (PullRequest, error) {
	var raw struct {
		Number int    `json:"number"`
		State  string `json:"state"`
		Draft  bool   `json:"draft"`
		Merged bool   `json:"merged"`
		Title  string `json:"title"`
		Body   string `json:"body"`
		User   struct {
			Login string `json:"login"`
			Type  string `json:"type"`
		} `json:"user"`
		MergeableState string `json:"mergeable_state"`
		Head           struct {
			SHA  string `json:"sha"`
			Ref  string `json:"ref"`
			Repo *struct {
				FullName string `json:"full_name"`
				Fork     bool   `json:"fork"`
			} `json:"repo"`
		} `json:"head"`
		Base struct {
			SHA  string `json:"sha"`
			Ref  string `json:"ref"`
			Repo *struct {
				FullName string `json:"full_name"`
			} `json:"repo"`
		} `json:"base"`
	}
	path := fmt.Sprintf("%s/pulls/%d", repoPath(repoFullName), number)
	if err := c.do(ctx, installationID, "get pull request", http.MethodGet, path, nil, &raw); err != nil {
		return PullRequest{}, err
	}
	pr := PullRequest{
		Number: raw.Number, State: raw.State, Draft: raw.Draft, Merged: raw.Merged,
		Title: raw.Title, Body: raw.Body,
		Author: raw.User.Login, AuthorBot: raw.User.Type == "Bot",
		HeadSHA: raw.Head.SHA, HeadRef: raw.Head.Ref,
		BaseSHA: raw.Base.SHA, BaseRef: raw.Base.Ref,
		MergeableState: raw.MergeableState,
	}
	if raw.Head.Repo != nil {
		pr.HeadRepoFullName = raw.Head.Repo.FullName
		pr.HeadRepoFork = raw.Head.Repo.Fork
	}
	if raw.Base.Repo != nil {
		pr.BaseRepoFullName = raw.Base.Repo.FullName
	}
	return pr, nil
}

type prFileJSON struct {
	Filename         string `json:"filename"`
	PreviousFilename string `json:"previous_filename"`
	Status           string `json:"status"`
	Additions        int    `json:"additions"`
	Deletions        int    `json:"deletions"`
	Changes          int    `json:"changes"`
	Patch            string `json:"patch"`
}

func toPRFiles(raw []prFileJSON) []PRFile {
	files := make([]PRFile, 0, len(raw))
	for _, f := range raw {
		files = append(files, PRFile(f))
	}
	return files
}

// maxPRFiles caps pagination. GitHub lists at most 3000 PR files; the
// review engine's own caps make anything past this partial anyway.
const maxPRFiles = 1000

// ListPullRequestFiles returns all changed files with patches, following
// pagination up to maxPRFiles.
func (c *Client) ListPullRequestFiles(ctx context.Context, installationID int64, repoFullName string, number int) ([]PRFile, error) {
	var all []PRFile
	for page := 1; ; page++ {
		var raw []prFileJSON
		path := fmt.Sprintf("%s/pulls/%d/files?per_page=100&page=%d",
			repoPath(repoFullName), number, page)
		if err := c.do(ctx, installationID, "list pull request files", http.MethodGet, path, nil, &raw); err != nil {
			return nil, err
		}
		all = append(all, toPRFiles(raw)...)
		if len(raw) < 100 || len(all) >= maxPRFiles {
			return all, nil
		}
	}
}

// CompareFiles returns files changed between base and head SHAs (the
// incremental-review diff). A 404 means the base is unknown to GitHub
// (force-push/rebase); callers fall back to a full review.
func (c *Client) CompareFiles(ctx context.Context, installationID int64, repoFullName, baseSHA, headSHA string) ([]PRFile, error) {
	var raw struct {
		Files []prFileJSON `json:"files"`
	}
	path := fmt.Sprintf("%s/compare/%s...%s", repoPath(repoFullName),
		url.PathEscape(baseSHA), url.PathEscape(headSHA))
	if err := c.do(ctx, installationID, "compare commits", http.MethodGet, path, nil, &raw); err != nil {
		return nil, err
	}
	return toPRFiles(raw.Files), nil
}

// GetFileContent returns a file's text content at ref, capped at
// maxBytes. found=false when the file does not exist (404 is normal for
// optional rules files). Content is untrusted input, memory only.
func (c *Client) GetFileContent(ctx context.Context, installationID int64, repoFullName, path, ref string, maxBytes int) (content string, found bool, err error) {
	var raw struct {
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
		Size     int    `json:"size"`
	}
	escaped := strings.ReplaceAll(url.PathEscape(path), "%2F", "/")
	apiPath := fmt.Sprintf("%s/contents/%s?ref=%s", repoPath(repoFullName),
		escaped, url.QueryEscape(ref))
	if err := c.do(ctx, installationID, "get file content", http.MethodGet, apiPath, nil, &raw); err != nil {
		if IsNotFound(err) {
			return "", false, nil
		}
		return "", false, err
	}
	if raw.Encoding != "base64" {
		return "", false, nil
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(raw.Content, "\n", ""))
	if err != nil {
		return "", false, fmt.Errorf("decode file content: %w", err)
	}
	if maxBytes > 0 && len(decoded) > maxBytes {
		decoded = decoded[:maxBytes]
	}
	return string(decoded), true, nil
}

// CreateIssueComment posts a PR timeline comment (the summary comment)
// and returns its ID.
func (c *Client) CreateIssueComment(ctx context.Context, installationID int64, repoFullName string, number int, body string) (int64, error) {
	var raw struct {
		ID int64 `json:"id"`
	}
	path := fmt.Sprintf("%s/issues/%d/comments", repoPath(repoFullName), number)
	err := c.do(ctx, installationID, "create summary comment", http.MethodPost, path,
		map[string]any{"body": body}, &raw)
	return raw.ID, err
}

// UpdateIssueComment edits a PR timeline comment in place (summary
// re-review). A 404 means the comment was deleted; callers recreate it.
func (c *Client) UpdateIssueComment(ctx context.Context, installationID int64, repoFullName string, commentID int64, body string) error {
	path := fmt.Sprintf("%s/issues/comments/%d", repoPath(repoFullName), commentID)
	return c.do(ctx, installationID, "update summary comment", http.MethodPatch, path,
		map[string]any{"body": body}, nil)
}

// Comment is a PR timeline or review comment fetched for command
// handling. Body is untrusted input, held in memory only, never stored
// or logged. Path/Line/DiffHunk are set for review comments only.
type Comment struct {
	ID        int64
	Body      string
	Author    string
	AuthorBot bool
	Path      string
	Line      int
	DiffHunk  string
}

type commentJSON struct {
	ID       int64  `json:"id"`
	Body     string `json:"body"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
	DiffHunk string `json:"diff_hunk"`
	User     struct {
		Login string `json:"login"`
		Type  string `json:"type"`
	} `json:"user"`
}

func (raw commentJSON) toComment() Comment {
	return Comment{
		ID: raw.ID, Body: raw.Body,
		Author: raw.User.Login, AuthorBot: raw.User.Type == "Bot",
		Path: raw.Path, Line: raw.Line, DiffHunk: raw.DiffHunk,
	}
}

// GetIssueComment fetches one PR timeline comment by ID. Command jobs
// store only the comment ID; the body (and any explain question) is
// re-fetched here after enqueue and never persisted.
func (c *Client) GetIssueComment(ctx context.Context, installationID int64, repoFullName string, commentID int64) (Comment, error) {
	var raw commentJSON
	path := fmt.Sprintf("%s/issues/comments/%d", repoPath(repoFullName), commentID)
	if err := c.do(ctx, installationID, "get issue comment", http.MethodGet, path, nil, &raw); err != nil {
		return Comment{}, err
	}
	return raw.toComment(), nil
}

// GetReviewComment fetches one PR review (inline) comment by ID,
// including its file/line context for explain commands.
func (c *Client) GetReviewComment(ctx context.Context, installationID int64, repoFullName string, commentID int64) (Comment, error) {
	var raw commentJSON
	path := fmt.Sprintf("%s/pulls/comments/%d", repoPath(repoFullName), commentID)
	if err := c.do(ctx, installationID, "get review comment", http.MethodGet, path, nil, &raw); err != nil {
		return Comment{}, err
	}
	return raw.toComment(), nil
}

// maxIssueComments caps marker-comment search pagination.
const maxIssueComments = 1000

// ListIssueComments returns PR timeline comments (oldest first),
// following pagination up to maxIssueComments. Used to find Niuna's
// own marker comments so repeat commands edit in place without storing
// comment IDs or bodies in the database.
func (c *Client) ListIssueComments(ctx context.Context, installationID int64, repoFullName string, number int) ([]Comment, error) {
	var all []Comment
	for page := 1; ; page++ {
		var raw []commentJSON
		path := fmt.Sprintf("%s/issues/%d/comments?per_page=100&page=%d",
			repoPath(repoFullName), number, page)
		if err := c.do(ctx, installationID, "list issue comments", http.MethodGet, path, nil, &raw); err != nil {
			return nil, err
		}
		for _, item := range raw {
			all = append(all, item.toComment())
		}
		if len(raw) < 100 || len(all) >= maxIssueComments {
			return all, nil
		}
	}
}

// RepositoryPermission returns a user's effective repository permission:
// "admin", "write", "read", or "none" (maintain maps to write, triage
// to read). A 404 means the user is not a collaborator (or the repo is
// not visible); it fails closed as "none" rather than erroring, so
// command authorization can silently ignore unauthorized users. The
// endpoint works with installation tokens under Metadata read.
func (c *Client) RepositoryPermission(ctx context.Context, installationID int64, repoFullName, username string) (string, error) {
	var raw struct {
		Permission string `json:"permission"`
	}
	path := fmt.Sprintf("%s/collaborators/%s/permission",
		repoPath(repoFullName), url.PathEscape(username))
	if err := c.do(ctx, installationID, "get repository permission", http.MethodGet, path, nil, &raw); err != nil {
		if IsNotFound(err) {
			return "none", nil
		}
		return "", err
	}
	switch raw.Permission {
	case "admin", "write", "read", "none":
		return raw.Permission, nil
	default:
		return "none", nil
	}
}

// CreateReview submits one review with inline comments. The event is
// always COMMENT: review findings never request changes, and approval
// is a separate opt-in autonomy action (CreateApprovalReview). A 422
// means at least one inline
// comment anchor is outside the diff; callers drop inline comments and
// keep the summary.
func (c *Client) CreateReview(ctx context.Context, installationID int64, repoFullName string, number int, commitSHA string, comments []InlineComment) error {
	type commentJSON struct {
		Path string `json:"path"`
		Line int    `json:"line"`
		Side string `json:"side"`
		Body string `json:"body"`
	}
	payload := map[string]any{
		"commit_id": commitSHA,
		"event":     "COMMENT",
	}
	if len(comments) > 0 {
		list := make([]commentJSON, 0, len(comments))
		for _, comment := range comments {
			list = append(list, commentJSON{
				Path: comment.Path, Line: comment.Line, Side: "RIGHT", Body: comment.Body,
			})
		}
		payload["comments"] = list
	}
	path := fmt.Sprintf("%s/pulls/%d/reviews", repoPath(repoFullName), number)
	return c.do(ctx, installationID, "create review", http.MethodPost, path, payload, nil)
}

// CreateCheckRun starts an in-progress check run named "RexiO Niuna" on
// the PR head commit.
func (c *Client) CreateCheckRun(ctx context.Context, installationID int64, repoFullName, headSHA string) (CheckRun, error) {
	var raw struct {
		ID      int64  `json:"id"`
		HTMLURL string `json:"html_url"`
	}
	path := repoPath(repoFullName) + "/check-runs"
	err := c.do(ctx, installationID, "create check run", http.MethodPost, path, map[string]any{
		"name":       "RexiO Niuna",
		"head_sha":   headSHA,
		"status":     "in_progress",
		"started_at": time.Now().UTC().Format(time.RFC3339),
	}, &raw)
	return CheckRun{ID: raw.ID, HTMLURL: raw.HTMLURL}, err
}

// CompleteCheckRun finishes a check run. Conclusions used by the review
// engine: "success" for a completed review, "neutral" for skipped,
// failed, or limit-reached reviews — the bot never blocks a merge
// (REQUIREMENT.md section 3, DEFAULT).
func (c *Client) CompleteCheckRun(ctx context.Context, installationID int64, repoFullName string, checkRunID int64, conclusion, title, summary string) error {
	path := repoPath(repoFullName) + "/check-runs/" + strconv.FormatInt(checkRunID, 10)
	return c.do(ctx, installationID, "complete check run", http.MethodPatch, path, map[string]any{
		"status":       "completed",
		"conclusion":   conclusion,
		"completed_at": time.Now().UTC().Format(time.RFC3339),
		"output": map[string]any{
			"title":   title,
			"summary": summary,
		},
	}, nil)
}

// InstallationRepositories is the complete set of repositories an
// installation can access, as reported by GitHub. RepositorySelection
// is "all" or "selected".
type InstallationRepositories struct {
	Selection    string
	TotalCount   int
	Repositories []RepositoryRef
}

// maxInstallationRepositories caps API reconciliation. A partial list
// must never be treated as the complete selected set, because every
// tracked repository outside the set is marked removed.
const maxInstallationRepositories = 10000

// ListInstallationRepositories returns every repository accessible to
// the installation, following pagination. It is used to reconcile
// all -> selected transitions: GitHub documents that
// repositories_removed is empty for that transition, and does not
// guarantee repositories_added is the complete selected set.
func (c *Client) ListInstallationRepositories(
	ctx context.Context, installationID int64,
) (InstallationRepositories, error) {
	var result InstallationRepositories
	seen := make(map[int64]struct{})
	for page := 1; ; page++ {
		var raw struct {
			TotalCount          int             `json:"total_count"`
			RepositorySelection string          `json:"repository_selection"`
			Repositories        []RepositoryRef `json:"repositories"`
		}
		path := fmt.Sprintf("/installation/repositories?per_page=100&page=%d", page)
		if err := c.do(ctx, installationID, "list installation repositories",
			http.MethodGet, path, nil, &raw); err != nil {
			return InstallationRepositories{}, err
		}
		if raw.TotalCount < 0 || raw.TotalCount > maxInstallationRepositories {
			return InstallationRepositories{}, fmt.Errorf(
				"list installation repositories: total_count %d exceeds reconciliation cap %d",
				raw.TotalCount, maxInstallationRepositories)
		}
		selection := normalizeRepositorySelection(raw.RepositorySelection)
		if page == 1 {
			result.Selection = selection
			result.TotalCount = raw.TotalCount
		} else if selection != result.Selection || raw.TotalCount != result.TotalCount {
			return InstallationRepositories{}, fmt.Errorf(
				"list installation repositories: installation changed during pagination")
		}
		for _, repo := range raw.Repositories {
			if repo.ID <= 0 || repo.FullName == "" {
				continue
			}
			if _, duplicate := seen[repo.ID]; duplicate {
				continue
			}
			seen[repo.ID] = struct{}{}
			result.Repositories = append(result.Repositories, repo)
		}
		if len(result.Repositories) >= result.TotalCount {
			break
		}
		if len(raw.Repositories) == 0 {
			return InstallationRepositories{}, fmt.Errorf(
				"list installation repositories: incomplete list (%d of %d)",
				len(result.Repositories), result.TotalCount)
		}
	}
	if len(result.Repositories) != result.TotalCount {
		return InstallationRepositories{}, fmt.Errorf(
			"list installation repositories: incomplete list (%d of %d)",
			len(result.Repositories), result.TotalCount)
	}
	return result, nil
}

// MaxStargazerPages caps star-trial verification pagination
// (50 pages x 100 = 5,000 entries scanned per claim check).
const MaxStargazerPages = 50

// HasStarred reports whether the user has starred repoFullName.
//
// The claimant's own installation token cannot be used: it is scoped
// to the claimant's repositories, and the trial repository is not one
// of them, so GitHub answers 403 "Resource not accessible by
// integration" for every claimant except the repository owner (the
// production bug behind the first rexioai claim). Instead:
//
//  1. Look up the installation that covers repoFullName itself
//     (GET /repos/{owner}/{repo}/installation, app JWT) and paginate
//     its stargazers with that installation's token, matching the
//     numeric user ID (never login: logins can be renamed/reused).
//  2. If that path is unavailable (app not installed on the trial
//     repository, token rejected), fall back to the public
//     GET /users/{login}/starred list, matching full_name. The
//     stargazers endpoint itself requires authentication, so it
//     cannot be the unauthenticated fallback.
//
// Exceeding MaxStargazerPages without a match is a clear error, not
// a silent "not starred": the caller must not deny a trial on an
// incomplete scan.
func (c *Client) HasStarred(ctx context.Context, repoFullName string,
	githubUserID int64, login string) (bool, error) {
	if githubUserID <= 0 {
		return false, fmt.Errorf("verify star: user id must be positive")
	}
	starred, err := c.hasStarredViaRepoInstallation(ctx, repoFullName, githubUserID)
	if err == nil {
		return starred, nil
	}
	if login == "" || !starFallbackAllowed(err) {
		return false, err
	}
	return c.hasStarredPublic(ctx, repoFullName, login)
}

// errStarScanIncomplete marks a pagination scan that hit the page
// cap without a match: verification is inconclusive, not negative.
var errStarScanIncomplete = errors.New("cannot verify star")

// starFallbackAllowed reports whether an installation-path failure
// may degrade to the public starred list: expected GitHub answers
// (403 permission, 404 app not installed on the trial repo, rate
// limit, 5xx), network failures, and an incomplete stargazer scan
// (the public list is newest-first, so a just-starred trial repo
// is found early). Local integrity failures — pagination URL
// mismatch, unparsable responses — never degrade silently.
func starFallbackAllowed(err error) bool {
	if errors.Is(err, errStarScanIncomplete) || IsRateLimited(err) ||
		IsForbidden(err) || IsNotFound(err) {
		return true
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode >= 500
	}
	var netErr *url.Error
	return errors.As(err, &netErr)
}

// hasStarredViaRepoInstallation paginates the trial repository's
// stargazers with the token of the installation covering that
// repository.
func (c *Client) hasStarredViaRepoInstallation(ctx context.Context,
	repoFullName string, githubUserID int64) (bool, error) {
	installationID, err := c.repoInstallationID(ctx, repoFullName)
	if err != nil {
		return false, err
	}
	token, err := c.InstallationToken(ctx, installationID)
	if err != nil {
		return false, err
	}
	next := c.baseURL + repoPath(repoFullName) + "/stargazers?per_page=100"
	for page := 1; ; page++ {
		if page > MaxStargazerPages {
			return false, fmt.Errorf(
				"list stargazers: more than %d pages (%d stargazers): %w",
				MaxStargazerPages, MaxStargazerPages*100, errStarScanIncomplete)
		}
		body, link, err := c.getPage(ctx, "list stargazers", next, token)
		if err != nil {
			return false, err
		}
		var stargazers []struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(body, &stargazers); err != nil {
			return false, fmt.Errorf("list stargazers: parse response: %w", err)
		}
		for _, stargazer := range stargazers {
			if stargazer.ID == githubUserID {
				return true, nil
			}
		}
		if next = nextLink(link); next == "" {
			return false, nil
		}
		if err := c.checkPaginationURL("list stargazers", next); err != nil {
			return false, err
		}
	}
}

// hasStarredPublic paginates the user's public starred list
// (unauthenticated; the endpoint is public while stargazers is not)
// and matches the repository full name.
func (c *Client) hasStarredPublic(ctx context.Context,
	repoFullName, login string) (bool, error) {
	next := c.baseURL + "/users/" + url.PathEscape(login) +
		"/starred?per_page=100"
	for page := 1; ; page++ {
		if page > MaxStargazerPages {
			// Newest-first ordering means a trial star lands on
			// the first pages; the cap only binds accounts with
			// >5,000 older stars and no recent trial star, for
			// whom verification stays inconclusive (documented
			// boundary in REQUIREMENT.md).
			return false, fmt.Errorf(
				"list starred repositories: more than %d pages: %w",
				MaxStargazerPages, errStarScanIncomplete)
		}
		body, link, err := c.getPage(ctx, "list starred repositories", next, "")
		if err != nil {
			return false, err
		}
		var starred []struct {
			FullName string `json:"full_name"`
		}
		if err := json.Unmarshal(body, &starred); err != nil {
			return false, fmt.Errorf(
				"list starred repositories: parse response: %w", err)
		}
		for _, repo := range starred {
			if strings.EqualFold(repo.FullName, repoFullName) {
				return true, nil
			}
		}
		if next = nextLink(link); next == "" {
			return false, nil
		}
		if err := c.checkPaginationURL("list starred repositories", next); err != nil {
			return false, err
		}
	}
}

// repoInstallationID resolves the GitHub App installation covering a
// repository, authenticated with the app JWT.
func (c *Client) repoInstallationID(ctx context.Context,
	repoFullName string) (int64, error) {
	jwt, err := c.AppJWT()
	if err != nil {
		return 0, err
	}
	body, _, err := c.getPage(ctx, "get repository installation",
		c.baseURL+repoPath(repoFullName)+"/installation", jwt)
	if err != nil {
		return 0, err
	}
	var installation struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(body, &installation); err != nil ||
		installation.ID <= 0 {
		return 0, fmt.Errorf("get repository installation: parse response")
	}
	return installation.ID, nil
}

// getPage performs one GET (bearer token when non-empty) and returns
// the body plus the Link header. Non-200 answers are APIErrors.
func (c *Client) getPage(ctx context.Context, op, target, token string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, "", fmt.Errorf("%s: build request: %w", op, err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", c.userAgent)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", op, err)
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxAPIResponseBytes))
	_ = resp.Body.Close()
	if readErr != nil {
		return nil, "", fmt.Errorf("%s: read response: %w", op, readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", &APIError{
			StatusCode: resp.StatusCode,
			Message:    githubErrorMessage(body),
			Op:         op,
		}
	}
	return body, resp.Header.Get("Link"), nil
}

// checkPaginationURL refuses pagination URLs pointing at a host other
// than the configured API base, whatever the Link header says, so a
// token is never sent elsewhere.
func (c *Client) checkPaginationURL(op, next string) error {
	base, baseErr := url.Parse(c.baseURL)
	target, targetErr := url.Parse(next)
	if baseErr != nil || targetErr != nil || target.Host != base.Host {
		return fmt.Errorf("%s: unexpected pagination URL", op)
	}
	return nil
}

// nextLink extracts the rel="next" URL from a GitHub Link header.
func nextLink(header string) string {
	for _, part := range strings.Split(header, ",") {
		segments := strings.Split(part, ";")
		if len(segments) < 2 {
			continue
		}
		isNext := false
		for _, segment := range segments[1:] {
			if strings.TrimSpace(segment) == `rel="next"` {
				isNext = true
			}
		}
		if isNext {
			return strings.Trim(strings.TrimSpace(segments[0]), "<>")
		}
	}
	return ""
}
