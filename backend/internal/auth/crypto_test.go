package auth

import (
	"bytes"
	"strings"
	"testing"
)

func TestHashPasswordRoundTrip(t *testing.T) {
	h, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Fatalf("params: %s", h)
	}
	if !VerifyPassword(h, "correct horse battery") {
		t.Fatal("valid password rejected")
	}
	if VerifyPassword(h, "wrong") {
		t.Fatal("wrong password accepted")
	}
}

func TestNormalizeText(t *testing.T) {
	// " café " and "cafe\u0301" normalize to the same NFC, trimmed value.
	a := NormalizeText(" café ")
	b := NormalizeText("café")
	if a != "caf\u00e9" {
		t.Fatalf("NormalizeText(%q) = %q, want %q", " café ", a, "caf\u00e9")
	}
	if b != "caf\u00e9" {
		t.Fatalf("NormalizeText(%q) = %q, want %q", "café", b, "caf\u00e9")
	}
	if a != b {
		t.Fatalf("normalized forms differ: %q vs %q", a, b)
	}
}

func TestVerifyPasswordRejectsMalformed(t *testing.T) {
	for _, bad := range []string{
		"",
		"not-a-hash",
		"$argon2id$v=19$m=65536,t=0,p=2$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=65536,t=3,p=0$c2FsdA$aGFzaA",
	} {
		if VerifyPassword(bad, "password") {
			t.Fatalf("accepted malformed hash %q", bad)
		}
	}
}

func TestSessionTokenIs256BitAndHashed(t *testing.T) {
	raw, hash, _ := NewSessionToken()
	if len(raw) < 43 || len(hash) != 32 {
		t.Fatal("token sizes")
	}
	if !bytes.Equal(hash, HashToken(raw)) {
		t.Fatal("hash mismatch")
	}
	raw2, _, _ := NewSessionToken()
	if raw == raw2 {
		t.Fatal("tokens repeat")
	}
}
