package dashboard

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// OAuthClient talks to GitHub's user-authorization endpoints. The
// client secret is held here only and sent only to github.com over
// TLS; it is never logged. Base URLs are overridable for tests.
type OAuthClient struct {
	ClientID     string
	ClientSecret string
	// WebBaseURL is https://github.com in production.
	WebBaseURL string
	// APIBaseURL is https://api.github.com in production.
	APIBaseURL string
	HTTPClient *http.Client
}

// NewOAuthClient builds the production client.
func NewOAuthClient(clientID, clientSecret string) *OAuthClient {
	return &OAuthClient{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		WebBaseURL:   "https://github.com",
		APIBaseURL:   "https://api.github.com",
		HTTPClient:   &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *OAuthClient) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 15 * time.Second}
}

// ExchangeCode swaps the authorization code for a user access
// token. GitHub reports OAuth errors in a 200 JSON body, so the
// error field is checked explicitly. The returned token is
// short-lived in the handler and never stored.
func (c *OAuthClient) ExchangeCode(ctx context.Context, code, redirectURI string) (string, error) {
	payload, err := json.Marshal(map[string]string{
		"client_id":     c.ClientID,
		"client_secret": c.ClientSecret,
		"code":          code,
		"redirect_uri":  redirectURI,
	})
	if err != nil {
		return "", fmt.Errorf("encode token exchange: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimSuffix(c.WebBaseURL, "/")+"/login/oauth/access_token",
		bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("build token exchange request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "rexio-niuna")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("github token exchange: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("read token exchange response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("github token exchange: status %d", resp.StatusCode)
	}
	var parsed struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("decode token exchange response: %w", err)
	}
	if parsed.Error != "" || parsed.AccessToken == "" {
		// The error code (e.g. bad_verification_code) is safe to
		// surface in logs; the code and secret never are.
		return "", fmt.Errorf("github token exchange rejected: %s", parsed.Error)
	}
	return parsed.AccessToken, nil
}

// FetchUser reads GET /user with the user token.
func (c *OAuthClient) FetchUser(ctx context.Context, token string) (GitHubUser, error) {
	var parsed struct {
		ID        int64   `json:"id"`
		Login     string  `json:"login"`
		Name      *string `json:"name"`
		AvatarURL *string `json:"avatar_url"`
		Email     *string `json:"email"`
	}
	if err := c.getJSON(ctx, token, "/user", &parsed); err != nil {
		return GitHubUser{}, err
	}
	if parsed.ID <= 0 || parsed.Login == "" {
		return GitHubUser{}, fmt.Errorf("github user response missing id or login")
	}
	return GitHubUser{
		ID:        parsed.ID,
		Login:     parsed.Login,
		Name:      parsed.Name,
		AvatarURL: parsed.AvatarURL,
		Email:     parsed.Email,
	}, nil
}

// FetchUserInstallations reads GET /user/installations (all pages).
// These are the installations this GitHub App has on accounts the
// user can access; they become the dashboard ownership mapping.
func (c *OAuthClient) FetchUserInstallations(ctx context.Context, token string) ([]GitHubInstallation, error) {
	var installs []GitHubInstallation
	for page := 1; page <= 20; page++ {
		var parsed struct {
			TotalCount    int `json:"total_count"`
			Installations []struct {
				ID      int64 `json:"id"`
				Account struct {
					ID    int64  `json:"id"`
					Login string `json:"login"`
					Type  string `json:"type"`
				} `json:"account"`
			} `json:"installations"`
		}
		path := fmt.Sprintf("/user/installations?per_page=100&page=%d", page)
		if err := c.getJSON(ctx, token, path, &parsed); err != nil {
			return nil, err
		}
		for _, entry := range parsed.Installations {
			if entry.ID <= 0 || entry.Account.Login == "" {
				continue
			}
			accountType := "user"
			if entry.Account.Type == "Organization" {
				accountType = "organization"
			}
			installs = append(installs, GitHubInstallation{
				ID:           entry.ID,
				AccountID:    entry.Account.ID,
				AccountLogin: entry.Account.Login,
				AccountType:  accountType,
			})
		}
		if len(parsed.Installations) < 100 || len(installs) >= parsed.TotalCount {
			break
		}
	}
	return installs, nil
}

func (c *OAuthClient) getJSON(ctx context.Context, token, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		strings.TrimSuffix(c.APIBaseURL, "/")+path, nil)
	if err != nil {
		return fmt.Errorf("build github api request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "rexio-niuna")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("github api %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return fmt.Errorf("github api %s: status %d", path, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out); err != nil {
		return fmt.Errorf("decode github api %s: %w", path, err)
	}
	return nil
}
