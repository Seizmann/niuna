package secretbox

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
)

func testBox(t *testing.T) *Box {
	t.Helper()
	box, err := NewBox(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatalf("new box: %v", err)
	}
	return box
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	box := testBox(t)
	ciphertext, err := box.Encrypt("sk-provider-secret")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if bytes.Contains(ciphertext, []byte("sk-provider-secret")) {
		t.Fatal("ciphertext contains plaintext")
	}
	plaintext, err := box.Decrypt(ciphertext)
	if err != nil || plaintext != "sk-provider-secret" {
		t.Fatalf("decrypt = %q, %v", plaintext, err)
	}
	// Random nonce: same plaintext encrypts differently.
	again, _ := box.Encrypt("sk-provider-secret")
	if bytes.Equal(ciphertext, again) {
		t.Fatal("ciphertexts identical; nonce not random")
	}
}

func TestDecryptWrongKeyFails(t *testing.T) {
	ciphertext, err := testBox(t).Encrypt("secret")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	other, _ := NewBox(bytes.Repeat([]byte{9}, 32))
	if _, err := other.Decrypt(ciphertext); err == nil {
		t.Fatal("expected wrong-key decrypt to fail")
	} else if strings.Contains(err.Error(), "secret") && !strings.Contains(err.Error(), "decrypt secret") {
		t.Fatalf("error leaked plaintext: %v", err)
	}
	// Tampered ciphertext fails too.
	ciphertext[len(ciphertext)-1] ^= 0xff
	if _, err := testBox(t).Decrypt(ciphertext); err == nil {
		t.Fatal("expected tampered ciphertext to fail")
	}
}

func TestParseMasterKey(t *testing.T) {
	raw := bytes.Repeat([]byte{3}, 32)
	for name, encoded := range map[string]string{
		"base64":     base64.StdEncoding.EncodeToString(raw),
		"base64 raw": base64.RawStdEncoding.EncodeToString(raw),
		"hex":        hex.EncodeToString(raw),
	} {
		key, err := ParseMasterKey(encoded)
		if err != nil || !bytes.Equal(key, raw) {
			t.Fatalf("%s: key=%v err=%v", name, key, err)
		}
	}
	for _, bad := range []string{"", "short", base64.StdEncoding.EncodeToString([]byte("16-byte-key-1234"))} {
		if _, err := ParseMasterKey(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}
