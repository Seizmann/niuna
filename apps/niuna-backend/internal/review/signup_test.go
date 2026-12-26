package review

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/githubapp"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/jobs"
)

func signupJob(command, delivery string) jobs.Job {
	payload, _ := json.Marshal(map[string]any{
		"event":                  "pull_request",
		"delivery_id":            delivery,
		"github_installation_id": 99,
		"github_repository_id":   1234,
		"repository_full_name":   "acme/widgets",
		"pr_number":              7,
		"comment_id":             9001,
		"command":                command,
		"sender_login":           "sijan",
	})
	return jobs.Job{ID: "job-signup", Type: jobs.TypeSignupNotice, Payload: payload}
}

func TestSignupNoticeOnceNoQuota(t *testing.T) {
	ctx := baseContext()
	ctx.AccountUnlinked = true
	gh := &fakeGitHub{pr: openPR()}
	store := &fakeStore{ctx: ctx}
	engine := engineWith(t, gh, store, nil)

	for _, delivery := range []string{"d1", "d2"} {
		if err := engine.HandleSignupNotice(context.Background(), signupJob("", delivery)); err != nil {
			t.Fatalf("HandleSignupNotice(%s): %v", delivery, err)
		}
	}
	if len(gh.createdBodies) != 1 {
		t.Fatalf("signup comments = %d, want 1", len(gh.createdBodies))
	}
	body := gh.createdBodies[0]
	for _, want := range []string{signupMarker, "niuna-status-signup.svg",
		"https://niuna.rexio.pro", "Sign in with GitHub"} {
		if !strings.Contains(body, want) {
			t.Fatalf("signup comment missing %q:\n%s", want, body)
		}
	}
	if len(store.usage) != 0 {
		t.Fatalf("usage counted for signup notice: %v", store.usage)
	}
}

func TestSignupNoticeSilentWhenLinked(t *testing.T) {
	gh := &fakeGitHub{pr: openPR()}
	engine := engineWith(t, gh, &fakeStore{ctx: baseContext()}, nil)
	if err := engine.HandleSignupNotice(context.Background(), signupJob("", "d1")); err != nil {
		t.Fatalf("HandleSignupNotice linked: %v", err)
	}
	if len(gh.createdBodies) != 0 {
		t.Fatalf("linked installation got signup comment: %v", gh.createdBodies)
	}
}

func TestReviewGateUnlinkedPostsSignupOnly(t *testing.T) {
	ctx := baseContext()
	ctx.AccountUnlinked = true
	gh := &fakeGitHub{pr: openPR()}
	store := &fakeStore{ctx: ctx}
	engine := engineWith(t, gh, store, nil)
	if err := engine.Handle(context.Background(), reviewJobDelivery("d1")); err != nil {
		t.Fatalf("Handle unlinked: %v", err)
	}
	if len(gh.createdBodies) != 1 || !strings.Contains(gh.createdBodies[0], signupMarker) {
		t.Fatalf("expected one signup comment, got %v", gh.createdBodies)
	}
	if len(store.usage) != 0 {
		t.Fatalf("usage counted for gated review: %v", store.usage)
	}
	if gh.checkCreated {
		t.Fatal("check run created for gated review")
	}
}

func TestCommandGateUnlinkedPostsSignupOnly(t *testing.T) {
	ctx := baseContext()
	ctx.AccountUnlinked = true
	gh := &fakeGitHub{triggerComment: githubapp.Comment{
		ID: 9001, Body: "@rexio-niuna review", Author: "sijan",
	}}
	store := &fakeStore{ctx: ctx}
	engine := commandSetup(t, gh, store, nil)
	if err := engine.HandleCommand(context.Background(),
		commandJob(CommandReview, "sijan", "issue_comment", "cmd-1")); err != nil {
		t.Fatalf("HandleCommand unlinked: %v", err)
	}
	if len(gh.createdBodies) != 1 || !strings.Contains(gh.createdBodies[0], signupMarker) {
		t.Fatalf("expected one signup comment, got %v", gh.createdBodies)
	}
	if len(store.usage) != 0 {
		t.Fatalf("usage counted for gated command: %v", store.usage)
	}
}
