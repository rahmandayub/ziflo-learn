# Design Specification: Minimalist Welcome View

**Date:** 2026-10-29  
**Status:** Pending Approval  
**Target:** Replace immediate chat UI with a clean, focused welcome screen before starting a practice session.

---

## 1. Intent & Context
Currently, opening the application drops the user straight into an active-looking chat room with a static greeting bubble from Kai in `ChatStream`, a floating start button in the feed, and the full footer input bar. The user requested removing all chat UI prior to starting a conversation in favor of a clean, minimalist welcome screen.

---

## 2. Requirements & State Behavior

### A. View State Transition
- **Initial / Idle State (`messages.length === 0 && status === 'idle'`):**
  - Render the dedicated **Welcome View** centered in the main view.
  - Hide all chat components:
    - No `TutorHeader` in-call action controls.
    - No `ChatStream` (no greeting speech bubble or empty message container).
    - No `InputBar` (footer text input is hidden).
    - No `PttHintCard`.
  - Top navigation bar (`TopNav`) remains accessible for settings and mode options.

- **Active Session State (`status !== 'idle' || messages.length > 0`):**
  - Transitions to the active chat UI:
    - `TutorHeader` (monogram avatar, status pill, language meta, mute/end controls).
    - `ChatStream` (real-time streaming bubbles and live transcription).
    - Footer controls (`PttHintCard`, `InputBar`, mode switchers).

- **Post-Session State (Call ended, `status === 'idle' && messages.length > 0`):**
  - Keep the conversation history visible in `ChatStream` for user review.
  - Display a clean centered "Start New Practice" button.
  - Clicking "Reset" in top nav clears messages and returns the view to the initial Welcome View.

---

## 3. UI Component Details (Welcome View)
The Welcome View is vertically and horizontally centered with:
1. **Monogram Avatar Tile:**
   - Large squircle (`w-16 h-16 sm:w-20 sm:h-20 rounded-3xl bg-gradient-to-br from-slate-900 to-slate-800 text-white font-bold text-2xl sm:text-3xl flex items-center justify-center border border-slate-700/40 shadow-sm select-none`).
   - Dynamic initial based on current persona (`Kai` -> `K`, `Elena` -> `E`, `Kenji` -> `K`).
2. **Title & Context Stack:**
   - Heading: `Practice with {{ persona }}` (e.g. "Practice with Kai").
   - Subtitle: `Real-time AI voice partner for conversational fluency`.
   - Practice Context Badge: Clean pill showing `{{ targetLanguage }} · {{ userLevel }}` (e.g., `English · Intermediate`).
3. **Primary Action:**
   - Sleek CTA button: `"Start Conversation"` with clean mic/call outline icon.
   - Triggers `startCall()` on click.
4. **Design Quality:**
   - Minimalist, flat, elegant typography.
   - Zero generic clip art, emojis, or restless animations.

---

## 4. Approaches Considered
- **Approach A: Pure Minimalist Welcome (Selected):**
  - Centered card with monogram avatar, persona greeting, language context badge, and primary start button.
  - Leaves the workspace clean and distraction-free until the user chooses to converse.
- **Approach B: Welcome with Practice Topic Starters:**
  - Additional topic pills to pre-select conversation themes. Rejected by user in favor of pure minimalist view.

