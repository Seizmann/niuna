package githubapp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/jobs"
)

type fakeStore struct {
	installations []installationEvent
	repositories  []repositoriesEvent
	jobRequests   []jobRequest
	enqueueResult enqueueResult
}

func (f *fakeStore) ApplyInstallation(_ context.Context, ev installationEvent) error {
	f.installations = append(f.installations, ev)
	return nil
}

func (f *fakeStore) ApplyRepositories(_ context.Context, ev repositoriesEvent) error {
	f.repositories = append(f.repositories, ev)
	return nil
}

func (f *fakeStore) EnqueueJob(_ context.Context, req jobRequest) (enqueueResult, error) {
	f.jobRequests = append(f.jobRequests, req)
	if f.enqueueResult.JobID != "" || f.enqueueResult.Ignored {
		return f.enqueueResult, nil
	}
	return enqueueResult{JobID: "job-1", Created: true}, nil
}

const testSecret = "test-webhook-secret"

func deliver(t *testing.T, h *WebhookHandler, event, delivery, body string, sign bool) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/webhooks/github", strings.NewReader(body))
	req.Header.Set("X-GitHub-Event", event)
	req.Header.Set("X-GitHub-Delivery", delivery)
	if sign {
		req.Header.Set("X-Hub-Signature-256", SignatureForTest(testSecret, []byte(body)))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var decoded map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&decoded); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return rec, decoded
}

func testHandler(store eventStore) *WebhookHandler {
	return NewWebhookHandler(testSecret, "rexio-niuna", store,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestVerifySignature(t *testing.T) {
	body := []byte(`{"zen":"Keep it logically awesome."}`)
	sig := SignatureForTest(testSecret, body)
	if !VerifySignature(testSecret, body, sig) {
		t.Fatal("valid signature rejected")
	}
	if VerifySignature(testSecret, []byte(`{"zen":"tampered"}`), sig) {
		t.Fatal("tampered body accepted")
	}
	if VerifySignature("wrong-secret", body, sig) {
		t.Fatal("wrong secret accepted")
	}
	if VerifySignature(testSecret, body, "") || VerifySignature(testSecret, body, "sha1=abc") {
		t.Fatal("missing/malformed signature accepted")
	}
	if VerifySignature("", body, sig) {
		t.Fatal("empty secret accepted")
	}
}

func TestWebhookNotConfiguredAndBadSignature(t *testing.T) {
	h := NewWebhookHandler("", "rexio-niuna", &fakeStore{},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	rec, body := deliver(t, h, "ping", "d1", `{"zen":"hi"}`, false)
	if rec.Code != http.StatusServiceUnavailable || body["status"] != "not_configured" {
		t.Fatalf("not configured: %d %v", rec.Code, body)
	}

	rec, _ = deliver(t, testHandler(&fakeStore{}), "ping", "d1", `{"zen":"hi"}`, false)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unsigned delivery: got %d, want 401", rec.Code)
	}
}

func TestWebhookPingAndUnknownEvent(t *testing.T) {
	store := &fakeStore{}
	rec, body := deliver(t, testHandler(store), "ping", "d1", `{"zen":"hi","hook_id":1}`, true)
	if rec.Code != http.StatusAccepted || body["status"] != "pong" {
		t.Fatalf("ping: %d %v", rec.Code, body)
	}
	rec, body = deliver(t, testHandler(store), "star", "d2", `{"action":"created"}`, true)
	if rec.Code != http.StatusAccepted || body["status"] != "ignored" {
		t.Fatalf("unknown event: %d %v", rec.Code, body)
	}
}

const installationCreatedBody = `{
  "action": "created",
  "installation": {"id": 555, "repository_selection": "all", "account": {"id": 42, "login": "octo-org", "type": "Organization"}},
  "repositories": [
    {"id": 1001, "name": "alpha", "full_name": "octo-org/alpha", "private": false},
    {"id": 1002, "name": "beta", "full_name": "octo-org/beta", "private": true}
  ],
  "sender": {"id": 7, "login": "octocat", "type": "User"}
}`

func TestWebhookInstallationCreated(t *testing.T) {
	store := &fakeStore{}
	rec, body := deliver(t, testHandler(store), "installation", "d1", installationCreatedBody, true)
	if rec.Code != http.StatusAccepted || body["status"] != "accepted" {
		t.Fatalf("installation created: %d %v", rec.Code, body)
	}
	if len(store.installations) != 1 || len(store.installations[0].Repositories) != 2 ||
		store.installations[0].Installation.Account.Login != "octo-org" ||
		store.installations[0].Installation.RepositorySelection != "all" {
		t.Fatalf("store not called correctly: %+v", store.installations)
	}
}

func TestWebhookInstallationRepositoriesSelectionParsing(t *testing.T) {
	store := &fakeStore{}
	body := `{
  "action": "added",
  "installation": {"id": 555, "repository_selection": "selected",
    "account": {"id": 42, "login": "octo-org", "type": "Organization"}},
  "repositories_added": [
    {"id": 1003, "name": "gamma", "full_name": "octo-org/gamma", "private": false}
  ],
  "repositories_removed": [],
  "repository_selection": "selected",
  "sender": {"id": 7, "login": "octocat", "type": "User"}
}`
	rec, resp := deliver(t, testHandler(store), "installation_repositories", "d1", body, true)
	if rec.Code != http.StatusAccepted || resp["status"] != "accepted" {
		t.Fatalf("installation repositories: %d %v", rec.Code, resp)
	}
	if len(store.repositories) != 1 ||
		store.repositories[0].RepositorySelection != "selected" ||
		store.repositories[0].Installation.RepositorySelection != "selected" ||
		len(store.repositories[0].Added) != 1 || len(store.repositories[0].Removed) != 0 {
		t.Fatalf("selection not parsed correctly: %+v", store.repositories)
	}
}

func prBody(action string, draft bool, senderType string) string {
	return `{
  "action": "` + action + `",
  "installation": {"id": 555},
  "repository": {"id": 1001, "name": "alpha", "full_name": "octo-org/alpha", "private": false},
  "pull_request": {"number": 12, "draft": ` + map[bool]string{true: "true", false: "false"}[draft] + `,
    "title": "Secret title must not be stored", "body": "Secret body",
    "head": {"sha": "0123456789abcdef0123456789abcdef01234567"},
    "user": {"id": 7, "login": "octocat", "type": "User"}},
  "sender": {"id": 7, "login": "octocat", "type": "` + senderType + `"}
}`
}

func TestWebhookPullRequestRouting(t *testing.T) {
	store := &fakeStore{}
	h := testHandler(store)

	rec, body := deliver(t, h, "pull_request", "d-open", prBody("opened", false, "User"), true)
	if rec.Code != http.StatusAccepted || body["status"] != "accepted" {
		t.Fatalf("opened: %d %v", rec.Code, body)
	}
	if len(store.jobRequests) != 1 || store.jobRequests[0].Type != jobs.TypeAutoReview {
		t.Fatalf("expected auto_review job, got %+v", store.jobRequests)
	}
	payload := store.jobRequests[0].Payload
	if payload["pr_number"] != 12 || payload["head_sha"] == "" {
		t.Fatalf("payload missing routing ids: %v", payload)
	}
	for _, forbidden := range []string{"title", "body", "diff"} {
		if _, ok := payload[forbidden]; ok {
			t.Fatalf("payload must not contain %q: %v", forbidden, payload)
		}
	}

	_, _ = deliver(t, h, "pull_request", "d-sync", prBody("synchronize", false, "User"), true)
	if store.jobRequests[1].Type != jobs.TypeIncrementalReview {
		t.Fatalf("synchronize should enqueue incremental_review, got %s", store.jobRequests[1].Type)
	}

	_, body = deliver(t, h, "pull_request", "d-draft", prBody("opened", true, "User"), true)
	if body["status"] != "ignored" || body["reason"] != "draft_pull_request" {
		t.Fatalf("draft: %v", body)
	}
	_, body = deliver(t, h, "pull_request", "d-bot", prBody("opened", false, "Bot"), true)
	if body["status"] != "ignored" || body["reason"] != "bot_pull_request" {
		t.Fatalf("bot: %v", body)
	}
	_, body = deliver(t, h, "pull_request", "d-closed", prBody("closed", false, "User"), true)
	if body["status"] != "ignored" {
		t.Fatalf("closed: %v", body)
	}
	if len(store.jobRequests) != 2 {
		t.Fatalf("ignored events must not enqueue, got %d jobs", len(store.jobRequests))
	}
}

func TestWebhookIgnoredReasonIsLogged(t *testing.T) {
	var logs bytes.Buffer
	store := &fakeStore{enqueueResult: enqueueResult{
		Ignored: true, Reason: "repository_inactive",
	}}
	h := NewWebhookHandler(testSecret, "rexio-niuna", store,
		slog.New(slog.NewTextHandler(&logs, nil)))

	rec, body := deliver(t, h, "pull_request", "d-inactive",
		prBody("opened", false, "User"), true)
	if rec.Code != http.StatusAccepted || body["status"] != "ignored" ||
		body["reason"] != "repository_inactive" {
		t.Fatalf("inactive repository: %d %v", rec.Code, body)
	}
	if !strings.Contains(logs.String(), "reason=repository_inactive") {
		t.Fatalf("ignore reason missing from log: %s", logs.String())
	}
	if strings.Contains(logs.String(), "Secret title") ||
		strings.Contains(logs.String(), "Secret body") {
		t.Fatalf("webhook log leaked payload content: %s", logs.String())
	}
}

func TestWebhookCommentCommandRouting(t *testing.T) {
	store := &fakeStore{}
	h := testHandler(store)
	body := `{
  "action": "created",
  "installation": {"id": 555},
  "repository": {"id": 1001, "name": "alpha", "full_name": "octo-org/alpha", "private": false},
  "issue": {"number": 12, "pull_request": {"url": "https://api.github.com/x"}},
  "comment": {"id": 9001, "body": "@rexio-niuna explain why is this risky?",
              "user": {"id": 7, "login": "octocat", "type": "User"}},
  "sender": {"id": 7, "login": "octocat", "type": "User"}
}`
	rec, resp := deliver(t, h, "issue_comment", "d-c1", body, true)
	if rec.Code != http.StatusAccepted || resp["status"] != "accepted" {
		t.Fatalf("command comment: %d %v", rec.Code, resp)
	}
	if len(store.jobRequests) != 1 || store.jobRequests[0].Type != jobs.TypeCommand ||
		store.jobRequests[0].Payload["command"] != "explain" ||
		store.jobRequests[0].Payload["comment_id"] != int64(9001) {
		t.Fatalf("unexpected command job: %+v", store.jobRequests)
	}
	if _, ok := store.jobRequests[0].Payload["body"]; ok {
		t.Fatal("comment body must never be stored in job payload")
	}

	unknown := strings.Replace(body, "@rexio-niuna explain why is this risky?", "@rexio-niuna fix it", 1)
	_, resp = deliver(t, h, "issue_comment", "d-c-unknown", unknown, true)
	if resp["status"] != "accepted" ||
		store.jobRequests[len(store.jobRequests)-1].Payload["command"] != CommandUnknown {
		t.Fatalf("unknown command: %v %+v", resp, store.jobRequests)
	}

	noCommand := strings.Replace(body, "@rexio-niuna explain why is this risky?", "looks good", 1)
	_, resp = deliver(t, h, "issue_comment", "d-c2", noCommand, true)
	if resp["status"] != "ignored" || resp["reason"] != "no_command" {
		t.Fatalf("plain comment: %v", resp)
	}
}

func TestParseCommand(t *testing.T) {
	cases := map[string]string{
		"@rexio-niuna review":             "review",
		"please @RexiO-Niuna Summary now": "summary",
		"@rexio-niuna explain this":       "explain",
		"@rexio-niuna fix it":             CommandUnknown,
		"@rexio-niuna":                    CommandUnknown,
		"@rexio-niuna security":           CommandUnknown,
		"@other-bot review":               "",
		"no mention":                      "",
	}
	for body, want := range cases {
		if got := parseCommand("rexio-niuna", body); got != want {
			t.Errorf("parseCommand(%q) = %q, want %q", body, got, want)
		}
	}
}
