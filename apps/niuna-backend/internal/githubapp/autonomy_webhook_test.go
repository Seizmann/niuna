package githubapp

import (
	"strings"
	"testing"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/jobs"
)

const prSynchronizeBody = `{
  "action": "synchronize",
  "installation": {"id": 555},
  "repository": {"id": 1001, "name": "alpha", "full_name": "octo-org/alpha"},
  "pull_request": {"number": 7, "draft": false,
    "head": {"sha": "abc1234"},
    "user": {"id": 7, "login": "octocat", "type": "User"}},
  "sender": {"id": 8, "login": "SENDER", "type": "SENDER_TYPE"}
}`

func TestWebhookNiunaFixCommitSuppressesAutoFix(t *testing.T) {
	// Niuna's own auto-fix commit: re-review enqueued with
	// suppress_auto_fix, so auto-fix can never retrigger itself.
	store := &fakeStore{}
	body := strings.Replace(prSynchronizeBody, "SENDER_TYPE", "Bot", 1)
	body = strings.Replace(body, "SENDER", "rexio-niuna[bot]", 1)
	_, resp := deliver(t, testHandler(store), "pull_request",
		"d-fix-sync", body, true)
	if resp["status"] != "accepted" || len(store.jobRequests) != 1 {
		t.Fatalf("niuna synchronize: %v %+v", resp, store.jobRequests)
	}
	req := store.jobRequests[0]
	if req.Type != jobs.TypeIncrementalReview ||
		req.Payload["suppress_auto_fix"] != true {
		t.Fatalf("expected suppressed incremental review, got %+v", req)
	}

	// Another bot's synchronize stays ignored.
	store = &fakeStore{}
	body = strings.Replace(prSynchronizeBody, "SENDER_TYPE", "Bot", 1)
	body = strings.Replace(body, "SENDER", "dependabot[bot]", 1)
	_, resp = deliver(t, testHandler(store), "pull_request",
		"d-bot-sync", body, true)
	if resp["status"] != "ignored" || len(store.jobRequests) != 0 {
		t.Fatalf("other bot synchronize must be ignored: %v", resp)
	}

	// Human synchronize: normal review, auto-fix not suppressed.
	store = &fakeStore{}
	body = strings.Replace(prSynchronizeBody, "SENDER_TYPE", "User", 1)
	body = strings.Replace(body, "SENDER", "octocat", 1)
	_, resp = deliver(t, testHandler(store), "pull_request",
		"d-human-sync", body, true)
	if resp["status"] != "accepted" ||
		store.jobRequests[0].Payload["suppress_auto_fix"] != false {
		t.Fatalf("human synchronize: %v %+v", resp, store.jobRequests)
	}
}

func TestWebhookMergeWatcherEvents(t *testing.T) {
	cases := []struct {
		name      string
		event     string
		body      string
		wantJob   bool
		wantPR    int
		wantHead  string
		wantState string
	}{
		{
			name:  "check suite completed",
			event: "check_suite",
			body: `{"action":"completed","installation":{"id":555},
				"repository":{"id":1001,"full_name":"octo-org/alpha"},
				"check_suite":{"head_sha":"abc1234","conclusion":"success",
					"pull_requests":[{"number":7,"head":{"sha":"abc1234","ref":"feat"}}]},
				"sender":{"id":9,"login":"github-actions[bot]","type":"Bot"}}`,
			wantJob: true, wantPR: 7, wantHead: "abc1234",
		},
		{
			name:  "check suite requested ignored",
			event: "check_suite",
			body: `{"action":"requested","installation":{"id":555},
				"repository":{"id":1001,"full_name":"octo-org/alpha"},
				"check_suite":{"head_sha":"abc1234","pull_requests":[]},
				"sender":{"id":9,"login":"github-actions[bot]","type":"Bot"}}`,
			wantJob: false,
		},
		{
			name:  "status success resolves by sha",
			event: "status",
			body: `{"state":"success","sha":"abc1234",
				"installation":{"id":555},
				"repository":{"id":1001,"full_name":"octo-org/alpha"},
				"branches":[{"name":"feat"}],
				"sender":{"id":9,"login":"ci-bot","type":"Bot"}}`,
			wantJob: true, wantPR: 0, wantHead: "abc1234",
		},
		{
			name:  "status failure ignored",
			event: "status",
			body: `{"state":"failure","sha":"abc1234",
				"installation":{"id":555},
				"repository":{"id":1001,"full_name":"octo-org/alpha"},
				"sender":{"id":9,"login":"ci-bot","type":"Bot"}}`,
			wantJob: false,
		},
		{
			name:  "review submitted (human approval)",
			event: "pull_request_review",
			body: `{"action":"submitted","installation":{"id":555},
				"repository":{"id":1001,"full_name":"octo-org/alpha"},
				"review":{"state":"approved","user":{"id":7,"login":"octocat","type":"User"}},
				"pull_request":{"number":7,"draft":false,"head":{"sha":"abc1234"},
					"user":{"id":7,"login":"octocat","type":"User"}},
				"sender":{"id":7,"login":"octocat","type":"User"}}`,
			wantJob: true, wantPR: 7, wantHead: "abc1234",
		},
		{
			name:  "review submitted (niuna approval)",
			event: "pull_request_review",
			body: `{"action":"submitted","installation":{"id":555},
				"repository":{"id":1001,"full_name":"octo-org/alpha"},
				"review":{"state":"approved","user":{"id":10,"login":"rexio-niuna[bot]","type":"Bot"}},
				"pull_request":{"number":7,"draft":false,"head":{"sha":"abc1234"},
					"user":{"id":7,"login":"octocat","type":"User"}},
				"sender":{"id":10,"login":"rexio-niuna[bot]","type":"Bot"}}`,
			wantJob: true, wantPR: 7, wantHead: "abc1234",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			_, resp := deliver(t, testHandler(store), tc.event,
				"d-"+tc.name, tc.body, true)
			if !tc.wantJob {
				if resp["status"] != "ignored" || len(store.jobRequests) != 0 {
					t.Fatalf("expected ignored, got %v %+v", resp, store.jobRequests)
				}
				return
			}
			if resp["status"] != "accepted" || len(store.jobRequests) != 1 {
				t.Fatalf("expected accepted job, got %v %+v", resp, store.jobRequests)
			}
			req := store.jobRequests[0]
			if req.Type != jobs.TypeAutonomyMerge ||
				req.Payload["pr_number"] != tc.wantPR ||
				req.Payload["head_sha"] != tc.wantHead {
				t.Fatalf("merge job wrong: %+v", req)
			}
		})
	}
}
