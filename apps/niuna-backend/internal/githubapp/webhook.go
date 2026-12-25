package githubapp

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/jobs"
)

// MaxWebhookBodyBytes caps webhook payloads. GitHub PR payloads are
// large but bounded; anything bigger is not a delivery we can use.
const MaxWebhookBodyBytes = 5 << 20 // 5 MiB

// Account is the GitHub account (user or organization) an installation
// belongs to. Metadata only.
type Account struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	Type  string `json:"type"` // "User" or "Organization" in payloads
}

// InstallationRef identifies a GitHub App installation in a payload.
type InstallationRef struct {
	ID      int64   `json:"id"`
	Account Account `json:"account"`
	// RepositorySelection is "all" or "selected" when GitHub includes it
	// on the installation object. It is routing metadata only.
	RepositorySelection string `json:"repository_selection"`
	// SuspendedAt is set when the installation is suspended.
	SuspendedAt *string `json:"suspended_at"`
}

// RepositoryRef identifies a repository in a payload. Metadata only.
type RepositoryRef struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	FullName string `json:"full_name"`
	Private  bool   `json:"private"`
}

// Sender is who triggered the event. Type "Bot" covers Dependabot and
// other bots, whose PRs are skipped (REQUIREMENT.md section 4).
type Sender struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	Type  string `json:"type"`
}

// installationEvent is an `installation` webhook, normalized for the store.
type installationEvent struct {
	Action       string
	Installation InstallationRef
	Repositories []RepositoryRef
}

// repositoriesEvent is an `installation_repositories` webhook.
type repositoriesEvent struct {
	Action       string
	Installation InstallationRef
	Added        []RepositoryRef
	Removed      []RepositoryRef
	// RepositorySelection is the top-level repository_selection field on
	// installation_repositories payloads: "all" or "selected".
	RepositorySelection string
}

// jobRequest is an async review/command job to enqueue. Payload carries
// IDs and routing metadata only — never titles, bodies, or diffs.
type jobRequest struct {
	Type         string
	DeliveryID   string
	Installation InstallationRef
	Repository   RepositoryRef
	Payload      map[string]any
}

// enqueueResult reports what happened to a jobRequest.
type enqueueResult struct {
	JobID   string
	Created bool   // false when deduped by delivery ID
	Ignored bool   // true when installation/repo state forbids work
	Reason  string // machine-readable ignore reason
}

// eventStore is the persistence the webhook handler needs. Implemented by
// DBStore; faked in handler unit tests.
type eventStore interface {
	ApplyInstallation(ctx context.Context, ev installationEvent) error
	ApplyRepositories(ctx context.Context, ev repositoriesEvent) error
	EnqueueJob(ctx context.Context, req jobRequest) (enqueueResult, error)
}

// WebhookHandler receives GitHub App webhooks at POST /webhooks/github.
//
// Installation lifecycle events are applied synchronously (fast upserts,
// so tracking is never behind a queue). PR and comment events only
// enqueue IDs-only jobs and acknowledge immediately; the review engine
// (step 5) and commands (step 6) do the real work in the worker.
type WebhookHandler struct {
	secret string
	slug   string
	store  eventStore // may be nil when DATABASE_URL is unset (development)
	logger *slog.Logger
}

// NewWebhookHandler builds the handler. An empty secret means the GitHub
// App is not configured yet: the route answers 503 not_configured instead
// of accepting unverifiable deliveries. A nil store (no database) also
// answers 503 for events that need persistence; ping still acknowledges
// once the secret is set, so GitHub's ping test works during setup.
func NewWebhookHandler(secret, slug string, store eventStore, logger *slog.Logger) *WebhookHandler {
	if logger == nil {
		logger = slog.Default()
	}
	if slug == "" {
		slug = "rexio-niuna"
	}
	return &WebhookHandler{secret: secret, slug: slug, store: store, logger: logger}
}

// VerifySignature checks X-Hub-Signature-256 (HMAC-SHA256 hex) against
// the raw body in constant time.
func VerifySignature(secret string, body []byte, signatureHeader string) bool {
	const prefix = "sha256="
	if secret == "" || !strings.HasPrefix(signatureHeader, prefix) {
		return false
	}
	got, err := hex.DecodeString(strings.TrimPrefix(signatureHeader, prefix))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}

// payload is the minimal routing view of a webhook body. Fields that can
// carry user content (PR title/body, comment body) are decoded only where
// routing needs them in memory (command mention detection) and are never
// persisted or logged.
type payload struct {
	Action       string          `json:"action"`
	Installation InstallationRef `json:"installation"`
	Repositories []RepositoryRef `json:"repositories"`
	Added        []RepositoryRef `json:"repositories_added"`
	Removed      []RepositoryRef `json:"repositories_removed"`
	// RepositorySelection is present on installation_repositories
	// payloads. GitHub documents that repositories_removed is empty when
	// it changes from "all" to "selected", so the store must reconcile
	// the selected set instead of trusting the removed list.
	RepositorySelection string        `json:"repository_selection"`
	Repository          RepositoryRef `json:"repository"`
	Sender              Sender        `json:"sender"`
	PullRequest         *struct {
		Number int  `json:"number"`
		Draft  bool `json:"draft"`
		Head   struct {
			SHA string `json:"sha"`
		} `json:"head"`
		User Sender `json:"user"`
	} `json:"pull_request"`
	Issue *struct {
		Number      int `json:"number"`
		PullRequest *struct {
			URL string `json:"url"`
		} `json:"pull_request"`
	} `json:"issue"`
	Comment *struct {
		ID   int64  `json:"id"`
		Body string `json:"body"` // routing only; never stored or logged
		User Sender `json:"user"`
	} `json:"comment"`
	// Merge watcher fields (autonomy boundaries, 2026-12-25). The
	// GitHub App must subscribe to check_suite, status, and
	// pull_request_review events for auto-merge re-evaluation; see
	// the backend README owner checklist.
	CheckSuite *struct {
		HeadSHA      string `json:"head_sha"`
		Conclusion   string `json:"conclusion"`
		PullRequests []struct {
			Number int `json:"number"`
			Head   struct {
				SHA string `json:"sha"`
				Ref string `json:"ref"`
			} `json:"head"`
		} `json:"pull_requests"`
	} `json:"check_suite"`
	Review *struct {
		State string `json:"state"`
		User  Sender `json:"user"`
	} `json:"review"`
	// status event: commit state with no PR number.
	State    string `json:"state"`
	SHA      string `json:"sha"`
	Branches []struct {
		Name string `json:"name"`
	} `json:"branches"`
}

func (h *WebhookHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.secret == "" {
		writeWebhookJSON(w, http.StatusServiceUnavailable, map[string]any{
			"status": "not_configured",
			"error":  "github app webhook secret is not configured",
		})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxWebhookBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeWebhookJSON(w, http.StatusRequestEntityTooLarge, map[string]any{
				"status": "rejected", "error": "payload too large",
			})
			return
		}
		writeWebhookJSON(w, http.StatusBadRequest, map[string]any{
			"status": "rejected", "error": "could not read body",
		})
		return
	}
	if !VerifySignature(h.secret, body, r.Header.Get("X-Hub-Signature-256")) {
		h.logger.Warn("webhook signature verification failed",
			"event", r.Header.Get("X-GitHub-Event"),
			"delivery", r.Header.Get("X-GitHub-Delivery"))
		writeWebhookJSON(w, http.StatusUnauthorized, map[string]any{
			"status": "rejected", "error": "invalid signature",
		})
		return
	}
	event := r.Header.Get("X-GitHub-Event")
	deliveryID := r.Header.Get("X-GitHub-Delivery")
	if event == "" || deliveryID == "" {
		writeWebhookJSON(w, http.StatusBadRequest, map[string]any{
			"status": "rejected", "error": "missing event or delivery header",
		})
		return
	}
	var p payload
	if err := json.Unmarshal(body, &p); err != nil {
		writeWebhookJSON(w, http.StatusBadRequest, map[string]any{
			"status": "rejected", "error": "invalid json payload",
		})
		return
	}

	status, result, err := h.route(r.Context(), event, deliveryID, p)
	if err != nil {
		// Internal detail stays in logs (IDs only); GitHub retries on 5xx,
		// and every handler path here is idempotent.
		h.logger.Error("webhook handling failed",
			"event", event, "action", p.Action, "delivery", deliveryID, "error", err)
		writeWebhookJSON(w, http.StatusInternalServerError, map[string]any{
			"status": "error", "error": "internal error",
		})
		return
	}
	logAttrs := []any{
		"event", event, "action", p.Action, "delivery", deliveryID, "result", status,
	}
	if reason, ok := result["reason"].(string); ok && reason != "" {
		// Machine-readable routing reason only; never payload content.
		logAttrs = append(logAttrs, "reason", reason)
	}
	h.logger.Info("webhook handled", logAttrs...)
	resp := map[string]any{"status": status, "event": event}
	if p.Action != "" {
		resp["action"] = p.Action
	}
	for k, v := range result {
		resp[k] = v
	}
	writeWebhookJSON(w, http.StatusAccepted, resp)
}

// route dispatches one verified delivery. It returns a result status
// ("accepted", "ignored", "duplicate", "pong") plus extra response fields.
func (h *WebhookHandler) route(ctx context.Context, event, deliveryID string, p payload) (string, map[string]any, error) {
	switch event {
	case "ping":
		return "pong", nil, nil
	case "installation":
		return h.handleInstallation(ctx, p)
	case "installation_repositories":
		if h.store == nil {
			return "", nil, errStoreNotConfigured
		}
		if p.Action != "added" && p.Action != "removed" {
			return "ignored", map[string]any{"reason": "unknown_action"}, nil
		}
		err := h.store.ApplyRepositories(ctx, repositoriesEvent{
			Action: p.Action, Installation: p.Installation,
			Added: p.Added, Removed: p.Removed,
			RepositorySelection: p.RepositorySelection,
		})
		return "accepted", nil, err
	case "pull_request":
		return h.handlePullRequest(ctx, deliveryID, p)
	case "issue_comment", "pull_request_review_comment":
		return h.handleComment(ctx, event, deliveryID, p)
	case "check_suite", "status", "pull_request_review":
		return h.handleMergeWatcher(ctx, event, deliveryID, p)
	default:
		return "ignored", map[string]any{"reason": "unknown_event"}, nil
	}
}

var errStoreNotConfigured = errors.New("database not configured for webhook persistence")

func (h *WebhookHandler) handleInstallation(ctx context.Context, p payload) (string, map[string]any, error) {
	switch p.Action {
	case "created", "deleted", "suspend", "unsuspend", "new_permissions_accepted":
	default:
		return "ignored", map[string]any{"reason": "unknown_action"}, nil
	}
	if h.store == nil {
		return "", nil, errStoreNotConfigured
	}
	err := h.store.ApplyInstallation(ctx, installationEvent{
		Action: p.Action, Installation: p.Installation, Repositories: p.Repositories,
	})
	return "accepted", nil, err
}

func (h *WebhookHandler) handlePullRequest(ctx context.Context, deliveryID string, p payload) (string, map[string]any, error) {
	if p.PullRequest == nil {
		return "ignored", map[string]any{"reason": "missing_pull_request"}, nil
	}
	var jobType string
	switch p.Action {
	case "opened", "reopened", "ready_for_review":
		jobType = jobs.TypeAutoReview
	case "synchronize":
		jobType = jobs.TypeIncrementalReview
	default:
		return "ignored", map[string]any{"reason": "action_not_reviewed"}, nil
	}
	// Draft PRs are not reviewed until ready (DECISION); bot-authored PRs
	// are skipped (DECISION). Fork PRs are reviewed (DECISION) — nothing
	// here filters on head repo.
	if p.PullRequest.Draft {
		return "ignored", map[string]any{"reason": "draft_pull_request"}, nil
	}
	// Loop prevention (autonomy boundaries): Niuna's own auto-fix
	// commit arrives as a synchronize from rexio-niuna[bot]. The fixed
	// head is re-reviewed so approve/merge can proceed on fresh
	// counts, but the job is flagged suppress_auto_fix so auto-fix
	// can never retrigger from its own commit. Every other bot
	// sender, and bot-authored PRs, stay ignored.
	niunaFixCommit := p.Action == "synchronize" &&
		strings.EqualFold(p.Sender.Login, h.slug+"[bot]")
	if p.PullRequest.User.Type == "Bot" ||
		(p.Sender.Type == "Bot" && !niunaFixCommit) {
		return "ignored", map[string]any{"reason": "bot_pull_request"}, nil
	}
	if h.store == nil {
		return "", nil, errStoreNotConfigured
	}
	res, err := h.store.EnqueueJob(ctx, jobRequest{
		Type:         jobType,
		DeliveryID:   deliveryID,
		Installation: p.Installation,
		Repository:   p.Repository,
		Payload: map[string]any{
			"event":                  "pull_request",
			"action":                 p.Action,
			"delivery_id":            deliveryID,
			"github_installation_id": p.Installation.ID,
			"github_repository_id":   p.Repository.ID,
			"repository_full_name":   p.Repository.FullName,
			"pr_number":              p.PullRequest.Number,
			"head_sha":               p.PullRequest.Head.SHA,
			"draft":                  p.PullRequest.Draft,
			"sender_id":              p.Sender.ID,
			"sender_login":           p.Sender.Login,
			"suppress_auto_fix":      niunaFixCommit,
		},
	})
	return enqueueResponse(res, err)
}

// handleMergeWatcher enqueues an autonomy_merge job when CI or
// approval state may have changed. It never merges inline: the job
// re-evaluates every condition (toggles, plan, stored clean counts
// for the current head, live checks, approvals) in the worker.
// Bot senders are expected here (CI apps, Niuna's own approval), so
// unlike PR/comment events they are not filtered.
func (h *WebhookHandler) handleMergeWatcher(ctx context.Context, event, deliveryID string, p payload) (string, map[string]any, error) {
	prNumber := 0
	headSHA := ""
	switch event {
	case "check_suite":
		if p.Action != "completed" || p.CheckSuite == nil {
			return "ignored", map[string]any{"reason": "action_not_routed"}, nil
		}
		headSHA = p.CheckSuite.HeadSHA
		if len(p.CheckSuite.PullRequests) == 1 {
			prNumber = p.CheckSuite.PullRequests[0].Number
		}
		// Zero or several associated PRs: pr_number stays 0 and the
		// worker resolves every open PR at this head SHA.
		// A check suite with no associated PR (fork head, or the PR
		// association is empty) still enqueues with pr_number 0; the
		// worker resolves open PRs by head SHA.
	case "status":
		// Legacy commit status: no action, no PR number. Only a
		// success state can newly satisfy the merge gate.
		if p.State != "success" || p.SHA == "" {
			return "ignored", map[string]any{"reason": "status_not_success"}, nil
		}
		headSHA = p.SHA
	case "pull_request_review":
		if p.Action != "submitted" || p.PullRequest == nil {
			return "ignored", map[string]any{"reason": "action_not_routed"}, nil
		}
		if p.PullRequest.Draft || p.PullRequest.User.Type == "Bot" {
			return "ignored", map[string]any{"reason": "draft_or_bot_pull_request"}, nil
		}
		prNumber = p.PullRequest.Number
		headSHA = p.PullRequest.Head.SHA
	}
	if h.store == nil {
		return "", nil, errStoreNotConfigured
	}
	res, err := h.store.EnqueueJob(ctx, jobRequest{
		Type:         jobs.TypeAutonomyMerge,
		DeliveryID:   deliveryID,
		Installation: p.Installation,
		Repository:   p.Repository,
		Payload: map[string]any{
			"event":                  event,
			"action":                 p.Action,
			"delivery_id":            deliveryID,
			"github_installation_id": p.Installation.ID,
			"github_repository_id":   p.Repository.ID,
			"repository_full_name":   p.Repository.FullName,
			"pr_number":              prNumber,
			"head_sha":               headSHA,
			"sender_id":              p.Sender.ID,
			"sender_login":           p.Sender.Login,
		},
	})
	return enqueueResponse(res, err)
}

func (h *WebhookHandler) handleComment(ctx context.Context, event, deliveryID string, p payload) (string, map[string]any, error) {
	if p.Action != "created" || p.Comment == nil {
		return "ignored", map[string]any{"reason": "action_not_routed"}, nil
	}
	if p.Sender.Type == "Bot" || p.Comment.User.Type == "Bot" {
		return "ignored", map[string]any{"reason": "bot_comment"}, nil
	}
	prNumber := 0
	switch event {
	case "issue_comment":
		// Only PR comments can carry commands; plain issue comments cannot.
		if p.Issue == nil || p.Issue.PullRequest == nil {
			return "ignored", map[string]any{"reason": "not_a_pull_request_comment"}, nil
		}
		prNumber = p.Issue.Number
	case "pull_request_review_comment":
		if p.PullRequest == nil {
			return "ignored", map[string]any{"reason": "missing_pull_request"}, nil
		}
		prNumber = p.PullRequest.Number
	}
	// Command detection happens in memory only. The comment body (and any
	// explain question) is never stored; step 6 re-fetches the comment by
	// ID through the API after checking author/collaborator permission.
	command := parseCommand(h.slug, p.Comment.Body)
	if command == "" {
		return "ignored", map[string]any{"reason": "no_command"}, nil
	}
	if h.store == nil {
		return "", nil, errStoreNotConfigured
	}
	res, err := h.store.EnqueueJob(ctx, jobRequest{
		Type:         jobs.TypeCommand,
		DeliveryID:   deliveryID,
		Installation: p.Installation,
		Repository:   p.Repository,
		Payload: map[string]any{
			"event":                  event,
			"action":                 p.Action,
			"delivery_id":            deliveryID,
			"github_installation_id": p.Installation.ID,
			"github_repository_id":   p.Repository.ID,
			"repository_full_name":   p.Repository.FullName,
			"pr_number":              prNumber,
			"comment_id":             p.Comment.ID,
			"command":                command,
			"sender_id":              p.Sender.ID,
			"sender_login":           p.Sender.Login,
		},
	})
	return enqueueResponse(res, err)
}

func enqueueResponse(res enqueueResult, err error) (string, map[string]any, error) {
	if err != nil {
		return "", nil, err
	}
	if res.Ignored {
		return "ignored", map[string]any{"reason": res.Reason}, nil
	}
	if !res.Created {
		return "duplicate", map[string]any{"job_id": res.JobID}, nil
	}
	return "accepted", map[string]any{"job_id": res.JobID}, nil
}

// CommandUnknown is enqueued when the bot is mentioned with an
// unrecognized command word (or a bare mention). The command handler
// replies with short help for authorized users only and never counts
// usage for it (REQUIREMENT.md section 4 DEFAULT).
const CommandUnknown = "unknown"

// parseCommand extracts a command (review/explain/summary/fix) from a
// comment mentioning the bot, e.g. "@rexio-niuna review". A mention
// followed by any other word, or a bare mention, returns
// CommandUnknown so authorized users get a help reply. Returns "" when
// the bot is not mentioned at all. Permission checks happen in the
// command handler; the comment body is never stored.
func parseCommand(slug, body string) string {
	mention := `(?i)@` + regexp.QuoteMeta(slug) + `\b`
	known := regexp.MustCompile(mention + `\s+(review|explain|summary|fix)\b`)
	if m := known.FindStringSubmatch(body); m != nil {
		return strings.ToLower(m[1])
	}
	anyMention := regexp.MustCompile(mention + `(?:\s+([A-Za-z][A-Za-z-]*))?`)
	m := anyMention.FindStringSubmatch(body)
	if m == nil {
		return ""
	}
	// Any immediate word after the mention that is not a known command is
	// an unrecognized command attempt; a bare mention gets help too.
	// The handler only replies to authorized users and edits one help
	// comment in place, so this cannot spam a thread.
	return CommandUnknown
}

// SignatureForTest computes the X-Hub-Signature-256 value for a body.
// Exported for local webhook testing docs and tests; production code only
// verifies.
func SignatureForTest(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return fmt.Sprintf("sha256=%s", hex.EncodeToString(mac.Sum(nil)))
}

func writeWebhookJSON(w http.ResponseWriter, status int, body map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
