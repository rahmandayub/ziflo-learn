package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A reset token must actually reset: new hash stored, every other session
// revoked, and the mailbox treated as proven (the same click that proves it).
func TestPasswordResetTokenSetsPasswordAndRevokesSessions(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	u := testUser(t, s, ctx)
	now := time.Now().UTC()

	phone, _, err := s.CreateSession(ctx, u.ID, now)
	if err != nil {
		t.Fatalf("CreateSession phone: %v", err)
	}
	laptop, _, err := s.CreateSession(ctx, u.ID, now)
	if err != nil {
		t.Fatalf("CreateSession laptop: %v", err)
	}

	raw, err := s.IssuePasswordResetToken(ctx, u.ID, time.Hour, now)
	if err != nil {
		t.Fatalf("IssuePasswordResetToken: %v", err)
	}
	userID, err := s.ConsumePasswordResetToken(ctx, raw, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("ConsumePasswordResetToken: %v", err)
	}
	if userID != u.ID {
		t.Fatalf("consumed token for %v, want %v", userID, u.ID)
	}

	newHash, err := HashPassword("brand new password value")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if err := s.SetPasswordAndRevokeSessions(ctx, u.ID, newHash, now.Add(2*time.Minute)); err != nil {
		t.Fatalf("SetPasswordAndRevokeSessions: %v", err)
	}

	stored, err := s.GetPasswordHash(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetPasswordHash: %v", err)
	}
	if !VerifyPassword(stored, "brand new password value") {
		t.Fatal("the new password does not verify against the stored hash")
	}
	if VerifyPassword(stored, "correct horse battery staple") {
		t.Fatal("the old password still verifies after a reset")
	}

	for name, token := range map[string]string{"phone": phone, "laptop": laptop} {
		if _, err := s.LookupSession(ctx, token, now); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s session after reset = %v, want ErrNotFound", name, err)
		}
	}

	fresh, err := s.GetUserByID(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if !fresh.EmailVerified {
		t.Fatal("opening a reset link proves the mailbox, so the email must read as verified")
	}
}

// Purposes must not be interchangeable: a signup verification link is not a
// password reset, or a stolen verification email would hand over the account.
func TestTokenPurposesAreNotInterchangeable(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	u := testUser(t, s, ctx)
	now := time.Now().UTC()

	verifyToken, err := s.IssueEmailToken(ctx, u.ID, time.Hour, now)
	if err != nil {
		t.Fatalf("IssueEmailToken: %v", err)
	}
	if _, err := s.ConsumePasswordResetToken(ctx, verifyToken, now); !errors.Is(err, ErrEmailTokenInvalid) {
		t.Fatalf("verification token as reset = %v, want ErrEmailTokenInvalid", err)
	}

	resetToken, err := s.IssuePasswordResetToken(ctx, u.ID, time.Hour, now)
	if err != nil {
		t.Fatalf("IssuePasswordResetToken: %v", err)
	}
	if _, err := s.ConsumeEmailToken(ctx, resetToken, now); !errors.Is(err, ErrEmailTokenInvalid) {
		t.Fatalf("reset token as verification = %v, want ErrEmailTokenInvalid", err)
	}
}

// An expired reset token must leave the password alone.
func TestPasswordResetTokenExpires(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	u := testUser(t, s, ctx)
	now := time.Now().UTC()

	raw, err := s.IssuePasswordResetToken(ctx, u.ID, time.Hour, now)
	if err != nil {
		t.Fatalf("IssuePasswordResetToken: %v", err)
	}
	if _, err := s.ConsumePasswordResetToken(ctx, raw, now.Add(2*time.Hour)); !errors.Is(err, ErrEmailTokenInvalid) {
		t.Fatalf("expired reset token = %v, want ErrEmailTokenInvalid", err)
	}
	stored, err := s.GetPasswordHash(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetPasswordHash: %v", err)
	}
	if !VerifyPassword(stored, "correct horse battery staple") {
		t.Fatal("an expired reset token changed the password")
	}
}

// Issuing a reset must not disturb a pending verification token and vice versa:
// a user who asks for a reset while a signup link is still unopened should not
// find the older link dead for no reason. (Re-issue within one purpose replaces
// the older token; across purposes both stay valid.)
func TestPasswordResetTokenDoesNotSupersedeVerification(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	u := testUser(t, s, ctx)
	now := time.Now().UTC()

	verifyToken, err := s.IssueEmailToken(ctx, u.ID, time.Hour, now)
	if err != nil {
		t.Fatalf("IssueEmailToken: %v", err)
	}
	if _, err := s.IssuePasswordResetToken(ctx, u.ID, time.Hour, now); err != nil {
		t.Fatalf("IssuePasswordResetToken: %v", err)
	}
	if _, err := s.ConsumeEmailToken(ctx, verifyToken, now.Add(time.Minute)); err != nil {
		t.Fatalf("verification token after a reset issue: %v", err)
	}
}
