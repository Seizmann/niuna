package githubapp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeGitHub serves token exchange plus programmable routes.
func fakeGitHub(t *testing.T, routes map[string]http.HandlerFunc) *Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/app/installations/99/access_tokens", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"token":      "installation-token",
			"expires_at": time.Now().Add(time.Hour).Format(time.RFC3339),
		})
	})
	for pattern, handler := range routes {
		mux.HandleFunc(pattern, handler)
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	_, pemText := testPrivateKeyPEM(t)
	client, err := NewClient(12345, pemText, ClientOptions{BaseURL: server.URL})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	return client
}

func TestGetPullRequestAndFilesPagination(t *testing.T) {
	client := fakeGitHub(t, map[string]http.HandlerFunc{
		"/repos/acme/widgets/pulls/7": func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer installation-token" {
				t.Errorf("missing installation token auth")
			}
			_, _ = w.Write([]byte(`{"number":7,"state":"open","draft":false,"title":"Add cache","body":"desc","user":{"login":"sijan","type":"User"},"head":{"sha":"abc1234","ref":"feat"},"base":{"sha":"def5678","ref":"main"}}`))
		},
		"/repos/acme/widgets/pulls/7/files": func(w http.ResponseWriter, r *http.Request) {
			page := r.URL.Query().Get("page")
			if page == "1" {
				files := make([]map[string]any, 100)
				for i := range files {
					files[i] = map[string]any{"filename": fmt.Sprintf("f%d.go", i), "status": "modified", "patch": "@@ -1 +1 @@\n+x"}
				}
				_ = json.NewEncoder(w).Encode(files)
				return
			}
			_, _ = w.Write([]byte(`[{"filename":"last.go","status":"added","additions":3,"patch":"@@ -0,0 +1 @@\n+hi"}]`))
		},
	})
	ctx := context.Background()
	pr, err := client.GetPullRequest(ctx, 99, "acme/widgets", 7)
	if err != nil || pr.HeadSHA != "abc1234" || pr.Author != "sijan" || pr.Draft {
		t.Fatalf("pr=%+v err=%v", pr, err)
	}
	files, err := client.ListPullRequestFiles(ctx, 99, "acme/widgets", 7)
	if err != nil || len(files) != 101 || files[100].Filename != "last.go" {
		t.Fatalf("files=%d err=%v", len(files), err)
	}
}

func TestCompareAndFileContent(t *testing.T) {
	client := fakeGitHub(t, map[string]http.HandlerFunc{
		"/repos/acme/widgets/compare/aaa1111...bbb2222": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"files":[{"filename":"a.go","status":"modified","patch":"@@ -1 +1 @@\n+y"}]}`))
		},
		"/repos/acme/widgets/contents/AGENTS.md": func(w http.ResponseWriter, r *http.Request) {
			encoded := base64.StdEncoding.EncodeToString([]byte("# Rules\nBe kind."))
			_ = json.NewEncoder(w).Encode(map[string]any{
				"content": encoded, "encoding": "base64", "size": 15,
			})
		},
		"/repos/acme/widgets/contents/CONTRIBUTING.md": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		},
	})
	ctx := context.Background()
	files, err := client.CompareFiles(ctx, 99, "acme/widgets", "aaa1111", "bbb2222")
	if err != nil || len(files) != 1 {
		t.Fatalf("compare files=%v err=%v", files, err)
	}
	content, found, err := client.GetFileContent(ctx, 99, "acme/widgets", "AGENTS.md", "bbb2222", 8000)
	if err != nil || !found || !strings.Contains(content, "Be kind") {
		t.Fatalf("content=%q found=%v err=%v", content, found, err)
	}
	_, found, err = client.GetFileContent(ctx, 99, "acme/widgets", "CONTRIBUTING.md", "bbb2222", 8000)
	if err != nil || found {
		t.Fatalf("missing file: found=%v err=%v", found, err)
	}
}

func TestCreateReviewCommentOnlyAndCheckRun(t *testing.T) {
	var reviewBody map[string]any
	client := fakeGitHub(t, map[string]http.HandlerFunc{
		"/repos/acme/widgets/pulls/7/reviews": func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&reviewBody)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":1}`))
		},
		"/repos/acme/widgets/check-runs": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":55,"html_url":"https://example.test/check/55"}`))
		},
		"/repos/acme/widgets/check-runs/55": func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["conclusion"] != "neutral" || body["status"] != "completed" {
				t.Errorf("check completion = %v", body)
			}
			_, _ = w.Write([]byte(`{"id":55}`))
		},
		"/repos/acme/widgets/issues/7/comments": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":777}`))
		},
	})
	ctx := context.Background()
	err := client.CreateReview(ctx, 99, "acme/widgets", 7, "abc1234",
		[]InlineComment{{Path: "a.go", Line: 3, Body: "note"}})
	if err != nil {
		t.Fatalf("create review: %v", err)
	}
	if reviewBody["event"] != "COMMENT" {
		t.Fatalf("review event = %v, must always be COMMENT", reviewBody["event"])
	}
	check, err := client.CreateCheckRun(ctx, 99, "acme/widgets", "abc1234")
	if err != nil || check.ID != 55 {
		t.Fatalf("check=%+v err=%v", check, err)
	}
	if err := client.CompleteCheckRun(ctx, 99, "acme/widgets", 55,
		"neutral", "Skipped", "why"); err != nil {
		t.Fatalf("complete check: %v", err)
	}
	id, err := client.CreateIssueComment(ctx, 99, "acme/widgets", 7, "summary")
	if err != nil || id != 777 {
		t.Fatalf("comment id=%d err=%v", id, err)
	}
}

func TestAPIErrorKinds(t *testing.T) {
	client := fakeGitHub(t, map[string]http.HandlerFunc{
		"/repos/acme/widgets/pulls/404": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		},
		"/repos/acme/widgets/pulls/422/reviews": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"message":"line must be part of the diff"}`))
		},
	})
	ctx := context.Background()
	_, err := client.GetPullRequest(ctx, 99, "acme/widgets", 404)
	if !IsNotFound(err) {
		t.Fatalf("expected not found, got %v", err)
	}
	err = client.CreateReview(ctx, 99, "acme/widgets", 422, "abc1234",
		[]InlineComment{{Path: "a.go", Line: 999, Body: "x"}})
	if !IsValidation(err) {
		t.Fatalf("expected validation error, got %v", err)
	}
}

func TestListInstallationRepositoriesPagination(t *testing.T) {
	client := fakeGitHub(t, map[string]http.HandlerFunc{
		"/installation/repositories": func(w http.ResponseWriter, r *http.Request) {
			page := r.URL.Query().Get("page")
			repos := make([]map[string]any, 0, 100)
			start := 1
			count := 100
			if page == "2" {
				start = 101
				count = 1
			}
			for i := 0; i < count; i++ {
				id := start + i
				repos = append(repos, map[string]any{
					"id": id, "name": fmt.Sprintf("repo-%d", id),
					"full_name": fmt.Sprintf("acme/repo-%d", id), "private": false,
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total_count": 101, "repository_selection": "selected",
				"repositories": repos,
			})
		},
	})
	result, err := client.ListInstallationRepositories(context.Background(), 99)
	if err != nil {
		t.Fatalf("list installation repositories: %v", err)
	}
	if result.Selection != "selected" || result.TotalCount != 101 ||
		len(result.Repositories) != 101 || result.Repositories[100].FullName != "acme/repo-101" {
		t.Fatalf("unexpected result: selection=%q total=%d repos=%d",
			result.Selection, result.TotalCount, len(result.Repositories))
	}
}

func TestCommandCommentAndPermissionEndpoints(t *testing.T) {
	client := fakeGitHub(t, map[string]http.HandlerFunc{
		"/repos/acme/widgets/issues/comments/9001": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"id":9001,"body":"@rexio-niuna summary","user":{"login":"sijan","type":"User"}}`))
		},
		"/repos/acme/widgets/pulls/comments/9002": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"id":9002,"body":"@rexio-niuna explain why?","path":"src/main.go","line":2,"diff_hunk":"@@ -1 +1 @@\n+x","user":{"login":"tanisha","type":"User"}}`))
		},
		"/repos/acme/widgets/issues/7/comments": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`[{"id":1,"body":"hi","user":{"login":"sijan","type":"User"}},{"id":2,"body":"<!-- rexio-niuna:command:summary -->","user":{"login":"rexio-niuna[bot]","type":"Bot"}}]`))
		},
		"/repos/acme/widgets/collaborators/tanisha/permission": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"permission":"write","role_name":"maintain"}`))
		},
		"/repos/acme/widgets/collaborators/mallory/permission": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		},
	})
	ctx := context.Background()
	comment, err := client.GetIssueComment(ctx, 99, "acme/widgets", 9001)
	if err != nil || comment.Author != "sijan" || comment.AuthorBot {
		t.Fatalf("issue comment=%+v err=%v", comment, err)
	}
	reviewComment, err := client.GetReviewComment(ctx, 99, "acme/widgets", 9002)
	if err != nil || reviewComment.Path != "src/main.go" || reviewComment.Line != 2 {
		t.Fatalf("review comment=%+v err=%v", reviewComment, err)
	}
	comments, err := client.ListIssueComments(ctx, 99, "acme/widgets", 7)
	if err != nil || len(comments) != 2 || !comments[1].AuthorBot {
		t.Fatalf("comments=%+v err=%v", comments, err)
	}
	permission, err := client.RepositoryPermission(ctx, 99, "acme/widgets", "tanisha")
	if err != nil || permission != "write" {
		t.Fatalf("permission=%q err=%v", permission, err)
	}
	permission, err = client.RepositoryPermission(ctx, 99, "acme/widgets", "mallory")
	if err != nil || permission != "none" {
		t.Fatalf("non-collaborator permission=%q err=%v, want none/nil", permission, err)
	}
}

func TestHasStarredPagination(t *testing.T) {
	var serverURL string
	client := fakeGitHub(t, map[string]http.HandlerFunc{
		"/repos/Seizmann/niuna/installation": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"id":99}`))
		},
		"/repos/Seizmann/niuna/stargazers": func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
				t.Errorf("stargazers must use the trial repo installation token")
			}
			if r.URL.Query().Get("per_page") != "100" {
				t.Errorf("per_page = %q, want 100", r.URL.Query().Get("per_page"))
			}
			if r.URL.Query().Get("page") == "2" {
				_, _ = w.Write([]byte(`[{"id":1001,"login":"octo"}]`))
				return
			}
			// Page 1: no match, Link header points at page 2.
			w.Header().Set("Link",
				`<`+serverURL+`/repos/Seizmann/niuna/stargazers?per_page=100&page=2>; rel="next", `+
					`<`+serverURL+`/repos/Seizmann/niuna/stargazers?per_page=100&page=2>; rel="last"`)
			_, _ = w.Write([]byte(`[{"id":7,"login":"someone"},{"id":8,"login":"else"}]`))
		},
	})
	serverURL = client.baseURL
	starred, err := client.HasStarred(context.Background(), "Seizmann/niuna", 1001, "octo")
	if err != nil || !starred {
		t.Fatalf("match on page 2: starred=%v err=%v", starred, err)
	}
	starred, err = client.HasStarred(context.Background(), "Seizmann/niuna", 4242, "octo")
	if err != nil || starred {
		t.Fatalf("no match: starred=%v err=%v", starred, err)
	}
}

func TestHasStarredPageCap(t *testing.T) {
	var serverURL string
	client := fakeGitHub(t, map[string]http.HandlerFunc{
		"/repos/Seizmann/niuna/installation": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"id":99}`))
		},
		"/repos/Seizmann/niuna/stargazers": func(w http.ResponseWriter, r *http.Request) {
			page := 1
			_, _ = fmt.Sscanf(r.URL.Query().Get("page"), "%d", &page)
			w.Header().Set("Link", fmt.Sprintf(
				`<%s/repos/Seizmann/niuna/stargazers?per_page=100&page=%d>; rel="next"`,
				serverURL, page+1))
			_, _ = w.Write([]byte(`[{"id":7}]`))
		},
	})
	serverURL = client.baseURL
	_, err := client.HasStarred(context.Background(), "Seizmann/niuna", 1001, "")
	if err == nil || !strings.Contains(err.Error(), "cannot verify star") {
		t.Fatalf("page cap error = %v", err)
	}
}

// TestHasStarredFallsBackToPublicList is the rexioai regression: the
// claimant's installation does not cover Seizmann/niuna, so the
// installation path is rejected (403) and verification must succeed
// through the public starred list instead of erroring.
func TestHasStarredFallsBackToPublicList(t *testing.T) {
	client := fakeGitHub(t, map[string]http.HandlerFunc{
		"/repos/Seizmann/niuna/installation": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"id":99}`))
		},
		"/repos/Seizmann/niuna/stargazers": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(
				`{"message":"Resource not accessible by integration"}`))
		},
		"/users/octo/starred": func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" {
				t.Errorf("public starred list must be unauthenticated")
			}
			_, _ = w.Write([]byte(
				`[{"full_name":"someone/else"},{"full_name":"Seizmann/niuna"}]`))
		},
	})
	starred, err := client.HasStarred(context.Background(),
		"Seizmann/niuna", 1001, "octo")
	if err != nil || !starred {
		t.Fatalf("public fallback: starred=%v err=%v", starred, err)
	}
}

func TestHasStarredPublicNotStarred(t *testing.T) {
	client := fakeGitHub(t, map[string]http.HandlerFunc{
		"/repos/Seizmann/niuna/installation": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		},
		"/users/octo/starred": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`[{"full_name":"someone/else"}]`))
		},
	})
	starred, err := client.HasStarred(context.Background(),
		"Seizmann/niuna", 1001, "octo")
	if err != nil || starred {
		t.Fatalf("not starred: starred=%v err=%v", starred, err)
	}
}

func TestHasStarredRateLimited(t *testing.T) {
	rateLimited := func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(
			`{"message":"API rate limit exceeded for user ID 1."}`))
	}
	client := fakeGitHub(t, map[string]http.HandlerFunc{
		"/repos/Seizmann/niuna/installation": rateLimited,
		"/users/octo/starred":                rateLimited,
	})
	_, err := client.HasStarred(context.Background(),
		"Seizmann/niuna", 1001, "octo")
	if !IsRateLimited(err) {
		t.Fatalf("rate limit error = %v, want IsRateLimited", err)
	}
}

func TestHasStarredNoLoginReturnsOriginalError(t *testing.T) {
	client := fakeGitHub(t, map[string]http.HandlerFunc{
		"/repos/Seizmann/niuna/installation": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(
				`{"message":"Resource not accessible by integration"}`))
		},
	})
	_, err := client.HasStarred(context.Background(),
		"Seizmann/niuna", 1001, "")
	if !IsForbidden(err) {
		t.Fatalf("no-login error = %v, want forbidden", err)
	}
}

// TestHasStarredPaginationMismatchDoesNotFallBack: a Link header
// pointing at another host is an integrity failure; verification
// must surface it, not silently continue on the public path.
func TestHasStarredPaginationMismatchDoesNotFallBack(t *testing.T) {
	publicCalled := false
	client := fakeGitHub(t, map[string]http.HandlerFunc{
		"/repos/Seizmann/niuna/installation": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"id":99}`))
		},
		"/repos/Seizmann/niuna/stargazers": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Link",
				`<https://evil.example/stargazers?page=2>; rel="next"`)
			_, _ = w.Write([]byte(`[{"id":7}]`))
		},
		"/users/octo/starred": func(w http.ResponseWriter, r *http.Request) {
			publicCalled = true
			_, _ = w.Write([]byte(`[{"full_name":"Seizmann/niuna"}]`))
		},
	})
	_, err := client.HasStarred(context.Background(),
		"Seizmann/niuna", 1001, "octo")
	if err == nil || !strings.Contains(err.Error(), "unexpected pagination URL") {
		t.Fatalf("pagination mismatch error = %v", err)
	}
	if publicCalled {
		t.Fatal("public fallback must not run on pagination mismatch")
	}
}
