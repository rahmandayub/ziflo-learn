package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"ziflo/backend/internal/auth"
	"ziflo/backend/internal/config"
)

// WS gating tests (design §7/§8): mandatory session at upgrade, origin
// matrix as a primary control, in-socket refusals after the upgrade, and the
// call lifecycle (reserve → charge → dial → track → heartbeat → release).
// Every test runs against an isolated throwaway database via authTestSetup,
// following the existing cmd/server pattern.

// wsHarness builds an isolated-DB store, appDeps with a test-controlled dial,
// and an httptest server exposing /ws/live plus the auth routes (register,
// login, logout, me) so multi-session flows go through the real handlers.
type wsHarness struct {
	store *auth.Store
	deps  *appDeps
	srv   *httptest.Server
	wsURL string
}

func newWSHarness(t *testing.T, cfg *config.Config) *wsHarness {
	t.Helper()
	store, _ := authTestSetup(t)
	d := &appDeps{
		cfg:         cfg,
		store:       store,
		limiter:     auth.NewLimiter(cfg.RegisterPerIPPerHour),
		sem:         auth.NewSemaphore(auth.Argon2MaxConcurrent),
		live:        NewLiveRegistry(),
		breaker:     NewGlobalBreaker(cfg.DailyCallsGlobal),
		adm:         newAdmission(cfg, store),
		resumeStore: NewResumeStore(DefaultResumeTTL),
	}
	// BYOK: the gate resolves a per-user key before charging. The harness
	// installs the same test KEK the real server builds from config.
	if box, err := auth.NewSecretBox(cfg.KeyEncryptionKey); err == nil {
		d.secretBox = box
	}
	// Heartbeats stay quiet unless a test opts into short ticks: the
	// production default (one write per minute) would otherwise interfere
	// with the short-lived stubbed calls below.
	d.wsHeartbeatInterval = time.Hour
	mux := http.NewServeMux()
	mux.HandleFunc("/ws/live", d.handleWSLive)
	d.routes(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &wsHarness{
		store: store,
		deps:  d,
		srv:   srv,
		wsURL: "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/live",
	}
}

// blockDial returns a dialServe stub that signals started, then reads until
// the browser side goes away: a client close ends the call, and the
// registry's forced-close hook (conn.Close) unblocks the read the same way.
func blockDial(started chan<- struct{}) func(context.Context, *wsCall) error {
	return func(_ context.Context, call *wsCall) error {
		if started != nil {
			close(started)
		}
		for {
			if _, _, err := call.conn.ReadMessage(); err != nil {
				return nil
			}
		}
	}
}

func (h *wsHarness) register(t *testing.T, email string) *http.Cookie {
	t.Helper()
	reqBody := `{"email":"` + email + `","password":"correct horse battery staple"}`
	req, _ := http.NewRequest(http.MethodPost, h.srv.URL+"/auth/register", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "Ziflo")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("register %s: %v", email, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register %s = %d, want 201", email, resp.StatusCode)
	}
	// BYOK: every registered test user gets a stored key, so the gate's
	// key resolution succeeds and each test keeps asserting the cost-control
	// behaviour it was written for rather than a key_required refusal.
	h.storeTestKey(t, email)
	for _, c := range resp.Cookies() {
		if c.Name == "ziflo_session" {
			return c
		}
	}
	t.Fatalf("register %s: no ziflo_session cookie", email)
	return nil
}

func (h *wsHarness) login(t *testing.T, email string) *http.Cookie {
	t.Helper()
	reqBody := `{"email":"` + email + `","password":"correct horse battery staple"}`
	req, _ := http.NewRequest(http.MethodPost, h.srv.URL+"/auth/login", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "Ziflo")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("login %s: %v", email, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login %s = %d, want 200", email, resp.StatusCode)
	}
	for _, c := range resp.Cookies() {
		if c.Name == "ziflo_session" {
			return c
		}
	}
	t.Fatalf("login %s: no ziflo_session cookie", email)
	return nil
}

// storeTestKey seals testGeminiKey for the named user through the same store
// and KEK the production gate uses. Tests that assert the keyless path create
// their user through the store directly instead of calling register.
func (h *wsHarness) storeTestKey(t *testing.T, email string) {
	t.Helper()
	if h.deps.secretBox == nil {
		t.Fatal("harness secretBox is nil")
	}
	uid := userIDOf(t, h, email)
	nonce, ct, err := h.deps.secretBox.Seal([]byte(testGeminiKey), []byte(uid.String()))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if _, err := h.store.SetUserAPIKey(context.Background(), uid, h.deps.secretBox.Version(), nonce, ct, auth.Last4Of(testGeminiKey)); err != nil {
		t.Fatalf("SetUserAPIKey: %v", err)
	}
}

func userIDOf(t *testing.T, h *wsHarness, email string) uuid.UUID {
	t.Helper()
	u, err := h.store.GetUserByEmail(context.Background(), email)
	if err != nil {
		t.Fatalf("GetUserByEmail %s: %v", email, err)
	}
	return u.ID
}

// dialWS opens /ws/live with the given session cookie and Origin. An empty
// origin sends no Origin header at all (like a non-browser tool).
func (h *wsHarness) dialWS(cookie *http.Cookie, origin string) (*websocket.Conn, *http.Response, error) {
	return h.dialWSWithQuery(cookie, origin, "")
}

// dialWSWithQuery opens /ws/live with an optional raw query string.
func (h *wsHarness) dialWSWithQuery(cookie *http.Cookie, origin, rawQuery string) (*websocket.Conn, *http.Response, error) {
	header := http.Header{}
	if cookie != nil {
		header.Set("Cookie", cookie.Name+"="+cookie.Value)
	}
	if origin != "" {
		header.Set("Origin", origin)
	}
	target := h.wsURL
	if rawQuery != "" {
		target += "?" + rawQuery
	}
	return websocket.DefaultDialer.Dial(target, header)
}

// readWSErrorCode reads the next frame and returns its error code. Refusal
// frames are {"type":"error","code":"..."} sent before the close.
func readWSErrorCode(t *testing.T, conn *websocket.Conn) string {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, msg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read refusal frame: %v", err)
	}
	var frame struct {
		Type string `json:"type"`
		Code string `json:"code"`
	}
	if err := json.Unmarshal(msg, &frame); err != nil {
		t.Fatalf("refusal frame is not JSON: %q", msg)
	}
	if frame.Type != "error" {
		t.Fatalf("refusal frame type = %q, want error (body %q)", frame.Type, msg)
	}
	return frame.Code
}

// expectStillOpen fails when the socket is already closed: a live socket
// blocks until the deadline, a closed one fails immediately.
func expectStillOpen(t *testing.T, conn *websocket.Conn, what string) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	_, _, err := conn.ReadMessage()
	if err == nil {
		t.Fatalf("%s: unexpected frame on an idle socket", what)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return
	}
	t.Fatalf("%s: socket closed, want still open (err %v)", what, err)
}

// expectClosedSoon fails when the socket stays readable past the deadline:
// a forced close must surface as a read error, never silence.
func expectClosedSoon(t *testing.T, conn *websocket.Conn, what string) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, _, err := conn.ReadMessage()
	if err == nil {
		t.Fatalf("%s: socket still open, want closed", what)
	}
}

func TestWSRejectsMissingSession(t *testing.T) {
	cfg := testCfg()
	h := newWSHarness(t, cfg)
	h.deps.dialServe = blockDial(nil)

	// No cookie at all: the upgrade is rejected with 401 before anything is
	// admitted. Browsers cannot read the rejection, so the JSON body is for
	// tools and for the FE pre-flight contract.
	if conn, resp, err := h.dialWS(nil, "https://ok.example.com"); err == nil {
		conn.Close()
		t.Fatal("WS without a session upgraded, want 401 auth_required")
	} else if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("WS without a session status = %v, want 401", resp)
	}

	// A forged cookie is the same 401: existence is never distinguished.
	bogus := &http.Cookie{Name: "ziflo_session", Value: "not-a-real-token"}
	if conn, resp, err := h.dialWS(bogus, "https://ok.example.com"); err == nil {
		conn.Close()
		t.Fatal("WS with a forged session upgraded, want 401 auth_required")
	} else if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("WS with a forged session status = %v, want 401", resp)
	}

	// The plain-HTTP shape carries the machine-readable code (the WS
	// handshake response body is not reliably readable, so assert it here).
	req := httptest.NewRequest(http.MethodGet, "/ws/live", nil)
	req.Header.Set("Origin", "https://ok.example.com")
	rr := httptest.NewRecorder()
	h.deps.handleWSLive(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("GET /ws/live without session = %d, want 401", rr.Code)
	}
	var payload map[string]string
	if err := json.NewDecoder(rr.Body).Decode(&payload); err != nil {
		t.Fatalf("401 body is not JSON: %v", err)
	}
	if payload["code"] != "auth_required" {
		t.Fatalf("401 code = %q, want auth_required (body %q)", payload["code"], rr.Body.String())
	}
}

func TestWSOriginMatrix(t *testing.T) {
	cfg := testCfg()
	h := newWSHarness(t, cfg)
	cookie := h.register(t, "origin-matrix@example.com")

	dial := func(origin string) (*websocket.Conn, *http.Response, error) {
		return h.dialWS(cookie, origin)
	}

	// Allowed origin upgrades (dial blocks in the stub; close it right away).
	started := make(chan struct{})
	h.deps.dialServe = blockDial(started)
	conn, _, err := dial("https://ok.example.com")
	if err != nil {
		t.Fatalf("allowed origin dial: %v", err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("allowed origin call never started")
	}
	conn.Close()

	// Foreign origin is rejected at the handshake.
	if conn, resp, err := dial("https://evil.example.com"); err == nil {
		conn.Close()
		t.Fatal("foreign origin upgraded, want handshake rejection")
	} else if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin status = %v, want 403", resp)
	}

	// Same-site-different-port is a different origin and is rejected: the
	// cookie's SameSite=Lax does not judge port, the allowlist does.
	if conn, resp, err := dial("https://ok.example.com:8443"); err == nil {
		conn.Close()
		t.Fatal("same-site-different-port origin upgraded, want rejection")
	} else if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("same-site-different-port status = %v, want 403", resp)
	}

	// Empty Origin is rejected while ZIFLO_ALLOW_NO_ORIGIN is unset: a
	// missing header must not widen access for browser clients.
	if conn, resp, err := h.dialWS(cookie, ""); err == nil {
		conn.Close()
		t.Fatal("empty origin upgraded with the flag unset, want rejection")
	} else if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("empty origin status = %v, want 403", resp)
	}
}

func TestWSAllowsEmptyOriginWhenFlagSet(t *testing.T) {
	cfg := testCfg()
	cfg.AllowNoOrigin = true
	h := newWSHarness(t, cfg)
	cookie := h.register(t, "no-origin-tool@example.com")

	// Tools (and tests) with no Origin header upgrade when the flag is set.
	started := make(chan struct{})
	h.deps.dialServe = blockDial(started)
	conn, resp, err := h.dialWS(cookie, "")
	if err != nil {
		t.Fatalf("empty origin dial with the flag set: %v (resp %v)", err, resp)
	}
	defer conn.Close()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("empty-origin call never started with the flag set")
	}
}

func TestSecondCallGetsInSocketRefusal(t *testing.T) {
	cfg := testCfg()
	h := newWSHarness(t, cfg)
	cookie := h.register(t, "second-call@example.com")

	started := make(chan struct{})
	h.deps.dialServe = blockDial(started)
	first, _, err := h.dialWS(cookie, "https://ok.example.com")
	if err != nil {
		t.Fatalf("first dial: %v", err)
	}
	defer first.Close()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("first call never started")
	}

	// The second upgrade succeeds (browsers cannot read a handshake
	// rejection), then the server refuses inside the socket and closes.
	second, _, err := h.dialWS(cookie, "https://ok.example.com")
	if err != nil {
		t.Fatalf("second dial must upgrade before the in-socket refusal: %v", err)
	}
	defer second.Close()
	if got := readWSErrorCode(t, second); got != "call_already_active" {
		t.Fatalf("second call code = %q, want call_already_active", got)
	}
	expectClosedSoon(t, second, "second call after refusal")

	// The refused call never spent quota: the first minute belongs to the
	// admitted call only.
	usage, err := h.store.Usage(context.Background(), userIDOf(t, h, "second-call@example.com"), time.Now().UTC(), cfg.DailyCallsPerUser, cfg.DailyCallMinutes)
	if err != nil {
		t.Fatalf("Usage: %v", err)
	}
	if usage.DailyCalls != 1 {
		t.Fatalf("DailyCalls after refused second call = %d, want 1", usage.DailyCalls)
	}
}

func TestRefusedCallStealsNoSlot(t *testing.T) {
	cfg := testCfg()
	h := newWSHarness(t, cfg)
	const email = "no-steal@example.com"
	cookie := h.register(t, email)
	uid := userIDOf(t, h, email)

	started := make(chan struct{})
	h.deps.dialServe = blockDial(started)
	connA, _, err := h.dialWS(cookie, "https://ok.example.com")
	if err != nil {
		t.Fatalf("first dial: %v", err)
	}
	defer connA.Close()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("first call never started")
	}

	// The refused second call must not disturb the first: its handler
	// return runs the deferred releases, and releasing a slot it never
	// held would evict the live call (the pre-fix bug).
	connB, _, err := h.dialWS(cookie, "https://ok.example.com")
	if err != nil {
		t.Fatalf("second dial must upgrade before the in-socket refusal: %v", err)
	}
	defer connB.Close()
	if got := readWSErrorCode(t, connB); got != "call_already_active" {
		t.Fatalf("second call code = %q, want call_already_active", got)
	}
	expectClosedSoon(t, connB, "second call after refusal")

	// Poll past the refused handler's return: the live slot must survive.
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if !h.deps.live.IsActive(uid) {
			t.Fatal("live call lost its slot when the refused call returned (slot theft)")
		}
		time.Sleep(10 * time.Millisecond)
	}
	expectStillOpen(t, connA, "first call after refused second call")

	// Normal end still frees the slot: closing the browser ends the stub,
	// and the deferred release runs exactly once.
	connA.Close()
	released := time.Now().Add(5 * time.Second)
	for h.deps.live.IsActive(uid) && time.Now().Before(released) {
		time.Sleep(10 * time.Millisecond)
	}
	if h.deps.live.IsActive(uid) {
		t.Fatal("slot still held after the live call closed (release lost)")
	}
}

func TestBreakerRefusalSendsQuotaFrame(t *testing.T) {
	cfg := testCfg()
	cfg.DailyCallsGlobal = 1
	h := newWSHarness(t, cfg)
	const email = "breaker-frame@example.com"
	cookie := h.register(t, email)
	uid := userIDOf(t, h, email)

	// First call trips the process-wide breaker for the UTC day.
	started := make(chan struct{})
	h.deps.dialServe = blockDial(started)
	first, _, err := h.dialWS(cookie, "https://ok.example.com")
	if err != nil {
		t.Fatalf("first dial: %v", err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("first call never started")
	}
	first.Close()
	released := time.Now().Add(5 * time.Second)
	for h.deps.live.IsActive(uid) && time.Now().Before(released) {
		time.Sleep(10 * time.Millisecond)
	}
	if h.deps.live.IsActive(uid) {
		t.Fatal("first call slot not released after close")
	}

	// Second call: the breaker refuses before ChargeCall, and the refusal
	// arrives as the in-socket quota_exceeded frame (browsers cannot read a
	// handshake rejection), not a silent close.
	h.deps.dialServe = blockDial(nil)
	second, _, err := h.dialWS(cookie, "https://ok.example.com")
	if err != nil {
		t.Fatalf("second dial must upgrade before the in-socket refusal: %v", err)
	}
	defer second.Close()
	if got := readWSErrorCode(t, second); got != "quota_exceeded" {
		t.Fatalf("breaker refusal code = %q, want quota_exceeded", got)
	}
	expectClosedSoon(t, second, "call after breaker refusal")

	// The refused call never touched the per-user counter: only the first
	// call was charged.
	usage, err := h.store.Usage(context.Background(), uid, time.Now().UTC(), cfg.DailyCallsPerUser, cfg.DailyCallMinutes)
	if err != nil {
		t.Fatalf("Usage: %v", err)
	}
	if usage.DailyCalls != 1 {
		t.Fatalf("DailyCalls after breaker refusal = %d, want 1 (charge skipped)", usage.DailyCalls)
	}
}

func TestLogoutClosesOnlyThatSession(t *testing.T) {
	cfg := testCfg()
	h := newWSHarness(t, cfg)
	const email = "logout-scope@example.com"
	cookieA := h.register(t, email)
	cookieB := h.login(t, email)

	started := make(chan struct{})
	h.deps.dialServe = blockDial(started)
	connA, _, err := h.dialWS(cookieA, "https://ok.example.com")
	if err != nil {
		t.Fatalf("dial A: %v", err)
	}
	defer connA.Close()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("call A never started")
	}

	logout := func(cookie *http.Cookie) int {
		req, _ := http.NewRequest(http.MethodPost, h.srv.URL+"/auth/logout", nil)
		req.AddCookie(cookie)
		req.Header.Set("X-Requested-With", "Ziflo")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("logout: %v", err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}

	// Logging out B (which holds no call) is a no-op for A's live socket:
	// revocation is scoped to the logged-out session only.
	if code := logout(cookieB); code != http.StatusNoContent {
		t.Fatalf("logout B = %d, want 204", code)
	}
	expectStillOpen(t, connA, "call A after logout of session B")

	// Logging out A force-closes only A's socket.
	if code := logout(cookieA); code != http.StatusNoContent {
		t.Fatalf("logout A = %d, want 204", code)
	}
	expectClosedSoon(t, connA, "call A after logout of session A")

	// The slot is free again: a fresh login for the same user opens a call
	// and it stays open. (B's own cookie died with its logout above, which
	// is the point of per-session revocation.)
	cookieC := h.login(t, email)
	startedC := make(chan struct{})
	h.deps.dialServe = blockDial(startedC)
	connC, _, err := h.dialWS(cookieC, "https://ok.example.com")
	if err != nil {
		t.Fatalf("dial C after A logout: %v", err)
	}
	defer connC.Close()
	select {
	case <-startedC:
	case <-time.After(5 * time.Second):
		t.Fatal("call C never started after A logout")
	}
	expectStillOpen(t, connC, "call C after A logout")
}

func TestLinkHookWiringClosesUserWS(t *testing.T) {
	store, _ := authTestSetup(t)
	d := newAppDeps(testCfg(), nil, store)
	if d.oauth == nil || d.oauth.OnSessionsRevoked == nil {
		t.Fatal("OnSessionsRevoked hook is not wired (account linking would leave live calls open)")
	}
	uid, sid := uuid.New(), uuid.New()
	closed := make(chan struct{})
	if !d.live.Reserve(uid) {
		t.Fatal("Reserve = false, want true")
	}
	if !d.live.track(sid, uid, func() { close(closed) }) {
		t.Fatal("track = false, want true")
	}
	// The OAuth linking path fires this hook after revoking every session
	// row of the user; the live call must die with it.
	d.oauth.OnSessionsRevoked(uid)
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("linked user's live call was not closed by the hook")
	}
	if d.live.IsActive(uid) {
		t.Fatal("IsActive after link hook = true, want false")
	}
}

func TestLinkOrDeleteClosesAllUserWS(t *testing.T) {
	cfg := testCfg()
	h := newWSHarness(t, cfg)
	const email = "link-close@example.com"
	cookieA := h.register(t, email)
	cookieB := h.login(t, email)

	// A second user holds a live call throughout: the link/delete close is
	// per-user, and this control call must survive it.
	cookieOther := h.register(t, "link-close-other@example.com")

	linkSim := func(uid uuid.UUID) {
		t.Helper()
		// Mirror the account-linking path (OAuth resolveExisting →
		// LinkGoogle revokes every session row, then OnSessionsRevoked
		// closes every live WS of that user).
		if err := h.store.RevokeUserSessions(context.Background(), uid); err != nil {
			t.Fatalf("RevokeUserSessions: %v", err)
		}
		h.deps.live.CloseByUser(uid)
	}
	authedGet := func(cookie *http.Cookie) int {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, h.srv.URL+"/auth/me", nil)
		req.AddCookie(cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET /auth/me: %v", err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}

	// First live call for the user (session A) plus the control call.
	h.deps.dialServe = blockDial(nil)
	connA, _, err := h.dialWS(cookieA, "https://ok.example.com")
	if err != nil {
		t.Fatalf("dial A: %v", err)
	}
	defer connA.Close()
	connOther, _, err := h.dialWS(cookieOther, "https://ok.example.com")
	if err != nil {
		t.Fatalf("dial other user: %v", err)
	}
	defer connOther.Close()
	// Both calls are live: neither may see a refusal frame.
	expectStillOpen(t, connA, "call A before link")
	expectStillOpen(t, connOther, "control call before link")

	// Link: the first socket dies by CloseByUser, the untouched session B
	// is revoked with it, and the other user's call is unaffected. (Two
	// same-user live calls cannot coexist — the one-call rule, proven by
	// TestSecondCallGetsInSocketRefusal — so "both sockets" is the live
	// call plus every session row.)
	uid := userIDOf(t, h, email)
	linkSim(uid)
	expectClosedSoon(t, connA, "call A after link revocation")
	expectStillOpen(t, connOther, "control call after another user's link")
	if code := authedGet(cookieB); code != http.StatusUnauthorized {
		t.Fatalf("GET /auth/me with session B after link = %d, want 401 (revoked)", code)
	}
	if _, _, err := h.dialWS(cookieB, "https://ok.example.com"); err == nil {
		t.Fatal("dial with revoked session B upgraded, want 401")
	}

	// Second socket, same user: a fresh login still works (linking keeps
	// the account), the new live call is closed by the delete path too.
	// DELETE /me/account (Task 12) cascades sessions+usage; CloseByUser
	// ends the call — simulated here with the same two primitives.
	cookieC := h.login(t, email)
	connC, _, err := h.dialWS(cookieC, "https://ok.example.com")
	if err != nil {
		t.Fatalf("dial C after link: %v", err)
	}
	defer connC.Close()
	expectStillOpen(t, connC, "call C after link")
	if err := h.store.DeleteUser(context.Background(), uid); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	h.deps.live.CloseByUser(uid)
	expectClosedSoon(t, connC, "call C after account deletion")
	expectStillOpen(t, connOther, "control call after another user's deletion")
	if code := authedGet(cookieC); code != http.StatusUnauthorized {
		t.Fatalf("GET /auth/me with session C after deletion = %d, want 401 (cascaded)", code)
	}
}

func TestDeletionDuringCallIgnoresStaleUsageWrites(t *testing.T) {
	cfg := testCfg()
	h := newWSHarness(t, cfg)
	const email = "delete-mid-call@example.com"
	h.register(t, email)
	ctx := context.Background()
	uid := userIDOf(t, h, email)
	day := time.Now().UTC()

	if _, err := h.store.ChargeCall(ctx, uid, day, cfg.DailyCallsPerUser, cfg.DailyCallMinutes); err != nil {
		t.Fatalf("ChargeCall: %v", err)
	}
	// The account (and its call_usage row via cascade) disappears while a
	// heartbeat tick is in flight.
	if err := h.store.DeleteUser(ctx, uid); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}

	outcome, err := h.deps.heartbeatOnce(ctx, uid, day)
	if err != nil {
		t.Fatalf("heartbeatOnce after account deletion surfaced %v, want nil (already gone)", err)
	}
	if outcome != heartbeatGone {
		t.Fatalf("heartbeatOnce after account deletion = %v, want heartbeatGone", outcome)
	}
}

func TestDialFailureRefundsQuota(t *testing.T) {
	cfg := testCfg()
	h := newWSHarness(t, cfg)
	const email = "dial-fail@example.com"
	cookie := h.register(t, email)
	uid := userIDOf(t, h, email)

	h.deps.dialServe = func(context.Context, *wsCall) error {
		return errors.New("gemini dial refused")
	}
	conn, _, err := h.dialWS(cookie, "https://ok.example.com")
	if err != nil {
		t.Fatalf("dial must upgrade before the dial failure: %v", err)
	}
	defer conn.Close()
	expectClosedSoon(t, conn, "call after dial failure")

	// The learner is not charged for a call that never connected.
	usage, err := h.store.Usage(context.Background(), uid, time.Now().UTC(), cfg.DailyCallsPerUser, cfg.DailyCallMinutes)
	if err != nil {
		t.Fatalf("Usage: %v", err)
	}
	if usage.DailyCalls != 0 || usage.DailyMinutes != 0 {
		t.Fatalf("usage after dial failure = %+v, want zeros (refunded)", usage)
	}
	// The slot is free: a retry with a working dial is admitted.
	started := make(chan struct{})
	h.deps.dialServe = blockDial(started)
	retry, _, err := h.dialWS(cookie, "https://ok.example.com")
	if err != nil {
		t.Fatalf("retry dial after refund: %v", err)
	}
	defer retry.Close()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("retry call never started (slot leaked?)")
	}
}

// TestKeylessCallIsRefusedWithoutCharge covers the BYOK gate on the real
// production dial path: a user with no stored key gets key_required before
// anything is charged, and the registry slot is released so a retry works.
// (The pre-BYOK variant of this test relied on Session.Start failing because
// the platform key was missing; that state no longer exists.)
func TestKeylessCallIsRefusedWithoutCharge(t *testing.T) {
	cfg := testCfg()
	h := newWSHarness(t, cfg)
	const email = "keyless-call@example.com"
	cookie := h.register(t, email)
	uid := userIDOf(t, h, email)

	// Remove the fixture key this user received at registration.
	if err := h.store.DeleteUserAPIKey(context.Background(), uid); err != nil {
		t.Fatalf("DeleteUserAPIKey: %v", err)
	}

	conn, _, err := h.dialWS(cookie, "https://ok.example.com")
	if err != nil {
		t.Fatalf("dial must upgrade before the key refusal: %v", err)
	}
	defer conn.Close()
	if got := readWSErrorCode(t, conn); got != "key_required" {
		t.Fatalf("first frame code = %q, want key_required", got)
	}
	expectClosedSoon(t, conn, "keyless call")

	// No charge: the key is resolved before admitCall.
	deadline := time.Now().Add(2 * time.Second)
	for {
		usage, uerr := h.store.Usage(context.Background(), uid, time.Now().UTC(), cfg.DailyCallsPerUser, cfg.DailyCallMinutes)
		if uerr != nil {
			t.Fatalf("Usage: %v", uerr)
		}
		if usage.DailyCalls == 0 && usage.DailyMinutes == 0 && !h.deps.live.IsActive(uid) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("keyless call was charged or leaked a slot: usage=%+v active=%v",
				usage, h.deps.live.IsActive(uid))
		}
		time.Sleep(10 * time.Millisecond)
	}

	// With a key restored the same user is admitted, proving the refusal did
	// not consume anything.
	h.storeTestKey(t, email)
	started := make(chan struct{})
	h.deps.dialServe = blockDial(started)
	retry, _, err := h.dialWS(cookie, "https://ok.example.com")
	if err != nil {
		t.Fatalf("retry after adding a key: %v", err)
	}
	defer retry.Close()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("retry with a stored key never started")
	}
}

func TestHeartbeatQuotaClosesThroughSession(t *testing.T) {
	cfg := testCfg()
	h := newWSHarness(t, cfg)
	const email = "heartbeat-quota@example.com"
	cookie := h.register(t, email)

	// The minute quota is already exhausted: the first tick reports
	// (false, nil) with a living user, so the gate must close the call with
	// quota_exceeded written through the session — never the raw socket.
	h.deps.hbCharge = func(_ context.Context, _ uuid.UUID, _ time.Time, _ int) (bool, error) {
		return false, nil
	}
	h.deps.wsHeartbeatInterval = 20 * time.Millisecond
	started := make(chan struct{})
	h.deps.dialServe = blockDial(started)
	conn, _, err := h.dialWS(cookie, "https://ok.example.com")
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("call never started")
	}

	// The warning timer is ~14 minutes out (239 minutes left), so the first
	// frame must be the quota refusal traveling the session path.
	if got := readWSErrorCode(t, conn); got != "quota_exceeded" {
		t.Fatalf("mid-call refusal code = %q, want quota_exceeded", got)
	}
	expectClosedSoon(t, conn, "call after mid-call quota exhaustion")
}

func TestQuotaExhaustedGetsInSocketRefusal(t *testing.T) {
	cfg := testCfg()
	cfg.DailyCallsPerUser = 1
	h := newWSHarness(t, cfg)
	const email = "quota-call@example.com"
	cookie := h.register(t, email)
	ctx := context.Background()
	uid := userIDOf(t, h, email)

	// Spend the single daily call out of band, so the upgrade-time charge
	// finds the cap exhausted.
	if _, err := h.store.ChargeCall(ctx, uid, time.Now().UTC(), cfg.DailyCallsPerUser, cfg.DailyCallMinutes); err != nil {
		t.Fatalf("pre-charge: %v", err)
	}
	h.deps.dialServe = blockDial(nil)
	conn, _, err := h.dialWS(cookie, "https://ok.example.com")
	if err != nil {
		t.Fatalf("dial must upgrade before the in-socket refusal: %v", err)
	}
	defer conn.Close()
	if got := readWSErrorCode(t, conn); got != "quota_exceeded" {
		t.Fatalf("quota refusal code = %q, want quota_exceeded", got)
	}
	expectClosedSoon(t, conn, "call after quota refusal")

	// The rejected call never spent quota on top of the pre-charge.
	usage, err := h.store.Usage(ctx, uid, time.Now().UTC(), cfg.DailyCallsPerUser, cfg.DailyCallMinutes)
	if err != nil {
		t.Fatalf("Usage: %v", err)
	}
	if usage.DailyCalls != 1 {
		t.Fatalf("DailyCalls after refused call = %d, want 1 (charge skipped)", usage.DailyCalls)
	}
}

func TestHeartbeatFailClosedAfterThreeWriteFailures(t *testing.T) {
	cfg := testCfg()
	h := newWSHarness(t, cfg)
	cookie := h.register(t, "heartbeat-fail@example.com")

	var writes atomic.Int64
	h.deps.hbCharge = func(_ context.Context, _ uuid.UUID, _ time.Time, _ int) (bool, error) {
		writes.Add(1)
		return false, errors.New("postgres unreachable")
	}
	h.deps.wsHeartbeatInterval = 20 * time.Millisecond
	started := make(chan struct{})
	h.deps.dialServe = blockDial(started)
	conn, _, err := h.dialWS(cookie, "https://ok.example.com")
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("call never started")
	}

	// Three consecutive failed writes close the call: a cost control must
	// not silently stop counting.
	expectClosedSoon(t, conn, "call after heartbeat write failures")
	if got := writes.Load(); got < 3 {
		t.Fatalf("heartbeat writes before close = %d, want >= 3 (fail-closed)", got)
	}
}

func TestCallTimeLimitWarnsBeforeClose(t *testing.T) {
	cfg := testCfg()
	cfg.MaxCallSeconds = 61
	h := newWSHarness(t, cfg)
	cookie := h.register(t, "time-limit@example.com")

	// After the up-front minute charge, 239 of 240 minutes remain, so the
	// warning lands at min(61, 239*60) - 60 = 1s into the call.
	started := make(chan struct{})
	h.deps.dialServe = blockDial(started)
	conn, _, err := h.dialWS(cookie, "https://ok.example.com")
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("call never started")
	}

	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	_, msg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read time-limit frame: %v", err)
	}
	var frame struct {
		Type            string `json:"type"`
		RemainingSecond int    `json:"remaining_seconds"`
	}
	if err := json.Unmarshal(msg, &frame); err != nil {
		t.Fatalf("time-limit frame is not JSON: %q", msg)
	}
	if frame.Type != "call_time_limit" {
		t.Fatalf("warning frame type = %q, want call_time_limit (body %q)", frame.Type, msg)
	}
	if frame.RemainingSecond != 60 {
		t.Fatalf("warning remaining_seconds = %d, want 60", frame.RemainingSecond)
	}
	// The warning is non-fatal: the call stays open past the notice.
	expectStillOpen(t, conn, "call after time-limit warning")
}

func TestWSGateResumesStoredHandleOnlyWhenResumeParamSet(t *testing.T) {
	cfg := testCfg()
	h := newWSHarness(t, cfg)
	const email = "resume-param@example.com"
	cookie := h.register(t, email)
	uid := userIDOf(t, h, email)

	const baseQuery = "lang=English&level=Intermediate&voice=Aoede&persona=Kai&topic=travel"
	fp := sessionFingerprint("English", "Intermediate", "Aoede", "Kai", "travel")
	h.deps.resumeStore.Put(uid, fp, "tok-abc")

	type dialSnapshot struct {
		handle         string
		firstSetupDone bool
	}
	seen := make(chan dialSnapshot, 4)
	h.deps.dialServe = func(_ context.Context, call *wsCall) error {
		seen <- dialSnapshot{
			handle:         call.sess.ResumeHandle(),
			firstSetupDone: call.sess.FirstSetupDone(),
		}
		for {
			if _, _, err := call.conn.ReadMessage(); err != nil {
				return nil
			}
		}
	}

	waitReleased := func() {
		deadline := time.Now().Add(5 * time.Second)
		for h.deps.live.IsActive(uid) && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if h.deps.live.IsActive(uid) {
			t.Fatal("live slot still held after WS closed")
		}
	}

	// With ?resume=1 and matching fingerprint, call.sess receives the stored handle
	// and skips the kickoff greeting (firstSetupDone == true).
	conn1, _, err := h.dialWSWithQuery(cookie, "https://ok.example.com", baseQuery+"&resume=1")
	if err != nil {
		t.Fatalf("dial with resume=1: %v", err)
	}
	select {
	case snap := <-seen:
		if snap.handle != "tok-abc" || !snap.firstSetupDone {
			t.Fatalf("resumed session = %+v, want handle=\"tok-abc\" firstSetupDone=true", snap)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("resumed dialServe never ran")
	}
	conn1.Close()
	waitReleased()

	// Without ?resume=1, any stored handle is cleared and the call starts fresh.
	conn2, _, err := h.dialWSWithQuery(cookie, "https://ok.example.com", baseQuery)
	if err != nil {
		t.Fatalf("dial without resume=1: %v", err)
	}
	defer conn2.Close()
	select {
	case snap := <-seen:
		if snap.handle != "" || snap.firstSetupDone {
			t.Fatalf("fresh session = %+v, want handle=\"\" firstSetupDone=false", snap)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("fresh dialServe never ran")
	}
	if got, ok := h.deps.resumeStore.Get(uid, fp); ok || got != "" {
		t.Fatalf("resumeStore after fresh dial = (%q, %v), want cleared", got, ok)
	}
	conn2.Close()
	waitReleased()
}

func TestWSGateClearsResumeStoreOnQuotaExceededAndCloseByUser(t *testing.T) {
	t.Run("heartbeat_quota", func(t *testing.T) {
		cfg := testCfg()
		h := newWSHarness(t, cfg)
		const email = "resume-quota@example.com"
		cookie := h.register(t, email)
		uid := userIDOf(t, h, email)

		fp := sessionFingerprint("English", "Intermediate", "Aoede", "Kai", "travel")
		h.deps.resumeStore.Put(uid, fp, "tok-quota")
		h.deps.hbCharge = func(_ context.Context, _ uuid.UUID, _ time.Time, _ int) (bool, error) {
			return false, nil
		}
		h.deps.wsHeartbeatInterval = 20 * time.Millisecond
		started := make(chan struct{})
		h.deps.dialServe = blockDial(started)

		conn, _, err := h.dialWSWithQuery(cookie, "https://ok.example.com", "lang=English&level=Intermediate&voice=Aoede&persona=Kai&topic=travel&resume=1")
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer conn.Close()
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("call never started")
		}
		if got := readWSErrorCode(t, conn); got != "quota_exceeded" {
			t.Fatalf("mid-call refusal code = %q, want quota_exceeded", got)
		}
		expectClosedSoon(t, conn, "call after mid-call quota exhaustion")

		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if _, ok := h.deps.resumeStore.Get(uid, fp); !ok {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("resumeStore was not cleared after heartbeatQuota")
	})

	t.Run("delete_account_and_oauth_revoke_hook", func(t *testing.T) {
		cfg := testCfg()
		h := newWSHarness(t, cfg)
		const email = "resume-delete@example.com"
		cookie := h.register(t, email)
		uid := userIDOf(t, h, email)

		fp := sessionFingerprint("English", "Intermediate", "Aoede", "Kai", "travel")
		h.deps.resumeStore.Put(uid, fp, "tok-del")

		req, _ := http.NewRequest(http.MethodDelete, h.srv.URL+"/me/account",
			strings.NewReader(`{"password":"correct horse battery staple"}`))
		req.AddCookie(cookie)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Requested-With", "Ziflo")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("DELETE /me/account: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("DELETE /me/account = %d, want 204", resp.StatusCode)
		}
		if got, ok := h.deps.resumeStore.Get(uid, fp); ok || got != "" {
			t.Fatalf("resumeStore after DELETE /me/account = (%q, %v), want cleared", got, ok)
		}

		// Verify newAppDeps wires OnSessionsRevoked to clear resumeStore as well as CloseByUser.
		store, _ := authTestSetup(t)
		d := newAppDeps(testCfg(), nil, store)
		uid2 := uuid.New()
		d.resumeStore.Put(uid2, fp, "tok-link")
		d.oauth.OnSessionsRevoked(uid2)
		if got, ok := d.resumeStore.Get(uid2, fp); ok || got != "" {
			t.Fatalf("resumeStore after OnSessionsRevoked = (%q, %v), want cleared", got, ok)
		}
	})
}
