package dashboard

// Admin TOTP two-factor authentication (step 9, REQUIREMENT.md
// section 6). RFC 6238: SHA-1 HMAC, 6 digits, 30-second step,
// ±1 step acceptance window, replay protection via the last accepted
// step, lockout after 5 consecutive failures for 15 minutes.
//
// Flow: POST /admin/totp/enroll generates a secret, stores it
// encrypted as *pending*, and returns the otpauth URI + base32
// secret once (to the authenticated admin only). POST
// /admin/totp/verify with a code from the pending secret confirms
// enrollment (promotes the secret, returns 8 one-time recovery
// codes once, elevates the session). Later verifications with the
// active secret (or a recovery code) just elevate the session for
// AdminElevationLifetime. Re-enrollment while TOTP is enabled
// requires an elevated session, so a hijacked unelevated session
// cannot replace the authenticator.

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	totpStepSeconds   = 30
	totpDigits        = 6
	totpSecretBytes   = 20 // 160-bit secret, RFC 4226 recommendation
	totpMaxFailures   = 5
	totpLockout       = 15 * time.Minute
	recoveryCodeCount = 8
	totpIssuer        = "RexiO Niuna"
)

// TOTPState is the stored TOTP state for one user. Secrets are
// AES-256-GCM ciphertext (secretbox), never plaintext.
type TOTPState struct {
	ActiveSecretEncrypted  []byte
	PendingSecretEncrypted []byte
	EnabledAt              *time.Time
	LastUsedStep           *int64
	FailedAttempts         int
	LockedUntil            *time.Time
}

// Enabled reports whether enrollment has been confirmed.
func (s TOTPState) Enabled() bool {
	return s.EnabledAt != nil && len(s.ActiveSecretEncrypted) > 0
}

// TOTPSuccess is one successful verification to persist atomically:
// failure counters reset, the accepted step recorded (replay
// protection), an optional pending-secret promotion with fresh
// recovery-code hashes, an optional consumed recovery code, the
// session elevation, and the audit row for enrollment.
type TOTPSuccess struct {
	UserID           string
	SessionTokenHash string
	ElevatedUntil    time.Time
	// Step is the accepted TOTP step; nil for recovery-code use.
	Step *int64
	// PromotePending confirms enrollment: pending becomes active.
	PromotePending bool
	// RecoveryCodeHashes replaces all recovery codes (enrollment).
	RecoveryCodeHashes []string
	// ConsumeRecoveryHash marks one recovery code used.
	ConsumeRecoveryHash string
}

// --- RFC 6238 core (pure, unit-tested) ---

// totpCode computes the 6-digit code for one time step.
func totpCode(secret []byte, step int64) string {
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step))
	mac := hmac.New(sha1.New, secret)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := (uint32(sum[offset])&0x7f)<<24 |
		uint32(sum[offset+1])<<16 |
		uint32(sum[offset+2])<<8 |
		uint32(sum[offset+3])
	return fmt.Sprintf("%06d", value%1_000_000)
}

// totpStep is the RFC 6238 time step containing t.
func totpStep(t time.Time) int64 {
	return t.Unix() / totpStepSeconds
}

// verifyTOTPCode checks code against secret at time now with a ±1
// step window. It returns the matched step. A matched step at or
// before lastUsedStep is a replay and never matches; pass nil
// lastUsedStep for a fresh (pending) secret.
func verifyTOTPCode(secret []byte, code string, now time.Time, lastUsedStep *int64) (int64, bool) {
	code = strings.TrimSpace(code)
	if len(code) != totpDigits {
		return 0, false
	}
	for _, c := range code {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	current := totpStep(now)
	for _, step := range []int64{current, current - 1, current + 1} {
		if lastUsedStep != nil && step <= *lastUsedStep {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(totpCode(secret, step)), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

// generateTOTPSecret returns a fresh random secret and its base32
// form for authenticator apps / manual entry.
func generateTOTPSecret() (secret []byte, encoded string, err error) {
	secret = make([]byte, totpSecretBytes)
	if _, err := rand.Read(secret); err != nil {
		return nil, "", fmt.Errorf("generate totp secret: %w", err)
	}
	return secret, base32NoPad.EncodeToString(secret), nil
}

// otpauthURI builds the provisioning URI authenticator apps scan.
func otpauthURI(account, encodedSecret string) string {
	label := url.PathEscape(totpIssuer + ":" + account)
	query := url.Values{
		"secret":    {encodedSecret},
		"issuer":    {totpIssuer},
		"algorithm": {"SHA1"},
		"digits":    {"6"},
		"period":    {"30"},
	}
	return "otpauth://totp/" + label + "?" + query.Encode()
}

// --- recovery codes ---

// Unambiguous alphabet (no 0/O, 1/I/L) for hand-typed codes.
const recoveryAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

// generateRecoveryCodes returns count codes formatted XXXX-XXXX-XXXX
// and their SHA-256 hashes (of the normalized form) for storage.
func generateRecoveryCodes(count int) (codes []string, hashes []string, err error) {
	for range count {
		raw := make([]byte, 12)
		if _, err := rand.Read(raw); err != nil {
			return nil, nil, fmt.Errorf("generate recovery code: %w", err)
		}
		chars := make([]byte, 12)
		for i, b := range raw {
			chars[i] = recoveryAlphabet[int(b)%len(recoveryAlphabet)]
		}
		code := string(chars[:4]) + "-" + string(chars[4:8]) + "-" + string(chars[8:])
		codes = append(codes, code)
		hashes = append(hashes, recoveryCodeHash(code))
	}
	return codes, hashes, nil
}

// recoveryCodeHash normalizes (upper-case, strip separators/spaces)
// and SHA-256 hashes a recovery code for storage/comparison.
func recoveryCodeHash(code string) string {
	normalized := strings.Map(func(r rune) rune {
		switch {
		case r == '-' || r == ' ':
			return -1
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		default:
			return r
		}
	}, strings.TrimSpace(code))
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:])
}

// looksLikeRecoveryCode distinguishes a recovery code from a
// 6-digit TOTP code in the single verify field.
func looksLikeRecoveryCode(code string) bool {
	normalized := strings.ReplaceAll(strings.TrimSpace(code), "-", "")
	normalized = strings.ReplaceAll(normalized, " ", "")
	return len(normalized) == 12
}

// --- handlers ---

func (h *handler) totpStatus(w http.ResponseWriter, r *http.Request) {
	session := adminFrom(r.Context())
	remaining, err := h.adminStore.RecoveryCodesRemaining(r.Context(), session.User.ID)
	if err != nil {
		h.writeInternal(w, "count recovery codes", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"totp_enabled":             session.TOTPEnabled,
		"elevated":                 session.Elevated(h.now()),
		"elevated_until":           session.ElevatedUntil,
		"recovery_codes_remaining": remaining,
	})
}

// totpEnroll starts (or restarts) enrollment. The secret is
// returned exactly once, in this response, to the authenticated
// admin; only its ciphertext is stored, as pending until confirmed.
func (h *handler) totpEnroll(w http.ResponseWriter, r *http.Request) {
	session := adminFrom(r.Context())
	if session.TOTPEnabled && !session.Elevated(h.now()) {
		writeError(w, http.StatusForbidden, "totp_required",
			"verify your current authenticator code before re-enrolling")
		return
	}
	if h.secretBox == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured",
			"AUTH_ENCRYPTION_KEY is not configured on this server yet")
		return
	}
	secret, encoded, err := generateTOTPSecret()
	if err != nil {
		h.writeInternal(w, "generate totp secret", err)
		return
	}
	encrypted, err := h.secretBox.Encrypt(string(secret))
	if err != nil {
		h.writeInternal(w, "encrypt totp secret", err)
		return
	}
	if err := h.adminStore.SetPendingTOTP(r.Context(), session.User.ID, encrypted); err != nil {
		h.writeInternal(w, "store pending totp secret", err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"secret":      encoded,
		"otpauth_uri": otpauthURI(session.User.Login, encoded),
		"issuer":      totpIssuer,
		"account":     session.User.Login,
		"digits":      totpDigits,
		"period":      totpStepSeconds,
		"algorithm":   "SHA1",
	})
}

type totpVerifyRequest struct {
	Code string `json:"code"`
}

// totpVerify confirms enrollment (pending secret), elevates the
// session (active secret), or elevates via a one-time recovery
// code. Failures count toward the lockout whatever path was tried.
func (h *handler) totpVerify(w http.ResponseWriter, r *http.Request) {
	session := adminFrom(r.Context())
	var req totpVerifyRequest
	if !decodeAdminBody(w, r, &req) {
		return
	}
	code := strings.TrimSpace(req.Code)
	if code == "" || len(code) > 64 {
		writeError(w, http.StatusBadRequest, "validation_failed",
			"code is required")
		return
	}
	if h.secretBox == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured",
			"AUTH_ENCRYPTION_KEY is not configured on this server yet")
		return
	}
	now := h.now().UTC()
	state, err := h.adminStore.LoadTOTP(r.Context(), session.User.ID)
	if err != nil {
		h.writeInternal(w, "load totp state", err)
		return
	}
	if state.LockedUntil != nil && state.LockedUntil.After(now) {
		writeTOTPLocked(w, *state.LockedUntil)
		return
	}
	if !state.Enabled() && len(state.PendingSecretEncrypted) == 0 {
		writeError(w, http.StatusConflict, "totp_not_enrolled",
			"start TOTP enrollment first")
		return
	}

	elevatedUntil := now.Add(AdminElevationLifetime)
	success := TOTPSuccess{
		UserID:           session.User.ID,
		SessionTokenHash: session.TokenHash,
		ElevatedUntil:    elevatedUntil,
	}
	var recoveryCodes []string
	enrolled := false

	matched := false
	if looksLikeRecoveryCode(code) && state.Enabled() {
		// Recovery codes only elevate an already-enrolled admin;
		// they never confirm enrollment.
		success.ConsumeRecoveryHash = recoveryCodeHash(code)
		matched = true // store confirms the code exists and is unused
	} else {
		// Pending first (enrollment confirmation / re-enrollment),
		// then the active secret (plain elevation). A code matching
		// the active secret while a re-enrollment is pending still
		// elevates and abandons the pending secret.
		if len(state.PendingSecretEncrypted) > 0 {
			if step, ok := h.matchSecret(state.PendingSecretEncrypted, code, now, nil); ok {
				codes, hashes, err := generateRecoveryCodes(recoveryCodeCount)
				if err != nil {
					h.writeInternal(w, "generate recovery codes", err)
					return
				}
				recoveryCodes = codes
				success.PromotePending = true
				success.RecoveryCodeHashes = hashes
				success.Step = &step
				enrolled = true
				matched = true
			}
		}
		if !matched && state.Enabled() {
			if step, ok := h.matchSecret(
				state.ActiveSecretEncrypted, code, now, state.LastUsedStep); ok {
				success.Step = &step
				matched = true
			}
		}
	}

	if matched {
		err := h.adminStore.ApplyTOTPSuccess(r.Context(), success)
		if errors.Is(err, ErrNotFound) {
			// Recovery code unknown or already used: a failure.
			matched = false
		} else if err != nil {
			h.writeInternal(w, "apply totp success", err)
			return
		}
	}
	if !matched {
		_, lockedUntil, err := h.adminStore.RecordTOTPFailure(
			r.Context(), session.User.ID, now)
		if err != nil {
			h.writeInternal(w, "record totp failure", err)
			return
		}
		if lockedUntil != nil && lockedUntil.After(now) {
			writeTOTPLocked(w, *lockedUntil)
			return
		}
		writeError(w, http.StatusUnauthorized, "invalid_totp_code",
			"the code is incorrect or has already been used")
		return
	}

	body := map[string]any{
		"status":         "elevated",
		"totp_enabled":   true,
		"elevated":       true,
		"elevated_until": elevatedUntil,
		"enrolled":       enrolled,
	}
	if enrolled {
		// Shown once; only hashes are stored.
		body["recovery_codes"] = recoveryCodes
		w.Header().Set("Cache-Control", "no-store")
	}
	writeJSON(w, http.StatusOK, body)
}

// matchSecret decrypts a stored secret and verifies the code.
// Decrypt failure (wrong master key) is a non-match, never a 500
// with detail; it is logged for the operator.
func (h *handler) matchSecret(encrypted []byte, code string, now time.Time, lastUsedStep *int64) (int64, bool) {
	plaintext, err := h.secretBox.Decrypt(encrypted)
	if err != nil {
		h.logger.Error("decrypt totp secret failed", "error", err)
		return 0, false
	}
	return verifyTOTPCode([]byte(plaintext), code, now, lastUsedStep)
}

func writeTOTPLocked(w http.ResponseWriter, lockedUntil time.Time) {
	writeJSON(w, http.StatusTooManyRequests, map[string]any{
		"error": map[string]any{
			"code":         "totp_locked",
			"message":      "too many incorrect codes; try again later",
			"locked_until": lockedUntil,
		},
	})
}
