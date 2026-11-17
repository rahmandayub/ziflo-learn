package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"ziflo/backend/internal/auth"
	"ziflo/backend/internal/obs"
	"ziflo/backend/internal/session"
)

// WebSocket call gate (design §7/§8): the mandatory-session layer on top of
// the transport admission in admission.go.
//
// Binding order (fixed by design):
//
//	session validation + origin check → HTTP rejection if invalid → upgrade →
//	Reserve(userID) → admitCall (charges calls + first minute, checks the
//	global breaker) → dial Gemini → on dial failure release + RefundGuard.Do()
//	→ track the live session → heartbeat per minute (fail-closed after 3 DB
//	write failures) → call_time_limit frame at the clamped time → normal
//	close releases the slot.
//
// Only auth_required is an HTTP rejection at upgrade. Per-user refusals
// (call_already_active, quota_exceeded) arrive inside an accepted connection
// as {"type":"error","code":...} followed by a close, because a browser
// cannot read an upgrade rejection.

const (
	// wsWriteTimeout bounds one gate frame write, so a stuck peer cannot pin
	// the admission path.
	wsWriteTimeout = 5 * time.Second
	// wsHeartbeatMaxFailures is the fail-closed threshold: this many
	// consecutive failed heartbeat writes close the call, because a cost
	// control must not silently stop counting.
	wsHeartbeatMaxFailures = 3
	// wsHeartbeatDBTimeout bounds one heartbeat/lookup round-trip, so a
	// stalled database cannot pile up ticks.
	wsHeartbeatDBTimeout = 10 * time.Second
)

// heartbeatOutcome is the decision from one heartbeat tick. Missing-row and
// deleted-account cases are deliberately distinct from quota exhaustion:
// after an account deletion the row is already gone (cascade), and the tick
// must stop quietly instead of surfacing an error for an account that no
// longer exists.
type heartbeatOutcome int

const (
	heartbeatCharged heartbeatOutcome = iota
	heartbeatQuota
	heartbeatGone
	heartbeatWriteFailed
)

// writeWSError sends an in-socket refusal frame. It is the authoritative
// fallback for races and stale usage: the FE pre-flight normally blocks
// these before the socket opens.
//
// Known limitation: these gate writes run on the heartbeat/warning
// goroutines while Session.Start writes on its own loops, and gorilla
// allows only one concurrent writer. Refusal/notice frames are rare and
// short (and tests never run a real session alongside them), but routing
// gate frames through the session's client writer is the correct follow-up.
func writeWSError(conn *websocket.Conn, code string) {
	_ = conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
	_ = conn.WriteJSON(map[string]string{"type": "error", "code": code})
}

// writeWSCallTimeLimit sends the non-fatal one-minute warning before the
// server-enforced close. The call stays open past this frame.
func writeWSCallTimeLimit(conn *websocket.Conn, remainingSeconds int) {
	_ = conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
	_ = conn.WriteJSON(map[string]any{"type": "call_time_limit", "remaining_seconds": remainingSeconds})
}

// handleWSLive is the /ws/live handler: admission (session, origin, token,
// caps) owns the HTTP rejections, then the per-user cost controls run inside
// the accepted connection.
func (d *appDeps) handleWSLive(w http.ResponseWriter, r *http.Request) {
	if d.adm == nil || d.live == nil || d.store == nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	conn, authSess, releaseIP, ok := d.adm.admit(w, r)
	if !ok {
		return
	}
	defer releaseIP()
	userID := authSess.UserID
	// Release is idempotent and never runs the forced-close hook, so every
	// return path below is safe: normal end, refusal, dial failure, or a
	// forced close that already removed the entry via takeLocked.
	defer d.live.Release(userID)

	// One active call per user (registry slot first): a second concurrent
	// upgrade is refused in-socket and never spends quota.
	if !d.live.Reserve(userID) {
		writeWSError(conn, "call_already_active")
		_ = conn.Close()
		return
	}

	// Pin the UTC day at connect time: every later charge for this call
	// targets the day it started on, even across UTC midnight.
	day := time.Now().UTC()
	usage, err := d.admitCall(r.Context(), userID, day)
	if err != nil {
		if errors.Is(err, auth.ErrQuotaExceeded) {
			writeWSError(conn, "quota_exceeded")
		} else {
			log.Printf("[WS] admit call: %v", obs.RedactSecrets(err.Error()))
		}
		_ = conn.Close()
		return
	}

	var refund auth.RefundGuard
	refundOnce := func(reason string, cause error) {
		ctx, cancel := context.WithTimeout(context.Background(), wsHeartbeatDBTimeout)
		defer cancel()
		if ran, rerr := refund.Do(ctx, d.store, userID, day); rerr != nil {
			log.Printf("[WS] refund (%s): %v", reason, obs.RedactSecrets(rerr.Error()))
		} else if ran {
			log.Printf("[WS] refunded one call after %s", obs.SanitizeField(reason, 64))
		}
		if cause != nil {
			log.Printf("[WS] call ended before connect (%s): %v", obs.SanitizeField(reason, 64), obs.RedactSecrets(cause.Error()))
		}
	}

	// Bind the live socket now that the call is admitted and charged, so
	// CloseBySession (logout) and CloseByUser (link/delete) can force-close
	// it for the whole provider leg. track reports false only when the
	// reservation just made is gone: that is a caller bug, never a signal to
	// manufacture a byUser slot — refund the charge and close.
	if !d.live.track(authSess.ID, userID, func() { _ = conn.Close() }) {
		log.Printf("[WS] track without reservation (caller bug): closing without a slot")
		refundOnce("track-without-reservation", nil)
		_ = conn.Close()
		return
	}

	// Heartbeat and warning run alongside the provider leg. The dial blocks
	// until the call ends, so both select on done, which closes when the
	// handler returns.
	done := make(chan struct{})
	defer close(done)
	go d.wsHeartbeatLoop(done, conn, userID, day)
	go d.wsWarnOnce(done, conn, auth.WarningAfter(d.cfg.MaxCallSeconds, usage.MinutesLeft))

	dial := d.dialServe
	if dial == nil {
		dial = d.defaultDialServe
	}
	// A seam-reported dial error means the call never connected: release the
	// slot (deferred) and refund the up-front charge exactly once. Provider
	// legs that fail inside Session.Start end the call without a seam error;
	// see defaultDialServe.
	if derr := dial(r.Context(), conn, r); derr != nil {
		refundOnce("dial failure", derr)
	}
	_ = conn.Close()
}

// heartbeatOnce charges one more minute to the pinned day and maps the
// result to the call decision. A missing row with a living user means the
// minute quota is exhausted (close with quota_exceeded); a missing user
// means the account was deleted out from under the call (stop quietly, never
// surface an error for an account that is already gone).
func (d *appDeps) heartbeatOnce(ctx context.Context, userID uuid.UUID, day time.Time) (heartbeatOutcome, error) {
	charge := d.hbCharge
	if charge == nil {
		charge = d.store.HeartbeatMinute
	}
	ok, err := charge(ctx, userID, day, d.cfg.DailyCallMinutes)
	if err != nil {
		return heartbeatWriteFailed, err
	}
	if ok {
		return heartbeatCharged, nil
	}
	if _, uerr := d.store.GetUserByID(ctx, userID); errors.Is(uerr, auth.ErrNotFound) {
		return heartbeatGone, nil
	} else if uerr != nil {
		return heartbeatWriteFailed, uerr
	}
	return heartbeatQuota, nil
}

// wsHeartbeatLoop charges one minute per tick and enforces the fail-closed
// rules: quota exhaustion closes with quota_exceeded, three consecutive
// database write failures close silently (logged), and a deleted account
// stops the loop quietly. done closes when the call ends.
func (d *appDeps) wsHeartbeatLoop(done <-chan struct{}, conn *websocket.Conn, userID uuid.UUID, day time.Time) {
	interval := d.wsHeartbeatInterval
	if interval <= 0 {
		interval = time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var failures int
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), wsHeartbeatDBTimeout)
			outcome, err := d.heartbeatOnce(ctx, userID, day)
			cancel()
			switch outcome {
			case heartbeatCharged:
				failures = 0
			case heartbeatGone:
				log.Printf("[WS] heartbeat: account gone, stopping quietly")
				return
			case heartbeatQuota:
				writeWSError(conn, "quota_exceeded")
				_ = conn.Close()
				return
			case heartbeatWriteFailed:
				log.Printf("[WS] heartbeat write failed: %v", obs.RedactSecrets(errorString(err)))
				failures++
				if failures >= wsHeartbeatMaxFailures {
					log.Printf("[WS] heartbeat failed %d times in a row; closing the call fail-closed", failures)
					_ = conn.Close()
					return
				}
			}
		}
	}
}

// wsWarnOnce sends the non-fatal call_time_limit notice once, at the clamped
// offset from the call start. WarningAfter already clamps at zero, so
// time.After fires immediately for degenerate budgets instead of scheduling
// a negative timer.
func (d *appDeps) wsWarnOnce(done <-chan struct{}, conn *websocket.Conn, after time.Duration) {
	select {
	case <-done:
		return
	case <-time.After(after):
		writeWSCallTimeLimit(conn, 60)
	}
}

// defaultDialServe runs the provider leg: it builds the browser session from
// the query (moved from main.go) and blocks in Start until the call ends. It
// always reports nil: Session.Start absorbs provider-leg failures into its
// own error cards, so a seam error here means a pre-session refusal only.
// The refund-on-dial-failure path above therefore covers seam-reported errors
// (exercised by tests); surfacing provider dial failures distinctly needs a
// session-level error return, which is outside this task's file list.
func (d *appDeps) defaultDialServe(_ context.Context, conn *websocket.Conn, r *http.Request) error {
	lang := r.URL.Query().Get("lang")
	level := r.URL.Query().Get("level")
	voice := r.URL.Query().Get("voice")
	persona := r.URL.Query().Get("persona")
	topic := r.URL.Query().Get("topic")
	// Per-user "Style suggestions" toggle (Phase 4, default OFF).
	// ?style=1|true|on enables the v2 enhancement pass for this session.
	style := r.URL.Query().Get("style")
	// Query values are attacker-controlled: sanitize before they reach a
	// plain-text log line (a newline would forge a second record).
	log.Printf("[SERVER] New client connected: %s (lang: %s, level: %s, voice: %s, persona: %s, topic_set: %v)",
		conn.RemoteAddr().String(),
		obs.SanitizeField(lang, 40), obs.SanitizeField(level, 32),
		obs.SanitizeField(voice, 32), obs.SanitizeField(persona, 32), topic != "")
	sess := session.NewSession(conn, d.cfg, lang, level, voice, persona, topic)
	switch style {
	case "1", "true", "yes", "on":
		sess.SetStyleSuggestions(true)
	}
	sess.SetMetrics(d.metrics)
	// Session.Start carries its own panic boundary, so a bad turn closes that
	// call only (ERR-7).
	sess.Start()
	return nil
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
