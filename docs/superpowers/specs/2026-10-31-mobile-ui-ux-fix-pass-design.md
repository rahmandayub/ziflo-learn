# Design Specification: Mobile UI/UX Fix Pass for Ziflo (360px - 768px)

**Date:** 2026-10-31  
**Status:** Approved  
**Target:** Eliminate layout breakage, crowding, and transcript truncation across mobile viewport widths (360px, 390px, 430px, 768px), while maintaining the warm cream and coral identity and existing test integrity.

---

## 1. Intent & Context
Previous implementation passes introduced the inline correction block, grammar tip chip, staged "Try saying…" suggestion bar, live notes, saved corrections drawer, and the 4-state mic/header. However, reviewing mobile viewports (~390px and down to 360px) revealed significant crowding and layout defects:
1. **Header Overlap Bug**: The "Ziflo" wordmark is obscured by the Kai avatar, the status text is truncated by the Saved button, and brand, avatar, status, Saved, and End compete in a single cramped row.
2. **Grammar Tip Column Squeeze**: The yellow tip chip is squeezed into a tall, narrow column (~8 lines) because the icon, rule text, and 3 buttons share one horizontal flex row.
3. **Turn Fragmentation and Truncated Original Line**: When speaking, user turns are prematurely finalized on PTT release or silence before Gemini's STT chunks finish arriving, splitting turns across multiple bubbles (e.g., "I prefer" in bubble 1, "spending my time indoor" in bubble 2). The correction bubble shows "spending my time ~~indoor~~" while the corrected line reads "I prefer spending my time indoors.", preventing complete comparison.
4. **Misleading Explanations & Ambiguous Stage-1 Suggestions**: Grammatical explanations sometimes omit parts of speech (e.g. adverb vs. adjective for indoors/indoor). Stage-1 help suggestions show instructions formatted as quotes rather than clear hints.
5. **Help Panel Screen Real Estate**: The help panel dominates small screens without internal scroll boundaries, displacing the chat stream, and has adjacent touch targets under 44px.

---

## 2. Goals & Anti-Goals

### Goals
- **Clean 2-Zone Mobile Header (<768px)**:
  - Hide the "Ziflo" text wordmark below `md` (<768px).
  - Left zone: Kai avatar (36×36px), persona name, and live status indicator with `min-width: 0`, `text-overflow: ellipsis`, and `white-space: nowrap`.
  - Right zone: Compact 44×44px bookmark button with item count badge (capped at `9+`, hidden when `0`, dynamic `aria-label`) plus the End session button (≥44px hit target, compact icon+label or icon-only at ≤360px) with ≥8px separation.
  - Safe-area insets (`env(safe-area-inset-top)`).
- **Integrated Correction Bubble & Grammar Tip**:
  - Merge the grammar tip into the user correction bubble directly under the corrected sentence instead of a detached yellow chip.
  - Subtle warm tinted background (`#FFFBF0` / `bg-amber-50/60` with soft border) matching the cream identity.
  - Row 1: Lightbulb icon + full-width rule text.
  - Row 2: Action buttons (Why?, Save, Got it) wrapping naturally, each with ≥44×44px touch target and WCAG AA contrast.
  - "Why?" accordion expands correct/incorrect examples inside the bubble with `aria-expanded`.
  - Auto-collapse older tips when a new correction arrives.
- **Transcript Integrity & Complete Rendering**:
  - Fix the turn reducer in `useLiveSession.ts` so consecutive user speech chunks before an AI response always append to the active user bubble, eliminating turn fragmentation.
  - Render the full original transcript in the struck-through line and the full `corrected_full` below it without truncation.
  - Enhance backend analysis prompt to require explicit parts of speech (adjective vs adverb, noun vs verb) and provide correct/incorrect examples.
- **Tidy, Bounded Help Suggestions Panel**:
  - Max height capped at ~35vh on mobile with internal scroll.
  - Stage 1 labeled "Hint" (lightbulb icon, non-quoted suggestion); Stage 2 labeled "Start with…"; Stage 3 labeled "Try saying…".
  - Stage dots indicator (e.g. 1 of 3) instead of large pill.
  - Language toggle button labeled "ID" / "EN" with translate icon and `aria-pressed`.
  - "Give me more time" button (≥44px tall) extending silence timer (+6s) with toast feedback.
- **Visual Consistency & Touch Ergonomics**:
  - Unified bookmark icon (outline = unsaved, filled = saved) across Header, Tip, Side Panel, and Drawer.
  - Adaptive hint: "Tap to talk" on touch devices (`@media (hover: none) and (pointer: coarse)`), "Hold Space or tap to talk" on desktop.
  - Mobile chat text size optimized (16px, line-height 1.5) to fit more content comfortably.
  - Bottom safe-area inset (`env(safe-area-inset-bottom)`).

### Anti-Goals
- Do not remove or hide the Saved corrections feature.
- Do not alter the WebSocket message protocol in a way that breaks existing clients.
- Do not use loud full-yellow cards for grammar tips on mobile.

---

## 3. Approaches Considered & Trade-offs

### Approach A: Compact 44×44px Bookmark Icon Button in Top Header (Selected & Approved)
- **Design**: Left zone has avatar + name + status; right zone has a 44×44px bookmark button with numeric badge (`9+` max) and End button (≥44px target).
- **Pros**: Saved corrections is a core learning capability accessible in 1 tap from anywhere in the call. Takes minimal space (~44px) and leaves ample space (>180px) for tutor status at 360px.
- **Cons**: Requires tight spacing tuning on 360px screens (resolved by icon-only End button at ≤360px with min 8px spacing).

### Approach B: Move Saved Button into Settings Popover Only (Rejected)
- **Design**: Strip Saved button from header; access saved corrections only through settings gear modal.
- **Why Rejected**: Hiding a primary learning loop behind a settings popover creates friction and degrades learner engagement.

---

## 4. Detailed Component Design

### 4.1 Header (`app/components/chat/TopNav.vue`)
- Below 768px (`md:`):
  - Brand mark/wordmark: Hide `span.text-2xl` wordmark; hide or omit mark on mobile so Left zone starts cleanly with the Kai avatar + name + status.
  - Left zone (`flex-1 min-w-0 flex items-center gap-2`):
    - Kai avatar (36×36px on mobile, 40×40px on desktop)
    - Persona name ("Kai")
    - Status dot (colored pulse)
    - Status text (`text-xs font-semibold text-ink/80 truncate` with mobile-shortened labels: "Listening…", "Kai speaking…", "Thinking…")
  - Right zone (`flex items-center gap-2.5 shrink-0`):
    - Bookmark button: 44×44px hit target, rounded-full, border border-border bg-white text-coral, relative positioning.
      - Bookmark icon: consistent 16×16px SVG outline / fill.
      - Count badge: absolute top-0 right-0 -translate-y-1 translate-x-1 min-w-[18px] h-[18px] px-1 rounded-full bg-coral text-white text-[10px] font-bold flex items-center justify-center pointer-events-none (visible when `savedCount > 0`, capped at `9+`).
      - Dynamic `aria-label`: `Saved corrections, ${savedCount} items`.
    - End button:
      - Mobile (≤380px): Compact 44×44px icon button with hung-up phone icon and `aria-label="End session"`.
      - Tablet/Desktop (>380px): Pill button with icon + "End" / "Exit" label.
  - Insets: `pt-[max(1rem,env(safe-area-inset-top))]`.

### 4.2 Integrated Correction Bubble (`app/components/chat/ChatStream.vue`)
- Inside user bubble when `msg.correction || (msg.analysis && msg.analysis.status === 'corrected')`:
  - 1. Original sentence: Full transcript rendered with strikethrough error spans (`text-ink-muted line-through decoration-rose-400`).
  - 2. Corrected sentence: Dedicated block with green check icon and bold success span for corrected words.
  - 3. Grammar Tip Sub-section (nested within bubble):
    - Subtle divider (`border-t border-amber-200/50 mt-2.5 pt-2`).
    - Tinted background (`bg-amber-50/50 rounded-xl p-2.5 sm:p-3 border border-amber-200/60`).
    - Row 1: Lightbulb emoji/icon + full rule text (`text-xs sm:text-[13px] font-medium text-ink leading-relaxed`).
    - Row 2: Action buttons row (`flex items-center justify-end gap-2 mt-2 pt-1 border-t border-amber-200/40`):
      - "Why?" button: toggles inline accordion (`aria-expanded`, min 44×44px touch area).
      - Bookmark button: 44×44px touch area, unified bookmark SVG, toggles save with tooltip.
      - "Got it" button: text button with AA contrast (`text-ink-muted hover:text-ink font-semibold`), min 44×44px touch area, dismisses tip.
    - Accordion details: animated smooth height collapse with correct/incorrect examples and Indonesian toggle.
  - Auto-collapse: when a new correction message arrives, set earlier messages' `expandedTips[prevId] = false`.

### 4.3 Turn Aggregation Fix (`app/composables/useLiveSession.ts`)
- In `appendChatMessage(speaker, text)`:
  - If `role === 'user'` and the last message in `messages.value` is already a `user` bubble and no `kai` message has intervened:
    - Always append `text` to `last.text` (with clean single-space joining, respecting character limit), regardless of whether `last.streaming` was temporarily false.
    - Keep `last.text` unified so that subsequent STT parts form the complete sentence.
- When `learning_feedback` arrives:
  - Target the active user message.
  - If `analysis.original` contains more complete transcript than `target.text`, update `target.text` to `analysis.original` so the UI has the full utterance.
  - Ensure `splitFullCorrection` preserves all prefix/suffix words in `originalSegments` and `correctedSegments`.

### 4.4 Prompt & Suggestion Validator (`backend/` & `app/utils/analysisValidator.ts`)
- **Backend Prompt (`backend/internal/gemini/client.go`)**:
  - Update grammatical explanation instructions:
    - "When the error is an adjective/adverb or noun/verb confusion, state both word classes explicitly in the rule (e.g., ''indoors' is an adverb (stay indoors); 'indoor' is an adjective before nouns (indoor activities)')."
    - "If unsure of a formal rule, simply describe what changed ('Changed 'indoor' to 'indoors'') rather than inventing an inapplicable rule."
    - "Stage 1 suggestions MUST be conversational guiding hints or ideas for the learner (e.g. 'Think about activities to beat the heat indoors'), NEVER a first-person quoted utterance."
- **Frontend Validator (`app/utils/analysisValidator.ts`)**:
  - Add validator for stage 1 suggestions: rejects/transforms items formatted as first-person quoted sentences (`/^["']?I\s+/i`) into hints.

### 4.5 Help Panel Refinements (`app/components/chat/HelpSuggestionsBar.vue`)
- Limit max height to `max-h-[35vh]` with `overflow-y-auto`.
- Header row:
  - Left: Lightbulb + Stage dots (● ○ ○ for Stage 1, ● ● ○ for Stage 2, ● ● ● for Stage 3) + stage header ("Hint", "Start with…", "Try saying…").
  - Right: Language toggle (`ID` / `EN` with icon and `aria-pressed`) + Close button (44×44px, min 8px spacing).
- Actions:
  - Primary: "More help →" to advance stage.
  - Secondary: "Give me more time" button (≥44px tall) replacing the small link, extending the silence timer (+6s) with a toast confirmation ("OK, take your time").
- Border separator to input controls.

### 4.6 Visual Polish & Touch Ergonomics
- Touch detection: `@media (hover: none) and (pointer: coarse)` changes footer helper text to "Tap to talk".
- Chat text sizing: 16px (`text-base`) on mobile with `leading-relaxed`, expanding to 18px on desktop (`sm:text-lg`).
- Unified bookmark SVG across all components.
- Safe-area bottom padding (`pb-[max(1rem,env(safe-area-inset-bottom))]`).

---

## 5. Verification Plan

### Automated Tests
1. **Header Layout & Mobile Specifications** (`tests/topnav-design.test.mjs`):
   - Asserts mobile view hides wordmark.
   - Asserts 2-zone layout (left status with truncate/ellipsis, right bookmark + end).
   - Asserts bookmark button has 44px hit area, item count badge, dynamic `aria-label`.
   - Asserts safe-area top inset support.
2. **Integrated Correction Bubble** (`tests/chat-stream-design.test.mjs`):
   - Asserts grammar tip is rendered within the correction bubble.
   - Asserts action buttons meet 44px hit targets and WCAG AA contrast.
   - Asserts accordion `aria-expanded` and correct/incorrect examples.
3. **Turn Reducer & Full Transcript Preservation** (`tests/live-session-reducer.test.mjs` & `tests/analysis-parser-validator.test.mjs`):
   - Test: multiple user transcript chunks arriving after `sendTurnEnd` merge into the single user turn.
   - Test: `splitFullCorrection` when `original` and `corrected_full` differ in prefix/suffix renders both in full without truncation.
4. **Stage 1 Validator & Suggestion Formatting** (`tests/analysis-parser-validator.test.mjs`):
   - Asserts stage-1 suggestions reject/normalize first-person sentences into hints.
5. **Node Test Suite & Build**:
   - `node --test tests/*.test.mjs`
   - `cd backend && go test ./...`
   - `npm run build`

