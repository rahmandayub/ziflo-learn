# Debugging & Observability Standards — Ziflo

| Attribute    | Value                                        |
| ------------ | -------------------------------------------- |
| Status       | Normative (v1.0)                             |
| Last Updated | 2026-11-17                                   |
| Applies to   | `backend/` (Go), `app/` (Nuxt), `tests/`     |
| Parent Docs  | `docs/SPEC.md`, `docs/DESIGN.md`             |

This document defines **how Ziflo instruments itself**. It exists so that
diagnosing a live conversation failure is a matter of *querying evidence*, not
*reproducing by hand*, and so that instrumentation never contaminates the
product logic it observes.

---

## 0. How to read this document

| Word   | Meaning                                                        |
| ------ | -------------------------------------------------------------- |
| MUST   | A violation is a defect. Reviewers block the change.            |
| SHOULD | The default. Deviate only with a written reason in the PR.      |
| MAY    | Optional, use judgement.                                        |

Every rule has an ID (`LOG-3`, `ERR-2`, `TRC-1`, …). Reference the ID in code
review comments and in `//nolint`-style exceptions so the exception is
self-explanatory.

**Scope boundary.** This document does not define *product* behavior. It
defines the contract between the product and the evidence trail around it.
If a rule forces a change to the wire protocol, the protocol wins — file the
rule conflict as an ADR instead of silently breaking the contract.

---

## 1. Principles

### P1 — Observability is a cross-cutting concern, not a feature

Instrumentation MUST be attachable at a boundary (transport handler, callback
edge, adapter) without editing the decision logic inside. A reviewer should be
able to delete every log line in a function and still see the function's
behavior unchanged — and conversely, see the behavior unchanged when logging
is enabled. The existing test
`tests/manual-vad-debug-logging.test.mjs` ("debug instrumentation does not
alter the activity signals") is the canonical enforcement of this principle;
extend it, don't weaken it.

### P2 — Debugging cost is paid at the boundary, not per call site

A single place per layer decides level, format, redaction and sampling.
Business code emits *semantic events*; the sink decides what to do with them.
Do not re-implement "is debug on?" in each handler.

### P3 — Evidence must be correlatable before it is rich

A log line with no session and turn identity is a dead end in a distributed
system. **Correlation identifiers are more valuable than message detail.**
Every line MUST carry enough identity to be joined with the client, the
backend and the upstream provider.

### P4 — Privacy is a hard constraint, not a preference

Voice transcripts, learner utterances, and correction payloads are personal
data. They MUST NOT enter logs, metrics labels, traces, or error strings.
Lengths, counts, hashes and categorical statuses are the permitted projection.
This is already stated in `config.go` and `nuxt.config.ts`; this document makes
it enforceable.

### P5 — Failures must be observable at the layer that can act

Retries, suppression, and reconnects are legitimate, but they MUST emit a
record of *what was decided*. Silent recovery is indistinguishable from a
hang. Conversely, a recoverable event MUST NOT be reported to the user as a
fatal error.

### P6 — Diagnostics are opt-in and bounded

Verbose instrumentation MUST be off by default, enabled by an explicit truthy
flag, and bounded in volume (rate limits, sampling, truncation). The existing
`ZIFLO_DEBUG` / `NUXT_PUBLIC_DEBUG` design is the template.

---

## 2. Current-state assessment

Honest baseline before the rules, so the migration plan in §11 has a starting
point.

| Area | What exists | Gap |
| --- | --- | --- |
| Backend logging | `log` stdlib, bracketed prefixes `[SERVER]`, `[SESSION]`, `[GEMINI]`, `[CONFIG]` | No levels, no structure, no JSON, no correlation ID, no sink abstraction |
| Backend debug gate | `cfg.Debug` → `Session.debugf` (`session.go:156-168`), `ZIFLO_DEBUG` (`config.go:85`) | Gate exists but only guards `debugf`; raw `log.Printf` calls bypass it |
| Frontend logging | `console.*` across `app/` (51 call sites, 42 in `useLiveSession.ts`) | Only `debugLog` (`useLiveSession.ts:363`) is gated; the rest always emit |
| PII discipline | Documented in `config.go:21-23`, `nuxt.config.ts:24-26`, enforced for `debugf` by tests | **Violated outside `debugf`** — see §2.1 |
| Correlation | Turn id on backend (`turnSeq`, `session.go:48-53`) and client (`useLiveSession.ts:344`) | Turn ids are *not* transmitted; they coincide only because both sides count from 1. No session id at all |
| Metrics / tracing | None (`grep` for `prometheus`, `opentelemetry`, `pprof`, `expvar` → empty) | No RED/USE signal; no latency histogram; no saturation visibility |
| Error handling | Ad-hoc: `log.Fatalf`, `err.Error()` to client, `_ =` discarded errors | No error taxonomy, no retry policy object, no panic boundary |
| Diagnostics tool | `backend/cmd/diagnose` (raw probe, `make diagnose`) | Logs full payloads and API-key-bearing URL context; not reusable as a library |
| Health | `/health` (liveness), `/ready` (readiness, key/model gate) in `main.go:70-89` | Correct pattern; no dependency probing beyond config presence |

### 2.1 Verified privacy defects (fix before adding any new logging)

These are live violations of P4 in the current tree. They are **not** covered by
`tests/manual-vad-debug-logging.test.mjs`, which only inspects `s.debugf(...)`.

| Location | Leak |
| --- | --- |
| `backend/internal/gemini/client.go:283` | `Sending realtime text: %s` — full user prompt text |
| `backend/internal/gemini/client.go:761` | `original=%q corrected_full=%q` — full learner utterance + correction |
| `backend/internal/gemini/client.go:796` | `[GEMINI TEXT] %s` — model transcript |
| `backend/internal/gemini/client.go:807` | `[GEMINI SUBTITLE] %s` — output transcript |
| `backend/internal/gemini/client.go:814` | `[GEMINI INPUT] %s` — **input transcript (learner speech)** |
| `backend/internal/gemini/client.go:827` | `[GEMINI RAW] %s` — entire raw frame, may contain audio base64 |
| `backend/internal/gemini/client.go:560` | `raw: %s` on unmarshal failure — undecoded frame |
| `backend/internal/gemini/client.go:565` | `Message: %s` — provider error prose |
| `backend/internal/session/session.go:820` | `Client sent text input: %s` — typed learner text |
| `backend/internal/session/session.go:878` | `original=%q corrected_full=%q` — learner utterance |
| `backend/internal/session/session.go:556` | `topic: %q` — free-form user topic, logged **before** normalization |
| `backend/cmd/server/main.go:34` | `topic: %q` — same, at connection |
| `backend/internal/gemini/correction_filter.go:36` | `original=%q corrected=%q` — learner utterance |
| `app/composables/useLiveSession.ts:1247` | `console.log('Received learning_feedback:', msg)` — full correction payload in the browser console |

**Status: fixed in Phase 0.** All rows now log projections (`len`, status,
counts, `topic_set`). Two further leaks were found by the scanner that this
table originally missed: the free-form `topic` at `main.go:34` and
`session.go:556` (user text logged before `normalizeTopic` runs), and the
provider error prose at `client.go:565`. The regression guard is
`tests/observability-policy.test.mjs`.

The redaction rule that already governs `debugf` MUST be lifted to a sink-level
policy so these cannot recur (§3.4).

---

## 3. Structured logging

### 3.1 Format

**LOG-1 (MUST).** Backend logs are emitted as **one JSON object per line** to
stdout. No multi-line messages, no pretty printing outside local development.
Logs are shipped by the platform's stdout collector; the process never opens a
log file.

**LOG-2 (MUST).** Every record carries this base schema:

| Field | Type | Notes |
| --- | --- | --- |
| `ts` | RFC3339 with ms | Sink-supplied, not call-site supplied |
| `level` | `debug`\|`info`\|`warn`\|`error` | See §3.2 |
| `event` | string, dot-namespaced | Stable identifier, see §3.3 |
| `msg` | string | Human sentence, ≤200 chars, no interpolation of payloads |
| `service` | `ziflo-backend` \| `ziflo-web` | Constant per process |
| `session_id` | string | See §5.1; absent only for pre-session records |
| `turn_id` | uint | Present for anything inside a turn |
| `trace_id` / `span_id` | string | See §5.3; present when a trace is active |
| `err` | object | `{type, message, code}` — see §4.2 |

**LOG-3 (MUST).** Structured attributes go in fields, never in `msg`. If a
value is queried or grouped, it is a field. `msg` is for humans only.

> Anti-pattern in this repo: `log.Printf("[SESSION] User speech end after %d audio
> chunks (%.1fs since setup) -> activityEnd", ...)`. Under LOG-3 this becomes
> `event="turn.activity_end"`, `chunks=…`, `since_setup_s=…`.

### 3.2 Levels

**LOG-4 (MUST).** Levels mean exactly this, and nothing else:

| Level | Use | Example |
| --- | --- | --- |
| `debug` | Per-chunk, per-frame, per-tick detail. Off in production unless `ZIFLO_DEBUG`. | `turn.activity_start`, `ws.frame_sent` |
| `info` | State transitions a human would want in a timeline of one session. Bounded: ≤ ~20 lines/turn. | `session.opened`, `turn.activity_end`, `gemini.reconnected` |
| `warn` | The system self-corrected or degraded but continues. Always names the rule that fired. | `turn.suppression_expired`, `reconnect.attempt_failed`, `config.default_origins` |
| `error` | The user-visible outcome failed, or an invariant was violated. Requires action. | `session.fatal`, `gemini.api_error` |

**LOG-5 (MUST).** Do not log at `info` on a per-chunk path. The current
`outChunkCount%20 == 1` / `inChunkCount%20 == 1` pattern
(`session.go:585,784`) is `debug`-level evidence; it MUST move behind the flag
or be replaced by a counter metric (§6.2).

**LOG-6 (MUST).** A caught error that is fully handled (retried, suppressed,
expected) is `warn` at most, and MUST state the disposition
(`disposition="retrying"`). Logging an expected disconnect at `error` trains
operators to ignore `error`.

### 3.3 Event naming

**LOG-7 (MUST).** Event names are `domain.object_action`, lowercase,
dot-separated, past tense for completions, present for attempts:

```
session.opened          session.closed        session.max_lifetime
turn.activity_start     turn.activity_end     turn.cancelled
turn.reply_suppressed   turn.suppression_expired
gemini.setup_complete   gemini.reconnected    gemini.goaway
gemini.resume_stored    gemini.api_error      gemini.reconnect_exhausted
ws.client_connected     ws.origin_rejected    ws.upgrade_failed
config.default_origins  config.missing_key
```

**LOG-8 (SHOULD).** Event names are a closed set, documented in
[Appendix A](#appendix-a--event-catalog). Adding one requires updating the
catalog in the same PR. This is what makes alerting queries stable across
refactors.

### 3.4 Redaction

**LOG-9 (MUST).** The following MUST NEVER appear in any record at any level,
including `debug`, including error messages, including panic traces:

- audio bytes, base64 audio, PCM buffers (log `len`, never content)
- user or model transcript text
- typed user input
- correction `original` / `corrected` / `corrected_full` / `rule` / `why_wrong`
- `GEMINI_API_KEY`, `Authorization`, query strings containing `key=`
- raw provider frames (`[GEMINI RAW]`), raw setup payloads

**LOG-10 (MUST).** When a value is needed for debugging but is sensitive, log a
**projection**: `len`, `sha256[:8]`, a categorical status, or a count.

**LOG-11 (MUST).** Redaction is enforced at the **sink**, not only at call
sites. A `ReplaceAttr`-style hook rejects or replaces any attribute whose key
matches a deny-list (`text`, `transcript`, `original`, `corrected`, `audio`,
`data`, `payload`, `api_key`, `token`). Call-site discipline alone has already
failed once (§2.1); the sink is the backstop.

**LOG-12 (SHOULD).** The sink redaction list is covered by a unit test that
attempts to log each denied key and asserts it is absent from the output.

### 3.5 Gating, sampling, volume

**LOG-13 (MUST).** Verbose logs are gated by the existing opt-in flags
(`ZIFLO_DEBUG`, `NUXT_PUBLIC_DEBUG`). Anything else is a bug. The flag is
resolved once at startup and injected — never re-read from `process.env` /
`os.Getenv` inside a request path.

**LOG-14 (MUST).** Per-chunk / per-frame `debug` logs MUST be rate-limited
(first N per turn, then every Nth) so that enabling debug on a 30-minute
session does not produce an unbounded stream.

**LOG-15 (SHOULD).** Frontend production builds drop `debug` and `info`
console output. `console.log` in shipped code is a lint error (§10.2).

**LOG-16 (SHOULD).** Truncate any free-form string to 200 chars at the sink,
with `truncated=true`.

### 3.6 Reference implementation (backend)

Add `backend/internal/obs/log.go`:

```go
package obs

import (
	"context"
	"log/slog"
	"os"
	"strings"
)

// Redacted keys are dropped at the sink regardless of call site.
var denied = map[string]struct{}{
	"text": {}, "transcript": {}, "original": {}, "corrected": {},
	"corrected_full": {}, "audio": {}, "data": {}, "payload": {},
	"api_key": {}, "token": {}, "handle": {},
}

func redact(_ []string, a slog.Attr) slog.Attr {
	if _, bad := denied[strings.ToLower(a.Key)]; bad {
		return slog.String(a.Key, "[REDACTED]")
	}
	if s, ok := a.Value.Any().(string); ok && len(s) > 200 {
		return slog.String(a.Key, s[:200])
	}
	return a
}

// NewLogger builds the process-wide logger. level is driven by ZIFLO_DEBUG.
func NewLogger(debug bool) *slog.Logger {
	lvl := slog.LevelInfo
	if debug {
		lvl = slog.LevelDebug
	}
	h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level:       lvl,
		ReplaceAttr: redact,
	})
	return slog.New(h).With(slog.String("service", "ziflo-backend"))
}

// FromContext returns a logger pre-loaded with correlation identity.
func FromContext(ctx context.Context, base *slog.Logger) *slog.Logger {
	if v, ok := ctx.Value(sessionKey{}).(string); ok {
		base = base.With(slog.String("session_id", v))
	}
	if v, ok := ctx.Value(turnKey{}).(uint); ok {
		base = base.With(slog.Uint64("turn_id", uint64(v)))
	}
	return base
}
```

**LOG-17 (MUST).** Business packages receive `*slog.Logger` by injection (field
or constructor argument). They MUST NOT call `slog.Default()` or the global
`log` package. This is what makes P1 testable: a test can pass a logger writing
to a buffer and assert on records instead of scraping stdout.

**LOG-18 (MUST).** The existing `captureLog` helper
(`backend/internal/session/debug_test.go:17`) is the seed for this: tests MUST
assert on **structured records**, not on formatted strings. `strings.Contains`
on a formatted line breaks the moment a field is reordered.

### 3.7 Reference implementation (frontend)

Add `app/utils/logger.ts`:

```ts
type Level = 'debug' | 'info' | 'warn' | 'error'

const RANK: Record<Level, number> = { debug: 10, info: 20, warn: 30, error: 40 }

let minLevel: Level = 'warn'   // production default
let sessionId = ''
let turnId = 0

export function configureLogger(opts: { debug?: boolean; sessionId?: string }) {
  minLevel = opts.debug ? 'debug' : 'warn'
  sessionId = opts.sessionId ?? ''
}

export function setTurn(id: number) { turnId = id }

/** Projection-only logger: never accept a raw payload, accept lengths/statuses. */
export function log(level: Level, event: string, fields: Record<string, unknown> = {}) {
  if (RANK[level] < RANK[minLevel]) return
  const rec = { ts: new Date().toISOString(), level, event, session_id: sessionId, turn_id: turnId, ...fields }
  const sink = level === 'error' ? console.error : level === 'warn' ? console.warn : console.log
  sink(JSON.stringify(rec))
}
```

**LOG-19 (MUST).** `useLiveSession.ts` keeps its turn-scoped helper
(`debugLog`, line 363) as the *semantic* API, but it MUST delegate to this
logger so gating and redaction are centralised. Its existing signature
`debugLog(event, detail: string)` is acceptable for detail strings; new call
sites SHOULD prefer structured fields.

---

## 4. Error handling

### 4.1 Taxonomy

**ERR-1 (MUST).** Every error is classified before it is logged or returned.
The classification determines the rest of the policy.

| Class | Meaning | Log level | Retry | User sees |
| --- | --- | --- | --- | --- |
| `invalid_input` | Client sent malformed/oversize/forbidden data | `warn` | No | Generic "invalid request" |
| `expected_transient` | Network blip, provider reset, GoAway | `info`/`warn` | Yes, bounded | Nothing (silent resume) or "reconnecting" |
| `dependency` | Provider returned an error/5xx/quota | `error` | Yes if idempotent, else no | Actionable message |
| `config` | Missing key, bad env, bad port | `error` | No | Not-ready / startup failure |
| `invariant` | Impossible state (nil conn, impossible branch) | `error` + stack | No | Generic failure |
| `programmer` | panic | `error` + stack | No | Generic failure |

**ERR-2 (MUST).** Errors crossing the process boundary are wrapped with
context: `fmt.Errorf("connect gemini (attempt %d): %w", n, err)`. The wrapped
chain is logged; only the *outer* classification is sent to the client.

**ERR-3 (MUST).** `err.Error()` MUST NOT be forwarded verbatim to the browser.
`session.go:642` and `session.go:650` currently do this, exposing provider
internals and potentially request metadata. Map to a stable, user-safe message
and attach a `correlation_id` the user can quote to support:

```go
s.sendClientMessage(gemini.ServerMessage{
    Type:    "error",
    Message: "Kai could not reach the tutor service. Please retry.",
    Code:    "upstream_unavailable",
    CorrelationID: s.sessionID,
})
```

**ERR-4 (MUST).** Errors are logged **once**, at the layer that decides the
outcome. Callbacks that re-log at every hop (`OnError` → `readLoop` → `Session`)
produce duplicate `error` records and inflate alert counts. If a lower layer
logs, it logs at `debug` with `disposition="delegated"`.

**ERR-5 (MUST).** No `_ = someCall()` for anything that can fail in a way that
matters. Discarding is allowed only for: idempotent close, best-effort write
where the read loop will observe the same failure, and test seams. The
discard MUST carry a comment naming why. Current examples that need review:
`session.go:822,832` (`_ = gc.SendRealtimeText`, `_ = gc.SendAudioChunk`) —
if the socket is dead the failure is invisible until `OnClose`.

**ERR-6 (MUST).** `log.Fatalf` / `os.Exit` MUST NOT be called from a
goroutine. `main.go:115` does exactly this inside `go func()`; it skips
deferred cleanup and bypasses graceful shutdown. Signal failure to the main
goroutine (error channel) and let `main` return.

**ERR-7 (MUST).** Every long-lived goroutine has a panic boundary:

```go
func (s *Session) Start() {
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("session.panic", "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
			s.sendClientMessage(gemini.ServerMessage{Type: "error", Code: "internal"})
		}
		s.Close()
	}()
	...
}
```

Applies to `go sess.Start()` (`main.go:98`), `go c.readLoop()`
(`client.go:84`), `go s.reconnectLoop(...)` (`session.go:668,709`), and the
GoAway goroutine (`session.go:690`). A panic in any of these currently takes
down the whole server process.

### 4.2 Error records

**ERR-8 (MUST).** Error records carry:

| Field | Example |
| --- | --- |
| `err.type` | `*url.Error`, `*websocket.CloseError` |
| `err.message` | redacted, ≤200 chars |
| `err.code` | provider code or `upstream_unavailable` |
| `err.retryable` | bool |
| `err.attempt` | 1-based |
| `disposition` | `retrying` \| `fatal` \| `ignored` \| `suppressed` |

**ERR-9 (SHOULD).** Use `errors.Is` / `errors.As` for branching, never string
matching. Introduce sentinel errors for the classes in §4.1
(`ErrUpstreamUnavailable`, `ErrSessionExpired`, …).

### 4.3 Retry policy

**ERR-10 (MUST).** Retries are declared as data, not scattered sleeps.
`session.go:451` hard-codes `[]time.Duration{1s,2s,4s,8s,15s}`. Replace with a
named policy object (max attempts, base, cap, jitter, retryable predicate) so
it is reviewable and testable with a fake clock.

**ERR-11 (MUST).** Retry loops log each attempt at `warn` with `attempt`,
`max`, `delay_ms`, `err.code`, and log exhaustion once at `error`. Currently
`reconnectLoop` does log per attempt — good; it MUST add `session_id` and a
terminal `gemini.reconnect_exhausted` event (the message exists, the event does
not).

**ERR-12 (SHOULD).** Add jitter. Five clients reconnecting after a provider
reset currently synchronise on identical backoff steps.

---

## 5. Trace propagation & correlation

### 5.1 Identity model

**TRC-1 (MUST).** Three identifiers, three lifetimes:

| ID | Minted by | Lifetime | Purpose |
| --- | --- | --- | --- |
| `session_id` | Backend, at WS upgrade | One browser call | Join client, backend, provider, and any future service |
| `turn_id` | **Client**, transmitted on the wire | One user turn | Join the two sides of one turn; must be *shared*, not independently counted |
| `trace_id` | Ingress (or backend if none) | One request | Distributed trace across services |

**TRC-2 (MUST).** `session_id` is generated at upgrade, returned to the client
in the first `status` frame, and echoed in every subsequent server frame's
metadata. It is a ULID/UUIDv7 — sortable, no PII, 26 chars.

> Today no `session_id` exists anywhere (`grep` confirms). The client and
> backend each count turns from 1 (`useLiveSession.ts:344`,
> `session.go:49`); they agree only by coincidence and silently diverge after a
> client-side cancel that the backend never observes. This is the single
> highest-value observability fix in the system.

**TRC-3 (MUST).** `turn_id` is assigned by the client and sent in
`turn_start` / `turn_complete` / `turn_cancel` payloads. The backend echoes it
into its logs and into `status` / `turn_complete` responses. Remove the
independent counters; derive from the wire value.

**TRC-4 (MUST).** The client logs `session_id` and `turn_id` in every record
after connect, so a bug report screenshot of the console can be joined to
server logs by copying one line.

### 5.2 Wire changes (additive only)

```jsonc
// client -> server
{ "type": "turn_start", "turn_id": 42 }
{ "type": "turn_complete", "turn_id": 42 }
{ "type": "turn_cancel", "turn_id": 42, "reason": "no_speech" }

// server -> client (first frame)
{ "type": "status", "status": "connecting", "session_id": "01J..." }
```

**TRC-5 (MUST).** All additions are optional and backward compatible. A
missing `turn_id` MUST NOT break the turn state machine; the backend falls back
to a locally allocated id and logs `turn_id_source="server_fallback"`.

**TRC-6 (MUST).** `turn_id` is a monotonic uint per session, never reused, and
survives reconnects. A resumed Gemini socket continues the same turn sequence.

### 5.3 Distributed trace context

**TRC-7 (SHOULD).** Once a second service or a job worker exists, propagate
W3C `traceparent`. For the WebSocket hop, carry it in the upgrade request
headers and in the `status` frame; for outbound Gemini calls, attach it as a
header if the provider supports it, otherwise record it as a span attribute.

**TRC-8 (MUST).** The `trace_id` is logged even when no tracing backend is
configured. A trace id with no collector is still a correlation key.

**TRC-9 (MUST).** Sampling decisions are made once, at ingress, and carried —
never re-decided per hop. Head sampling at 100% for `error` is mandatory;
tail sampling MAY drop successful traces above a rate.

### 5.4 Ordering and clocks

**TRC-10 (MUST).** Logs MUST NOT be assumed globally ordered. Sequence within
a turn is expressed by `event` ordering + `turn_id` + a per-session monotonic
`seq` field when order matters. Timestamps are for humans and bucketing only.

**TRC-11 (MUST).** Duration fields are computed from monotonic clocks
(`time.Since` on a stored `time.Time` is fine in Go; `Date.now()` deltas in JS
are fine). Never subtract wall-clock timestamps from different processes.

---

## 6. Observability patterns

### 6.1 Signals

**OBS-1 (MUST).** Instrument the four golden signals per boundary, not per
function:

| Signal | Backend source | Frontend source |
| --- | --- | --- |
| Latency | `turn.activity_end` → first `audio` chunk | `turn_start` → first `audio` message |
| Traffic | sessions opened / concurrent | calls started |
| Errors | `gemini.api_error`, `session.fatal` | `error` frames, WS close codes |
| Saturation | goroutines, WS write queue depth, reconnect rate | mic dropped-chunk rate, playback queue depth |

**OBS-2 (MUST).** Metric names: `<subsystem>_<noun>_<unit>_total` for
counters, `<subsystem>_<noun>_<unit>` for gauges/histograms. Examples:

```
ziflo_sessions_active
ziflo_session_duration_seconds        (histogram)
ziflo_turn_end_to_first_audio_seconds (histogram)  ← the core UX metric
ziflo_gemini_reconnects_total
ziflo_gemini_errors_total{code="429"}
ziflo_ws_frames_dropped_total{dir="in"}
```

**OBS-3 (MUST).** Label cardinality is bounded. Never label by `session_id`,
`turn_id`, `user_id`, transcript, or free-form error message. Allowed labels
are enums and codes only. High-cardinality identity belongs in logs/traces,
not metrics.

**OBS-4 (SHOULD).** Expose `/metrics` in Prometheus text format on the same
server, or emit OTLP if a collector is present. Guard `/metrics` behind a
network policy; it is not a public endpoint.

### 6.2 What to measure for this product

**OBS-5 (MUST).** The following are product-critical and MUST have a metric
before any performance work:

1. **Turn latency** — `activityEnd` → first output audio. This is what users
   perceive as "Kai is slow".
2. **Turn completion rate** — turns started vs. turns that produced audio.
   A drop here means turns are being cancelled or swallowed by suppression.
3. **Suppression rate and duration** — `turn.reply_suppressed` per session.
   Distinguishes "abort worked" from "suppression leaked".
4. **Reconnect rate and gap** — GoAway → resumed. Measures provider stability
   and the transparency of the resume path.
5. **Drop reasons** — why a mic chunk or a response was dropped
   (`text_mode`, `ptt_not_held`, `kai_speaking`, `suppression`, `oversize`).
   The existing client counters (`droppedChunkCount`, `openGatedCount`) are the
   raw material; promote them to a metric with a `reason` label.

### 6.3 Health and readiness

**OBS-6 (MUST).** Keep the `/health` (liveness: process alive, no dependency
checks) vs `/ready` (readiness: can serve) split established in
`main.go:70-89`. Liveness MUST NOT fail because a dependency is down, or the
orchestrator will restart-loop a healthy process.

**OBS-7 (SHOULD).** `/ready` SHOULD expose the reason in its body
(`{"status":"not-ready","reason":"missing_api_key"}`) so a deploy failure is
self-explaining.

**OBS-8 (MUST).** Every readiness failure logs `config.not_ready` at `warn`
once per transition, not on every probe.

#### Auth/session ops notes

- `/ready` returns 503 with a machine-readable `reason`: `not_ready` (missing
  Gemini key/model), `missing_database` (no `ZIFLO_DATABASE_URL`), or
  `database_unavailable` (DB ping failed). `/health` stays DB-free. Auth
  handlers refuse with 503 when no session store is configured.
- Session cookie is `ziflo_session` in dev and `__Host-ziflo_session` in
  production (`ZIFLO_COOKIE_SECURE=1`); the OAuth state cookie is
  `ziflo_oauth_state` / `__Host-ziflo_oauth_state`. A cookie missing `Secure`
  is ignored by a production server.
- Dev seeder is `backend/cmd/seed` (`make seed`). It refuses unless
  `ZIFLO_ENV=dev`, `CI != true`, and `ZIFLO_SEED_PASSWORD` is set, then writes
  a 24-hour session token to `backend/.seed-session` (mode 0600, never stdout).

### 6.4 Dashboards & alerts

**OBS-9 (SHOULD).** One dashboard per user journey, not per service:
"Can a learner complete a turn?" — sessions active, turn latency p50/p95,
turn completion rate, reconnect rate, error rate by code.

**OBS-10 (MUST).** Alerts fire on **symptoms**, not causes: error-rate burn,
turn-latency SLO breach, completion-rate collapse. Do not alert on a single
`gemini.api_error`.

**OBS-11 (SHOULD).** Define SLOs before alerts. The targets for this product
are fixed below; they are measurable from the Phase 3a metrics.

| SLO | Target | Measured by | Why this number |
| --- | --- | --- | --- |
| Turn latency | p95 < 2.5 s, p99 < 4 s | `ziflo_turn_latency_seconds` | Past ~3 s a conversational turn feels broken rather than slow. |
| Turn completion | > 99% of started turns produce audio | `ziflo_turn_completed_total / ziflo_turn_started_total` | A started turn with no reply means the learner spoke and got silence. |
| Provider-reset survival | > 99.5% of sessions survive a reset | `ziflo_gemini_reconnects_total` vs `ziflo_sessions_opened_total` | Resume is meant to be invisible; a visible drop is a failure. |
| Suppression leak | < 1% of turns suppressed by a stale guard | `ziflo_turn_suppressed_total` | Distinguishes "abort worked" from "suppression leaked". |

**Measurement window:** 7 days rolling for alerting, 1 hour for dashboards.
**Error budget:** 1% of turns may miss the latency SLO per week; exhausting it
freezes feature work until latency is restored.

These targets are a starting point, not a contract. Revise them once real
traffic exists — but revise them *deliberately*, not by drifting.

---

## 7. Diagnostic tooling

### 7.1 Offline reproducers

**DIA-1 (MUST).** Every non-trivial incident produces a **regression test**
before a fix. The existing Go tests are the model: they drive
`handleClientMessage` with a fake `activitySender`
(`backend/internal/session/activity_test.go:20`) and assert wire frames
without a network. Extend this pattern rather than adding manual QA steps.

**DIA-2 (MUST).** Diagnostic commands are **library-first**.
`backend/cmd/diagnose` currently inlines the dial + setup + read logic and
`log.Fatalf`s on failure (`diagnose/main.go:38-40,70,98`). Refactor so the
probe is a function in `internal/` that returns a structured report, and the
`cmd` is a thin printer. Then tests and the server can both use it.

**DIA-3 (MUST).** Diagnostic output is **redacted by default** and gains a
`--verbose` flag for raw frames. The current tool prints full setup and prompt
payloads unconditionally (`diagnose/main.go:68,96`).

**DIA-4 (SHOULD).** The probe reports, at minimum: DNS, TCP, TLS, handshake
status, setup ack latency, first audio latency, and close code. Each stage is
timed so "it hangs" becomes "it failed at TLS at 2.1s".

### 7.2 Debug bundles

**DIA-5 (SHOULD).** Provide a one-click "export diagnostics" action that
produces a bundle containing: session id, client build hash, browser/UA,
connection timeline (events + relative ms), and the last N structured records.
It MUST NOT contain audio, transcripts, or API keys. This replaces
"reproduce it and screenshot the console".

### 7.3 Runtime toggles

**DIA-6 (MUST).** Debug verbosity is toggled by config, resolved at startup.
No runtime mutation of global log levels from a request. If dynamic levels are
needed later, use a `slog.LevelVar` guarded by an admin-only endpoint.

**DIA-7 (MUST).** A debug flag MUST NOT change behavior. Only emission. The
existing test asserting wire frames are unchanged
(`tests/manual-vad-debug-logging.test.mjs` "debug instrumentation does not
alter the activity signals") MUST be kept green for every new flag.

### 7.4 Feature flags vs debug flags

**DIA-8 (MUST).** Do not use a debug flag as a feature flag. `ZIFLO_DEBUG`
enables *evidence*; it must never gate a code path that changes the product.
Conversely, a feature flag MUST log its resolved state at startup
(`config.feature_resolved`, `feature=…`, `enabled=…`).

---

## 8. Decoupling debugging from business logic

This section is the architectural core. Everything above is a policy; this is
the structure that makes the policy enforceable.

### 8.1 Layering

**DEC-1 (MUST).** Dependencies point inward:

```
transport (http/ws handler)  →  application (session/turn state)  →  domain (pure rules)
        │                              │
        └──── observability ───────────┘   (cross-cutting, injected, no domain imports)
```

**DEC-2 (MUST).** The domain layer (pure decisions: turn state transitions,
correction filtering, topic normalization) MUST NOT import a logger, a metrics
client, or a tracer. It returns decisions and errors; the caller records them.
`normalizeTopic` and `FilterCorrections` are correctly pure today — keep them
that way.

**DEC-3 (MUST).** Observability lives in `internal/obs` (backend) and
`app/utils/logger.ts` (frontend). No other package defines its own sink.

### 8.2 Injection, not globals

**DEC-4 (MUST).** A component that emits evidence receives its emitter:

```go
type Session struct {
	log    *slog.Logger   // injected, session-scoped
	metrics Metrics       // interface; noop implementation in tests
	ids    IDSource       // session/turn id minting
}
```

**DEC-5 (MUST).** Every observability dependency has a **noop implementation**
and tests use it by default. A test that asserts behavior must not be coupled
to log formatting; a test that asserts *evidence* uses an in-memory sink.

**DEC-6 (SHOULD).** Prefer a small, explicit interface over a wide one:

```go
type Metrics interface {
	Inc(name string, labels ...string)
	Observe(name string, v float64, labels ...string)
}
```

Two methods, no vendor types. Prometheus/OTel adapters live in `internal/obs`.

### 8.3 Boundary instrumentation

**DEC-7 (MUST).** Emit at **edges**, not in the middle:

| Edge | What is emitted |
| --- | --- |
| WS upgrade | `ws.client_connected`, session_id minted, active gauge +1 |
| Client message in | `ws.frame_received` (debug, rate-limited) |
| Provider callback out | `gemini.frame_received` (debug) |
| Client message out | `ws.frame_sent` (debug) |
| Session close | duration histogram, close reason, gauge −1 |

**DEC-8 (MUST).** The state machine itself (`beginUserActivity`,
`endUserActivity`, `shouldDiscardResponse`) emits **semantic transitions**, not
frame detail. It already does this well — `turn.activity_start`,
`turn.cancelled`, `turn.reply_suppressed`. Preserve that and move it onto the
injected logger.

### 8.4 Forbidden patterns

**DEC-9 (MUST NOT).**

- Logging inside a critical section that holds a mutex that another goroutine
  needs. `shouldDiscardResponse` (`session.go:337`) calls `s.debugf` while
  holding `discardResponseMu`; a slow sink stalls the whole session. Capture
  the values under the lock, log after unlocking.
- Logging from a hot loop without a rate limit (§LOG-14).
- Reconstructing state in a log message when a field would do (`LOG-3`).
- Adding a `log.Printf` to a callback because "it's easier than wiring the
  logger". That is the exact coupling this document forbids.
- Using log scraping as a metric source for anything on the alerting path.

---

## 9. Distributed architecture considerations

**DST-1 (MUST).** Each process logs **locally to stdout** and is shipped
out-of-band. Never write to a shared file or a network log endpoint from the
request path — a logging outage must not become a product outage.

**DST-2 (MUST).** Correlation IDs cross every hop: browser → backend →
provider → (future services). If a hop cannot carry a header, carry the id in
the payload.

**DST-3 (MUST).** Assume clock skew. Cross-service ordering uses ids and
sequences; timestamps are advisory.

**DST-4 (MUST).** Assume duplicate delivery. Records are idempotent to ingest;
include `event_id` when a record may be emitted twice (e.g. retried flush).

**DST-5 (SHOULD).** Structured logs are the source of truth for *what
happened*; metrics for *how much*; traces for *where the time went*. Do not
duplicate all three for the same fact.

**DST-6 (MUST).** Sampling is consistent across the trace. If a turn is
sampled in, every record for that turn is retained; if sampled out, none of the
`debug`/`info` records are, but `error`/`warn` always are.

**DST-7 (MUST).** Provider-specific detail is normalised into the event
catalog before it reaches a dashboard. A dashboard query must not depend on
Gemini's error string.

**DST-8 (SHOULD).** Reconnect/resume is a first-class distributed pattern here:
log `gemini.goaway_received`, `gemini.reconnect_attempt`,
`gemini.reconnect_succeeded`, `gemini.reconnect_exhausted` with `gen` and
`attempt`, and measure the user-visible gap as a histogram.

---

## 10. Enforcement

### 10.1 Test obligations

**TEST-1 (MUST).** Every new event in Appendix A ships with a test asserting:
(a) it is emitted with the required fields, (b) it is suppressed when the flag
is off, (c) it contains no denied key.

**TEST-2 (MUST).** Redaction has a negative test per denied key (§LOG-12).

**TEST-3 (MUST).** Behavioral tests use a noop sink; evidence tests use an
in-memory sink. Never assert on formatted strings (`LOG-18`).

**TEST-4 (SHOULD).** Extend `tests/manual-vad-debug-logging.test.mjs` to scan
**all** `log.Printf` / `console.*` call sites for denied identifiers, not just
`s.debugf`. This closes the §2.1 gap mechanically. A source-scan test is
acceptable for *redaction invariants* (it is a policy check), but not for
behavior. Implemented as `tests/observability-policy.test.mjs` (Phase 0).

### 10.2 Static checks

**TEST-5 (SHOULD).** Add a lint rule / CI grep that fails on:

- `log.Fatalf` inside a function that is not `main`
- `console.log(` in `app/` outside `app/utils/logger.ts`
- `_ =` on a call whose result is an `error`, without a `// best-effort:` comment
- `err.Error()` passed to `sendClientMessage`
- string literals matching `(?i)(transcript|original|corrected|api_key)` in a logging call

**TEST-6 (SHOULD).** `make vet` (already present) runs the above in CI before
tests.

### 10.3 Review checklist

A PR touching logging/error paths is approved only if:

- [ ] New evidence is emitted through the injected logger, not `log.Printf`
- [ ] Every new field is in the schema (§LOG-2) or the PR justifies it
- [ ] No denied key, no payload, no secret (§LOG-9)
- [ ] Event name is in Appendix A (and the appendix is updated)
- [ ] Level matches §LOG-4 (no per-chunk `info`)
- [ ] Errors are classified (§ERR-1) and logged once (§ERR-4)
- [ ] No `Fatalf` in a goroutine; panic boundary present if new goroutine
- [ ] Flag-off behavior is byte-identical on the wire (§DIA-7)
- [ ] Test asserts suppression when the flag is off

---

## 11. Migration plan

Ordered by value ÷ risk. Each phase is independently shippable.

### Phase 0 — Stop the bleeding (1 PR, no behavior change) — ✅ DONE

1. Fix every row in §2.1: replace payload logging with projections
   (`len`, status, counts) or delete.
2. Extend the source-scan test to cover all `log.Printf` / `console.*`.
3. Replace `log.Fatalf` in the `ListenAndServe` goroutine with an error channel
   (§ERR-6).
4. Stop echoing `err.Error()` to the client (§ERR-3); add `code` + correlation
   field.

**Delivered:**
- `tests/observability-policy.test.mjs` — 4 scans (payload redaction on both
  sides, `Fatalf` in goroutines, verbatim error forwarding). Verified to fail on
  planted leaks, including camelCase payloads (`base64Str`, `audioBytes`).
- `Session.sendClientError(code, message, err)` + `redactError` — stable `code`
  and user-safe `message` cross the wire; credentials are stripped from the
  server log. `ServerMessage` gained `code` and `session_id`.
- `backend/internal/session/error_contract_test.go` — 4 behavioral tests.
- `cmd/diagnose` payloads are now opt-in behind `-verbose`.
- `main` reports serve failure via channel and exits non-zero after shutdown.

**Acceptance met:** no denied key appears anywhere in the tree under a logging
call; server still exits non-zero on bind failure. `go test ./...`, `go vet`,
`gofmt -l`, and 173 node tests all green.

### Phase 1 — Correlation (1–2 PRs) — 🟡 PARTIAL

1. ✅ Mint `session_id` at upgrade; return it in the first `status` frame.
2. ✅ Client sends `turn_id` on turn signals; backend echoes and logs it.
3. ✅ Backend `obs.NewLogger` + `slog` injection into `Session` and `gemini.Client`.
4. ✅ Frontend `app/utils/logger.ts`; `debugLog` delegates to it.

**Phase 1b delivered (turn id):**
- `ClientMessage.TurnID` / `ServerMessage.TurnID`, both `omitempty` so unrelated
  frames are byte-identical on the wire.
- The client allocates `turnSeq` **before** sending `turn_start` and includes
  `turn_id` on `turn_start`, `turn_complete` and `turn_cancel`.
- `Session.adoptTurnID` makes the client id authoritative. A missing id falls
  back to a local one (`turn_id_source=server_fallback`); a backward id is
  adopted but flagged (`turn_id_divergence`) rather than silently accepted.
- `handleTurnComplete` echoes the id on the reply frame, and the browser
  compares it with its own counter, logging a divergence instead of trusting
  the local value.

**Phase 1c delivered (`internal/obs` + Session injection):**
- `internal/obs` owns the sink: JSON-per-line, level gating, redaction of
  denied keys (case-insensitive, terminal segment, camelCase stems) and
  200-char truncation with a `truncated=true` flag. `Noop()` exists for tests.
- `Session` takes an injected `*obs.Logger`; `debugf` routes through it, so the
  redaction policy applies even to legacy formatted detail strings.
- Two concurrency defects fixed while wiring this, both violations of DEC-9:
  `shouldDiscardResponse` logged while holding `discardResponseMu`, and
  `logSuppressedReply` read `lastEndTurn` without holding `turnMu`. Verified
  with `go test -race`.

**Phase 1d delivered (`gemini.Client` injection):**
- All 19 call sites migrated to nil-safe helpers (`logDebug`/`logInfo`/
  `logWarn`/`logError`) with catalog event names; the client shares the
  session's sink, so provider records carry the same `session_id`.
- Records now carry a dedicated `event` field (LOG-2) alongside `msg`, so
  alerting queries no longer parse the message.
- `message` was added to the sink deny-list. The earlier rationale ("message is
  the human msg") was wrong: on provider frames it carries prose. `msg`
  remains allowed.
- The policy scanner now also inspects injected-sink helpers; a planted leak
  through `c.logInfo(...)` proved the previous scan had a hole.

**Phase 1e delivered (frontend sink):**
- `app/utils/logger.ts`: JSON records, level gating (production default
  `warn`), deny-list redaction with camelCase stems, 200-char truncation, and
  `session_id`/`turn_id` stamped on every record.
- All 51 `console.*` call sites migrated to `debug`/`info`/`warn`/`error` with
  catalog event names; interpolated strings became structured fields.
- `debugLog` delegates to the sink, so its gating and redaction are central.
- `setSession`/`setTurn` are wired at the status frame and at turn start.
- The policy scanner now also covers the frontend sink helpers; a planted leak
  through `debug(...)` proved the frontend scan had the same hole as the
  backend one, and a type-guard false positive (`typeof msg.message`) was
  fixed in the scanner rather than by weakening the call site.

**Phase 1 complete.** Browser → backend → provider records now share
`session_id` and `turn_id`, and all three paths apply the same redaction
policy.

**Phase 1a delivered:**
- `session.NewSession` mints a ULID (`internal/session/id.go`): 48-bit
  millisecond prefix + 80 bits of entropy, monotonic within a millisecond so
  ids sort in creation order without a timestamp join. No external dependency.
- `Session.sendStatus` attaches the id to lifecycle frames only; audio frames
  stay lean (verified by `TestAudioFramesDoNotCarrySessionID`).
- All five status sites use `sendStatus`; the browser stores `msg.session_id`
  and prefixes every `debugLog` line with `session=<id>`.
- The browser now renders errors from `ERROR_MESSAGES` keyed on `code`, with a
  fallback that rejects prose containing `=` or `:` (embedded metadata) or
  longer than 140 chars.

**Acceptance (partial):** one console line and one server line for the same
session share `session_id`. The `turn_id` half still needs the wire change.

### Phase 2 — Error taxonomy (1 PR) — 🟡 PARTIAL

1. ⬜ Sentinels for §4.1 classes; wrap at boundaries.
2. ✅ Retry policy as data with jitter (§ERR-10/12).
3. ✅ Panic boundaries on all long-lived goroutines (§ERR-7).
4. ✅ Log-once discipline; delete duplicate `error` records.

**Phase 2a delivered (panic boundaries + jitter):**
- `Session.safeGo(where, body, cleanup)` recovers, logs `session.panic` with a
  stack, and always runs cleanup. Wired into `reconnectLoop` and the GoAway
  resume goroutine; `Session.Start` and `Client.readLoop` carry their own
  deferred boundary.
- Panic values are scrubbed with `obs.RedactSecrets` before logging: a
  free-form panic string has no key for the deny-list to match.
- `jitter(base, seed)` adds 0–50% to every reconnect wait, including the first,
  so clients that lost the same provider connection no longer retry in
  lockstep. Never returns below `base`.
- Tests trigger real panics and assert the process survives, the stack is
  recorded, cleanup runs, and credentials are scrubbed.

**Phase 2b delivered (log-once + retry policy):**
- One failure produced up to three records: the client's read/api log, the
  session's `OnError` log, and `sendClientError`. The client now logs frame
  detail at `debug` with `disposition="delegated"`; the session owns the single
  outcome record (ERR-4).
- `handleTransportError` and `handleApiError` are extracted from the callback
  closures so the record count is testable. A reconnectable drop is a `warn`;
  an unrecoverable one is the single `error`.
- `sendClientError` records through the injected sink, so the error record
  carries `session_id` and passes through redaction.
- `ReconnectPolicy` replaces the inline backoff slice: delays are data,
  `MaxAttempts` derives from them, `DelayFor` jitters and clamps.

**Acceptance (met):** an induced provider error produces exactly one `error`
record with `event`, `code`, `err` and `session_id`; a panic in any long-lived
goroutine is contained to that session. Sentinels (ERR-9) remain.

### Phase 3 — Metrics (1–2 PRs) — 🟡 PARTIAL

1. ✅ `internal/obs/metrics.go` with a noop + Prometheus text exposition.
2. ✅ The five signals in §6.2.
3. ✅ `/metrics` served; SLO targets defined in OBS-11. Dashboard waits on
   monitoring infrastructure (no target chosen yet).

**Phase 3a delivered (metrics):**
- Hand-rolled Prometheus exposition in `internal/obs` rather than
  `client_golang`: the repo has two dependencies, and DEC-6 requires a
  vendor-free interface, so the implementation can be swapped in one file.
- Counter, gauge and histogram with cumulative buckets, `_sum`, `_count`,
  label escaping, deterministic (sorted) output, and a `NoopRegistry`.
- `ZifloMetrics` registers the OBS-5 set:
  `ziflo_sessions_active`, `ziflo_sessions_opened_total`,
  `ziflo_session_duration_seconds`, `ziflo_turn_latency_seconds`,
  `ziflo_turn_started_total`, `ziflo_turn_completed_total`,
  `ziflo_turn_suppressed_total`, `ziflo_gemini_reconnects_total`,
  `ziflo_gemini_errors_total`, `ziflo_audio_chunks_dropped_total`.
- Cardinality is bounded by construction (OBS-3): the drop-reason label is a
  closed set and unknown reasons fold into `other`.
- `/metrics` mounted on the main server, `text/plain; version=0.0.4`.
- Session lifecycle wired: opened/closed, duration histogram, turn started,
  turn completed, turn suppressed, and `activityEnd -> first audio` latency.

**Acceptance (met):** metrics are scrapeable, turn latency is measured, and
the SLO targets are fixed and tied to specific metric names. The dashboard is
the only remaining item, and it requires a monitoring backend this project
does not have yet.

> **Deployment note:** `/metrics` is unauthenticated. Mount it behind a
> network policy or an internal-only listener before exposing the service.

#### Metrics are not protected by user auth

Three different things are routinely conflated once auth lands. Keep them
separate:

| Concern | Consumer | Correct protection |
| --- | --- | --- |
| `/metrics` | Prometheus scraper (a machine) | Network policy, separate port, or mTLS. **Not** user auth — a scraper has no cookie and no role. |
| Dashboards | Humans (ops) | Grafana/query layer in front of Prometheus. It does **not** hit `/metrics`. |
| Per-user admin views | Humans (admin role) | A separate authenticated admin API. Not a metrics concern. |

**Adding user auth and an admin role does not secure `/metrics`.** Requiring a
login there would simply break the scraper. The correct move at deploy time is
a network boundary, independent of any auth work.

If per-tenant service quality matters later, add a bounded label (e.g.
`plan="free"`) to the existing histograms; do not expose per-user series
(OBS-3 forbids it).

### Phase 4 — Diagnostics product (1 PR)

1. `cmd/diagnose` becomes a thin wrapper over a structured probe.
2. Debug-bundle export (§DIA-5).

**Acceptance:** a support ticket can be opened with a bundle that reproduces
the timeline without asking the user to retry.

---

## Appendix A — Event catalog

| Event | Level | Required fields |
| --- | --- | --- |
| `ws.client_connected` | info | `session_id`, `remote`, `lang`, `level`, `voice`, `persona`, `topic_len` |
| `ws.origin_rejected` | warn | `origin`, `session_id` |
| `ws.upgrade_failed` | warn | `err` |
| `config.default_origins` | warn | `origins_count` |
| `config.missing_key` | warn | — |
| `config.not_ready` | warn | `reason` |
| `session.opened` | info | `session_id` |
| `session.closed` | info | `session_id`, `reason`, `duration_ms`, `turns` |
| `session.max_lifetime` | info | `session_id`, `duration_ms` |
| `session.fatal` | error | `session_id`, `err`, `code` |
| `turn.activity_start` | info | `session_id`, `turn_id`, `source` |
| `turn.activity_end` | info | `session_id`, `turn_id`, `held_ms`, `chunks` |
| `turn.cancelled` | info | `session_id`, `turn_id`, `held_ms`, `reason` |
| `turn.reply_suppressed` | debug | `turn_id`, `kind`, `age_ms`, `reason` |
| `turn.suppression_expired` | warn | `turn_id`, `age_ms`, `reason` |
| `turn.ignored` | debug | `turn_id`, `action`, `reason` |
| `turn.transcript_received` | debug | `turn_id`, `speaker`, `chars`, `delta_ms` |
| `gemini.setup_complete` | info | `session_id`, `resumed`, `latency_ms` |
| `gemini.goaway` | warn | `session_id`, `time_left` |
| `gemini.reconnect_attempt` | warn | `session_id`, `gen`, `attempt`, `delay_ms`, `err` |
| `gemini.reconnected` | info | `session_id`, `gen`, `attempt`, `gap_ms` |
| `gemini.reconnect_exhausted` | error | `session_id`, `attempts` |
| `gemini.resume_stored` | debug | `session_id`, `handle_len` |
| `gemini.api_error` | error | `session_id`, `code`, `status`, `retryable` |
| `gemini.correction_filtered` | debug | `turn_id`, `kept`, `dropped`, `reason` |
| `client.audio_chunk_dropped` | debug | `turn_id`, `reason`, `count` |

## Appendix B — Field dictionary

| Field | Type | Notes |
| --- | --- | --- |
| `session_id` | string(26) | ULID/UUIDv7, no PII |
| `turn_id` | uint | Client-minted, echoed; monotonic per session |
| `trace_id`, `span_id` | hex | W3C |
| `event` | string | Appendix A |
| `level` | enum | §LOG-4 |
| `msg` | string | ≤200 chars, no payload |
| `err.type` | string | Go type / JS name |
| `err.message` | string | redacted, ≤200 |
| `err.code` | string | provider code or internal code |
| `err.retryable` | bool | |
| `disposition` | enum | `retrying`\|`fatal`\|`ignored`\|`suppressed` |
| `held_ms`, `delta_ms`, `gap_ms`, `age_ms` | int | durations, monotonic-derived |
| `chars`, `bytes`, `chunks`, `count` | int | projections replacing payloads |
| `reason` | enum | closed set per event |
| `gen` | int | reconnect generation |
| `attempt` | int | 1-based |

## Appendix C — Denied keys (sink deny-list)

`text`, `transcript`, `original`, `corrected`, `corrected_full`, `rule`,
`why_wrong`, `audio`, `data`, `payload`, `base64`, `api_key`, `key`,
`authorization`, `token`, `handle`, `prompt`, `system_instruction`,
`inline_data`, `message_text`.

> `message` is **not** denied (it carries human `msg`), but `Message` in the
> wire `ServerMessage` carrying a transcript MUST be projected before logging.
> Encode this by never passing wire structs to the logger — pass projections.

---

## Appendix D — Worked example: one turn, three layers

```jsonc
// browser
{"ts":"2026-11-01T10:00:00.120Z","level":"debug","event":"turn.activity_start","session_id":"01JABC","turn_id":7,"source":"ptt_press"}

// backend
{"ts":"2026-11-01T10:00:00.135Z","level":"info","event":"turn.activity_start","service":"ziflo-backend","session_id":"01JABC","turn_id":7,"source":"ptt_press"}
{"ts":"2026-11-01T10:00:02.401Z","level":"info","event":"turn.activity_end","service":"ziflo-backend","session_id":"01JABC","turn_id":7,"held_ms":2266,"chunks":28}
{"ts":"2026-11-01T10:00:03.910Z","level":"debug","event":"turn.transcript_received","service":"ziflo-backend","session_id":"01JABC","turn_id":7,"speaker":"user","chars":41,"delta_ms":1509}

// browser
{"ts":"2026-11-01T10:00:04.020Z","level":"debug","event":"turn.first_audio","session_id":"01JABC","turn_id":7,"latency_ms":1619}
```

Every line joins on `session_id` + `turn_id`; no transcript text appears; the
latency is computable from the pair without reading prose.

---

## Appendix E — ADRs

Decided entries record the date and the rationale. Open entries are questions
that need an answer before the related work ships.

1. **ADR-1 — DECIDED (2026-11-01):** Prometheus **pull/scrape** in text format
   on the existing HTTP server, hand-rolled in `internal/obs` rather than
   `client_golang`. Rationale: one process, two dependencies, and DEC-6 wants a
   vendor-free interface — swapping to `client_golang` or OTLP later touches one
   file. Exposure: same port today (localhost only); **before any public
   deploy** move it to an internal listener or a network policy. Revisit if a
   collector appears.
2. **ADR-2 — DECIDED (2026-11-01):** ULID, implemented in
   `internal/session/id.go` (48-bit ms prefix + 80 bits entropy, monotonic
   within a millisecond). No external library was needed.
3. **ADR-3** — Frontend log shipping: console-only vs. beacon to a collector
   endpoint. Beaconing introduces a PII path and needs its own redaction review.
4. **ADR-4** — Dynamic log level endpoint: is it needed before multi-tenant?
5. **ADR-5** — Provider-frame capture for postmortems: store redacted frames
   for N minutes in a ring buffer, or forbid entirely?
