package githubapp

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func TestAutonomyApprovalReviewsAndMerge(t *testing.T) {
	var approveBody, mergeBody map[string]any
	client := fakeGitHub(t, map[string]http.HandlerFunc{
		"/repos/acme/widgets/pulls/7/reviews": func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				_ = json.NewDecoder(r.Body).Decode(&approveBody)
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"id":9}`))
				return
			}
			_, _ = w.Write([]byte(`[
				{"id":1,"state":"APPROVED","commit_id":"abc1234","submitted_at":"2026-12-25T10:00:00Z","user":{"login":"rexio-niuna[bot]","type":"Bot"}},
				{"id":2,"state":"CHANGES_REQUESTED","commit_id":"abc1234","submitted_at":"2026-12-25T11:00:00Z","user":{"login":"sijan","type":"User"}}
			]`))
		},
		"/repos/acme/widgets/pulls/7/merge": func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPut {
				t.Errorf("merge method = %s", r.Method)
			}
			_ = json.NewDecoder(r.Body).Decode(&mergeBody)
			_, _ = w.Write([]byte(`{"sha":"merged123","merged":true,"message":"Pull Request successfully merged"}`))
		},
	})
	ctx := context.Background()
	if err := client.CreateApprovalReview(ctx, 99, "acme/widgets", 7,
		"abc1234", "Approved."); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if approveBody["event"] != "APPROVE" || approveBody["commit_id"] != "abc1234" {
		t.Fatalf("approve body = %v", approveBody)
	}
	reviews, err := client.ListPullRequestReviews(ctx, 99, "acme/widgets", 7)
	if err != nil || len(reviews) != 2 || !reviews[0].AuthorBot ||
		reviews[1].State != "CHANGES_REQUESTED" {
		t.Fatalf("reviews=%+v err=%v", reviews, err)
	}
	result, err := client.MergePullRequest(ctx, 99, "acme/widgets", 7,
		"abc1234", "squash")
	if err != nil || !result.Merged || result.SHA != "merged123" {
		t.Fatalf("merge=%+v err=%v", result, err)
	}
	if mergeBody["merge_method"] != "squash" || mergeBody["sha"] != "abc1234" {
		t.Fatalf("merge body = %v", mergeBody)
	}
}

func TestAutonomyChecksAndCombinedStatus(t *testing.T) {
	client := fakeGitHub(t, map[string]http.HandlerFunc{
		"/repos/acme/widgets/commits/abc1234/status": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"state":"success","total_count":2}`))
		},
		"/repos/acme/widgets/commits/abc1234/check-runs": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"total_count":2,"check_runs":[
				{"name":"CI","status":"completed","conclusion":"success","app":{"slug":"github-actions"}},
				{"name":"RexiO Niuna","status":"completed","conclusion":"success","app":{"slug":"rexio-niuna"}}
			]}`))
		},
	})
	ctx := context.Background()
	status, err := client.GetCombinedStatus(ctx, 99, "acme/widgets", "abc1234")
	if err != nil || status.State != "success" || status.Total != 2 {
		t.Fatalf("status=%+v err=%v", status, err)
	}
	runs, err := client.ListCheckRuns(ctx, 99, "acme/widgets", "abc1234")
	if err != nil || len(runs) != 2 || runs[1].AppSlug != "rexio-niuna" {
		t.Fatalf("runs=%+v err=%v", runs, err)
	}
}

func TestAutonomyGitDataCommitFlow(t *testing.T) {
	var treeBody, commitBody, refBody map[string]any
	client := fakeGitHub(t, map[string]http.HandlerFunc{
		"/repos/acme/widgets/git/commits/abc1234": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"sha":"abc1234","tree":{"sha":"tree-base"}}`))
		},
		"/repos/acme/widgets/git/blobs": func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["content"] != "package a\n" || body["encoding"] != "utf-8" {
				t.Errorf("blob body = %v", body)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"sha":"blob-1"}`))
		},
		"/repos/acme/widgets/git/trees": func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&treeBody)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"sha":"tree-new"}`))
		},
		"/repos/acme/widgets/git/commits": func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&commitBody)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"sha":"fix1234"}`))
		},
		"/repos/acme/widgets/git/refs/heads/feat/fix": func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPatch {
				t.Errorf("ref method = %s", r.Method)
			}
			_ = json.NewDecoder(r.Body).Decode(&refBody)
			_, _ = w.Write([]byte(`{"ref":"refs/heads/feat/fix"}`))
		},
	})
	ctx := context.Background()
	treeSHA, err := client.GetCommitTreeSHA(ctx, 99, "acme/widgets", "abc1234")
	if err != nil || treeSHA != "tree-base" {
		t.Fatalf("tree=%q err=%v", treeSHA, err)
	}
	blobSHA, err := client.CreateBlob(ctx, 99, "acme/widgets", "package a\n")
	if err != nil || blobSHA != "blob-1" {
		t.Fatalf("blob=%q err=%v", blobSHA, err)
	}
	newTree, err := client.CreateTree(ctx, 99, "acme/widgets", treeSHA,
		[]TreeEntry{{Path: "a.go", Mode: "100644", Type: "blob", SHA: blobSHA}})
	if err != nil || newTree != "tree-new" || treeBody["base_tree"] != "tree-base" {
		t.Fatalf("new tree=%q body=%v err=%v", newTree, treeBody, err)
	}
	commitSHA, err := client.CreateCommit(ctx, 99, "acme/widgets",
		"fix: apply Niuna auto-fix", newTree, []string{"abc1234"})
	if err != nil || commitSHA != "fix1234" {
		t.Fatalf("commit=%q err=%v", commitSHA, err)
	}
	parents, _ := commitBody["parents"].([]any)
	if len(parents) != 1 || parents[0] != "abc1234" {
		t.Fatalf("commit parents = %v", commitBody)
	}
	if err := client.UpdateBranchRef(ctx, 99, "acme/widgets",
		"feat/fix", commitSHA); err != nil {
		t.Fatalf("update ref: %v", err)
	}
	if refBody["force"] != false || refBody["sha"] != "fix1234" {
		t.Fatalf("ref body = %v (force must be false)", refBody)
	}
}

func TestPullRequestForkDetection(t *testing.T) {
	client := fakeGitHub(t, map[string]http.HandlerFunc{
		"/repos/acme/widgets/pulls/8": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"number":8,"state":"open","user":{"login":"sijan","type":"User"},
				"head":{"sha":"abc1234","ref":"feat","repo":{"full_name":"sijan/widgets","fork":true}},
				"base":{"sha":"def5678","ref":"main","repo":{"full_name":"acme/widgets"}}}`))
		},
	})
	pr, err := client.GetPullRequest(context.Background(), 99, "acme/widgets", 8)
	if err != nil {
		t.Fatalf("get pr: %v", err)
	}
	if !pr.IsFork() || pr.HeadRepoFullName != "sijan/widgets" {
		t.Fatalf("fork PR not detected: %+v", pr)
	}
	same := PullRequest{HeadRepoFullName: "acme/widgets", BaseRepoFullName: "acme/widgets"}
	if same.IsFork() {
		t.Fatal("same-repo PR reported as fork")
	}
	if !(PullRequest{}).IsFork() {
		t.Fatal("unknown head repo must fail closed as fork")
	}
}
