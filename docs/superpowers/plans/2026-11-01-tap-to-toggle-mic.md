# Tap-to-Toggle Mic (Tahap 3) — Implementation Plan

> **For agentic workers:** Steps use checkbox (`- [ ]`) syntax for tracking.
> **Do not start Task 1 until the design note is approved.**
> Design: `docs/superpowers/specs/2026-11-01-tap-to-toggle-mic-design.md`

**Goal:** Add “Tap to talk” as an opt-in gesture while keeping Hold-to-talk as the
default. `useScreenState` remains the single source of truth for header and mic.

**Architecture:** Orthogonal `talkTrigger: 'hold' | 'tap'` setting next to the
untouched `micMode`. `pressTalk` toggles in tap mode and `releaseTalk` no-ops, so the
existing `watch(isTalking)` turn state machine (`turn_start` / cancel / `sendTurnEnd`)
is reused without modification. No backend changes.

**Tech Stack:** Nuxt 4, Vue 3 `<script setup>`, Tailwind tokens, `node:test`
file-content tests (the project's existing style).

**Out of scope:** correction logic (Tahap 2), open-mic behaviour, backend VAD,
removing push-to-talk.

---

## Global constraints

- `micMode` stays `'push_to_talk' | 'open_mic' | 'text'`; no new value.
- `useScreenState.getScreenState` is unchanged. `recording` ⇔ `isTalking`.
- Hold mode must be byte-for-byte equivalent in behaviour and copy.
- No new dependencies.
- Default `talkTrigger = 'hold'`; persisted under `localStorage['ziflo.talkTrigger']`.

---

## Task 1 — Settings: “Mic mode: Hold to talk | Tap to talk” (commit 1)

**Files:** `app/composables/useLiveSession.ts`, `app/components/chat/SettingsPopover.vue`,
`app/app.vue`

- [ ] Export `export type TalkTrigger = 'hold' | 'tap'` and
      `export const TALK_TRIGGER_KEY = 'ziflo.talkTrigger'`.
- [ ] Add `const talkTrigger = ref<TalkTrigger>(readStoredTalkTrigger())` with a
      `typeof window === 'undefined'` guard and an allow-list fallback to `'hold'`.
- [ ] `watch(talkTrigger, persist)`; return `talkTrigger` from `useLiveSession`.
- [ ] `SettingsPopover`: `const talkTrigger = defineModel<TalkTrigger>('talkTrigger', { default: 'hold' })`;
      render a two-segment `role="radiogroup" aria-label="Mic mode"` row
      (`#talkHoldBtn`, `#talkTapBtn`) in the “Live · applies instantly” block,
      visible only when `micMode === 'push_to_talk'`, each button with
      `title` explaining the gesture. Relabel the existing switcher section to
      “Input” so only one control is named “Mic mode”.
- [ ] `app.vue`: `v-model:talkTrigger="talkTrigger"` on `SettingsPopover`.
- [ ] Test (`tests/tap-to-toggle.test.mjs`): key constant, default `'hold'`,
      both radio ids, persistence read/write, invalid stored value → `'hold'`.
- [ ] Commit: `feat(settings): tap-to-talk gesture setting, hold default`

## Task 2 — Mic logic: trigger-aware press/release (commit 2)

**Files:** `app/composables/useLiveSession.ts`, `app/components/chat/ChatPage.vue`,
`app/composables/useAudioRecorder.ts`

- [ ] Constants: `TAP_TOGGLE_DEBOUNCE_MS = 250`, `TAP_SILENCE_MS = 4000`,
      `TAP_NO_SPEECH_MS = 8000`, `TAP_BARGE_NO_SPEECH_MS = 2000`,
      `TAP_MAX_RECORD_MS = 60000`.
- [ ] In the `push_to_talk` chunk branch, after the voiced-chunk bookkeeping:
      track `pttLastVoiceAt` / `tapStartedAt`; when `talkTrigger === 'tap'` run the
      four timers (auto-stop only after first voiced chunk; no-speech → cancel;
      barge-in no-speech → cancel; max duration → `sendTurnEnd('tap-max-duration')`).
- [ ] `watch(talkTrigger)` → force `isTalking = false` and reset tap timers.
- [ ] Extend `watch(recorder.isMuted)` to end a tap turn as well.
- [ ] `cleanupMedia()` / `endCall()` / `startCall()` clear the tap timers.
- [ ] `useAudioRecorder`: `track.onended = () => onStreamEnded?.()`; new optional
      callback arg; wire to a store `handleStreamEnded()` that cancels the turn,
      sets `isTalking = false`, stops the recorder, surfaces a mic error.
- [ ] `ChatPage.pressTalk`: in `'tap'`, debounce then `isTalking.value = !isTalking.value`;
      in `'hold'`, unchanged. `releaseTalk`: no-op when `'tap'`.
- [ ] `ChatPage` blur/`visibilitychange`: tap mode → if `pttVoicedCount` (exposed from
      the store) is below threshold cancel, else `releaseTalk()` sends; hold mode →
      today's `releaseTalk()`.
- [ ] `ChatPage.onKeyUp`: skip `releaseTalk()` when `talkTrigger === 'tap'`
      (`keydown` already drops `e.repeat`).
- [ ] Test: toggle starts/stops once per tap; double-tap within debounce ignored;
      Space key-repeat ignored; blur stops and sends; permission loss cancels;
      hold-mode regression (press/release identical to today).
- [ ] Commit: `feat(mic): trigger-aware press/release with tap-mode timers`

## Task 3 — Captions and visuals (commit 3)

**Files:** `app/components/chat/InputBar.vue`, `app/components/chat/FocusMode.vue`

- [ ] `InputBar` prop `talkTrigger?: TalkTrigger` (default `'hold'`) and
      `allowInterruption?: boolean` (default `true`).
- [ ] `micButtonLabel` for tap mode: idle `'Tap to talk'`, recording `'Tap to send'`,
      processing `'Processing…'`, speaking `'Kai is speaking…'`; hold mode text
      unchanged (`'Hold Space to talk'` / `'Hold mic to talk'` / `'Release to send'`).
- [ ] Disabled predicate: tap mode disables the mic while Kai speaks **only** when
      `allowInterruption === false`; hold mode keeps today's `isAiSpeaking` disable.
- [ ] Reuse existing visuals: `isRecordingState` already renders the stop-square —
      no new icon work; add `:aria-pressed="isRecordingState"` on `#micBtn`.
- [ ] `FocusMode` caption + `aria-label` per trigger (events already route through
      `press-talk`/`release-talk`).
- [ ] Test: tap captions present, hold captions unchanged, stop icon in tap
      recording, header/mic agree (`getScreenState` returns `recording` in both).
- [ ] Commit: `feat(ui): tap-mode captions, stop icon, focus parity`

## Task 4 — Tests and regression sweep (commit 4)

**Files:** `tests/tap-to-toggle.test.mjs`, `tests/live-ux-tahap1.test.mjs` (only if a
label assertion needs the trigger split)

- [ ] State transitions both modes; header `statusLabel`/`statusDotClass` match mic
      state in tap mode; setting persists; hold mode regression.
- [ ] Run `node --test tests/*.test.mjs` — all green (114 + new).
- [ ] Commit: `test: tap-to-toggle state, guards, and hold-mode regression`

---

## Verification checklist (manual)

1. Fresh profile → Settings shows “Mic mode: Hold to talk” selected; mic behaves as today.
2. Switch to Tap → caption “Tap to talk”; one tap → “Tap to send” + red header dot; second tap → “Processing…” → Kai replies.
3. Tap and stay silent 8 s → cancels, no Kai answer, no “Voice note” ghost bubble.
4. Speak then go silent 4 s → turn sends automatically.
5. Hold Space in tap mode → exactly one toggle (no key-repeat storm).
6. Blur the tab mid-tap-recording → turn sends, mic closes.
7. “Interrupt tutor” off + tap while Kai speaks → ignored, caption stays “Kai is speaking…”.
8. Hold-mode smoke test: hold mic, speak, release → unchanged.

## Risks left open

- 4 s auto-stop may clip long pauses (constant, tunable, not user-facing).
- `MediaStreamTrack.onended` is not universal for mid-stream permission revocation;
  watchdog + `cleanupMedia()` are the backstops.
- Tap mode cannot barge in with “Interrupt tutor” off — intended, surfaced in copy.
