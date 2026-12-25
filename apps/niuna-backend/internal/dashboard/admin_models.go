package dashboard

// Admin LLM model configuration (step 9): CRUD + reorder over the
// llm_models table the review engine reads (priority-ordered per
// tier with fallback). API keys are write-only: accepted on
// create/update, stored AES-256-GCM encrypted via secretbox, and
// never returned — responses carry key_set only.

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// AdminModel is one llm_models row as the admin API returns it.
// There is deliberately no api_key field.
type AdminModel struct {
	ID              string    `json:"id"`
	Tier            string    `json:"tier"`
	Label           string    `json:"label"`
	BaseURL         string    `json:"base_url"`
	Model           string    `json:"model"`
	KeySet          bool      `json:"key_set"`
	Priority        int       `json:"priority"`
	Enabled         bool      `json:"enabled"`
	Temperature     float64   `json:"temperature"`
	MaxOutputTokens int       `json:"max_output_tokens"`
	TimeoutSeconds  int       `json:"timeout_seconds"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// ModelInput is a validated create: defaults applied, API key
// already encrypted. Priority nil means "append at the end of the
// tier" (store assigns max+10).
type ModelInput struct {
	Tier            string
	Label           string
	BaseURL         string
	Model           string
	APIKeyEncrypted []byte
	Priority        *int
	Enabled         bool
	Temperature     float64
	MaxOutputTokens int
	TimeoutSeconds  int
}

// ModelPatch is a validated partial update; nil fields are left
// unchanged. APIKeyEncrypted non-nil replaces the stored key.
type ModelPatch struct {
	Tier            *string
	Label           *string
	BaseURL         *string
	Model           *string
	APIKeyEncrypted []byte
	Priority        *int
	Enabled         *bool
	Temperature     *float64
	MaxOutputTokens *int
	TimeoutSeconds  *int
}

type modelRequest struct {
	Tier            *string  `json:"tier"`
	Label           *string  `json:"label"`
	BaseURL         *string  `json:"base_url"`
	Model           *string  `json:"model"`
	APIKey          *string  `json:"api_key"`
	Priority        *int     `json:"priority"`
	Enabled         *bool    `json:"enabled"`
	Temperature     *float64 `json:"temperature"`
	MaxOutputTokens *int     `json:"max_output_tokens"`
	TimeoutSeconds  *int     `json:"timeout_seconds"`
}

// validateModelFields checks whichever fields are present against
// the llm_models schema caps, returning a client-facing message.
func (req modelRequest) validateModelFields() string {
	if req.Tier != nil && *req.Tier != "free" && *req.Tier != "paid" {
		return `tier must be "free" or "paid"`
	}
	if req.Label != nil {
		label := strings.TrimSpace(*req.Label)
		if label == "" || utf8.RuneCountInString(label) > 100 {
			return "label must be 1-100 characters"
		}
	}
	if req.BaseURL != nil {
		parsed, err := url.Parse(strings.TrimSpace(*req.BaseURL))
		if err != nil || parsed.Host == "" ||
			(parsed.Scheme != "https" && parsed.Scheme != "http") ||
			strings.ContainsAny(*req.BaseURL, " \t\r\n") {
			return "base_url must be an http(s) URL"
		}
	}
	if req.Model != nil {
		model := strings.TrimSpace(*req.Model)
		if model == "" || utf8.RuneCountInString(model) > 200 {
			return "model must be 1-200 characters"
		}
	}
	if req.APIKey != nil && strings.TrimSpace(*req.APIKey) == "" {
		return "api_key must not be empty"
	}
	if req.APIKey != nil && len(*req.APIKey) > 4096 {
		return "api_key is too long"
	}
	if req.Priority != nil && (*req.Priority < 0 || *req.Priority > 100000) {
		return "priority must be between 0 and 100000"
	}
	if req.Temperature != nil && (*req.Temperature < 0 || *req.Temperature > 2) {
		return "temperature must be between 0 and 2"
	}
	if req.MaxOutputTokens != nil &&
		(*req.MaxOutputTokens < 256 || *req.MaxOutputTokens > 65536) {
		return "max_output_tokens must be between 256 and 65536"
	}
	if req.TimeoutSeconds != nil &&
		(*req.TimeoutSeconds < 10 || *req.TimeoutSeconds > 600) {
		return "timeout_seconds must be between 10 and 600"
	}
	return ""
}

func (h *handler) adminListModels(w http.ResponseWriter, r *http.Request) {
	models, err := h.adminStore.ListModels(r.Context())
	if err != nil {
		h.writeInternal(w, "list llm models", err)
		return
	}
	if models == nil {
		models = []AdminModel{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": models})
}

func (h *handler) adminCreateModel(w http.ResponseWriter, r *http.Request) {
	var req modelRequest
	if !decodeAdminBody(w, r, &req) {
		return
	}
	if req.Tier == nil || req.Label == nil || req.BaseURL == nil ||
		req.Model == nil || req.APIKey == nil {
		writeError(w, http.StatusBadRequest, "validation_failed",
			"tier, label, base_url, model and api_key are required")
		return
	}
	if message := req.validateModelFields(); message != "" {
		writeError(w, http.StatusBadRequest, "validation_failed", message)
		return
	}
	encrypted, ok := h.encryptAPIKey(w, *req.APIKey)
	if !ok {
		return
	}
	in := ModelInput{
		Tier:            *req.Tier,
		Label:           strings.TrimSpace(*req.Label),
		BaseURL:         strings.TrimSpace(*req.BaseURL),
		Model:           strings.TrimSpace(*req.Model),
		APIKeyEncrypted: encrypted,
		Priority:        req.Priority,
		Enabled:         true,
		Temperature:     0.2,
		MaxOutputTokens: 4096,
		TimeoutSeconds:  180,
	}
	if req.Enabled != nil {
		in.Enabled = *req.Enabled
	}
	if req.Temperature != nil {
		in.Temperature = *req.Temperature
	}
	if req.MaxOutputTokens != nil {
		in.MaxOutputTokens = *req.MaxOutputTokens
	}
	if req.TimeoutSeconds != nil {
		in.TimeoutSeconds = *req.TimeoutSeconds
	}
	actor := adminFrom(r.Context()).User
	model, err := h.adminStore.CreateModel(r.Context(), actor.ID, in)
	if err != nil {
		h.writeInternal(w, "create llm model", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"model": model})
}

func (h *handler) adminUpdateModel(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "model_not_found", "model not found")
	if !ok {
		return
	}
	var req modelRequest
	if !decodeAdminBody(w, r, &req) {
		return
	}
	if message := req.validateModelFields(); message != "" {
		writeError(w, http.StatusBadRequest, "validation_failed", message)
		return
	}
	patch := ModelPatch{
		Tier:            req.Tier,
		Priority:        req.Priority,
		Enabled:         req.Enabled,
		Temperature:     req.Temperature,
		MaxOutputTokens: req.MaxOutputTokens,
		TimeoutSeconds:  req.TimeoutSeconds,
	}
	if req.Label != nil {
		label := strings.TrimSpace(*req.Label)
		patch.Label = &label
	}
	if req.BaseURL != nil {
		baseURL := strings.TrimSpace(*req.BaseURL)
		patch.BaseURL = &baseURL
	}
	if req.Model != nil {
		model := strings.TrimSpace(*req.Model)
		patch.Model = &model
	}
	if req.APIKey != nil {
		encrypted, ok := h.encryptAPIKey(w, *req.APIKey)
		if !ok {
			return
		}
		patch.APIKeyEncrypted = encrypted
	}
	if patch.Tier == nil && patch.Label == nil && patch.BaseURL == nil &&
		patch.Model == nil && patch.APIKeyEncrypted == nil &&
		patch.Priority == nil && patch.Enabled == nil &&
		patch.Temperature == nil && patch.MaxOutputTokens == nil &&
		patch.TimeoutSeconds == nil {
		writeError(w, http.StatusBadRequest, "validation_failed",
			"no settings to update")
		return
	}
	actor := adminFrom(r.Context()).User
	model, err := h.adminStore.UpdateModel(r.Context(), actor.ID, id, patch)
	if err != nil {
		h.writeModelError(w, "update llm model", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"model": model})
}

func (h *handler) adminDeleteModel(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "model_not_found", "model not found")
	if !ok {
		return
	}
	actor := adminFrom(r.Context()).User
	if err := h.adminStore.DeleteModel(r.Context(), actor.ID, id); err != nil {
		h.writeModelError(w, "delete llm model", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "deleted",
		"id":     id,
	})
}

type reorderModelsRequest struct {
	Tier string   `json:"tier"`
	IDs  []string `json:"ids"`
}

// adminReorderModels sets priority by position (10, 20, 30, …).
// ids must be exactly the tier's model IDs in the desired order, so
// a stale SPA view cannot silently drop or duplicate a model.
func (h *handler) adminReorderModels(w http.ResponseWriter, r *http.Request) {
	var req reorderModelsRequest
	if !decodeAdminBody(w, r, &req) {
		return
	}
	if req.Tier != "free" && req.Tier != "paid" {
		writeError(w, http.StatusBadRequest, "validation_failed",
			`tier must be "free" or "paid"`)
		return
	}
	if len(req.IDs) == 0 || len(req.IDs) > 100 {
		writeError(w, http.StatusBadRequest, "validation_failed",
			"ids must list the tier's models in order")
		return
	}
	seen := make(map[string]bool, len(req.IDs))
	for _, id := range req.IDs {
		if !uuidPattern.MatchString(id) || seen[id] {
			writeError(w, http.StatusBadRequest, "validation_failed",
				"ids must be unique model IDs")
			return
		}
		seen[id] = true
	}
	actor := adminFrom(r.Context()).User
	models, err := h.adminStore.ReorderModels(r.Context(), actor.ID, req.Tier, req.IDs)
	if err != nil {
		h.writeModelError(w, "reorder llm models", err)
		return
	}
	if models == nil {
		models = []AdminModel{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": models})
}

func (h *handler) writeModelError(w http.ResponseWriter, what string, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, "model_not_found", "model not found")
	case errors.Is(err, ErrConflict):
		writeError(w, http.StatusConflict, "invalid_state",
			"ids must be exactly the tier's current models")
	default:
		h.writeInternal(w, what, err)
	}
}

// encryptAPIKey encrypts a submitted provider key for storage. The
// plaintext is never logged or echoed.
func (h *handler) encryptAPIKey(w http.ResponseWriter, apiKey string) ([]byte, bool) {
	if h.secretBox == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured",
			"AUTH_ENCRYPTION_KEY is not configured on this server yet")
		return nil, false
	}
	encrypted, err := h.secretBox.Encrypt(strings.TrimSpace(apiKey))
	if err != nil {
		h.writeInternal(w, "encrypt llm api key", err)
		return nil, false
	}
	return encrypted, true
}
