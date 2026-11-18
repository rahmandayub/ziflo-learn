package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/gorilla/websocket"
	"ziflo/backend/internal/config"
	"ziflo/backend/internal/gemini"
	"ziflo/backend/internal/obs"
)

type Session struct {
	clientConn   *websocket.Conn
	geminiClient *gemini.Client
	cfg          *config.Config
	// feedbackProfile is the contract resolved once at construction
	// ("" = v1, "v2" = correction + non-blocking enhancement). Stored on the
	// session rather than read from cfg per turn so an A/B assignment cannot
	// change mid-conversation.
	feedbackProfile string
	// sessionID correlates this browser call across client, backend and
	// provider logs. Never contains user data (DEBUGGING-STANDARDS TRC-2).
	sessionID string
	// log is the injected sink. Business code emits semantic events through it
	// and never formats log lines itself (LOG-17, DEC-4).
	log *obs.Logger
	// metrics is the product metric set (OBS-5). Nil-safe: sessions built in
	// tests and by embedders carry none.
	metrics   *obs.ZifloMetrics
	createdAt time.Time
	// latencySince marks activityEnd so the first output audio can measure
	// activityEnd -> first audio, the metric users actually feel (OBS-5).
	latencySince time.Time
	latencyMu    sync.Mutex
	latencyDone  bool
	targetLang   string
	userLevel    string
	voiceName    string
	personaName  string
	topic        string
	// styleSuggestions is the per-user "Style suggestions" toggle (Phase 4).
	// Default OFF; persisted client-side (localStorage) and sent as ?style=.
	// It gates only the enhancement pass, never the correction.
	styleSuggestions bool
	// keyHash identifies the per-key token bucket without storing the key.
	// BYOK: each user's key gets its own bucket. Empty only in a dev session
	// that fell back to the platform key.
	keyHash string
	// userID is the authenticated account that owns this call. Set by the WS
	// gate alongside the credentials; empty for offline harnesses.
	userID string
	// apiKey is the caller's Gemini key, injected by the WS gate after it is
	// decrypted from the store. It is never logged and never reaches the
	// browser. Empty means "no credentials yet": Start refuses the call.
	apiKey string
	// limiter is the per-key token budget. Defaults to the process-wide
	// instance; tests inject a fresh one.
	limiter *gemini.PerKeyLimiter
	// tierDowngradeReason records a Phase 4 auto-fallback to v1 (low-tier key
	// or inaccessible model). Non-empty means the user gets a one-time notice.
	tierDowngradeReason string
	// enhancementPool reuses one enhancement connection per user session
	// when ZIFLO_ENHANCEMENT_POOL=1 (Phase 5). Nil when disabled.
	enhancementPool *enhancementConnPool
	clientMu        sync.Mutex
	isClosed        bool
	closeMu         sync.Mutex
	// lifetimeTimer enforces MaxSessionMins independently of client traffic.
	// Guarded by closeMu (armed once, stopped on Close).
	lifetimeTimer *time.Timer
	// Manual-VAD turn state. The client signals activityStart on press and
	// activityEnd on release; this flag keeps the two idempotent so a lost
	// activityEnd (socket drop, blur, mic loss) can be repaired by the next
	// turn instead of leaving Gemini waiting inside an open activity.
	activityOpen   bool
	activityOpenMu sync.Mutex
	// Set when the client aborts a turn it opened (press released before any
	// sustained speech). Gemini may still answer that empty turn, so every
	// server-side event is dropped until the aborted turn's turnComplete
	// arrives or the next real turn starts. Gemini emits in order on one
	// socket, so the aborted turn's turnComplete always precedes the next
	// turn's audio.
	discardResponse      bool
	discardResponseAt    time.Time
	discardResponseUntil time.Time
	discardReason        string
	discardResponseMu    sync.Mutex
	// Test seam: when set, manual-VAD frames go here instead of the live client.
	activitySender activitySender
	// Test seam: when set, browser frames go here instead of the socket, so a
	// test can model a slow consumer without depending on OS buffer sizes.
	clientWrite func(gemini.ServerMessage) error
	// Bench seam: delay the tool acknowledgement to model a slow tool
	// round-trip (cmd/latencybench). Zero in production.
	toolResponseDelay time.Duration
	// Debug diagnostics (ZIFLO_DEBUG). Turn ids let a live acceptance run line
	// up client, backend and Gemini events without any audio content.
	turnMu        sync.Mutex
	turnSeq       int
	activitySince time.Time
	lastEndAt     time.Time
	lastEndTurn   int
	inChunkCount  int
	outChunkCount int
	// Per-turn event timeline (Task 1): end of user turn, function call,
	// audio before/after the call, response scheduling, turnComplete. Only
	// ids, timings and booleans — never audio or text. Guarded by tlMu: the
	// Gemini read loop and the browser read loop touch it concurrently.
	tlMu     sync.Mutex
	timeline *turnTimeline
	// Barge-in accounting (suspected false barge-in). The client sends
	// `interrupt` when its own speech gate fires while Kai speaks; Gemini
	// emits `interrupted` on anything its VAD flags, including echo the
	// client gate rejected. clientBargeIn is set by the former and cleared
	// at each AI-turn close, so an `interrupted` with no matching client
	// gate counts as suspect. Counts only — never audio or text.
	interruptMu           sync.Mutex
	clientBargeIn         bool
	interruptCount        int
	interruptSuspectCount int
	// credentialsRejected is set when the provider refused the key outright.
	// It stops the transparent-reconnect loop: re-dialing with the same key
	// cannot succeed, and the learner needs to change it in Settings.
	credentialsRejected atomic.Bool
	// Resumption state: last token from SessionResumptionUpdate.
	// Used for transparent reconnect when Google resets the connection
	// (~10 minutes) without restarting context from scratch.
	resumeMu     sync.RWMutex
	resumeHandle string

	// User transcript and retry tracking for v2 spoke_no_tool retry.
	userTranscriptMu    sync.Mutex
	turnUserTranscript  string
	turnRetried         bool
	feedbackRetryRunner func(ctx context.Context, turnID int, text string) gemini.TurnResult

	geminiMu       sync.Mutex
	firstSetupDone bool
	reconnectGen   int
}

// maxClientTurnID bounds the turn id a browser may assert. Ids are allocated
// from a small monotonic counter; anything larger is a crafted frame.
const maxClientTurnID = 1_000_000

func NewSession(clientConn *websocket.Conn, cfg *config.Config, targetLang, userLevel, voiceName, personaName, topic string) *Session {
	targetLang = normalizeLang(targetLang)
	userLevel = normalizeLevel(userLevel)
	if !validVoice(voiceName) {
		voiceName = cfg.VoiceName
	}
	if !validPersona(personaName) {
		personaName = "Kai"
	}
	s := &Session{
		clientConn:  clientConn,
		cfg:         cfg,
		sessionID:   newSessionID(),
		createdAt:   time.Now(),
		targetLang:  targetLang,
		userLevel:   userLevel,
		voiceName:   voiceName,
		personaName: personaName,
		topic:       normalizeTopic(topic),
		limiter:     gemini.NewPerKeyLimiter(rateLimitConfigFor(cfg)),
	}
	// Resolve the feedback profile once, per session. A session must never
	// switch contract mid-conversation: the learner would see one turn with
	// alternatives and the next without, and the A/B would be unmeasurable.
	s.feedbackProfile = resolveFeedbackProfile(cfg, s.sessionID)
	// Phase 4 key-tier auto-fallback: a low-tier BYOK key (or inaccessible
	// model) drops to v1 correction-only before the first turn, and the user
	// is told why via a status notice in Start.
	if s.feedbackProfile == gemini.FeedbackProfileV2 && cfg != nil {
		if force, reason := gemini.ShouldForceV1ForTier(cfg.TPMCeiling, cfg.GeminiModel); force {
			s.feedbackProfile = ""
			s.tierDowngradeReason = string(reason)
		}
	}
	if cfg != nil && cfg.GeminiAPIKey != "" {
		// Dev convenience only: a platform key, when present, becomes this
		// session's credential. Deployed instances refuse to start with one
		// (config.Validate), and the WS gate always overrides this with the
		// caller's own key before Start.
		s.apiKey = cfg.GeminiAPIKey
		s.keyHash = gemini.KeyHash(cfg.GeminiAPIKey)
	}
	s.log = obs.NewLogger(cfg != nil && cfg.Debug).WithSession(s.sessionID)
	return s
}

// SetStyleSuggestions sets the per-user "Style suggestions" toggle (Phase 4).
// Default OFF; the client persists it and sends it as ?style=1.
func (s *Session) SetStyleSuggestions(on bool) { s.styleSuggestions = on }

// SetCredentials attaches the authenticated caller and their decrypted Gemini
// key. The WS gate calls this exactly once, after it resolves the key from the
// store and before Start dials. The key is copied but never logged; only its
// hash is used as the limiter bucket id.
func (s *Session) SetCredentials(userID, apiKey string) {
	s.userID = userID
	s.apiKey = apiKey
	if apiKey != "" {
		s.keyHash = gemini.KeyHash(apiKey)
	}
}

// HasCredentials reports whether a key was attached. The gate uses it to
// refuse a keyless call before charging quota.
func (s *Session) HasCredentials() bool { return s.apiKey != "" }

// SetLimiter injects a token budget (tests only; production uses the shared one).
func (s *Session) SetLimiter(l *gemini.PerKeyLimiter) {
	if l != nil {
		s.limiter = l
	}
}

// limiterFor returns the session limiter. It is always set at construction
// (config-derived) and replaced by the shared process limiter the server
// injects, so no reader mutates it and ZIFLO_TPM_* values actually apply.
func (s *Session) limiterFor() *gemini.PerKeyLimiter {
	if s.limiter != nil {
		return s.limiter
	}
	return gemini.DefaultPerKeyLimiter
}

// rateLimitConfigFor builds the limiter config for a session built against cfg.
// It is the single translation from config to limiter knobs, so a session
// created here and the process-wide limiter the server injects agree, and
// ZIFLO_TPM_* values apply instead of silently reverting to the defaults.
func rateLimitConfigFor(c *config.Config) gemini.RateLimitConfig {
	cfg := gemini.RateLimitConfig{}
	if c != nil {
		cfg = gemini.RateLimitConfig{
			TPMCeiling:       c.TPMCeiling,
			SafetyPct:        c.TPMSafetyPct,
			MinTurnSpacingMs: c.TPMMinSpacingMs,
			V2BudgetPct:      c.V2BudgetPct,
			V2MaxConcurrent:  c.V2MaxConcurrent,
		}
	}
	return cfg.WithDefaults()
}

// resolveFeedbackProfile decides the contract for one session.
//
// Precedence, highest first:
//  1. kill switch  -> v1 for everyone, immediately.
//  2. explicit profile (ZIFLO_FEEDBACK_PROFILE) -> that profile.
//  3. rollout percentage -> deterministic per session id, so a session cannot
//     flip between turns and a retry lands in the same arm.
//
// DEPRECATED: ZIFLO_FEEDBACK_ROLLOUT is superseded by the per-user "Style
// suggestions" toggle (Phase 4). It is kept so existing deploys do not change
// behavior, but new code must gate the enhancement on the toggle, not on this
// percentage. Do not fix the sessionID keying; leave it as is.
//
// The default configuration reaches none of these and stays on v1.
func resolveFeedbackProfile(cfg *config.Config, sessionID string) string {
	if cfg == nil {
		return ""
	}
	if cfg.FeedbackKillSwitch {
		return ""
	}
	if cfg.FeedbackProfile == gemini.FeedbackProfileV2 {
		return gemini.FeedbackProfileV2
	}
	if cfg.FeedbackRollout <= 0 {
		return ""
	}
	if cfg.FeedbackRollout >= 100 {
		return gemini.FeedbackProfileV2
	}
	// Bucket by a hash of the session id. Stable for the life of the session,
	// uniformly distributed across sessions, and independent of wall-clock
	// time, so two servers with the same config agree on the same arm.
	sum := 0
	for _, b := range []byte(sessionID) {
		sum = (sum*31 + int(b)) % 1000
	}
	if sum%100 < cfg.FeedbackRollout {
		return gemini.FeedbackProfileV2
	}
	return ""
}

// SetToolResponseDelay models a slow tool round-trip for the latency
// benchmark. It must be called before Start. Zero means "acknowledge
// immediately", which is the production behaviour.
func (s *Session) SetToolResponseDelay(d time.Duration) { s.toolResponseDelay = d }

// normalizeTopic maps empty / "surprise me" to surprise mode ("") and bounds length.
// The cleaning itself lives in gemini.SanitizeTopic, so the session path and the
// prompt builder cannot drift apart.
func normalizeTopic(topic string) string {
	cleaned := gemini.SanitizeTopic(topic)
	if strings.EqualFold(cleaned, "surprise me") {
		return ""
	}
	return cleaned
}

func (s *Session) getResumeHandle() string {
	s.resumeMu.RLock()
	defer s.resumeMu.RUnlock()
	return s.resumeHandle
}

func (s *Session) setResumeHandle(h string) {
	if h == "" {
		return
	}
	s.resumeMu.Lock()
	s.resumeHandle = h
	s.resumeMu.Unlock()
}

func (s *Session) getGeminiClient() *gemini.Client {
	s.geminiMu.Lock()
	defer s.geminiMu.Unlock()
	return s.geminiClient
}

// debugEnabled reports whether verbose manual-VAD diagnostics are on.
// Always false unless the operator opted in with ZIFLO_DEBUG.
func (s *Session) debugEnabled() bool {
	return s.cfg != nil && s.cfg.Debug
}

// debugf logs one manual-VAD diagnostic line through the injected sink. Never
// pass audio content, user text or transcripts through here: turn ids, reasons
// and timings only.
//
// The formatted detail is kept as the record message rather than split into
// fields, because these lines are read as a turn timeline. Structured call
// sites use s.log.Debug directly (LOG-3 applies to new code).
func (s *Session) debugf(format string, args ...interface{}) {
	if !s.debugEnabled() {
		return
	}
	detail := fmt.Sprintf(format, args...)
	if s.log != nil {
		s.log.Debug("session.debug", "detail", detail)
		return
	}
	log.Printf("[SESSION][debug] "+format, args...)
}

// safeGo runs body in a goroutine with a panic boundary. In Go an unrecovered
// panic in any goroutine terminates the process, so one session's bad state
// would drop every other live call (DEBUGGING-STANDARDS ERR-7).
//
// cleanup always runs, whether body panicked or not, so sockets and the Gemini
// client are released rather than leaked.
func (s *Session) safeGo(where string, body func(), cleanup func()) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				s.logPanic(where, r)
			}
			if cleanup != nil {
				cleanup()
			}
		}()
		body()
	}()
}

// logPanic records a recovered panic with a stack, scrubbing credentials from
// the free-form panic value first (the sink's deny-list only covers known keys).
func (s *Session) logPanic(where string, r any) {
	detail := obs.RedactSecrets(fmt.Sprint(r))
	if s.log != nil {
		s.log.Error("session.panic", "where", where, "panic", detail, "stack", string(debug.Stack()))
		return
	}
	log.Printf("[SESSION] panic in %s: %s\n%s", where, detail, debug.Stack())
}

// nextTurnID allocates a monotonic id for a new user turn.
func (s *Session) nextTurnID() int {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	s.turnSeq++
	return s.turnSeq
}

// adoptTurnID makes the client's turn id authoritative, so a log line on either
// side carries the same number (TRC-3). A missing id falls back to a local one
// and is flagged; a backward id is adopted but flagged as divergence, because
// silently accepting it would hide the client reloading mid-session (TRC-5).
func (s *Session) adoptTurnID(clientID int) int {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()

	// Turn ids are small monotonic counters. Negative or absurd values are
	// crafted frames: fall back to the server's own sequence instead of
	// adopting them (a huge id would poison every subsequent stamp).
	if clientID <= 0 || clientID > maxClientTurnID {
		s.turnSeq++
		if clientID > maxClientTurnID {
			s.debugf("turn_id_rejected client_turn=%d turn=%d", clientID, s.turnSeq)
		} else {
			s.debugf("turn_id_source=server_fallback turn=%d", s.turnSeq)
		}
		return s.turnSeq
	}

	diverged := clientID <= s.turnSeq
	s.turnSeq = clientID
	if diverged {
		s.debugf("turn_id_divergence client_turn=%d (client id is authoritative)", clientID)
	} else {
		s.debugf("turn_id_source=client turn=%d", clientID)
	}
	return clientID
}

// currentTurnID returns the id of the turn currently being handled.
func (s *Session) currentTurnID() int {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	return s.turnSeq
}

// lastCompletedTurnID returns the id of the user turn that most recently
// closed. Grammar feedback describes a finished utterance, so it must be
// stamped with that turn — not with whichever turn happens to be open when the
// tool call lands (a fast barge-in can already have started the next one).
// Falls back to the current turn when nothing has closed yet.
func (s *Session) lastCompletedTurnID() int {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	if s.lastEndTurn > 0 {
		return s.lastEndTurn
	}
	return s.turnSeq
}

// markActivityStart records when the open activity began.
func (s *Session) markActivityStart(turn int) {
	s.turnMu.Lock()
	s.activitySince = time.Now()
	s.turnMu.Unlock()
}

// markActivityEnd records when the activity closed, for transcription deltas.
func (s *Session) markActivityEnd(turn int) {
	s.turnMu.Lock()
	s.lastEndAt = time.Now()
	s.lastEndTurn = turn
	s.activitySince = time.Time{}
	s.turnMu.Unlock()
}

// noteTypedTurn records a typed turn as the most recently closed one. Typed
// input has no mic activity to end, so it never passes through markActivityEnd;
// without this stamp, feedback for a typed turn that follows voice turns names
// the previous voice turn and the browser cannot attach it.
func (s *Session) noteTypedTurn(turn int) {
	s.turnMu.Lock()
	s.lastEndTurn = turn
	s.turnMu.Unlock()
}

// msSinceActivityStart reports how long the current activity has been open.
func (s *Session) msSinceActivityStart() int64 {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	if s.activitySince.IsZero() {
		return -1
	}
	return time.Since(s.activitySince).Milliseconds()
}

// logInputTranscriptionDelta logs how long after activityEnd an input
// (speaker=user) transcription arrived. Text itself is never logged.
func (s *Session) logInputTranscriptionDelta(speaker string, text string) {
	if !s.debugEnabled() || speaker != "user" {
		return
	}
	s.turnMu.Lock()
	lastEnd := s.lastEndAt
	turn := s.lastEndTurn
	s.turnMu.Unlock()
	if lastEnd.IsZero() {
		s.debugf("input transcript before any activityEnd (turn=%d, chars=%d)", turn, len(text))
		return
	}
	s.debugf("input transcript +%dms after activityEnd (turn=%d, chars=%d)", time.Since(lastEnd).Milliseconds(), turn, len(text))
}

// activitySender is the manual-VAD signalling surface. It exists so the
// turn-boundary mapping (turn_start -> activityStart, turn_complete ->
// activityEnd) can be tested without dialing Gemini.
type activitySender interface {
	SendActivityStart() error
	SendActivityEnd() error
}

// getActivitySender returns the injected test sender, else the live client.
// A nil return means no activity frame can be delivered.
func (s *Session) getActivitySender() activitySender {
	if s.activitySender != nil {
		return s.activitySender
	}
	if gc := s.getGeminiClient(); gc != nil {
		return gc
	}
	return nil
}

// beginUserActivity sends activityStart to Gemini unless one is already open.
// Returns true when a frame was actually written, so the caller can log the
// real transition instead of every duplicate press.
func (s *Session) beginUserActivity(clientTurnID int) bool {
	s.activityOpenMu.Lock()
	alreadyOpen := s.activityOpen
	s.activityOpen = true
	s.activityOpenMu.Unlock()

	if alreadyOpen {
		s.debugf("activityStart ignored — activity already open (turn=%d, open=%dms)", s.currentTurnID(), s.msSinceActivityStart())
		return false
	}
	turn := s.adoptTurnID(clientTurnID)
	s.metrics.TurnStarted()
	s.markActivityStart(turn)
	s.debugf("activityStart turn=%d t=%s", turn, time.Now().Format("15:04:05.000"))
	if sender := s.getActivitySender(); sender != nil {
		if err := sender.SendActivityStart(); err != nil {
			log.Printf("[SESSION] Error sending activityStart: %v", obs.RedactSecrets(err.Error()))
		}
	}
	return true
}

// endUserActivity sends activityEnd to Gemini when a turn is open. Returns true
// when a frame was actually written. Calling it with no open activity is a
// no-op, which makes it safe on every release/cancel path.
func (s *Session) endUserActivity() bool {
	s.activityOpenMu.Lock()
	wasOpen := s.activityOpen
	s.activityOpen = false
	s.activityOpenMu.Unlock()

	if !wasOpen {
		s.debugf("activityEnd ignored — no open activity (turn=%d)", s.currentTurnID())
		return false
	}
	turn := s.currentTurnID()
	openFor := s.msSinceActivityStart()
	s.markActivityEnd(turn)
	s.markTurnEndLatency()
	s.beginTurnTimeline(turn)
	s.debugf("activityEnd turn=%d t=%s (held %dms)", turn, time.Now().Format("15:04:05.000"), openFor)
	if sender := s.getActivitySender(); sender != nil {
		if err := sender.SendActivityEnd(); err != nil {
			log.Printf("[SESSION] Error sending activityEnd: %v", obs.RedactSecrets(err.Error()))
		}
	}
	return true
}

// resetUserActivity clears local manual-VAD state without writing to Gemini.
// Used when a connection is replaced: the new Gemini socket has no open
// activity, so a stale local flag must not suppress the next activityStart.
func (s *Session) resetUserActivity() {
	s.activityOpenMu.Lock()
	wasOpen := s.activityOpen
	s.activityOpen = false
	s.activityOpenMu.Unlock()
	if wasOpen {
		s.debugf("activity state reset without activityEnd (turn=%d, open=%dms)", s.currentTurnID(), s.msSinceActivityStart())
	}
}

// discardResponseTTL bounds how long an aborted turn may suppress output. If
// Gemini never sends the aborted turn's turnComplete (e.g. it generated nothing
// at all), suppression must not leak into later turns.
const discardResponseTTL = 10 * time.Second

// setDiscardResponse arms/disarms response suppression for an aborted turn.
// The reason is debug-only bookkeeping so a suppressed reply can be explained.
func (s *Session) setDiscardResponse(v bool) {
	s.setDiscardResponseReason(v, "")
}

func (s *Session) setDiscardResponseReason(v bool, reason string) {
	s.discardResponseMu.Lock()
	s.discardResponse = v
	if v {
		s.discardResponseAt = time.Now()
		s.discardResponseUntil = time.Now().Add(discardResponseTTL)
		s.discardReason = reason
	} else {
		s.discardResponseAt = time.Time{}
		s.discardResponseUntil = time.Time{}
		s.discardReason = ""
	}
	s.discardResponseMu.Unlock()
}

// shouldDiscardResponse reports whether server output belongs to an aborted turn.
func (s *Session) shouldDiscardResponse() bool {
	s.discardResponseMu.Lock()
	if !s.discardResponse {
		s.discardResponseMu.Unlock()
		return false
	}
	if !s.discardResponseUntil.IsZero() && time.Now().After(s.discardResponseUntil) {
		// Stale guard: let normal traffic through again.
		// Capture the values under the lock, then log after unlocking so a slow
		// sink cannot stall other goroutines (DEC-9).
		age := time.Since(s.discardResponseAt).Milliseconds()
		reason := s.discardReason
		s.discardResponse = false
		s.discardResponseAt = time.Time{}
		s.discardResponseUntil = time.Time{}
		s.discardReason = ""
		s.discardResponseMu.Unlock()
		s.debugf("suppression expired after %dms (reason=%q)", age, reason)
		return false
	}
	s.discardResponseMu.Unlock()
	return true
}

// logSuppressedReply records that one server event for an aborted turn was
// dropped, with the reason and how long suppression has been active.
func (s *Session) logSuppressedReply(kind string) {
	if !s.debugEnabled() {
		return
	}
	s.discardResponseMu.Lock()
	age := time.Since(s.discardResponseAt).Milliseconds()
	reason := s.discardReason
	s.discardResponseMu.Unlock()
	// lastEndTurn is guarded by turnMu, not discardResponseMu: read it under
	// its own lock and log outside both (DEC-9: never log holding a mutex).
	s.turnMu.Lock()
	turn := s.lastEndTurn
	s.turnMu.Unlock()
	s.debugf("suppressed %s turn=%d age=%dms reason=%q", kind, turn, age, reason)
}

// abortUserActivity ends an open activity and discards whatever Gemini answers
// for it. Used when the client cancels a press that captured no sustained
// speech: activityEnd is required to close the turn (Gemini never sends
// audioStreamEnd in manual mode), but the reply to an empty turn must not
// reach the UI.
func (s *Session) abortUserActivity() bool {
	s.activityOpenMu.Lock()
	wasOpen := s.activityOpen
	s.activityOpen = false
	s.activityOpenMu.Unlock()

	if !wasOpen {
		s.debugf("turn_cancel ignored — no open activity (turn=%d)", s.currentTurnID())
		return false
	}
	turn := s.currentTurnID()
	openFor := s.msSinceActivityStart()
	s.markActivityEnd(turn)
	s.debugf("turn_cancel turn=%d t=%s (held %dms) -> activityEnd, reply suppressed", turn, time.Now().Format("15:04:05.000"), openFor)
	s.setDiscardResponseReason(true, "turn_cancel")
	// Flush a parked previous turn first: the new turn never reached
	// activityEnd, so its timeline was never armed, and the pointer still
	// holds the previous turn. Dropping it would lose that turn's report.
	s.emitPendingTimeline()
	s.metrics.TurnSuppressed()
	if sender := s.getActivitySender(); sender != nil {
		if err := sender.SendActivityEnd(); err != nil {
			log.Printf("[SESSION] Error sending activityEnd (abort): %v", obs.RedactSecrets(err.Error()))
		}
	}
	return true
}

// SupportedLanguages is the allowlist for target_language. The value reaches
// the Gemini system prompt, so only listed labels pass validation; everything
// else is rejected before it can inject prompt text or bloat tokens.
var SupportedLanguages = map[string]bool{"English": true}

// Allowlist UI-facing options so a crafted ?voice=/persona= query cannot push
// an invalid prebuilt voice to Gemini or inject prompt text via persona.
func validVoice(v string) bool {
	switch v {
	case "Aoede", "Charon", "Fenrir", "Kore", "Puck":
		return true
	default:
		return false
	}
}

func validPersona(p string) bool {
	switch p {
	case "Kai", "Elena", "Kenji":
		return true
	default:
		return false
	}
}

// normalizeLang keeps a short, plain-language label and falls back to English.
// The value reaches the system prompt, so punctuation or control characters
// that could start a new prompt line are rejected outright.
func normalizeLang(lang string) string {
	trimmed := strings.TrimSpace(lang)
	if trimmed == "" || len([]rune(trimmed)) > 40 {
		return "English"
	}
	for _, r := range trimmed {
		if unicode.IsLetter(r) || r == ' ' || r == '-' || r == '\'' {
			continue
		}
		return "English"
	}
	return trimmed
}

// normalizeLevel accepts only the UI's three levels; anything else falls back
// to Intermediate so a crafted query cannot rewrite the prompt.
func normalizeLevel(level string) string {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "beginner":
		return "Beginner"
	case "intermediate":
		return "Intermediate"
	case "advanced":
		return "Advanced"
	default:
		return "Intermediate"
	}
}

func (s *Session) isSessionClosed() bool {
	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	return s.isClosed
}

// connectGemini opens a new connection to Gemini and sends setup.
// Empty resumeHandle = new session (still opt-in to resumption to receive a token);
// filled = continue the previous conversation context.
func (s *Session) connectGemini(callbacks gemini.ClientCallbacks, resumeHandle string) (*gemini.Client, error) {
	voice := s.voiceName
	if voice == "" {
		voice = s.cfg.VoiceName
	}
	client := gemini.NewClient(
		s.apiKey,
		s.cfg.GeminiModel,
		voice,
		callbacks,
	)
	// Share the session's sink so provider-side records carry the same
	// session_id and pass through the same redaction policy.
	if s.log != nil {
		client.SetLogger(s.log)
	}
	// Benchmark instrumentation only; zero in production.
	client.SetToolResponseDelay(s.toolResponseDelay)
	// Tool-call contract for this session (blocking by default; opt-in
	// to nonblocking for the measured speak-first contract).
	if s.cfg != nil {
		client.SetCorrectionMode(s.cfg.CorrectionMode)
		client.SetFeedbackProfile(s.feedbackProfile)
	}
	if err := client.Connect(); err != nil {
		return nil, err
	}
	setupLang, setupLevel := s.targetLang, s.userLevel
	if err := client.SendSetupWithResume(setupLang, setupLevel, "", s.personaName, resumeHandle, s.topic); err != nil {
		client.CloseSilently()
		return nil, err
	}
	return client, nil
}

// jitter returns base plus a random fraction of base/2. Without it, every
// client that lost the same provider connection retries on the same schedule
// and they collide (ERR-12). The result is never below base, so a retry cannot
// be faster than the policy intends.
func jitter(base time.Duration, seed int) time.Duration {
	if base <= 0 {
		return 0
	}
	// math/rand is deliberately avoided: its global source is locked, and this
	// runs on the reconnect path. A per-call hash keeps the spread adequate
	// without contending on a shared RNG.
	n := time.Now().UnixNano() + int64(seed)
	h := uint64(n) * 6364136223846793005
	h ^= h >> 33
	frac := time.Duration(h % uint64(base/2)) // [0, base/2)
	return base + frac
}

// reconnectLoop is called when the Gemini connection drops outside user control
// (periodic server reset ~10 minutes, GoAway, network blip). The browser WS stays
// open; context is restored via the last token. Total failure -> error to FE.
func (s *Session) reconnectLoop(callbacks gemini.ClientCallbacks, gen int) {
	policy := DefaultReconnectPolicy()
	for attempt := 0; attempt < policy.MaxAttempts(); attempt++ {
		if s.isSessionClosed() {
			return
		}
		// Skip reconnect if a newer connection has already won (e.g. proactive GoAway).
		s.geminiMu.Lock()
		currentGen := s.reconnectGen
		s.geminiMu.Unlock()
		if gen != currentGen {
			return
		}
		// The policy jitters every wait, including the first: a provider reset
		// wakes many clients at once and identical delays would retry in lockstep.
		s.metrics.GeminiReconnect()
		time.Sleep(policy.DelayFor(attempt))
		if s.isSessionClosed() {
			return
		}
		s.geminiMu.Lock()
		if gen != s.reconnectGen {
			s.geminiMu.Unlock()
			return
		}
		s.geminiMu.Unlock()
		handle := s.getResumeHandle()
		if handle == "" {
			log.Println("[SESSION] No resumption handle — cannot resume, ending call")
			s.sendClientError("session_lost", "Lost connection to Kai. Please restart the call.", nil)
			s.Close()
			return
		}
		s.sendStatus("reconnecting", "Reconnecting to Kai without starting over...")
		log.Printf("[SESSION] Reconnect attempt %d with resumption handle (len=%d)", attempt+1, len(handle))
		client, err := s.connectGemini(callbacks, handle)
		if err != nil {
			log.Printf("[SESSION] Reconnect attempt %d failed: %v", attempt+1, obs.RedactSecrets(err.Error()))
			continue
		}
		s.geminiMu.Lock()
		// Generation already changed while we were waiting -> discard the stale connection.
		stale := gen != s.reconnectGen
		s.geminiMu.Unlock()
		if stale || s.isSessionClosed() {
			client.CloseSilently()
			return
		}
		s.geminiMu.Lock()
		if gen != s.reconnectGen {
			s.geminiMu.Unlock()
			client.CloseSilently()
			return
		}
		s.geminiClient = client
		s.geminiMu.Unlock()
		// The replacement socket never received the old activityStart, so drop
		// the local flag; the next press must open a fresh activity.
		s.resetUserActivity()
		log.Printf("[SESSION] Gemini reconnected (attempt %d), context resumed", attempt+1)
		return
	}
	log.Println("[SESSION] Gemini reconnect exhausted, ending call")
	s.sendClientError("reconnect_exhausted", "Could not reconnect to Kai. Please restart the call.", nil)
	s.Close()
}

// armLifetimeLimit enforces MaxSessionMins with a timer rather than a check
// inside the read loop. The loop only runs when the client sends a frame, so a
// silent peer would otherwise hold a provider session open forever.
func (s *Session) armLifetimeLimit(max time.Duration) {
	if max <= 0 {
		return
	}
	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	if s.isClosed || s.lifetimeTimer != nil {
		return
	}
	s.lifetimeTimer = time.AfterFunc(max, func() {
		if s.isSessionClosed() {
			return
		}
		log.Printf("[SESSION] Max session lifetime reached, closing")
		s.sendClientError("session_max_lifetime", "Session time limit reached. Please start a new call.", nil)
		s.Close()
	})
}

// Start runs the call until the browser goes away. It reports the initial
// provider-dial outcome: a non-nil error means the call never connected (the
// WS gate refunds the up-front charge on exactly this signal). Reconnect
// failures later in the call never surface here — the call connected, so the
// per-minute charges stand.
func (s *Session) Start() error {
	s.metrics.SessionOpened()
	// A panic here would otherwise take down the whole process (ERR-7).
	defer func() {
		if r := recover(); r != nil {
			s.logPanic("session.start", r)
		}
		s.Close()
	}()

	if s.cfg != nil {
		s.armLifetimeLimit(time.Duration(s.cfg.MaxSessionMins) * time.Minute)
	}

	if s.apiKey == "" {
		// BYOK: a call without a stored key never dials. The gate normally
		// refuses this earlier with a key_required frame; this is the second
		// line of defence for direct/harness callers.
		s.sendClientError("key_required",
			"Add your Gemini API key in Settings to start a call.", nil)
		log.Println("[SESSION] Error: no API key for this call")
		return errors.New("session: gemini api key missing")
	}

	connectedAt := time.Now()

	// Initialize Gemini Live client with callbacks
	// NOTE: var + assignment (not :=) so the OnClose/OnGoAway closures
	// can reference `callbacks` for reconnect.
	var callbacks gemini.ClientCallbacks
	callbacks = gemini.ClientCallbacks{
		OnSetupComplete: func() {
			s.geminiMu.Lock()
			isResume := s.firstSetupDone
			s.firstSetupDone = true
			s.geminiMu.Unlock()
			if isResume {
				log.Println("[SESSION] Gemini re-setup complete (context resumed, greeting skipped)")
				s.sendStatus("listening", "Kai reconnected — let's continue...")
				return
			}
			connectedAt = time.Now()
			// Topic is free-form user text; log whether one was set, not its content.
			log.Printf("[SESSION] Gemini ready. Target: %s (%s), topic_set=%v (chars=%d). Kicking off conversation...", s.targetLang, s.userLevel, s.topic != "", len(s.topic))
			s.sendStatus("listening", "Ready! Kai is listening...")
			// Phase 4: tell the user why style suggestions are off for this key.
			if s.tierDowngradeReason != "" {
				s.sendStatus("listening", "Style suggestions are off for this key tier ("+s.tierDowngradeReason+"), using correction-only mode.")
			}

			// Prompt Kai to initiate the greeting in the target language (new sessions only,
			// not resumed ones — so context does not restart from scratch).
			// Topic-aware: a preset welcome-view choice steers the opener;
			// surprise mode hands the topic choice fully to Gemini.
			var greetPrompt string
			if s.topic != "" {
				greetPrompt = "Greet me warmly in " + s.targetLang + " in one or two concise sentences to start our conversation practice about " + gemini.PromptLiteral(s.topic) + ". Introduce the topic naturally and invite me to speak about it. Also invoke report_learning_feedback (status='not_applicable', original='kickoff') to provide suggestions for how I can answer your greeting question."
			} else {
				greetPrompt = "Greet me warmly in " + s.targetLang + " in one or two concise sentences to start our conversation practice. Choose yourself one engaging topic suited to a " + s.userLevel + " learner, introduce it enthusiastically, and invite me to speak about it. Do not ask me to pick a topic. Also invoke report_learning_feedback (status='not_applicable', original='kickoff') to provide suggestions for how I can answer your greeting question."
			}
			if client := s.getGeminiClient(); client != nil {
				if err := client.SendRealtimeText(greetPrompt); err != nil {
					log.Printf("[SESSION] Error sending kickoff greeting: %v", obs.RedactSecrets(err.Error()))
				}
			}
		},
		OnAudioChunk: func(data string) {
			if s.shouldDiscardResponse() {
				s.logSuppressedReply("audio")
				return
			}
			s.markFirstAudio()
			s.noteTurnAudio()
			s.metrics.TurnCompleted()
			s.outChunkCount++
			if s.outChunkCount%20 == 1 {
				log.Printf("[SESSION] Outgoing audio chunk #%d to client (%d bytes base64)", s.outChunkCount, len(data))
			}
			s.sendClientMessage(gemini.ServerMessage{
				Type: "audio",
				Data: data,
			})
		},
		OnTranscription: func(speaker, text string) {
			if s.shouldDiscardResponse() {
				s.logSuppressedReply("transcript/" + speaker)
				return
			}
			s.handleTranscription(speaker, text)
		},
		OnInterrupted: func() {
			// Never suppressed: this is the client's signal to stop local
			// playback. Dropping it during an aborted turn would leave Kai's
			// audio playing with no owner.
			log.Println("[SESSION] Received interruption from Gemini")
			s.noteGeminiInterrupted()
			s.sendClientMessage(gemini.ServerMessage{
				Type: "interrupted",
			})
		},
		OnTurnComplete: func() {
			s.handleTurnComplete()
		},
		OnToolCallReceived: func() {
			s.noteTurnToolCall()
		},
		OnToolResponseSent: func(scheduling string) {
			s.noteTurnToolResponse(scheduling)
		},
		OnUsage: func(t gemini.UsageTokens) {
			s.noteTurnUsage(t)
		},
		OnLearningFeedback: func(data gemini.LearningFeedbackData) {
			s.dispatchLearningFeedback(data)
		},
		OnError: func(err error) {
			s.handleTransportError(err)
		},
		OnApiError: func(err error) {
			s.handleApiError(err)
		},
		OnClose: func() {
			// The socket died, so no activity is open on the wire any more.
			// Clearing both flags lets the resumed session accept the next turn.
			s.resetUserActivity()
			s.setDiscardResponse(false)
			if s.isSessionClosed() {
				return
			}
			// A refused key is terminal: re-dialing with it can only fail
			// again. The error card is already on screen from
			// handleTransportError, so end the call instead of looping.
			if s.credentialsRejectedNow() {
				log.Println("[SESSION] Key refused by provider — not reconnecting")
				s.Close()
				return
			}
			// Gemini connection dropped (periodic reset ~10 min / network),
			// but the browser is still connected -> resume, don't close the session.
			s.geminiMu.Lock()
			s.reconnectGen++
			gen := s.reconnectGen
			s.geminiMu.Unlock()
			log.Printf("[SESSION] Gemini connection closed, starting transparent resume (gen=%d)", gen)
			s.safeGo("session.reconnect", func() { s.reconnectLoop(callbacks, gen) }, nil)
		},
		OnResumptionUpdate: func(newHandle string) {
			s.setResumeHandle(newHandle)
		},
		OnGoAway: func(timeLeft string) {
			log.Printf("[SESSION] GoAway warning (timeLeft=%s) — server will reset, preparing resume", timeLeft)
			s.sendStatus("reconnecting", "Kai is preparing a fresh connection (Google is about to reset the session)...")
			// Reconnect proactively before the server disconnects to minimize the audio gap.
			// Bump the generation so OnClose from the old connection does not double-reconnect.
			if s.isSessionClosed() || s.getResumeHandle() == "" {
				return
			}
			s.geminiMu.Lock()
			s.reconnectGen++
			gen := s.reconnectGen
			old := s.geminiClient
			s.geminiMu.Unlock()
			s.safeGo("session.goaway_resume", func() {
				time.Sleep(500 * time.Millisecond)
				if s.isSessionClosed() {
					return
				}
				s.geminiMu.Lock()
				if gen != s.reconnectGen {
					s.geminiMu.Unlock()
					return
				}
				s.geminiMu.Unlock()
				handle := s.getResumeHandle()
				if handle == "" {
					return
				}
				log.Println("[SESSION] Proactive GoAway resume: dialing new connection")
				client, err := s.connectGemini(callbacks, handle)
				if err != nil {
					log.Printf("[SESSION] Proactive GoAway resume failed: %v (falling back to reconnectLoop)", obs.RedactSecrets(err.Error()))
					s.safeGo("session.reconnect", func() { s.reconnectLoop(callbacks, gen) }, nil)
					return
				}
				s.geminiMu.Lock()
				stale := gen != s.reconnectGen
				s.geminiMu.Unlock()
				if stale || s.isSessionClosed() {
					client.CloseSilently()
					return
				}
				s.geminiMu.Lock()
				if gen != s.reconnectGen {
					s.geminiMu.Unlock()
					client.CloseSilently()
					return
				}
				if old != nil {
					old.CloseSilently()
				}
				s.geminiClient = client
				s.geminiMu.Unlock()
				// Same as reconnectLoop: the new socket has no open activity.
				s.resetUserActivity()
				log.Println("[SESSION] Proactive GoAway resume connected, context preserved")
			}, nil)
		},
	}

	s.sendStatus("connecting", "Connecting to Gemini Live...")

	client, err := s.connectGemini(callbacks, "")
	if err != nil {
		log.Printf("[SESSION] Failed to connect to Gemini: %v", obs.RedactSecrets(err.Error()))
		s.sendDialError(err)
		return err
	}
	s.geminiMu.Lock()
	s.geminiClient = client
	s.geminiMu.Unlock()

	// The session owns keepalive from here: pings ride the same serialised
	// writer as every frame, so no admission or gate goroutine may write to
	// this socket. The loop stops when Start returns.
	pingDone := make(chan struct{})
	defer close(pingDone)
	go s.pingLoop(pingDone, sessionPingInterval)

	// Read loop from client
	for {
		msgType, message, err := s.clientConn.ReadMessage()
		if err != nil {
			if !s.isSessionClosed() {
				log.Printf("[SESSION] Client disconnected or read error: %v", obs.RedactSecrets(err.Error()))
			}
			break
		}

		// Handle binary audio directly (raw Int16 PCM from AudioWorklet)
		// NOTE: no time-based drop guard here — PTT presses are explicit user
		// intent and must always be forwarded, even during the opening greeting.
		// Open-mic noise is handled client-side via noise gate + PTT gating.
		if msgType == websocket.BinaryMessage {
			if len(message) > s.cfg.MaxAudioBytes {
				log.Printf("[SESSION] Dropped oversize audio chunk (%d bytes)", len(message))
				continue
			}
			s.inChunkCount++
			if s.inChunkCount%20 == 1 || s.inChunkCount <= 3 {
				log.Printf("[SESSION] Incoming mic chunk #%d (%d bytes, %.1fs since setup) forwarded to Gemini", s.inChunkCount, len(message), time.Since(connectedAt).Seconds())
			}
			if gc := s.getGeminiClient(); gc != nil {
				if err := gc.SendAudioChunkBytes(message); err != nil {
					log.Printf("[SESSION] Error forwarding audio bytes: %v", obs.RedactSecrets(err.Error()))
				}
			}
			continue
		}

		// Handle JSON text messages
		if msgType == websocket.TextMessage {
			var clientMsg gemini.ClientMessage
			if err := json.Unmarshal(message, &clientMsg); err == nil {
				s.handleClientMessage(clientMsg, connectedAt)
			} else {
				log.Printf("[SESSION] Failed to unmarshal client JSON: %v", err)
			}
		}
	}
	// The browser went away after a successful dial: the call connected, so
	// there is nothing to refund regardless of how it ended.
	return nil
}

// handleClientMessage maps one browser -> backend control message onto the
// Gemini realtimeInput frames. Split out of the read loop so the manual-VAD
// mapping is unit-testable without a live Gemini socket.
func (s *Session) handleClientMessage(clientMsg gemini.ClientMessage, connectedAt time.Time) {
	switch clientMsg.Type {
	case "text_chunk":
		// Typed input is a fresh turn: never let a stale abort
		// suppression swallow its answer.
		s.setDiscardResponse(false)
		// A typed turn has no activityStart/activityEnd to carry its id, so
		// adopt and close it here; otherwise grammar feedback for this turn is
		// stamped with the previous (voice) turn and lands on the wrong bubble.
		if clientMsg.TurnID > 0 {
			s.noteTypedTurn(s.adoptTurnID(clientMsg.TurnID))
		}
		if text, ok := clientMsg.Data["text"].(string); ok && text != "" {
			if len(text) > s.cfg.MaxTextLen {
				log.Printf("[SESSION] Dropped oversize text input (%d chars)", len(text))
				break
			}
			log.Printf("[SESSION] Client sent text input (%d chars)", len(text))
			if gc := s.getGeminiClient(); gc != nil {
				_ = gc.SendRealtimeText(text)
			}
		}
	case "turn_complete":
		// Manual-VAD turn end: activityEnd, never audioStreamEnd.
		s.debugf("client turn_complete received (chunks=%d)", s.inChunkCount)
		if s.endUserActivity() {
			log.Printf("[SESSION] User speech end after %d audio chunks (%.1fs since setup) -> activityEnd", s.inChunkCount, time.Since(connectedAt).Seconds())
		} else {
			log.Printf("[SESSION] turn_complete ignored: no open user activity after %d audio chunks", s.inChunkCount)
		}
	case "turn_start":
		// Manual-VAD turn start. Auto-VAD is disabled in setup, so
		// the client owns the boundary: press -> activityStart.
		// A real turn also lifts any leftover abort suppression.
		s.debugf("client turn_start received (chunks=%d)", s.inChunkCount)
		s.setDiscardResponse(false)
		if s.beginUserActivity(clientMsg.TurnID) {
			log.Println("[SESSION] User speech start -> activityStart")
		} else {
			log.Println("[SESSION] turn_start ignored: user activity already open")
		}
	case "turn_cancel":
		// The client opened a turn but captured no sustained speech.
		// Close the activity (Gemini waits for activityEnd) and drop
		// whatever it answers, so an empty turn never reaches the UI.
		s.debugf("client turn_cancel received (chunks=%d)", s.inChunkCount)
		if s.abortUserActivity() {
			log.Printf("[SESSION] User turn cancelled after %d audio chunks -> activityEnd (response discarded)", s.inChunkCount)
		} else {
			log.Println("[SESSION] turn_cancel ignored: no open user activity")
		}
	case "interrupt":
		src := bargeInSource(clientMsg.Data)
		s.noteClientInterrupt()
		log.Printf("[SESSION] User barge-in%s after %d chunks — streaming mic while AI speaks, Gemini will emit interrupted", src, s.inChunkCount)
	}
}

// bargeInSource renders the optional client-provided barge-in source as a
// log-safe suffix. The value is attacker-controlled JSON, so it is bounded and
// stripped of control characters before it can reach a plain-text log line.
func bargeInSource(data map[string]any) string {
	if data == nil {
		return ""
	}
	raw, ok := data["source"].(string)
	if !ok {
		return ""
	}
	cleaned := obs.SanitizeField(raw, 32)
	if cleaned == "" {
		return ""
	}
	return " source=" + cleaned
}

// dispatchLearningFeedback hands one correction payload to a goroutine and
// returns immediately. Correction delivery must never sit on the Gemini read
// loop: a slow or stalled browser socket would otherwise delay the next audio
// frame and the learner would hear Kai pause. The goroutine carries its own
// panic boundary (ERR-7) and the UI attaches the payload to the turn it names
// whenever it lands.
func (s *Session) dispatchLearningFeedback(data gemini.LearningFeedbackData) {
	if s.shouldDiscardResponse() {
		s.logSuppressedReply("learning_feedback")
		return
	}
	turnID := s.lastCompletedTurnID()
	s.safeGo("session.learning_feedback", func() {
		s.handleLearningFeedbackForTurn(turnID, data)
	}, nil)
}

// handleLearningFeedback forwards one correction stamped with the turn that
// most recently closed (the utterance the model analysed).
func (s *Session) handleLearningFeedback(data gemini.LearningFeedbackData) {
	s.handleLearningFeedbackForTurn(s.lastCompletedTurnID(), data)
}

// handleTranscription forwards one transcript piece, stamped with the turn it
// belongs to so the browser can append late words to the right bubble (TRC-3).
// Text itself is never logged: only the timing delta and the length.
func (s *Session) handleTranscription(speaker, text string) {
	s.logInputTranscriptionDelta(speaker, text)
	if speaker == "user" {
		s.userTranscriptMu.Lock()
		if s.turnUserTranscript != "" {
			s.turnUserTranscript += " " + text
		} else {
			s.turnUserTranscript = text
		}
		s.userTranscriptMu.Unlock()
	}
	s.sendClientMessage(gemini.ServerMessage{
		Type:    "transcript",
		Message: text,
		Speaker: speaker,
		TurnID:  s.currentTurnID(),
	})
}

// handleLearningFeedbackForTurn forwards one correction payload stamped with
// the user turn it describes. The browser attaches it to that turn even when
// the frame arrives after Kai has already spoken (TRC-3).
//
// On the v2 profile this is event 1 of 2. The enhancement is kicked off here,
// after the correction has already been written to the browser, so the learner
// sees the correction at correction-only latency and the alternatives arrive
// later on their own frame.
func (s *Session) handleLearningFeedbackForTurn(turnID int, data gemini.LearningFeedbackData) {
	log.Printf("[SESSION] Forwarding learning feedback to client: turn=%d status=%q errors=%d suggestions=%v original_chars=%d corrected_chars=%d",
		turnID, data.Status, len(data.Errors), data.Suggestions != nil, len(data.Original), len(data.CorrectedFull))
	// Decide the enhancement BEFORE writing the correction frame, so the frame
	// can tell the browser whether a second event is coming. The pass itself
	// still starts only after the correction is on the wire.
	willEnhance := s.shouldDispatchEnhancement(data)
	s.sendClientMessage(gemini.ServerMessage{
		Type:               "learning_feedback",
		TurnID:             turnID,
		Status:             data.Status,
		Original:           data.Original,
		CorrectedFull:      data.CorrectedFull,
		Errors:             data.Errors,
		Suggestions:        data.Suggestions,
		EnhancementPending: willEnhance,
		Correction: &gemini.CorrectionDetail{
			Original:    data.LegacyOriginal,
			Replacement: data.LegacyReplacement,
		},
		Feedback: data.LegacyFeedback,
	})

	// Event 2. Started only after event 1 is on the wire: the ordering is the
	// whole point, and a shared goroutine could invert it.
	if willEnhance {
		s.runEnhancement(turnID, data)
	}
}

// shouldDispatchEnhancement applies the profile, per-user toggle, trigger
// policy, and token-budget admission.
//
// Degradation order (Phase 2): when the budget is tight the enhancement is
// dropped first (the correction is already delivered); the correction itself
// is never gated here, so conversation replies keep priority. The per-user
// "Style suggestions" toggle (Phase 4, default OFF) gates the pass before the
// budget does: an OFF toggle skips without touching the bucket.
func (s *Session) shouldDispatchEnhancement(data gemini.LearningFeedbackData) bool {
	if s.feedbackProfile != gemini.FeedbackProfileV2 {
		return false
	}
	if s.cfg == nil {
		return false
	}
	if !s.styleSuggestions {
		return false
	}
	trigger := gemini.ParseEnhancementTrigger(s.cfg.EnhancementTrigger)
	if !gemini.ShouldEnhance(trigger, data.Status) {
		return false
	}
	if strings.TrimSpace(data.Original) == "" {
		return false
	}
	// Token-budget admission, per API-key hash. A deny degrades silently to
	// correction-only: the learner already has the higher-value message.
	if s.keyHash != "" && !s.limiterFor().AdmitEnhancement(s.keyHash) {
		if s.log != nil {
			s.log.Debug("feedback.enhancement_skipped_budget", "reason", "budget")
		}
		return false
	}
	return true
}

// runEnhancement performs layer 2 for one turn, off the audio path.
//
// It is only called when shouldDispatchEnhancement already said yes. The
// goroutine carries its own panic boundary like every other async dispatch in
// this file.
//
// Budget accounting: the admission slot was taken in
// shouldDispatchEnhancement. It is released here, and the pass's token cost
// is recorded against the same per-key budget so the next turn's admission
// sees it. A 429 from the pass penalizes the bucket (degrade immediately,
// never retry) instead of re-issuing.
func (s *Session) runEnhancement(turnID int, data gemini.LearningFeedbackData) {
	client := s.getGeminiClient()
	if client == nil {
		s.limiterFor().ReleaseEnhancement()
		return
	}
	formality := gemini.DefaultFormality(s.topic)
	trigger := gemini.ParseEnhancementTrigger(s.cfg.EnhancementTrigger)
	req := gemini.EnhancementRequest{
		Text:             enhancementText(trigger, data.Status, data.Original, data.CorrectedFull),
		Scenario:         s.topic,
		Formality:        formality,
		Level:            s.userLevel,
		CorrectionStatus: data.Status,
	}
	// Observability for free-text topics: count fallback usage so real
	// production fraction can be measured. Production today sends
	// Scenario=s.topic (free-text welcome-view topic, empty in surprise
	// mode) and derives Formality from that scenario. Proposed (not
	// implemented): pass explicit scenario, partner role and formality from
	// the app's scenario/persona selection.
	if gemini.IsFallbackScenario(s.topic, formality) {
		if s.metrics != nil {
			s.metrics.RegisterFallbackUsed()
		}
		if s.log != nil {
			s.log.Debug("feedback.registerFallbackUsed", "turn_id", turnID, "topic_len", len(s.topic))
		}
	}
	hash := s.keyHash
	limiter := s.limiterFor()
	// Phase 5 pool, lazy per user session and flag-gated. Unchanged default:
	// nil pool means every pass dials fresh.
	if s.cfg != nil && s.cfg.EnhancementPool && s.enhancementPool == nil {
		c := client
		s.enhancementPool = newEnhancementConnPool(c, func(ctx context.Context) (*websocket.Conn, error) {
			return c.DialEnhancementConn(ctx)
		})
	}
	pool := s.enhancementPool
	s.safeGo("session.enhancement", func() {
		defer limiter.ReleaseEnhancement()
		// Bounded: this pass is optional, so a slow provider must not leave a
		// socket or goroutine hanging behind the conversation.
		ctx, cancel := context.WithTimeout(context.Background(), enhancementTimeout)
		defer cancel()
		var res gemini.EnhancementResult
		if pool != nil {
			res = client.AnalyzeEnhancementPooled(ctx, req, pool.acquire, pool.release)
		} else {
			res = client.AnalyzeEnhancement(ctx, req)
		}
		if res.Err != nil && hash != "" && gemini.IsRateLimitError(res.Err) {
			limiter.Penalize(hash)
		}
		if res.Err == nil && hash != "" {
			limiter.Record(hash, gemini.EstimateEnhancementTokens, true)
		}
		// Validator telemetry is recorded whether or not the pass succeeded:
		// a repair rate that climbs is the early signal that the prompt and
		// the validator have drifted apart.
		if s.metrics != nil {
			if res.Retried {
				s.metrics.EnhancementRetried()
			}
			if res.ValidatorFailure {
				s.metrics.EnhancementValidatorFailure(string(res.ValidatorRule))
			}
		}
		if res.Err != nil {
			// Degrade silently: the correction is already on screen and must
			// not be disturbed by a failed style pass.
			if s.log != nil {
				s.log.Debug("feedback.enhancement_failed", "turn_id", turnID, "err", res.Err.Error())
			}
			return
		}
		if res.ValidatorFailure {
			// The repair did not fix the payload. Send nothing rather than a
			// half-valid card: the correction is already readable.
			if s.log != nil {
				s.log.Debug("feedback.enhancement_dropped",
					"turn_id", turnID, "rule", string(res.ValidatorRule))
			}
			return
		}
		s.sendClientMessage(gemini.ServerMessage{
			Type:        "learning_feedback_enhancement",
			TurnID:      turnID,
			Enhancement: res.Enhancement,
		})
	}, nil)
}

// clientWriteTimeout bounds one browser frame write. Without it a stalled peer
// can hold clientMu indefinitely and stall the provider read loop.
const clientWriteTimeout = 5 * time.Second

// enhancementTimeout bounds the optional layer-2 pass. Measured median is
// ~1.3s; the budget allows for a slow turn without letting a stuck socket
// outlive the conversation.
const enhancementTimeout = 12 * time.Second

func (s *Session) sendClientMessage(msg gemini.ServerMessage) {
	write := s.clientWrite
	if write == nil {
		write = s.writeClientFrame
	}
	if err := write(msg); err != nil {
		log.Printf("[SESSION] Failed to send message to client: %v", err)
	}
}

// SendControlFrame writes one server-to-browser frame through the same
// serialised path as every session write. This is the ONLY write path gate
// goroutines (heartbeat, call-time-limit warning) may use: gorilla permits a
// single concurrent writer per socket, so no gate code may touch the raw
// connection while a session owns it.
func (s *Session) SendControlFrame(msg gemini.ServerMessage) {
	s.sendClientMessage(msg)
}

// sessionPingInterval keeps NAT/proxy state alive and detects a dead peer.
// It stays well below the idle timeout so a healthy client always answers
// before the read deadline fires.
const sessionPingInterval = 30 * time.Second

// sessionPingTimeout bounds one ping write, so a stuck peer cannot pin the
// ping loop (and therefore the serialised writer) forever.
const sessionPingTimeout = 5 * time.Second

// pingLoop sends a ping per interval until done closes. Every write goes
// through clientMu, so pings serialise with media frames, gate frames, and
// the close: gorilla sees a single concurrent writer.
func (s *Session) pingLoop(done <-chan struct{}, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			s.sendPing()
		}
	}
}

// sendPing writes one ping control frame under the serialised writer. A
// failed ping is ignored: the read deadline fires next and the read loop
// ends the call, which is the single close path.
func (s *Session) sendPing() {
	s.clientMu.Lock()
	defer s.clientMu.Unlock()
	if s.isSessionClosed() || s.clientConn == nil {
		return
	}
	_ = s.clientConn.WriteControl(websocket.PingMessage, nil, time.Now().Add(sessionPingTimeout))
}

// writeClientFrame is the real browser write. It is serialised so two frames
// cannot interleave on one socket.
func (s *Session) writeClientFrame(msg gemini.ServerMessage) error {
	s.clientMu.Lock()
	defer s.clientMu.Unlock()
	if s.isSessionClosed() || s.clientConn == nil {
		return nil
	}
	// A stalled peer must not hold clientMu (and therefore the provider read
	// loop that writes audio) forever.
	_ = s.clientConn.SetWriteDeadline(time.Now().Add(clientWriteTimeout))
	defer s.clientConn.SetWriteDeadline(time.Time{})
	return s.clientConn.WriteJSON(msg)
}

// noteClientInterrupt records that the client's own speech gate fired while
// Kai spoke. The next provider `interrupted` for this AI turn is therefore a
// real barge-in, not echo the gate rejected.
func (s *Session) noteClientInterrupt() {
	s.interruptMu.Lock()
	defer s.interruptMu.Unlock()
	s.clientBargeIn = true
}

// clearBargeInFlag closes the barge-in window at each AI-turn close, so the
// next turn's `interrupted` starts unflagged.
func (s *Session) clearBargeInFlag() {
	s.interruptMu.Lock()
	defer s.interruptMu.Unlock()
	s.clientBargeIn = false
}

// interruptTotal reports how many provider `interrupted` frames this session
// has seen. Guarded for concurrent read loops.
func (s *Session) interruptTotal() int {
	s.interruptMu.Lock()
	defer s.interruptMu.Unlock()
	return s.interruptCount
}

// interruptSuspectTotal reports how many of them had no matching client gate.
func (s *Session) interruptSuspectTotal() int {
	s.interruptMu.Lock()
	defer s.interruptMu.Unlock()
	return s.interruptSuspectCount
}

// noteGeminiInterrupted records one provider `interrupted` frame and reports
// whether it is a suspected false barge-in: echo or noise that passed the
// provider's VAD while the client's own gate stayed quiet. Per-session
// counters always advance; the Warn line fires only for suspects. Counts and
// ids only — never audio, never text.
func (s *Session) noteGeminiInterrupted() bool {
	s.interruptMu.Lock()
	s.interruptCount++
	total := s.interruptCount
	suspect := !s.clientBargeIn
	if suspect {
		s.interruptSuspectCount++
	}
	suspectTotal := s.interruptSuspectCount
	turn := s.currentTurnID()
	s.interruptMu.Unlock()

	if suspect {
		s.metrics.InterruptSuspect()
		s.log.Warn("turn.interrupted_suspect",
			"turn_id", turn,
			"interrupted_total", total,
			"suspect_total", suspectTotal,
		)
	}
	s.noteTurnInterrupted(suspect)
	return suspect
}

// handleTurnComplete forwards Gemini's turn completion to the browser, echoing
// the turn id so the client can pair its turn with the server's answer (TRC-3).
// Split out of the callback so the echo is testable without a live socket.
func (s *Session) handleTurnComplete() {
	// Each AI turn closes the barge-in window: an `interrupted` that arrives
	// later belongs to the next turn and starts unflagged.
	s.clearBargeInFlag()
	// turnComplete closes the aborted turn: stop suppressing from here.
	if s.shouldDiscardResponse() {
		s.logSuppressedReply("turn_complete")
		s.setDiscardResponse(false)
		s.clearTurnTimeline()
		log.Println("[SESSION] Discarded response for aborted turn (turn complete)")
		return
	}
	log.Println("[SESSION] Gemini turn completed")
	// Settle (not finish) the per-turn timeline: a turn that already spoke
	// emits now; a mute turn parks until audio lands or the next turn
	// begins, because audio may arrive after turnComplete.
	s.settleTurnTimeline()
	s.maybeRetrySpokeNoTool()
	s.sendClientMessage(gemini.ServerMessage{
		Type:   "turn_complete",
		TurnID: s.currentTurnID(),
	})
}

// maybeRetrySpokeNoTool executes a single retry for a turn that ended with no
// report_learning_feedback verdict, gated behind the v2 feedback profile. Both
// the G11 class (silent turn, no tool call) and the spoke-no-tool class are
// covered; a turn with an empty user transcript is never retried. Tokens from
// the retry are counted in the per-key bucket.
func (s *Session) maybeRetrySpokeNoTool() {
	if s.feedbackProfile != gemini.FeedbackProfileV2 {
		return
	}
	s.userTranscriptMu.Lock()
	if s.turnRetried {
		s.userTranscriptMu.Unlock()
		return
	}
	transcript := strings.TrimSpace(s.turnUserTranscript)
	s.userTranscriptMu.Unlock()

	s.tlMu.Lock()
	tl := s.timeline
	if tl == nil || tl.hadToolCall {
		s.tlMu.Unlock()
		return
	}
	initialClass := "silent_no_tool"
	if tl.hadAudio {
		initialClass = "spoke_no_tool"
	}
	s.tlMu.Unlock()

	if transcript == "" {
		return
	}

	turnID := s.currentTurnID()
	s.userTranscriptMu.Lock()
	// Marked before dispatch so a second turnComplete cannot start a duplicate
	// retry while the first one is still dialing.
	s.turnRetried = true
	s.userTranscriptMu.Unlock()

	// The retry dials a second Live connection with a 15s budget. Running it
	// here would stall the provider read loop (next turn's audio, barge-in
	// frames), so it is dispatched like every other async correction path.
	s.safeGo("session.feedback_retry", func() {
		s.runSpokeNoToolRetry(turnID, transcript, initialClass)
	}, nil)
}

// runSpokeNoToolRetry is the blocking half of maybeRetrySpokeNoTool. It always
// runs off the provider read loop.
func (s *Session) runSpokeNoToolRetry(turnID int, transcript, initialClass string) {
	initialResult := gemini.TurnResult{
		ToolCalled:  false,
		StopReason:  initialClass,
		TotalTokens: 0,
	}

	firstCall := true
	runner := func() gemini.TurnResult {
		if firstCall {
			firstCall = false
			return initialResult
		}
		if s.feedbackRetryRunner != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			return s.feedbackRetryRunner(ctx, turnID, transcript)
		}
		return s.runLiveFeedbackRetry(turnID, transcript)
	}

	res := gemini.ExecuteTurnWithV2Retry(s.feedbackProfile, runner, func(tokens int) {
		if tokens > 0 && s.keyHash != "" {
			s.limiterFor().Record(s.keyHash, tokens, false)
		}
	})

	// Per-class recovery measurement: this is what decides whether the retry
	// classes beyond spoke_no_tool earn their extra provider call.
	if s.metrics != nil {
		s.metrics.FeedbackRetryAttempt(initialClass, res.ToolCalled)
	}
	if s.log != nil {
		s.log.Info("feedback.retry",
			"turn_id", turnID,
			"first_stop_reason", initialClass,
			"final_stop_reason", res.StopReason,
			"recovered", res.ToolCalled,
			"retry_count", res.RetryCount,
		)
	}

	if res.ToolCalled && res.Args != nil {
		data := gemini.ParseLearningFeedbackArgs(res.Args)
		s.dispatchLearningFeedback(data)
	}
}

func (s *Session) runLiveFeedbackRetry(turnID int, transcript string) gemini.TurnResult {
	client := s.getGeminiClient()
	if client == nil {
		return gemini.TurnResult{StopReason: "error"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return client.AnalyzeCorrection(ctx, transcript, s.targetLang, s.userLevel, s.topic, s.personaName)
}

// sendStatus emits a lifecycle frame carrying the session id. The first status
// frame is how the browser learns the id it should log (DEBUGGING-STANDARDS
// TRC-2). Audio frames deliberately do not carry it: they are high-frequency.
func (s *Session) sendStatus(status, message string) {
	s.sendClientMessage(gemini.ServerMessage{
		Type:      "status",
		Status:    status,
		Message:   message,
		SessionID: s.sessionID,
	})
}

// handleTransportError owns the outcome for a transport failure. The client
// delegates this decision (it only logs at debug), so this is the ONE place the
// error is recorded (ERR-4). A reconnectable drop is a warning; with no resume
// handle the call is unrecoverable and becomes the single error record.
func (s *Session) handleTransportError(err error) {
	if err == nil {
		return
	}
	// An auth failure is terminal: reconnecting with the same rejected key can
	// only fail again, and a retry loop looks like an outage instead of
	// "your key was refused". The Live API may deliver this as a close frame
	// (1007 with "API key not valid") rather than a handshake 401, so the
	// class — not the error shape — is what decides.
	switch gemini.ClassifyProviderError(err) {
	case gemini.ProviderErrorInvalidKey, gemini.ProviderErrorQuotaBilling:
		s.markCredentialsRejected()
		s.sendDialError(err)
		return
	}
	// A transport read error / disconnect is followed by OnClose, which triggers
	// a transparent reconnect — do not send a fatal error to the FE here.
	if s.getResumeHandle() == "" {
		s.sendClientError("upstream_unavailable",
			"Kai could not reach the tutor service. Please restart the call.", err)
		return
	}
	s.log.Warn("gemini.transport_error", "err", obs.RedactSecrets(err.Error()), "disposition", "reconnecting")
}

// handleApiError owns the outcome for a provider error frame. The client has
// already recorded the frame at debug, so this is the single error record.
// A 429 is a slow-down, not a failure: the learner is told to wait a moment
// and the call stays up. Everything else is fatal as before.
//
// Phase 2: a rate-limit also penalizes the per-key bucket so the next
// enhancement admission degrades immediately (never retries).
// Phase 3: invalid_key / quota_or_billing / model_not_available get distinct
// codes inside the existing upstream-error notice shape. The neutral
// `unavailable` state is untouched: it stays pipeline-empty only.
func (s *Session) handleApiError(err error) {
	if err == nil {
		return
	}
	s.metrics.GeminiError("api")
	class := gemini.ClassifyProviderError(err)
	if class == gemini.ProviderErrorRateLimited {
		// Calibration signal: a 429 while the bucket still had room means
		// the ceiling/safety estimates are wrong. Check BEFORE penalizing,
		// since Penalize fills the bucket by design.
		if s.keyHash != "" && s.limiterFor().WouldAdmitEnhancement(s.keyHash) {
			s.metrics.RateLimitedDespiteAdmission()
			if s.log != nil {
				s.log.Debug("feedback.rate_limited_despite_admission")
			}
		}
		if s.keyHash != "" {
			s.limiterFor().Penalize(s.keyHash)
		}
		if s.log != nil {
			s.log.Debug("feedback.degraded", "reason", "rate_limited")
		}
		s.sendClientError("upstream_rate_limited",
			"Kai is busy right now. Please wait a moment and keep talking.", err)
		return
	}
	switch class {
	case gemini.ProviderErrorInvalidKey:
		s.sendClientError("upstream_invalid_key",
			"The tutor service key is invalid. Please check the key in settings and try again.", err)
		return
	case gemini.ProviderErrorQuotaBilling:
		s.sendClientError("upstream_quota_or_billing",
			"The tutor service quota is exhausted or billing is disabled. Please check billing and try again.", err)
		return
	case gemini.ProviderErrorModelNotAvailable:
		s.sendClientError("upstream_model_not_available",
			"This tutor model is not available for the current key. Please check the model or key tier.", err)
		return
	}
	s.sendClientError("upstream_error",
		"The tutor service rejected the request. Please restart the call.", err)
}

// markCredentialsRejected records a provider refusal of this call's key.
func (s *Session) markCredentialsRejected() { s.credentialsRejected.Store(true) }

// credentialsRejectedNow reports whether the key was refused.
func (s *Session) credentialsRejectedNow() bool { return s.credentialsRejected.Load() }

// sendDialError maps an initial connect failure to the most specific card the
// learner can act on. Before BYOK every dial failure read as
// "upstream_unavailable", so a wrong key looked like an outage and the
// existing settings copy could never appear. A 401/403 handshake means the key
// itself was refused; a 404 means the key has no access to this model.
func (s *Session) sendDialError(err error) {
	switch gemini.ClassifyProviderError(err) {
	case gemini.ProviderErrorInvalidKey:
		s.sendClientError("upstream_invalid_key",
			"The tutor service key is invalid. Please check the key in settings and try again.", err)
	case gemini.ProviderErrorModelNotAvailable:
		s.sendClientError("upstream_model_not_available",
			"This tutor model is not available for the current key. Please check the model or key tier.", err)
	case gemini.ProviderErrorQuotaBilling:
		s.sendClientError("upstream_quota_or_billing",
			"The tutor service quota is exhausted or billing is disabled. Please check billing and try again.", err)
	case gemini.ProviderErrorRateLimited:
		s.sendClientError("upstream_rate_limited",
			"Kai is busy right now. Please wait a moment and keep talking.", err)
	default:
		s.sendClientError("upstream_unavailable",
			"Failed to connect to the tutor service. Please retry.", err)
	}
}

// sendClientError reports a failure with a stable code and a user-safe message.
// The raw error is logged only after redaction: provider prose can carry
// project ids, request metadata and API keys (DEBUGGING-STANDARDS ERR-3/ERR-8).
func (s *Session) sendClientError(code, message string, err error) {
	if err != nil {
		// The single error record for this failure (ERR-4). It goes through the
		// injected sink so it carries session_id and is subject to redaction.
		s.log.Error("session.error", "code", code, "err", redactError(err))
	}
	s.sendClientMessage(gemini.ServerMessage{
		Type:      "error",
		Code:      code,
		Message:   message,
		SessionID: s.sessionID,
	})
}

// redactError renders an error for the log with credentials stripped. Errors
// are otherwise kept verbatim: they are the operator's evidence.
func redactError(err error) string {
	return obs.RedactSecrets(err.Error())
}

func (s *Session) Close() {
	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	if !s.isClosed {
		s.isClosed = true
		s.geminiMu.Lock()
		gc := s.geminiClient
		s.geminiClient = nil
		s.reconnectGen++
		s.geminiMu.Unlock()
		// A parked (mute) final turn must still be reported exactly once.
		s.emitPendingTimeline()
		if gc != nil {
			gc.CloseSilently()
		}
		if s.enhancementPool != nil {
			s.enhancementPool.close()
			s.enhancementPool = nil
		}
		if s.clientConn != nil {
			_ = s.clientConn.Close()
		}
		if s.lifetimeTimer != nil {
			s.lifetimeTimer.Stop()
			s.lifetimeTimer = nil
		}
		// Inside the isClosed guard, so a double Close cannot double-count.
		s.metrics.SessionClosed(time.Since(s.createdAt).Seconds())
		log.Println("[SESSION] Session closed cleanly")
	}
}

// markTurnEndLatency arms the latency measurement when the user finishes
// speaking. Called from endUserActivity and abortUserActivity.
func (s *Session) markTurnEndLatency() {
	s.latencyMu.Lock()
	s.latencySince = time.Now()
	s.latencyDone = false
	s.latencyMu.Unlock()
}

// markFirstAudio observes activityEnd -> first output audio exactly once per
// turn. Later chunks in the same turn are ignored.
func (s *Session) markFirstAudio() {
	s.latencyMu.Lock()
	if s.latencyDone || s.latencySince.IsZero() {
		s.latencyMu.Unlock()
		return
	}
	s.latencyDone = true
	elapsed := time.Since(s.latencySince).Seconds()
	s.latencyMu.Unlock()
	// Never hold the lock across the metric call: the registry locks too.
	s.metrics.TurnLatency(elapsed)
}

// SetMetrics injects the product metric set. Optional: a session without one
// simply records nothing (DEC-5).
func (s *Session) SetMetrics(m *obs.ZifloMetrics) {
	s.metrics = m
}

// ReconnectPolicy is the retry schedule as data, so it is reviewable and
// testable instead of scattered sleeps (ERR-10).
type ReconnectPolicy struct {
	Delays []time.Duration
}

// DefaultReconnectPolicy is the schedule used for transparent Gemini resume.
func DefaultReconnectPolicy() ReconnectPolicy {
	return ReconnectPolicy{Delays: []time.Duration{
		time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second,
	}}
}

// MaxAttempts is the number of retries the schedule allows.
func (p ReconnectPolicy) MaxAttempts() int { return len(p.Delays) }

// DelayFor returns the jittered wait before the given zero-based attempt.
// Out-of-range attempts clamp to the final delay rather than panicking.
func (p ReconnectPolicy) DelayFor(attempt int) time.Duration {
	if len(p.Delays) == 0 {
		return 0
	}
	if attempt < 0 {
		attempt = 0
	}
	if attempt >= len(p.Delays) {
		attempt = len(p.Delays) - 1
	}
	return jitter(p.Delays[attempt], attempt+1)
}

// enhancementText picks the sentence layer 2 analyzes.
//
// Under the corrected-or-correct policy a corrected turn is rewritten from the
// corrected sentence, not the original: the learner has already accepted the
// grammar fix, and scoring the broken original as "unnatural" repeats the
// correction instead of improving the fixed sentence. All other triggers keep
// the original text, which is their shipped behavior.
func enhancementText(trigger gemini.EnhancementTrigger, status, original, correctedFull string) string {
	if trigger == gemini.EnhancementCorrectedOrCorrect && status == "corrected" {
		if cf := strings.TrimSpace(correctedFull); cf != "" {
			return cf
		}
	}
	return strings.TrimSpace(original)
}
