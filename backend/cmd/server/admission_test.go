package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"ziflo/backend/internal/auth"
	"ziflo/backend/internal/config"
)

func testCfg() *config.Config {
	return &config.Config{
		GeminiModel:      "models/gemini-3.8-live",
		AllowedOrigins:   []string{"https://ok.example.com"},
		WSReadLimitBytes: 1024,
		WSIdleTimeout:    5 * time.Second,
		MaxSessionsPerIP: 8,
		MaxTotalSessions: 8,
		// Handler tests exercise validation/concurrency, not rate limits:
		// the race test alone registers 8 times from one IP. The limits
		// themselves are covered by the auth unit tests and the dedicated
		// 429 tests below with their own low-limit configs.
		RegisterPerIPPerHour: 1000,
		// Usage-handler tests read these production defaults through the
		// same handler the FE pre-flight hits; every other route ignores
		// them, so existing tests are unaffected.
		DailyCallsPerUser: 50,
		MaxCallSeconds:    900,
		DailyCallMinutes:  240,
		// BYOK fixtures: a fixed test KEK so key routes and the WS key
		// resolution path are exercised in tests exactly as in production.
		KeyEncryptionKey: testKEK,
		Env:              "dev",
	}
}

// testKEK is a fixed base64 32-byte key for tests only. It never protects
// real data.
const testKEK = "emlmbG8tdGVzdC1rZWstMzItYnl0ZXMtbG9uZyEhISE="

// testGeminiKey is a format-valid fake provider key. It is never dialed.
const testGeminiKey = "test-fixture-key-not-a-credential-0001"

// admissionAuthed builds an isolated-DB store and a session cookie for it,
// so the transport guards are asserted through the same mandatory-session
// gate production uses. There is no localhost bypass: every dial below
// carries a real session row.
func admissionAuthed(t *testing.T, cfg *config.Config) (*auth.Store, *http.Cookie) {
	t.Helper()
	store, _ := authTestSetup(t)
	h := newHandler(cfg, nil, store)
	rr := doAuthRequest(t, h, http.MethodPost, "/auth/register",
		`{"email":"admission@example.com","password":"correct horse battery staple"}`, nil, true)
	if rr.Code != http.StatusCreated {
		t.Fatalf("register = %d, want 201 (body %q)", rr.Code, rr.Body.String())
	}
	return store, sessionCookieFrom(t, rr)
}

// wsHeaders builds the dial headers for an authed browser client: session
// cookie plus Origin. An empty origin sends no Origin header at all.
func wsHeaders(cookie *http.Cookie, origin string) http.Header {
	h := http.Header{}
	if cookie != nil {
		h.Set("Cookie", cookie.Name+"="+cookie.Value)
	}
	if origin != "" {
		h.Set("Origin", origin)
	}
	return h
}

// serveAdmitted wires the real admission path to a handler that reads one
// frame and reports its length, so the transport guards can be asserted
// without dialing Gemini.
func serveAdmitted(t *testing.T, cfg *config.Config, store *auth.Store, out chan<- string) *httptest.Server {
	t.Helper()
	adm := newAdmission(cfg, store)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, _, release, ok := adm.admit(w, r)
		if !ok {
			return
		}
		defer release()
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, msg, err := conn.ReadMessage()
		if err != nil {
			out <- "err"
			return
		}
		out <- fmt.Sprintf("len=%d", len(msg))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func wsURLFor(srv *httptest.Server, token string) string {
	u := "ws" + strings.TrimPrefix(srv.URL, "http")
	if token != "" {
		u += "?token=" + token
	}
	return u
}

func TestAdmissionRejectsDisallowedOrigin(t *testing.T) {
	cfg := testCfg()
	store, cookie := admissionAuthed(t, cfg)
	out := make(chan string, 1)
	srv := serveAdmitted(t, cfg, store, out)

	if conn, _, err := websocket.DefaultDialer.Dial(wsURLFor(srv, ""), wsHeaders(cookie, "https://evil.example.com")); err == nil {
		conn.Close()
		t.Fatal("handshake with a disallowed Origin must be rejected")
	}

	conn, _, err := websocket.DefaultDialer.Dial(wsURLFor(srv, ""), wsHeaders(cookie, "https://ok.example.com"))
	if err != nil {
		t.Fatalf("handshake with an allowed Origin must succeed: %v", err)
	}
	_ = conn.WriteMessage(websocket.TextMessage, []byte("hi"))
	if got := <-out; got != "len=2" {
		t.Fatalf("allowed connection read %q, want len=2", got)
	}
	conn.Close()

	// No session cookie: the mandatory-session gate rejects before the
	// transport guards run, with no localhost bypass.
	if conn, resp, err := websocket.DefaultDialer.Dial(wsURLFor(srv, ""), wsHeaders(nil, "https://ok.example.com")); err == nil {
		conn.Close()
		t.Fatal("handshake without a session must be rejected")
	} else if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing session status = %v, want 401", resp)
	}
}

func TestAdmissionRequiresClientTokenWhenConfigured(t *testing.T) {
	cfg := testCfg()
	cfg.ClientToken = "s3cret"
	store, cookie := admissionAuthed(t, cfg)
	out := make(chan string, 2)
	srv := serveAdmitted(t, cfg, store, out)

	if conn, resp, err := websocket.DefaultDialer.Dial(wsURLFor(srv, ""), wsHeaders(cookie, "https://ok.example.com")); err == nil {
		conn.Close()
		t.Fatal("handshake without the client token must be rejected")
	} else if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing token status = %v, want 401", resp)
	}

	conn, _, err := websocket.DefaultDialer.Dial(wsURLFor(srv, "s3cret"), wsHeaders(cookie, "https://ok.example.com"))
	if err != nil {
		t.Fatalf("handshake with the client token must succeed: %v", err)
	}
	_ = conn.WriteMessage(websocket.TextMessage, []byte("ok"))
	if got := <-out; got != "len=2" {
		t.Fatalf("authorized connection read %q, want len=2", got)
	}
	conn.Close()

	if conn, resp, err := websocket.DefaultDialer.Dial(wsURLFor(srv, "wrong"), wsHeaders(cookie, "https://ok.example.com")); err == nil {
		conn.Close()
		t.Fatal("handshake with a wrong client token must be rejected")
	} else if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong token status = %v, want 401", resp)
	}
}

// One oversized frame must be rejected before it is buffered, not after.
func TestAdmissionEnforcesReadLimit(t *testing.T) {
	cfg := testCfg()
	cfg.WSReadLimitBytes = 1024
	store, cookie := admissionAuthed(t, cfg)
	out := make(chan string, 1)
	srv := serveAdmitted(t, cfg, store, out)

	conn, _, err := websocket.DefaultDialer.Dial(wsURLFor(srv, ""), wsHeaders(cookie, "https://ok.example.com"))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	if err := conn.WriteMessage(websocket.TextMessage, make([]byte, 64*1024)); err != nil {
		t.Fatalf("client write: %v", err)
	}
	select {
	case got := <-out:
		if got != "err" {
			t.Fatalf("oversized frame was accepted (%s); read limit is not enforced", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not reject the oversized frame")
	}
}

func TestAdmissionCapsConcurrentSessionsPerIP(t *testing.T) {
	cfg := testCfg()
	cfg.MaxSessionsPerIP = 1
	store, cookie := admissionAuthed(t, cfg)
	srv := serveAdmitted(t, cfg, store, make(chan string, 2))

	first, _, err := websocket.DefaultDialer.Dial(wsURLFor(srv, ""), wsHeaders(cookie, "https://ok.example.com"))
	if err != nil {
		t.Fatalf("first dial: %v", err)
	}
	defer first.Close()

	if conn, resp, err := websocket.DefaultDialer.Dial(wsURLFor(srv, ""), wsHeaders(cookie, "https://ok.example.com")); err == nil {
		conn.Close()
		t.Fatal("second session from the same IP must be rejected")
	} else if resp == nil || resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second session status = %v, want 429", resp)
	}
}

func TestReadinessTracksBYOCCredentials(t *testing.T) {
	cfg := testCfg()
	cfg.DatabaseURL = "postgres://unit-test"
	h := newHandler(cfg, nil, nil)

	// dev + platform key: the local convenience path is usable.
	cfg.Env = "dev"
	cfg.GeminiAPIKey = "key"
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/ready", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("/ready in dev with a platform key = %d, want 200", rr.Code)
	}

	// dev with neither a platform key nor a KEK cannot dial anything.
	cfg.GeminiAPIKey = ""
	cfg.KeyEncryptionKey = ""
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/ready", nil))
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("/ready in dev with no credentials = %d, want 503", rr.Code)
	}

	// Production (pure BYOK): the KEK alone is enough; no platform key needed.
	cfg.Env = "production"
	cfg.KeyEncryptionKey = testKEK
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/ready", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("/ready in prod with a KEK = %d, want 200 (body %s)", rr.Code, rr.Body.String())
	}

	// Production without a KEK cannot open any stored key.
	cfg.KeyEncryptionKey = ""
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/ready", nil))
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("/ready in prod without a KEK = %d, want 503", rr.Code)
	}
}

func TestReadinessReportsMissingDatabase(t *testing.T) {
	cfg := testCfg()
	cfg.GeminiAPIKey = "key"
	// testCfg has no DatabaseURL: readiness must fail closed with the
	// machine-readable reason, while /health stays DB-free.
	h := newHandler(cfg, nil, nil)

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/ready", nil))
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("/ready with no DB URL = %d, want 503", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "missing_database") {
		t.Fatalf("/ready body = %q, want reason missing_database", rr.Body.String())
	}

	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("/health with no DB URL = %d, want 200", rr.Code)
	}
}

func TestReadinessReportsUnavailableDatabase(t *testing.T) {
	cfg := testCfg()
	cfg.GeminiAPIKey = "key"
	cfg.DatabaseURL = "postgres://unit-test"
	h := readinessHandler(cfg, func(context.Context) error { return errors.New("dial failed") })

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/ready", nil))
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("/ready with failing DB = %d, want 503", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "database_unavailable") {
		t.Fatalf("/ready body = %q, want reason database_unavailable", rr.Body.String())
	}
}

func TestMetricsTokenGate(t *testing.T) {
	cfg := testCfg()
	cfg.MetricsToken = "m3trics"
	h := newHandler(cfg, nil, nil)

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("/metrics without a token = %d, want 401", rr.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("Authorization", "Bearer m3trics")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("/metrics with a token = %d, want 200", rr.Code)
	}
}

func TestSecurityHeaders(t *testing.T) {
	cfg := testCfg()
	h := newHandler(cfg, nil, nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/health", nil))
	if got := rr.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
}
