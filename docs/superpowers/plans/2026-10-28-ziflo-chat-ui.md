# Ziflo Light Chat UI Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the dark orb voice UI with the light chat UX from `ui-reference.html`, fully wired to the existing Gemini Live backend.

**Architecture:** Componentized full replacement (Approach A). Extend `useLiveSession.ts` with a turn-aware `messages[]` store and `text` mic mode, then split the reference layout into focused Vue SFCs under `app/components/chat/` with `app.vue` as light shell. No backend changes.

**Tech Stack:** Nuxt 4, Vue 3.5 + TypeScript, Vite, `@nuxtjs/tailwindcss`, Web Audio (AudioWorklet 16kHz in / 24kHz out), Go backend WebSocket `/ws/live` unchanged.

**Spec:** `docs/superpowers/specs/2026-10-28-ziflo-chat-ui-design.md` — the plan argues from the spec, so the spec travels with it; executors read both.

## Global Constraints

- No `backend/` changes. No new WS message types. Client→server stays `turn_start`, binary PCM, `turn_complete`, `text_chunk {text}`, `interrupt {source}`; server→client stays `status`, `audio`, `transcript {speaker,message}`, `interrupted`, `turn_complete`, `error`.
- Light theme `bg-[#f0f4f9] text-slate-800 h-[100dvh] flex flex-col justify-between overflow-hidden`; chat column `max-w-4xl`; focus overlay `bg-[#060b17]` with `focus-glow-orb`.
- Copy reference `<style>` tokens verbatim: Inter import, 6px scrollbar, `audio-bar` bounceWave 1.2s, `keycap-3d` + pressed, `chat-scroll-mask`. Use `shadow-sm` instead of `shadow-xs` if Tailwind build errors.
- Preserve audio pipeline: `player.initContext()` only on user gesture (Start CTA), PTT via Pointer Events + `setPointerCapture` + global `mouseup/pointerup/blur` release, open-mic 1.2s silence tail, barge-in debounce (2 chunks, 1.5x threshold), `noiseThreshold` 0.005–0.05 default 0.01.
- Language/Level next-call-only via `?lang=&level=` snapshot at `startCall`; disabled while `connecting/listening/speaking/reconnecting`. Canonical values: Language `English, Japanese, Spanish, German, French, Mandarin Chinese`; Level `Beginner, Intermediate, Advanced`.
- Persona `Kai/Elena/Kenji` and Voice `Alloy/Echo/Fable/Nova` are UI-only; backend voice stays `Aoede`, tutor prompt stays `Kai`.
- Responsive `hidden sm/md:` breakpoints as reference; `100dvh` layout with independent `chatStream` scroll + fade mask; aria-labels on mic/send/settings/reset/focus; Enter sends; Escape closes popover/modal/focus.

## Review Focus

- Spacebar held while focus is inside text input must not start PTT or scroll the page — expect typing spaces normally with no Listening badge.
- Rapid mode switch mid-turn (open-mic streaming → text) must end the open turn once with trailing silence + `turn_complete` and never fire a stale PTT release — expect no hung `streaming=true` bubble and no Gemini timeout.
- Interruption OFF while Kai speaks and user holds PTT must drop mic chunks silently with no barge-in, no playback stop, no `interrupt` sent — expect Kai finishes uninterrupted.
- Transparent Gemini resume (`status reconnecting`) must preserve `messages[]` and timer with no history wipe and no flicker to idle — expect chat intact and “Reconnecting…” banner only.
- Empty PTT tap (press+release with 0 voice chunks) must not send `turn_complete`/silence — expect no spurious user bubble and no cut-off of Kai’s turn.

## File Structure

- Modify: `app/app.vue` — light shell, renders TopNav + ChatPage + ResetModal + FocusMode, owns `showSettings`, `showReset`, `focusOpen`, timer base.
- Modify: `app/composables/useLiveSession.ts` — add `ChatMsg`, `messages`, `clearMessages`, `focusSpeaker/focusText` derived, `micMode` union `+ 'text'`, reducer from §7.7, text-mode gating from §7.6, lifecycle from §7.5.
- Create: `app/components/chat/TopNav.vue` — brand, Focus/Settings/Reset buttons, disabled states.
- Create: `app/components/chat/SettingsPopover.vue` — Tutor/Language/Difficulty/Voice/Mic-sensitivity rows, next-call-only disabling.
- Create: `app/components/chat/TutorHeader.vue` — avatar, name, presence, `statusMessage`.
- Create: `app/components/chat/ChatStream.vue` — `id="chatStream"` scroll, bubbles, streaming pulse, auto-scroll-if-pinned + “jump to latest”.
- Create: `app/components/chat/PttHintCard.vue` — desktop keycap + mobile ping, Voice Ready vs Listening badges.
- Create: `app/components/chat/InputBar.vue` — mic btn, text input with per-mode placeholder, waveform preview, send btn (text-mode only).
- Create: `app/components/chat/ModeSwitcher.vue` — 3-seg PTT/Open mic/Text.
- Create: `app/components/chat/InterruptToggle.vue` — bolt card + switch bound to `allowInterruption`.
- Create: `app/components/chat/ResetModal.vue` — overlay + Cancel/Reset Now, `endCall+clearMessages`.
- Create: `app/components/chat/FocusMode.vue` — fullscreen overlay, `waveformCanvas` driven by real volumes, `focusSpeakerTag`/`focusTranscribeText`, neon mic, timer display.
- Create: `app/components/chat/ChatPage.vue` — composes header/stream/footer, owns PTT key/pointer handlers, `displayedVolume`, placeholders.
- Delete or retire: `app/components/CallInterface.vue`, `app/components/StatusIndicator.vue` — replaced (remove imports; delete files in final task).

---

### Task 1: Session store — messages[], text mode, reducer

**Files:**
- Modify: `app/composables/useLiveSession.ts`
- Test: `npm run build` + manual reducer checklist (no test harness in repo; build is the gate)

**Interfaces:**
- Consumes: existing `status, statusMessage, errorMessage, transcript, targetLanguage, userLevel, micMode ('open_mic'|'push_to_talk'), isTalking, noiseThreshold, allowInterruption, isMuted, userVolume, aiVolume, startCall, endCall, sendText, toggleMute`, backend `transcript/turn_complete/interrupted` shapes from spec §7.7.
- Produces: `export type ChatMsg = { id:number; role:'kai'|'user'|'system'; text:string; streaming:boolean }`, `messages: Ref<ChatMsg[]>`, `clearMessages(): void`, `focusSpeaker: ComputedRef<string>`, `focusText: ComputedRef<string>`, `micMode: Ref<'open_mic'|'push_to_talk'|'text'>`, extended `sendText` with optimistic user bubble. Later tasks import exactly these names.

- [ ] **Step 1: Write the failing check**

Add a temp file ` /tmp/check-text-mode.ts` containing `import { useLiveSession } from '~/composables/useLiveSession'; const s = useLiveSession(); s.micMode.value = 'text'; const m: import('~/composables/useLiveSession').ChatMsg = { id:1, role:'kai', text:'hi', streaming:true };` — before the change `ChatMsg` does not exist and `'text'` is not assignable.

- [ ] **Step 2: Run check to verify it fails**

Run: `npx tsc --noEmit --skipLibCheck /tmp/check-text-mode.ts 2>&1 | head -20`
Expected: FAIL with `has no exported member 'ChatMsg'` and `Type '"text"' is not assignable`.

- [ ] **Step 3: Implement `messages` store + `text` mode + reducer in `app/composables/useLiveSession.ts`**

Extend `micMode` union with `'text'`; add `ChatMsg`, `messages`, `clearMessages` (seeds `[{role:'system', text:"Hi! I'm Kai. 👋 What would you like to talk about today?", streaming:false}]`), `focusSpeaker/focusText` derived from last streaming bubble; implement §7.7 reducer (incremental space-concat, speaker-change split, `turn_complete` finalizes all, `interrupted` finalizes Kai with `…`, optimistic `sendText` push, voice placeholder `🎤 Voice message…`, 1000 chars/bubble + 100 bubbles cap); §7.6 text gating (drop mic chunks, force `isTalking false`, no `turn_start/end`, `displayedVolume` callers see 0); §7.5/§7.8/§7.9 lifecycle (clear system bubble on `startCall`, preserve `messages` on `reconnecting`, next-call-only lang/level). Keep legacy `transcript` ref updated as last-bubble text for compat.

- [ ] **Step 4: Run check to verify it passes**

Run: `npx tsc --noEmit 2>&1 | head -20`
Expected: PASS (no errors in `useLiveSession.ts`). Then run `npm run build 2>&1 | tail -5`, expected build succeeds. Also pin Review Focus lines 2,3,5 here: verify in code that `watch(micMode)` ends open turn when entering `text`, `tryBargeIn` returns false when `micMode==='text'`, and `watch(isTalking)` guards `micMode!=='push_to_talk'` + `pttChunkCount===0` skip.

- [ ] **Step 5: Commit**

```bash
git add app/composables/useLiveSession.ts
git commit -m "feat: add turn-aware messages store and text mic mode"
```

---

### Task 2: Shell + TopNav + TutorHeader + SettingsPopover

**Files:**
- Modify: `app/app.vue`
- Create: `app/components/chat/TopNav.vue`
- Create: `app/components/chat/TutorHeader.vue`
- Create: `app/components/chat/SettingsPopover.vue`

**Interfaces:**
- Consumes: Task 1 (`status, statusMessage, targetLanguage, userLevel, noiseThreshold, micMode`).
- Produces: `TopNav(props:{status}, emits: open-focus, toggle-settings, request-reset)`, `TutorHeader(props:{status,statusMessage,persona})`, `SettingsPopover(props:{disabled:boolean}, v-models for targetLanguage/userLevel/noiseThreshold + local persona/voice refs)`, light shell layout with `showSettings/showReset/focusOpen` refs. Later tasks rely on shell slots only.

- [ ] **Step 1: Write the failing check**

Create `app/components/chat/TopNav.vue` importing nothing yet and reference `<TopNav />` from `app/app.vue` — build fails because files `TutorHeader.vue`/`SettingsPopover.vue` referenced in shell do not exist.

- [ ] **Step 2: Run to verify it fails**

Run: `npm run build 2>&1 | tail -10`
Expected: FAIL with `Cannot find module './components/chat/TutorHeader.vue'` (or TopNav).

- [ ] **Step 3: Implement shell + three components per spec §7.1**

`app.vue`: `bg-[#f0f4f9] text-slate-800 h-screen h-[100dvh] flex flex-col justify-between selection:bg-blue-100 overflow-hidden`, header `TopNav`, main `ChatPage` placeholder div, modals placeholder. `TopNav`: brand SVG + `Ziflo` + tagline, Focus/Settings/Reset buttons with `openFocusModeBtn/settingsBtn/topResetBtn` ids, Focus disabled when idle/connecting/error. `TutorHeader`: Kai SVG avatar, name/persona, `AI Language Tutor`, presence dot + status text. `SettingsPopover`: `settingsPopover` id, 5 rows (Tutor UI-only, Language wired, Difficulty wired, Voice UI-only, Mic sensitivity only when `micMode==='open_mic'`), disabled while active call. Include reference `<style>` tokens for scrollbar in `app.vue`.

- [ ] **Step 4: Run to verify it passes**

Run: `npm run build 2>&1 | tail -5`
Expected: PASS. Manual: `npm run dev`, idle shell renders light, settings popover opens/closes, Escape/outside-click closes, lang/level disabled only during call.

- [ ] **Step 5: Commit**

```bash
git add app/app.vue app/components/chat/TopNav.vue app/components/chat/TutorHeader.vue app/components/chat/SettingsPopover.vue
git commit -m "feat: add light shell, top nav, tutor header, settings"
```

---

### Task 3: ChatStream with bubbles + auto-scroll

**Files:**
- Create: `app/components/chat/ChatStream.vue`
- Create: `app/components/chat/ChatPage.vue` (skeleton composing TutorHeader + ChatStream + footer slot)

**Interfaces:**
- Consumes: Task 1 (`messages`, `status`), Task 2 (`TutorHeader`).
- Produces: `ChatStream(props:{messages:ChatMsg[]})` rendering `chatStream` div with `chat-scroll-mask`, Kai `bg-white` + `K` avatar vs user `bg-blue-100/80` right-aligned, streaming pulse, auto-scroll-if-pinned (48px) + “jump to latest” button; `ChatPage` skeleton exposing `displayedVolume` computed for later footer/focus tasks.

- [ ] **Step 1: Write the failing check**

Reference `<ChatStream :messages="messages" />` in `ChatPage.vue` before creating `ChatStream.vue`.

- [ ] **Step 2: Run to verify it fails**

Run: `npm run build 2>&1 | tail -10`
Expected: FAIL `Cannot find module './ChatStream.vue'`.

- [ ] **Step 3: Implement `ChatStream.vue` + `ChatPage` skeleton per spec §7.1**

Bubbles exact classes from design; `id="chatStream"` + `flex-1 overflow-y-auto py-4 space-y-4 pr-1 chat-scroll-mask`; streaming bubble shows animated dots; auto-scroll only when pinned within 48px (my call), else show pill button. Empty `messages` renders system greeting. `ChatPage` composes `TutorHeader` + `ChatStream` + empty footer div with `max-w-4xl mx-auto` column.

- [ ] **Step 4: Run to verify it passes**

Run: `npm run build 2>&1 | tail -5`
Expected: PASS. Manual: seed 3 fake `messages` via devtools, scroll pinned follows, unpinned shows jump button, fade mask visible at bottom, 360px no overflow.

- [ ] **Step 5: Commit**

```bash
git add app/components/chat/ChatStream.vue app/components/chat/ChatPage.vue
git commit -m "feat: add chat stream with turn-aware bubbles"
```

---

### Task 4: Footer — PTT hint, input bar, modes, interrupt + PTT wiring

**Files:**
- Create: `app/components/chat/PttHintCard.vue`
- Create: `app/components/chat/InputBar.vue`
- Create: `app/components/chat/ModeSwitcher.vue`
- Create: `app/components/chat/InterruptToggle.vue`
- Modify: `app/components/chat/ChatPage.vue` (wire PTT key/pointer handlers, placeholders, `displayedVolume`)

**Interfaces:**
- Consumes: Task 1 (`micMode, isTalking, allowInterruption, sendText, isMuted, userVolume, aiVolume, status`), Task 3 (`ChatPage`, `displayedVolume`).
- Produces: `PttHintCard(props:{isTalking, micMode})`, `InputBar(props:{micMode,isTalking,displayedVolume}, emits: send-text, press-talk, release-talk)`, `ModeSwitcher(v-model:micMode)`, `InterruptToggle(v-model:allowInterruption)`; `ChatPage` owns Space keydown/up (PTT only, not in input) + global `mouseup/pointerup/blur` release + `setPointerCapture`. Later Focus task reuses `pressTalk/releaseTalk` via props/emits.

- [ ] **Step 1: Write the failing check**

Add `<ModeSwitcher v-model:micMode="micMode" />` to `ChatPage.vue` before file exists.

- [ ] **Step 2: Run to verify it fails**

Run: `npm run build 2>&1 | tail -10`
Expected: FAIL `Cannot find module './ModeSwitcher.vue'`.

- [ ] **Step 3: Implement four footer components + wiring per spec §7.1/§7.3**

`PttHintCard` (`pttHintCard`, `pttIdleBadge`/`recordingBadge`, `spaceKeycap` with `keycap-pressed`, hidden unless ptt); `InputBar` (`messageInput` placeholder per mode, `micBtn` pointer handlers with rose state, `soundWavePreview` 5 bars scaled by `displayedVolume` `hidden sm:flex`, `sendBtn` only in text mode); `ModeSwitcher` 3-seg (`modePtt/modeOpenMic/modeText`, active `bg-white text-blue-600 shadow-sm`); `InterruptToggle` (`interruptToggle` checkbox switch). `ChatPage` implements `pressTalk/releaseTalk`, Space guards, per-mode placeholders, `displayedVolume = status==='speaking' ? aiVolume : (isMuted||(ptt&&!isTalking) ? 0 : userVolume)`. Pin Review Focus lines 1,2,3,5 tests here: Space-in-input no-op, mode-switch ends open turn, interruption-off drops chunks, empty tap sends nothing.

- [ ] **Step 4: Run to verify it passes**

Run: `npm run build 2>&1 | tail -5`
Expected: PASS. Manual: hold Space shows Listening + pressed keycap, release sends `turn_complete`; text mode shows Send, hides PTT hint, mic disabled; interrupt toggle flips immediately mid-call.

- [ ] **Step 5: Commit**

```bash
git add app/components/chat/PttHintCard.vue app/components/chat/InputBar.vue app/components/chat/ModeSwitcher.vue app/components/chat/InterruptToggle.vue app/components/chat/ChatPage.vue
git commit -m "feat: add footer controls and push-to-talk wiring"
```

---

### Task 5: ResetModal + FocusMode + integration + retire old UI

**Files:**
- Create: `app/components/chat/ResetModal.vue`
- Create: `app/components/chat/FocusMode.vue`
- Modify: `app/app.vue` (compose all, own timer base, Escape handling)
- Modify: `app/components/chat/ChatPage.vue` (Start CTA idle/error states, `Try Again`)
- Delete: `app/components/CallInterface.vue`, `app/components/StatusIndicator.vue`

**Interfaces:**
- Consumes: all prior tasks (`messages, clearMessages, focusSpeaker, focusText, startCall, endCall, status, statusMessage, userVolume, aiVolume, isTalking`).
- Produces: working app with no references to deleted files; `FocusMode(props:{open,timerSeconds,focusSpeaker,focusText,volumes}, emits: close, press-talk, release-talk)` with canvas waveform `waveformCanvas`, `focusTimer`, `focusMicBtn`; `ResetModal` with `resetConfirmModal/cancelResetBtn/confirmResetBtn` ids.

- [ ] **Step 1: Write the failing check**

Import `<FocusMode />` in `app.vue` before creating `FocusMode.vue`.

- [ ] **Step 2: Run to verify it fails**

Run: `npm run build 2>&1 | tail -10`
Expected: FAIL `Cannot find module './components/chat/FocusMode.vue'`.

- [ ] **Step 3: Implement `ResetModal` + `FocusMode` + integration per spec §7.1/§7.5**

`ResetModal`: overlay `bg-slate-900/50`, Cancel/Reset Now, confirm → `endCall()+clearMessages()` + timer reset + close Focus. `FocusMode`: `focusModeView` fullscreen, `focus-glow-orb`, header back + timer `00:MM:SS` from WS-open base, center canvas 3-layer sine (`rgba(56,189,248,.75)` etc., amp from `isTalking?userVolume:aiVolume`, idle flat 2px), `focusSpeakerTag`/`focusTranscribeText` from `focusSpeaker/focusText`, neon mic same PTT handlers with rose state. `app.vue`: own `focusOpen`, `timerSeconds` interval cleared on close, Escape closes popover/modal/focus, Focus button disabled idle. `ChatPage`: idle/error Start CTA calling `startCall()` (owns `initContext` gesture), error banner + `Try Again`. Delete old components, remove imports.

- [ ] **Step 4: Run to verify it passes**

Run: `npm run build 2>&1 | tail -5`
Expected: PASS. Manual end-to-end: idle greeting + Start → connecting → listening → real Kai greeting bubble; PTT/Space, text send, interrupt on/off, reset to idle, Focus waveform follows volumes with flat idle line, timer ticks, Escape/back closes, 360px + 1280px no overflow, reconnect preserves history. Pin Review Focus lines 4–5 here: trigger backend reconnect (or kill/revive WS) and confirm history intact; empty PTT tap creates no bubble.

- [ ] **Step 5: Commit**

```bash
git add app/app.vue app/components/chat/ChatPage.vue app/components/chat/ResetModal.vue app/components/chat/FocusMode.vue
git rm -q app/components/CallInterface.vue app/components/StatusIndicator.vue || git add -A
git commit -m "feat: add reset and focus mode, retire orb UI"
```
