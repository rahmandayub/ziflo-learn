package auth

// At-rest encryption for per-user provider credentials.
//
// Ziflo runs pure BYOK: each user supplies their own Gemini API key. The key
// must never be readable from the database dump, a backup, or a SQL console,
// so it is sealed with AES-256-GCM under a key-encryption key (KEK) that lives
// only in the process environment.
//
// Envelope choice: the KEK is versioned (KeyVersion) rather than re-encrypted
// in place, so one rotation does not require rewriting every row in a single
// transaction. A row records the version that sealed it; old rows stay
// readable under the old KEK until they are rewritten.
//
// AAD binds a ciphertext to its owner (the user id). A row copied to another
// account fails Open instead of decrypting under the wrong identity.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
)

// ErrSecretOpen reports a ciphertext that does not authenticate: tampering, a
// wrong KEK, or a row moved to a different owner. The cause is deliberately
// not distinguished, so a caller cannot probe which of the three happened.
var ErrSecretOpen = errors.New("auth: secret does not open")

// KeyEncryptionKeyBytes is the exact KEK size AES-256 requires.
const KeyEncryptionKeyBytes = 32

// SecretNonceBytes is the GCM nonce size; it is stored next to the ciphertext.
const SecretNonceBytes = 12

// CurrentKeyVersion is the version stamped on newly sealed values.
const CurrentKeyVersion uint16 = 1

// SecretBox seals and opens per-user credentials under one KEK.
type SecretBox struct {
	aead    cipher.AEAD
	version uint16
}

// NewSecretBox builds a box from a base64-encoded 32-byte key. It fails
// closed on anything else: a short key, a non-base64 value, or a trailing
// newline from a shell export are all startup errors, never a silent downgrade.
func NewSecretBox(encoded string) (*SecretBox, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		// Tolerate the raw-url variant too, so an operator who pasted a
		// URL-safe encoding is not blocked by punctuation alone.
		raw, err = base64.RawURLEncoding.DecodeString(encoded)
		if err != nil {
			return nil, fmt.Errorf("auth: ZIFLO_KEY_ENCRYPTION_KEY is not base64: %w", err)
		}
	}
	if len(raw) != KeyEncryptionKeyBytes {
		return nil, fmt.Errorf("auth: ZIFLO_KEY_ENCRYPTION_KEY must decode to %d bytes, got %d",
			KeyEncryptionKeyBytes, len(raw))
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, fmt.Errorf("auth: aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("auth: gcm: %w", err)
	}
	return &SecretBox{aead: aead, version: CurrentKeyVersion}, nil
}

// Version reports the version stamped on a value sealed by this box.
func (b *SecretBox) Version() uint16 { return b.version }

// Seal encrypts plaintext with a fresh random nonce and returns the nonce plus
// ciphertext. aad must be stable for the row (the user id) or the value will
// not open later.
func (b *SecretBox) Seal(plaintext, aad []byte) (nonce, ciphertext []byte, err error) {
	nonce = make([]byte, SecretNonceBytes)
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, fmt.Errorf("auth: secret nonce: %w", err)
	}
	return nonce, b.aead.Seal(nil, nonce, plaintext, aad), nil
}

// Open authenticates and decrypts a sealed value. A failure is always
// ErrSecretOpen, never the ciphertext or the underlying detail, because a
// caller may log this error.
func (b *SecretBox) Open(nonce, ciphertext, aad []byte) ([]byte, error) {
	if len(nonce) != SecretNonceBytes {
		return nil, ErrSecretOpen
	}
	plain, err := b.aead.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, ErrSecretOpen
	}
	return plain, nil
}

// ValidateKeyEncryptionKey is the startup check for a configured KEK. An empty
// value is allowed here and refused by config.Validate outside dev; a non-empty
// but malformed value is an error in every environment, because it would fail
// every decrypt later instead of at boot.
func ValidateKeyEncryptionKey(encoded string) error {
	if encoded == "" {
		return nil
	}
	_, err := NewSecretBox(encoded)
	return err
}

// NewKeyEncryptionKey mints a random KEK and returns it base64-encoded, ready
// to paste into an environment file. Used by `make keygen` and the staging
// runbook; never called by the server itself.
func NewKeyEncryptionKey() (string, error) {
	raw := make([]byte, KeyEncryptionKeyBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("auth: key entropy: %w", err)
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}
