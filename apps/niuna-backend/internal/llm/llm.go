// Package llm is a minimal OpenAI-compatible chat-completions client for
// the owner's custom LLM provider (decided 2026-12-24). Base URL, API
// key, and model names come from the llm_models database table
// (admin-panel managed); nothing provider-specific is hard-coded.
//
// The API key, prompts, and completions are never logged. Diffs are sent
// to the provider for processing and are not stored by Niuna
// (REQUIREMENT.md sections 5 and 7).
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Message is one chat message.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Client calls an OpenAI-compatible /chat/completions endpoint.
type Client struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
	// RetryDelay is the base backoff between transient-error retries.
	// Tests set it to zero.
	RetryDelay time.Duration
}

// Options configures a Client.
type Options struct {
	HTTPClient *http.Client
}

// NewClient builds a Client. baseURL is the provider API base
// (e.g. https://provider.example/v1); the completions endpoint is
// baseURL + "/chat/completions".
func NewClient(baseURL, apiKey string, opts Options) (*Client, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, fmt.Errorf("llm base url is required")
	}
	if strings.TrimSpace(apiKey) == "" {
		return nil, fmt.Errorf("llm api key is required")
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		// Reviews send large diffs; allow generous but bounded time.
		httpClient = &http.Client{Timeout: 180 * time.Second}
	}
	return &Client{
		baseURL: baseURL, apiKey: apiKey, httpClient: httpClient,
		RetryDelay: 2 * time.Second,
	}, nil
}

// Error is a non-2xx provider response (status + short message only).
type Error struct {
	StatusCode int
	Message    string
}

func (e *Error) Error() string {
	return fmt.Sprintf("llm provider returned %d: %s", e.StatusCode, e.Message)
}

// IsPermanent reports whether retrying cannot help (auth, bad request,
// unknown model). The job queue still applies its own retry policy; this
// only bounds the client's in-call retries.
func IsPermanent(err error) bool {
	var llmErr *Error
	if !errors.As(err, &llmErr) {
		return false
	}
	switch llmErr.StatusCode {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
		http.StatusNotFound, http.StatusUnprocessableEntity:
		return true
	}
	return false
}

const maxResponseBytes = 4 << 20

// Params carries per-model generation settings from llm_models.
type Params struct {
	Temperature     float64
	MaxOutputTokens int
}

// Complete sends one chat completion and returns the assistant text.
// Transient failures (network, 429, 5xx) retry up to 3 attempts with
// backoff; permanent errors return immediately. Structured JSON output
// is requested via response_format; providers that reject it get one
// retry without it (the prompt also demands strict JSON, and callers
// parse defensively).
func (c *Client) Complete(ctx context.Context, model string, messages []Message, params Params) (string, error) {
	if strings.TrimSpace(model) == "" {
		return "", fmt.Errorf("llm model is required")
	}
	jsonMode := true
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 && c.RetryDelay > 0 {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(c.RetryDelay * time.Duration(attempt)):
			}
		}
		text, err := c.completeOnce(ctx, model, messages, params, jsonMode)
		if err == nil {
			return text, nil
		}
		lastErr = err
		if jsonMode && isJSONModeRejection(err) {
			// Custom providers vary: drop response_format and retry.
			jsonMode = false
			continue
		}
		if IsPermanent(err) {
			return "", err
		}
	}
	return "", lastErr
}

func isJSONModeRejection(err error) bool {
	var llmErr *Error
	if !errors.As(err, &llmErr) {
		return false
	}
	if llmErr.StatusCode != http.StatusBadRequest &&
		llmErr.StatusCode != http.StatusUnprocessableEntity {
		return false
	}
	msg := strings.ToLower(llmErr.Message)
	return strings.Contains(msg, "response_format") ||
		strings.Contains(msg, "json_object") ||
		strings.Contains(msg, "json mode")
}

func (c *Client) completeOnce(ctx context.Context, model string, messages []Message, params Params, jsonMode bool) (string, error) {
	temperature := params.Temperature
	payload := map[string]any{
		"model":       model,
		"messages":    messages,
		"temperature": temperature,
	}
	if params.MaxOutputTokens > 0 {
		payload["max_tokens"] = params.MaxOutputTokens
	}
	if jsonMode {
		payload["response_format"] = map[string]any{"type": "json_object"}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal llm request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build llm request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "RexiO-Niuna")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("llm request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return "", fmt.Errorf("read llm response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", &Error{
			StatusCode: resp.StatusCode,
			Message:    providerErrorMessage(respBody),
		}
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", fmt.Errorf("parse llm response: %w", err)
	}
	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return "", fmt.Errorf("llm provider returned an empty completion")
	}
	return parsed.Choices[0].Message.Content, nil
}

// providerErrorMessage extracts a short error message without echoing
// raw bodies (which could contain prompt fragments on some providers).
func providerErrorMessage(body []byte) string {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	msg := "no message"
	if err := json.Unmarshal(body, &parsed); err == nil {
		if parsed.Error.Message != "" {
			msg = parsed.Error.Message
		} else if parsed.Message != "" {
			msg = parsed.Message
		}
	}
	if len(msg) > 200 {
		msg = msg[:200]
	}
	return msg
}
