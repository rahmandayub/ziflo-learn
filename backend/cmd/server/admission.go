package main

// WebSocket admission: everything that must be true before a browser frame is
// allowed to reach a Gemini session. Kept separate from the route table so the
// transport guards (origin, token, concurrency caps, frame size, idle timeout)
// can be tested without dialing the provider.
//
// Order matters: reject (HTTP, before Upgrade) -> Upgrade -> guard (socket).

import (
	"crypto/subtle"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"ziflo/backend/internal/auth"
	"ziflo/backend/internal/config"
	"ziflo/backend/internal/obs"
)

const (
	// wsPingInterval keeps NAT/proxy state alive and detects a dead peer.
	// Must stay well below config.WSIdleTimeout so a healthy client always
	// answers before the read deadline fires.
	wsPingInterval = 30 * time.Second
	// wsPingWait bounds one control-frame write, so a stuck peer cannot pin
	// the keepalive goroutine.
	wsPingWait = 5 * time.Second
)

type admission struct {
	cfg      *config.Config
	upgrader websocket.Upgrader
	trusted  []*net.IPNet
	// store resolves the session cookie: /ws/live admits no anonymous call,
	// because the socket spends the platform key. Nil only in unit tests that
	// never touch the upgrade path; production always sets it.
	store *auth.Store

	mu    sync.Mutex
	perIP map[string]int
	total int
}

func newAdmission(cfg *config.Config, store *auth.Store) *admission {
	// An unparsable CIDR must halt startup fail-closed; that refusal belongs
	// to Task 13. Until it lands, log loudly and ignore X-Forwarded-For
	// (direct-peer mode) rather than failing open.
	trusted, err := cfg.TrustedProxies()
	if err != nil {
		log.Printf("[SERVER] invalid ZIFLO_TRUSTED_PROXY_CIDR: %v; ignoring X-Forwarded-For until configured", err)
		trusted = nil
	}
	a := &admission{cfg: cfg, perIP: make(map[string]int), trusted: trusted, store: store}
	a.upgrader = websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool {
			if originAllowedForWS(cfg, r) {
				return true
			}
			log.Printf("[SERVER] Rejected WS origin: %s", obs.SanitizeField(r.Header.Get("Origin"), 128))
			return false
		},
	}
	return a
}

// originAllowedForWS enforces the upgrade origin allowlist as a primary
// control (design §7): the Origin must match ZIFLO_ALLOWED_ORIGINS, and a
// missing Origin is rejected for browser clients. ZIFLO_ALLOW_NO_ORIGIN=1
// exists only for tests/tools; production refuses to start with it (Task 13).
func originAllowedForWS(cfg *config.Config, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return cfg.AllowNoOrigin
	}
	return config.OriginAllowed(cfg.AllowedOrigins, origin)
}

// admit accepts one WebSocket connection or writes an HTTP rejection.
// The mandatory session comes first (missing/expired/unknown all read as 401
// auth_required, never distinguished), then the origin allowlist, then the
// historical transport guards. On success the caller owns the connection and
// must call release exactly once when the session ends; the resolved auth
// session identifies whose registry slot and quota the call charges.
func (a *admission) admit(w http.ResponseWriter, r *http.Request) (*websocket.Conn, *auth.Session, func(), bool) {
	sess, ok := a.sessionForWS(w, r)
	if !ok {
		return nil, nil, nil, false
	}
	if !originAllowedForWS(a.cfg, r) {
		http.Error(w, "websocket: request origin not allowed by Upgrader.CheckOrigin", http.StatusForbidden)
		return nil, nil, nil, false
	}
	if !clientTokenOK(r, a.cfg.ClientToken) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="ziflo"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return nil, nil, nil, false
	}
	ip := a.clientIP(r)
	if !a.reserve(ip) {
		http.Error(w, "too many sessions", http.StatusTooManyRequests)
		return nil, nil, nil, false
	}

	conn, err := a.upgrader.Upgrade(w, r, nil)
	if err != nil {
		a.release(ip)
		log.Printf("[SERVER] Upgrade to WebSocket failed: %v", obs.RedactSecrets(err.Error()))
		return nil, nil, nil, false
	}

	// Bound one frame before it is buffered: gorilla has no default limit.
	conn.SetReadLimit(a.cfg.WSReadLimitBytes)
	// A silent peer cannot hold a Gemini session open forever.
	_ = conn.SetReadDeadline(time.Now().Add(a.cfg.WSIdleTimeout))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(a.cfg.WSIdleTimeout))
	})
	go a.keepalive(conn)

	var once sync.Once
	release := func() { once.Do(func() { a.release(ip) }) }
	return conn, sess, release, true
}

// sessionForWS resolves the session cookie for a WS upgrade. It writes the
// 401 auth_required JSON rejection (same shape as the authed REST routes;
// the plaintext transport rejections below stay as-is) and reports false
// when the socket must not be admitted.
func (a *admission) sessionForWS(w http.ResponseWriter, r *http.Request) (*auth.Session, bool) {
	if a.store == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "auth store unavailable")
		return nil, false
	}
	c, err := r.Cookie(auth.SessionCookieName(a.cfg.CookieSecure))
	if err != nil || c.Value == "" {
		httpError(w, http.StatusUnauthorized, "auth_required", "authentication required")
		return nil, false
	}
	sess, err := a.store.LookupSession(r.Context(), c.Value, time.Now().UTC())
	if err != nil {
		httpError(w, http.StatusUnauthorized, "auth_required", "authentication required")
		return nil, false
	}
	return sess, true
}

// keepalive pings until the socket errors (including after Close).
func (a *admission) keepalive(conn *websocket.Conn) {
	ticker := time.NewTicker(wsPingInterval)
	defer ticker.Stop()
	for range ticker.C {
		if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(wsPingWait)); err != nil {
			return
		}
	}
}

func (a *admission) reserve(ip string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cfg.MaxTotalSessions > 0 && a.total >= a.cfg.MaxTotalSessions {
		return false
	}
	if a.cfg.MaxSessionsPerIP > 0 && a.perIP[ip] >= a.cfg.MaxSessionsPerIP {
		return false
	}
	a.total++
	a.perIP[ip]++
	return true
}

func (a *admission) release(ip string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.total > 0 {
		a.total--
	}
	if n := a.perIP[ip]; n <= 1 {
		delete(a.perIP, ip)
	} else {
		a.perIP[ip] = n - 1
	}
}

// clientIP resolves the peer address through the trusted-proxy chain when
// one is configured. Without it a reverse proxy collapses every user onto
// one IP, breaking the per-IP admission caps (and the auth rate limits,
// which use the same rule via appDeps). See auth.ClientIP.
func (a *admission) clientIP(r *http.Request) string {
	return auth.ClientIP(r, a.trusted)
}

// clientTokenOK enforces the optional shared client token. Empty means the
// historical open-LAN behaviour for local development.
func clientTokenOK(r *http.Request, want string) bool {
	if want == "" {
		return true
	}
	got := r.URL.Query().Get("token")
	if got == "" {
		got = bearerToken(r)
	}
	return constantTimeEqual(got, want)
}

// bearerTokenOK gates the scrape endpoint.
func bearerTokenOK(r *http.Request, want string) bool {
	if want == "" {
		return true
	}
	got := bearerToken(r)
	if got == "" {
		got = r.URL.Query().Get("token")
	}
	return constantTimeEqual(got, want)
}

func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) < 7 || !strings.EqualFold(h[:7], "Bearer ") {
		return ""
	}
	return strings.TrimSpace(h[7:])
}

func constantTimeEqual(got, want string) bool {
	if got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// withSecurityHeaders sets the response hardening headers for every non-hijacked
// response this server produces. HTML-level CSP belongs to the frontend/proxy;
// these are transport-level defaults that are always safe here.
func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}
