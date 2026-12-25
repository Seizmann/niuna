package dashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOAuthClientExchangeUserAndInstallations(t *testing.T) {
	var exchangeBody map[string]string
	mux := http.NewServeMux()
	mux.HandleFunc("/login/oauth/access_token", func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&exchangeBody); err != nil {
			t.Errorf("decode exchange body: %v", err)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{
			"access_token": "user-token", "token_type": "bearer",
		})
	})
	mux.HandleFunc("/user", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer user-token" {
			t.Errorf("missing bearer token: %q", r.Header.Get("Authorization"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": 1001, "login": "octo", "name": "Octo Cat",
			"avatar_url": "https://example.com/a.png", "email": nil,
		})
	})
	mux.HandleFunc("/user/installations", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"total_count": 2,
			"installations": []map[string]any{
				{"id": 2001, "account": map[string]any{
					"id": 1001, "login": "octo", "type": "User"}},
				{"id": 2002, "account": map[string]any{
					"id": 3000, "login": "acme", "type": "Organization"}},
			},
		})
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := &OAuthClient{
		ClientID: "client-123", ClientSecret: "secret-value",
		WebBaseURL: server.URL, APIBaseURL: server.URL,
	}
	token, err := client.ExchangeCode(context.Background(), "the-code",
		"https://niuna-api.rexio.pro/api/v1/auth/github/callback")
	if err != nil || token != "user-token" {
		t.Fatalf("exchange: token=%q err=%v", token, err)
	}
	if exchangeBody["client_id"] != "client-123" ||
		exchangeBody["code"] != "the-code" ||
		!strings.HasSuffix(exchangeBody["redirect_uri"], "/callback") {
		t.Fatalf("exchange body wrong: %v", exchangeBody)
	}

	user, err := client.FetchUser(context.Background(), token)
	if err != nil || user.ID != 1001 || user.Login != "octo" ||
		user.Name == nil || *user.Name != "Octo Cat" || user.Email != nil {
		t.Fatalf("fetch user: %+v err=%v", user, err)
	}

	installs, err := client.FetchUserInstallations(context.Background(), token)
	if err != nil || len(installs) != 2 ||
		installs[0].AccountType != "user" ||
		installs[1].AccountType != "organization" ||
		installs[1].AccountLogin != "acme" {
		t.Fatalf("fetch installations: %+v err=%v", installs, err)
	}
}

func TestOAuthClientExchangeErrorBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) {
			// GitHub reports OAuth failures as 200 + error field.
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error":             "bad_verification_code",
				"error_description": "The code passed is incorrect or expired.",
			})
		}))
	defer server.Close()
	client := &OAuthClient{
		ClientID: "client-123", ClientSecret: "secret-value",
		WebBaseURL: server.URL, APIBaseURL: server.URL,
	}
	_, err := client.ExchangeCode(context.Background(), "bad", "https://x/cb")
	if err == nil || !strings.Contains(err.Error(), "bad_verification_code") {
		t.Fatalf("expected rejection error, got %v", err)
	}
	if strings.Contains(err.Error(), "secret-value") {
		t.Fatal("client secret leaked into error")
	}
}

func TestOAuthClientInstallationsPagination(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/user/installations", func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		count := 100
		start := 0
		if page == "2" {
			count = 3
			start = 100
		}
		installations := make([]map[string]any, count)
		for i := range installations {
			installations[i] = map[string]any{
				"id": start + i + 1,
				"account": map[string]any{
					"id": 1001, "login": fmt.Sprintf("acct-%d", start+i),
					"type": "User",
				},
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"total_count": 103, "installations": installations,
		})
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	client := &OAuthClient{WebBaseURL: server.URL, APIBaseURL: server.URL}
	installs, err := client.FetchUserInstallations(context.Background(), "token")
	if err != nil || len(installs) != 103 {
		t.Fatalf("expected 103 installations, got %d err=%v", len(installs), err)
	}
}
