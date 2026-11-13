package obs

// ZifloMetrics is the product-critical metric set from OBS-5. Business code
// calls these semantic methods instead of naming metrics inline, so the metric
// names and label rules live in one place (DEC-3).
type ZifloMetrics struct {
	registry *Registry

	sessionsActive   Metric
	sessionsOpened   Metric
	sessionDuration  Metric
	turnLatency      Metric
	turnStarted      Metric
	turnCompleted    Metric
	turnSilent       Metric
	turnSuppressed   Metric
	interruptSuspect Metric
	reconnects       Metric
	geminiErrors     Metric
	chunksDropped    Metric
	// Feedback pipeline (v2). These are the tripwires for the rollout
	// checklist: a rising retry rate means the prompt and the validator have
	// drifted apart, and a rising validator-failure rate means the
	// enhancement is being dropped more often than it is being shown.
	enhRetried       Metric
	enhValidator     Metric
	enhUnavailable   Metric
	registerFallback Metric
	feedbackRetry    Metric
	// rateLimitedAdmitted counts provider 429s that arrived while the
	// per-key bucket still had room (the limiter believed admission was
	// safe). A rising rate means the ceiling/safety estimates are wrong and
	// must be retuned; a 429 on a full bucket is expected backpressure, not
	// a calibration signal.
	rateLimitedAdmitted Metric
}

// Latency buckets: the product SLO is "first audio within 2.5s", so the
// resolution is finest below that and coarser above.
var turnLatencyBuckets = []float64{0.25, 0.5, 0.75, 1, 1.5, 2, 2.5, 3, 4, 6, 10}

var sessionDurationBuckets = []float64{30, 60, 120, 300, 600, 1200, 1800}

// dropReasons is the closed set for the reason label (OBS-3). Anything else
// folds into "other" so a new call site cannot explode cardinality.
var dropReasons = map[string]struct{}{
	"text_mode": {}, "ptt_not_held": {}, "kai_speaking": {}, "kai_speaking_interrupt_off": {},
	"suppression": {}, "oversize": {}, "ws_not_open": {}, "below_interrupt_threshold": {},
	"other": {},
}

// NewZifloMetrics registers the product metrics on a registry.
func NewZifloMetrics(r *Registry) *ZifloMetrics {
	if r == nil {
		r = NoopRegistry()
	}
	return &ZifloMetrics{
		registry:            r,
		sessionsActive:      r.NewGauge("ziflo_sessions_active", "Live browser sessions."),
		sessionsOpened:      r.NewCounter("ziflo_sessions_opened_total", "Sessions opened since start."),
		sessionDuration:     r.NewHistogram("ziflo_session_duration_seconds", "Session lifetime.", sessionDurationBuckets),
		turnLatency:         r.NewHistogram("ziflo_turn_latency_seconds", "activityEnd to first output audio.", turnLatencyBuckets),
		turnStarted:         r.NewCounter("ziflo_turn_started_total", "User turns started."),
		turnCompleted:       r.NewCounter("ziflo_turn_completed_total", "User turns that produced output."),
		turnSilent:          r.NewCounter("ziflo_turn_silent_total", "User turns that completed without audio."),
		turnSuppressed:      r.NewCounter("ziflo_turn_suppressed_total", "Responses dropped for aborted turns."),
		interruptSuspect:    r.NewCounter("ziflo_interrupted_suspect_total", "Provider interruptions with no matching client speech gate (suspected echo)."),
		reconnects:          r.NewCounter("ziflo_gemini_reconnects_total", "Gemini reconnects attempted."),
		geminiErrors:        r.NewCounter("ziflo_gemini_errors_total", "Provider errors by code."),
		chunksDropped:       r.NewCounter("ziflo_audio_chunks_dropped_total", "Mic chunks dropped, by reason."),
		enhRetried:          r.NewCounter("ziflo_enhancement_retried_total", "Enhancement payloads that failed validation and were repaired once."),
		enhValidator:        r.NewCounter("ziflo_enhancement_validator_failure_total", "Enhancement payloads dropped after a failed repair, by rule."),
		enhUnavailable:      r.NewCounter("ziflo_feedback_unavailable_total", "Turns that ended with no feedback verdict, by reason."),
		registerFallback:    r.NewCounter("ziflo_register_fallback_used_total", "Turns where scenario/formality resolved to the permissive fallback (unknown topic)."),
		feedbackRetry:       r.NewCounter("ziflo_feedback_retry_total", "Feedback retries by first-attempt class and outcome."),
		rateLimitedAdmitted: r.NewCounter("ziflo_rate_limited_despite_admission_total", "Provider 429s that arrived while the per-key budget still had room."),
	}
}

// Registry exposes the underlying registry for the scrape endpoint.
func (m *ZifloMetrics) Registry() *Registry {
	if m == nil {
		return NoopRegistry()
	}
	return m.registry
}

// SessionOpened increments the live gauge and the lifetime counter.
func (m *ZifloMetrics) SessionOpened() {
	if m == nil {
		return
	}
	m.sessionsActive.Add(1)
	m.sessionsOpened.Inc()
}

// SessionClosed records the lifetime and decrements the live gauge.
func (m *ZifloMetrics) SessionClosed(seconds float64) {
	if m == nil {
		return
	}
	m.sessionsActive.Add(-1)
	m.sessionDuration.Observe(seconds)
}

// TurnStarted counts a user turn opening.
func (m *ZifloMetrics) TurnStarted() {
	if m == nil {
		return
	}
	m.turnStarted.Inc()
}

// TurnCompleted counts a turn that produced output.
func (m *ZifloMetrics) TurnCompleted() {
	if m == nil {
		return
	}
	m.turnCompleted.Inc()
}

// TurnSilent counts a user turn that completed without any output audio.
// The silent-turn ratio (silent / started) is the production tripwire for the
// non-blocking silent-turn defect: a healthy path stays near zero.
func (m *ZifloMetrics) TurnSilent() {
	if m == nil {
		return
	}
	m.turnSilent.Inc()
}

// TurnLatency observes activityEnd -> first output audio, the metric users
// actually feel.
func (m *ZifloMetrics) TurnLatency(seconds float64) {
	if m == nil {
		return
	}
	m.turnLatency.Observe(seconds)
}

// TurnSuppressed counts a response dropped for an aborted turn.
func (m *ZifloMetrics) TurnSuppressed() {
	if m == nil {
		return
	}
	m.turnSuppressed.Inc()
}

// InterruptSuspect counts a provider interruption that arrived with no
// matching client speech gate: the signature of echo or noise tripping the
// provider's VAD. The suspect-to-total interruption ratio is the tripwire
// for the false-barge-in loop (apology restarts with no real user speech).
func (m *ZifloMetrics) InterruptSuspect() {
	if m == nil {
		return
	}
	m.interruptSuspect.Inc()
}

// GeminiReconnect counts a reconnect attempt.
func (m *ZifloMetrics) GeminiReconnect() {
	if m == nil {
		return
	}
	m.reconnects.Inc()
}

// GeminiError counts a provider error by code.
func (m *ZifloMetrics) GeminiError(code string) {
	if m == nil {
		return
	}
	m.geminiErrors.Inc("code", code)
}

// AudioChunkDropped counts a dropped mic chunk, folding unknown reasons into
// "other" so the label stays bounded.
func (m *ZifloMetrics) AudioChunkDropped(reason string) {
	if m == nil {
		return
	}
	if _, ok := dropReasons[reason]; !ok {
		reason = "other"
	}
	m.chunksDropped.Inc("reason", reason)
}

// enhancementRules is the closed set of validator rule names. Anything else
// folds into "other" so a new rule cannot explode cardinality before it is
// added here.
var enhancementRules = map[string]struct{}{
	"mismatch_needs_alternative": {},
	"stiff_needs_alternative":    {},
	"alternative_incomplete":     {},
	"too_many_alternatives":      {},
	"alternative_is_original":    {},
	"alternatives_repeat":        {},
	"other":                      {},
}

// EnhancementRetried counts a payload that failed validation and was repaired
// once. Retry rate is a rollout metric: if it climbs, the prompt and the
// validator have drifted.
func (m *ZifloMetrics) EnhancementRetried() {
	if m == nil {
		return
	}
	m.enhRetried.Inc()
}

// EnhancementValidatorFailure counts a payload dropped after a failed repair.
func (m *ZifloMetrics) EnhancementValidatorFailure(rule string) {
	if m == nil {
		return
	}
	if _, ok := enhancementRules[rule]; !ok {
		rule = "other"
	}
	m.enhValidator.Inc("rule", rule)
}

// feedbackUnavailableReasons is the closed set of no-verdict causes. Kept in
// step with the reasons the client reducer logs.
var feedbackUnavailableReasons = map[string]struct{}{
	"invalid_payload":                {},
	"no_feedback_in_window":          {},
	"correction_dropped":             {},
	"kai_replied_without_feedback":   {},
	"turn_complete_without_feedback": {},
	"other":                          {},
}

// FeedbackUnavailable counts a turn that ended with no verdict. This is the
// production counterpart of the eval's tool-fire metric: it is the rate at
// which the learner was told nothing, which must never be read as "correct".
func (m *ZifloMetrics) FeedbackUnavailable(reason string) {
	if m == nil {
		return
	}
	if _, ok := feedbackUnavailableReasons[reason]; !ok {
		reason = "other"
	}
	m.enhUnavailable.Inc("reason", reason)
}

// RateLimitedDespiteAdmission counts a provider 429 that arrived while the
// per-key budget still had room. Callers check WouldAdmit before penalizing;
// a 429 on a full bucket is expected backpressure and is not counted here.
func (m *ZifloMetrics) RateLimitedDespiteAdmission() {
	if m == nil {
		return
	}
	m.rateLimitedAdmitted.Inc()
}

// feedbackRetryClasses is the closed set of first-attempt failure classes the
// retry path covers. A new class must be added here, not passed ad hoc.
var feedbackRetryClasses = map[string]struct{}{
	"spoke_no_tool":  {},
	"silent_no_tool": {},
	"error":          {},
	"other":          {},
}

// FeedbackRetryAttempt counts one retry by the class of the first attempt and
// whether it recovered a verdict. This is the measurement the plan requires
// before the retry path can leave its flag: per-class recovery, not a single
// blended retry rate.
func (m *ZifloMetrics) FeedbackRetryAttempt(class string, recovered bool) {
	if m == nil {
		return
	}
	if _, ok := feedbackRetryClasses[class]; !ok {
		class = "other"
	}
	outcome := "failed"
	if recovered {
		outcome = "recovered"
	}
	m.feedbackRetry.Inc("class", class, "outcome", outcome)
}

// RegisterFallbackUsed counts a turn where scenario/formality resolved to
// the permissive fallback. Proposed (not yet wired to app scenario picker):
// pass explicit scenario, partner role and formality from the app's
// scenario/persona selection instead of free-text topic. Until then this
// counter measures what fraction of real usage hits the fallback.
func (m *ZifloMetrics) RegisterFallbackUsed() {
	if m == nil {
		return
	}
	m.registerFallback.Inc()
}
