package billing

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func sign(key []byte, id string, ts int64, body string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(fmt.Sprintf("%s.%d.%s", id, ts, body)))
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func TestVerifySignature(t *testing.T) {
	raw := []byte("0123456789abcdef0123456789abcdef")
	secret := "whsec_" + base64.StdEncoding.EncodeToString(raw)
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	body := []byte(`{"type":"subscription.active"}`)

	// Standard Webhooks key: base64-decoded secret.
	sig := sign(raw, "evt_1", now.Unix(), string(body))
	if !VerifySignature(secret, "evt_1", fmt.Sprint(now.Unix()), sig, body, now) {
		t.Fatal("standard key signature rejected")
	}
	// Legacy Polar key: UTF-8 bytes of the full whsec_ string.
	sig = sign([]byte(secret), "evt_1", now.Unix(), string(body))
	if !VerifySignature(secret, "evt_1", fmt.Sprint(now.Unix()), sig, body, now) {
		t.Fatal("legacy key signature rejected")
	}
	// Tampered body, wrong secret, stale timestamp, missing parts.
	good := sign(raw, "evt_1", now.Unix(), string(body))
	if VerifySignature(secret, "evt_1", fmt.Sprint(now.Unix()), good, []byte("{}"), now) {
		t.Fatal("tampered body accepted")
	}
	if VerifySignature("whsec_"+base64.StdEncoding.EncodeToString([]byte("other-key-other-key-other-key-12")),
		"evt_1", fmt.Sprint(now.Unix()), good, body, now) {
		t.Fatal("wrong secret accepted")
	}
	stale := sign(raw, "evt_1", now.Unix()-3600, string(body))
	if VerifySignature(secret, "evt_1", fmt.Sprint(now.Unix()-3600), stale, body, now) {
		t.Fatal("stale timestamp accepted")
	}
	if VerifySignature("", "evt_1", fmt.Sprint(now.Unix()), good, body, now) {
		t.Fatal("empty secret accepted")
	}
}

type fakeStore struct {
	events []SubscriptionEvent
	result ApplyResult
}

func (f *fakeStore) ApplyEvent(_ context.Context, ev SubscriptionEvent) (ApplyResult, error) {
	f.events = append(f.events, ev)
	return f.result, nil
}

func TestWebhookHandler(t *testing.T) {
	raw := []byte("0123456789abcdef0123456789abcdef")
	secret := "whsec_" + base64.StdEncoding.EncodeToString(raw)
	store := &fakeStore{result: ResultApplied}
	handler := NewWebhookHandler(secret, store, nil)

	body := `{"type":"subscription.active","data":{"id":"sub_1","status":"active","customer_id":"cus_1","current_period_start":"2026-12-25T00:00:00Z","metadata":{"github_installation_id":"197036398","installation_id":"11111111-1111-1111-1111-111111111111"}}}`
	now := time.Now().Unix()
	req := httptest.NewRequest(http.MethodPost, "/webhooks/polar", strings.NewReader(body))
	req.Header.Set("webhook-id", "evt_9")
	req.Header.Set("webhook-timestamp", fmt.Sprint(now))
	req.Header.Set("webhook-signature", sign(raw, "evt_9", now, body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	if len(store.events) != 1 || store.events[0].GitHubInstallationID != 197036398 ||
		store.events[0].SubscriptionID != "sub_1" {
		t.Fatalf("event not mapped: %+v", store.events)
	}

	// Bad signature: 403, nothing applied.
	req = httptest.NewRequest(http.MethodPost, "/webhooks/polar", strings.NewReader(body))
	req.Header.Set("webhook-id", "evt_10")
	req.Header.Set("webhook-timestamp", fmt.Sprint(now))
	req.Header.Set("webhook-signature", "v1,invalid")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || len(store.events) != 1 {
		t.Fatalf("bad signature: status %d events %d", rec.Code, len(store.events))
	}

	// Unconfigured: 503.
	rec = httptest.NewRecorder()
	NewWebhookHandler("", nil, nil).ServeHTTP(rec,
		httptest.NewRequest(http.MethodPost, "/webhooks/polar", strings.NewReader(body)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured status = %d", rec.Code)
	}
}

func TestEffectFor(t *testing.T) {
	cases := []struct {
		ev     SubscriptionEvent
		effect planEffect
	}{
		{SubscriptionEvent{Type: "subscription.active", Status: "active"}, effectPaid},
		{SubscriptionEvent{Type: "subscription.updated", Status: "past_due"}, effectPaid},
		{SubscriptionEvent{Type: "subscription.canceled", Status: "canceled", CancelAtPeriodEnd: true}, effectNone},
		{SubscriptionEvent{Type: "subscription.revoked", Status: "canceled"}, effectFree},
		{SubscriptionEvent{Type: "order.paid", Status: "paid"}, effectNone},
	}
	for _, c := range cases {
		if got, _ := effectFor(c.ev); got != c.effect {
			t.Errorf("%s/%s effect = %v, want %v", c.ev.Type, c.ev.Status, got, c.effect)
		}
	}
}

func TestClientCheckoutAndPortal(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		if strings.Contains(r.URL.Path, "checkouts") {
			_, _ = w.Write([]byte(`{"id":"chk_1","url":"https://polar.sh/checkout/chk_1"}`))
		} else {
			_, _ = w.Write([]byte(`{"customer_portal_url":"https://polar.sh/portal"}`))
		}
	}))
	defer srv.Close()
	client := &Client{AccessToken: "polar_oat_test", ProductID: "prod_1", BaseURL: srv.URL}

	url, err := client.CreateCheckout(context.Background(), CheckoutRequest{
		InstallationID: "inst-uuid", GitHubInstallationID: 42, UserID: "user-1",
		SuccessURL: "https://niuna.rexio.pro/dashboard/billing?checkout=success",
		ReturnURL:  "https://niuna.rexio.pro/dashboard/billing",
	})
	if err != nil || url != "https://polar.sh/checkout/chk_1" {
		t.Fatalf("checkout url=%q err=%v", url, err)
	}
	if gotPath != "/v1/checkouts/" || gotAuth != "Bearer polar_oat_test" {
		t.Fatalf("path=%q auth=%q", gotPath, gotAuth)
	}
	meta, _ := gotBody["metadata"].(map[string]any)
	if meta["github_installation_id"] != "42" || gotBody["external_customer_id"] != "inst-uuid" {
		t.Fatalf("metadata/external id wrong: %v", gotBody)
	}

	url, err = client.CreatePortalSession(context.Background(), "inst-uuid")
	if err != nil || url != "https://polar.sh/portal" || gotPath != "/v1/customer-sessions/" {
		t.Fatalf("portal url=%q path=%q err=%v", url, gotPath, err)
	}
	if (&Client{}).Configured() {
		t.Fatal("empty client reports configured")
	}
}
