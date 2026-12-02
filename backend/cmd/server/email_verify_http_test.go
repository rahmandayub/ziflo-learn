package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"mime/quotedprintable"
	"net"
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

// smtpSink is a one-connection-at-a-time SMTP server used to prove the real
// sender path (config -> newAppDeps -> mail.SMTPSender -> handler) rather than a
// stubbed Sender. It speaks just enough: greeting, EHLO, MAIL, RCPT, DATA.
func smtpSink(t *testing.T) (addr string, received <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	msgs := make(chan string, 4)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				rw := bufio.NewReadWriter(bufio.NewReader(c), bufio.NewWriter(c))
				write := func(s string) {
					_, _ = rw.WriteString(s + "\r\n")
					_ = rw.Flush()
				}
				write("220 sink ready")
				for {
					line, err := rw.ReadString('\n')
					if err != nil {
						return
					}
					verb := strings.ToUpper(strings.TrimRight(line, "\r\n"))
					switch {
					case strings.HasPrefix(verb, "EHLO"), strings.HasPrefix(verb, "HELO"):
						_, _ = rw.WriteString("250-sink\r\n250 8BITMIME\r\n")
						_ = rw.Flush()
					case verb == "DATA":
						write("354 go")
						var body strings.Builder
						for {
							dl, dErr := rw.ReadString('\n')
							if dErr != nil {
								return
							}
							if dl == ".\r\n" || dl == ".\n" {
								break
							}
							body.WriteString(dl)
						}
						msgs <- body.String()
						write("250 queued")
					case strings.HasPrefix(verb, "QUIT"):
						write("221 bye")
						return
					default:
						write("250 ok")
					}
				}
			}(conn)
		}
	}()
	return ln.Addr().String(), msgs
}

// The whole chain, with nothing stubbed on the mail side: a real SMTP
// conversation has to produce the link that then verifies the account.
func TestRegisterSendsThroughRealSMTP(t *testing.T) {
	addr, received := smtpSink(t)
	store := authTestStore(t)
	cfg := testCfg()
	cfg.AllowedOrigins = []string{"https://ziflo.id"}
	cfg.SMTPAddr = addr
	cfg.SMTPFrom = "no-reply@ziflo.id"
	h, deps := newHandlerWithDeps(cfg, nil, store)
	if deps.mailer == nil {
		t.Fatal("a complete SMTP config must build a mailer (verification would stay off)")
	}

	email := "real-smtp@example.com"
	rr := doAuthRequest(t, h, http.MethodPost, "/auth/register", registerBody(email), nil, true)
	if rr.Code != http.StatusCreated {
		t.Fatalf("register status = %d (body %s)", rr.Code, rr.Body.String())
	}

	var wire string
	select {
	case wire = <-received:
	case <-time.After(5 * time.Second):
		t.Fatal("SMTP sink never received the message")
	}
	parts := strings.SplitN(wire, "\r\n\r\n", 2)
	if len(parts) != 2 {
		t.Fatalf("message has no body separator:\n%s", wire)
	}
	decoded, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(parts[1])))
	if err != nil {
		t.Fatalf("decode body: %v", err)
	}
	token := tokenFromLink(t, string(decoded))

	verify := doAuthRequest(t, h, http.MethodGet, "/auth/verify-email?token="+token, "", nil, false)
	if verify.Code != http.StatusSeeOther || verify.Header().Get("Location") != "/app?verified=1" {
		t.Fatalf("verify = %d %q, want 303 /app?verified=1", verify.Code, verify.Header().Get("Location"))
	}
	user, err := store.GetUserByEmail(context.Background(), email)
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	if !user.EmailVerified {
		t.Fatal("the account stayed unverified after clicking the mailed link")
	}
}

// A dead link must land where the user can see the explanation. /signin bounces
// a signed-in user straight to /app, so an expired link looked like a button
// that did nothing: the app reloaded with the banner still there and no word
// about why.
func TestVerifyEmailInvalidLinkLandsWhereTheUserCanSeeIt(t *testing.T) {
	store, h, mailer := authTestSetupWithMailer(t)
	email := "invalid-landing@example.com"
	reg := doAuthRequest(t, h, http.MethodPost, "/auth/register", registerBody(email), nil, true)
	if reg.Code != http.StatusCreated {
		t.Fatalf("register status = %d", reg.Code)
	}
	cookie := sessionCookieFrom(t, reg)
	mailer.next(t)

	signedIn := doAuthRequest(t, h, http.MethodGet, "/auth/verify-email?token=expired", "", cookie, false)
	if loc := signedIn.Header().Get("Location"); loc != "/app?verify=invalid" {
		t.Fatalf("signed-in invalid link = %q, want /app?verify=invalid", loc)
	}
	anonymous := doAuthRequest(t, h, http.MethodGet, "/auth/verify-email?token=expired", "", nil, false)
	if loc := anonymous.Header().Get("Location"); loc != "/signin?verify=invalid" {
		t.Fatalf("anonymous invalid link = %q, want /signin?verify=invalid", loc)
	}

	// A stale cookie is not a session: it must not unlock the app landing.
	stale := &http.Cookie{Name: cookie.Name, Value: "not-a-real-session"}
	if rr := doAuthRequest(t, h, http.MethodGet, "/auth/verify-email?token=expired", "", stale, false); rr.Header().Get("Location") != "/signin?verify=invalid" {
		t.Fatalf("stale cookie landing = %q, want /signin?verify=invalid", rr.Header().Get("Location"))
	}

	// Nothing about the failure may verify the account.
	user, err := store.GetUserByEmail(context.Background(), email)
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	if user.EmailVerified {
		t.Fatal("a failed link must not verify the account")
	}
}
