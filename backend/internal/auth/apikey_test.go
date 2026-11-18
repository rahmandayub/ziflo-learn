package auth

import (
	"context"
	"errors"
	"testing"
)

func TestUserAPIKeyRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	u := testUser(t, s, ctx)

	enc, err := NewKeyEncryptionKey()
	if err != nil {
		t.Fatalf("NewKeyEncryptionKey: %v", err)
	}
	box, err := NewSecretBox(enc)
	if err != nil {
		t.Fatalf("NewSecretBox: %v", err)
	}
	plaintext := "AIzaTestKeyForRoundTripOnly123456"
	nonce, ct, err := box.Seal([]byte(plaintext), []byte(u.ID.String()))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	meta, err := s.SetUserAPIKey(ctx, u.ID, box.Version(), nonce, ct, Last4Of(plaintext))
	if err != nil {
		t.Fatalf("SetUserAPIKey: %v", err)
	}
	if !meta.HasKey || meta.Last4 != "3456" {
		t.Fatalf("meta = %+v", meta)
	}

	row, err := s.GetUserAPIKey(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetUserAPIKey: %v", err)
	}
	got, err := box.Open(row.Nonce, row.Ciphertext, []byte(u.ID.String()))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if string(got) != plaintext {
		t.Fatalf("round trip = %q", got)
	}
	if string(row.Ciphertext) == plaintext {
		t.Fatal("ciphertext equals plaintext at rest")
	}
}

func TestUserAPIKeyMissingReadsNotFound(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	u := testUser(t, s, ctx)
	if _, err := s.GetUserAPIKey(ctx, u.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetUserAPIKey err = %v, want ErrNotFound", err)
	}
	meta, err := s.GetUserAPIKeyMeta(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetUserAPIKeyMeta: %v", err)
	}
	if meta.HasKey {
		t.Fatal("meta.HasKey = true for a user with no key")
	}
}

func TestUserAPIKeyUpsertReplaces(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	u := testUser(t, s, ctx)
	nonce := make([]byte, SecretNonceBytes)
	ct := []byte("0123456789abcdef")
	if _, err := s.SetUserAPIKey(ctx, u.ID, 1, nonce, ct, "aaaa"); err != nil {
		t.Fatalf("SetUserAPIKey: %v", err)
	}
	if _, err := s.SetUserAPIKey(ctx, u.ID, 1, nonce, append(ct, 1), "bbbb"); err != nil {
		t.Fatalf("SetUserAPIKey replace: %v", err)
	}
	meta, err := s.GetUserAPIKeyMeta(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetUserAPIKeyMeta: %v", err)
	}
	if meta.Last4 != "bbbb" {
		t.Fatalf("last4 = %q, want bbbb", meta.Last4)
	}
}

func TestDeleteUserAPIKeyIsIdempotent(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	u := testUser(t, s, ctx)
	if err := s.DeleteUserAPIKey(ctx, u.ID); err != nil {
		t.Fatalf("delete on empty: %v", err)
	}
	nonce := make([]byte, SecretNonceBytes)
	if _, err := s.SetUserAPIKey(ctx, u.ID, 1, nonce, []byte("0123456789abcdef"), "cccc"); err != nil {
		t.Fatalf("SetUserAPIKey: %v", err)
	}
	if err := s.DeleteUserAPIKey(ctx, u.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	meta, err := s.GetUserAPIKeyMeta(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetUserAPIKeyMeta: %v", err)
	}
	if meta.HasKey {
		t.Fatal("key survived delete")
	}
}

func TestAccountDeleteCascadesKey(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	u := testUser(t, s, ctx)
	nonce := make([]byte, SecretNonceBytes)
	if _, err := s.SetUserAPIKey(ctx, u.ID, 1, nonce, []byte("0123456789abcdef"), "dddd"); err != nil {
		t.Fatalf("SetUserAPIKey: %v", err)
	}
	if err := s.DeleteUser(ctx, u.ID); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	if _, err := s.GetUserAPIKey(ctx, u.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("key row survived account delete: %v", err)
	}
}

func TestValidateAPIKeyFormat(t *testing.T) {
	good := "AIzaSyA1234567890abcdefghijklmnopqrstu"
	if err := ValidateAPIKeyFormat(good); err != nil {
		t.Fatalf("valid key rejected: %v", err)
	}
	for name, bad := range map[string]string{
		"short":      "AIza123",
		"empty":      "",
		"whitespace": "AIzaSyA1234567890abc defghijklmnop",
		"newline":    "AIzaSyA1234567890abcdefghijklmnopqrstu\n",
		"too long":   good + good + good + good + good + good + good + good,
	} {
		if err := ValidateAPIKeyFormat(bad); !errors.Is(err, ErrInvalidAPIKey) {
			t.Errorf("%s: err = %v, want ErrInvalidAPIKey", name, err)
		}
	}
}

func TestLast4Of(t *testing.T) {
	if got := Last4Of("abcdefgh"); got != "efgh" {
		t.Fatalf("Last4Of = %q", got)
	}
	if got := Last4Of("abc"); got != "" {
		t.Fatalf("Last4Of short = %q, want empty", got)
	}
}
