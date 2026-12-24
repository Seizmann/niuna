package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func testClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewClient(server.URL+"/v1", "test-key", Options{})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	client.RetryDelay = 0
	return client
}

func completionJSON(content string) string {
	body, _ := json.Marshal(map[string]any{
		"choices": []map[string]any{
			{"message": map[string]any{"role": "assistant", "content": content}},
		},
	})
	return string(body)
}

func TestCompleteSuccess(t *testing.T) {
	var gotAuth, gotModel string
	var gotJSONMode bool
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		var req struct {
			Model          string `json:"model"`
			ResponseFormat *struct {
				Type string `json:"type"`
			} `json:"response_format"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		gotModel = req.Model
		gotJSONMode = req.ResponseFormat != nil && req.ResponseFormat.Type == "json_object"
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(completionJSON(`{"summary":"ok","findings":[]}`)))
	})
	text, err := client.Complete(context.Background(), "free-model",
		[]Message{{Role: "user", Content: "hi"}}, Params{Temperature: 0.2})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if !strings.Contains(text, `"summary":"ok"`) {
		t.Fatalf("unexpected text %q", text)
	}
	if gotAuth != "Bearer test-key" || gotModel != "free-model" || !gotJSONMode {
		t.Fatalf("auth=%q model=%q jsonMode=%v", gotAuth, gotModel, gotJSONMode)
	}
}

func TestCompleteRetriesTransient(t *testing.T) {
	var calls atomic.Int32
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":{"message":"upstream down"}}`))
			return
		}
		_, _ = w.Write([]byte(completionJSON("done")))
	})
	text, err := client.Complete(context.Background(), "m", []Message{{Role: "user", Content: "x"}}, Params{})
	if err != nil || text != "done" || calls.Load() != 3 {
		t.Fatalf("text=%q err=%v calls=%d", text, err, calls.Load())
	}
}

func TestCompletePermanentErrorNoRetry(t *testing.T) {
	var calls atomic.Int32
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"bad key"}}`))
	})
	_, err := client.Complete(context.Background(), "m", []Message{{Role: "user", Content: "x"}}, Params{})
	if err == nil || !IsPermanent(err) || calls.Load() != 1 {
		t.Fatalf("err=%v calls=%d", err, calls.Load())
	}
	if strings.Contains(err.Error(), "test-key") {
		t.Fatalf("error leaked api key: %v", err)
	}
}

func TestCompleteFallsBackWithoutJSONMode(t *testing.T) {
	var calls atomic.Int32
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		if _, hasFormat := req["response_format"]; hasFormat {
			calls.Add(1)
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"response_format json_object not supported"}}`))
			return
		}
		calls.Add(1)
		_, _ = w.Write([]byte(completionJSON("plain")))
	})
	text, err := client.Complete(context.Background(), "m", []Message{{Role: "user", Content: "x"}}, Params{})
	if err != nil || text != "plain" || calls.Load() != 2 {
		t.Fatalf("text=%q err=%v calls=%d", text, err, calls.Load())
	}
}

func TestCompleteEmptyCompletion(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[]}`))
	})
	if _, err := client.Complete(context.Background(), "m",
		[]Message{{Role: "user", Content: "x"}}, Params{}); err == nil {
		t.Fatal("expected empty completion error")
	}
}
