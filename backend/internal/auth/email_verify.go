package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Email verification (design §7). The raw token is a bearer capability that
// only ever exists inside the emailed URL; the database stores its SHA-256, so
// a dump cannot be turned back into a working link. Consuming is one statement
// (consume + mark verified) so a double click cannot half-apply and two racing
// clicks cannot both succeed.

// ErrEmailTokenInvalid covers unknown, expired, superseded, and already-used
// tokens. One error on purpose: telling them apart would let anyone probe
// which tokens ever existed.
var ErrEmailTokenInvalid = errors.New("auth: email token invalid")

// emailTokenBytes is the raw entropy of a verification token (256 bits).
const emailTokenBytes = 32

// GenerateEmailToken returns a fresh URL-safe raw token and nothing else: the
// caller puts it in the link, the store keeps only its hash.
func GenerateEmailToken() (string, error) {
	buf := make([]byte, emailTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("auth: generate email token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// hashEmailToken is the at-rest form of a raw token (32 bytes).
func hashEmailToken(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

// IssueEmailToken mints a verification token for userID and returns the raw
// value. Any token previously issued to that user is purged in the same
// statement, so a resend invalidates the older link instead of widening the
// number of valid capabilities.
func (s *Store) IssueEmailToken(ctx context.Context, userID uuid.UUID, ttl time.Duration, now time.Time) (string, error) {
	raw, err := GenerateEmailToken()
	if err != nil {
		return "", err
	}
	if _, err := s.pool.Exec(ctx,
		`with purged as (delete from email_tokens where user_id=$1)
		 insert into email_tokens (user_id, token_hash, expires_at) values ($1, $2, $3)`,
		userID.String(), hashEmailToken(raw), now.Add(ttl)); err != nil {
		return "", fmt.Errorf("auth: issue email token: %w", err)
	}
	return raw, nil
}

// ConsumeEmailToken marks the token used and verifies the owner's email in a
// single round trip, returning the verified user id. Unknown, expired, and
// replayed tokens all return ErrEmailTokenInvalid.
func (s *Store) ConsumeEmailToken(ctx context.Context, raw string, now time.Time) (uuid.UUID, error) {
	if raw == "" {
		return uuid.Nil, ErrEmailTokenInvalid
	}
	var id string
	err := s.pool.QueryRow(ctx,
		`with consumed as (
		   update email_tokens set consumed_at=$2
		    where token_hash=$1 and consumed_at is null and expires_at > $2
		    returning user_id
		 )
		 update users set email_verified_at=coalesce(email_verified_at, $2)
		  where id in (select user_id from consumed)
		  returning id`,
		hashEmailToken(raw), now).Scan(&id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, ErrEmailTokenInvalid
		}
		return uuid.Nil, fmt.Errorf("auth: consume email token: %w", err)
	}
	userID, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, fmt.Errorf("auth: parse verified user id: %w", err)
	}
	return userID, nil
}
