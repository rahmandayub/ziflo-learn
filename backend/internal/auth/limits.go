// Auth endpoint hardening: in-memory rate limits, the argon2 concurrency
// semaphore, and trusted-proxy client-IP resolution (design §7: "Auth
// endpoint hardening" and "Trusted proxy").
//
// Limits (all sliding windows, all with one-hour idle eviction):
//   - per-IP 10/min on login+register, counting ALL attempts including
//     successful ones (Limiter.Allow);
//   - per-(IP,email) 5/15min on FAILED logins only (Limiter.AllowLogin +
//     Limiter.RecordLoginSuccess). AllowLogin is checked before the argon2
//     pass so a locked pair is rejected without burning CPU; a successful
//     login clears the pair bucket, so successes never lock anyone out;
//   - per-IP register N/hour from ZIFLO_REGISTER_PER_IP_PER_HOUR, default 3
//     (Limiter.AllowRegister);
//   - per-user 10/min for the future /me/* gates (Limiter.AllowUser).
//
// The argon2 semaphore caps concurrent hash/verify work at 4
// (Argon2MaxConcurrent ≈ 4 × 64 MiB). Acquire never blocks: a full semaphore
// (or a cancelled context) is an immediate error and the handler answers 429.
package auth

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Rate-limit parameters (design §7). RegisterPerHourDefault mirrors the
// ZIFLO_REGISTER_PER_IP_PER_HOUR default so a zero Config (unit tests)
// behaves like production.
const (
	ipLimitPerMin   = 10
	ipWindow        = time.Minute
	loginFailLimit  = 5
	loginFailWindow = 15 * time.Minute
	userLimitPerMin = 10
	userWindow      = time.Minute
	registerWindow  = time.Hour
	// Verification resends are their own budget: one per mail-send, cheap for
	// the user to hit by accident, expensive for us to repeat.
	resendLimit = 3
	// Reset emails per address per hour. Keyed by address (not IP) so a loop
	// cannot fill one inbox, while a shared NAT never blocks a household.
	resetEmailLimit        = 3
	bucketIdleTTL          = time.Hour
	RegisterPerHourDefault = 3
)

// Argon2MaxConcurrent bounds concurrent argon2id hash/verify calls.
const Argon2MaxConcurrent = 4

// ErrSemaphoreFull reports an argon2 slot request over the cap. Handlers map
// it to 429, never queue unboundedly.
var ErrSemaphoreFull = errors.New("auth: argon2 semaphore full")

// bucket is one sliding-window counter: event timestamps plus the last
// access time for idle eviction.
type bucket struct {
	times []time.Time
	last  time.Time
}

// Limiter holds the auth rate-limit buckets. The zero value is not usable;
// construct with NewLimiter. It is safe for concurrent use.
type Limiter struct {
	mu            sync.Mutex
	ip            map[string]*bucket
	loginFail     map[string]*bucket
	register      map[string]*bucket
	user          map[string]*bucket
	resend        map[string]*bucket
	resetEmail    map[string]*bucket
	registerLimit int
	now           func() time.Time
}

// NewLimiter returns a Limiter with the given per-IP register budget per
// hour. A non-positive budget falls back to RegisterPerHourDefault, so a
// zero Config (unit tests) behaves like production.
func NewLimiter(registerPerHour int) *Limiter {
	return NewLimiterWithClock(registerPerHour, time.Now)
}

// NewLimiterWithClock is NewLimiter with an injectable clock for tests.
func NewLimiterWithClock(registerPerHour int, now func() time.Time) *Limiter {
	if registerPerHour <= 0 {
		registerPerHour = RegisterPerHourDefault
	}
	return &Limiter{
		ip:            make(map[string]*bucket),
		loginFail:     make(map[string]*bucket),
		register:      make(map[string]*bucket),
		user:          make(map[string]*bucket),
		resend:        make(map[string]*bucket),
		resetEmail:    make(map[string]*bucket),
		registerLimit: registerPerHour,
		now:           now,
	}
}

// sweepLocked drops buckets idle for over an hour. Maps stay tiny (one entry
// per recently-active source), so a full sweep per operation is cheaper than
// tracking generations. Call with mu held.
func (l *Limiter) sweepLocked(now time.Time) {
	for _, m := range []map[string]*bucket{l.ip, l.loginFail, l.register, l.user, l.resend, l.resetEmail} {
		for k, b := range m {
			if now.Sub(b.last) > bucketIdleTTL {
				delete(m, k)
			}
		}
	}
}

// takeLocked records one event in m[key] when fewer than limit events fall
// inside window, and reports whether it was admitted. Call with mu held.
func (l *Limiter) takeLocked(m map[string]*bucket, key string, limit int, window time.Duration, now time.Time) bool {
	b, ok := m[key]
	if !ok {
		b = &bucket{}
		m[key] = b
	}
	b.last = now
	kept := b.times[:0]
	for _, t := range b.times {
		if now.Sub(t) < window {
			kept = append(kept, t)
		}
	}
	b.times = kept
	if len(b.times) >= limit {
		return false
	}
	b.times = append(b.times, now)
	return true
}

// Allow reports whether one login/register attempt from ip fits the shared
// per-IP 10/min budget. Every caller (success, failure, validation error)
// consumes one slot.
func (l *Limiter) Allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweepLocked(now)
	return l.takeLocked(l.ip, ip, ipLimitPerMin, ipWindow, now)
}

// loginFailKey scopes the failure bucket to the (IP, email) pair, not the
// email alone, so an attacker cannot hard-lock a victim's login from their
// own IP. The email is lower-cased and trimmed: the users table is citext,
// so case variants must share one bucket.
func loginFailKey(ip, email string) string {
	return ip + "\x00" + strings.ToLower(strings.TrimSpace(email))
}

// AllowLogin reports whether one failed-login record for (ip, email) fits
// the 5/15min pair budget, consuming one slot. Call BEFORE the argon2 pass
// so a locked pair is rejected without burning CPU; on successful login
// call RecordLoginSuccess, which clears the pair bucket — net effect: only
// failures count, never successful logins.
func (l *Limiter) AllowLogin(ip, email string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweepLocked(now)
	return l.takeLocked(l.loginFail, loginFailKey(ip, email), loginFailLimit, loginFailWindow, now)
}

// RecordLoginSuccess clears the (ip, email) failure bucket: a proven login
// wipes the pair's failure history instead of letting it accumulate toward a
// lockout.
func (l *Limiter) RecordLoginSuccess(ip, email string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.loginFail, loginFailKey(ip, email))
}

// AllowRegister reports whether one registration from ip fits the
// per-IP N/hour register budget, consuming one slot. Compose with Allow
// (per-IP 10/min) in the handler.
func (l *Limiter) AllowRegister(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweepLocked(now)
	return l.takeLocked(l.register, ip, l.registerLimit, registerWindow, now)
}

// AllowResetEmail reports whether email may be sent another password-reset
// link now (3/hour). The address is normalized first: citext makes
// User@Example.com and user@example.com the same account, so they must share one
// budget or the limit is trivially bypassed by changing case.
func (l *Limiter) AllowResetEmail(email string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweepLocked(now)
	key := strings.ToLower(strings.TrimSpace(email))
	return l.takeLocked(l.resetEmail, key, resetEmailLimit, registerWindow, now)
}

// AllowEmailResend reports whether userID may be sent another verification
// email now (3/hour). Keyed by user, not IP: one mailbox is one budget, and a
// shared NAT must not lock a household out.
func (l *Limiter) AllowEmailResend(userID uuid.UUID) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweepLocked(now)
	return l.takeLocked(l.resend, userID.String(), resendLimit, registerWindow, now)
}

// AllowUser reports whether one gated action by userID fits the per-user
// 10/min budget. Reserved for the /me/* gates (usage pre-flight, account
// delete password re-check); login/register stay IP-scoped.
func (l *Limiter) AllowUser(userID uuid.UUID) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweepLocked(now)
	return l.takeLocked(l.user, userID.String(), userLimitPerMin, userWindow, now)
}

// Semaphore bounds concurrent argon2id work. The channel capacity is the cap;
// a free slot is a token held from Acquire to Release.
type Semaphore chan struct{}

// NewSemaphore returns a Semaphore admitting at most n concurrent holders.
func NewSemaphore(n int) Semaphore {
	return make(Semaphore, n)
}

// Acquire takes one argon2 slot without blocking: excess demand (or a
// cancelled context) is an immediate error, never an unbounded queue.
func (s Semaphore) Acquire(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	select {
	case s <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	default:
		return ErrSemaphoreFull
	}
}

// Release returns one argon2 slot. Releasing without holding is a no-op,
// never a panic, so deferred Releases stay safe on every early return.
func (s Semaphore) Release() {
	select {
	case <-s:
	default:
	}
}

// ClientIP resolves the client address for r. X-Forwarded-For is honored
// ONLY when the direct peer is inside trusted (the configured
// ZIFLO_TRUSTED_PROXY_CIDR networks); otherwise the peer address is the
// client and the header is ignored. With a trusted peer the client is the
// RIGHTMOST XFF entry that is not itself a trusted proxy: the list is
// scanned right to left, skipping entries inside the trusted CIDRs, and the
// first non-trusted entry wins — never the leftmost blindly, which the
// client can forge by prepending. If every XFF entry is trusted, the LAST
// entry is returned: the whole chain is inside trusted infrastructure, so
// the hop closest to the (trusted) peer is the best client approximation,
// and it cannot be a client-forged outer entry.
func ClientIP(r *http.Request, trusted []*net.IPNet) string {
	peerHost, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	if peerIP := net.ParseIP(strings.TrimSpace(peerHost)); peerIP == nil || !ipTrusted(peerIP, trusted) {
		return peerHost
	}
	var entries []string
	for _, part := range strings.Split(r.Header.Get("X-Forwarded-For"), ",") {
		entry := strings.TrimSpace(part)
		if entry == "" {
			continue
		}
		host := entry
		if h, _, err := net.SplitHostPort(entry); err == nil {
			host = h
		}
		host = strings.TrimSpace(host)
		if net.ParseIP(host) == nil {
			continue
		}
		entries = append(entries, host)
	}
	if len(entries) == 0 {
		return peerHost
	}
	for i := len(entries) - 1; i >= 0; i-- {
		if !ipTrusted(net.ParseIP(entries[i]), trusted) {
			return entries[i]
		}
	}
	return entries[len(entries)-1]
}

// ipTrusted reports whether ip falls in any of the trusted networks. An
// empty trust list trusts nothing: direct connections only.
func ipTrusted(ip net.IP, trusted []*net.IPNet) bool {
	for _, n := range trusted {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}
