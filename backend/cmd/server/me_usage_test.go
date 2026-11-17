package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"ziflo/backend/internal/auth"
)

// testUsageContext is a plain background context for direct store calls in
// usage tests (no request scope needed).
func testUsageContext() context.Context { return context.Background() }

// httptestNewUsageRequest builds the GET request the usage handler reads
// (the handler takes the resolved session directly; requireSession owns auth).
func httptestNewUsageRequest() *http.Request {
	return httptest.NewRequest(http.MethodGet, "/me/usage", nil)
}

// Usage + reservation surface (design §7: cost controls). The registry tests
// are pure in-memory; the HTTP tests reuse authTestSetup's isolated database
// and registration fixture.

func TestReserveIsKeyedByUser(t *testing.T) {
	r := NewLiveRegistry()
	u1, u2 := uuid.New(), uuid.New()

	// Same user twice: the second tab loses.
	if !r.Reserve(u1) {
		t.Fatal("first Reserve = false, want true")
	}
	if r.Reserve(u1) {
		t.Fatal("second Reserve for same user = true, want false")
	}
	// A different user is unaffected.
	if !r.Reserve(u2) {
		t.Fatal("Reserve for different user = false, want true")
	}
	// Release frees the slot; Release without a reservation is safe.
	r.Release(u1)
	r.Release(uuid.New())
	if !r.Reserve(u1) {
		t.Fatal("Reserve after Release = false, want true")
	}
}

func TestUsageHTTPFlow(t *testing.T) {
	_, h := authTestSetup(t)
	cookie := registerCorrectionCookie(t, h, "usage-flow@example.com")

	rr := doAuthRequest(t, h, http.MethodGet, "/me/usage", "", cookie, false)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /me/usage = %d, want 200 (body %q)", rr.Code, rr.Body.String())
	}
	var got struct {
		CallActive   bool `json:"callActive"`
		CallsLeft    int  `json:"callsLeft"`
		MinutesLeft  int  `json:"minutesLeft"`
		DailyCalls   int  `json:"dailyCalls"`
		DailyMinutes int  `json:"dailyMinutes"`
	}
	if err := json.NewDecoder(rr.Body).Decode(&got); err != nil {
		t.Fatalf("GET /me/usage body: %v", err)
	}
	if got.CallActive || got.DailyCalls != 0 || got.DailyMinutes != 0 {
		t.Fatalf("fresh usage = %+v, want inactive zeros", got)
	}
	if got.CallsLeft != 50 || got.MinutesLeft != 240 {
		t.Fatalf("fresh budgets = %+v, want {50 240} (testCfg defaults)", got)
	}

	// Anonymous callers get the session error, never usage.
	rr = doAuthRequest(t, h, http.MethodGet, "/me/usage", "", nil, false)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("anon GET /me/usage = %d, want 401", rr.Code)
	}
	if code := errorCode(t, rr); code != "auth_required" {
		t.Fatalf("anon code = %q, want auth_required", code)
	}
}

func TestUsageHTTPReflectsActiveCall(t *testing.T) {
	store, _ := authTestSetup(t)
	hash, err := auth.HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	user, err := store.CreateUser(testUsageContext(), "usage-active@example.com", hash, "Usage Active")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	cfg := testCfg()
	cfg.DailyCallsPerUser = 50
	cfg.DailyCallMinutes = 240
	live := NewLiveRegistry()
	d := &appDeps{
		cfg:     cfg,
		store:   store,
		metrics: nil,
		limiter: auth.NewLimiter(cfg.RegisterPerIPPerHour),
		sem:     auth.NewSemaphore(auth.Argon2MaxConcurrent),
		live:    live,
	}
	serve := func(sess auth.Session) (bool, int) {
		req := httptestNewUsageRequest()
		rr := httptest.NewRecorder()
		d.handleGetUsage(rr, req, sess)
		var got struct {
			CallActive bool `json:"callActive"`
		}
		if err := json.NewDecoder(rr.Body).Decode(&got); err != nil {
			t.Fatalf("usage body: %v", err)
		}
		return got.CallActive, rr.Code
	}
	sess := auth.Session{UserID: user.ID}

	if active, code := serve(sess); code != http.StatusOK || active {
		t.Fatalf("usage before reserve = (%v, %d), want (false, 200)", active, code)
	}
	if !live.Reserve(user.ID) {
		t.Fatal("Reserve = false, want true")
	}
	if active, code := serve(sess); code != http.StatusOK || !active {
		t.Fatalf("usage during call = (%v, %d), want (true, 200)", active, code)
	}
	live.Release(user.ID)
	if active, code := serve(sess); code != http.StatusOK || active {
		t.Fatalf("usage after release = (%v, %d), want (false, 200)", active, code)
	}
}

func TestUsageHTTPRateLimited(t *testing.T) {
	_, h := authTestSetup(t)
	cookie := registerCorrectionCookie(t, h, "usage-ratelimit@example.com")

	// The per-user budget is 10/min: ten reads pass, the eleventh is 429.
	var last *int
	for i := 0; i < 11; i++ {
		rr := doAuthRequest(t, h, http.MethodGet, "/me/usage", "", cookie, false)
		if i < 10 && rr.Code != http.StatusOK {
			t.Fatalf("GET #%d = %d, want 200", i+1, rr.Code)
		}
		if i == 10 {
			code := rr.Code
			last = &code
		}
	}
	if last == nil || *last != http.StatusTooManyRequests {
		t.Fatalf("11th GET = %v, want 429", last)
	}
}

func TestGlobalBreakerResetsOnUTCDayRollover(t *testing.T) {
	b := NewGlobalBreaker(2)
	day := time.Date(2026, 11, 17, 23, 59, 0, 0, time.UTC)
	if !b.Allow(day) || !b.Allow(day) {
		t.Fatal("first two Allow = false, want true")
	}
	if b.Allow(day) {
		t.Fatal("third Allow = true, want false (breaker tripped)")
	}
	// UTC rollover resets the count even though the process never restarted.
	next := day.Add(2 * time.Minute)
	if !b.Allow(next) {
		t.Fatal("Allow after UTC rollover = false, want true (reset)")
	}
	if b.Count(next) != 1 {
		t.Fatalf("Count after rollover = %d, want 1", b.Count(next))
	}

	// Limit 0 means off: never rejects.
	off := NewGlobalBreaker(0)
	for i := 0; i < 10; i++ {
		if !off.Allow(day) {
			t.Fatal("breaker limit 0 rejected, want always-allow (off)")
		}
	}
}

func TestAdmitCallRespectsGlobalBreaker(t *testing.T) {
	ctx := context.Background()
	store, _ := authTestSetup(t)
	hash, err := auth.HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	mkUser := func(email string) uuid.UUID {
		u, err := store.CreateUser(ctx, email, hash, "Breaker User")
		if err != nil {
			t.Fatalf("CreateUser %s: %v", email, err)
		}
		return u.ID
	}
	mkDeps := func(breaker *GlobalBreaker, maxCalls int) *appDeps {
		cfg := testCfg()
		cfg.DailyCallsPerUser = maxCalls
		cfg.DailyCallMinutes = 240
		return &appDeps{
			cfg:     cfg,
			store:   store,
			limiter: auth.NewLimiter(cfg.RegisterPerIPPerHour),
			sem:     auth.NewSemaphore(auth.Argon2MaxConcurrent),
			live:    NewLiveRegistry(),
			breaker: breaker,
		}
	}
	day := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)

	// Breaker enabled with limit 1: first call admitted...
	d := mkDeps(NewGlobalBreaker(1), 50)
	uid := mkUser("breaker-first@example.com")
	if _, err := d.admitCall(ctx, uid, day); err != nil {
		t.Fatalf("first admitCall = %v, want nil", err)
	}
	// ...second call rejected with quota_exceeded WITHOUT touching the
	// per-user counter (ChargeCall never ran).
	if _, err := d.admitCall(ctx, uid, day); !errors.Is(err, auth.ErrQuotaExceeded) {
		t.Fatalf("breaker-exhausted admitCall = %v, want ErrQuotaExceeded", err)
	}
	usage, err := store.Usage(ctx, uid, day, 50, 240)
	if err != nil {
		t.Fatalf("Usage: %v", err)
	}
	if usage.DailyCalls != 1 {
		t.Fatalf("DailyCalls after breaker rejection = %d, want 1 (charge skipped)", usage.DailyCalls)
	}
	// UTC rollover resets the breaker: the next day admits again.
	if _, err := d.admitCall(ctx, uid, day.Add(24*time.Hour)); err != nil {
		t.Fatalf("admitCall next day = %v, want nil (breaker reset)", err)
	}

	// Breaker off (limit 0): never rejects on its own; the per-user cap
	// still enforced by ChargeCall underneath.
	dOff := mkDeps(NewGlobalBreaker(0), 1)
	uidOff := mkUser("breaker-off@example.com")
	if _, err := dOff.admitCall(ctx, uidOff, day); err != nil {
		t.Fatalf("off-mode first admitCall = %v, want nil", err)
	}
	// Ten more admits stay breaker-clean (no global rejection)...
	for i := 0; i < 10; i++ {
		_, _ = dOff.admitCall(ctx, uidOff, day)
	}
	if _, err := dOff.admitCall(ctx, uidOff, day); !errors.Is(err, auth.ErrQuotaExceeded) {
		t.Fatalf("off-mode over per-user cap = %v, want ErrQuotaExceeded from ChargeCall", err)
	}
}

func TestTrackWithoutReservationCreatesNoSlot(t *testing.T) {
	r := NewLiveRegistry()
	user, sess := uuid.New(), uuid.New()
	ran := false

	// Tracking an unreserved user records nothing and reports false.
	if r.track(sess, user, func() { ran = true }) {
		t.Fatal("track without reservation = true, want false")
	}
	if r.IsActive(user) {
		t.Fatal("IsActive after unreserved track = true, want false (no slot manufactured)")
	}
	r.CloseByUser(user)
	r.CloseBySession(sess)
	if ran {
		t.Fatal("close hook ran for an unreserved track, want no-op")
	}

	// Control: reserve-then-track still binds and closes normally.
	other := uuid.New()
	if !r.Reserve(other) {
		t.Fatal("Reserve = false, want true")
	}
	if !r.track(sess, other, func() { ran = true }) {
		t.Fatal("track after Reserve = false, want true")
	}
	r.CloseBySession(sess)
	if !ran {
		t.Fatal("close hook did not run for a reserved track, want it to run")
	}
	if r.IsActive(other) {
		t.Fatal("IsActive after CloseBySession = true, want false")
	}
}

func TestLiveRegistryClosePaths(t *testing.T) {
	r := NewLiveRegistry()
	user := uuid.New()
	s1, s2 := uuid.New(), uuid.New()
	var closed []string
	closer := func(name string) func() {
		return func() { closed = append(closed, name) }
	}

	// Unknown ids are no-ops, never panics.
	r.CloseBySession(uuid.New())
	r.CloseByUser(uuid.New())
	if len(closed) != 0 {
		t.Fatalf("close on empty registry ran %d closers", len(closed))
	}

	// Track a live call, then close it by session: only that call closes.
	if !r.Reserve(user) {
		t.Fatal("Reserve = false, want true")
	}
	r.track(s1, user, closer("s1"))
	r.CloseBySession(s2)
	if len(closed) != 0 {
		t.Fatalf("CloseBySession(other) closed %v, want no-op", closed)
	}
	if !r.IsActive(user) {
		t.Fatal("IsActive after wrong-session close = false, want true")
	}
	r.CloseBySession(s1)
	if len(closed) != 1 || closed[0] != "s1" {
		t.Fatalf("CloseBySession(s1) closed %v, want [s1]", closed)
	}
	if r.IsActive(user) {
		t.Fatal("IsActive after CloseBySession = true, want false")
	}

	// Track again, then close everything by user.
	if !r.Reserve(user) {
		t.Fatal("re-Reserve = false, want true")
	}
	r.track(s2, user, closer("s2"))
	r.CloseByUser(uuid.New())
	if len(closed) != 1 {
		t.Fatalf("CloseByUser(other) closed %v, want no-op", closed)
	}
	r.CloseByUser(user)
	if len(closed) != 2 || closed[1] != "s2" {
		t.Fatalf("CloseByUser(user) closed %v, want [s1 s2]", closed)
	}
	if r.IsActive(user) {
		t.Fatal("IsActive after CloseByUser = true, want false")
	}
}
