package auth

// Per-user provider credentials (BYOK). The key is sealed before it reaches
// this layer, so nothing here can accidentally persist or return plaintext:
// callers pass ciphertext in and get ciphertext out.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// UserAPIKey is one sealed credential row. The plaintext is never a field on
// this type; only the caller holding a SecretBox can open Ciphertext.
type UserAPIKey struct {
	UserID     uuid.UUID
	KeyVersion uint16
	Nonce      []byte
	Ciphertext []byte
	Last4      string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// APIKeyMeta is the browser-safe summary: no ciphertext, no nonce.
type APIKeyMeta struct {
	HasKey    bool
	Last4     string
	UpdatedAt time.Time
}

// Last4Of returns the trailing four characters of a key for display. Keys
// shorter than four characters return "" rather than a short secret.
func Last4Of(apiKey string) string {
	if len(apiKey) < 4 {
		return ""
	}
	return apiKey[len(apiKey)-4:]
}

// SetUserAPIKey inserts or replaces the caller's sealed key. AAD is the user
// id, matching what GetUserAPIKey passes to Open.
func (s *Store) SetUserAPIKey(ctx context.Context, userID uuid.UUID, keyVersion uint16, nonce, ciphertext []byte, last4 string) (*APIKeyMeta, error) {
	var out APIKeyMeta
	var updated time.Time
	err := s.pool.QueryRow(ctx,
		`insert into user_api_keys (user_id, key_version, nonce, ciphertext, last4, updated_at)
		 values ($1, $2, $3, $4, $5, now())
		 on conflict (user_id) do update set
		   key_version=excluded.key_version, nonce=excluded.nonce,
		   ciphertext=excluded.ciphertext, last4=excluded.last4, updated_at=now()
		 returning last4, updated_at`,
		userID.String(), int16(keyVersion), nonce, ciphertext, last4).
		Scan(&out.Last4, &updated)
	if err != nil {
		return nil, fmt.Errorf("auth: set user api key: %w", err)
	}
	out.HasKey = true
	out.UpdatedAt = updated
	return &out, nil
}

// GetUserAPIKey returns the sealed row. Missing rows read as ErrNotFound so
// the caller can distinguish "no key yet" from an unreadable one.
func (s *Store) GetUserAPIKey(ctx context.Context, userID uuid.UUID) (*UserAPIKey, error) {
	var k UserAPIKey
	var version int16
	err := s.pool.QueryRow(ctx,
		`select user_id, key_version, nonce, ciphertext, last4, created_at, updated_at
		 from user_api_keys where user_id=$1`, userID.String()).
		Scan(&k.UserID, &version, &k.Nonce, &k.Ciphertext, &k.Last4, &k.CreatedAt, &k.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("auth: get user api key: %w", err)
	}
	k.KeyVersion = uint16(version)
	return &k, nil
}

// GetUserAPIKeyMeta returns the display summary without touching ciphertext.
func (s *Store) GetUserAPIKeyMeta(ctx context.Context, userID uuid.UUID) (*APIKeyMeta, error) {
	var out APIKeyMeta
	err := s.pool.QueryRow(ctx,
		`select last4, updated_at from user_api_keys where user_id=$1`, userID.String()).
		Scan(&out.Last4, &out.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &APIKeyMeta{}, nil
		}
		return nil, fmt.Errorf("auth: get user api key meta: %w", err)
	}
	out.HasKey = true
	return &out, nil
}

// DeleteUserAPIKey removes the caller's key. Deleting nothing is not an error:
// "remove" is idempotent from the user's point of view.
func (s *Store) DeleteUserAPIKey(ctx context.Context, userID uuid.UUID) error {
	if _, err := s.pool.Exec(ctx, `delete from user_api_keys where user_id=$1`, userID.String()); err != nil {
		return fmt.Errorf("auth: delete user api key: %w", err)
	}
	return nil
}

// ValidateAPIKeyFormat is the cheap server-side gate before sealing. It accepts
// a plausible provider key (printable, no whitespace, bounded length) and
// rejects obvious junk. It deliberately does not call the provider: a wrong
// key surfaces on the first call as upstream_invalid_key, which spends the
// user's own quota rather than platform quota.
func ValidateAPIKeyFormat(apiKey string) error {
	if len(apiKey) < 20 || len(apiKey) > 200 {
		return ErrInvalidAPIKey
	}
	for i := 0; i < len(apiKey); i++ {
		c := apiKey[i]
		if c <= ' ' || c > '~' {
			return ErrInvalidAPIKey
		}
	}
	return nil
}

// ErrInvalidAPIKey reports a key that failed the format gate.
var ErrInvalidAPIKey = errors.New("auth: invalid api key format")
