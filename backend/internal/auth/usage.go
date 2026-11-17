package auth

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Usage + daily quota accounting (design §7: "Per-user cost controls").
//
// Ordering (fixed): (1) reserve the per-user registry slot (LiveRegistry in
// cmd/server), (2) ChargeCall atomically checks+increments `calls` and
// charges the first 60 seconds, (3) dial Gemini, (4) on dial failure release
// the slot AND RefundCall on the PINNED day. Quota is therefore checked
// before any provider spend. Task 11 wires this into the WS handler; this
// file provides the primitives and their tests.
//
// Days are UTC calendar days. The caller pins the day at connect time and
// passes it to every later call, so a call crossing UTC midnight keeps
// charging the day it started on (no new-row miss at 00:00 UTC).

// ErrQuotaExceeded reports an exhausted daily call or minute cap. The WS
// layer maps it to the in-socket `quota_exceeded` error frame.
var ErrQuotaExceeded = errors.New("auth: quota exceeded")

// Usage is the single pre-flight/call-screen snapshot: the DB counters for
// the pinned day plus the budgets they count against. CallActive is liveness,
// not storage: Store.Usage always reports false (the store cannot see the
// registry) and the /me/usage handler overlays the registry state;
// ChargeCall reports true because a successful charge means the caller holds
// the slot for a call that is now active.
type Usage struct {
	CallActive   bool `json:"callActive"`
	CallsLeft    int  `json:"callsLeft"`
	MinutesLeft  int  `json:"minutesLeft"`
	DailyCalls   int  `json:"dailyCalls"`
	DailyMinutes int  `json:"dailyMinutes"`
}

// usageDay formats the pinned day as a UTC calendar date for the call_usage
// day column. Callers pass a time.Time already pinned at connect time; the
// UTC conversion here only normalizes the representation.
func usageDay(day time.Time) string {
	return day.UTC().Format("2006-01-02")
}

// buildUsage derives the snapshot from raw counters. Minutes are whole
// elapsed minutes (call_seconds / 60); remaining budgets clamp at zero, so
// an over-limit row (possible only via direct SQL) never reports negative.
func buildUsage(calls int, callSeconds int64, maxCalls, maxMinutes int, active bool) Usage {
	minutes := int(callSeconds / 60)
	return Usage{
		CallActive:   active,
		CallsLeft:    max(0, maxCalls-calls),
		MinutesLeft:  max(0, maxMinutes-minutes),
		DailyCalls:   calls,
		DailyMinutes: minutes,
	}
}

// ChargeCall atomically checks the daily caps and, when admitted, increments
// `calls` by one and charges the first 60 seconds in the SAME statement:
//
//	INSERT ... ON CONFLICT (user_id, day) DO UPDATE ... WHERE calls < limit
//
// A concurrent race at limit 1 therefore admits exactly one caller; every
// other caller sees zero affected rows and gets ErrQuotaExceeded. A fresh
// day always inserts (there is no existing row to violate the cap), so
// degenerate budgets (maxCalls <= 0, or a minute cap below the 60s first
// charge) are rejected in Go before touching the DB.
func (s *Store) ChargeCall(ctx context.Context, userID uuid.UUID, day time.Time, maxCalls, maxMinutes int) (Usage, error) {
	if maxCalls <= 0 || maxMinutes <= 0 {
		return Usage{}, ErrQuotaExceeded
	}
	var calls int
	var callSeconds int64
	err := s.pool.QueryRow(ctx,
		`insert into call_usage (user_id, day, calls, call_seconds)
		 values ($1, $2::date, 1, 60)
		 on conflict (user_id, day) do update set
		   calls = call_usage.calls + 1,
		   call_seconds = call_usage.call_seconds + 60
		 where call_usage.calls < $3
		   and call_usage.call_seconds + 60 <= $4
		 returning calls, call_seconds`,
		userID.String(), usageDay(day), maxCalls, int64(maxMinutes)*60).
		Scan(&calls, &callSeconds)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// Conflict row existed but the WHERE cap check failed: the
			// daily call or minute quota is exhausted.
			return Usage{}, ErrQuotaExceeded
		}
		return Usage{}, fmt.Errorf("auth: charge call: %w", err)
	}
	return buildUsage(calls, callSeconds, maxCalls, maxMinutes, true), nil
}

// HeartbeatMinute charges one more minute to the PINNED day at the start of
// each minute (including the first minute after the ChargeCall's up-front
// 60s). The `+ 60 <= limit` guard means the total never overshoots the cap
// by a partial minute: when fewer than 60 seconds remain the write affects
// zero rows and reports (false, nil), and the caller closes the session with
// `quota_exceeded`. A missing row (no usage yet, or the account was deleted
// out from under the call) is also (false, nil): Task 11 treats a missing
// row after account deletion as already-gone, never a user-facing error.
func (s *Store) HeartbeatMinute(ctx context.Context, userID uuid.UUID, day time.Time, maxMinutes int) (bool, error) {
	tag, err := s.pool.Exec(ctx,
		`update call_usage set call_seconds = call_seconds + 60
		 where user_id = $1 and day = $2::date and call_seconds + 60 <= $3`,
		userID.String(), usageDay(day), int64(maxMinutes)*60)
	if err != nil {
		return false, fmt.Errorf("auth: heartbeat minute: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// RefundCall reverses one ChargeCall on the PINNED day (`calls - 1`,
// `call_seconds - 60`, both clamped at zero so a repeated refund is a
// no-op instead of driving the counters negative). Idempotence per call is
// enforced by a local flag on the session object in the caller, which calls
// this exactly once; the clamp is the safety net underneath. Zero affected
// rows (deleted account) is nil: the account is already gone, so there is
// nothing to refund to. A returned error is for the caller to log, never to
// surface to the user.
func (s *Store) RefundCall(ctx context.Context, userID uuid.UUID, day time.Time) error {
	if _, err := s.pool.Exec(ctx,
		`update call_usage
		 set calls = greatest(calls - 1, 0),
		     call_seconds = greatest(call_seconds - 60, 0)
		 where user_id = $1 and day = $2::date`,
		userID.String(), usageDay(day)); err != nil {
		return fmt.Errorf("auth: refund call: %w", err)
	}
	return nil
}

// RefundGuard is the caller-held exactly-once flag for one call's refund
// (design §7: "The refund is idempotent per call (a local flag on the
// session object ...)"). The WS session object in Task 11 holds one
// RefundGuard per call and refunds through Do, never through RefundCall
// directly.
//
// RefundCall's GREATEST clamp alone is NOT enough: it only makes a repeat
// idempotent at zero. With history > 1 (e.g. two charges on the day), a
// duplicate raw refund would over-decrement (2 -> 0 instead of 2 -> 1) and
// hand the user a free call. The guard's CompareAndSwap makes the refund
// run at most once however many times (or goroutines) invoke it; the clamp
// underneath stays as the safety net for direct-SQL or legacy callers.
//
// The zero value is ready to use. One guard per call: never share a guard
// across calls.
type RefundGuard struct {
	done atomic.Bool
}

// Do runs one RefundCall on the pinned day unless this guard already ran one.
// It reports whether the refund ran: (true, nil) on the single execution,
// (false, nil) on every later attempt (no decrement, no error). A refund
// that fails is still consumed — the caller logs the error and never
// retries, because a lost response after a landed write must not become a
// double decrement. Refund errors are for logging only, never for the user.
func (g *RefundGuard) Do(ctx context.Context, s *Store, userID uuid.UUID, day time.Time) (bool, error) {
	if !g.done.CompareAndSwap(false, true) {
		return false, nil
	}
	if err := s.RefundCall(ctx, userID, day); err != nil {
		return false, err
	}
	return true, nil
}

// Usage reads the counters for the pinned day (zeros when the user has no
// row yet) and reports the remaining budgets. CallActive is always false
// here: the store has no liveness signal, so the /me/usage handler overlays
// the registry state before responding.
func (s *Store) Usage(ctx context.Context, userID uuid.UUID, day time.Time, maxCalls, maxMinutes int) (Usage, error) {
	var calls int
	var callSeconds int64
	if err := s.pool.QueryRow(ctx,
		`select calls, call_seconds from call_usage where user_id = $1 and day = $2::date`,
		userID.String(), usageDay(day)).Scan(&calls, &callSeconds); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return buildUsage(0, 0, maxCalls, maxMinutes, false), nil
		}
		return Usage{}, fmt.Errorf("auth: usage: %w", err)
	}
	return buildUsage(calls, callSeconds, maxCalls, maxMinutes, false), nil
}

// WarningAfter returns how long into a call the server should send the
// non-fatal `call_time_limit` notice: one minute before the tighter of the
// server-enforced max call duration and the remaining daily minute budget.
// minutesLeft is in minutes (the Usage.MinutesLeft unit); the result clamps
// at zero so degenerate budgets warn immediately instead of scheduling a
// negative timer.
func WarningAfter(maxCallSeconds, minutesLeft int) time.Duration {
	after := min(maxCallSeconds, minutesLeft*60) - 60
	return time.Duration(max(0, after)) * time.Second
}
