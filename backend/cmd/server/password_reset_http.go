package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"ziflo/backend/internal/auth"
	"ziflo/backend/internal/mail"
	"ziflo/backend/internal/obs"
)

// Password reset and in-session password change.
//
// The reset link is the only account-recovery path this product has, so it is
// deliberately narrow: 1 hour, single use, hashed at rest, and it proves the
// mailbox (a completed reset also marks the email verified — the same click
// proves the same thing).

// resetTokenTTL is short on purpose: a reset link is a stronger capability than
// a verification link, and an hour is enough to read the mail.
const resetTokenTTL = time.Hour

// passwordMinRunes matches the register rule so a password cannot become valid
// by being reset.
const (
	passwordMinRunes = 10
	passwordMaxRunes = 128
)

// resetLink points at the browser route that renders the form, not at an API
// endpoint: the token stays in the URL fragment-free query, and the page posts
// it back.
func (d *appDeps) resetLink(token string) string {
	return d.cfg.PrimaryOrigin() + "/reset-password?token=" + token
}

func passwordResetEmailText(name, link string) string {
	if strings.TrimSpace(name) == "" {
		name = "there"
	}
	return fmt.Sprintf(`Hi %s,

Someone asked to reset the Ziflo password for this address. Open this link to
choose a new one:

%s

The link works once and expires in an hour. Your other sessions are signed out
when the password changes, and nothing happens if you ignore this email.
`, name, link)
}

// sendPasswordResetAsync resolves the address and mails the link off the
// request path. Two things depend on it being asynchronous: the response must be
// identical whether or not the account exists (an SMTP round trip would make
// response time an account-enumeration oracle), and a slow mail host must not
// park a request.
func (d *appDeps) sendPasswordResetAsync(email string) {
	if d.mailer == nil || d.store == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), verifySendTimeout)
		defer cancel()
		user, err := d.store.GetUserByEmail(ctx, email)
		if err != nil {
			if !errors.Is(err, auth.ErrNotFound) {
				log.Printf("[MAIL] reset lookup failed: %v", obs.RedactSecrets(err.Error()))
			}
			// Unknown address: stay silent. The caller already answered 202.
			return
		}
		token, err := d.store.IssuePasswordResetToken(ctx, user.ID, resetTokenTTL, time.Now().UTC())
		if err != nil {
			log.Printf("[MAIL] issue reset token: %v", obs.RedactSecrets(err.Error()))
			return
		}
		if err := d.mailer.Send(ctx, mail.Message{
			To:      user.Email,
			Subject: "Reset your Ziflo password",
			Text:    passwordResetEmailText(user.Name, d.resetLink(token)),
		}); err != nil {
			log.Printf("[MAIL] reset email to %s failed: %v",
				obs.SanitizeField(user.Email, 120), obs.RedactSecrets(err.Error()))
		}
	}()
}

// handleForgotPassword always answers 202 with an empty body. Anything else —
// 404 for an unknown address, a different message, a measurable delay — tells
// an attacker which addresses have accounts.
func (d *appDeps) handleForgotPassword(w http.ResponseWriter, r *http.Request) {
	if d.store == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "unavailable")
		return
	}
	if d.mailer == nil {
		// Deployments without SMTP cannot recover accounts at all. Saying so is
		// not an enumeration risk: it is true for every address.
		httpError(w, http.StatusServiceUnavailable, "unavailable", "email is not configured")
		return
	}
	ip := auth.ClientIP(r, d.trusted)
	if d.limiter != nil && !d.limiter.Allow(ip) {
		rateLimited(w)
		return
	}
	var req struct {
		Email string `json:"email"`
	}
	if !decodeJSON(w, r, authBodyCapBytes, &req) {
		return
	}
	email := strings.TrimSpace(req.Email)
	if email == "" {
		httpError(w, http.StatusBadRequest, "validation_failed", "email is required")
		return
	}
	// Per-address budget: a malformed address simply consumes its own bucket.
	if d.limiter != nil && !d.limiter.AllowResetEmail(email) {
		rateLimited(w)
		return
	}
	if validEmail(email) {
		d.sendPasswordResetAsync(email)
	}
	w.WriteHeader(http.StatusAccepted)
}

// handleResetPassword consumes the token and applies the new password. The
// password is validated before the token is spent: a rejected password must not
// burn the one link the user has.
func (d *appDeps) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	if d.store == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "unavailable")
		return
	}
	ip := auth.ClientIP(r, d.trusted)
	if d.limiter != nil && !d.limiter.Allow(ip) {
		rateLimited(w)
		return
	}
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, authBodyCapBytes, &req) {
		return
	}
	if n := utf8.RuneCountInString(req.Password); n < passwordMinRunes || n > passwordMaxRunes {
		httpError(w, http.StatusBadRequest, "validation_failed", "invalid password")
		return
	}
	if d.sem != nil {
		if err := d.sem.Acquire(r.Context()); err != nil {
			rateLimited(w)
			return
		}
		defer d.sem.Release()
	}
	now := time.Now().UTC()
	userID, err := d.store.ConsumePasswordResetToken(r.Context(), strings.TrimSpace(req.Token), now)
	if err != nil {
		if errors.Is(err, auth.ErrEmailTokenInvalid) {
			// One answer for unknown, expired, and already used: the user's fix
			// is the same and the difference is nobody's business.
			httpError(w, http.StatusBadRequest, "invalid_token", "this link is invalid or has expired")
			return
		}
		log.Printf("[AUTH] consume reset token: %v", obs.RedactSecrets(err.Error()))
		httpError(w, http.StatusInternalServerError, "internal", "could not reset the password")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		log.Printf("[AUTH] hash password (reset): %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "could not reset the password")
		return
	}
	if err := d.store.SetPasswordAndRevokeSessions(r.Context(), userID, hash, now); err != nil {
		log.Printf("[AUTH] set password (reset): %v", obs.RedactSecrets(err.Error()))
		httpError(w, http.StatusInternalServerError, "internal", "could not reset the password")
		return
	}
	user, err := d.store.GetUserByID(r.Context(), userID)
	if err != nil {
		log.Printf("[AUTH] reset: load user: %v", obs.RedactSecrets(err.Error()))
		httpError(w, http.StatusInternalServerError, "internal", "could not reset the password")
		return
	}
	// Sign them in on the session the reset just created: they proved the
	// mailbox and chose the password, so making them type it again is friction
	// with no security value.
	d.finishAuth(w, r, user, http.StatusOK)
}

// handleChangePassword is the signed-in path. It requires the current password
// even though the session is valid: a borrowed unlocked browser must not be
// enough to take the account away from its owner.
func (d *appDeps) handleChangePassword(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if d.store == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "unavailable")
		return
	}
	if d.limiter != nil && !d.limiter.AllowUser(sess.UserID) {
		rateLimited(w)
		return
	}
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !decodeJSON(w, r, authBodyCapBytes, &req) {
		return
	}
	if n := utf8.RuneCountInString(req.NewPassword); n < passwordMinRunes || n > passwordMaxRunes {
		httpError(w, http.StatusBadRequest, "validation_failed", "invalid password")
		return
	}
	stored, err := d.store.GetPasswordHash(r.Context(), sess.UserID)
	if err != nil {
		if errors.Is(err, auth.ErrNotFound) {
			httpError(w, http.StatusUnauthorized, "auth_required", "authentication required")
			return
		}
		log.Printf("[AUTH] change password: read hash: %v", obs.RedactSecrets(err.Error()))
		httpError(w, http.StatusInternalServerError, "internal", "could not change the password")
		return
	}
	if stored == "" {
		// Google-only account: there is no password to confirm, so point at the
		// reset flow instead of pretending the password was wrong.
		httpError(w, http.StatusBadRequest, "password_not_set", "this account signs in with Google")
		return
	}
	if d.sem != nil {
		if err := d.sem.Acquire(r.Context()); err != nil {
			rateLimited(w)
			return
		}
		defer d.sem.Release()
	}
	if !auth.VerifyPassword(stored, req.CurrentPassword) {
		httpError(w, http.StatusUnauthorized, "invalid_credentials", "invalid password")
		return
	}
	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		log.Printf("[AUTH] hash password (change): %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "could not change the password")
		return
	}
	now := time.Now().UTC()
	if err := d.store.SetPasswordAndRevokeSessions(r.Context(), sess.UserID, hash, now); err != nil {
		log.Printf("[AUTH] set password (change): %v", obs.RedactSecrets(err.Error()))
		httpError(w, http.StatusInternalServerError, "internal", "could not change the password")
		return
	}
	user, err := d.store.GetUserByID(r.Context(), sess.UserID)
	if err != nil {
		log.Printf("[AUTH] change password: load user: %v", obs.RedactSecrets(err.Error()))
		httpError(w, http.StatusInternalServerError, "internal", "could not change the password")
		return
	}
	if d.live != nil {
		// Every session row is gone; the live call of the old session must go
		// with them, otherwise a passed-around laptop keeps its call open.
		d.live.CloseByUser(sess.UserID)
	}
	d.finishAuth(w, r, user, http.StatusOK)
}
