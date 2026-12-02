package main

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
	"ziflo/backend/internal/auth"
)

// Live call reservation + forced-close registry (design §7: "One active call
// per user").
//
// The reservation is a check-and-set under the registry mutex keyed by
// userID (not session id), so two tabs or two devices under the same account
// cannot run two calls: Reserve happens BEFORE the Gemini dial and before
// the usage increment, so a rejected call never spends quota. Release is
// defer-safe (a second call, or a call without a reservation, is a no-op),
// so a crashed handler path can never leak a lock and permanently lock the
// user out.
//
// Two indices are kept (design §8): by user id (admission + CloseByUser for
// account linking and DELETE /me/account, which close every WS the user
// owns) and by session id (CloseBySession for logout, which closes only the
// WS owned by that session). Task 11 binds session ids and connection
// closers via track after the dial succeeds; until then Reserve/Release
// alone enforce the one-call rule and the Close* paths are safe no-ops on
// untracked ids.
type liveEntry struct {
	sessionID uuid.UUID
	close     func()
	drain     func()
}

// LiveRegistry is the single-instance authoritative call-slot table. The zero
// value is not usable; construct with NewLiveRegistry. It is safe for
// concurrent use.
type LiveRegistry struct {
	mu        sync.Mutex
	byUser    map[uuid.UUID]*liveEntry
	bySession map[uuid.UUID]uuid.UUID
	draining  bool
	emptyCh   chan struct{}
}

// NewLiveRegistry returns an empty registry.
func NewLiveRegistry() *LiveRegistry {
	return &LiveRegistry{
		byUser:    make(map[uuid.UUID]*liveEntry),
		bySession: make(map[uuid.UUID]uuid.UUID),
	}
}

// Reserve admits one active call for userID. It reports false when the user
// already holds the slot (second tab/device) and true otherwise. The slot is
// held until Release or a Close* call; callers defer Release immediately
// after a successful Reserve.
func (r *LiveRegistry) Reserve(userID uuid.UUID) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.draining {
		return false
	}
	if _, ok := r.byUser[userID]; ok {
		return false
	}
	r.byUser[userID] = &liveEntry{}
	return true
}

// Release frees the user's slot. It is idempotent: releasing a free or
// already-closed slot is a no-op, so deferred Releases stay safe on every
// return path. Release never runs the forced-close hook (normal call end);
// CloseBySession/CloseByUser run it (forced close).
func (r *LiveRegistry) Release(userID uuid.UUID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.removeLocked(userID)
}

// IsActive reports whether userID currently holds a call slot. The /me/usage
// handler overlays this onto the stored Usage as callActive.
func (r *LiveRegistry) IsActive(userID uuid.UUID) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.byUser[userID]
	return ok
}

// track binds a dialed session and its forced-close hook to the user's
// reservation. Task 11 calls it right after the Gemini dial succeeds (same
// package). It reports false and records nothing when the user holds no
// reservation: a failed or released reservation must never manufacture a
// slot, or CloseByUser could close a call that was never admitted. The
// normal flow always Reserves first, so false means a caller bug.
func (r *LiveRegistry) track(sessionID, userID uuid.UUID, close func()) bool {
	return r.trackWithDrain(sessionID, userID, close, nil)
}

func (r *LiveRegistry) trackWithDrain(sessionID, userID uuid.UUID, closeFn, drainFn func()) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.draining {
		return false
	}
	e, ok := r.byUser[userID]
	if !ok {
		return false
	}
	if e.sessionID != uuid.Nil {
		delete(r.bySession, e.sessionID)
	}
	e.sessionID = sessionID
	e.close = closeFn
	e.drain = drainFn
	r.bySession[sessionID] = userID
	return true
}

// removeLocked deletes the user's entry and its session index. Call with mu
// held.
func (r *LiveRegistry) removeLocked(userID uuid.UUID) {
	e, ok := r.byUser[userID]
	if !ok {
		return
	}
	if e.sessionID != uuid.Nil {
		delete(r.bySession, e.sessionID)
	}
	delete(r.byUser, userID)
	if r.emptyCh != nil && len(r.byUser) == 0 {
		close(r.emptyCh)
		r.emptyCh = nil
	}
}

// IsDraining reports whether Drain has been initiated.
func (r *LiveRegistry) IsDraining() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.draining
}

// Drain refuses new reservations, notifies every live session to close with
// 1001 ("going away"), and waits until all handlers Release or ctx expires.
// Idempotent: a second call waits for remaining handlers without re-sending
// drain frames.
func (r *LiveRegistry) Drain(ctx context.Context) {
	r.mu.Lock()
	alreadyDraining := r.draining
	r.draining = true
	if len(r.byUser) == 0 {
		r.mu.Unlock()
		return
	}
	if r.emptyCh == nil {
		r.emptyCh = make(chan struct{})
	}
	ch := r.emptyCh
	var hooks []func()
	if !alreadyDraining {
		hooks = make([]func(), 0, len(r.byUser))
		for _, e := range r.byUser {
			if e.drain != nil {
				hooks = append(hooks, e.drain)
			} else if e.close != nil {
				hooks = append(hooks, e.close)
			}
		}
	}
	r.mu.Unlock()

	for _, fn := range hooks {
		fn()
	}

	select {
	case <-ch:
	case <-ctx.Done():
	}
}

// takeLocked removes the user's entry and returns its close hook (possibly
// nil). Call with mu held; the caller runs the hook AFTER unlocking, so a
// slow or reentrant closer cannot deadlock the registry.
func (r *LiveRegistry) takeLocked(userID uuid.UUID) func() {
	e, ok := r.byUser[userID]
	if !ok {
		return nil
	}
	r.removeLocked(userID)
	return e.close
}

// CloseBySession force-closes the live call owned by session id (logout
// path). Unknown ids, and ids whose session does not own the user's current
// call, are no-ops.
func (r *LiveRegistry) CloseBySession(id uuid.UUID) {
	r.mu.Lock()
	userID, ok := r.bySession[id]
	if !ok {
		r.mu.Unlock()
		return
	}
	e, ok := r.byUser[userID]
	if !ok || e.sessionID != id {
		r.mu.Unlock()
		return
	}
	close := r.takeLocked(userID)
	r.mu.Unlock()
	if close != nil {
		close()
	}
}

// CloseByUser force-closes the user's live call, if any (account linking and
// DELETE /me/account paths). Unknown users are no-ops.
func (r *LiveRegistry) CloseByUser(userID uuid.UUID) {
	r.mu.Lock()
	close := r.takeLocked(userID)
	r.mu.Unlock()
	if close != nil {
		close()
	}
}

// GlobalBreaker is the optional process-wide daily circuit breaker
// (ZIFLO_DAILY_CALLS_GLOBAL, default 0 = off): an in-memory counter of calls
// started today (UTC), checked before the per-user `calls` increment and
// rejected with the same `quota_exceeded` code. The count resets both on
// restart and lazily on the UTC day rollover (design §7). The reset-on-
// restart behavior is the accepted single-instance trade-off.
type GlobalBreaker struct {
	mu    sync.Mutex
	limit int
	day   string
	count int
}

// NewGlobalBreaker returns a breaker admitting at most limit calls per UTC
// day. A non-positive limit disables the breaker: Allow always reports true
// and nothing is counted.
func NewGlobalBreaker(limit int) *GlobalBreaker {
	return &GlobalBreaker{limit: limit}
}

// breakerDay formats now as the UTC calendar day the counter is bucketed on.
func breakerDay(now time.Time) string {
	return now.UTC().Format("2006-01-02")
}

// Allow reports whether one more call may start now, consuming one slot when
// admitted. A disabled breaker (limit <= 0) always admits. Crossing into a
// new UTC day resets the count before admitting.
func (b *GlobalBreaker) Allow(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.limit <= 0 {
		return true
	}
	day := breakerDay(now)
	if day != b.day {
		b.day, b.count = day, 0
	}
	if b.count >= b.limit {
		return false
	}
	b.count++
	return true
}

// Count reports calls started on now's UTC day (0 for a disabled breaker or
// a fresh day). Test/observability hook; admission uses Allow.
func (b *GlobalBreaker) Count(now time.Time) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.limit <= 0 || breakerDay(now) != b.day {
		return 0
	}
	return b.count
}

// admitCall is the single server-side choke point for starting a billable
// call (design §7 cost-control ordering). It checks the global daily breaker
// BEFORE the per-user ChargeCall, so a tripped breaker rejects with the
// same auth.ErrQuotaExceeded the WS layer maps to the in-socket
// `quota_exceeded` frame — and the per-user `calls` counter is untouched,
// because ChargeCall never runs. A disabled breaker (limit 0) always admits
// here; the per-user caps still apply inside ChargeCall. The UTC-day
// rollover reset lives in Allow, so no restart or cron is needed. Task 11
// calls this after Reserve and before the Gemini dial:
//
//	if !live.Reserve(userID) { ... call_already_active ... }
//	defer live.Release(userID)
//	usage, err := d.admitCall(ctx, userID, pinnedDay)
//	if errors.Is(err, auth.ErrQuotaExceeded) { ... quota_exceeded ... }
//	// dial Gemini; on dial failure refund once via the call's RefundGuard.
func (d *appDeps) admitCall(ctx context.Context, userID uuid.UUID, day time.Time) (auth.Usage, error) {
	if d.breaker != nil && !d.breaker.Allow(day) {
		return auth.Usage{}, auth.ErrQuotaExceeded
	}
	return d.store.ChargeCall(ctx, userID, day, d.cfg.DailyCallsPerUser, d.cfg.DailyCallMinutes)
}
