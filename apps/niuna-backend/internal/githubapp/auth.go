// Package githubapp contains the GitHub App integration foundation:
// app JWT + installation-token auth, webhook signature verification and
// routing, and installation tracking in Postgres.
//
// Roadmap step 4 scope: receive and track, do not review yet. The review
// engine (step 5) and commands (step 6) consume the jobs enqueued here.
//
// METADATA ONLY: webhook payloads are parsed for IDs and routing fields
// in memory; PR titles/bodies, diffs, and comment text are never stored
// in the database or job payloads.
package githubapp

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultAPIBaseURL is the public GitHub API. GitHub Enterprise Server is
// a v1 non-goal (REQUIREMENT.md section 1).
const DefaultAPIBaseURL = "https://api.github.com"

// ParsePrivateKey parses an RSA private key PEM (PKCS#1 or PKCS#8), as
// downloaded from the GitHub App settings. Escaped newlines ("\n" literal
// sequences, common in single-line env values) are normalized first.
// The key material is never included in errors.
func ParsePrivateKey(pemText string) (*rsa.PrivateKey, error) {
	normalized := strings.ReplaceAll(strings.TrimSpace(pemText), `\n`, "\n")
	block, _ := pem.Decode([]byte(normalized))
	if block == nil {
		return nil, fmt.Errorf("github app private key is not valid PEM")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("github app private key is not a valid RSA key")
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("github app private key is not an RSA key")
	}
	return key, nil
}

// Client is the GitHub App API auth client skeleton: it mints app JWTs
// and exchanges them for installation access tokens, cached in memory.
// Product API calls (posting reviews, check runs) arrive in step 5.
type Client struct {
	appID      int64
	privateKey *rsa.PrivateKey
	baseURL    string
	httpClient *http.Client
	now        func() time.Time
	userAgent  string

	mu     sync.Mutex
	tokens map[int64]cachedToken
}

type cachedToken struct {
	token     string
	expiresAt time.Time
}

// ClientOptions configures a Client. Zero values get production defaults;
// tests inject BaseURL (httptest server), HTTPClient, and Now.
type ClientOptions struct {
	BaseURL    string
	HTTPClient *http.Client
	Now        func() time.Time
	UserAgent  string
}

// NewClient builds a Client from the app ID and PEM private key.
func NewClient(appID int64, privateKeyPEM string, opts ClientOptions) (*Client, error) {
	if appID <= 0 {
		return nil, fmt.Errorf("github app id must be positive")
	}
	key, err := ParsePrivateKey(privateKeyPEM)
	if err != nil {
		return nil, err
	}
	baseURL := strings.TrimRight(opts.BaseURL, "/")
	if baseURL == "" {
		baseURL = DefaultAPIBaseURL
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	userAgent := opts.UserAgent
	if userAgent == "" {
		userAgent = "RexiO-Niuna"
	}
	return &Client{
		appID:      appID,
		privateKey: key,
		baseURL:    baseURL,
		httpClient: httpClient,
		now:        now,
		userAgent:  userAgent,
		tokens:     make(map[int64]cachedToken),
	}, nil
}

// AppJWT mints a short-lived RS256 JWT identifying the GitHub App, per
// GitHub's documented claims: iss = app ID, iat backdated 60s for clock
// skew, exp within GitHub's 10-minute maximum.
func (c *Client) AppJWT() (string, error) {
	now := c.now()
	header := map[string]any{"alg": "RS256", "typ": "JWT"}
	claims := map[string]any{
		"iss": strconv.FormatInt(c.appID, 10),
		"iat": now.Add(-60 * time.Second).Unix(),
		"exp": now.Add(9 * time.Minute).Unix(),
	}
	headerJSON, err := json.Marshal(header)
	if err != nil {
		return "", fmt.Errorf("marshal jwt header: %w", err)
	}
	claimsJSON, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("marshal jwt claims: %w", err)
	}
	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." +
		base64.RawURLEncoding.EncodeToString(claimsJSON)
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, c.privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign app jwt: %w", err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

// InstallationToken returns an access token for the installation,
// exchanging a fresh app JWT when the cached token is missing or within
// one minute of expiry. Tokens live only in memory and are never logged.
func (c *Client) InstallationToken(ctx context.Context, installationID int64) (string, error) {
	if installationID <= 0 {
		return "", fmt.Errorf("installation id must be positive")
	}
	c.mu.Lock()
	if cached, ok := c.tokens[installationID]; ok &&
		c.now().Before(cached.expiresAt.Add(-time.Minute)) {
		c.mu.Unlock()
		return cached.token, nil
	}
	c.mu.Unlock()

	jwt, err := c.AppJWT()
	if err != nil {
		return "", err
	}
	url := fmt.Sprintf("%s/app/installations/%d/access_tokens", c.baseURL, installationID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, nil)
	if err != nil {
		return "", fmt.Errorf("build token request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+jwt)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", c.userAgent)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("request installation token: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("read token response: %w", err)
	}
	if resp.StatusCode != http.StatusCreated {
		// Status only: response bodies and tokens never reach logs/errors
		// beyond GitHub's short message field, truncated.
		return "", fmt.Errorf("request installation token: github returned %s: %s",
			resp.Status, githubErrorMessage(body))
	}
	var parsed struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || parsed.Token == "" {
		return "", fmt.Errorf("parse installation token response")
	}
	c.mu.Lock()
	c.tokens[installationID] = cachedToken{token: parsed.Token, expiresAt: parsed.ExpiresAt}
	c.mu.Unlock()
	return parsed.Token, nil
}

// githubErrorMessage extracts GitHub's "message" field, truncated, for
// error context. It never returns raw bodies.
func githubErrorMessage(body []byte) string {
	var parsed struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || parsed.Message == "" {
		return "no message"
	}
	msg := parsed.Message
	if len(msg) > 200 {
		msg = msg[:200]
	}
	return msg
}
