package billing

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// SubscriptionEvent is the subset of a Polar subscription/order
// payload the sync needs. Customer PII fields are deliberately not
// decoded.
type SubscriptionEvent struct {
	EventID            string
	Type               string
	SubscriptionID     string
	CustomerID         string
	Status             string
	CurrentPeriodStart *time.Time
	CurrentPeriodEnd   *time.Time
	CancelAtPeriodEnd  bool
	// ModifiedAt is the provider-side last-modified time of the
	// subscription, used to reject out-of-order deliveries.
	ModifiedAt           *time.Time
	GitHubInstallationID int64 // from checkout metadata, 0 if absent
	InstallationID       string
}

// ApplyResult describes what an event did, for logs and tests.
type ApplyResult string

const (
	ResultApplied   ApplyResult = "applied"
	ResultDuplicate ApplyResult = "duplicate"
	ResultUnknown   ApplyResult = "unknown_installation"
	ResultIgnored   ApplyResult = "ignored"
)

// Store persists billing events and subscription state.
type Store interface {
	ApplyEvent(ctx context.Context, ev SubscriptionEvent) (ApplyResult, error)
}

// VerifySignature checks a Standard Webhooks signature. secret is
// the whsec_ endpoint secret; both Polar key derivations are tried
// (base64-decoded secret, and UTF-8 bytes of the full string).
// Timestamps more than 5 minutes from now are rejected.
func VerifySignature(secret, id, timestamp, signature string, body []byte, now time.Time) bool {
	if secret == "" || id == "" || timestamp == "" || signature == "" {
		return false
	}
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return false
	}
	if diff := now.Unix() - ts; diff > 300 || diff < -300 {
		return false
	}
	signed := id + "." + timestamp + "." + string(body)
	keys := [][]byte{[]byte(secret)}
	if strings.HasPrefix(secret, "whsec_") {
		if decoded, err := base64.StdEncoding.DecodeString(
			strings.TrimPrefix(secret, "whsec_")); err == nil {
			keys = [][]byte{decoded, []byte(secret)}
		}
	}
	for _, part := range strings.Fields(signature) {
		version, value, ok := strings.Cut(part, ",")
		if !ok || version != "v1" {
			continue
		}
		provided, err := base64.StdEncoding.DecodeString(value)
		if err != nil {
			continue
		}
		for _, key := range keys {
			mac := hmac.New(sha256.New, key)
			mac.Write([]byte(signed))
			if hmac.Equal(mac.Sum(nil), provided) {
				return true
			}
		}
	}
	return false
}

type polarPayload struct {
	Type string `json:"type"`
	Data struct {
		ID                 string            `json:"id"`
		Status             string            `json:"status"`
		CustomerID         string            `json:"customer_id"`
		SubscriptionID     string            `json:"subscription_id"`
		CurrentPeriodStart *time.Time        `json:"current_period_start"`
		CurrentPeriodEnd   *time.Time        `json:"current_period_end"`
		CancelAtPeriodEnd  bool              `json:"cancel_at_period_end"`
		ModifiedAt         *time.Time        `json:"modified_at"`
		Metadata           map[string]string `json:"metadata"`
		Customer           *struct {
			ID         string `json:"id"`
			ExternalID string `json:"external_id"`
		} `json:"customer"`
	} `json:"data"`
}

// handledTypes are the Polar events that change plan state or are
// recorded for the billing ledger. Anything else is acknowledged
// and ignored so Polar does not retry it.
var handledTypes = map[string]bool{
	"subscription.created":    true,
	"subscription.updated":    true,
	"subscription.active":     true,
	"subscription.canceled":   true,
	"subscription.uncanceled": true,
	"subscription.revoked":    true,
	"order.created":           true,
	"order.paid":              true,
	"order.refunded":          true,
}

// NewWebhookHandler returns POST /webhooks/polar. A nil store or
// empty secret answers 503 not_configured (billing not set up yet).
func NewWebhookHandler(secret string, store Store, logger *slog.Logger) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		write := func(status int, result string) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]string{"status": result})
		}
		if secret == "" || store == nil {
			write(http.StatusServiceUnavailable, "not_configured")
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			write(http.StatusBadRequest, "bad_request")
			return
		}
		id := r.Header.Get("webhook-id")
		if !VerifySignature(secret, id, r.Header.Get("webhook-timestamp"),
			r.Header.Get("webhook-signature"), body, time.Now()) {
			logger.Warn("polar webhook signature verification failed")
			write(http.StatusForbidden, "invalid_signature")
			return
		}
		var payload polarPayload
		if err := json.Unmarshal(body, &payload); err != nil || payload.Type == "" {
			write(http.StatusBadRequest, "bad_request")
			return
		}
		if !handledTypes[payload.Type] {
			write(http.StatusAccepted, string(ResultIgnored))
			return
		}
		ev := SubscriptionEvent{
			EventID:            id,
			Type:               payload.Type,
			SubscriptionID:     payload.Data.ID,
			CustomerID:         payload.Data.CustomerID,
			Status:             payload.Data.Status,
			CurrentPeriodStart: payload.Data.CurrentPeriodStart,
			CurrentPeriodEnd:   payload.Data.CurrentPeriodEnd,
			CancelAtPeriodEnd:  payload.Data.CancelAtPeriodEnd,
			ModifiedAt:         payload.Data.ModifiedAt,
			InstallationID:     payload.Data.Metadata["installation_id"],
		}
		if strings.HasPrefix(payload.Type, "order.") {
			// For orders, data.id is the order; the subscription
			// link is separate and may be absent for one-time buys.
			ev.SubscriptionID = payload.Data.SubscriptionID
		}
		if v := payload.Data.Metadata["github_installation_id"]; v != "" {
			ev.GitHubInstallationID, _ = strconv.ParseInt(v, 10, 64)
		}
		if ev.CustomerID == "" && payload.Data.Customer != nil {
			ev.CustomerID = payload.Data.Customer.ID
		}
		if ev.InstallationID == "" && payload.Data.Customer != nil {
			// Checkout set external_customer_id = installation UUID.
			ev.InstallationID = payload.Data.Customer.ExternalID
		}
		result, err := store.ApplyEvent(r.Context(), ev)
		if err != nil {
			logger.Error("polar webhook apply failed",
				"type", ev.Type, "event_id", ev.EventID, "error", err)
			write(http.StatusInternalServerError, "internal")
			return
		}
		logger.Info("polar webhook processed",
			"type", ev.Type, "event_id", ev.EventID, "result", string(result))
		write(http.StatusAccepted, string(result))
	})
}

var errNoInstallation = errors.New("installation not found")
