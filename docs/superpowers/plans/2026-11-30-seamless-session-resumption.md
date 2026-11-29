# Seamless Backend-Owned Gemini Live Session Resumption Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make Gemini Live session resumption completely backend-owned and invisible to the web view so provider inactivity closes (`1008`), `GoAway` resets, 15-minute audio limits, and transient browser WS reconnects continue the conversation naturally without any "Resume/Continue" UI state.

**Architecture:** Enable `contextWindowCompression.slidingWindow` in Gemini setup, move idle `1008` closes into a silent backend standby state with a bounded FIFO input buffer for lazy reconnect on the user's next turn, perform silent atomic swaps on `GoAway`, and store per-user resume handles (TTL 2h, fingerprint-scoped) in `cmd/server` strictly for in-tab WS auto-reconnects (`?resume=1`) while clearing them on explicit ends (`session_end`), fresh calls, and terminal server closes.

**Tech Stack:** Go (`net/http`, `gorilla/websocket`, `sync`), Nuxt 3 / TypeScript (`app/composables/useLiveSession.ts`), Go `testing`, Node `node:test`.

**Spec:** `docs/superpowers/specs/2026-11-29-seamless-session-resumption-design.md`

## Global Constraints

- Zero UI "resume / continue session" states, banners, or buttons in the web view.
- Never emit `status: "reconnecting"` to the browser for routine `1008` inactivity standby or `GoAway` swaps.
- Never drop opening user `turn_start` / audio chunks / `text_chunk` while a lazy provider reconnect is dialing (cap buffered audio at 128 chunks).
- Cross-WS `ResumeStore` is strictly keyed by authenticated `userID` + `(lang, level, voice, persona, topic)` fingerprint with a 2-hour TTL, used only when `?resume=1` is present; fresh calls without `?resume=1` clear any stored handle.
- Preserve all cost-control invariants (`LiveRegistry.Reserve`, `admitCall`, `wsHeartbeatLoop`, `wsWarnOnce`, `MaxSessionMins`) and never log raw audio, user transcripts, API keys, or resume handles.

## Review Focus

1. **Inactivity close while a user turn IS open (`activityOpen == true`):** Must not enter silent standby (which expects no active turn); must enter the buffered reconnect path and reset local activity state cleanly.
2. **Stale/rejected `resumeHandle` on lazy dial or initial `?resume=1` dial:** Must clear the stale handle and retry once with `""` (skipping kickoff greeting when `firstSetupDone` is true) instead of retrying a dead token 5 times and dropping the call.
3. **Concurrent `pendingInput` flush vs live browser frames:** Live audio/text arriving while `resumeFromStandby()` is flushing buffered frames must serialize behind the flush so `activityStart -> buffered chunks -> live chunks -> activityEnd` never reorder.
4. **Slow/stalled provider handshake during buffered input:** Binary audio chunks above the 128-chunk cap must drop oldest audio safely without losing `turn_start` / `turn_complete` / `turn_cancel` control ordering or leaking memory.
5. **Barge-in `turn_complete` race (`lastTurnCompleteId`):** A `turn_complete` from an interrupted previous turn arriving after `sendTurnStart` bumped `turnSeq` must not suppress the new turn's `turn_complete` as a duplicate.

---

## File Structure

- Modify: `backend/internal/gemini/types.go` — add `ContextWindowCompressionConfig` & `SlidingWindowConfig` on `SetupConfig`.
- Modify: `backend/internal/gemini/client.go` — populate `ContextWindowCompression` in `buildSetupMessage`.
- Modify: `backend/internal/gemini/provider_error.go` — add `IsInactivityClose(err error) bool`.
- Modify: `backend/internal/gemini/client_test.go`, `backend/internal/gemini/provider_error_test.go` — unit tests for setup JSON & inactivity classifier.
- Create: `backend/internal/session/resumption.go` — `providerClient` interface, `providerState` (`providerActive` / `providerStandby` / `providerDialing`), bounded `pendingInput` buffer + ordered flush, `resumeFromStandby()`, silent atomic `GoAway` swap, and single fresh-dial fallback.
- Modify: `backend/internal/session/session.go` — wire `providerClient`, `dialProvider`, standby/buffer hooks in `Start()`, `handleClientMessage()`, `OnClose`, `OnGoAway`, `OnSetupComplete`, `session_end`, and setters (`SetInitialResumeHandle`, `SetOnResumeUpdate`, `SetOnExplicitEnd`, `SetOnTerminalClose`).
- Create: `backend/internal/session/resumption_test.go` — offline deterministic tests for standby, FIFO flush, bounded buffer cap, `GoAway` silent swap, active-turn `1008`, stale handle fallback, and `session_end`.
- Create: `backend/cmd/server/resume_store.go` — thread-safe in-memory `ResumeStore` (2h TTL + settings fingerprint).
- Create: `backend/cmd/server/resume_store_test.go` — unit tests for TTL, fingerprint mismatch, Put/Get/Delete.
- Modify: `backend/cmd/server/http.go`, `backend/cmd/server/main.go`, `backend/cmd/server/me_http.go`, `backend/cmd/server/ws_gate.go` — wire `resumeStore` into `appDeps`, `handleWSLive` (`?resume=1`), terminal closes, `CloseByUser` / account deletion.
- Modify: `backend/cmd/server/ws_gate_test.go` — integration tests for `?resume=1`, fresh connect clearing store, `session_end`, and `quota_exceeded` clearing store.
- Modify: `app/composables/useLiveSession.ts` — send `resume=1` when `reconnecting`, send `{"type":"session_end"}` in `endCall()`, reset `lastTurnCompleteId = null` in `sendTurnStart()`.
- Modify: `tests/ws-reconnect.test.mjs`, `tests/live-session-reducer.test.mjs` — pin `?resume=1`, `session_end`, and post-barge-in `turn_complete`.

---

### Task 1: Context Window Compression & Inactivity Close Classifier (`backend/internal/gemini`)

**Files:**
- Modify: `backend/internal/gemini/types.go:13-75`
- Modify: `backend/internal/gemini/client.go:364-385`
- Modify: `backend/internal/gemini/provider_error.go:135-150`
- Test: `backend/internal/gemini/client_test.go`, `backend/internal/gemini/provider_error_test.go`

**Interfaces:**
- Produces: `SetupConfig.ContextWindowCompression *ContextWindowCompressionConfig`, `ContextWindowCompressionConfig{SlidingWindow *SlidingWindowConfig}`, `gemini.IsInactivityClose(err error) bool`.

- [ ] **Step 1: Write failing tests for setup compression JSON and inactivity close detection**

In `backend/internal/gemini/client_test.go` (importing `"encoding/json"`):
```go
func TestBuildSetupMessageIncludesContextWindowCompression(t *testing.T) {
	client := NewClient("dummy-key", "models/gemini-3.8-live", "Aoede", ClientCallbacks{})
	msg := client.buildSetupMessage("English", "Intermediate", "", "Kai", "handle-123", "travel")
	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("marshal setup: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal setup: %v", err)
	}
	setup, ok := decoded["setup"].(map[string]any)
	if !ok {
		t.Fatalf("missing setup object in %s", raw)
	}
	cwc, ok := setup["contextWindowCompression"].(map[string]any)
	if !ok {
		t.Fatalf("missing contextWindowCompression in %s", raw)
	}
	if _, ok := cwc["slidingWindow"].(map[string]any); !ok {
		t.Fatalf("missing slidingWindow in %v", cwc)
	}
}
```

In `backend/internal/gemini/provider_error_test.go`:
```go
func TestIsInactivityClose(t *testing.T) {
	if !IsInactivityClose(errors.New("websocket: close 1008 (policy violation): Session closed due to client inactivity.")) {
		t.Fatal("expected 1008 inactivity close to return true")
	}
	if IsInactivityClose(errors.New("websocket: close 1007 (invalid payload data): API key not valid.")) {
		t.Fatal("1007 invalid key must not classify as inactivity")
	}
	if IsInactivityClose(errors.New("websocket: close 1008 (policy violation): Requested entity was not found.")) {
		t.Fatal("non-inactivity 1008 must not classify as inactivity")
	}
	if IsInactivityClose(nil) {
		t.Fatal("nil error must return false")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd backend && go test ./internal/gemini -run "TestBuildSetupMessageIncludesContextWindowCompression|TestIsInactivityClose"`
Expected: FAIL (undefined `IsInactivityClose` / missing `contextWindowCompression`).

- [ ] **Step 3: Implement `ContextWindowCompressionConfig` in `types.go`, `buildSetupMessage` in `client.go`, and `IsInactivityClose` in `provider_error.go`**

- In `backend/internal/gemini/types.go`: add `SlidingWindowConfig` (`struct{}`), `ContextWindowCompressionConfig` (`SlidingWindow *SlidingWindowConfig` with `json:"slidingWindow,omitempty"`), and `ContextWindowCompression *ContextWindowCompressionConfig` (`json:"contextWindowCompression,omitempty"`) on `SetupConfig`.
- In `backend/internal/gemini/client.go`: set `ContextWindowCompression: &ContextWindowCompressionConfig{SlidingWindow: &SlidingWindowConfig{}}` inside `buildSetupMessage`.
- In `backend/internal/gemini/provider_error.go`: implement `IsInactivityClose(err error) bool` returning `true` when `err != nil`, `strings.Contains(lower, "1008")`, and `strings.Contains(lower, "inactivity")`.

- [ ] **Step 4: Run tests to verify pass**

Run: `cd backend && go test ./internal/gemini`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/internal/gemini/types.go backend/internal/gemini/client.go backend/internal/gemini/provider_error.go backend/internal/gemini/client_test.go backend/internal/gemini/provider_error_test.go
git commit -m "feat(gemini): enable contextWindowCompression and inactivity close classifier"
```

---

### Task 2: Provider Standby, Bounded Input Buffer, Lazy Resume & Silent `GoAway` Swap (`backend/internal/session`)

**Files:**
- Create: `backend/internal/session/resumption.go`
- Modify: `backend/internal/session/session.go`
- Create: `backend/internal/session/resumption_test.go`

**Interfaces:**
- Consumes: `gemini.IsInactivityClose(err error) bool` (Task 1).
- Produces:
  - `type providerClient interface` (implemented by `*gemini.Client`): `SendAudioChunkBytes([]byte) error`, `SendRealtimeText(string) error`, `SendActivityStart() error`, `SendActivityEnd() error`, `Close()`, `CloseSilently()`.
  - `func (s *Session) SetInitialResumeHandle(handle string)`
  - `func (s *Session) SetOnResumeUpdate(fn func(string))`
  - `func (s *Session) SetOnExplicitEnd(fn func())`
  - `func (s *Session) SetOnTerminalClose(fn func())`
  - Client message `"session_end"` handled in `handleClientMessage` (calls `onExplicitEnd` and closes session).

- [ ] **Step 1: Write offline tests in `backend/internal/session/resumption_test.go`**

Create `backend/internal/session/resumption_test.go` with a fake `providerClient` (`fakeProviderClient`) and `s.dialProvider` stub covering all 6 scenarios (including Review Focus items 1–4):
1. `TestInactivityCloseEntersStandbySilently`: When `OnError(1008 inactivity)` + `OnClose()` fire while `resumeHandle = "tok-1"` and `activityOpen == false`, no `"reconnecting"` status frame is sent to the browser, `dialProvider` is not called while idle, and `providerState` becomes `providerStandby`.
2. `TestStandbyBuffersTurnAndFlushesInOrder`: While in `providerStandby`, sending `turn_start` (`turnID=2`), 3 binary audio chunks, and `turn_complete` triggers exactly 1 `dialProvider(..., "tok-1")` call, emits zero `"reconnecting"` frames, and once `OnSetupComplete()` runs, flushes `activityStart`, the 3 audio chunks, and `activityEnd` in exact FIFO order without losing the opening chunks.
3. `TestStandbyBufferCapsAudioAndPreservesControl`: Sending 140 audio chunks while `providerDialing` (cap `maxPendingAudioChunks = 128`) drops the oldest chunks cleanly, keeps the most recent 128 chunks, and preserves `turn_start` ahead of audio and `turn_complete` after audio.
4. `TestLiveFramesSerializeBehindFlush`: Audio chunks arriving concurrently during `OnSetupComplete` flush never overtake buffered chunks.
5. `TestInactivityCloseWhileTurnOpenDoesNotParkStandby`: If `activityOpen == true` when `1008` inactivity fires, `reconnectLoop` recovers transparently (never parks in standby) and clears stale `activityOpen`.
6. `TestGoAwaySwapsAtomicallyWithoutReconnectingBanner`: `OnGoAway("60s")` dials the replacement client with `resumeHandle`, does NOT emit `status: "reconnecting"`, keeps the old client until replacement `OnSetupComplete` fires, then swaps `s.geminiClient`, closes the old client silently, and skips kickoff greeting.
7. `TestStaleResumeHandleFallsBackOnceToFreshSession`: If `dialProvider(callbacks, "bad-handle")` fails on lazy resume (or initial `?resume=1` start), it clears `resumeHandle` and retries once with `""` (skipping greeting when `firstSetupDone == true`) instead of exhausting 5 attempts with `"bad-handle"`.
8. `TestExplicitSessionEndInvokesCallbackAndCloses`: Sending `{"type":"session_end"}` invokes `onExplicitEnd` exactly once and closes the session.

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd backend && go test ./internal/session -run "TestInactivityClose|TestStandby|TestLiveFramesSerialize|TestGoAwaySwaps|TestStaleResumeHandle|TestExplicitSessionEnd"`
Expected: FAIL (missing `resumption.go` types and methods).

- [ ] **Step 3: Implement `backend/internal/session/resumption.go` and wire into `session.go`**

Design details to implement cleanly in `resumption.go` + `session.go`:
- Define `providerClient` interface and `dialProvider func(gemini.ClientCallbacks, string) (providerClient, error)` on `Session` (defaulting to `connectGeminiAdapter` wrapping `s.connectGemini`).
- Define `providerState` (`providerActive`, `providerStandby`, `providerDialing`) guarded by `geminiMu`, plus `pendingInput` struct (protected by `inputMu` so browser read loop and `flushPendingInput` serialize cleanly):
  - `pendingItem{kind: pendingTurnStart | pendingAudio | pendingTurnEnd | pendingTurnCancel | pendingText, turnID int, audio []byte, text string}`.
  - Helper `enqueuePending(item)`: caps `audioCount` at `maxPendingAudioChunks = 128` by dropping the oldest `pendingAudio` item before appending when `audioCount == 128` (never dropping `pendingTurnStart`, `pendingTurnEnd`, `pendingTurnCancel`, `pendingText`).
- Track `lastCloseInactivity bool` (`geminiMu`) set inside `handleTransportError` when `gemini.IsInactivityClose(err)` is true (and cleared on `OnSetupComplete` / new dial). In `handleTransportError`: if `gemini.IsInactivityClose(err)` and `s.getResumeHandle() != ""`, log `gemini.transport_error` at `Info` with `"disposition", "standby"` (never `sendClientError`).
- In `OnClose`:
  - Check `isActivityOpen()` (`activityOpenMu`) and `lastCloseInactivity` (`geminiMu`) and `handle := s.getResumeHandle()`.
  - If `!s.isSessionClosed() && !s.credentialsRejectedNow() && lastCloseInactivity && handle != "" && !wasActivityOpen`: set `s.geminiClient = nil`, `s.providerState = providerStandby`, `s.resetUserActivity()`, and return (no `reconnectLoop`, no `status: "reconnecting"`).
  - Otherwise, clear `s.geminiClient = nil` immediately (so subsequent frames don't write to a dead socket), transition to `providerDialing`, and start `reconnectLoop(callbacks, gen)` (without emitting `"reconnecting"` until attempt >= 1 or keeping UI silent for transient attempt 0 — wait: per Global Constraints, do not emit `status: "reconnecting"` on routine `GoAway`/standby; only emit `"reconnecting"` in `reconnectLoop` if an unexpected mid-turn failure requires retry `attempt >= 1`, or keep `status: "reconnecting"` only when `reconnectLoop` actually has to retry after first attempt fails).
- Implement `forwardOrBufferTurnStart`, `forwardOrBufferAudio`, `forwardOrBufferTurnEnd`, `forwardOrBufferTurnCancel`, `forwardOrBufferText`:
  - Under `inputMu` + `geminiMu`: if `providerState == providerActive` and `s.geminiClient != nil`, forward directly (holding `inputMu` only for enqueue/check, or serializing writes via `inputMu` during flush so live frames wait until `flushPendingInput` drains the queue and flips `providerState = providerActive`).
  - If `providerState == providerStandby` or `providerDialing`: copy `audio` slice (`append([]byte(nil), message...)`) and enqueue into `pendingInput`; if `providerState == providerStandby`, bump `reconnectGen`, set `providerState = providerDialing`, and launch `s.safeGo("session.standby_resume", func() { s.resumeFromStandby(callbacks, gen) }, nil)`.
- `resumeFromStandby(callbacks, gen)`:
  - Dial with `s.getResumeHandle()`. If dial fails and `handle != ""`, clear `s.clearResumeHandle()` (and `onExplicitEnd`? No, keep session alive; just clear `resumeHandle`), and retry once with `""`.
  - On success: `OnSetupComplete` (or post-dial before exposing `providerActive`!) installs `s.geminiClient`, flushes `pendingInput` in FIFO order under `inputMu`, and sets `providerState = providerActive`.
  - **Crucial ordering:** Install `pendingClient` on the `Session` and flush `pendingInput` **inside `OnSetupComplete`** (before returning `listening` / setting `providerActive`), OR keep `newClient` in a local/pending slot until `OnSetupComplete` fires, then flush `pendingInput` and transition to `providerActive`. Doing the swap + flush in `OnSetupComplete` guarantees both `GoAway` atomic swap AND `standby` resume only send audio/activity after Gemini confirms `setupComplete`!
  - Let's verify: in `OnGoAway`, dial `newClient` in background (do NOT send `status: "reconnecting"`). Pass a per-connection `ClientCallbacks` wrapper (or `isProactive` flag) whose `OnSetupComplete` atomically replaces `s.geminiClient = newClient`, sets `providerState = providerActive`, flushes any buffered input, and calls `old.CloseSilently()` (without greeting and without sending `"reconnecting"`). And if `old` closes before `newClient` finishes `OnSetupComplete`, `reconnectGen` was already bumped so `old`'s `OnClose` is ignored while `newClient` completes!
- In `reconnectLoop`: if `connectGemini(callbacks, handle)` returns an error and `handle != ""`, clear `resumeHandle` and try `""` once before consuming further retries with `""`.
- In `Start()`:
  - When `s.resumeHandle != ""` at initial dial (`SetInitialResumeHandle`), dial with `s.resumeHandle`. If that initial dial fails, clear `s.resumeHandle` and retry once with `""` (keeping `s.firstSetupDone` as set so kickoff greeting is skipped on a resumed reconnect) before returning an error.
  - Only emit `s.sendStatus("listening", ...)` on `OnSetupComplete` if `!silentSwap` (i.e., initial connect or when `"reconnecting"` was actually sent to the browser).
- Handle `"session_end"` in `handleClientMessage`: invoke `s.onExplicitEnd()` (if non-nil) and `s.Close()`.
- On terminal closes (`armLifetimeLimit` timeout, `credentialsRejected` in `OnClose`, `reconnect_exhausted`), invoke `s.onTerminalClose()` (if non-nil) so `ws_gate` clears `ResumeStore`.

- [ ] **Step 4: Run session & gemini tests to verify pass**

Run: `cd backend && go test -race ./internal/gemini ./internal/session`
Expected: PASS with `-race` clean.

- [ ] **Step 5: Commit**

```bash
git add backend/internal/session/resumption.go backend/internal/session/session.go backend/internal/session/resumption_test.go
git commit -m "feat(session): add silent standby, buffered lazy resume, and atomic GoAway swap"
```

---

### Task 3: Cross-WS Per-User `ResumeStore` & Gate Wiring (`backend/cmd/server`)

**Files:**
- Create: `backend/cmd/server/resume_store.go`
- Create: `backend/cmd/server/resume_store_test.go`
- Modify: `backend/cmd/server/http.go:29-71`
- Modify: `backend/cmd/server/main.go:36-82`
- Modify: `backend/cmd/server/me_http.go:255-265`
- Modify: `backend/cmd/server/ws_gate.go:195-292,340-360`
- Modify: `backend/cmd/server/ws_gate_test.go`

**Interfaces:**
- Consumes: `Session.SetInitialResumeHandle`, `Session.SetOnResumeUpdate`, `Session.SetOnExplicitEnd`, `Session.SetOnTerminalClose` (Task 2).
- Produces:
  - `ResumeStore` (`NewResumeStore(ttl time.Duration)`, `Get(userID uuid.UUID, fingerprint string) (string, bool)`, `Put(userID uuid.UUID, fingerprint, handle string)`, `Delete(userID uuid.UUID)`).
  - `sessionFingerprint(lang, level, voice, persona, topic string) string`.
  - Query param `?resume=1` support in `handleWSLive`.

- [ ] **Step 1: Write failing tests in `backend/cmd/server/resume_store_test.go` and `ws_gate_test.go`**

In `backend/cmd/server/resume_store_test.go`:
- `TestResumeStorePutGetAndExpiry`: `Put` then `Get` with matching fingerprint returns handle; advancing clock past TTL (2h) expires and deletes it.
- `TestResumeStoreFingerprintMismatchClears`: `Get` with a different fingerprint (e.g., changed topic or persona) returns `("", false)` and deletes the stale entry.
- `TestResumeStoreDelete`: `Delete(userID)` removes entry.

In `backend/cmd/server/ws_gate_test.go`:
- `TestWSGateResumesStoredHandleOnlyWhenResumeParamSet`: Pre-populate `h.deps.resumeStore.Put(uid, fp, "tok-abc")`. Dial `/ws/live?...&resume=1` -> `dialServe` receives `call.sess` with `resumeHandle == "tok-abc"` and `firstSetupDone == true`. Then dial `/ws/live?...` (without `resume=1`) -> `resumeStore` is cleared and `call.sess` starts fresh (`resumeHandle == ""`, `firstSetupDone == false`).
- `TestWSGateClearsResumeStoreOnQuotaExceededAndCloseByUser`: Verify `heartbeatQuota` and `CloseByUser` / account deletion clear `h.deps.resumeStore`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd backend && go test ./cmd/server -run "TestResumeStore|TestWSGateResumesStoredHandle|TestWSGateClearsResumeStore"`
Expected: FAIL (undefined `ResumeStore` / `resumeStore`).

- [ ] **Step 3: Implement `resume_store.go` and wire into `http.go`, `main.go`, `me_http.go`, `ws_gate.go`**

- `backend/cmd/server/resume_store.go`:
  - `const DefaultResumeTTL = 2 * time.Hour`
  - `ResumeStore` with `sync.Mutex`, `entries map[uuid.UUID]resumeEntry`, `ttl time.Duration`, `now func() time.Time` (for deterministic tests).
  - `sessionFingerprint(lang, level, voice, persona, topic string) string`: hash (`crypto/sha256` hex) of length-prefixed `(lang, level, voice, persona, topic)` after `strings.TrimSpace` normalization (using the exact normalized values from `sess` or query params).
  - On `Get`: lock, delete expired entries lazily; if fingerprint mismatches, delete entry and return `("", false)`; else return `(entry.handle, true)`.
  - On `Put`: skip if `handle == ""`; prune expired if map grows; store `{handle, fingerprint, expiresAt: now().Add(ttl)}`.
- `backend/cmd/server/http.go` & `main.go`:
  - Add `resumeStore *ResumeStore` to `appDeps`, initialized in `newAppDeps` via `NewResumeStore(DefaultResumeTTL)`.
  - In `main.go` (`OnSessionsRevoked` / OAuth link hook) and `me_http.go` (`DELETE /me/account`): clear `d.resumeStore.Delete(userID)` alongside `d.live.CloseByUser(userID)`.
- `backend/cmd/server/ws_gate.go`:
  - Build `fp := sessionFingerprint(...)` from `call.sess`'s normalized targetLang/userLevel/voiceName/personaName/topic (expose a small getter or compute from `r.URL.Query()` using the same normalization, or `call.sess.SettingsFingerprint()`). Exposing `func (s *Session) SettingsFingerprint() string` in `session` guarantees 100% agreement between `Session` and `ws_gate`!
  - If `d.resumeStore != nil`:
    - Check `r.URL.Query().Get("resume") == "1"`.
    - If true and `h, ok := d.resumeStore.Get(userID, fp); ok`, call `call.sess.SetInitialResumeHandle(h)`.
    - If false, call `d.resumeStore.Delete(userID)`.
    - Wire `call.sess.SetOnResumeUpdate(func(h string) { d.resumeStore.Put(userID, fp, h) })`.
    - Wire `clear := func() { d.resumeStore.Delete(userID) }` to both `SetOnExplicitEnd(clear)` and `SetOnTerminalClose(clear)`.
    - Also call `d.resumeStore.Delete(userID)` on `heartbeatQuota` inside `wsHeartbeatLoop`.

- [ ] **Step 4: Run backend server tests to verify pass**

Run: `cd backend && go test -race ./cmd/server ./internal/session ./internal/gemini`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/cmd/server/resume_store.go backend/cmd/server/resume_store_test.go backend/cmd/server/http.go backend/cmd/server/main.go backend/cmd/server/me_http.go backend/cmd/server/ws_gate.go backend/cmd/server/ws_gate_test.go backend/internal/session/session.go
git commit -m "feat(server): add per-user ResumeStore for seamless WS auto-reconnect"
```

---

### Task 4: Frontend Minimal Alignment (`app/composables/useLiveSession.ts`)

**Files:**
- Modify: `app/composables/useLiveSession.ts:1181-1199,1865-1878,2375-2381`
- Modify: `tests/ws-reconnect.test.mjs`
- Modify: `tests/live-session-reducer.test.mjs`

**Interfaces:**
- Consumes: `?resume=1` WS query param and `{"type":"session_end"}` WS client frame (Task 3 / Task 2).
- Produces: no new UI states/exports.

- [ ] **Step 1: Write failing tests in `tests/ws-reconnect.test.mjs` and `tests/live-session-reducer.test.mjs`**

In `tests/ws-reconnect.test.mjs` (or a new test block in `tests/ws-refusal-ui.test.mjs` where `FakeWebSocket` + `useLiveSession` are already wired — check which file mocks `WebSocket`!):
- Assert fresh `startCall()` opens `/ws/live?...` WITHOUT `resume=1`.
- Assert unexpected `ws.onclose` triggers `startCall(undefined, { reconnect: true })` which opens `/ws/live?...&resume=1`.
- Assert `endCall()` sends `{"type":"session_end"}` on the open socket before closing it.

In `tests/live-session-reducer.test.mjs`:
- Add test simulating barge-in turn overlap:
  1. `sendTurnStart` (`turn_id = 1`) -> `turn_complete` (`turn_id = 1`)
  2. Next turn `turn_id = 2` starts (`turn_start`), an interrupted `turn_complete` with `turn_id = 2` arrives before user finishes, then user starts `turn_id = 3` (`turn_start`), and `turn_complete` for `turn_id = 3` (or `turn_id` after `turn_start`) is NOT dropped when a new turn started. Specifically: test `turn_start` (`turnSeq = 6`), interrupted `turn_complete` (`turn_id = 6`), then new `turn_start` (`turnSeq = 7`) -> `turn_complete` (`turn_id = 7`) works, AND when `turn_complete` had `turn_id = 6` during barge-in followed by `turn_id = 6`? Wait: look closely at what happened in the log!
  Let's verify exact sequence from the log (`23:40:35`–`23:40:44`):
  - `23:40:35`: client `sendTurnStart` -> `turnSeq = 6` (`ws.send({type:'turn_start', turn_id:6})`).
  - `23:40:35`: backend got `turn_start` -> `s.turnSeq = 6`. Then `gemini.interrupted` (from turn 5!) arrived, and Gemini sent `turnComplete` for the interrupted turn 5! Backend `handleTurnComplete()` sent `{type:'turn_complete', turn_id: 6}` (because `s.currentTurnID()` was already 6)!
  - Frontend got `{type:'turn_complete', turn_id: 6}` and set `lastTurnCompleteId = 6`!
  - Then `23:40:37`: user finished speaking `turnSeq = 6` -> `sendTurnEnd` (`ws.send({type:'turn_complete', turn_id:6})`).
  - Then `23:40:38`: Gemini finished tool call / `turnComplete` for turn 6 -> backend sent `{type:'turn_complete', turn_id: 6}` -> frontend DROPPED IT because `lastTurnCompleteId === 6`!
  - **WAIT A SECOND!** Resetting `lastTurnCompleteId = null` inside `sendTurnStart` alone would NOT catch `23:40:35` -> `23:40:38` because `sendTurnStart` ran BEFORE `23:40:35` `interrupted`!
  - Instead, look at `useLiveSession.ts` lines 2116-2135 (`case 'interrupted'`) AND `sendTurnEnd` (line 1234):
    - When `case 'interrupted'` arrives OR when `sendTurnEnd` closes the user's turn (`turn_complete` sent to server), clearing `lastTurnCompleteId = null` inside `case 'interrupted'` AND inside `sendTurnEnd` ensures the **upcoming** reply's `turn_complete` for `turnSeq = 6` is NEVER blocked by an earlier `interrupted` turn's `turn_complete`!
    - Also resetting `lastTurnCompleteId = null` in `sendTurnStart` covers the normal start case too.
  - Pin this exact barge-in sequence in `tests/live-session-reducer.test.mjs`!

- [ ] **Step 2: Run frontend tests to verify they fail**

Run: `node --test tests/ws-refusal-ui.test.mjs tests/live-session-reducer.test.mjs`
Expected: FAIL on the new assertions.

- [ ] **Step 3: Implement changes in `app/composables/useLiveSession.ts`**

- In `startCall` (`params` construction around line 1874):
  ```ts
  if (reconnecting) {
    params.set('resume', '1')
  }
  ```
- In `endCall` (around line 2375):
  ```ts
  if (ws) {
    const sock = ws
    ws = null
    if (sock.readyState === WebSocket.OPEN) {
      try { sock.send(JSON.stringify({ type: 'session_end' })) } catch (_) {}
    }
    try { sock.close() } catch (_) {}
  }
  ```
- Clear `lastTurnCompleteId = null` in `sendTurnStart`, `sendTurnEnd`, and `case 'interrupted'`.

- [ ] **Step 4: Run all frontend & backend tests**

Run: `node --test tests/*.test.mjs && cd backend && go test -race ./...`
Expected: ALL PASS.

- [ ] **Step 5: Commit**

```bash
git add app/composables/useLiveSession.ts tests/ws-refusal-ui.test.mjs tests/live-session-reducer.test.mjs
git commit -m "fix(live): signal resume/session_end and avoid dropping post-barge-in turn_complete"
```
