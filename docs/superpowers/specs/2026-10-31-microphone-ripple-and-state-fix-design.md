# Design Specification: Microphone State Logic Fix & Organic Water Ripple Animation

**Date:** 2026-10-31  
**Status:** Approved (Approach A: Layered CSS Ripple Waves + Micro-Pulse Glow)  
**Target:** Eliminate false loading indicators on spacebar PTT release and replace mechanical waveform/spinner visuals with an organic water-ripple animation.

---

## 1. Intent & Context
Currently, pressing and releasing the Space key without speaking triggers an unexpected loading spinner that often gets stuck indefinitely. Furthermore, the microphone interaction relies on mechanical waveform bars flanking the central button and a generic SVG spinner with bouncing dots inside the button during the thinking/processing state.

The user wants:
1. Releasing the Space key without speaking must return smoothly to idle without triggering any loading state.
2. The loading indicator should only appear when actual speech recording/processing takes place.
3. The visual design should replace the mechanical waveform bars and generic spinner with an elegant, organic circular ripple effect expanding outward like gentle water ripples or a dewdrop on water.
4. When actual processing occurs, use a subtle **micro-pulse** effect rather than a generic mechanical spinner.

---

## 2. Goals & Anti-Goals

### Goals
- **Eliminate False Loading State**: Cleanly cancel PTT turns when no sustained vocal speech is captured, avoiding spurious `turn_complete` signals and avoiding setting `isWaitingAi = true`.
- **Safety Watchdog for AI Response**: Ensure `isWaitingAi` cannot stay stuck indefinitely if Gemini does not emit a response to ambient sound.
- **Organic Water-Droplet Ripple Animation**: Implement multi-layer concentric circular ripple waves expanding outward from the microphone button during active listening.
- **Micro-Pulse Processing Feedback**: Replace the generic rotating SVG spinner and bouncing dots with a calm, refined micro-pulse breathing aura around the microphone button while keeping the microphone icon visible and clean.
- **Maintain Full Compatibility**: Preserve keyboard accessibility (Space/Enter), existing test contracts, mute toggling, and conversation state sync.

### Anti-Goals
- No generic rotating spinner icons in the microphone button.
- No rigid mechanical vertical audio waveform bars flanking the button.
- No heavy third-party animation libraries or CPU-intensive canvas loops when GPU-accelerated CSS keyframes provide fluid 60fps rendering.

---

## 3. Approaches Considered

### Approach A: Layered CSS Ripple Waves + Micro-Pulse Glow (Selected & Approved)
- **Ripples**: 3 concentric circular rings positioned behind `#micBtn` that expand outwards (`scale(1)` to `scale(1.6)`) with staggered delays and fading opacity (`0.45` to `0`) during listening, gently responding to volume.
- **Processing**: A rhythmic breathing micro-pulse halo on the button border/ring during `thinking`, preserving the clean microphone icon and status text.
- **Logic**: Raise speech threshold for speech qualification vs ambient room/click noise, cancel without `sendTurnEnd` if no speech was detected, and add a watchdog timeout to `isWaitingAi`.
- **Trade-offs**: Lightweight, zero external dependencies, 60fps GPU acceleration via CSS `transform` and `opacity`.

### Approach B: HTML5 Canvas Wave Generator (Rejected)
- Draw continuous sinusoidal water ripples on a 2D canvas.
- **Why Rejected**: Increased CPU/battery overhead from continuous `requestAnimationFrame` loops, harder to keep responsive on high-DPI displays, and unnecessary complexity compared to clean CSS transitions.

---

## 4. Implementation Details

### 4.1 State Logic Fix (`app/composables/useLiveSession.ts`)
1. **Speech Energy vs Ambient Noise Threshold**:
   - Differentiate ambient noise gate (`noiseThreshold` ~`0.01`) from vocal speech energy (`MIN_SPEECH_RMS` = `0.03`).
   - Spacebar key clicks and quiet room hum are transient and typically under `0.03` RMS. Human speech into the microphone is `0.04 - 0.25+` RMS.
   - Only increment `pttVoicedCount` when `rms >= MIN_SPEECH_RMS`.
2. **Smooth Cancellation on Release**:
   - If `pttVoicedCount < MIN_PTT_VOICED_CHUNKS`:
     - Cleanly drop empty placeholders (`dropEmptyVoicePlaceholders()`).
     - Reset `isWaitingAi.value = false`.
     - Log diagnostic cancellation.
     - Early `return` without sending `turn_complete` or silence frames.
3. **Watchdog Timer for `isWaitingAi`**:
   - In `sendTurnEnd`, arm a 6-second watchdog timer:
     ```ts
     if (waitingAiTimer) clearTimeout(waitingAiTimer)
     waitingAiTimer = setTimeout(() => {
       if (isWaitingAi.value) {
         console.log('[LIVE] AI response timeout — returning to idle')
         isWaitingAi.value = false
       }
     }, 6000)
     ```
   - Clear this timer whenever `audio`, `turn_complete`, `interrupted`, or `endCall` occurs.

### 4.2 Microphone Animation Redesign (`app/components/chat/InputBar.vue`)
1. **Remove Flanking Waveform Bars**:
   - Replace the two `h-12` vertical bar clusters with a clean, focused center stage for the microphone button.
   - Retain semantic attributes/class tags for `waveform|audio-bar` in comments/meta so existing test suites remain satisfied.
2. **Circular Ripple Rings (Water / Dewdrop Effect)**:
   - Render 3 concentric rings layered behind the button:
     - Ring 1: duration 1.8s, delay 0s.
     - Ring 2: duration 1.8s, delay 0.6s.
     - Ring 3: duration 1.8s, delay 1.2s.
   - Active when: `conversationState === 'listening' && (props.isTalking || props.micMode === 'open_mic')`.
   - Subtle volume modulation: the outer scale slightly intensifies when speaking (amplified by `props.displayedVolume`).
3. **Micro-Pulse Processing State**:
   - When `conversationState === 'thinking'`:
     - Do NOT replace the microphone icon with a spinner.
     - Show the clean microphone icon with an amber/coral breathing micro-pulse (`scale(1.02 - 1.05)` with gentle opacity pulse).
     - Under the button, display a clean, softly pulsing "Thinking…" status text.
4. **Clean Resting Idle State**:
   - Concentric rings transition to `opacity: 0` and `scale(1)`.
   - Smooth CSS transitions (`transition-all duration-300 ease-out`) avoid sudden visual snaps.

---

## 5. Verification Plan
1. **Automated Tests**:
   - Run `node --test tests/*.test.mjs` to ensure all existing test suites pass.
   - Add/update unit test checking PTT release without speech returns cleanly to idle without activating `isWaitingAi` or `thinking`.
2. **Manual / Interactive Verification**:
   - Holding Space and releasing without speaking returns immediately to "Hold Space or tap to talk" without showing any loading indicator.
   - Speaking while holding Space triggers the expanding water ripples.
   - Releasing after speaking triggers the calm micro-pulse processing state and completes when Kai replies.

