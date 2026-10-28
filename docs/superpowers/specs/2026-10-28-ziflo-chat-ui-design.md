# Ziflo Light Chat UI — Full Replacement Design
Date: 2026-10-28
Status: Draft for approval (Approach A approved, builder check resolved, needs final approval)
Related: `ui-reference.html` (1432 lines, static mock), `app/app.vue`, `app/components/CallInterface.vue`, `app/composables/useLiveSession.ts`, `backend/internal/session/session.go`, `docs/SPEC.md`

## 1. Intent and Why

Replace the current dark `zinc-950` orb-style voice UI with the light `#f0f4f9` chat UX from `ui-reference.html`, fully wired to the real Gemini Live backend — no mock replies.

Why: the reference was validated as the desired aesthetic (clean Inter, chat bubbles, sticky footer, focus mode). Current UI works for audio but hides conversation in a single live subtitle, has no history, no settings popover, no reset modal, no focus overlay. Users practice real conversations (e.g. Japanese for travel); they need readable history, push-to-talk affordances, text fallback, and distraction-free focus mode while preserving low-latency bidirectional audio + interruption already built in Go + `useLiveSession`.

## 2. Goals

- Pixel-close to reference on desktop + mobile: top nav (Ziflo brand, tagline, Focus Mode, settings, Reset), Kai tutor header with presence, scrolling bubble stream, sticky frosted footer (PTT hint card, input bar, 3-mode switcher, Interrupt Kai toggle), reset modal, fullscreen dark focus overlay.
- Every control wired: Space/mic hold → `isTalking`, modes → `micMode`, text input → `sendText`, interrupt → `allowInterruption`, language/level → WS query params, status → badges/orb states, reset → `endCall` + clear history, focus mic → same PTT path, focus transcript mirrors live turn.
- Turn-accurate chat history: discrete `user` / `kai` bubbles built from real `transcript` events with `speaker` field, finalized on speaker change / `turn_complete` / `interrupted`.
- Preserve audio pipeline unchanged: `useAudioRecorder` (16kHz PCM), `useAudioPlayer` (24kHz queue), barge-in debounce, open-mic 1.2s silence tail, reconnect handling.
- Responsive: `max-w-4xl` chat column, `hidden sm/md:` breakpoints as in reference, touch PTT via Pointer Events, `100dvh` layout with independent `chatStream` scroll + fade mask.
- Accessibility + clean UX: aria-labels on mic/send/settings/reset/focus, visible focus rings, Enter to send, Escape closes popover/modal/focus.

## 3. Non-Goals

- No backend / protocol changes. No new WS message types. No changes to Gemini prompts, voice model, resumption, quota limits.
- No auth, persistence, DB, analytics, vocab saving.
- No new persona / voice synthesis backends. Reference `AI Tutor: Kai/Elena/Kenji` and `Voice: Alloy/Echo/Fable/Nova` stay UI-only.
- No light/dark theme toggle. Light chat is the theme; focus overlay stays dark `#060b17` as in reference.
- No i18n of UI chrome; tutor speaks target language, chrome stays English.

## 4. Anti-Goals (what would be failure even if it works)

- Shipping mock Kai replies from reference JS (`setTimeout` random replies).
- Fake waveform that ignores real `userVolume` / `aiVolume`.
- Single-string transcript pasted as one bubble (loses who said what).
- PTT getting stuck on (mouse emulation double-fire, Space held while typing, mode-switch stale release) — current `pointer capture + global releaseTalk` guards must be kept.
- Breaking open-mic noise gate or interruption-off guarantee.

## 5. Constraints

- Stack: Nuxt 4, Vue 3.5, TS, Vite, `@nuxtjs/tailwindcss` (already). No new CSS framework; Tailwind + small `<style>` for keycap-3d, audio-bar bounce, focus-glow-orb, chat-scroll-mask (copied from reference).
- Files touched: `app/app.vue` (light shell), `app/components/*` (new split), `app/composables/useLiveSession.ts` (add `messages`, keep `transcript` for compat), no `nuxt.config.ts` change, no `backend/` change.
- Backend contract (frozen): client→server `turn_start`, binary PCM, `turn_complete`, `text_chunk {text}`, `interrupt {source}`; server→client `status {listening|connecting|reconnecting}`, `audio {data}`, `transcript {speaker: 'kai'|'user', message}`, `interrupted`, `turn_complete`, `error`.
- Layout must keep `h-[100dvh] flex flex-col justify-between overflow-hidden` with `main flex-1 overflow-hidden` + `footer sticky bottom-0` so chat scrolls independently.
- Must keep Chrome autoplay rule: `player.initContext()` on Start gesture.

## 6. Approaches Considered

**A — Componentized full replacement (picked).** Break reference into SFCs, add `messages[]` in composable, real volumes to waveform. Trades most upfront work (6-7 files + composable edit) for turn accuracy, maintainability, no backend change. Recommended because backend already emits `speaker` / `turn_complete` / `interrupted` sufficient for bubbles, and user explicitly wants fully wired.

**B — Direct HTML port + thin adapter.** Copy reference verbatim into one SFC, adapter calls existing methods, last bubble = current `transcript` string. Fastest, pixel-faithful, but wrong speaker splits, fake waveform, hard to maintain. Rejected: violates fully-wired goal.

**C — Chat + orb hybrid.** A plus keep dark orb in header. Preserves proven volume feedback but deviates from reference, dual visual language. Rejected: user wants reference aesthetic.

Picked A per 2026-10-28 approval (“approve” after A recommended).

## 7. How It Will Be Built (decided parts)

### 7.1 Component map (all in `app/components/chat/` unless noted)

- `app/app.vue`: light shell `bg-[#f0f4f9] text-slate-800 h-[100dvh] flex flex-col justify-between overflow-hidden`, renders `TopNav` + `ChatPage` + global modals. Removes dark footer/gradient brand.
- `TopNav.vue`: brand SVG + `Ziflo` + tagline, right actions `Focus Mode` (`openFocusModeBtn`), settings (`settingsBtn`), Reset (`topResetBtn`). Props: `status`. Emits: `open-focus`, `toggle-settings`, `request-reset`.
- `SettingsPopover.vue`: absolute `right-0 top-14 w-80 sm:w-96` card. Rows: AI Tutor (select Kai/Elena/Kenji — UI-only, defaults Kai, my call: changing it only swaps header name/avatar initial, does not touch backend prompt), Language (binds `targetLanguage`: English/Japanese/Spanish/French/German/Mandarin — wired), Difficulty (binds `userLevel`: Beginner/Intermediate/Advanced — wired), Voice (select Alloy/Echo/Fable/Nova — UI-only, my call: stored in local ref for future backend `voiceName`, no WS effect now), Mic Sensitivity slider for open-mic (`noiseThreshold` 0.005–0.05 step 0.001 — my call: reference lacks it, add as 5th row only visible when `micMode==='open_mic'` to preserve tuning without clutter). Disabled while `status==='listening'|'speaking'` except Voice/persona (my call).
- `TutorHeader.vue`: avatar (keep Kai SVG from reference), name (persona ref), `AI Language Tutor`, presence dot + `Ready to talk` / `statusMessage` / `Kai Speaking…` / `Listening…`. Props: `status, statusMessage, persona`.
- `ChatStream.vue`: `id="chatStream"` div `flex-1 overflow-y-auto py-4 space-y-4 pr-1 chat-scroll-mask`. Renders `messages[]`: Kai bubbles `bg-white border-slate-200/60 rounded-2xl rounded-tl-sm max-w-[85%] sm:max-w-[70%]` with `K` avatar; user bubbles `bg-blue-100/80 border-blue-200/60 rounded-br-sm` right-aligned. Streaming bubble shows pulse + auto-scroll if pinned to bottom (my call: only auto-scroll when already within 48px of bottom, else show “jump to latest” — prevents yanking while reading). Initial greeting bubble when empty: “Hi! I'm Kai. 👋 What would you like to talk about today?”
- `PttHintCard.vue`: gradient pill. Desktop: 3D `SPACE` keycap (`keycap-3d`, pressed state on `isTalking`) + “Hold to speak, release to send”. Mobile: ping dot + “Press and hold mic to speak”. Right: `Voice Ready` idle badge vs `Listening` recording badge with 3 mini `audio-bar`s. Hidden when `micMode!=='ptt'` (as reference).
- `InputBar.vue`: white rounded bar with mic btn (`micBtn`, Pointer Events pressTalk/releaseTalk, rose highlight while `isTalking`), text input (`messageInput`, placeholder per mode: ptt “Type a message or press Spacebar to speak…”, openmic “Listening continuously…”, text “Type your response here…”), waveform preview (`soundWavePreview`, 5 bars scaled by `displayedVolume`, my call: `hidden sm:flex`), send btn (`sendBtn`, only in text mode, blue circle).
- `ModeSwitcher.vue` + `InterruptToggle.vue` in footer row: 3-seg `bg-slate-200/80 p-1 rounded-2xl` PTT / Open mic / Text; active `bg-white text-blue-600 shadow-xs`. Interrupt card `bg-white border rounded-2xl` with bolt icon + checkbox styled switch bound to `allowInterruption`. Both switchable mid-call (existing `watch(micMode)` ends stale open-mic turn; keep).
- `ResetModal.vue`: `resetConfirmModal` overlay `bg-slate-900/50 backdrop-blur-xs`, card with Cancel / Reset Now. Confirm → `endCall()` + `clearMessages()` + reset focus transcript + close modal. Cancel / backdrop / Escape closes.
- `FocusMode.vue`: fullscreen `bg-[#060b17]` with `focus-glow-orb`, header (back btn, `Focus Mode / Kai AI Tutor`, timer `focusTimer` `00:MM:SS` from call start), center canvas `waveformCanvas` + `focusSpeakerTag` + `focusTranscribeText` (mirrors streaming bubble text, quoted), footer neon mic `focusMicBtn` (same PTT handlers, rose when `isTalking`). Waveform: 3 layered sine strokes (`rgba(56,189,248,.75)` etc.) with `amp` from real volumes — `isTalking ? userVolume*scale : aiVolume*scale` clamped, fallback idle 10-18px as reference; `requestAnimationFrame` loop started on open, cancelled on close; resize re-inits canvas width. Timer `setInterval` cleared on close (as reference).

### 7.2 `useLiveSession.ts` changes (no protocol change)

- Add `export type ChatMsg = { id:number; role:'kai'|'user'|'system'; text:string; streaming:boolean }`, `messages = ref<ChatMsg[]>([])`, `clearMessages()` (seeds greeting), `focusSpeaker` + `focusText` computed or refs mirroring streaming bubble (my call: derive from `messages` last streaming item to avoid dual source).
- Replace single-string growth with turn-aware append: on `transcript {speaker,message}` → if last msg `role!==speakerMapped` or `!streaming`, push new `{streaming:true}`; else `last.text += (endsWithSpace?'':' ')+message`. Keep existing `MAX_TRANSCRIPT_CHARS=500` per-bubble cap? My call: cap per bubble at 1000 chars, keep max 100 bubbles (drop oldest) to bound DOM; keep legacy `transcript` ref updated as `last.text` for compat with old UI during migration, then remove.
- On `turn_complete` → mark all `streaming=false`. On `interrupted` → mark Kai streaming `false`, push new empty user streaming bubble ready for barge-in text. On local `sendText(text)` → immediately push `{role:'user', text, streaming:false}` (optimistic) then WS send (my call: optimistic keeps text mode snappy; backend echo if any will merge into next user bubble via speaker check, not duplicate because we finalize user bubble on send).
- On PTT release mock? Remove reference fake `spokenPhrases`/`kaiResponses` entirely.
- Keep `status`, `currentStatus` (`listening`/`speaking` derived from `player.isPlaying || aiTurnActive`), `isTalking` watch (turn_start/turn_end + guards), `micMode` watch, barge-in debounce, `resolveWsUrl`, cleanup. Expose `messages, clearMessages, focusSpeaker, focusText` alongside existing returns.
- `displayedVolume` computed stays in component: `status==='speaking' ? aiVolume : (isMuted||(ptt&&!isTalking) ? 0 : userVolume)`.

### 7.3 Wiring table (reference id → Vue)

`openFocusModeBtn`→emit open-focus; `closeFocusModeBtn`→close; `settingsBtn/closeSettingsBtn`→toggle; `topResetBtn/cancelResetBtn/confirmResetBtn`→modal; `modePtt/modeOpenMic/modeText`→`micMode`; `pttHintCard/recordingBadge/pttIdleBadge/spaceKeycap`→`isTalking`+`status`; `micBtn/focusMicBtn`→`pressTalk/releaseTalk` (Pointer Events + `setPointerCapture`, global `mouseup/pointerup/blur` release); Space keydown/up only when `mode==='ptt'` and activeElement not input; `messageInput` Enter→`sendText`; `sendBtn` visible only text mode; `interruptToggle`→`allowInterruption`; `chatStream` auto-scroll; `waveformCanvas`→volumes; `focusTimer`→elapsed.

### 7.4 Styling tokens

Copy reference `<style>`: Inter import, scrollbar 6px, `audio-bar` bounceWave 1.2s, `keycap-3d` + pressed, `focus-glow-orb`, `chat-scroll-mask`. Tailwind classes verbatim where possible; replace `shadow-xs` (CDN v3-ism) with `shadow-sm` if Tailwind v3 build errors (my call: prefer `shadow-sm` to keep build green, visual same).

## 8. Left to Builder (no need to ask)

- Exact SFC file names under `app/components/chat/` (suggested above).
- Canvas scaling factor from `0-100` volume to px amp, bar heights.
- Auto-scroll threshold (suggest 48px), “jump to latest” button style.
- Persona avatar variants for Elena/Kenji (suggest initial-letter circles, keep Kai SVG for Kai).
- Timer format `00:MM:SS` starting at call start (replace reference hardcoded `00:03:42` + `222s` seed with `0`).
- Keep `StatusIndicator.vue`? My call: delete or repurpose inside `TutorHeader`; do not keep separate dark pill.

## 7.5 Call lifecycle — Start / Idle / Reset (builder check Q1/Q5, my call)

Reference has no Start button but Chrome requires `player.initContext()` on a user gesture and mic needs permission. Resolved as:

- `idle`: Chat shows one static greeting bubble (role `system`, text “Hi! I'm Kai. 👋 What would you like to talk about today?”) + centered CTA `Start Speaking Practice` (reuses old emerald pill style but light-theme adapted) + language/level selectable. `TopNav` Focus button disabled in `idle`/`connecting`/`error` (my call: `opacity-50 pointer-events-none`), settings enabled, Reset hidden in `idle`.
- `startCall()` (from CTA or focus empty-state CTA): clears system greeting, sets `status connecting`, opens WS with `?lang=&level=` snapshot, timer base = WS `onopen` time (my call). On first `status listening`, no static bubble remains; real backend `greetPrompt` audio + `transcript kai` creates first real Kai bubble.
- `connecting` / `reconnecting`: keep `messages[]` intact (do not clear on transparent resume), show status banner in `TutorHeader` (“Reconnecting to Kai without starting over…”). Timer keeps running.
- `error`: show rose banner (as current `CallInterface`), keep history, show `Try Again` CTA which calls `startCall()`.
- Reset confirm (`confirmResetBtn`): `endCall()` + `clearMessages()` back to idle system greeting + timer reset to `00:00:00` + close Focus if open. Does NOT auto-restart (my call: avoids quota burn + preserves gesture requirement).
- Focus when idle: cannot open via disabled button; if already open and call ends/errors, Focus shows inline `Start` CTA + flat waveform (amp 2px idle line, no fake animation — satisfies no-fake-waveform anti-goal).

## 7.6 Third mic mode `text` (builder check Q2, my call)

Current TS type is `'open_mic' | 'push_to_talk'`. Extend to `'open_mic' | 'push_to_talk' | 'text'`.

- In `text`: recorder may stay running for permission continuity but all mic chunks are gated/dropped (same path as `PTT not held`), no `turn_start`/`turn_complete` ever sent, `isTalking` forced `false` and Space/PTT handlers no-op, mic button disabled (`opacity-50`), `displayedVolume` forced `0`, barge-in disabled (no mic to trigger it; playback continues until `turn_complete`). WS stays open for `text_chunk` + `audio`/`transcript`.
- `watch(micMode)`: existing open-mic turn-end logic kept; add if switching into `text` with `openTurnActive`, send `sendTurnEnd('mode-switch-to-text')` then reset turn state (same as current mode-switch).
- `watch(isTalking)`: guard `if (micMode!=='push_to_talk') return` already exists for release; add same guard for press so stuck Text→PTT switches cannot fire stale `turn_start`.

## 7.7 Transcript → messages reducer guarantees (builder check Q3, answered from `backend/internal/gemini/client.go` + `session.go`)

Backend facts (no backend change): `client.go readLoop` calls `OnTranscription(speaker,text)` from three incremental sources — `serverContent.modelTurn.parts[].text` → `kai`, `outputTranscription.text` → `kai`, `inputTranscription.text` → `user`. These are incremental tokens, not full-turn replaces. `session.go` forwards each as `{type:transcript, speaker, message}` in arrival order, interleaved with `{type:audio}`. `turnComplete` → `{type:turn_complete}`. `interrupted` → `{type:interrupted}`. `text_chunk` input via `SendRealtimeText` does NOT echo back as `user` transcript (only audio `InputTranscription` echoes voice).

Reducer rules:

- Incremental concat with single space (keep existing `appendTranscript` spacing logic, applied per-bubble not global string).
- Speaker change → finalize previous (`streaming=false`) + push new `{streaming:true}`.
- Same speaker → append to last streaming bubble; if last is finalized (after `turn_complete`), start new bubble (prevents merging separate turns).
- `turn_complete` → mark all `streaming=false`.
- `interrupted` → finalize interrupted Kai bubble in place (keep partial text, append `…` if cut mid-sentence — my call), `player.stopAll()`, next `user` transcript starts new bubble.
- Optimistic `sendText(text)`: immediately push `{role:'user', text, streaming:false}`; backend will NOT echo it, so no duplicate. Voice user turns: on PTT press push placeholder `{role:'user', text:'', streaming:true}`; on `InputTranscription` fill it; if no `InputTranscription` arrives (model with transcription omitted — see `SendSetupWithResume` comment that `inputAudioTranscription` is unsupported on `gemini-3.8-live v1alpha`), placeholder shows “🎤 Voice message…” (my call) until Kai responds, then finalized. Never invent STT text.
- Cap: 1000 chars per bubble, 100 bubbles max (drop oldest, keep greeting pinned? my call: drop oldest non-greeting). Keep legacy `transcript` ref as derived `last streaming text` for compat during migration, remove after.
- Reconnect: `messages[]` never cleared on `reconnecting`; `aiTurnActive` preserved so orb does not flicker.

## 7.8 Settings timing + canonical values (builder check Q4, answered from `backend/cmd/server/main.go`)

`main.go /ws/live` reads `?lang=&level=` once at Upgrade; `NewSession` defaults `English`/`Intermediate` if empty. Therefore:

- Language/Level edits apply next-call-only. UI: enabled in `idle`/`error`, disabled (`opacity-50`) in `connecting`/`listening`/`speaking`/`reconnecting`. Changing in idle updates `targetLanguage`/`userLevel` refs used on next `startCall`. No auto `endCall+startCall` (would lose history + burn quota).
- Canonical lists (my call: keep current code values to avoid prompt drift): Language `English, Japanese, Spanish, German, French, Mandarin Chinese`; Level `Beginner, Intermediate, Advanced`. Reference `Japanese/Spanish/English/French` subset maps 1:1; `German` + `Mandarin Chinese` retained in popover. `Difficulty` labels show `Beginner (A1-A2)` etc. but values stay `Beginner` etc.
- Persona `Kai/Elena/Kenji`: UI-only, swaps header name + avatar initial only. Voice `Alloy/Echo/Fable/Nova`: UI-only local ref for future `voiceName` wiring; backend fixed `Aoede` via `cfg.VoiceName`.

## 7.9 Greeting ownership (builder check Q6, answered from `session.go OnSetupComplete`)

Backend sends real greeting every new session via `greetPrompt` (“Greet me warmly in {lang}…” → audio + `kai` transcript). Resolved as:

- Idle empty-state: static system bubble (no audio, role `system` styled as Kai bubble) + Start CTA.
- `startCall()`: `clearMessages()` removes system bubble (empty list).
- First real `transcript kai` creates first Kai bubble. No duplication. If WS fails before greeting, error banner shows, history stays empty, `Try Again` CTA shown.

## 9. Verification

- `npm run dev` + backend `go run ./cmd/server`: idle shows system greeting + Start CTA, Focus disabled. Start → WS `?lang=&level=` snapshot, status connecting → listening, real Kai greeting audio + Kai bubble streams incrementally, timer from WS open. PTT Space hold shows Listening badge + keycap pressed, release sends `turn_complete` and user voice placeholder appears (filled if `InputTranscription` arrives). Kai audio plays + Kai streaming bubble grows, `interrupted` freezes partial with `…`. Text mode send creates immediate user bubble, mic disabled, volume 0. Reset clears to idle greeting, timer reset, Focus closed. Focus overlay waveform amplitude follows real volumes, flat 2px line when idle, timer ticks, Escape/back closes.
- `npm run build` passes (no TS errors on new `messages` types, `micMode` union extended).
- Mobile 360px + desktop 1280px: no horizontal overflow, footer not covering chat (chat mask fade visible), PTT hint switches to touch text.
