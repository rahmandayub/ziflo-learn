# UI/UX & Correction Quality Pass 2 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Deliver a comprehensive second pass for Ziflo fixing correction accuracy (full-sentence corrected output, multi-span highlighting, strict and accurate rules, non-answer handling), color semantics, scroll area and "Jump to latest" placement, Live Notes panel linking and deduplication, page layout, and silence-triggered scaffolded help ("Suggest next response").

**Architecture:**
- **Analysis Contract & Reducer:** Expand the Gemini Live `report_learning_feedback` schema and backend session handling to return full corrected sentences with error span breakdowns, strict grammatical rules, and accurate Indonesian hints. Maintain backward compatibility for existing `correction` and `feedback` fields. Implement client-side parser, validation (discarding malformed or contradictory payloads), and multi-span highlighting.
- **Visual Semantics & Styling:** Replace stacked strikethrough/background with single-treatment muted strikethrough on original text, and neutral dark text with bold success-green (`--color-success` / `emerald-700`) on corrected spans. Fix padding and punctuation attachment.
- **Scroll & Layout:** Position "Jump to latest" in the layout flow above mic controls with >=12px clearance and an 80px scroll threshold; shorten the mask fade to <=24px. Center chat column with fixed 320px side panel when open, and full-center when collapsed. Disable Nuxt DevTools.
- **Live Notes Panel:** Link each note to its source message bubble with scroll-to and focus highlighting; reduce duplication; add synchronized bookmark states; add contextual rotating speaking tips and clean collapse toggle.
- **Scaffolded Help:** Add `useHelpSuggestions` composable and `/api/suggest-help` endpoint with silence timer (pausing outside listening, resetting on voice activity), 3-stage nudges, level configs (beginner/intermediate/advanced), cancellation on speech, and non-sending "Try saying…" read-aloud chips.

**Tech Stack:** Nuxt 4 (Vue 3, Tailwind CSS), Go (Gorilla WebSocket, Gemini Live API), Node.js test runner (`node --test`), Go standard testing (`go test`).

**Spec:** User request in `<USER_REQUEST>` prompt.

## Global Constraints

- Preserve warm cream (`#FAF7F2`) + coral (`#FF654A`) identity and design system tokens.
- Never use red/coral for correct text; reserve coral for errors, mic, and brand accent. Correct spans use success-green with WCAG AA contrast.
- Maintain backward compatibility on backend messages so existing clients and tests do not break.
- Punctuation must remain attached to words without detached spacing.
- All interactive elements must be keyboard accessible with visible focus rings and proper ARIA labels.
- Respect `prefers-reduced-motion` across all animations and smooth scrolls.
- Run `npm run build`, `node --test tests/*.test.mjs`, and `cd backend && go test ./...` after each task.

## Review Focus

1. **Multi-error full sentence correction:** Sentences with multiple errors (e.g., "I usually night owl, but I'm enjoying must be a morning person") must display the complete grammatical sentence with all changed spans highlighted in bold green, not just a single patched phrase.
2. **Meta utterances labeled not_applicable:** Phrases like "I'm still stuck", "I don't know", and "Can you repeat?" must receive `status: "not_applicable"`, never show a "Looks good" chip, and immediately trigger scaffolded help.
3. **Punctuation attachment:** When the corrected span ends a sentence (e.g., "morning person."), the period must remain directly attached to "person", not spaced away as "person .".
4. **Scaffolded help does not auto-send:** Clicking a "Try saying…" suggestion chip must display the sentence for the user to read aloud; it must never send it automatically as a user message. Spoken turns using help must be flagged as `assisted`.
5. **Jump to latest clearance:** The "Jump to latest" button must stay above the bottom controls in normal layout flow and never overlap the text of the last message bubble.

---

### Task 1: Analysis Contract, Backend Prompt & Client-side Validator

**Files:**
- Create: `app/utils/analysisValidator.ts`
- Modify: `backend/internal/gemini/types.go:175-194`
- Modify: `backend/internal/gemini/client.go:85-135,275-308,425-445`
- Modify: `backend/internal/session/session.go:545-565`
- Modify: `backend/internal/gemini/client_test.go:8-32`
- Test: `tests/analysis-parser-validator.test.mjs`

**Interfaces:**
- Produces:
  ```ts
  export interface ErrorSpan {
    span_original: string
    span_corrected: string
    category: 'verb_form' | 'missing_verb' | 'article' | 'preposition' | 'word_order' | 'tense' | 'agreement' | 'word_choice' | 'spelling' | 'other'
    rule: string
    example_correct: string
    example_incorrect: string
    rule_id_hint?: string
  }

  export interface TurnAnalysis {
    status: 'correct' | 'corrected' | 'not_applicable'
    original: string
    corrected_full: string
    errors: ErrorSpan[]
  }

  export function parseAndValidateAnalysis(raw: any, userText: string): TurnAnalysis | null
  export function isMetaUtterance(text: string): boolean
  export function splitFullCorrection(original: string, correctedFull: string, errors: ErrorSpan[]): {
    originalSegments: { text: string; isError: boolean }[]
    correctedSegments: { text: string; isChanged: boolean }[]
  }
  ```

- [ ] **Step 1: Write failing test in `tests/analysis-parser-validator.test.mjs`**
  Assert validation behavior:
  - Valid multi-error sentence parses correctly.
  - `corrected_full === original` normalizes to `status: "correct"`.
  - Discard/null fallback when errors are listed but `corrected_full` does not reflect them or when payload is malformed.
  - Meta utterances ("I'm still stuck", "I don't know", "can you repeat?") recognized as `not_applicable`.
  - Segment splitter attaches punctuation properly (e.g. "person." has "." attached to "person").

- [ ] **Step 2: Run test to verify it fails**
  Run: `node --test tests/analysis-parser-validator.test.mjs`
  Expected: FAIL (module not found).

- [ ] **Step 3: Implement `app/utils/analysisValidator.ts`**
  Implement parsing, validation, meta-utterance detection, and clean segmentation keeping punctuation attached.

- [ ] **Step 4: Update Go backend types and prompt**
  In `backend/internal/gemini/types.go`:
  - Add `ErrorDetail` and update `ServerMessage` with `Status`, `Original`, `CorrectedFull`, `Errors` while keeping `Correction` and `Feedback` for backwards compatibility.
  In `backend/internal/gemini/client.go`:
  - Update `buildTools()` schema to include `status`, `original`, `corrected_full`, `errors`.
  - Update system prompt with:
    - Full-sentence corrected output requirement.
    - Self-verification pass to re-check corrected sentence.
    - Accurate, general, one-sentence rules with concrete correct/incorrect examples.
    - Meta utterance `not_applicable` instruction.
    - Kai instructions: do not presuppose unstated facts, confirm ambiguous points, provide concrete scaffolding (simpler restatement + sentence starter) when user is stuck.
  - In `readLoop()` dispatch full payload to `OnLearningFeedback`.
  In `backend/internal/session/session.go`:
  - Forward the full `TurnAnalysis` payload over WebSocket while preserving backward compatibility.

- [ ] **Step 5: Run Go and Node tests**
  Run: `cd backend && go test ./...`
  Run: `node --test tests/analysis-parser-validator.test.mjs`
  Expected: All PASS.

---

### Task 2: Reducer & Correction Block Styling (Priority 1 & 2)

**Files:**
- Modify: `app/composables/useLiveSession.ts:20-43,764-793,814-818`
- Modify: `app/components/chat/ChatStream.vue:209-245,274-285`
- Modify: `tests/ui-ux-improvements.test.mjs`
- Modify: `tests/chat-stream-design.test.mjs`
- Test: `tests/learning-feedback-reducer.test.mjs`

**Interfaces:**
- Consumes: `TurnAnalysis`, `parseAndValidateAnalysis`, `splitFullCorrection` from `app/utils/analysisValidator.ts`
- Produces: `ChatMsg` with `analysis?: TurnAnalysis`, `feedbackStatus: 'pending' | 'good' | 'corrected' | 'not_applicable'`

- [ ] **Step 1: Write test in `tests/learning-feedback-reducer.test.mjs` for analysis attachment and not_applicable**
  Test that `useLiveSession` stores `msg.analysis`, sets `feedbackStatus: 'not_applicable'` for meta utterances, and doesn't display "Looks good" for `not_applicable`.

- [ ] **Step 2: Run test to verify it fails**
  Run: `node --test tests/learning-feedback-reducer.test.mjs`
  Expected: FAIL.

- [ ] **Step 3: Update `useLiveSession.ts`**
  - Add `analysis?: TurnAnalysis` to `ChatMsg`.
  - In `learning_feedback` socket handler: parse and validate analysis. If status is `not_applicable`, set `feedbackStatus = 'not_applicable'`. If `corrected`, attach full analysis, set `feedbackStatus = 'corrected'`.
  - In `turn_complete`: only transition `pending` to `good` if `feedbackStatus !== 'not_applicable'` and message has genuine non-meta content.

- [ ] **Step 4: Update `ChatStream.vue` bubble styling**
  - Original utterance: single strikethrough with `line-through text-ink-muted decoration-rose-400 font-normal`, no filled background. Render inline with attached punctuation.
  - Corrected line: neutral dark text (`text-ink`), with changed spans in **bold + success green** (`text-emerald-700 font-bold bg-emerald-50/70 px-1 rounded-sm`).
  - "CORRECTED" badge: neutral or success-green (`text-emerald-700`), not red.
  - Reduce bottom padding so no awkward empty gap remains.
  - "Looks good" chip scoped to grammar ("Grammar looks good" or "Looks good"), hidden on `not_applicable`.
  - Update expandable explanation to use model-supplied rule, Indonesian hint, and examples directly from `analysis.errors[0]`.

- [ ] **Step 5: Update tests that asserted old red styling**
  Update `tests/chat-stream-design.test.mjs` and `tests/ui-ux-improvements.test.mjs` to assert the new green/neutral styling.

- [ ] **Step 6: Run tests and build**
  Run: `node --test tests/*.test.mjs && npm run build`
  Expected: PASS.

---

### Task 3: Chat Scroll Area & "Jump to Latest" Placement (Priority 3)

**Files:**
- Modify: `app/components/chat/ChatStream.vue:14-17,65-87,403-422`
- Modify: `app/components/chat/ChatPage.vue:155-205`
- Modify: `app/app.vue:340-352`
- Test: `tests/scroll-and-jump.test.mjs`

- [ ] **Step 1: Write test in `tests/scroll-and-jump.test.mjs`**
  Verify:
  - Scroll threshold is set to >=80px (`PIN_THRESHOLD_PX = 80`).
  - "Jump to latest" container is positioned above controls with layout clearance (not absolute overlapping message bubbles).
  - Mask fade gradient is <= 24px (`calc(100% - 24px)`).
  - Bottom spacer clearance accommodates controls and jump button.

- [ ] **Step 2: Run test to verify it fails**
  Run: `node --test tests/scroll-and-jump.test.mjs`
  Expected: FAIL.

- [ ] **Step 3: Implement scroll area and Jump-to-latest adjustments**
  - In `ChatStream.vue`: adjust `PIN_THRESHOLD_PX = 80`. Position the Jump to latest button in the flow above the footer, centered, with >= 12px clearance.
  - In `app.vue`: change `.chat-scroll-mask` from `calc(100% - 14px)` to `calc(100% - 24px)` so the fade is short and never covers the last line of text.
  - Adjust bottom padding of the scroll area to prevent any overlap.

- [ ] **Step 4: Run tests and verify**
  Run: `node --test tests/scroll-and-jump.test.mjs && npm run build`
  Expected: PASS.

---

### Task 4: Live Notes Panel Redesign & Interaction (Priority 4)

**Files:**
- Modify: `app/components/chat/DesktopSidePanel.vue`
- Modify: `app/composables/useSavedCorrections.ts`
- Modify: `app/components/chat/ChatStream.vue`
- Test: `tests/desktop-side-panel.test.mjs`

**Interfaces:**
- Emits: `(e: 'scroll-to-msg', messageId: number): void`
- Props: `messages: ChatMsg[]`

- [ ] **Step 1: Write test in `tests/desktop-side-panel.test.mjs`**
  Verify:
  - Clicking a correction emits or triggers scroll to `messageId`.
  - Corrections display `corrected_full` with bold changed spans, without strikethrough.
  - Bookmark state uses outline for unsaved, filled accent for saved, with `aria-pressed`.
  - Clear collapse toggle with `aria-expanded` and label/tooltip ("Hide notes" / "Show notes").
  - Collapsed view has a badge displaying correction count.
  - Contextual rotating Speaking Tip based on error category or state.

- [ ] **Step 2: Run test to verify it fails**
  Run: `node --test tests/desktop-side-panel.test.mjs`
  Expected: FAIL.

- [ ] **Step 3: Implement `DesktopSidePanel.vue` enhancements**
  - Store `messageId: msg.id` for each correction item.
  - Implement click handler to scroll to `#msg-${msg.id}` using `scrollIntoView({ behavior: prefersReducedMotion ? 'auto' : 'smooth' })`, set focus (`tabindex="-1"`), and add temporary highlight ring (`ring-2 ring-coral/60` for 1.5s).
  - Compact item display: category tag, `corrected_full` with changed spans bolded, one-line rule. "Why?" toggle for example pair.
  - Bookmark toggle sync with `useSavedCorrections`. Outline bookmark icon when unsaved, filled coral when saved, `aria-pressed`, tooltip ("Save"/"Saved"), brief toast or feedback.
  - Typography: body text >= 13px, labels >= 12px, WCAG AA contrast.
  - Collapse button: clear icon + "Hide notes" tooltip and label, `aria-expanded`. When collapsed: small tab with badge count.
  - Contextual speaking tip: compute recent error category (e.g. `verb_form`, `missing_verb`) or state ("stuck") to choose tip, fall back to rotating list, with dismiss button.

- [ ] **Step 4: Run tests and verify**
  Run: `node --test tests/desktop-side-panel.test.mjs && npm run build`
  Expected: PASS.

---

### Task 5: Layout & Polish (Priority 5)

**Files:**
- Modify: `app/components/chat/ChatPage.vue`
- Modify: `app/components/chat/DesktopSidePanel.vue`
- Modify: `nuxt.config.ts`
- Modify: `app/app.vue`
- Test: `tests/layout-and-polish.test.mjs`

- [ ] **Step 1: Write test in `tests/layout-and-polish.test.mjs`**
  Verify:
  - `nuxt.config.ts` has `devtools: { enabled: false }` outside development.
  - Side panel uses warm cream background tone (`bg-canvas` or `bg-[#FAF7F2]`) with subtle border.
  - Chat column is centered in available space when panel is open and full-center when collapsed.
  - Thin, hover-revealed scrollbar with spacing.

- [ ] **Step 2: Run test to verify it fails**
  Run: `node --test tests/layout-and-polish.test.mjs`
  Expected: FAIL.

- [ ] **Step 3: Implement layout adjustments**
  - In `nuxt.config.ts`: disable devtools in production (`devtools: { enabled: false }`).
  - In `ChatPage.vue`: adjust desktop layout container so the side panel has fixed width (320px) and the chat column centers cleanly in the remaining space.
  - In `DesktopSidePanel.vue`: soften background to warm cream (`bg-canvas border-l border-border/80`).
  - Add spacing between chat scrollbar and side panel.
  - Ensure uniform font family (`font-ui`) across user and Kai bubbles.

- [ ] **Step 4: Run tests and verify**
  Run: `node --test tests/layout-and-polish.test.mjs && npm run build`
  Expected: PASS.

---

### Task 6: Suggest-Next-Response (Scaffolded Help) Feature (Priority 6)

**Files:**
- Create: `backend/internal/gemini/suggest.go`
- Create: `backend/internal/gemini/suggest_test.go`
- Modify: `backend/cmd/server/main.go`
- Create: `app/composables/useHelpSuggestions.ts`
- Create: `app/components/chat/HelpSuggestionsBar.vue`
- Modify: `app/components/chat/InputBar.vue`
- Modify: `app/components/chat/ChatPage.vue`
- Test: `tests/help-suggestions-timer.test.mjs`

**Interfaces:**
- Produces:
  ```ts
  export interface HelpSuggestion {
    text: string
    translation_id?: string
  }

  export interface HelpPayload {
    stage: 1 | 2 | 3
    suggestions: HelpSuggestion[]
  }

  export function useHelpSuggestions(options: {
    status: Ref<SessionStatus>
    conversationState: Ref<ConversationState>
    userLevel: Ref<string>
    topic: Ref<string>
    messages: Ref<ChatMsg[]>
    isMuted: Ref<boolean>
    isTalking: Ref<boolean>
  }): {
    currentSuggestions: Ref<HelpSuggestion[]>
    currentStage: Ref<number>
    isRequesting: Ref<boolean>
    triggerHelpManually: () => void
    advanceStage: () => void
    dismissHelp: () => void
    toggleTryWithoutHelp: () => void
    tryWithoutHelp: Ref<boolean>
    playSuggestionAudio: (text: string) => void
    markSpokenAsAssisted: (msgId: number) => void
  }
  ```

- [ ] **Step 1: Write backend tests in `backend/internal/gemini/suggest_test.go`**
  Test generation logic for help suggestions:
  - Generates structured response `{ stage, suggestions: [...] }`.
  - Level configurations: Beginner has short complete sentences with ID translation; Intermediate has starters; Advanced has challenge/argument keywords.

- [ ] **Step 2: Implement backend endpoint `/api/suggest-help`**
  - In `backend/internal/gemini/suggest.go`: implement structured helper calling Gemini (or returning cached/level-based structured suggestion fallback if API key or network is offline).
  - In `backend/cmd/server/main.go`: register `/api/suggest-help` with CORS support for allowed origins.

- [ ] **Step 3: Write frontend timer unit tests in `tests/help-suggestions-timer.test.mjs`**
  Test `useHelpSuggestions`:
  - Timer runs only in `listening` state.
  - Pauses during `ai_speaking` and `thinking`.
  - Resets on voice activity (`isTalking` or audio energy).
  - Ignores when `isMuted`.
  - Meta utterances trigger immediate help.
  - Timeouts reflect user level: beginner ~7s, intermediate ~11s, advanced ~17s.
  - Advancing stages 1 -> 2 -> 3 without repeating the same stage for the same question.

- [ ] **Step 4: Implement `app/composables/useHelpSuggestions.ts`**
  - Implement the timer, adaptive latency tracking, caching by question + level, staged transitions, `AbortController` cancellation upon user speech, and `speechSynthesis` audio playback for beginner level.
  - Implement `markSpokenAsAssisted` to flag user messages as `assisted: true`.

- [ ] **Step 5: Implement `HelpSuggestionsBar.vue` & Integrate into `InputBar.vue`**
  - Dedicated suggestion bar placed above mic controls (in layout flow, never overlapping bubbles).
  - Labeled "Try saying…", renders suggestion chips.
  - Clicking a chip displays the text for the learner to read aloud (does NOT send).
  - Beginner audio button ("tap to hear").
  - "More help" button to advance stage.
  - "Try without help" toggle raising the timeout.
  - Manual "Need help?" button near mic when no suggestion is currently shown.
  - Respects `prefers-reduced-motion` and supports full keyboard navigation.

- [ ] **Step 6: Run tests and build**
  Run: `cd backend && go test ./... && node --test tests/help-suggestions-timer.test.mjs && npm run build`
  Expected: PASS.

---

### Task 7: Accessibility & Full Verification

**Files:**
- Modify: `app/components/chat/ChatStream.vue`
- Modify: `app/components/chat/DesktopSidePanel.vue`
- Modify: `app/components/chat/InputBar.vue`
- Modify: `app/components/chat/SessionSummaryModal.vue`
- Test: `tests/accessibility-and-summary.test.mjs`

- [ ] **Step 1: Write accessibility & summary tests**
  - Verify `aria-live="polite"` region for new corrections and help suggestions.
  - Verify `prefers-reduced-motion` for scroll-to-highlight, chip animations, waveform.
  - Verify assisted sentences are tracked and shown in session summary.

- [ ] **Step 2: Implement any remaining accessibility gaps**
  - Ensure polite ARIA live announcements for new suggestions and corrections.
  - Verify WCAG AA contrast tokens on all text and backgrounds.
  - In `SessionSummaryModal.vue`: display count of assisted responses if any were used during the session.

- [ ] **Step 3: Run full verification suite**
  Run: `npm run build`
  Run: `node --test tests/*.test.mjs`
  Run: `cd backend && go test ./...`
  Expected: All PASS with 0 failures.

