package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestRunHealthcheckOK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse test server URL: %v", err)
	}
	t.Setenv("PORT", u.Port())
	if code := runHealthcheck(); code != 0 {
		t.Fatalf("expected healthcheck exit 0, got %d", code)
	}
}

func TestRunHealthcheckFailsWhenDown(t *testing.T) {
	// Port 1 is reserved and nothing listens there in the test env.
	t.Setenv("PORT", "1")
	if code := runHealthcheck(); code == 0 {
		t.Fatal("expected healthcheck to fail when server is down")
	}
}
