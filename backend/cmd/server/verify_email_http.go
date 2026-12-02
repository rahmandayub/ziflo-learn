package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"ziflo/backend/internal/auth"
	"ziflo/backend/internal/mail"
	"ziflo/backend/internal/obs"
)

// Email verification: a password account starts unverified, registering mails
// a single-use link, and opening it is what proves the mailbox. Until then the
// account is a claim — no live calls — so a squatted address is not worth
// taking and a real owner can always register again (CreateUser replaces an
// unverified row).

// verifyTokenTTL is how long a mailed link stays usable. A day covers "read
// your email tomorrow" without leaving a long-lived capability in an inbox.
const verifyTokenTTL = 24 * time.Hour

// verifySendTimeout bounds one SMTP submission; the register path runs it in a
// goroutine so a slow mail host never delays signup.
const verifySendTimeout = 20 * time.Second

// verifyLink builds the absolute URL the user clicks. The origin comes from the
// configured browser origin list, never from the request: a forged Host header
// must not decide where a verification link points.
func (d *appDeps) verifyLink(token string) string {
	return d.cfg.PrimaryOrigin() + "/auth/verify-email?token=" + token
}

// verificationEmailText is the plain-text body. Placeholders are filled before
// sending; nothing user-controlled is interpolated unescaped beyond the address
// they registered with.
func verificationEmailText(name, email, link string) string {
	if strings.TrimSpace(name) == "" {
		name = "there"
	}
	return fmt.Sprintf(`Hi %s,

Confirm that %s belongs to you by opening this link:

%s

The link works once and expires in 24 hours. Signing in does not need it, but
starting a call does.

If you did not create a Ziflo account, ignore this email. Nothing happens until
the link is opened, and the address can be registered again.
`, name, email, link)
}

// issueAndSendVerification mints a token and mails the link. The token is only
// stored as a hash, so this is the one moment the raw value exists.
func (d *appDeps) issueAndSendVerification(ctx context.Context, user *auth.User) error {
	if d.store == nil || d.mailer == nil {
		return errors.New("verify: mailer not configured")
	}
	token, err := d.store.IssueEmailToken(ctx, user.ID, verifyTokenTTL, time.Now().UTC())
	if err != nil {
		return err
	}
	return d.mailer.Send(ctx, mail.Message{
		To:      user.Email,
		Subject: "Confirm your Ziflo email",
		Text:    verificationEmailText(user.Name, user.Email, d.verifyLink(token)),
	})
}

// sendVerificationEmailAsync runs the send out of the request path. A failed
// send is not lost silently: it is logged, and the user can resend from the
// banner.
func (d *appDeps) sendVerificationEmailAsync(user *auth.User) {
	if d.mailer == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), verifySendTimeout)
		defer cancel()
		if err := d.issueAndSendVerification(ctx, user); err != nil {
			log.Printf("[MAIL] verification email to %s failed: %v",
				obs.SanitizeField(user.Email, 120), obs.RedactSecrets(err.Error()))
		}
	}()
}

// hasSession reports whether the request carries a live session. Only the
// failure path asks: it decides where to send the user so the explanation is
// visible instead of being swallowed by the sign-in page's redirect.
func (d *appDeps) hasSession(r *http.Request) bool {
	if d.store == nil {
		return false
	}
	c, err := r.Cookie(sessionCookieName(d.cfg))
	if err != nil || c.Value == "" {
		return false
	}
	_, err = d.store.LookupSession(r.Context(), c.Value, time.Now().UTC())
	return err == nil
}

// invalidLanding picks the page that can actually explain a dead link. /signin
// is right for a visitor; a signed-in user would be bounced straight back to
// /app with no message, which is what made an expired link look like a button
// that did nothing.
func (d *appDeps) invalidLanding(r *http.Request) string {
	if d.hasSession(r) {
		return "/app?verify=invalid"
	}
	return "/signin?verify=invalid"
}

// handleVerifyEmail is the link target. It is a GET because a mail client opens
// it, and it needs no CSRF token because the token in the URL is the whole
// capability: nothing is read from the session, and nothing is written except
// the verification itself.
//
// Every failure redirects to the same page: unknown, expired, and replayed
// tokens must be indistinguishable, and an error page must never leave the user
// stranded on JSON.
func (d *appDeps) handleVerifyEmail(w http.ResponseWriter, r *http.Request) {
	if d.store == nil {
		http.Redirect(w, r, "/signin?verify=error", http.StatusSeeOther)
		return
	}
	userID, err := d.store.ConsumeEmailToken(r.Context(), r.URL.Query().Get("token"), time.Now().UTC())
	if err != nil {
		if !errors.Is(err, auth.ErrEmailTokenInvalid) {
			log.Printf("[AUTH] verify email failed: %v", obs.RedactSecrets(err.Error()))
			http.Redirect(w, r, d.invalidLanding(r), http.StatusSeeOther)
			return
		}
		log.Printf("[AUTH] verification link rejected (unknown, expired, or already used)")
		http.Redirect(w, r, d.invalidLanding(r), http.StatusSeeOther)
		return
	}
	log.Printf("[AUTH] email verified for user %s", userID)
	http.Redirect(w, r, "/app?verified=1", http.StatusSeeOther)
}

// handleResendVerification mails a fresh link to the signed-in user. It is
// synchronous on purpose: the user clicked a button and deserves to know
// whether the email left. The per-user budget is checked first so a bug in the
// client cannot turn into a mail loop.
func (d *appDeps) handleResendVerification(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if d.store == nil || d.mailer == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "email verification is not configured")
		return
	}
	user, err := d.store.GetUserByID(r.Context(), sess.UserID)
	if err != nil {
		if errors.Is(err, auth.ErrNotFound) {
			httpError(w, http.StatusUnauthorized, "auth_required", "authentication required")
			return
		}
		log.Printf("[AUTH] resend: load user: %v", obs.RedactSecrets(err.Error()))
		httpError(w, http.StatusInternalServerError, "internal", "could not send verification email")
		return
	}
	if user.EmailVerified {
		httpError(w, http.StatusBadRequest, "already_verified", "email is already verified")
		return
	}
	if d.limiter != nil && !d.limiter.AllowEmailResend(user.ID) {
		rateLimited(w)
		return
	}
	if err := d.issueAndSendVerification(r.Context(), user); err != nil {
		log.Printf("[MAIL] resend verification to %s failed: %v",
			obs.SanitizeField(user.Email, 120), obs.RedactSecrets(err.Error()))
		httpError(w, http.StatusBadGateway, "send_failed", "could not send verification email")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
