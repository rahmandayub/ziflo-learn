package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"ziflo/backend/internal/auth"
	"ziflo/backend/internal/mail"
)

// fakeMailer records what would have been sent and signals each message, so a
// test can wait for the (async) send instead of sleeping.
type fakeMailer struct {
	mu   sync.Mutex
	sent []mail.Message
	ch   chan mail.Message
	err  error
}

func newFakeMailer() *fakeMailer {
	return &fakeMailer{ch: make(chan mail.Message, 8)}
}

func (f *fakeMailer) Send(_ context.Context, m mail.Message) error {
	if f.err != nil {
		return f.err
	}
	f.mu.Lock()
	f.sent = append(f.sent, m)
	f.mu.Unlock()
	select {
	case f.ch <- m:
	default:
	}
	return nil
}

func (f *fakeMailer) next(t *testing.T) mail.Message {
	t.Helper()
	select {
	case m := <-f.ch:
		return m
	case <-time.After(3 * time.Second):
		t.Fatal("no verification email was sent")
		return mail.Message{}
	}
}

// authTestSetupWithMailer builds the real route table with a recording sender
// injected, which is how production wiring looks once SMTP is configured.
func authTestSetupWithMailer(t *testing.T) (*auth.Store, http.Handler, *fakeMailer) {
	t.Helper()
	store := authTestStore(t)
	cfg := testCfg()
	cfg.AllowedOrigins = []string{"https://ziflo.id"}
	h, deps := newHandlerWithDeps(cfg, nil, store)
	fm := newFakeMailer()
	deps.mailer = fm
	return store, h, fm
}

func registerBody(email string) string {
	return fmt.Sprintf(`{"email":%q,"password":"correct horse battery","name":"Learner"}`, email)
}

func tokenFromLink(t *testing.T, text string) string {
	t.Helper()
	idx := strings.Index(text, "/auth/verify-email?token=")
	if idx < 0 {
		t.Fatalf("email body has no verification link:\n%s", text)
	}
	rest := text[idx+len("/auth/verify-email?token="):]
	end := strings.IndexAny(rest, " \r\n\t")
	if end >= 0 {
		rest = rest[:end]
	}
	return rest
}

// The whole point of the feature: a new account is unverified, registering
// mails a link, and opening that link is what flips the flag.
func TestRegisterSendsVerificationLinkThatVerifiesAccount(t *testing.T) {
	store, h, mailer := authTestSetupWithMailer(t)
	email := "verify-flow@example.com"

	rr := doAuthRequest(t, h, http.MethodPost, "/auth/register", registerBody(email), nil, true)
	if rr.Code != http.StatusCreated {
		t.Fatalf("register status = %d, want 201 (body %s)", rr.Code, rr.Body.String())
	}
	cookie := sessionCookieFrom(t, rr)

	msg := mailer.next(t)
	if msg.To != email {
		t.Fatalf("email sent to %q, want %q", msg.To, email)
	}
	if !strings.Contains(msg.Text, "https://ziflo.id/auth/verify-email?token=") {
		t.Fatalf("email has no absolute verification link:\n%s", msg.Text)
	}
	if strings.Contains(msg.Text, "{token}") || strings.Contains(msg.Text, "{email}") {
		t.Fatalf("email placeholders were not filled:\n%s", msg.Text)
	}
	token := tokenFromLink(t, msg.Text)

	me := doAuthRequest(t, h, http.MethodGet, "/auth/me", "", cookie, false)
	if !strings.Contains(me.Body.String(), `"email_verified":false`) {
		t.Fatalf("fresh account must report email_verified=false, got %s", me.Body.String())
	}

	verify := doAuthRequest(t, h, http.MethodGet, "/auth/verify-email?token="+token, "", nil, false)
	if verify.Code != http.StatusSeeOther {
		t.Fatalf("verify status = %d, want 303", verify.Code)
	}
	if loc := verify.Header().Get("Location"); loc != "/app?verified=1" {
		t.Fatalf("verify redirect = %q, want /app?verified=1", loc)
	}

	user, err := store.GetUserByEmail(context.Background(), email)
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	if !user.EmailVerified {
		t.Fatal("clicking the link must verify the account")
	}

	me = doAuthRequest(t, h, http.MethodGet, "/auth/me", "", cookie, false)
	if !strings.Contains(me.Body.String(), `"email_verified":true`) {
		t.Fatalf("verified account must report email_verified=true, got %s", me.Body.String())
	}
}

// A bad or replayed token must not verify anything, and the answer must not
// say which of "unknown", "expired", or "already used" it was.
func TestVerifyEmailRejectsBadToken(t *testing.T) {
	store, h, mailer := authTestSetupWithMailer(t)
	email := "bad-token@example.com"
	rr := doAuthRequest(t, h, http.MethodPost, "/auth/register", registerBody(email), nil, true)
	if rr.Code != http.StatusCreated {
		t.Fatalf("register status = %d", rr.Code)
	}
	token := tokenFromLink(t, mailer.next(t).Text)

	bad := doAuthRequest(t, h, http.MethodGet, "/auth/verify-email?token=deadbeef", "", nil, false)
	if bad.Code != http.StatusSeeOther {
		t.Fatalf("bad token status = %d, want 303", bad.Code)
	}
	if loc := bad.Header().Get("Location"); loc != "/signin?verify=invalid" {
		t.Fatalf("bad token redirect = %q, want /signin?verify=invalid", loc)
	}
	user, err := store.GetUserByEmail(context.Background(), email)
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	if user.EmailVerified {
		t.Fatal("a bad token must not verify the account")
	}

	// The first good click verifies; the second must be rejected as a replay.
	if first := doAuthRequest(t, h, http.MethodGet, "/auth/verify-email?token="+token, "", nil, false); first.Code != http.StatusSeeOther {
		t.Fatalf("first verify status = %d", first.Code)
	}
	replay := doAuthRequest(t, h, http.MethodGet, "/auth/verify-email?token="+token, "", nil, false)
	if loc := replay.Header().Get("Location"); loc != "/signin?verify=invalid" {
		t.Fatalf("replay redirect = %q, want the invalid page", loc)
	}
}

// Resending is a mail-sending action behind a session: it must require a
// session and it must be cheap to bound.
func TestResendVerificationRequiresSessionAndIsRateLimited(t *testing.T) {
	_, h, mailer := authTestSetupWithMailer(t)
	email := "resend@example.com"
	rr := doAuthRequest(t, h, http.MethodPost, "/auth/register", registerBody(email), nil, true)
	if rr.Code != http.StatusCreated {
		t.Fatalf("register status = %d", rr.Code)
	}
	cookie := sessionCookieFrom(t, rr)
	mailer.next(t) // the registration email

	anon := doAuthRequest(t, h, http.MethodPost, "/auth/verify-email/resend", "", nil, true)
	if anon.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous resend status = %d, want 401", anon.Code)
	}

	first := doAuthRequest(t, h, http.MethodPost, "/auth/verify-email/resend", "", cookie, true)
	if first.Code != http.StatusNoContent {
		t.Fatalf("first resend status = %d, want 204 (body %s)", first.Code, first.Body.String())
	}
	mailer.next(t)

	limited := false
	for i := 0; i < 4; i++ {
		again := doAuthRequest(t, h, http.MethodPost, "/auth/verify-email/resend", "", cookie, true)
		if again.Code == http.StatusTooManyRequests {
			limited = true
			break
		}
		if again.Code != http.StatusNoContent {
			t.Fatalf("resend %d status = %d, want 204 or 429", i, again.Code)
		}
	}
	if !limited {
		t.Fatal("resend was never rate limited")
	}
}

// With no SMTP configured the product must still work: registration succeeds,
// nothing is sent, and the account simply stays unverified. Failing the signup
// instead would take the whole site down for a missing mail credential.
func TestRegisterWithoutMailerStillCreatesAccount(t *testing.T) {
	store, h := authTestSetup(t)
	email := "no-mailer@example.com"
	rr := doAuthRequest(t, h, http.MethodPost, "/auth/register", registerBody(email), nil, true)
	if rr.Code != http.StatusCreated {
		t.Fatalf("register status = %d, want 201 (body %s)", rr.Code, rr.Body.String())
	}
	user, err := store.GetUserByEmail(context.Background(), email)
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	if user.EmailVerified {
		t.Fatal("without a mailer the account must stay unverified")
	}
	resend := doAuthRequest(t, h, http.MethodPost, "/auth/verify-email/resend", "", sessionCookieFrom(t, rr), true)
	if resend.Code != http.StatusServiceUnavailable {
		t.Fatalf("resend without a mailer = %d, want 503", resend.Code)
	}
}

// With a mailer configured, an unverified account must not be able to spend a
// call: verification would otherwise be decoration, and squatting a mailbox
// would still buy the service.
func TestUnverifiedAccountCannotStartCall(t *testing.T) {
	h := newWSHarness(t, testCfg())
	h.deps.mailer = newFakeMailer()
	h.deps.dialServe = blockDial(nil)
	cookie := h.register(t, "gate-unverified@example.com")

	conn, _, err := h.dialWS(cookie, "https://ok.example.com")
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	if code := readWSErrorCode(t, conn); code != "email_unverified" {
		t.Fatalf("refusal code = %q, want email_unverified", code)
	}
}

// ...and the same account gets in once the link is clicked.
func TestVerifiedAccountCanStartCall(t *testing.T) {
	h := newWSHarness(t, testCfg())
	h.deps.mailer = newFakeMailer()
	started := make(chan struct{})
	h.deps.dialServe = blockDial(started)
	email := "gate-verified@example.com"
	cookie := h.register(t, email)

	token, err := h.store.IssueEmailToken(context.Background(), userIDOf(t, h, email), time.Hour, time.Now().UTC())
	if err != nil {
		t.Fatalf("IssueEmailToken: %v", err)
	}
	if _, err := h.store.ConsumeEmailToken(context.Background(), token, time.Now().UTC()); err != nil {
		t.Fatalf("ConsumeEmailToken: %v", err)
	}

	conn, _, err := h.dialWS(cookie, "https://ok.example.com")
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("verified account never reached the provider leg")
	}
}
