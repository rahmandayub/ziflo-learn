package auth

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func mustBox(t *testing.T, encoded string) *SecretBox {
	t.Helper()
	b, err := NewSecretBox(encoded)
	if err != nil {
		t.Fatalf("NewSecretBox: %v", err)
	}
	return b
}

func TestSecretBoxRoundTrip(t *testing.T) {
	enc, err := NewKeyEncryptionKey()
	if err != nil {
		t.Fatalf("NewKeyEncryptionKey: %v", err)
	}
	b := mustBox(t, enc)
	aad := []byte("user-1234")
	nonce, ct, err := b.Seal([]byte("AIza-secret-value"), aad)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if strings.Contains(string(ct), "AIza-secret-value") {
		t.Fatal("ciphertext contains the plaintext")
	}
	got, err := b.Open(nonce, ct, aad)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if string(got) != "AIza-secret-value" {
		t.Fatalf("round trip = %q", got)
	}
}

func TestSecretBoxRejectsTamperedCiphertext(t *testing.T) {
	enc, _ := NewKeyEncryptionKey()
	b := mustBox(t, enc)
	aad := []byte("user-1")
	nonce, ct, err := b.Seal([]byte("value"), aad)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	ct[0] ^= 0x01
	if _, err := b.Open(nonce, ct, aad); !errors.Is(err, ErrSecretOpen) {
		t.Fatalf("tampered Open err = %v, want ErrSecretOpen", err)
	}
}

func TestSecretBoxRejectsWrongAAD(t *testing.T) {
	enc, _ := NewKeyEncryptionKey()
	b := mustBox(t, enc)
	nonce, ct, err := b.Seal([]byte("value"), []byte("user-1"))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	// Same ciphertext under another owner must not open (row-swap defence).
	if _, err := b.Open(nonce, ct, []byte("user-2")); !errors.Is(err, ErrSecretOpen) {
		t.Fatalf("wrong AAD err = %v, want ErrSecretOpen", err)
	}
}

func TestSecretBoxRejectsWrongKey(t *testing.T) {
	enc1, _ := NewKeyEncryptionKey()
	enc2, _ := NewKeyEncryptionKey()
	b1, b2 := mustBox(t, enc1), mustBox(t, enc2)
	aad := []byte("user-1")
	nonce, ct, err := b1.Seal([]byte("value"), aad)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if _, err := b2.Open(nonce, ct, aad); !errors.Is(err, ErrSecretOpen) {
		t.Fatalf("wrong-key Open err = %v, want ErrSecretOpen", err)
	}
}

func TestSecretBoxNonceIsFresh(t *testing.T) {
	enc, _ := NewKeyEncryptionKey()
	b := mustBox(t, enc)
	n1, _, _ := b.Seal([]byte("same"), []byte("a"))
	n2, _, _ := b.Seal([]byte("same"), []byte("a"))
	if string(n1) == string(n2) {
		t.Fatal("two seals reused a nonce")
	}
}

func TestNewSecretBoxRejectsBadKeys(t *testing.T) {
	cases := map[string]string{
		"empty":      "",
		"not base64": "not-base64!!",
		"too short":  base64.StdEncoding.EncodeToString(make([]byte, 16)),
		"too long":   base64.StdEncoding.EncodeToString(make([]byte, 33)),
	}
	for name, encoded := range cases {
		if _, err := NewSecretBox(encoded); err == nil {
			t.Errorf("%s: NewSecretBox accepted an invalid key", name)
		}
	}
}

func TestNewSecretBoxAcceptsRawURLEncoding(t *testing.T) {
	enc, _ := NewKeyEncryptionKey()
	raw, _ := base64.StdEncoding.DecodeString(enc)
	if _, err := NewSecretBox(base64.RawURLEncoding.EncodeToString(raw)); err != nil {
		t.Fatalf("RawURLEncoding rejected: %v", err)
	}
}
