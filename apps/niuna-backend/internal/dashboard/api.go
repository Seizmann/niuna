package dashboard

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/review"
)

// resolveInstallation picks the installation a dashboard request
// acts on: the installation_id query parameter when present (must
// be in the user's mapping, else 404 — never another user's data),
// otherwise the user's first installation. A nil installation with
// a nil error means the user has none yet (empty dashboard state).
func (h *handler) resolveInstallation(w http.ResponseWriter, r *http.Request) (*Installation, []Installation, bool) {
	user := userFrom(r.Context())
	installations, err := h.store.ListUserInstallations(r.Context(), user.ID)
	if err != nil {
		h.writeInternal(w, "list user installations", err)
		return nil, nil, false
	}
	installations = nonNilInstallations(installations)
	now := h.now()
	for i := range installations {
		installations[i].EffectivePlan = installations[i].EffectivePlanAt(now)
	}
	if wanted := r.URL.Query().Get("installation_id"); wanted != "" {
		for i := range installations {
			if installations[i].ID == wanted {
				return &installations[i], installations, true
			}
		}
		writeError(w, http.StatusNotFound, "installation_not_found",
			"installation not found for this account")
		return nil, nil, false
	}
	if len(installations) == 0 {
		return nil, installations, true
	}
	return &installations[0], installations, true
}

// usagePayload is the current-cycle usage block shared by overview
// and billing. The window/limit come from the same UsageWindow logic
// limit enforcement uses (step 7a + star trial), so the dashboard
// reset date and limit are what enforcement actually applies: during
// an active trial the window is the trial with the paid limit; after
// expiry trial-window usage is excluded from the free count.
func (h *handler) usagePayload(r *http.Request, installation *Installation) (map[string]any, error) {
	start, end, effective, excludeTrial := review.UsageWindow(
		installation.Plan, installation.TrialClaimedAt,
		installation.TrialEndsAt, installation.GrantEndsAt,
		installation.CycleStartedAt, h.now().UTC())
	var excludeStart, excludeEnd *time.Time
	if excludeTrial {
		excludeStart, excludeEnd = installation.TrialClaimedAt, installation.TrialEndsAt
	}
	used, err := h.store.UsageCount(r.Context(), installation.ID, start, end,
		excludeStart, excludeEnd)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"used":        used,
		"limit":       review.ReviewLimit(effective),
		"cycle_start": start,
		"cycle_end":   end,
		"resets_at":   end,
	}, nil
}

// repositoryLimit is the active-repository cap for the plan; nil
// means unlimited (paid).
func repositoryLimit(plan string) *int {
	if plan == "paid" {
		return nil
	}
	limit := review.FreeRepositoryLimit
	return &limit
}

func (h *handler) overview(w http.ResponseWriter, r *http.Request) {
	installation, installations, ok := h.resolveInstallation(w, r)
	if !ok {
		return
	}
	if installation == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"installation":   nil,
			"installations":  installations,
			"plan":           nil,
			"effective_plan": nil,
			"trial":          nil,
			"grant":          nil,
			"usage":          nil,
			"repositories":   map[string]any{"active": 0, "limit": nil, "total": 0},
			"recent_reviews": []RecentReview{},
		})
		return
	}
	usage, err := h.usagePayload(r, installation)
	if err != nil {
		h.writeInternal(w, "count cycle usage for overview", err)
		return
	}
	active, total, err := h.store.RepositoryCounts(r.Context(), installation.ID)
	if err != nil {
		h.writeInternal(w, "count repositories for overview", err)
		return
	}
	recent, err := h.store.RecentReviews(r.Context(), installation.ID, 10)
	if err != nil {
		h.writeInternal(w, "list recent reviews for overview", err)
		return
	}
	if recent == nil {
		recent = []RecentReview{}
	}
	now := h.now()
	writeJSON(w, http.StatusOK, map[string]any{
		"installation":   installation,
		"installations":  installations,
		"plan":           installation.Plan,
		"effective_plan": installation.EffectivePlanAt(now),
		"trial":          installation.TrialAt(now),
		"grant":          installation.GrantAt(now),
		"usage":          usage,
		"repositories": map[string]any{
			"active": active,
			"limit":  repositoryLimit(installation.EffectivePlanAt(now)),
			"total":  total,
		},
		"recent_reviews": recent,
	})
}

func (h *handler) repositories(w http.ResponseWriter, r *http.Request) {
	installation, installations, ok := h.resolveInstallation(w, r)
	if !ok {
		return
	}
	if installation == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"installation":  nil,
			"installations": installations,
			"repositories":  []Repository{},
		})
		return
	}
	repos, err := h.store.ListRepositories(r.Context(), installation.ID)
	if err != nil {
		h.writeInternal(w, "list repositories", err)
		return
	}
	if repos == nil {
		repos = []Repository{}
	}
	for i := range repos {
		if repos[i].IgnorePaths == nil {
			repos[i].IgnorePaths = []string{}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"installation":   installation,
		"installations":  installations,
		"plan":           installation.Plan,
		"effective_plan": installation.EffectivePlanAt(h.now()),
		"repositories":   repos,
	})
}

// patchRepositoryRequest is the wire shape of a settings update.
// ignore_paths accepts an array or a newline-separated string (the
// dashboard textarea); custom_instructions distinguishes absent
// from explicit null (clear) via RawMessage.
type patchRepositoryRequest struct {
	Enabled            *bool           `json:"enabled"`
	Active             *bool           `json:"active"`
	Language           *string         `json:"language"`
	IgnorePaths        json.RawMessage `json:"ignore_paths"`
	CustomInstructions json.RawMessage `json:"custom_instructions"`
	AutoFix            *bool           `json:"auto_fix"`
	AutoApprove        *bool           `json:"auto_approve"`
	AutoMerge          *bool           `json:"auto_merge"`
}

func (h *handler) patchRepository(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r.Context())
	repositoryID := r.PathValue("id")

	var req patchRepositoryRequest
	decoder := json.NewDecoder(io.LimitReader(r.Body, 32<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body",
			"request body must be a JSON object with known fields")
		return
	}
	patch, message := req.validate()
	if message != "" {
		writeError(w, http.StatusBadRequest, "validation_failed", message)
		return
	}

	repo, err := h.store.PatchRepository(r.Context(), user.ID, repositoryID, patch)
	switch {
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, "repository_not_found",
			"repository not found for this account")
	case errors.Is(err, ErrActiveRepoLimit):
		writeError(w, http.StatusConflict, "active_repository_limit",
			"the free plan covers 2 active repositories; deactivate another repository or upgrade")
	case errors.Is(err, ErrProFeatureRequired):
		writeError(w, http.StatusForbidden, "pro_feature_required",
			"auto-approve and auto-merge are Pro features; upgrade to enable them (auto-fix is available on every plan)")
	case err != nil:
		h.writeInternal(w, "patch repository settings", err)
	default:
		if repo.IgnorePaths == nil {
			repo.IgnorePaths = []string{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"repository": repo})
	}
}

// validate converts the wire shape into a RepositoryPatch, or
// returns a client-facing validation message.
func (req patchRepositoryRequest) validate() (RepositoryPatch, string) {
	patch := RepositoryPatch{
		Enabled:     req.Enabled,
		Active:      req.Active,
		Language:    req.Language,
		AutoFix:     req.AutoFix,
		AutoApprove: req.AutoApprove,
		AutoMerge:   req.AutoMerge,
	}
	if req.Language != nil && *req.Language != "en" && *req.Language != "bn" {
		return patch, "language must be \"en\" or \"bn\""
	}
	if req.IgnorePaths != nil {
		paths, message := parseIgnorePaths(req.IgnorePaths)
		if message != "" {
			return patch, message
		}
		patch.IgnorePaths = &paths
	}
	if req.CustomInstructions != nil {
		if string(req.CustomInstructions) == "null" {
			var cleared *string
			patch.CustomInstructions = &cleared
		} else {
			var text string
			if err := json.Unmarshal(req.CustomInstructions, &text); err != nil {
				return patch, "custom_instructions must be a string or null"
			}
			if utf8.RuneCountInString(text) > 2000 {
				return patch, "custom_instructions must be at most 2000 characters"
			}
			textPtr := &text
			patch.CustomInstructions = &textPtr
		}
	}
	if patch.Enabled == nil && patch.Active == nil && patch.Language == nil &&
		patch.IgnorePaths == nil && patch.CustomInstructions == nil &&
		patch.AutoFix == nil && patch.AutoApprove == nil &&
		patch.AutoMerge == nil {
		return patch, "no settings to update"
	}
	return patch, ""
}

// parseIgnorePaths accepts a JSON array of globs or one glob per
// line, trims blanks, and enforces the schema caps (100 paths).
func parseIgnorePaths(raw json.RawMessage) ([]string, string) {
	if string(raw) == "null" {
		// json.Unmarshal of null into a slice succeeds as nil;
		// without this check a malformed request would silently
		// clear the saved ignore paths.
		return nil, "ignore_paths must be an array of strings or a newline-separated string"
	}
	var lines []string
	var asArray []string
	if err := json.Unmarshal(raw, &asArray); err == nil {
		lines = asArray
	} else {
		var asString string
		if err := json.Unmarshal(raw, &asString); err != nil {
			return nil, "ignore_paths must be an array of strings or a newline-separated string"
		}
		lines = strings.Split(asString, "\n")
	}
	paths := make([]string, 0, len(lines))
	seen := make(map[string]bool, len(lines))
	for _, line := range lines {
		path := strings.TrimSpace(line)
		if path == "" || seen[path] {
			continue
		}
		if utf8.RuneCountInString(path) > 200 {
			return nil, "each ignore path must be at most 200 characters"
		}
		if strings.IndexFunc(path, unicode.IsControl) >= 0 {
			return nil, "ignore paths must not contain control characters"
		}
		seen[path] = true
		paths = append(paths, path)
	}
	if len(paths) > 100 {
		return nil, "ignore_paths must contain at most 100 paths"
	}
	return paths, ""
}

func (h *handler) billing(w http.ResponseWriter, r *http.Request) {
	installation, installations, ok := h.resolveInstallation(w, r)
	if !ok {
		return
	}
	if installation == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"installation":             nil,
			"installations":            installations,
			"plan":                     nil,
			"effective_plan":           nil,
			"trial":                    nil,
			"grant":                    nil,
			"usage":                    nil,
			"subscription":             nil,
			"polar_checkout_available": false,
			"polar_portal_available":   false,
		})
		return
	}
	usage, err := h.usagePayload(r, installation)
	if err != nil {
		h.writeInternal(w, "count cycle usage for billing", err)
		return
	}
	subscription, err := h.store.Subscription(r.Context(), installation.ID)
	if err != nil {
		h.writeInternal(w, "load subscription for billing", err)
		return
	}
	now := h.now()
	writeJSON(w, http.StatusOK, map[string]any{
		"installation":             installation,
		"installations":            installations,
		"plan":                     installation.Plan,
		"effective_plan":           installation.EffectivePlanAt(now),
		"trial":                    installation.TrialAt(now),
		"grant":                    installation.GrantAt(now),
		"usage":                    usage,
		"subscription":             subscription,
		"polar_checkout_available": h.billingConfigured(),
		"polar_portal_available":   h.billingConfigured() && subscription != nil,
	})
}

func (h *handler) settings(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r.Context())
	installations, err := h.store.ListUserInstallations(r.Context(), user.ID)
	if err != nil {
		h.writeInternal(w, "list installations for settings", err)
		return
	}
	installations = nonNilInstallations(installations)
	now := h.now()
	for i := range installations {
		installations[i].EffectivePlan = installations[i].EffectivePlanAt(now)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":          user,
		"installations": installations,
	})
}

func (h *handler) billingConfigured() bool {
	return h.billingClient != nil && h.billingClient.Configured()
}

// billingCheckout creates a Polar checkout session for the
// resolved installation (ownership-checked by
// resolveInstallation) and returns the hosted checkout URL.
func (h *handler) billingCheckout(w http.ResponseWriter, r *http.Request) {
	if !h.billingConfigured() {
		writeError(w, http.StatusServiceUnavailable, "not_configured",
			"Polar checkout is not configured on this server yet")
		return
	}
	installation, _, ok := h.resolveInstallation(w, r)
	if !ok {
		return
	}
	if installation == nil {
		writeError(w, http.StatusNotFound, "installation_not_found",
			"install RexiO Niuna on GitHub first")
		return
	}
	// Stored plan only: a star-trial or grant user (effective
	// paid, stored free) may still buy Pro.
	if installation.Plan == "paid" {
		writeError(w, http.StatusConflict, "already_paid",
			"Pro is already active on this installation")
		return
	}
	url, err := h.billingClient.CreateCheckout(r.Context(), *installation, userFrom(r.Context()))
	if err != nil {
		h.writeInternal(w, "create polar checkout", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"checkout_url": url})
}

// billingPortal opens the Polar customer portal for the resolved
// installation (manage subscription, invoices, cancellation).
func (h *handler) billingPortal(w http.ResponseWriter, r *http.Request) {
	if !h.billingConfigured() {
		writeError(w, http.StatusServiceUnavailable, "not_configured",
			"Polar billing is not configured on this server yet")
		return
	}
	installation, _, ok := h.resolveInstallation(w, r)
	if !ok {
		return
	}
	if installation == nil {
		writeError(w, http.StatusNotFound, "installation_not_found",
			"install RexiO Niuna on GitHub first")
		return
	}
	url, err := h.billingClient.CreatePortalSession(r.Context(), *installation)
	if err != nil {
		h.writeInternal(w, "create polar portal session", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"portal_url": url})
}
