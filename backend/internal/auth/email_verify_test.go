package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A verification token is a bearer capability, so it must be single use: the
// first consume verifies the email, and replaying the same raw value (an
// email archived, forwarded, or read from a shared inbox) must fail.
func TestEmailTokenIsSingleUseAndVerifies(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	u := testUser(t, s, ctx)
	now := time.Now().UTC()

	if u.EmailVerified {
		t.Fatal("a freshly registered password user must start unverified")
	}

	raw, err := s.IssueEmailToken(ctx, u.ID, time.Hour, now)
	if err != nil {
		t.Fatalf("IssueEmailToken: %v", err)
	}
	userID, err := s.ConsumeEmailToken(ctx, raw, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("ConsumeEmailToken: %v", err)
	}
	if userID != u.ID {
		t.Fatalf("ConsumeEmailToken returned user %v, want %v", userID, u.ID)
	}

	fresh, err := s.GetUserByID(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if !fresh.EmailVerified {
		t.Fatal("consuming a token must set email_verified_at")
	}

	if _, err := s.ConsumeEmailToken(ctx, raw, now.Add(2*time.Minute)); !errors.Is(err, ErrEmailTokenInvalid) {
		t.Fatalf("replay error = %v, want ErrEmailTokenInvalid", err)
	}
}

// An expired token must be indistinguishable from an unknown one: a distinct
// error would tell an attacker the difference between "wrong" and "too late".
func TestEmailTokenExpiredAndUnknownAreInvalid(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	u := testUser(t, s, ctx)
	now := time.Now().UTC()

	raw, err := s.IssueEmailToken(ctx, u.ID, time.Hour, now)
	if err != nil {
		t.Fatalf("IssueEmailToken: %v", err)
	}
	if _, err := s.ConsumeEmailToken(ctx, raw, now.Add(2*time.Hour)); !errors.Is(err, ErrEmailTokenInvalid) {
		t.Fatalf("expired error = %v, want ErrEmailTokenInvalid", err)
	}
	if _, err := s.ConsumeEmailToken(ctx, "not-a-real-token", now); !errors.Is(err, ErrEmailTokenInvalid) {
		t.Fatalf("unknown error = %v, want ErrEmailTokenInvalid", err)
	}

	fresh, err := s.GetUserByID(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if fresh.EmailVerified {
		t.Fatal("an expired or unknown token must not verify the email")
	}
}

// Verification links are delivered to a mailbox, so an older one must keep
// working: two emails from the same sender land in one thread, and clicking the
// older one was a real, silent failure ("the link does nothing"). A reset token
// is different — a password reset link that keeps working after the user asked
// for a fresh one is a capability nobody asked for.
func TestVerificationReissueKeepsOlderLinkButResetSupersedes(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	u := testUser(t, s, ctx)
	now := time.Now().UTC()

	first, err := s.IssueEmailToken(ctx, u.ID, time.Hour, now)
	if err != nil {
		t.Fatalf("IssueEmailToken first: %v", err)
	}
	second, err := s.IssueEmailToken(ctx, u.ID, time.Hour, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("IssueEmailToken second: %v", err)
	}
	if first == second {
		t.Fatal("each issue must mint a new raw token")
	}
	// The older verification link still works, and so does the newer one.
	if _, err := s.ConsumeEmailToken(ctx, first, now.Add(2*time.Minute)); err != nil {
		t.Fatalf("older verification link after a resend: %v", err)
	}
	if _, err := s.ConsumeEmailToken(ctx, second, now.Add(3*time.Minute)); err != nil {
		t.Fatalf("newer verification link: %v", err)
	}

	// Reset tokens are the opposite: asking again kills the previous link.
	resetFirst, err := s.IssuePasswordResetToken(ctx, u.ID, time.Hour, now.Add(4*time.Minute))
	if err != nil {
		t.Fatalf("IssuePasswordResetToken first: %v", err)
	}
	resetSecond, err := s.IssuePasswordResetToken(ctx, u.ID, time.Hour, now.Add(5*time.Minute))
	if err != nil {
		t.Fatalf("IssuePasswordResetToken second: %v", err)
	}
	if _, err := s.ConsumePasswordResetToken(ctx, resetFirst, now.Add(6*time.Minute)); !errors.Is(err, ErrEmailTokenInvalid) {
		t.Fatalf("superseded reset token = %v, want ErrEmailTokenInvalid", err)
	}
	if _, err := s.ConsumePasswordResetToken(ctx, resetSecond, now.Add(6*time.Minute)); err != nil {
		t.Fatalf("newest reset token: %v", err)
	}
}

// The raw token is the capability in a URL, so it must carry 256 bits of
// randomness in a URL-safe form; the DB only ever sees its SHA-256.
func TestEmailTokenRawIsUnguessable(t *testing.T) {
	first, err := GenerateEmailToken()
	if err != nil {
		t.Fatalf("GenerateEmailToken: %v", err)
	}
	second, err := GenerateEmailToken()
	if err != nil {
		t.Fatalf("GenerateEmailToken: %v", err)
	}
	if first == second {
		t.Fatal("two calls returned the same token")
	}
	if len(first) != 43 {
		t.Fatalf("raw token length = %d, want 43 (32 bytes base64url, unpadded)", len(first))
	}
	for _, r := range first {
		urlSafe := r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_'
		if !urlSafe {
			t.Fatalf("raw token contains %q, which is not URL-safe", r)
		}
	}
	if got := len(hashEmailToken(first)); got != 32 {
		t.Fatalf("hash length = %d, want 32", got)
	}
}

// Unverified accounts must not lock an email out. If someone registers with a
// mailbox they do not own, the real owner can register again: the unverified
// row (and every session and token hanging off it) is replaced. A verified
// account is never displaced, so this cannot be used to hijack anyone.
func TestRegisterReplacesUnverifiedAccount(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	now := time.Now().UTC()

	firstHash, err := HashPassword("attacker password one")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	first, err := s.CreateUser(ctx, "squatter@example.com", firstHash, "First")
	if err != nil {
		t.Fatalf("CreateUser first: %v", err)
	}
	sessionRaw, _, err := s.CreateSession(ctx, first.ID, now)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	token, err := s.IssueEmailToken(ctx, first.ID, time.Hour, now)
	if err != nil {
		t.Fatalf("IssueEmailToken: %v", err)
	}

	secondHash, err := HashPassword("real owner password")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	// A double submit must not replace the account it just created: the second
	// request would kill the first response's session and log the user out.
	if _, err := s.CreateUser(ctx, "squatter@example.com", secondHash, "Owner"); !errors.Is(err, ErrDuplicateEmail) {
		t.Fatalf("immediate duplicate = %v, want ErrDuplicateEmail", err)
	}
	// Backdate past the grace window: this is a squat, not a retry.
	if _, err := s.pool.Exec(ctx,
		`update users set created_at = now() - interval '5 minutes' where id=$1`, first.ID.String()); err != nil {
		t.Fatalf("backdate: %v", err)
	}
	second, err := s.CreateUser(ctx, "squatter@example.com", secondHash, "Owner")
	if err != nil {
		t.Fatalf("CreateUser second: %v", err)
	}
	if second.ID == first.ID {
		t.Fatal("re-registration must create a new row, not reuse the unverified one")
	}
	if second.EmailVerified {
		t.Fatal("the replacement account must also start unverified")
	}
	if _, err := s.LookupSession(ctx, sessionRaw, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old session lookup = %v, want ErrNotFound", err)
	}
	if _, err := s.ConsumeEmailToken(ctx, token, now); !errors.Is(err, ErrEmailTokenInvalid) {
		t.Fatalf("old token = %v, want ErrEmailTokenInvalid", err)
	}

	// Once the real owner verifies, the email is theirs for good.
	if _, err := s.ConsumeEmailToken(ctx, mustIssueToken(t, s, second.ID, now), now); err != nil {
		t.Fatalf("verify replacement: %v", err)
	}
	if _, err := s.CreateUser(ctx, "squatter@example.com", secondHash, "Third"); !errors.Is(err, ErrDuplicateEmail) {
		t.Fatalf("create over verified account = %v, want ErrDuplicateEmail", err)
	}
}

func mustIssueToken(t *testing.T, s *Store, userID uuid.UUID, now time.Time) string {
	t.Helper()
	raw, err := s.IssueEmailToken(context.Background(), userID, time.Hour, now)
	if err != nil {
		t.Fatalf("IssueEmailToken: %v", err)
	}
	return raw
}
