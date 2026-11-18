// Google OAuth: server-side one-time state store, PKCE S256, and
// verified-email account linking (design §5/§7).
//
// Security contract (binding):
//   - State is server-side only, one-time, TTL 10 minutes, capped at 10,000
//     live entries and swept of expired entries on every Put/Consume. The
//     cookie carries ONLY the state value; the PKCE verifier never leaves
//     the server, so no signing key is needed.
//   - The callback requires the cookie `state` to equal the query `state`
//     (login-CSRF binding: without it an attacker could complete their own
//     flow and trick a victim into opening the callback URL, landing the
//     victim in the attacker's account), then consumes the one-time entry
//     and deletes the cookie.
//   - The ID token is checked for iss/aud/exp/nonce and
//     `email_verified == true` before any email-based account linking.
//   - Linking to an existing password account clears its password_hash and
//     deletes ALL of its sessions (the verified Google owner takes over;
//     any squatter session dies with the link). Live-WS close wiring is a
//     later task; the OnSessionsRevoked hook is the seam (nil = no-op).
//   - A google_sub collision on link maps to ErrDuplicateEmail (store
//     carry-forward), so the callback PRE-CHECKS an existing user with the
//     same email but a different google_sub and rejects with 409 without
//     linking.
//   - Re-auth enum `delete-account`: the state entry stores
//     user_id_if_logged_in taken from the active session (never a client
//     parameter); if the callback resolves a different user the enum is
//     dropped and the redirect carries reauth_mismatch=1 instead.
//   - Google profile values: name truncated to 100 runes, avatar_url stored
//     only when it parses as https:// with a host, otherwise empty.
//   - When the OAuth env vars are unset, Start/Callback answer 503
//     oauth_not_configured; email+password still works.
//   - The state cookie is SameSite=Lax, not Strict: the callback is a
//     top-level GET navigation from Google, and Strict would drop the
//     cookie and break every login.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

// OAuth state store bounds (design §7): one-time entries, 10-minute TTL,
// 10,000 live entries cap (over the cap Start answers 429, never unbounded
// growth). Expired entries are swept on every Put/Consume so they never
// count toward the cap.
const (
	OAuthStateTTL = 10 * time.Minute
	OAuthStateCap = 10000
)

// StateEntry is one pending Google OAuth flow. Verifier is the PKCE
// verifier, Nonce binds the ID token to this flow, ReturnView is the fixed
// enum ("delete-account" or "") resolved at callback time, and
// UserIDIfLoggedIn records who started the flow (uuid.Nil when logged out).
type StateEntry struct {
	Verifier         string
	Nonce            string
	ReturnView       string
	UserIDIfLoggedIn uuid.UUID
	CreatedAt        time.Time
}

// StateStore is the in-memory server-side one-time state store. The zero
// value is not usable; construct with NewStateStore. Safe for concurrent
// use.
type StateStore struct {
	mu      sync.Mutex
	entries map[string]StateEntry
	now     func() time.Time
}

// NewStateStore returns an empty store clocked on UTC now.
func NewStateStore() *StateStore {
	return &StateStore{entries: make(map[string]StateEntry), now: time.Now}
}

// sweepLocked deletes expired entries. Callers must hold mu. Expired entries
// never count toward the cap and unknown/reused state reads as absent.
func (s *StateStore) sweepLocked() {
	now := s.now().UTC()
	for k, e := range s.entries {
		if now.Sub(e.CreatedAt.UTC()) >= OAuthStateTTL {
			delete(s.entries, k)
		}
	}
}

// Put stores entry and returns its random state value, or "" when the store
// already holds OAuthStateCap live entries (the caller answers 429).
func (s *StateStore) Put(entry StateEntry) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked()
	if len(s.entries) >= OAuthStateCap {
		return ""
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return ""
	}
	state := base64.RawURLEncoding.EncodeToString(buf)
	entry.CreatedAt = s.now().UTC()
	s.entries[state] = entry
	return state
}

// Consume returns the entry for state and deletes it (one-time use).
// Unknown, expired, or already-consumed state reports ok=false.
func (s *StateStore) Consume(state string) (entry StateEntry, ok bool) {
	if state == "" {
		return StateEntry{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked()
	entry, ok = s.entries[state]
	if !ok {
		return StateEntry{}, false
	}
	delete(s.entries, state)
	return entry, true
}

// GoogleClaims is the verified ID-token payload the callback acts on.
type GoogleClaims struct {
	Sub           string
	Email         string
	EmailVerified bool
	Name          string
	Picture       string
	Nonce         string
}

// SanitizeProfile bounds Google profile values on ingestion: name is
// trimmed, Unicode-normalized (same rule as corrections text), and truncated
// to 100 runes; avatar_url is kept only when it parses as https:// with a
// host, otherwise empty (never rendered into <img>).
func SanitizeProfile(name, avatarURL string) (string, string) {
	name = NormalizeText(name)
	if runes := []rune(name); len(runes) > 100 {
		name = string(runes[:100])
	}
	avatar := ""
	if u, err := url.Parse(avatarURL); err == nil && u.Scheme == "https" && u.Host != "" {
		avatar = avatarURL
	}
	return name, avatar
}

// SessionCookieName returns the session cookie name: the __Host- prefix in
// production (which forces Secure, no Domain, Path=/), plain in dev where
// __Host- is rejected on http://localhost.
func SessionCookieName(secure bool) string {
	if secure {
		return "__Host-ziflo_session"
	}
	return "ziflo_session"
}

// OAuthStateCookieName returns the OAuth state cookie name: __Host-
// prefixed in production for the same reason as the session cookie.
func OAuthStateCookieName(secure bool) string {
	if secure {
		return "__Host-ziflo_oauth_state"
	}
	return "ziflo_oauth_state"
}

// OAuth serves /auth/google/start and /auth/google/callback. The provider
// calls (AuthCodeURL/Exchange/Verify) are fields so tests stub them and no
// test ever touches Google; production defaults use x/oauth2 + go-oidc.
// Limiter/Trusted gate Start per-IP (same bucket family as login); nil
// Limiter disables the gate (tests). OnSessionsRevoked fires after a link
// clears a user's sessions so a later task can close live WS (nil = no-op).
type OAuth struct {
	Store             *Store
	States            *StateStore
	ClientID          string
	ClientSecret      string
	RedirectURL       string
	CookieSecure      bool
	Limiter           *Limiter
	Trusted           []*net.IPNet
	Now               func() time.Time
	AuthCodeURL       func(state, nonce, challenge string) string
	Exchange          func(ctx context.Context, code, verifier string) (rawIDToken string, err error)
	Verify            func(ctx context.Context, rawIDToken, expectedNonce string) (GoogleClaims, error)
	OnSessionsRevoked func(userID uuid.UUID)

	providerOnce sync.Once
	provider     *oidc.Provider
	providerErr  error
}

// NewOAuth returns an OAuth handler with production provider defaults wired.
// clientID/secret/redirectURL come from ZIFLO_GOOGLE_* (already trimmed by
// config); empty means unconfigured and Start/Callback answer 503.
func NewOAuth(store *Store, states *StateStore, clientID, clientSecret, redirectURL string, cookieSecure bool) *OAuth {
	o := &OAuth{
		Store:        store,
		States:       states,
		ClientID:     strings.TrimSpace(clientID),
		ClientSecret: strings.TrimSpace(clientSecret),
		RedirectURL:  strings.TrimSpace(redirectURL),
		CookieSecure: cookieSecure,
		Now:          time.Now,
	}
	o.AuthCodeURL = func(state, nonce, challenge string) string {
		return o.oauth2Config().AuthCodeURL(state,
			oauth2.S256ChallengeOption(challenge),
			oauth2.SetAuthURLParam("nonce", nonce))
	}
	o.Exchange = func(ctx context.Context, code, verifier string) (string, error) {
		tok, err := o.oauth2Config().Exchange(ctx, code, oauth2.VerifierOption(verifier))
		if err != nil {
			return "", fmt.Errorf("auth: oauth exchange: %w", err)
		}
		raw, ok := tok.Extra("id_token").(string)
		if !ok || raw == "" {
			return "", errors.New("auth: token response missing id_token")
		}
		return raw, nil
	}
	o.Verify = o.verifyProduction
	return o
}

// Configured reports whether the Google env vars are all set.
func (o *OAuth) Configured() bool {
	return o.ClientID != "" && o.ClientSecret != "" && o.RedirectURL != ""
}

func (o *OAuth) oauth2Config() *oauth2.Config {
	return &oauth2.Config{
		ClientID:     o.ClientID,
		ClientSecret: o.ClientSecret,
		RedirectURL:  o.RedirectURL,
		Endpoint:     google.Endpoint,
		Scopes:       []string{"openid", "email", "profile"},
	}
}

// cachedVerifier lazily runs OIDC discovery once (never in tests: they stub
// Verify). Discovery failure is sticky and surfaces as a verify error.
func (o *OAuth) cachedVerifier(ctx context.Context) (*oidc.IDTokenVerifier, error) {
	o.providerOnce.Do(func() {
		p, err := oidc.NewProvider(ctx, "https://accounts.google.com")
		if err != nil {
			o.providerErr = fmt.Errorf("auth: oidc discovery: %w", err)
			return
		}
		o.provider = p
	})
	if o.providerErr != nil {
		return nil, o.providerErr
	}
	return o.provider.Verifier(&oidc.Config{ClientID: o.ClientID}), nil
}

// verifyProduction checks iss/aud/exp via go-oidc and the nonce manually
// (go-oidc does not check nonce): the token must belong to this flow.
func (o *OAuth) verifyProduction(ctx context.Context, raw, expectedNonce string) (GoogleClaims, error) {
	verifier, err := o.cachedVerifier(ctx)
	if err != nil {
		return GoogleClaims{}, err
	}
	tok, err := verifier.Verify(ctx, raw)
	if err != nil {
		return GoogleClaims{}, fmt.Errorf("auth: id token verify: %w", err)
	}
	var c struct {
		Sub           string `json:"sub"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
		Picture       string `json:"picture"`
		Nonce         string `json:"nonce"`
	}
	if err := tok.Claims(&c); err != nil {
		return GoogleClaims{}, fmt.Errorf("auth: id token claims: %w", err)
	}
	if expectedNonce == "" || c.Nonce != expectedNonce {
		return GoogleClaims{}, errors.New("auth: id token nonce mismatch")
	}
	return GoogleClaims{
		Sub: c.Sub, Email: c.Email, EmailVerified: c.EmailVerified,
		Name: c.Name, Picture: c.Picture, Nonce: c.Nonce,
	}, nil
}

// oauthError writes the shared {"code","message"} error shape.
func oauthError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code, "message": message})
}

func randomOAuthString(nbytes int) (string, error) {
	buf := make([]byte, nbytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("auth: entropy: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// loggedInUser resolves the active session's user, or ok=false when logged
// out. Lookup failures read as logged out (never distinguished).
func (o *OAuth) loggedInUser(r *http.Request) (userID uuid.UUID, ok bool) {
	if o.Store == nil {
		return uuid.Nil, false
	}
	c, err := r.Cookie(SessionCookieName(o.CookieSecure))
	if err != nil || c.Value == "" {
		return uuid.Nil, false
	}
	sess, err := o.Store.LookupSession(r.Context(), c.Value, o.Now().UTC())
	if err != nil {
		return uuid.Nil, false
	}
	return sess.UserID, true
}

// Start creates a server-side one-time state entry (PKCE verifier + nonce +
// return enum + starting user), sets the state-only cookie, and redirects to
// Google's consent screen. `return` is a fixed enum (delete-account), never
// a path the client chooses: the callback maps it to a known query hint, so
// there is no open-redirect surface.
func (o *OAuth) Start(w http.ResponseWriter, r *http.Request) {
	if !o.Configured() {
		oauthError(w, http.StatusServiceUnavailable, "oauth_not_configured", "google sign-in is not configured")
		return
	}
	if o.Store == nil {
		oauthError(w, http.StatusServiceUnavailable, "unavailable", "auth store unavailable")
		return
	}
	// Same bucket family as login: per-IP 10/min over all attempts.
	if o.Limiter != nil && !o.Limiter.Allow(ClientIP(r, o.Trusted)) {
		oauthError(w, http.StatusTooManyRequests, "rate_limited", "too many requests")
		return
	}
	returnView := ""
	if r.URL.Query().Get("return") == "delete-account" {
		returnView = "delete-account"
	}
	var loggedIn uuid.UUID
	if userID, ok := o.loggedInUser(r); ok {
		loggedIn = userID
	}
	verifier, err := randomOAuthString(32)
	if err != nil {
		oauthError(w, http.StatusInternalServerError, "internal", "could not start google sign-in")
		return
	}
	nonce, err := randomOAuthString(24)
	if err != nil {
		oauthError(w, http.StatusInternalServerError, "internal", "could not start google sign-in")
		return
	}
	state := o.States.Put(StateEntry{
		Verifier:         verifier,
		Nonce:            nonce,
		ReturnView:       returnView,
		UserIDIfLoggedIn: loggedIn,
	})
	if state == "" {
		oauthError(w, http.StatusTooManyRequests, "rate_limited", "too many requests")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     OAuthStateCookieName(o.CookieSecure),
		Value:    state,
		Path:     "/",
		MaxAge:   int((OAuthStateTTL).Seconds()),
		Expires:  o.Now().UTC().Add(OAuthStateTTL),
		HttpOnly: true,
		Secure:   o.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, o.AuthCodeURL(state, nonce, pkceChallenge(verifier)), http.StatusFound)
}

// oauthFailure is a callback outcome that answers an error instead of a
// session redirect.
type oauthFailure struct {
	status  int
	code    string
	message string
}

func (e *oauthFailure) Error() string { return e.code }

// googleSubFor returns the stored google_sub for a user ("", nil when the
// account has none linked yet).
func (s *Store) googleSubFor(ctx context.Context, userID uuid.UUID) (string, error) {
	var sub *string
	if err := s.pool.QueryRow(ctx,
		`select google_sub from users where id=$1`, userID.String()).Scan(&sub); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("auth: google sub lookup: %w", err)
	}
	if sub == nil {
		return "", nil
	}
	return *sub, nil
}

// resolveExisting continues the callback for an email that already exists:
// same google_sub signs in; a different google_sub is rejected without
// linking; a password-only account is linked (password cleared, all sessions
// revoked) and the caller redirects with linked_password_cleared=1.
func (o *OAuth) resolveExisting(ctx context.Context, u *User, claims GoogleClaims) (user *User, linked bool, fail *oauthFailure) {
	if u.HasGoogle {
		stored, err := o.Store.googleSubFor(ctx, u.ID)
		if err != nil {
			return nil, false, &oauthFailure{http.StatusInternalServerError, "internal", "sign-in failed"}
		}
		if stored != claims.Sub {
			return nil, false, &oauthFailure{http.StatusConflict, "account_mismatch", "this email is already linked to a different Google account"}
		}
		return u, false, nil
	}
	linkedUser, err := o.Store.LinkGoogle(ctx, u.ID, claims.Sub)
	if err != nil {
		if errors.Is(err, ErrDuplicateEmail) {
			// Lost a link race: the sub landed elsewhere.
			return nil, false, &oauthFailure{http.StatusConflict, "account_mismatch", "this email is already linked to a different Google account"}
		}
		return nil, false, &oauthFailure{http.StatusInternalServerError, "internal", "sign-in failed"}
	}
	if o.OnSessionsRevoked != nil {
		o.OnSessionsRevoked(linkedUser.ID)
	}
	return linkedUser, true, nil
}

// resolveUser maps verified claims to a user: existing email continues via
// resolveExisting, otherwise a Google-only account is created. A creation
// collision (lost race) re-resolves once and continues only for the same
// identity.
func (o *OAuth) resolveUser(ctx context.Context, claims GoogleClaims, name, avatar string) (*User, bool, *oauthFailure) {
	existing, err := o.Store.GetUserByEmail(ctx, claims.Email)
	if err == nil {
		return o.resolveExisting(ctx, existing, claims)
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, false, &oauthFailure{http.StatusInternalServerError, "internal", "sign-in failed"}
	}
	created, err := o.Store.CreateGoogleUser(ctx, claims.Email, claims.Sub, name, avatar)
	if err == nil {
		return created, false, nil
	}
	if !errors.Is(err, ErrDuplicateEmail) {
		return nil, false, &oauthFailure{http.StatusInternalServerError, "internal", "sign-in failed"}
	}
	reraced, err := o.Store.GetUserByEmail(ctx, claims.Email)
	if err != nil {
		return nil, false, &oauthFailure{http.StatusInternalServerError, "internal", "sign-in failed"}
	}
	return o.resolveExisting(ctx, reraced, claims)
}

// clearStateCookie expires the state cookie. It runs on every callback
// outcome (the flow is over either way); the server-side entry is consumed
// only when the cookie/query binding checks out.
func (o *OAuth) clearStateCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     OAuthStateCookieName(o.CookieSecure),
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
		HttpOnly: true,
		Secure:   o.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

// Callback completes the Google flow: it requires cookie state == query
// state, consumes the one-time entry, exchanges the code with the stored
// PKCE verifier, verifies the ID token, creates/links the user, mints a
// session, and redirects to /app with the entry's enum as a query hint.
func (o *OAuth) Callback(w http.ResponseWriter, r *http.Request) {
	if !o.Configured() {
		oauthError(w, http.StatusServiceUnavailable, "oauth_not_configured", "google sign-in is not configured")
		return
	}
	if o.Store == nil {
		oauthError(w, http.StatusServiceUnavailable, "unavailable", "auth store unavailable")
		return
	}
	defer o.clearStateCookie(w)

	queryState := r.URL.Query().Get("state")
	cookie, err := r.Cookie(OAuthStateCookieName(o.CookieSecure))
	cookieState := ""
	if err == nil {
		cookieState = cookie.Value
	}
	if queryState == "" || cookieState == "" ||
		subtle.ConstantTimeCompare([]byte(queryState), []byte(cookieState)) != 1 {
		oauthError(w, http.StatusBadRequest, "invalid_state", "invalid or expired sign-in request")
		return
	}
	entry, ok := o.States.Consume(queryState)
	if !ok {
		oauthError(w, http.StatusBadRequest, "invalid_state", "invalid or expired sign-in request")
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		oauthError(w, http.StatusBadRequest, "oauth_failed", "google sign-in failed")
		return
	}
	ctx := r.Context()
	rawToken, err := o.Exchange(ctx, code, entry.Verifier)
	if err != nil {
		oauthError(w, http.StatusBadGateway, "oauth_failed", "google sign-in failed")
		return
	}
	claims, err := o.Verify(ctx, rawToken, entry.Nonce)
	if err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_token", "google sign-in failed")
		return
	}
	if !claims.EmailVerified || claims.Sub == "" || claims.Email == "" {
		if !claims.EmailVerified {
			oauthError(w, http.StatusForbidden, "email_not_verified", "google account email is not verified")
			return
		}
		oauthError(w, http.StatusBadRequest, "invalid_token", "google sign-in failed")
		return
	}
	name, avatar := SanitizeProfile(claims.Name, claims.Picture)
	user, linked, fail := o.resolveUser(ctx, claims, name, avatar)
	if fail != nil {
		oauthError(w, fail.status, fail.code, fail.message)
		return
	}
	raw, _, err := o.Store.CreateSession(ctx, user.ID, o.Now().UTC())
	if err != nil {
		oauthError(w, http.StatusInternalServerError, "internal", "sign-in failed")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName(o.CookieSecure),
		Value:    raw,
		Path:     "/",
		MaxAge:   30 * 24 * 3600,
		Expires:  o.Now().UTC().Add(30 * 24 * time.Hour),
		HttpOnly: true,
		Secure:   o.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	params := url.Values{}
	if linked {
		params.Set("linked_password_cleared", "1")
	}
	switch {
	case entry.ReturnView == "delete-account" &&
		entry.UserIDIfLoggedIn != uuid.Nil && entry.UserIDIfLoggedIn == user.ID:
		params.Set("view", "delete-account")
	case entry.ReturnView != "":
		// The flow started signed in as someone else (or signed out): the
		// delete-account view must not open for the wrong account.
		params.Set("reauth_mismatch", "1")
	}
	loc := "/app"
	if len(params) > 0 {
		loc += "?" + params.Encode()
	}
	http.Redirect(w, r, loc, http.StatusFound)
}
