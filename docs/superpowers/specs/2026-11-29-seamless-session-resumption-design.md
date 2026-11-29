# Seamless Backend-Owned Gemini Live Session Resumption

**Date:** 2026-11-29  
**Status:** Draft (pending approval)  
**Scope:** Backend (`internal/gemini`, `internal/session`, `cmd/server`) + minimal WS close-intent signal in `app/composables/useLiveSession.ts`

## Intent & Why

When a Gemini Live session disconnects due to provider inactivity (`close 1008`, ~2 minutes), server maintenance (`GoAway`), the 15-minute uncompressed audio limit, or a transient browser WebSocket drop, the learner should never see a "Resume / Continue Session" state or button in the web view. From the user's perspective, the conversation simply stays ready and continues normally whenever they speak or type next.

Today, several gaps break this experience:
1. `resumeHandle` lives only in memory on `session.Session`; when `Session.Close()` runs (browser WS drop, reload, timeout), the handle is lost and any reconnect dials Gemini with `""` and triggers a fresh kickoff greeting.
2. On `1008` inactivity closes, `session.go` sends `status: "reconnecting"` to the browser every ~2 minutes, flashing `"Reconnecting…"` in the UI while the user is merely idle, and drops any `turn_start`/audio arriving during the 1.5–2s reconnect window because `s.geminiClient` still points to the closed socket until handshake completes.
3. `gemini.SetupConfig` does not enable `contextWindowCompression`, leaving audio-only sessions exposed to Gemini Live's 15-minute ceiling.
4. `reconnectLoop` retries a failing/expired `resumeHandle` up to 5 times with the same token and then tears down the call (`reconnect_exhausted`) instead of falling back cleanly.

## Goals, Non-Goals, Anti-Goals

### Goals
- Keep the web view completely free of "resume / continue session" UI states or buttons; routine provider inactivity/GoAway swaps produce zero `"Reconnecting…"` flicker.
- Enable `contextWindowCompression` (`slidingWindow`) in Gemini Live setup to remove the 15-minute audio-only hard cap.
- Put idle `1008` inactivity closes into a silent backend **standby** state and lazily resume with `resumeHandle` (buffering initial user frames until `setupComplete`) when the user next speaks or types.
- Swap `GoAway` connections atomically in the background (dial -> `setupComplete` -> swap `s.geminiClient` -> close old silently) without emitting `status: "reconnecting"`.
- Persist the latest `resumeHandle` per authenticated `userID` + session settings fingerprint on the backend (TTL 2 hours) so transient browser WS reconnects resume the existing Gemini context and skip the kickoff greeting.
- Clear the stored handle only on explicit user end/reset (`session_end` signal from `endCall()`) or account deletion/settings mismatch.
- Fall back once to a fresh Gemini dial (`resumeHandle = ""`) if a resume token is rejected by the provider rather than exhausting retries with a dead token.

### Non-Goals
- Adding a UI "session history" / "resume past call" drawer or persisting chat transcripts across full browser reloads.
- Altering cost controls, per-user daily caps, `MaxCallSeconds`, `MaxSessionMins`, or `LiveRegistry` single-call-per-user enforcement.
- Changing `report_learning_feedback` or v2 enhancement contracts.

### Anti-Goals
- Emitting `status: "reconnecting"` to the browser during silent standby or routine `GoAway` swaps.
- Dropping a learner's opening speech chunks / `turn_start` / `text_chunk` while a lazy provider reconnect is in flight.
- Exposing `resumeHandle` tokens to the browser or allowing cross-user session resumption.

## Approaches Considered

1. **Approach A — Backend-Owned Silent Resumption (Standby + Lazy Buffered Reconnect + Per-User Store) [Selected]**
   - Idle `1008` closes transition the provider leg into silent `standby` (no UI status change, no background 2-minute churn).
   - User's next `turn_start`/audio/`text_chunk` triggers a coalesced lazy dial with `resumeHandle`, buffering frames until `setupComplete` and flushing in order.
   - `GoAway` performs a silent atomic swap after `setupComplete`.
   - Backend stores `{handle, fingerprint, expiresAt}` per `userID` (TTL 2h) so browser WS drops auto-resume seamlessly.
   - **Trade-off:** Requires a bounded per-session pre-setup input buffer and a small per-user handle store in `cmd/server`, but yields the cleanest UI/UX and avoids unnecessary Gemini socket churn while idle.

2. **Approach B — Proactive Keep-Warm Loop Without Standby/Buffer**
   - Backend silently reconnects before every ~2m inactivity timeout even while idle and swaps atomically.
   - **Trade-off:** Simpler input path (no buffering when warm), but continuously churns Gemini connections every <2m on idle tabs and still drops input if an unexpected close hits before the scheduled swap.

3. **Approach C — Frontend-Initiated Lazy Reconnect on Next Input**
   - Keep `InputBar` active after close and have the browser open a new `/ws/live` on next mic press.
   - **Trade-off:** Opening AudioWorklet + WebSocket on speech onset drops/delays the user's first words and leaks session lifecycle complexity into the UI.

## Design Details

### 1. Context Window Compression (`backend/internal/gemini`)
- Add `ContextWindowCompression *ContextWindowCompressionConfig` (`json:"contextWindowCompression,omitempty"`) to `SetupConfig` in `types.go`, with `SlidingWindow *SlidingWindowConfig` (`json:"slidingWindow,omitempty"`).
- Populate `ContextWindowCompression: &ContextWindowCompressionConfig{SlidingWindow: &SlidingWindowConfig{}}` in `Client.buildSetupMessage` so Gemini Live enables default sliding-window compression on all sessions.

### 2. Silent Standby, Buffered Lazy Resume & Atomic Swap (`backend/internal/session`)
- **Provider connection states** (protected by `geminiMu`):
  - `providerActive`: live Gemini socket ready after `setupComplete`.
  - `providerStandby`: Gemini closed due to inactivity while no user turn is active and a `resumeHandle` exists; `s.geminiClient` is `nil`.
  - `providerDialing`: a lazy or GoAway reconnect is currently dialing/awaiting `setupComplete`.
- **Handling `1008` inactivity vs unexpected errors:**
  - Add a classifier helper (e.g., `gemini.IsInactivityClose(err)` matching close code `1008` + `"inactivity"` or equivalent close reason) in `provider_error.go`.
  - When `OnClose` fires while `s` is not closed, credentials are not rejected, and the last close was an inactivity close with a non-empty `resumeHandle` and no user activity currently open: enter `providerStandby`, set `s.geminiClient = nil`, and **return without sending `status: "reconnecting"` or sleeping in `reconnectLoop`**.
  - On `handleTransportError`: when an inactivity close occurs with a `resumeHandle`, log at `Info`/`Warn` (`disposition: "standby"`) and do not notify the browser.
- **Lazy reconnect + bounded input buffer (`pendingInput`):**
  - When `turn_start`, binary audio, `turn_complete`, `turn_cancel`, or `text_chunk` arrives while in `providerStandby` or `providerDialing`:
    - Enqueue the action/frame in a bounded per-session buffer (e.g. cap buffered PCM chunks at 128 chunks / ~10s of 80ms audio; drop oldest/warn if exceeded so memory stays bounded).
    - Trigger at most one coalesced `resumeFromStandby()` goroutine (guarded by `reconnectGen` / `providerDialing`).
    - When `OnSetupComplete` runs on the new client: atomically install `s.geminiClient`, mark `providerActive`, and flush the buffered frames (`activityStart` -> PCM chunks -> `activityEnd` / `text_chunk`) in exact arrival order before releasing `pendingInput` for live forwarding.
  - Note: on `OnSetupComplete` during standby resume or `GoAway` swap, log `Gemini re-setup complete` server-side, **skip kickoff greeting**, and **do not** emit `status: "reconnecting"`; only emit `status: "listening"` if the client was explicitly told `"connecting"` or `"reconnecting"` (initial connect or mid-turn unexpected drop recovery).
- **Silent atomic swap on `GoAway`:**
  - In `OnGoAway`, do **not** call `s.sendStatus("reconnecting", ...)`. Dial the replacement client with `resumeHandle` in the background, wait until its `OnSetupComplete` succeeds (or perform swap after dial/setup), then swap `s.geminiClient`, close the old client silently, and skip greeting. If the proactive dial fails, fall back to standby/reconnectLoop.
- **Resume handle rejection fallback:**
  - If dialing/reconnecting with `resumeHandle` fails (e.g. handle expired/invalid after >2h or provider rejects it), clear the stale `resumeHandle` and retry **once** with `resumeHandle = ""` (still skipping kickoff greeting if `firstSetupDone` is already `true` so Kai doesn't restart from scratch mid-chat) before escalating to `reconnect_exhausted`.

### 3. Cross-WS Per-User Resume Store (`backend/cmd/server`)
- Add `ResumeStore` (thread-safe in-memory map on `appDeps`, keyed by `userID uuid.UUID`, TTL = `2 * time.Hour` matching Gemini's token lifetime):
  - Entry: `{Handle string, Fingerprint string, ExpiresAt time.Time}`.
  - `Fingerprint`: canonical hash/key of `(lang, level, voice, persona, topic)` so changing language/persona/topic starts a fresh session instead of resuming an unrelated conversation.
- **Scoping to in-tab auto-reconnects (`?resume=1`):**
  - Only automatic in-tab WS reconnects (`startCall(undefined, { reconnect: true })`) pass `?resume=1` on `/ws/live`.
  - Any fresh call (without `resume=1` — Welcome screen Start, Practice These Again, or post-reload Start) explicitly clears `d.resumeStore.Delete(userID)` and dials Gemini with `""` and the normal kickoff greeting. No extra REST endpoint is needed if `endCall()` runs while `ws` is already closed.
- **Wiring in `handleWSLive` (`ws_gate.go`):**
  - When `resume=1` is present, look up `d.resumeStore.Get(userID, fingerprint)`. If present, pass it via `sess.SetInitialResumeHandle(handle)` (which pre-populates `s.resumeHandle` and marks `s.firstSetupDone = true` so `OnSetupComplete` skips the kickoff greeting and `Start` dials Gemini with `handle` directly).
  - Wire `sess.SetOnResumeUpdate(func(h string) { d.resumeStore.Put(userID, fingerprint, h) })` so every `SessionResumptionUpdate` updates the per-user store.
  - Clear `d.resumeStore.Delete(userID)` on explicit `session_end`, on terminal server endings (`session_max_lifetime`, `quota_exceeded`, `credentialsRejected`), and in `CloseByUser` / account deletion / logout hooks.
  - Note on `Start()` initial dial fallback: if initial dial with a stored `resumeHandle` fails (e.g., provider expired it early), `Start()` clears the stored handle and retries once with `""` (skipping greeting only when `resume=1` / `firstSetupDone` is true); only if that also fails does `Start()` return an error so `refundOnce` refunds the call.

### 4. Minimal Frontend Alignment (`app/composables/useLiveSession.ts`)
- **No UI changes:** No new resume state, banner, or button.
- **Reconnect marker:** In `startCall(topic, opts)`, when `opts?.reconnect === true`, append `resume=1` to the `/ws/live` URL `URLSearchParams`.
- **Explicit end signal:** In `endCall()` (invoked by Hang Up, Reset, Logout, unmount), send `{"type":"session_end"}` over `ws` (if `readyState === WebSocket.OPEN`) right before `sock.close()`, so the backend clears `ResumeStore` immediately on intentional ends.
- **Barge-in `turn_complete` ID fix (observed in log):** Reset `lastTurnCompleteId = null` inside `sendTurnStart` (alongside `turnSeq++`) so a `turn_complete` from an interrupted previous turn arriving after `turnSeq` incremented cannot cause the new turn's `turn_complete` to be dropped as a duplicate.

## What Is Left to the Implementation Plan
- Exact mutex/channel ordering between `pendingInput` flush and the browser read loop so live chunks cannot overtake buffered chunks during the `standby -> active` transition.
- Unit tests covering: `contextWindowCompression` wire JSON, `1008` standby + buffered lazy resume + flush ordering, `GoAway` silent swap without `reconnecting` status, stale handle single-fallback, `ResumeStore` TTL/fingerprint/explicit-end clearing, and `lastTurnCompleteId` reset on `sendTurnStart`.
