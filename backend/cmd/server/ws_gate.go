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
	"ziflo/backend/internal/gemini"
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
//
// Single-writer invariant: gorilla permits one concurrent writer per socket.
// Every frame the gate emits after the session exists goes through
// Session.SendControlFrame (serialised by the session's clientMu). The two
// admission refusals below use the raw socket only because they run before
// the provider leg starts — no session writer exists yet on that path.

const (
	// wsWriteTimeout bounds one admission-refusal write, so a stuck peer
	// cannot pin the upgrade path.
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

// wsCall is one admitted call: the socket plus the browser session that owns
// every write to it. The dial seam receives the whole call so stubs can read
// from conn while production serves through sess.
type wsCall struct {
	conn *websocket.Conn
	sess *session.Session
	req  *http.Request
}

// sendRefusal writes an admission refusal before the provider leg starts. No
// session writer exists on this path yet, so the raw socket write cannot race
// anything. It is the authoritative fallback for races and stale usage: the
// FE pre-flight normally blocks these before the socket opens.
func (c *wsCall) sendRefusal(code string) {
	_ = c.conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
	_ = c.conn.WriteJSON(map[string]string{"type": "error", "code": code})
}

// sendErrorFrame routes a mid-call error through the session's serialised
// writer (heartbeat quota exhaustion). Never write to c.conn directly here:
// Session.Start writes from its own loops.
func (c *wsCall) sendErrorFrame(code string) {
	c.sess.SendControlFrame(gemini.ServerMessage{Type: "error", Code: code})
}

// sendTimeLimit routes the non-fatal one-minute warning through the session's
// serialised writer. The call stays open past this frame.
func (c *wsCall) sendTimeLimit(remainingSeconds int) {
	c.sess.SendControlFrame(gemini.ServerMessage{Type: "call_time_limit", RemainingSeconds: remainingSeconds})
}

// newBrowserSession builds the browser session for one admitted call from
// the upgrade query (moved from main.go). Construction is side-effect-free:
// the provider leg starts only when the dial seam runs sess.Start.
func (d *appDeps) newBrowserSession(conn *websocket.Conn, r *http.Request) *session.Session {
	lang := r.URL.Query().Get("lang")
	level := r.URL.Query().Get("level")
	accent := r.URL.Query().Get("accent")
	voice := r.URL.Query().Get("voice")
	character := r.URL.Query().Get("character")
	if character == "" {
		character = r.URL.Query().Get("persona")
	}
	topic := r.URL.Query().Get("topic")
	// Per-user "Style suggestions" toggle (Phase 4, default OFF).
	// ?style=1|true|on enables the v2 enhancement pass for this session.
	style := r.URL.Query().Get("style")
	// Query values are attacker-controlled: sanitize before they reach a
	// plain-text log line (a newline would forge a second record).
	log.Printf("[SERVER] New client connected: %s (lang: %s, level: %s, accent: %s, voice: %s, character: %s, topic_set: %v)",
		conn.RemoteAddr().String(),
		obs.SanitizeField(lang, 40), obs.SanitizeField(level, 32),
		obs.SanitizeField(accent, 16), obs.SanitizeField(voice, 64), obs.SanitizeField(character, 40), topic != "")
	sess := session.NewSessionWithAccent(conn, d.cfg, lang, level, accent, voice, character, topic)
	switch style {
	case "1", "true", "yes", "on":
		sess.SetStyleSuggestions(true)
	}
	sess.SetLimiter(d.geminiLimiter)
	sess.SetMetrics(d.metrics)
	return sess
}

// resolveCallKey returns the Gemini key this call must dial with, or writes a
// refusal frame and returns false. Order of preference:
//
//  1. the caller's stored key, decrypted with the KEK (pure BYOK path);
//  2. in dev only, the platform key from the environment.
//
// Nothing is charged before this returns, so a keyless call costs the user no
// quota. Refusal codes are actionable: key_required sends the user to Settings,
// key_unreadable says the stored value is damaged and must be re-entered. The
// refusal frames are written on the raw socket because no session writer runs
// yet on this path.
func (d *appDeps) resolveCallKey(call *wsCall, userID uuid.UUID) (string, bool) {
	if d.store == nil {
		call.sendRefusal("unavailable")
		return "", false
	}
	row, err := d.store.GetUserAPIKey(call.req.Context(), userID)
	switch {
	case err == nil:
		if d.secretBox == nil {
			// A stored key with no KEK means the deployment lost its key: the
			// row cannot be opened and must not be silently ignored.
			log.Printf("[WS] stored key present but no ZIFLO_KEY_ENCRYPTION_KEY is configured")
			call.sendRefusal("key_unreadable")
			return "", false
		}
		if row.KeyVersion != d.secretBox.Version() {
			// Only one KEK version is configured. Honouring an older row would
			// require the old key; refuse rather than guess.
			log.Printf("[WS] stored key uses KEK version %d, configured %d", row.KeyVersion, d.secretBox.Version())
			call.sendRefusal("key_unreadable")
			return "", false
		}
		plain, err := d.secretBox.Open(row.Nonce, row.Ciphertext, []byte(userID.String()))
		if err != nil {
			log.Printf("[WS] stored key failed to decrypt (tampered or wrong KEK)")
			call.sendRefusal("key_unreadable")
			return "", false
		}
		return string(plain), true
	case errors.Is(err, auth.ErrNotFound):
		// Dev convenience: the platform key stands in for a missing key. In
		// dev config that key is optional; elsewhere config.Validate forbids it.
		if d.cfg.GeminiAPIKey != "" && d.cfg.Env == "dev" {
			return d.cfg.GeminiAPIKey, true
		}
		call.sendRefusal("key_required")
		return "", false
	default:
		log.Printf("[WS] api key lookup failed: %v", obs.RedactSecrets(err.Error()))
		call.sendRefusal("unavailable")
		return "", false
	}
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

	call := &wsCall{conn: conn, sess: d.newBrowserSession(conn, r), req: r}

	// Email verification gate, before any slot or quota is touched. It is only
	// enforced when a mailer is configured: with no SMTP nobody could ever
	// verify, so blocking would lock every user out instead of protecting
	// anything. An unverified account can sign in and browse; it just cannot
	// spend a call.
	if d.mailer != nil {
		user, err := d.store.GetUserByID(r.Context(), userID)
		switch {
		case err != nil:
			log.Printf("[WS] verification check failed: %v", obs.RedactSecrets(err.Error()))
			call.sendRefusal("unavailable")
			_ = conn.Close()
			return
		case !user.EmailVerified:
			call.sendRefusal("email_unverified")
			_ = conn.Close()
			return
		}
	}

	// One active call per user (registry slot first): a second concurrent
	// upgrade is refused in-socket and never spends quota. No session writer
	// runs yet, so the raw-socket refusal cannot race.
	if !d.live.Reserve(userID) {
		if d.live.IsDraining() {
			call.sendRefusal("server_draining")
		} else {
			call.sendRefusal("call_already_active")
		}
		_ = conn.Close()
		return
	}
	// The slot release is deferred ONLY after a successful Reserve: a
	// refused call holds no slot, and releasing one would steal the live
	// call's reservation out from under it. Release is idempotent and never
	// runs the forced-close hook, so every return path below is safe:
	// normal end, dial failure, or a forced close that already removed the
	// entry via takeLocked.
	defer d.live.Release(userID)

	// Pin the UTC day at connect time: every later charge for this call
	// targets the day it started on, even across UTC midnight.
	day := time.Now().UTC()

	// BYOK: resolve the caller's key BEFORE charging anything. A user with no
	// key, or one that cannot be decrypted, must not have a call charged and
	// must not reach the provider. In dev without a KEK the platform key is
	// the fallback (config.Validate refuses that combination outside dev).
	apiKey, ok := d.resolveCallKey(call, userID)
	if !ok {
		_ = conn.Close()
		return
	}
	call.sess.SetCredentials(userID.String(), apiKey)

	usage, err := d.admitCall(r.Context(), userID, day)
	if err != nil {
		// Every admission refusal fails closed with quota_exceeded: the
		// per-user cap, the global breaker, and an unreadable quota store
		// all mean the quota could not be verified, and admitting blind
		// could overspend. Browsers cannot read a handshake rejection, so
		// the frame (not silence) is the contract.
		if !errors.Is(err, auth.ErrQuotaExceeded) {
			log.Printf("[WS] admit call refused without quota state: %v", obs.RedactSecrets(err.Error()))
		}
		call.sendRefusal("quota_exceeded")
		_ = conn.Close()
		return
	}

	var refund auth.RefundGuard
	refundOnce := func(reason string, cause error) {
		ctx, cancel := context.WithTimeout(context.Background(), wsHeartbeatDBTimeout)
		defer cancel()
		if ran, rerr := refund.Do(ctx, d.store, userID, day); rerr != nil {
			log.Printf("[WS] refund (%s): %v", obs.SanitizeField(reason, 64), obs.RedactSecrets(rerr.Error()))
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
	drainCall := func() {
		call.sess.SendControlFrame(gemini.ServerMessage{Type: "error", Code: "server_draining"})
		call.sess.CloseGoingAway("server draining")
	}
	if !d.live.trackWithDrain(authSess.ID, userID, func() { _ = conn.Close() }, drainCall) {
		if d.live.IsDraining() {
			log.Printf("[WS] drain raced admission: refunding and closing")
			refundOnce("drain-raced-admission", nil)
			call.sendRefusal("server_draining")
		} else {
			log.Printf("[WS] track without reservation (caller bug): closing without a slot")
			refundOnce("track-without-reservation", nil)
		}
		_ = conn.Close()
		return
	}

	if d.resumeStore != nil {
		fp := call.sess.SettingsFingerprint()
		if r.URL.Query().Get("resume") == "1" {
			if handle, ok := d.resumeStore.Get(userID, fp); ok {
				call.sess.SetInitialResumeHandle(handle)
			}
		} else {
			d.resumeStore.Delete(userID)
		}
		call.sess.SetOnResumeUpdate(func(handle string) {
			d.resumeStore.Put(userID, fp, handle)
		})
		clearResume := func() {
			d.resumeStore.Delete(userID)
		}
		call.sess.SetOnExplicitEnd(clearResume)
		call.sess.SetOnTerminalClose(clearResume)
	}

	// Heartbeat and warning ride alongside the blocking provider leg and
	// write through the session, so all three writers (session loops,
	// heartbeat, warning) serialise on the session's clientMu. done closes
	// when the handler returns.
	done := make(chan struct{})
	defer close(done)
	go d.wsHeartbeatLoop(done, call, userID, day)
	go d.wsWarnOnce(done, call, auth.WarningAfter(d.cfg.MaxCallSeconds, usage.MinutesLeft))

	dial := d.dialServe
	if dial == nil {
		dial = d.defaultDialServe
	}
	// A non-nil dial error means the call never connected: Session.Start
	// reports only the initial provider-dial outcome, so a mid-call end
	// returns nil and keeps its charges. Release the slot (deferred) and
	// refund the up-front charge exactly once.
	if derr := dial(r.Context(), call); derr != nil {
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
// rules: quota exhaustion closes with quota_exceeded (via the session, never
// the raw socket), three consecutive database write failures close silently
// (logged), and a deleted account stops the loop quietly. done closes when
// the call ends.
func (d *appDeps) wsHeartbeatLoop(done <-chan struct{}, call *wsCall, userID uuid.UUID, day time.Time) {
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
				if d.resumeStore != nil {
					d.resumeStore.Delete(userID)
				}
				log.Printf("[WS] heartbeat: account gone, stopping quietly")
				return
			case heartbeatQuota:
				if d.resumeStore != nil {
					d.resumeStore.Delete(userID)
				}
				call.sendErrorFrame("quota_exceeded")
				_ = call.conn.Close()
				return
			case heartbeatWriteFailed:
				log.Printf("[WS] heartbeat write failed: %v", obs.RedactSecrets(errorString(err)))
				failures++
				if failures >= wsHeartbeatMaxFailures {
					log.Printf("[WS] heartbeat failed %d times in a row; closing the call fail-closed", failures)
					_ = call.conn.Close()
					return
				}
			}
		}
	}
}

// wsWarnOnce sends the non-fatal call_time_limit notice once, at the clamped
// offset from the call start, through the session's serialised writer.
// WarningAfter already clamps at zero, so time.After fires immediately for
// degenerate budgets instead of scheduling a negative timer.
func (d *appDeps) wsWarnOnce(done <-chan struct{}, call *wsCall, after time.Duration) {
	select {
	case <-done:
		return
	case <-time.After(after):
		call.sendTimeLimit(60)
	}
}

// defaultDialServe runs the provider leg: it blocks in sess.Start until the
// call ends and reports Start's initial-dial outcome. A nil return means the
// call connected (mid-call ends keep their charges); a non-nil return means
// the provider leg never connected and the gate refunds.
func (d *appDeps) defaultDialServe(_ context.Context, call *wsCall) error {
	// Session.Start carries its own panic boundary, so a bad turn closes that
	// call only (ERR-7).
	return call.sess.Start()
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
