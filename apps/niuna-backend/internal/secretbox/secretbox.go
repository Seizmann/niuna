// Package secretbox encrypts secrets at rest with AES-256-GCM. It
// protects LLM provider API keys in the llm_models table: the database
// holds only ciphertext, and the 32-byte master key comes from the
// AUTH_ENCRYPTION_KEY server environment variable (base64 or hex),
// entered by the owner personally.
//
// Generate a master key with: openssl rand -base64 32
// Losing it makes stored API keys unrecoverable (re-enter them via the
// admin panel/CLI); rotating it requires re-encrypting stored keys.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
)

// ParseMasterKey decodes a 32-byte master key from base64 (standard or
// raw) or hex. The value is never echoed in errors.
func ParseMasterKey(value string) ([]byte, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, fmt.Errorf("AUTH_ENCRYPTION_KEY is not set")
	}
	for _, decode := range []func(string) ([]byte, error){
		base64.StdEncoding.DecodeString,
		base64.RawStdEncoding.DecodeString,
		hex.DecodeString,
	} {
		if key, err := decode(value); err == nil && len(key) == 32 {
			return key, nil
		}
	}
	return nil, fmt.Errorf(
		"AUTH_ENCRYPTION_KEY must decode to 32 bytes (generate with: openssl rand -base64 32)")
}

// Box encrypts and decrypts with one master key.
type Box struct {
	gcm cipher.AEAD
}

// NewBox builds a Box from a 32-byte master key.
func NewBox(masterKey []byte) (*Box, error) {
	if len(masterKey) != 32 {
		return nil, fmt.Errorf("master key must be 32 bytes")
	}
	block, err := aes.NewCipher(masterKey)
	if err != nil {
		return nil, fmt.Errorf("create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	return &Box{gcm: gcm}, nil
}

// Encrypt returns nonce || ciphertext for storage in a bytea column.
func (b *Box) Encrypt(plaintext string) ([]byte, error) {
	nonce := make([]byte, b.gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}
	return b.gcm.Seal(nonce, nonce, []byte(plaintext), nil), nil
}

// Decrypt reverses Encrypt. A wrong master key or tampered ciphertext
// is an error; the plaintext is never included in error text.
func (b *Box) Decrypt(ciphertext []byte) (string, error) {
	if len(ciphertext) <= b.gcm.NonceSize() {
		return "", fmt.Errorf("ciphertext too short")
	}
	nonce, sealed := ciphertext[:b.gcm.NonceSize()], ciphertext[b.gcm.NonceSize():]
	plaintext, err := b.gcm.Open(nil, nonce, sealed, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt secret (wrong AUTH_ENCRYPTION_KEY or corrupted ciphertext)")
	}
	return string(plaintext), nil
}
