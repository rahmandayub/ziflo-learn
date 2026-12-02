package main

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"ziflo/backend/internal/auth"
)

func userIDOfStore(t *testing.T, store *auth.Store, email string) uuid.UUID {
	t.Helper()
	u, err := store.GetUserByEmail(context.Background(), email)
	if err != nil {
		t.Fatalf("GetUserByEmail %s: %v", email, err)
	}
	return u.ID
}

// resetTokenFromLink pulls the token out of a mailed reset link.
func resetTokenFromLink(t *testing.T, text string) string {
	t.Helper()
	const marker = "/reset-password?token="
	idx := strings.Index(text, marker)
	if idx < 0 {
		t.Fatalf("email body has no reset link:\n%s", text)
	}
	rest := text[idx+len(marker):]
	if end := strings.IndexAny(rest, " \r\n\t"); end >= 0 {
		rest = rest[:end]
	}
	return rest
}

// Asking for a reset must answer identically whether or not the address has an
// account, and must mail a link only when it does. Any difference is a free
// account-enumeration oracle.
func TestForgotPasswordDoesNotRevealAccounts(t *testing.T) {
	_, h, mailer := authTestSetupWithMailer(t)
	email := "forgot-known@example.com"
	if rr := doAuthRequest(t, h, http.MethodPost, "/auth/register", registerBody(email), nil, true); rr.Code != http.StatusCreated {
		t.Fatalf("register status = %d", rr.Code)
	}
	mailer.next(t) // the signup verification email

	known := doAuthRequest(t, h, http.MethodPost, "/auth/password/forgot", `{"email":"`+email+`"}`, nil, true)
	unknown := doAuthRequest(t, h, http.MethodPost, "/auth/password/forgot", `{"email":"nobody-here@example.com"}`, nil, true)
	if known.Code != http.StatusAccepted || unknown.Code != http.StatusAccepted {
		t.Fatalf("forgot status known=%d unknown=%d, want 202 for both", known.Code, unknown.Code)
	}
	if known.Body.String() != unknown.Body.String() {
		t.Fatalf("responses differ: known=%q unknown=%q", known.Body.String(), unknown.Body.String())
	}

	msg := mailer.next(t)
	if msg.To != email {
		t.Fatalf("reset email sent to %q, want %q", msg.To, email)
	}
	if !strings.Contains(msg.Text, "/reset-password?token=") {
		t.Fatalf("reset email has no link:\n%s", msg.Text)
	}
	select {
	case extra := <-mailer.ch:
		t.Fatalf("a reset email went out for an unknown address: %q", extra.To)
	default:
	}
}

// The reset itself: new password works, the old one does not, every previous
// session is dead, and the browser is signed in with a fresh one.
func TestResetPasswordReplacesCredentialsAndSessions(t *testing.T) {
	store, h, mailer := authTestSetupWithMailer(t)
	email := "reset-flow@example.com"
	reg := doAuthRequest(t, h, http.MethodPost, "/auth/register", registerBody(email), nil, true)
	if reg.Code != http.StatusCreated {
		t.Fatalf("register status = %d", reg.Code)
	}
	oldCookie := sessionCookieFrom(t, reg)
	mailer.next(t)

	if rr := doAuthRequest(t, h, http.MethodPost, "/auth/password/forgot", `{"email":"`+email+`"}`, nil, true); rr.Code != http.StatusAccepted {
		t.Fatalf("forgot status = %d", rr.Code)
	}
	token := resetTokenFromLink(t, mailer.next(t).Text)

	reset := doAuthRequest(t, h, http.MethodPost, "/auth/password/reset",
		`{"token":"`+token+`","password":"a much better password"}`, nil, true)
	if reset.Code != http.StatusOK {
		t.Fatalf("reset status = %d (body %s)", reset.Code, reset.Body.String())
	}
	newCookie := sessionCookieFrom(t, reset)

	// The session that existed before the reset is gone.
	if me := doAuthRequest(t, h, http.MethodGet, "/auth/me", "", oldCookie, false); me.Code != http.StatusUnauthorized {
		t.Fatalf("pre-reset session status = %d, want 401", me.Code)
	}
	if me := doAuthRequest(t, h, http.MethodGet, "/auth/me", "", newCookie, false); me.Code != http.StatusOK {
		t.Fatalf("post-reset session status = %d, want 200", me.Code)
	}

	oldLogin := doAuthRequest(t, h, http.MethodPost, "/auth/login", `{"email":"`+email+`","password":"correct horse battery"}`, nil, true)
	if oldLogin.Code != http.StatusUnauthorized {
		t.Fatalf("old password login = %d, want 401", oldLogin.Code)
	}
	newLogin := doAuthRequest(t, h, http.MethodPost, "/auth/login", `{"email":"`+email+`","password":"a much better password"}`, nil, true)
	if newLogin.Code != http.StatusOK {
		t.Fatalf("new password login = %d, want 200", newLogin.Code)
	}

	// The reset proves the mailbox, so the account is verified now.
	user, err := store.GetUserByEmail(context.Background(), email)
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	if !user.EmailVerified {
		t.Fatal("a completed reset must count as email verification")
	}

	// The link is single use.
	replay := doAuthRequest(t, h, http.MethodPost, "/auth/password/reset",
		`{"token":"`+token+`","password":"yet another password"}`, nil, true)
	if replay.Code != http.StatusBadRequest {
		t.Fatalf("replayed reset = %d, want 400", replay.Code)
	}
}

// A bad token and a short password must both fail without touching the stored
// credential, and must not reveal which of the two was wrong.
func TestResetPasswordRejectsBadTokenAndWeakPassword(t *testing.T) {
	store, h, _ := authTestSetupWithMailer(t)
	email := "reset-bad@example.com"
	if rr := doAuthRequest(t, h, http.MethodPost, "/auth/register", registerBody(email), nil, true); rr.Code != http.StatusCreated {
		t.Fatalf("register status = %d", rr.Code)
	}
	before, err := store.GetPasswordHash(context.Background(), userIDOfStore(t, store, email))
	if err != nil {
		t.Fatalf("GetPasswordHash: %v", err)
	}

	if rr := doAuthRequest(t, h, http.MethodPost, "/auth/password/reset",
		`{"token":"nope","password":"a much better password"}`, nil, true); rr.Code != http.StatusBadRequest {
		t.Fatalf("bad token status = %d, want 400", rr.Code)
	}
	weak := doAuthRequest(t, h, http.MethodPost, "/auth/password/reset",
		`{"token":"nope","password":"short"}`, nil, true)
	if weak.Code != http.StatusBadRequest || errorCode(t, weak) != "validation_failed" {
		t.Fatalf("weak password = %d %q, want 400 validation_failed", weak.Code, errorCode(t, weak))
	}

	after, err := store.GetPasswordHash(context.Background(), userIDOfStore(t, store, email))
	if err != nil {
		t.Fatalf("GetPasswordHash: %v", err)
	}
	if after != before {
		t.Fatal("a failed reset changed the stored password")
	}
}

// Changing a password while signed in requires the current one: a borrowed
// browser must not be enough to lock the owner out.
func TestChangePasswordRequiresCurrentPassword(t *testing.T) {
	_, h, mailer := authTestSetupWithMailer(t)
	email := "change-pw@example.com"
	reg := doAuthRequest(t, h, http.MethodPost, "/auth/register", registerBody(email), nil, true)
	if reg.Code != http.StatusCreated {
		t.Fatalf("register status = %d", reg.Code)
	}
	cookie := sessionCookieFrom(t, reg)
	mailer.next(t)

	wrong := doAuthRequest(t, h, http.MethodPost, "/auth/password/change",
		`{"current_password":"not the password","new_password":"a much better password"}`, cookie, true)
	if wrong.Code != http.StatusUnauthorized || errorCode(t, wrong) != "invalid_credentials" {
		t.Fatalf("wrong current password = %d %q, want 401 invalid_credentials", wrong.Code, errorCode(t, wrong))
	}

	ok := doAuthRequest(t, h, http.MethodPost, "/auth/password/change",
		`{"current_password":"correct horse battery","new_password":"a much better password"}`, cookie, true)
	if ok.Code != http.StatusOK {
		t.Fatalf("change status = %d (body %s)", ok.Code, ok.Body.String())
	}
	// The old cookie is dead; the response carries a fresh session.
	if me := doAuthRequest(t, h, http.MethodGet, "/auth/me", "", cookie, false); me.Code != http.StatusUnauthorized {
		t.Fatalf("old session after change = %d, want 401", me.Code)
	}
	if me := doAuthRequest(t, h, http.MethodGet, "/auth/me", "", sessionCookieFrom(t, ok), false); me.Code != http.StatusOK {
		t.Fatalf("new session after change = %d, want 200", me.Code)
	}
}

// One address must not be a mail cannon: the per-address budget is what stops a
// loop from filling someone's inbox.
func TestForgotPasswordIsRateLimitedPerAddress(t *testing.T) {
	_, h, mailer := authTestSetupWithMailer(t)
	email := "forgot-flood@example.com"
	if rr := doAuthRequest(t, h, http.MethodPost, "/auth/register", registerBody(email), nil, true); rr.Code != http.StatusCreated {
		t.Fatalf("register status = %d", rr.Code)
	}
	mailer.next(t)

	limited := false
	for i := 0; i < 6; i++ {
		rr := doAuthRequest(t, h, http.MethodPost, "/auth/password/forgot", `{"email":"`+email+`"}`, nil, true)
		if rr.Code == http.StatusTooManyRequests {
			limited = true
			break
		}
		if rr.Code != http.StatusAccepted {
			t.Fatalf("attempt %d status = %d, want 202 or 429", i, rr.Code)
		}
	}
	if !limited {
		t.Fatal("repeated forgot requests for one address were never rate limited")
	}
}
