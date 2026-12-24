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
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testPrivateKeyPEM(t *testing.T) (*rsa.PrivateKey, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	pemText := string(pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(key),
	}))
	return key, pemText
}

func TestAppJWTClaimsAndSignature(t *testing.T) {
	key, pemText := testPrivateKeyPEM(t)
	fixed := time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)
	client, err := NewClient(12345, pemText, ClientOptions{
		Now: func() time.Time { return fixed },
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	token, err := client.AppJWT()
	if err != nil {
		t.Fatalf("app jwt: %v", err)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("jwt parts = %d, want 3", len(parts))
	}
	headerJSON, _ := base64.RawURLEncoding.DecodeString(parts[0])
	var header map[string]any
	if err := json.Unmarshal(headerJSON, &header); err != nil || header["alg"] != "RS256" {
		t.Fatalf("header = %s err=%v", headerJSON, err)
	}
	claimsJSON, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var claims struct {
		Iss string `json:"iss"`
		Iat int64  `json:"iat"`
		Exp int64  `json:"exp"`
	}
	if err := json.Unmarshal(claimsJSON, &claims); err != nil {
		t.Fatalf("claims: %v", err)
	}
	if claims.Iss != "12345" ||
		claims.Iat != fixed.Add(-60*time.Second).Unix() ||
		claims.Exp != fixed.Add(9*time.Minute).Unix() {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	signature, _ := base64.RawURLEncoding.DecodeString(parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], signature); err != nil {
		t.Fatalf("signature does not verify: %v", err)
	}
}

func TestParsePrivateKeyEscapedNewlinesAndPKCS8(t *testing.T) {
	key, pemText := testPrivateKeyPEM(t)
	escaped := strings.ReplaceAll(strings.TrimSpace(pemText), "\n", `\n`)
	parsed, err := ParsePrivateKey(escaped)
	if err != nil || parsed.N.Cmp(key.N) != 0 {
		t.Fatalf("escaped PEM parse: err=%v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal pkcs8: %v", err)
	}
	pkcs8 := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	if _, err := ParsePrivateKey(pkcs8); err != nil {
		t.Fatalf("pkcs8 parse: %v", err)
	}
	if _, err := ParsePrivateKey("not a key"); err == nil {
		t.Fatal("expected error for invalid PEM")
	}
}

func TestInstallationTokenExchangeAndCache(t *testing.T) {
	_, pemText := testPrivateKeyPEM(t)
	var calls atomic.Int32
	fixed := time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/app/installations/777/access_tokens" || r.Method != http.MethodPost {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			t.Errorf("missing bearer JWT")
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"token":"ghs_test_token","expires_at":%q}`,
			fixed.Add(time.Hour).Format(time.RFC3339))
	}))
	defer server.Close()

	client, err := NewClient(999, pemText, ClientOptions{
		BaseURL: server.URL,
		Now:     func() time.Time { return fixed },
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	for i := 0; i < 2; i++ {
		token, err := client.InstallationToken(context.Background(), 777)
		if err != nil || token != "ghs_test_token" {
			t.Fatalf("token call %d: token=%q err=%v", i, token, err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("expected cached token (1 HTTP call), got %d", calls.Load())
	}
}

func TestInstallationTokenErrorDoesNotLeak(t *testing.T) {
	_, pemText := testPrivateKeyPEM(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = fmt.Fprint(w, `{"message":"Bad credentials"}`)
	}))
	defer server.Close()
	client, err := NewClient(999, pemText, ClientOptions{BaseURL: server.URL})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	_, err = client.InstallationToken(context.Background(), 1)
	if err == nil || !strings.Contains(err.Error(), "401") ||
		!strings.Contains(err.Error(), "Bad credentials") {
		t.Fatalf("unexpected error: %v", err)
	}
}
