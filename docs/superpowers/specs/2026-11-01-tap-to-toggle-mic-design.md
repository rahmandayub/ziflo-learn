# Design Note — Tap-to-Toggle Mic (Tahap 3)

**Date:** 2026-11-01
**Status:** Approved and implemented (Step 2 complete).
**Scope:** Frontend only. Push-to-talk is preserved as the default. Correction logic
(Tahap 2) is not touched.

## Approved decisions (supersede the proposals below)

| # | Decision |
|---|---|
| 1 | Auto-stop at **4 s** of silence as a named constant, timer reset on every voiced chunk. At **3 s** show a warning state: caption “Still there? Tap to send”, gentle mic ring pulse, reduced-motion respected. Speaking again cancels the warning. |
| 2 | Tap while Kai speaks follows the “Interrupt tutor” toggle. When ignored, show brief feedback (“Kai is speaking. Turn on Interrupt in Settings to talk over Kai”) instead of failing silently. On barge-in, Kai audio stops **before** mic chunks are forwarded. |
| 3 | Cancel paths (8 s never spoke, 2 s over Kai) return to idle with “Didn't catch that. Tap to try again”. **Never** send an empty `turn_complete`. |
| 4 | `track.onended` is not universal — fallbacks are `visibilitychange` and `blur`. Any lost-mic path stops recording and returns to idle; never leaves the UI stuck in recording. |
| 5 | 60 s hard cap **auto-sends** what was captured (does not discard) and shows a short notice. |
| 6 | Default stays **Hold to talk**. Setting is “Mic mode: Hold to talk \| Tap to talk”, persisted per user. |
| 7 | Tests cover: auto-stop not armed before first voiced chunk, warning at 3 s, timer reset on resume, key repeat ignored, double-tap guard, hold-mode regression. |

### Follow-up (not implemented, deliberately)

**Touch-device default.** A tap gesture is the natural touch interaction, so a
touch-first default (`talkTrigger = 'tap'` when `(pointer: coarse)` and no stored
preference) is worth considering. Left out of this pass because it silently changes
behaviour for existing mobile users; it needs its own decision and a first-run cue.
`InputBar` already detects coarse pointers for its caption, so the signal exists.

---

## 0. What exists today (read before proposing)

### 0.1 The single flag

`useLiveSession` owns `isTalking: Ref<boolean>`. Everything downstream derives from it:

- `useScreenState.getScreenState(conversationState, status, isTalking)` returns
  `recording` when `isTalking` is true, else `processing` / `speaking` / `idle`.
- `TopNav` (header dot + label) and `InputBar` (mic colour, icon, ripples, caption)
  both read the same `screenState` computed. They cannot disagree by construction.
- `ChatStream` dims user bubbles and hides feedback cards while `recording`.

### 0.2 Press / release

`ChatPage.vue` owns the two verbs:

```ts
const pressTalk = () => { if (idle|error) return; if (text) return; isTalking.value = true }
const releaseTalk = () => { isTalking.value = false }
```

Call sites: `InputBar` (`pointerdown`/`pointerup`/`pointerleave`, `keydown.space`,
`keyup.space`, `keydown.enter`, `keyup.enter`), `FocusMode` (pointer + keyboard,
re-emitted through `app.vue` → `chatPageRef.pressTalk/releaseTalk`), and `ChatPage`'s
own window listeners (`keydown`, `keyup`, `pointerup`, `mouseup`, `blur`).

### 0.3 What a turn actually is

A `watch(isTalking)` inside `useLiveSession` is the whole turn state machine:

| Edge | Effect |
|---|---|
| `false → true` | reset counters, `currentTurnSuggestions = null`, send `turn_start` |
| `true → false` | if `pttVoicedCount < MIN_PTT_VOICED_CHUNKS` → **cancel** (drop empty placeholder, `isWaitingAi = false`, no network traffic); else → `sendTurnEnd()` (3× 80 ms silence + `turn_complete`) |

The recorder streams 80 ms PCM chunks continuously from `startCall`. In the
`push_to_talk` branch of the chunk callback, chunks are forwarded **only while
`isTalking` is true**; otherwise they are counted as dropped. This is why holding
the mic is the thing that opens the microphone, not `startCall`.

`sendTurnEnd()` finalises the user bubble, sets `isWaitingAi = true` (→ `thinking`
→ `processing`), and arms a 6 s watchdog.

### 0.4 Backend / VAD

There is **no server-side VAD in our code**. Gemini Live runs its own automatic
activity detection (`AutomaticActivityDetection` exists in `gemini/types.go` but is
never configured, so auto-VAD is on). Our backend only relays:

- `turn_start` → logged as a diagnostic (no `activityStart`, which is invalid in
  auto-VAD mode);
- `turn_complete` → `SendTurnComplete()` → `audioStreamEnd`;
- `interrupt` → logged; Gemini emits the real `interrupted` event.

**Consequence:** tap mode is a pure frontend gesture change. The backend needs no
new message, no new query param, and no VAD change. Risk to the Go layer: none.

### 0.5 Barge-in

`tryBargeIn(rms, threshold, source)` requires `player.isPlaying`, honours
`allowInterruption`, and needs `INTERRUPT_STREAK_NEEDED = 2` consecutive chunks above
`threshold × 1.5`. On confirmation it stops local playback, sends `interrupt`, and
lets subsequent mic audio stream. This already works for any capture source, so tap
mode inherits it.

### 0.6 Existing gaps this feature must not inherit

- No `MediaStreamTrack.onended` handler → unplugging a mic or revoking permission
  mid-call silently stops producing chunks; `isTalking` stays stuck true.
- `window blur` only calls `releaseTalk()`. That is correct for hold mode; for tap
  mode a no-op release would leave the mic open forever.
- No maximum recording duration. A stuck hold today streams until the socket dies.

---

## 1. Press/release → tap-start / tap-stop

**Key insight:** tap mode *is* push-to-talk with a different gesture. Keep
`micMode === 'push_to_talk'` untouched and add an orthogonal gesture setting:

```ts
export type TalkTrigger = 'hold' | 'tap'
const talkTrigger = ref<TalkTrigger>('hold')   // persisted, default 'hold'
```

Then `pressTalk` / `releaseTalk` become trigger-aware **in one place**, and every
existing call site (InputBar pointer/keyboard, FocusMode, window listeners) keeps
working with no changes:

| Verb | `hold` | `tap` |
|---|---|---|
| `pressTalk()` | `isTalking = true` | **toggle** `isTalking` |
| `releaseTalk()` | `isTalking = false` | **no-op** |

Mapping:

- **tap-start** = `isTalking false → true`. Identical rising edge → `turn_start`,
  counters reset, bubble placeholder logic — all reused verbatim.
- **tap-stop** = `isTalking true → false`. Identical falling edge → either the
  no-voice **cancel** path or `sendTurnEnd()`.

Because `micMode` stays `push_to_talk`, these guards in the store keep passing
unchanged:

```ts
if (micMode.value !== 'push_to_talk') return        // watcher, both edges
if (micMode.value === 'push_to_talk') { … }          // chunk callback branch
```

This is the main reason for choosing an orthogonal setting over a fourth
`MicMode` value (see §7).

**Gesture plumbing.** `pointerdown → pressTalk` and `pointerup → releaseTalk` already
produce exactly one toggle per tap. A tap that starts and stops within a few ms is
harmless: no voiced chunks ⇒ the existing cancel path fires. A
`TAP_TOGGLE_DEBOUNCE_MS = 250` guard ignores a second toggle that arrives too soon
after the previous one, so an accidental double-tap cannot open the mic twice.

`ChatPage` also stops treating a `pointerup` as a release in tap mode; it is a no-op
by the table above.

---

## 2. How a turn ends in tap mode

**Proposal: manual stop is primary; silence auto-stop and a hard duration cap are
safety nets.**

| Rule | Value | Rationale |
|---|---|---|
| Manual tap-stop | always | The expected path; identical to PTT release. |
| Auto-stop after silence | **4 000 ms** of continuous sub-threshold audio, armed only **after the first voiced chunk** | Tap users forget to tap again. 4 s is longer than open-mic's 1.2 s because a tap session may contain thinking pauses; short enough to bound Gemini quota. |
| Never-spoke timeout | **8 000 ms** after tap-start with zero voiced chunks → **cancel**, not send | An accidental tap must not become a turn Kai answers. Mirrors the PTT no-voice cancel. |
| Barge-in no-speech timeout | **2 000 ms** when tap-start happened while Kai was speaking and no chunk passed the barge-in gate | A stray tap during playback must not hold the mic. |
| Max recording duration | **60 000 ms** → send turn end | Hard bound on quota and on the stuck-mic class of bugs. |

All four are exported constants. **Not user-configurable in v1** — the Settings panel
already carries mic sensitivity and interruption; a third slider would be noise. They
can be promoted to a setting later without changing the state machine.

Auto-stop fires from the chunk callback (≈80 ms granularity, chunks arrive even when
gated), not from a `setTimeout`, so it is automatically paused when the recorder is
muted or stopped.

---

## 3. Tap while Kai is speaking

**Proposal: honour the existing “Interrupt tutor” (`allowInterruption`) setting.**

- `allowInterruption === true` → the mic stays **enabled** while Kai speaks in tap
  mode. A tap starts capture; `tryBargeIn` still requires 2 consecutive loud chunks
  before it cuts playback, so a tap alone does not truncate Kai. Once confirmed, the
  existing `interrupt` + `interrupted` flow runs unchanged and `screenState` flips to
  `recording`.
- `allowInterruption === false` → the tap is **ignored**. Caption stays
  “Kai is speaking…”, the button keeps its disabled/speaker visual.

Hold mode is unchanged: the button remains disabled while Kai speaks (today's
behaviour), and barge-in only happens through a held button when the toggle is on.

This requires passing `allowInterruption` into `InputBar` (new optional prop) so the
button's `disabled` predicate can differ per trigger.

---

## 4. Edge cases

| Case | Handling |
|---|---|
| **Double tap** | `TAP_TOGGLE_DEBOUNCE_MS = 250` in the toggle. Second toggle inside the window is dropped. A genuine start-then-stop pair is far apart and unaffected. |
| **Tab blur while recording** | New `onBlur` path in `ChatPage` (window `blur` **and** `document.visibilitychange → hidden`, since mobile Safari does not reliably fire `blur`). Tap mode: stop **and send** if `pttVoicedCount ≥ MIN_PTT_VOICED_CHUNKS`, else cancel. Hold mode keeps today's release behaviour. |
| **Mic permission loss / device unplug** | Add `track.onended` in `useAudioRecorder`, surfaced via a new `onStreamEnded` callback. `startCall` wires it to a store action that cancels the in-flight turn, forces `isTalking = false`, stops the recorder and surfaces a mic error. |
| **Network drop mid-recording** | `ws.onclose` already runs `cleanupMedia()` + `isTalking = false`. Extend `cleanupMedia()` to clear the new tap timers (`tapStartedAt`, `pttLastVoiceAt`) so a re-`startCall` cannot inherit a stale auto-stop. |
| **Max recording duration** | 60 s hard cap → `sendTurnEnd('tap-max-duration')`. |
| **Space held (key repeat) in tap mode** | `keydown` already ignores `e.repeat`; `keyup` is a no-op in tap mode. So holding Space toggles exactly once. A second deliberate press toggles off. `isTypingTarget` / `isInteractiveFocused` guards still prevent hijacking Space in inputs and on buttons. |
| **Mode switch mid-recording** | Existing `watch(micMode)` forces `isTalking = false`. Add the same watcher for `talkTrigger` so switching Hold↔Tap while recording ends the turn cleanly. |
| **Mute mid-tap-turn** | `watch(recorder.isMuted)` currently only ends `open_mic` turns. Extend it to end a tap turn too, otherwise the silence timer never advances. |

---

## 5. Backward compatibility

- `talkTrigger` defaults to `'hold'`. Users who never open Settings see exactly
  today's behaviour: same caption, same keycap hint, same barge-in rules.
- `micMode` is untouched (`push_to_talk | open_mic | text`), so no stored value,
  URL param, or test contract changes.
- Persistence is **new and scoped to the gesture only**: `localStorage['ziflo.talkTrigger']`
  ∈ `{'hold','tap'}`, read lazily behind a `typeof window === 'undefined'` guard,
  written on change. Invalid/missing values fall back to `'hold'`. We deliberately do
  **not** persist `micMode` (persisting `text` across reloads would strand users).
- Server payloads are unchanged; an old frontend talking to the new backend and vice
  versa behave identically.
- Existing `isTalking` consumers (`useHelpSuggestions` pauses hint timers while
  talking, `FocusMode` waveform amplitude, `ChatPage.displayedVolume`) need only a
  one-line `push_to_talk` → “any voice mode” widening for the volume guard; behaviour
  in hold mode is identical.

---

## 6. Files and layers that must change

| File | Change | Risk |
|---|---|---|
| `app/composables/useLiveSession.ts` | `talkTrigger` state + persistence; tap timers; auto-stop / idle-timeout / max-duration checks in the PTT chunk branch; `watch(talkTrigger)`; mute-watch widening; export | **Medium** — touches the turn lifecycle. Mitigated by reusing the existing `isTalking` edges. |
| `app/components/chat/ChatPage.vue` | Mode-aware `pressTalk`/`releaseTalk` + toggle debounce; `blur`/`visibilitychange` stop-and-send; Space keyup no-op in tap mode | **Medium** — gesture ownership and stuck-mic paths. |
| `app/components/chat/InputBar.vue` | Captions per trigger; `allowInterruption` prop; disabled predicate; `aria-pressed` on the mic | **Low** — presentational, state already derived. |
| `app/components/chat/FocusMode.vue` | Caption + `aria-label` per trigger (events already route through press/release) | **Low** |
| `app/components/chat/SettingsPopover.vue` | “Mic mode: Hold to talk \| Tap to talk” segmented row + tooltip | **Low** |
| `app/app.vue` | `v-model:talkTrigger` wiring | **Low** |
| `app/composables/useAudioRecorder.ts` | `track.onended` → `onStreamEnded` callback | **Low** — additive. |
| `backend/**` | **None.** No new message, no VAD change, no param. | **None** |
| `tests/*.test.mjs` | New tap-mode suite + hold-mode regression | **Low** |

`useScreenState` is **not** changed: `recording` already means “mic is capturing”,
which is exactly `isTalking` in both modes.

---

## 7. Decision needed: where the setting lives

**Option A (recommended) — orthogonal `talkTrigger`.**
`micMode` keeps routing (push-to-talk / open mic / text); a new `talkTrigger`
(hold / tap) describes the gesture and only applies to `push_to_talk`.
*Pros:* the entire `useLiveSession` PTT path (`micMode` guards, chunk branch,
`turn_start`/`turn_complete`) is reused with zero changes; persistence is naturally
scoped to the gesture; no interaction matrix (`tap + open_mic` cannot exist).
*Cons:* Settings shows two related controls (existing mode switcher + new “Mic mode”
row). Mitigation: the new row is hidden for `open_mic`/`text`, and the existing
switcher section is relabelled “Input” so only one control is called “Mic mode”.

**Option B — fourth `MicMode` value `tap_to_talk`.**
*Pros:* one control, one axis.
*Cons:* every `micMode === 'push_to_talk'` guard in the store must be widened
(watcher edges, chunk branch, `displayedVolume`, `InputBar` labels); persisting
“per user” would also persist `text` mode; the switcher grows to four segments and
needs a layout change in a 320 px popover.

**Recommendation: Option A.** It satisfies “don’t remove push-to-talk”, gives the
smallest diff to the turn lifecycle (the riskiest code), and keeps the new setting
additive.

---

## 8. Open risks accepted

1. Auto-stop at 4 s could clip a very long mid-sentence pause. Bounded and tunable
   via a constant; not user-facing in v1.
2. `window blur` fires when DevTools or browser chrome takes focus, so a tap
   recording can end on an unrelated focus loss. We send rather than discard, so no
   speech is lost.
3. Tap mode cannot barge in when “Interrupt tutor” is off — by design, but it is a
   behaviour difference from hold mode that the UI must explain via the caption.
4. Track-loss detection depends on `MediaStreamTrack.onended`, which is not fired on
   every platform when permission is revoked mid-stream. `cleanupMedia()` and the
   no-speech watchdog remain as backstops.
