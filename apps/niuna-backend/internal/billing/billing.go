// Package billing is the Polar integration (roadmap step 7b):
// checkout-session and customer-portal creation through the Polar
// API, and the signed webhook receiver that keeps
// installations.plan in sync with subscription state.
//
// Security model:
//   - The Polar access token and webhook secret live only in server
//     env (entered by the owner); they are never logged or returned.
//   - Webhooks are verified with the Standard Webhooks scheme
//     (HMAC-SHA256 over "{webhook-id}.{webhook-timestamp}.{body}")
//     before any parsing or database write. Both key derivations
//     Polar documents are tried: the whsec_ secret base64-decoded
//     (secrets generated on/after 2026-09-08) and the UTF-8 bytes
//     of the full whsec_ string (older secrets), matching the
//     official SDK behaviour.
//   - Events are idempotent on the webhook-id (billing_events
//     table). Payload bodies are never logged (they carry customer
//     PII); only event type, event id, and installation id are.
//   - Plan changes only ever follow a Polar subscription event that
//     maps to the installation through checkout metadata. An
//     installation whose plan was set manually (owner/beta) has no
//     Polar subscription row, so no cancel/revoke event can
//     downgrade it.
package billing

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

// DefaultAPIBaseURL is the Polar production API origin.
const DefaultAPIBaseURL = "https://api.polar.sh"

// Client calls the Polar API with an organization access token.
type Client struct {
	AccessToken string
	ProductID   string // RexiO Niuna Pro product UUID
	BaseURL     string // overridable in tests
	HTTPClient  *http.Client
}

// Configured reports whether checkout/portal creation can run.
func (c *Client) Configured() bool {
	return c != nil && c.AccessToken != "" && c.ProductID != ""
}

func (c *Client) baseURL() string {
	if c.BaseURL != "" {
		return strings.TrimSuffix(c.BaseURL, "/")
	}
	return DefaultAPIBaseURL
}

func (c *Client) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 15 * time.Second}
}

// CheckoutRequest identifies the installation buying Pro. Metadata
// is copied by Polar onto the resulting order and subscription,
// which is how webhook events map back to the installation.
type CheckoutRequest struct {
	InstallationID       string // our installations.id (UUID)
	GitHubInstallationID int64
	UserID               string
	CustomerEmail        string // optional prefill
	SuccessURL           string
	ReturnURL            string
}

// CreateCheckout creates a Polar checkout session for the Pro
// product and returns the hosted checkout URL.
func (c *Client) CreateCheckout(ctx context.Context, req CheckoutRequest) (string, error) {
	body := map[string]any{
		"products":    []string{c.ProductID},
		"success_url": req.SuccessURL,
		"return_url":  req.ReturnURL,
		// One Polar customer per installation: the external ID is
		// our installation UUID, so the customer portal can be
		// opened for exactly this installation later.
		"external_customer_id": req.InstallationID,
		"metadata": map[string]string{
			"installation_id":        req.InstallationID,
			"github_installation_id": fmt.Sprint(req.GitHubInstallationID),
			"user_id":                req.UserID,
		},
	}
	if req.CustomerEmail != "" {
		body["customer_email"] = req.CustomerEmail
	}
	var out struct {
		URL string `json:"url"`
	}
	if err := c.post(ctx, "/v1/checkouts/", body, &out); err != nil {
		return "", err
	}
	if out.URL == "" {
		return "", fmt.Errorf("polar checkout response missing url")
	}
	return out.URL, nil
}

// CreatePortalSession opens a Polar customer-portal session for the
// installation's customer and returns the portal URL (manage
// subscription, payment method, invoices, cancellation).
func (c *Client) CreatePortalSession(ctx context.Context, installationID string) (string, error) {
	body := map[string]any{"external_customer_id": installationID}
	var out struct {
		CustomerPortalURL string `json:"customer_portal_url"`
	}
	if err := c.post(ctx, "/v1/customer-sessions/", body, &out); err != nil {
		return "", err
	}
	if out.CustomerPortalURL == "" {
		return "", fmt.Errorf("polar customer session response missing customer_portal_url")
	}
	return out.CustomerPortalURL, nil
}

func (c *Client) post(ctx context.Context, path string, body any, out any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL()+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.AccessToken)
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient().Do(httpReq)
	if err != nil {
		return fmt.Errorf("polar api request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("polar api response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Status only: Polar error bodies can echo request data.
		return fmt.Errorf("polar api %s returned %d", path, resp.StatusCode)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("polar api response decode: %w", err)
	}
	return nil
}
