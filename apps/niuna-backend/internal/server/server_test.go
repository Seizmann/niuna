package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

func testHandler(db Pinger) http.Handler {
	return New(Options{
		Env:    "test",
		DB:     db,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
}

func get(t *testing.T, h http.Handler, method, path string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var body map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("%s %s: decode body: %v", method, path, err)
	}
	return rec, body
}

func TestHealthz(t *testing.T) {
	rec, body := get(t, testHandler(nil), http.MethodGet, "/healthz")
	if rec.Code != http.StatusOK || body["status"] != "ok" || body["service"] != "niuna-backend" {
		t.Fatalf("unexpected healthz: %d %v", rec.Code, body)
	}
	if rec.Header().Get("X-Request-ID") == "" {
		t.Fatal("missing X-Request-ID header")
	}
}

func TestReadyzWithoutDatabase(t *testing.T) {
	rec, body := get(t, testHandler(nil), http.MethodGet, "/readyz")
	if rec.Code != http.StatusServiceUnavailable || body["database"] != "not_configured" {
		t.Fatalf("unexpected readyz: %d %v", rec.Code, body)
	}
}

func TestReadyzWithHealthyDatabase(t *testing.T) {
	rec, body := get(t, testHandler(fakePinger{}), http.MethodGet, "/readyz")
	if rec.Code != http.StatusOK || body["status"] != "ready" || body["database"] != "ok" {
		t.Fatalf("unexpected readyz: %d %v", rec.Code, body)
	}
}

func TestReadyzWithUnreachableDatabase(t *testing.T) {
	rec, body := get(t, testHandler(fakePinger{err: errors.New("boom")}),
		http.MethodGet, "/readyz")
	if rec.Code != http.StatusServiceUnavailable || body["database"] != "unreachable" {
		t.Fatalf("unexpected readyz: %d %v", rec.Code, body)
	}
}

func TestMeta(t *testing.T) {
	rec, body := get(t, testHandler(nil), http.MethodGet, "/api/v1/meta")
	if rec.Code != http.StatusOK || body["name"] != "RexiO Niuna" ||
		body["environment"] != "test" || body["version"] == nil {
		t.Fatalf("unexpected meta: %d %v", rec.Code, body)
	}
}

func TestUnknownRouteJSON404(t *testing.T) {
	rec, body := get(t, testHandler(nil), http.MethodGet, "/nope")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
	errObj, ok := body["error"].(map[string]any)
	if !ok || errObj["code"] != "not_found" || body["request_id"] == "" {
		t.Fatalf("unexpected error body: %v", body)
	}
}

func TestWrongMethodJSON405(t *testing.T) {
	rec, body := get(t, testHandler(nil), http.MethodPost, "/healthz")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d (%v)", rec.Code, body)
	}
}

func TestRequestIDEchoed(t *testing.T) {
	h := testHandler(nil)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("X-Request-ID", "test-request-123")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get("X-Request-ID"); got != "test-request-123" {
		t.Fatalf("expected echoed request id, got %q", got)
	}
}
