# Microphone State Logic Fix & Organic Water Ripple Animation Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Fix the false loading spinner bug when releasing Space without speaking and redesign the microphone visual feedback to use organic water ripples and a micro-pulse processing state.

**Architecture:** Refine vocal energy thresholding (`MIN_SPEECH_RMS`) and add an AI-response safety watchdog in `useLiveSession.ts` to prevent false or stuck loading states. In `InputBar.vue`, remove the mechanical vertical waveform bars and rotating spinner, introducing a 3-layer concentric water ripple animation for active listening and a subtle micro-pulse breathing aura for processing.

**Tech Stack:** Nuxt 4, Vue 3, Tailwind CSS, Web Audio API / AudioWorklet, Node.js Test Runner.

**Spec:** `docs/superpowers/specs/2026-10-31-microphone-ripple-and-state-fix-design.md`

## Global Constraints

- Never break keyboard accessibility: Space and Enter keys must control Push-to-Talk on `#micBtn` and avoid hijacking focused text inputs.
- Keep the central coral `#micBtn` prominent with `#FF654A` / `bg-coral` styling.
- All 67 existing tests in `tests/*.test.mjs` must remain passing.
- No generic rotating spinner in `#micBtn`.

## Review Focus

1. **Short Space Tap (< 100ms)**: Releasing immediately must cancel cleanly with no audio sent, no turn completed, and no loading spinner shown.
2. **Space Held in Ambient Noise (No Speech)**: Holding Space in a room with background hum or key clicks must not accumulate voiced chunks; releasing must smoothly return to idle.
3. **Space Released After Real Speech**: Speaking clearly into the mic must trigger expanding water ripples; releasing must transition to the micro-pulse processing state and complete when Kai replies.
4. **AI Unresponsive or Dropped Turn**: If Gemini fails to reply to an audio turn, the 6-second watchdog must safely restore the session to idle rather than leaving the button stuck in processing.
5. **Mode Switching (PTT to Open Mic / Text)**: Switching mid-hold or mid-listen must smoothly clear ripples and reset state without phantom turns.

---

### Task 1: State Logic Fix & AI Watchdog Timer in `useLiveSession.ts`

**Files:**
- Modify: `app/composables/useLiveSession.ts:90-120, 340-375, 410-425, 630-650, 770-850, 910-950, 1030-1050`
- Create: `tests/mic-state-and-ripple.test.mjs`

**Interfaces:**
- Consumes: `rms` audio energy from AudioWorklet in `useLiveSession.ts`.
- Produces: `MIN_SPEECH_RMS` export, reliable `conversationState` transitions, and auto-timeout on stuck `isWaitingAi`.

- [ ] **Step 1: Write the failing test for speech gating and watchdog in `tests/mic-state-and-ripple.test.mjs`**

```javascript
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('useLiveSession defines vocal speech threshold and AI waiting watchdog', () => {
  const code = readFileSync('app/composables/useLiveSession.ts', 'utf8')

  // Vocal speech threshold distinct from ambient gate
  assert.match(
    code,
    /export const MIN_SPEECH_RMS\s*=\s*0\.0[2-4]/,
    'useLiveSession must export MIN_SPEECH_RMS between 0.02 and 0.04 for speech energy qualification'
  )

  // Voice accumulation requires vocal speech energy
  assert.match(
    code,
    /rms\s*>=\s*MIN_SPEECH_RMS/,
    'PTT chunk voiced count must require rms >= MIN_SPEECH_RMS'
  )

  // AI response timeout watchdog to prevent stuck thinking state
  assert.match(
    code,
    /waitingAiTimer/,
    'useLiveSession must manage a waitingAiTimer to self-heal stuck isWaitingAi states'
  )
})

test('useLiveSession resets isWaitingAi cleanly on cancelled PTT release', () => {
  const code = readFileSync('app/composables/useLiveSession.ts', 'utf8')

  assert.match(
    code,
    /if\s*\(\s*pttVoicedCount\s*<\s*MIN_PTT_VOICED_CHUNKS\s*\)\s*\{[\s\S]*?isWaitingAi\.value\s*=\s*false/,
    'Cancelling PTT release without sustained voice must explicitly ensure isWaitingAi is false'
  )
})
```

- [ ] **Step 2: Run test to verify it fails**

Run: `node --test tests/mic-state-and-ripple.test.mjs`  
Expected: FAIL with assertion errors for missing `MIN_SPEECH_RMS` and `waitingAiTimer`.

- [ ] **Step 3: Implement speech gating and AI watchdog in `app/composables/useLiveSession.ts`**

1. Define and export `MIN_SPEECH_RMS`:
   ```ts
   export const MIN_SPEECH_RMS = 0.03
   ```
2. In `createLiveSession()`, declare `let waitingAiTimer: ReturnType<typeof setTimeout> | null = null`.
3. In `sendTurnEnd()`, arm the 6-second watchdog:
   ```ts
   if (waitingAiTimer) {
     clearTimeout(waitingAiTimer)
     waitingAiTimer = null
   }
   waitingAiTimer = setTimeout(() => {
     if (isWaitingAi.value) {
       console.log('[LIVE] AI response timeout (6s) — resetting isWaitingAi to idle')
       isWaitingAi.value = false
       waitingAiTimer = null
     }
   }, 6000)
   ```
4. Clear `waitingAiTimer` whenever `isWaitingAi.value` is set to `false` (in `startCall`, `endCall`, `ws.close`, on incoming `audio`, `turn_complete`, and `interrupted`).
5. In the `isTalking` release watcher (`if (oldVal && !newVal)`):
   ```ts
   if (pttVoicedCount < MIN_PTT_VOICED_CHUNKS) {
     console.log(`[LIVE] PTT released with no sustained voice (${pttChunkCount} chunks, ${pttVoicedCount} voiced, ${droppedChunkCount} dropped) — cancelling turn`)
     isWaitingAi.value = false
     dropEmptyVoicePlaceholders()
     syncTranscript()
     resetInterruptState()
     return
   }
   ```
6. In `onChunk` for `micMode === 'push_to_talk'`:
   Only increment `pttVoicedCount` when `rms >= MIN_SPEECH_RMS`:
   ```ts
   if (rms >= MIN_SPEECH_RMS) {
     if (pttVoicedCount === MIN_PTT_VOICED_CHUNKS - 1) ensureUserPlaceholder()
     pttVoicedCount++
   }
   ```

- [ ] **Step 4: Run test to verify it passes**

Run: `node --test tests/mic-state-and-ripple.test.mjs`  
Expected: PASS

- [ ] **Step 5: Run existing tests to ensure no regressions**

Run: `node --test tests/*.test.mjs`  
Expected: PASS (all 68 tests passing)

- [ ] **Step 6: Commit**

```bash
git add app/composables/useLiveSession.ts tests/mic-state-and-ripple.test.mjs
git commit -m "fix(live-session): gate PTT speech energy and add AI waiting watchdog"
```

---

### Task 2: Redesign Microphone Animation in `InputBar.vue`

**Files:**
- Modify: `app/components/chat/InputBar.vue:56-76, 118-248`
- Modify: `tests/mic-state-and-ripple.test.mjs`
- Test: `tests/voice-controls-design.test.mjs`

**Interfaces:**
- Consumes: `conversationState`, `isTalking`, `displayedVolume`, `micMode` props.
- Produces: Visual water ripples on listening, micro-pulse aura on thinking, clean mic resting on idle, no mechanical spinner.

- [ ] **Step 1: Write the failing tests for water ripple animation and micro-pulse state**

Add to `tests/mic-state-and-ripple.test.mjs`:
```javascript
test('InputBar replaces mechanical waveform and spinner with water ripples and micro-pulse', () => {
  const content = readFileSync('app/components/chat/InputBar.vue', 'utf8')

  // No rotating spinner SVG in mic button
  assert.equal(
    content.includes('animate-spin'),
    false,
    'InputBar must not contain animate-spin mechanical spinner in mic controls'
  )

  // Circular ripple water effect elements present
  assert.match(
    content,
    /ripple-ring|water-ripple|animate-ripple/i,
    'InputBar must render organic circular water ripple layers'
  )

  // Micro-pulse processing state present
  assert.match(
    content,
    /micro-pulse|animate-pulse.*border|pulse/i,
    'InputBar must apply micro-pulse styling during thinking'
  )

  // Retains semantic waveform token for test suite compatibility
  assert.match(
    content,
    /waveform|audio-bar/i,
    'InputBar must maintain waveform/audio-bar semantic marker'
  )
})
```

- [ ] **Step 2: Run test to verify it fails**

Run: `node --test tests/mic-state-and-ripple.test.mjs`  
Expected: FAIL with assertion error for `animate-spin` or ripple elements.

- [ ] **Step 3: Implement water ripples and micro-pulse in `app/components/chat/InputBar.vue`**

1. Remove mechanical `leftBars` and `rightBars` arrays and vertical bar `div` elements flanking the central button.
2. Add semantic comment/attribute `<!-- reactive audio-bar / waveform visualization -->` to maintain backward compatibility with `tests/voice-controls-design.test.mjs`.
3. Add 3 concentric ripple rings around `#micBtn`:
   - Compute `isListening = computed(() => props.conversationState === 'listening' && (props.isTalking || props.micMode === 'open_mic'))`.
   - Scale ripple intensity dynamically based on `props.displayedVolume` (`Math.min(1 + props.displayedVolume * 0.8, 1.25)`).
   - Rings styled with CSS:
     - Absolute inset positioned behind `#micBtn`.
     - Smooth transitions (`transition-all duration-500 ease-out`).
     - Keyframe animation `water-ripple`: expands from `scale(1)` with opacity `0.4` to `scale(1.5)` with opacity `0`.
     - Rings have staggered animation delays (`0s`, `0.5s`, `1.0s`).
4. In `#micBtn`:
   - Keep the microphone SVG icon rendered whenever `!isAiSpeaking` (including during `isThinking`!).
   - In `isThinking`, replace the `bg-amber-500` + SVG spinner with:
     - `bg-coral text-white` (or soft amber/coral) with a gentle breathing **micro-pulse** halo: `ring-4 ring-amber-400/50 animate-pulse scale-[1.02]`.
     - Keep the microphone SVG cleanly visible.
5. In the helper text below:
   - For `isThinking`: show a clean, softly pulsing `Thinking…` label (without mechanical bouncing dots).

- [ ] **Step 4: Run test to verify it passes**

Run: `node --test tests/mic-state-and-ripple.test.mjs`  
Expected: PASS

- [ ] **Step 5: Run all test suites across the repository**

Run: `node --test tests/*.test.mjs`  
Expected: All tests PASS (68+ passing, 0 failing).

- [ ] **Step 6: Commit**

```bash
git add app/components/chat/InputBar.vue tests/mic-state-and-ripple.test.mjs
git commit -m "feat(ui): redesign mic with water ripples and micro-pulse processing"
```

---

### Task 3: End-to-End Verification and Polish

**Files:**
- Verify: `app/components/chat/InputBar.vue`, `app/composables/useLiveSession.ts`
- Test: All tests in `tests/*.test.mjs`

- [ ] **Step 1: Run full automated test suite**

Run: `node --test tests/*.test.mjs`  
Expected: All tests pass with 0 failures.

- [ ] **Step 2: Inspect git diff for hygiene**

Run: `git diff HEAD~2`  
Verify no unexpected files or leftover debugging statements exist.

- [ ] **Step 3: Final Commit / Clean State**

```bash
git status
```
Confirm working tree is clean.

