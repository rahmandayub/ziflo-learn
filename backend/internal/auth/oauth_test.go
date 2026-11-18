package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// OAuth test helper: an isolated store (truncate pattern shared with
// store_test.go) plus a configured OAuth instance whose provider calls are
// stubbed — no real Google traffic in tests.
func testOAuth(t *testing.T, mutate func(*OAuth)) (*Store, *OAuth) {
	t.Helper()
	s := testStore(t)
	o := NewOAuth(s, NewStateStore(), "test-client-id", "test-secret",
		"http://localhost:8080/auth/google/callback", false)
	o.Exchange = func(ctx context.Context, code, verifier string) (string, error) {
		return "mock-raw-id-token", nil
	}
	o.Verify = func(ctx context.Context, raw, nonce string) (GoogleClaims, error) {
		return GoogleClaims{
			Sub:           "google-sub-1",
			Email:         "oauth-user@example.com",
			EmailVerified: true,
			Name:          "OAuth User",
			Picture:       "https://example.com/avatar.png",
			Nonce:         nonce,
		}, nil
	}
	if mutate != nil {
		mutate(o)
	}
	return s, o
}

func doOAuthStart(t *testing.T, o *OAuth, query string, sessionCookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/auth/google/start"+query, nil)
	if sessionCookie != nil {
		req.AddCookie(sessionCookie)
	}
	rr := httptest.NewRecorder()
	o.Start(rr, req)
	return rr
}

func doOAuthCallback(t *testing.T, o *OAuth, query string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/auth/google/callback"+query, nil)
	for _, c := range cookies {
		if c != nil {
			req.AddCookie(c)
		}
	}
	rr := httptest.NewRecorder()
	o.Callback(rr, req)
	return rr
}

func oauthStateCookieFrom(t *testing.T, rr *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rr.Result().Cookies() {
		if c.Name == "ziflo_oauth_state" {
			return c
		}
	}
	t.Fatal("start response has no ziflo_oauth_state cookie")
	return nil
}

func oauthErrorCode(t *testing.T, rr *httptest.ResponseRecorder) string {
	t.Helper()
	var payload map[string]any
	if err := json.NewDecoder(rr.Body).Decode(&payload); err != nil {
		t.Fatalf("error body is not JSON: %v", err)
	}
	code, _ := payload["code"].(string)
	return code
}

func oauthSessionCookie(rr *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rr.Result().Cookies() {
		if c.Name == "ziflo_session" {
			return c
		}
	}
	return nil
}

func googleSubOf(t *testing.T, s *Store, email string) string {
	t.Helper()
	var sub *string
	err := s.pool.QueryRow(context.Background(),
		`select google_sub from users where email=$1`, email).Scan(&sub)
	if err != nil {
		t.Fatalf("google_sub lookup: %v", err)
	}
	if sub == nil {
		return ""
	}
	return *sub
}

func TestCallbackRejectsStateCookieMismatch(t *testing.T) {
	_, o := testOAuth(t, nil)

	rr := doOAuthStart(t, o, "", nil)
	if rr.Code != http.StatusFound {
		t.Fatalf("start = %d, want 302", rr.Code)
	}
	stateCookie := oauthStateCookieFrom(t, rr)
	if stateCookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("state cookie SameSite = %v, want Lax (Strict would drop the top-level GET callback)", stateCookie.SameSite)
	}
	if !stateCookie.HttpOnly {
		t.Fatal("state cookie missing HttpOnly")
	}

	// Cookie S1 but query S2: login-CSRF binding must reject without
	// consuming the server-side entry.
	cb := doOAuthCallback(t, o, "?state=attacker-state&code=c", stateCookie)
	if cb.Code != http.StatusBadRequest {
		t.Fatalf("callback mismatch = %d, want 400", cb.Code)
	}
	if got := oauthErrorCode(t, cb); got != "invalid_state" {
		t.Fatalf("callback mismatch code = %q, want invalid_state", got)
	}
	if _, ok := o.States.Consume(stateCookie.Value); !ok {
		t.Fatal("server-side state entry was consumed by a mismatched callback")
	}
	if c := oauthSessionCookie(cb); c != nil {
		t.Fatal("mismatched callback minted a session")
	}
}

func TestStateIsSingleAndExpires(t *testing.T) {
	_, o := testOAuth(t, nil)

	rr := doOAuthStart(t, o, "", nil)
	stateCookie := oauthStateCookieFrom(t, rr)

	first := doOAuthCallback(t, o, "?state="+stateCookie.Value+"&code=c", stateCookie)
	if first.Code != http.StatusFound {
		t.Fatalf("first callback = %d, want 302", first.Code)
	}

	// Replaying the same state (re-attaching the cookie the first callback
	// cleared) must be rejected: one-time use.
	replay := doOAuthCallback(t, o, "?state="+stateCookie.Value+"&code=c", stateCookie)
	if replay.Code != http.StatusBadRequest {
		t.Fatalf("replayed callback = %d, want 400", replay.Code)
	}
	if got := oauthErrorCode(t, replay); got != "invalid_state" {
		t.Fatalf("replayed callback code = %q, want invalid_state", got)
	}

	// An entry older than the 10-minute TTL is rejected even with a
	// matching cookie.
	rr2 := doOAuthStart(t, o, "", nil)
	staleCookie := oauthStateCookieFrom(t, rr2)
	o.States.now = func() time.Time { return time.Now().UTC().Add(11 * time.Minute) }
	stale := doOAuthCallback(t, o, "?state="+staleCookie.Value+"&code=c", staleCookie)
	if stale.Code != http.StatusBadRequest {
		t.Fatalf("expired callback = %d, want 400", stale.Code)
	}
	if got := oauthErrorCode(t, stale); got != "invalid_state" {
		t.Fatalf("expired callback code = %q, want invalid_state", got)
	}
}

func TestStartCapsStateStore(t *testing.T) {
	s := testStore(t)
	states := NewStateStore()
	for i := 0; i < 10000; i++ {
		if got := states.Put(StateEntry{Verifier: "v", Nonce: "n"}); got == "" {
			t.Fatalf("Put %d unexpectedly reported full", i)
		}
	}
	full := NewOAuth(s, states, "test-client-id", "test-secret",
		"http://localhost:8080/auth/google/callback", false)
	rr := doOAuthStart(t, full, "", nil)
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("start over cap = %d, want 429", rr.Code)
	}
}

func TestLinkClearsPasswordAndKillsSessions(t *testing.T) {
	ctx := context.Background()
	s, o := testOAuth(t, func(o *OAuth) {
		o.Verify = func(ctx context.Context, raw, nonce string) (GoogleClaims, error) {
			return GoogleClaims{
				Sub: "google-sub-link", Email: "linkme@example.com",
				EmailVerified: true, Name: "Linked User",
				Picture: "https://example.com/link.png", Nonce: nonce,
			}, nil
		}
	})

	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	user, err := s.CreateUser(ctx, "linkme@example.com", hash, "Password User")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	raw, _, err := s.CreateSession(ctx, user.ID, time.Now().UTC())
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	loginCookie := &http.Cookie{Name: "ziflo_session", Value: raw}

	rr := doOAuthStart(t, o, "", loginCookie)
	if rr.Code != http.StatusFound {
		t.Fatalf("start = %d, want 302", rr.Code)
	}
	stateCookie := oauthStateCookieFrom(t, rr)

	cb := doOAuthCallback(t, o, "?state="+stateCookie.Value+"&code=c", stateCookie)
	if cb.Code != http.StatusFound {
		t.Fatalf("link callback = %d, want 302 (body %q)", cb.Code, cb.Body.String())
	}
	loc := cb.Result().Header.Get("Location")
	if !strings.Contains(loc, "linked_password_cleared=1") {
		t.Fatalf("link redirect %q missing linked_password_cleared=1", loc)
	}

	linked, err := s.GetUserByEmail(ctx, "linkme@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail after link: %v", err)
	}
	if !linked.HasGoogle {
		t.Fatal("linked user reports HasGoogle=false")
	}
	if got, err := s.GetPasswordHash(ctx, linked.ID); err != nil || got != "" {
		t.Fatalf("password_hash after link = %q (err %v), want cleared", got, err)
	}
	if _, err := s.LookupSession(ctx, raw, time.Now().UTC()); err != ErrNotFound {
		t.Fatalf("pre-link session lookup = %v, want ErrNotFound (all sessions die on link)", err)
	}
	if c := oauthSessionCookie(cb); c == nil {
		t.Fatal("link callback set no fresh session cookie")
	}
}

func TestDifferentGoogleSubRejectsLink(t *testing.T) {
	ctx := context.Background()
	s, o := testOAuth(t, func(o *OAuth) {
		o.Verify = func(ctx context.Context, raw, nonce string) (GoogleClaims, error) {
			return GoogleClaims{
				Sub: "google-sub-B", Email: "taken@example.com",
				EmailVerified: true, Name: "Impostor",
				Picture: "https://example.com/i.png", Nonce: nonce,
			}, nil
		}
	})

	if _, err := s.CreateGoogleUser(ctx, "taken@example.com", "google-sub-A", "Owner", ""); err != nil {
		t.Fatalf("CreateGoogleUser: %v", err)
	}

	rr := doOAuthStart(t, o, "", nil)
	stateCookie := oauthStateCookieFrom(t, rr)
	cb := doOAuthCallback(t, o, "?state="+stateCookie.Value+"&code=c", stateCookie)
	if cb.Code != http.StatusConflict {
		t.Fatalf("different-sub callback = %d, want 409", cb.Code)
	}
	if got := googleSubOf(t, s, "taken@example.com"); got != "google-sub-A" {
		t.Fatalf("stored google_sub = %q, want google-sub-A (no linking on mismatch)", got)
	}
	if c := oauthSessionCookie(cb); c != nil {
		t.Fatal("rejected callback minted a session")
	}
}

func TestReauthEnumDroppedForDifferentUser(t *testing.T) {
	ctx := context.Background()
	s, o := testOAuth(t, func(o *OAuth) {
		o.Verify = func(ctx context.Context, raw, nonce string) (GoogleClaims, error) {
			return GoogleClaims{
				Sub: "google-sub-other", Email: "other@example.com",
				EmailVerified: true, Name: "Other",
				Picture: "https://example.com/o.png", Nonce: nonce,
			}, nil
		}
	})

	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	u1, err := s.CreateUser(ctx, "deleter@example.com", hash, "Deleter")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	raw, _, err := s.CreateSession(ctx, u1.ID, time.Now().UTC())
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	// delete-account flow started while signed in as U1, but the Google
	// identity resolves to a different user: the enum must be dropped.
	rr := doOAuthStart(t, o, "?return=delete-account", &http.Cookie{Name: "ziflo_session", Value: raw})
	if rr.Code != http.StatusFound {
		t.Fatalf("start = %d, want 302", rr.Code)
	}
	stateCookie := oauthStateCookieFrom(t, rr)
	cb := doOAuthCallback(t, o, "?state="+stateCookie.Value+"&code=c", stateCookie)
	if cb.Code != http.StatusFound {
		t.Fatalf("callback = %d, want 302 (body %q)", cb.Code, cb.Body.String())
	}
	loc := cb.Result().Header.Get("Location")
	if strings.Contains(loc, "view=delete-account") {
		t.Fatalf("redirect %q keeps view=delete-account for the wrong user", loc)
	}

	// Same user resolving its own delete-account flow keeps the enum.
	s2, o2 := testOAuth(t, func(o *OAuth) {
		o.Verify = func(ctx context.Context, raw, nonce string) (GoogleClaims, error) {
			return GoogleClaims{
				Sub: "google-sub-self", Email: "selfdelete@example.com",
				EmailVerified: true, Name: "Self",
				Picture: "https://example.com/s.png", Nonce: nonce,
			}, nil
		}
	})
	u, err := s2.CreateGoogleUser(ctx, "selfdelete@example.com", "google-sub-self", "Self", "")
	if err != nil {
		t.Fatalf("CreateGoogleUser: %v", err)
	}
	raw2, _, err := s2.CreateSession(ctx, u.ID, time.Now().UTC())
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	rr2 := doOAuthStart(t, o2, "?return=delete-account", &http.Cookie{Name: "ziflo_session", Value: raw2})
	sc2 := oauthStateCookieFrom(t, rr2)
	cb2 := doOAuthCallback(t, o2, "?state="+sc2.Value+"&code=c", sc2)
	if cb2.Code != http.StatusFound {
		t.Fatalf("same-user callback = %d, want 302", cb2.Code)
	}
	if loc2 := cb2.Result().Header.Get("Location"); !strings.Contains(loc2, "view=delete-account") {
		t.Fatalf("same-user redirect %q dropped view=delete-account", loc2)
	}
}

func TestEmailNotVerifiedRejected(t *testing.T) {
	ctx := context.Background()
	s, o := testOAuth(t, func(o *OAuth) {
		o.Verify = func(ctx context.Context, raw, nonce string) (GoogleClaims, error) {
			return GoogleClaims{
				Sub: "google-sub-unverified", Email: "unverified@example.com",
				EmailVerified: false, Name: "Unverified",
				Picture: "https://example.com/u.png", Nonce: nonce,
			}, nil
		}
	})

	rr := doOAuthStart(t, o, "", nil)
	stateCookie := oauthStateCookieFrom(t, rr)
	cb := doOAuthCallback(t, o, "?state="+stateCookie.Value+"&code=c", stateCookie)
	if cb.Code != http.StatusForbidden {
		t.Fatalf("unverified callback = %d, want 403", cb.Code)
	}
	if _, err := s.GetUserByEmail(ctx, "unverified@example.com"); err != ErrNotFound {
		t.Fatalf("GetUserByEmail after unverified callback = %v, want ErrNotFound (no user created)", err)
	}
	if c := oauthSessionCookie(cb); c != nil {
		t.Fatal("unverified callback minted a session")
	}
}

func TestGoogleProfileFieldsSanitized(t *testing.T) {
	ctx := context.Background()

	longName := strings.Repeat("n", 300)
	newOAuthWithProfile := func(name, picture, email, sub string) (*Store, *OAuth) {
		return testOAuth(t, func(o *OAuth) {
			o.Verify = func(ctx context.Context, raw, nonce string) (GoogleClaims, error) {
				return GoogleClaims{
					Sub:           sub,
					Email:         email,
					EmailVerified: true, Name: name,
					Picture: picture, Nonce: nonce,
				}, nil
			}
		})
	}

	// javascript: avatar is dropped, overlong name truncated to 100.
	s, o := newOAuthWithProfile(longName, "javascript:alert(1)", "sanitize-js@example.com", "google-sub-js")
	rr := doOAuthStart(t, o, "", nil)
	sc := oauthStateCookieFrom(t, rr)
	cb := doOAuthCallback(t, o, "?state="+sc.Value+"&code=c", sc)
	if cb.Code != http.StatusFound {
		t.Fatalf("callback = %d, want 302 (body %q)", cb.Code, cb.Body.String())
	}
	u, err := s.GetUserByEmail(ctx, "sanitize-js@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	if n := len([]rune(u.Name)); n != 100 {
		t.Fatalf("stored name length = %d runes, want 100", n)
	}
	if u.AvatarURL != "" {
		t.Fatalf("stored avatar_url = %q, want empty for javascript: scheme", u.AvatarURL)
	}

	// Plain http avatar is dropped too.
	s2, o2 := newOAuthWithProfile("Plain", "http://example.com/a.png", "sanitize-http@example.com", "google-sub-http")
	rr2 := doOAuthStart(t, o2, "", nil)
	sc2 := oauthStateCookieFrom(t, rr2)
	if cb2 := doOAuthCallback(t, o2, "?state="+sc2.Value+"&code=c", sc2); cb2.Code != http.StatusFound {
		t.Fatalf("http-avatar callback = %d, want 302", cb2.Code)
	}
	u2, err := s2.GetUserByEmail(ctx, "sanitize-http@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	if u2.AvatarURL != "" {
		t.Fatalf("stored avatar_url = %q, want empty for http:// URL", u2.AvatarURL)
	}

	// https with a host is kept.
	s3, o3 := newOAuthWithProfile("Kept", "https://example.com/a.png", "sanitize-https@example.com", "google-sub-https")
	rr3 := doOAuthStart(t, o3, "", nil)
	sc3 := oauthStateCookieFrom(t, rr3)
	if cb3 := doOAuthCallback(t, o3, "?state="+sc3.Value+"&code=c", sc3); cb3.Code != http.StatusFound {
		t.Fatalf("https-avatar callback = %d, want 302", cb3.Code)
	}
	u3, err := s3.GetUserByEmail(ctx, "sanitize-https@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	if u3.AvatarURL != "https://example.com/a.png" {
		t.Fatalf("stored avatar_url = %q, want the https URL kept", u3.AvatarURL)
	}
}

func TestGoogleRoutesUnconfiguredReturn503(t *testing.T) {
	s := testStore(t)
	unconfigured := NewOAuth(s, NewStateStore(), "", "", "", false)

	rr := doOAuthStart(t, unconfigured, "", nil)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured start = %d, want 503", rr.Code)
	}
	if got := oauthErrorCode(t, rr); got != "oauth_not_configured" {
		t.Fatalf("unconfigured start code = %q, want oauth_not_configured", got)
	}
	cb := doOAuthCallback(t, unconfigured, "?state=x&code=c", nil)
	if cb.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured callback = %d, want 503", cb.Code)
	}
	if got := oauthErrorCode(t, cb); got != "oauth_not_configured" {
		t.Fatalf("unconfigured callback code = %q, want oauth_not_configured", got)
	}
}

func TestCallbackRedirectsToAppRoute(t *testing.T) {
	ctx := context.Background()
	s, o := testOAuth(t, func(o *OAuth) {
		o.Verify = func(ctx context.Context, raw, nonce string) (GoogleClaims, error) {
			return GoogleClaims{
				Sub: "google-sub-approute", Email: "approute@example.com",
				EmailVerified: true, Name: "App Route User", Nonce: nonce,
			}, nil
		}
	})
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if _, err := s.CreateUser(ctx, "approute@example.com", hash, "App Route User"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	rr := doOAuthStart(t, o, "", nil)
	stateCookie := oauthStateCookieFrom(t, rr)
	cb := doOAuthCallback(t, o, "?state="+stateCookie.Value+"&code=c", stateCookie)
	if cb.Code != http.StatusFound {
		t.Fatalf("callback = %d, want 302 (body %q)", cb.Code, cb.Body.String())
	}
	loc := cb.Result().Header.Get("Location")
	if !strings.HasPrefix(loc, "/app") {
		t.Fatalf("callback redirect %q must land on the app route, not the landing page", loc)
	}
}
