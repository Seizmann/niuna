package review

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/githubapp"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/jobs"
)

func TestCycleWindow(t *testing.T) {
	utc := time.UTC
	cases := []struct {
		name      string
		anchor    time.Time
		now       time.Time
		wantStart time.Time
		wantEnd   time.Time
	}{
		{
			name:      "same cycle",
			anchor:    time.Date(2026, 12, 24, 10, 0, 0, 0, utc),
			now:       time.Date(2027, 1, 10, 0, 0, 0, 0, utc),
			wantStart: time.Date(2026, 12, 24, 10, 0, 0, 0, utc),
			wantEnd:   time.Date(2027, 1, 24, 10, 0, 0, 0, utc),
		},
		{
			name:      "exact boundary starts new cycle",
			anchor:    time.Date(2026, 12, 24, 10, 0, 0, 0, utc),
			now:       time.Date(2027, 1, 24, 10, 0, 0, 0, utc),
			wantStart: time.Date(2027, 1, 24, 10, 0, 0, 0, utc),
			wantEnd:   time.Date(2027, 2, 24, 10, 0, 0, 0, utc),
		},
		{
			name:      "jan 31 anchor clamps to feb 28",
			anchor:    time.Date(2027, 1, 31, 9, 0, 0, 0, utc),
			now:       time.Date(2027, 3, 1, 0, 0, 0, 0, utc),
			wantStart: time.Date(2027, 2, 28, 9, 0, 0, 0, utc),
			wantEnd:   time.Date(2027, 3, 31, 9, 0, 0, 0, utc),
		},
		{
			name:      "jan 31 anchor returns to mar 31",
			anchor:    time.Date(2027, 1, 31, 9, 0, 0, 0, utc),
			now:       time.Date(2027, 4, 15, 0, 0, 0, 0, utc),
			wantStart: time.Date(2027, 3, 31, 9, 0, 0, 0, utc),
			wantEnd:   time.Date(2027, 4, 30, 9, 0, 0, 0, utc),
		},
		{
			name:      "leap year feb 29",
			anchor:    time.Date(2028, 1, 31, 9, 0, 0, 0, utc),
			now:       time.Date(2028, 3, 1, 0, 0, 0, 0, utc),
			wantStart: time.Date(2028, 2, 29, 9, 0, 0, 0, utc),
			wantEnd:   time.Date(2028, 3, 31, 9, 0, 0, 0, utc),
		},
		{
			name:      "many months later",
			anchor:    time.Date(2026, 12, 24, 10, 0, 0, 0, utc),
			now:       time.Date(2028, 6, 1, 0, 0, 0, 0, utc),
			wantStart: time.Date(2028, 5, 24, 10, 0, 0, 0, utc),
			wantEnd:   time.Date(2028, 6, 24, 10, 0, 0, 0, utc),
		},
		{
			name:      "before anchor",
			anchor:    time.Date(2026, 12, 24, 10, 0, 0, 0, utc),
			now:       time.Date(2026, 12, 1, 0, 0, 0, 0, utc),
			wantStart: time.Date(2026, 12, 24, 10, 0, 0, 0, utc),
			wantEnd:   time.Date(2027, 1, 24, 10, 0, 0, 0, utc),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start, end := CycleWindow(tc.anchor, tc.now)
			if !start.Equal(tc.wantStart) || !end.Equal(tc.wantEnd) {
				t.Fatalf("CycleWindow(%v, %v) = [%v, %v), want [%v, %v)",
					tc.anchor, tc.now, start, end, tc.wantStart, tc.wantEnd)
			}
		})
	}
}

func reviewJobDelivery(delivery string) jobs.Job {
	payload, _ := json.Marshal(map[string]any{
		"delivery_id":            delivery,
		"github_installation_id": 99,
		"github_repository_id":   1234,
		"repository_full_name":   "acme/widgets",
		"pr_number":              7,
		"head_sha":               headSHA,
	})
	return jobs.Job{ID: "job-1", Type: jobs.TypeAutoReview, Payload: payload}
}

func limitErrFor(cycleStart time.Time) *LimitReachedError {
	return &LimitReachedError{
		Plan: "free", Limit: FreeReviewLimit,
		CycleStart: cycleStart, CycleEnd: cycleStart.AddDate(0, 1, 0),
	}
}

func TestAutoReviewLimitCommentOncePerCycle(t *testing.T) {
	gh := &fakeGitHub{pr: openPR(), files: []githubapp.PRFile{file("src/main.go", simplePatch, 3)}}
	store := &fakeStore{ctx: baseContext()}
	cycleStart := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	store.claimLimitErr = limitErrFor(cycleStart)
	engine := engineWith(t, gh, store, nil)

	for _, delivery := range []string{"d1", "d2"} {
		if err := engine.Handle(context.Background(), reviewJobDelivery(delivery)); err != nil {
			t.Fatalf("Handle(%s): %v", delivery, err)
		}
	}
	if len(gh.createdBodies) != 1 {
		t.Fatalf("limit comments = %d, want 1", len(gh.createdBodies))
	}
	body := gh.createdBodies[0]
	if !strings.Contains(body, "50 reviews") || !strings.Contains(body, "https://niuna.rexio.pro") {
		t.Fatalf("limit comment missing limit/upgrade link:\n%s", body)
	}
	if len(store.usage) != 0 {
		t.Fatalf("usage counted for limit comment: %v", store.usage)
	}
	if gh.checkCreated {
		t.Fatal("check run created for limit-blocked review")
	}

	// Next cycle: a fresh limit comment is posted again.
	store.claimLimitErr = limitErrFor(cycleStart.AddDate(0, 1, 0))
	if err := engine.Handle(context.Background(), reviewJobDelivery("d3")); err != nil {
		t.Fatalf("Handle next cycle: %v", err)
	}
	if len(gh.createdBodies) != 2 {
		t.Fatalf("limit comments after next cycle = %d, want 2", len(gh.createdBodies))
	}
}

func TestCommandLimitCommentAndHelpStaysFree(t *testing.T) {
	gh := &fakeGitHub{triggerComment: githubapp.Comment{
		ID: 9001, Body: "@rexio-niuna summary", Author: "sijan",
	}}
	store := &fakeStore{}
	store.claimLimitErr = limitErrFor(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC))
	engine := commandSetup(t, gh, store, nil)

	if err := engine.HandleCommand(context.Background(),
		commandJob(CommandSummary, "sijan", "issue_comment", "cmd-1")); err != nil {
		t.Fatalf("HandleCommand summary at limit: %v", err)
	}
	if len(gh.createdBodies) != 1 || !strings.Contains(gh.createdBodies[0], "limit:usage") {
		t.Fatalf("expected one usage-limit comment, got %v", gh.createdBodies)
	}
	if len(store.usage) != 0 {
		t.Fatalf("usage counted at limit: %v", store.usage)
	}

	// Unknown/help commands remain free even at the limit.
	gh.triggerComment.Body = "@rexio-niuna frobnicate"
	if err := engine.HandleCommand(context.Background(),
		commandJob(CommandUnknown, "sijan", "issue_comment", "cmd-2")); err != nil {
		t.Fatalf("HandleCommand unknown at limit: %v", err)
	}
	if len(gh.createdBodies) != 2 || !strings.Contains(gh.createdBodies[1], "command:unknown") {
		t.Fatalf("expected help comment at limit, got %v", gh.createdBodies)
	}
}

func limitCommentJob(command, delivery string) jobs.Job {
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
	return jobs.Job{ID: "job-limit", Type: jobs.TypeLimitComment, Payload: payload}
}

func TestRepoLimitCommentOnce(t *testing.T) {
	ctx := baseContext()
	ctx.RepoActive = false
	gh := &fakeGitHub{pr: openPR()}
	store := &fakeStore{ctx: ctx}
	engine := engineWith(t, gh, store, nil)

	for _, delivery := range []string{"d1", "d2"} {
		if err := engine.HandleLimitComment(context.Background(), limitCommentJob("", delivery)); err != nil {
			t.Fatalf("HandleLimitComment(%s): %v", delivery, err)
		}
	}
	if len(gh.createdBodies) != 1 {
		t.Fatalf("repo limit comments = %d, want 1", len(gh.createdBodies))
	}
	if !strings.Contains(gh.createdBodies[0], "2 active repositories") ||
		!strings.Contains(gh.createdBodies[0], "https://niuna.rexio.pro") {
		t.Fatalf("repo limit comment content:\n%s", gh.createdBodies[0])
	}
}

func TestRepoLimitSilentWhenDisabledOrActive(t *testing.T) {
	for name, mutate := range map[string]func(*Context){
		"disabled": func(c *Context) { c.RepoActive = false; c.RepoEnabled = false },
		"removed":  func(c *Context) { c.RepoActive = false; c.RepoRemoved = true },
		"active":   func(c *Context) { c.RepoActive = true },
		"paid":     func(c *Context) { c.RepoActive = false; c.Plan = "paid" },
		"suspended": func(c *Context) {
			c.RepoActive = false
			c.InstallationStatus = "suspended"
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := baseContext()
			mutate(&ctx)
			gh := &fakeGitHub{pr: openPR()}
			engine := engineWith(t, gh, &fakeStore{ctx: ctx}, nil)
			if err := engine.HandleLimitComment(context.Background(), limitCommentJob("", "d1")); err != nil {
				t.Fatalf("HandleLimitComment: %v", err)
			}
			if len(gh.createdBodies) != 0 {
				t.Fatalf("expected silence, got %v", gh.createdBodies)
			}
		})
	}
}

func TestRepoLimitCommandRequiresAuthorization(t *testing.T) {
	ctx := baseContext()
	ctx.RepoActive = false
	gh := &fakeGitHub{
		pr: openPR(),
		triggerComment: githubapp.Comment{
			ID: 9001, Body: "@rexio-niuna summary", Author: "stranger",
		},
		permission: "none",
	}
	engine := engineWith(t, gh, &fakeStore{ctx: ctx}, nil)
	job := limitCommentJob(CommandSummary, "d1")
	// Sender must match the comment author for the authorization path.
	var payload map[string]any
	_ = json.Unmarshal(job.Payload, &payload)
	payload["sender_login"] = "stranger"
	payload["event"] = "issue_comment"
	job.Payload, _ = json.Marshal(payload)
	if err := engine.HandleLimitComment(context.Background(), job); err != nil {
		t.Fatalf("HandleLimitComment: %v", err)
	}
	if len(gh.createdBodies) != 0 {
		t.Fatalf("unauthorized command produced comment: %v", gh.createdBodies)
	}
}

func TestLimitCommentsBanglaNoModelName(t *testing.T) {
	usage := RenderUsageLimitComment("bn", limitErrFor(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)))
	repo := RenderRepoLimitComment("bn")
	for name, body := range map[string]string{"usage": usage, "repo": repo} {
		if !strings.Contains(body, "https://niuna.rexio.pro") {
			t.Fatalf("%s Bangla limit comment missing upgrade link:\n%s", name, body)
		}
		if strings.Contains(body, "model") {
			t.Fatalf("%s limit comment mentions model:\n%s", name, body)
		}
	}
}

// TestUsageWindowTrialRules pins the star-trial counting rules:
// trial window + paid limit while active; monthly window with
// trial-usage exclusion afterwards.
func TestUsageWindowTrialRules(t *testing.T) {
	utc := time.UTC
	anchor := time.Date(2026, 12, 1, 10, 0, 0, 0, utc)
	claimed := time.Date(2026, 12, 25, 12, 0, 0, 0, utc)
	ends := claimed.Add(7 * 24 * time.Hour)

	// Active trial: window is the trial, effective paid, limit 500.
	start, end, eff, exclude := UsageWindow("free", &claimed, &ends, nil, anchor,
		claimed.Add(24*time.Hour))
	if !start.Equal(claimed) || !end.Equal(ends) || eff != "paid" || exclude {
		t.Fatalf("active trial: %v..%v eff=%q exclude=%v", start, end, eff, exclude)
	}
	if ReviewLimit(eff) != PaidReviewLimit {
		t.Fatalf("active trial limit = %d, want %d", ReviewLimit(eff), PaidReviewLimit)
	}

	// Expired trial, same monthly cycle: monthly window, free,
	// trial usage excluded from the count.
	start, end, eff, exclude = UsageWindow("free", &claimed, &ends, nil, anchor,
		ends.Add(time.Hour)) // 2027-01-01 13:00, cycle Dec 1 -> Jan 1? no: Jan 1 10:00 boundary passed
	if eff != "free" || !exclude {
		t.Fatalf("expired trial: eff=%q exclude=%v", eff, exclude)
	}
	if wantStart, wantEnd := CycleWindow(anchor, ends.Add(time.Hour)); !start.Equal(wantStart) || !end.Equal(wantEnd) {
		t.Fatalf("expired trial window %v..%v, want monthly %v..%v", start, end, wantStart, wantEnd)
	}
	if ReviewLimit(eff) != FreeReviewLimit {
		t.Fatalf("expired trial limit = %d, want %d", ReviewLimit(eff), FreeReviewLimit)
	}

	// No trial ever: plain monthly window, no exclusion.
	_, _, eff, exclude = UsageWindow("free", nil, nil, nil, anchor, claimed)
	if eff != "free" || exclude {
		t.Fatalf("no trial: eff=%q exclude=%v", eff, exclude)
	}

	// Stored paid (bought during/after trial): paid, monthly window,
	// exclusion retained (only widens quota).
	start, _, eff, exclude = UsageWindow("paid", &claimed, &ends, nil, anchor,
		ends.Add(24*time.Hour))
	if eff != "paid" || !exclude || start.Equal(claimed) {
		t.Fatalf("paid after trial: start=%v eff=%q exclude=%v", start, eff, exclude)
	}
	// Stored paid with trial still active: trial window still
	// applies (same 500 limit either way).
	start, end, eff, _ = UsageWindow("paid", &claimed, &ends, nil, anchor,
		claimed.Add(time.Hour))
	if !start.Equal(claimed) || !end.Equal(ends) || eff != "paid" {
		t.Fatalf("paid during trial: %v..%v eff=%q", start, end, eff)
	}
}

// TestUsageWindowGrantRules pins the Pro-grant counting rules
// (2026-12-26): an active grant is effective paid with the 500
// limit on the monthly anchored window — never a window reset —
// and the trial window still wins while the trial runs.
func TestUsageWindowGrantRules(t *testing.T) {
	utc := time.UTC
	anchor := time.Date(2026, 12, 1, 10, 0, 0, 0, utc)
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, utc)
	grantEnds := now.Add(30 * 24 * time.Hour)

	// Active grant, no trial: monthly window, paid, limit 500, no
	// exclusion. Usage earlier in the cycle counts (no reset).
	start, end, eff, exclude := UsageWindow("free", nil, nil,
		&grantEnds, anchor, now)
	wantStart, wantEnd := CycleWindow(anchor, now)
	if !start.Equal(wantStart) || !end.Equal(wantEnd) ||
		eff != "paid" || exclude {
		t.Fatalf("active grant: %v..%v eff=%q exclude=%v, want monthly %v..%v paid",
			start, end, eff, exclude, wantStart, wantEnd)
	}
	if ReviewLimit(eff) != PaidReviewLimit {
		t.Fatalf("active grant limit = %d, want %d",
			ReviewLimit(eff), PaidReviewLimit)
	}

	// Expired grant: back to free on the same monthly window.
	expired := now.Add(-time.Hour)
	_, _, eff, _ = UsageWindow("free", nil, nil, &expired, anchor, now)
	if eff != "free" || ReviewLimit(eff) != FreeReviewLimit {
		t.Fatalf("expired grant eff=%q, want free", eff)
	}

	// Grant stacked during an active trial: trial window wins
	// while the trial runs; after trial expiry the grant keeps
	// the installation paid on the monthly window with trial
	// usage excluded.
	claimed := now.Add(-24 * time.Hour)
	trialEnds := claimed.Add(7 * 24 * time.Hour)
	start, end, eff, exclude = UsageWindow("free", &claimed,
		&trialEnds, &grantEnds, anchor, now)
	if !start.Equal(claimed) || !end.Equal(trialEnds) ||
		eff != "paid" || exclude {
		t.Fatalf("trial+grant: %v..%v eff=%q exclude=%v, want trial window",
			start, end, eff, exclude)
	}
	afterTrial := trialEnds.Add(time.Hour)
	start, end, eff, exclude = UsageWindow("free", &claimed,
		&trialEnds, &grantEnds, anchor, afterTrial)
	wantStart, wantEnd = CycleWindow(anchor, afterTrial)
	if !start.Equal(wantStart) || !end.Equal(wantEnd) ||
		eff != "paid" || !exclude {
		t.Fatalf("grant after trial: %v..%v eff=%q exclude=%v, want monthly paid + exclusion",
			start, end, eff, exclude)
	}
}
