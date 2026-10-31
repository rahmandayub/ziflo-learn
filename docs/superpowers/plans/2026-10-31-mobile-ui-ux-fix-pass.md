# Mobile UI/UX Fix Pass Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Fix layout breakage, component crowding, turn fragmentation, and linguistic inaccuracy on mobile viewports (360px–430px) for Ziflo's English-practice chat.

**Architecture:** Convert `TopNav.vue` into a strict 2-zone header with compact 44×44px bookmark and End buttons. Fix turn aggregation in `useLiveSession.ts` to prevent premature finalization and transcript truncation. Merge the grammar tip into `ChatStream.vue`'s correction bubble as an accordion sub-section. Refine `HelpSuggestionsBar.vue` with bounded height and stage clarity.

**Tech Stack:** Vue 3 / Nuxt 4, Tailwind CSS, TypeScript, Go 1.22 (backend Gemini Live client), Node test runner (`node --test`).

**Spec:** `docs/superpowers/specs/2026-10-31-mobile-ui-ux-fix-pass-design.md`

## Global Constraints
- Target widths: 360px, 390px, 430px, 768px, and phone landscape.
- Touch target minimum: 44×44px with ≥8px separation between adjacent interactive controls.
- Theme tokens: Canvas (`#FAF7F2`), surface (`#FFFFFF`), coral (`#FF654A`), ink (`#14213D`), ink-muted (`#545E75`).
- WCAG AA contrast for all secondary text, buttons, and captions.
- Zero breaking changes to backend WebSocket contract (`gemini.ServerMessage` / `report_learning_feedback`).
- Insets: `env(safe-area-inset-top)` and `env(safe-area-inset-bottom)`.

## Review Focus
1. `360px` narrow viewport: Kai status text has `min-width: 0`, `truncate`, and never collides with End or Bookmark buttons.
2. Fragmented STT chunks: User speaks in multiple chunks; all merge into one user bubble and display the full original transcript in strikethrough.
3. Grammar explanation parts of speech: Confusion between adjective/adverb or noun/verb states both classes explicitly in the prompt and fallback rules.
4. Stage 1 help output: Stage 1 suggestions never appear as quoted first-person utterances; validator converts or rejects them cleanly.
5. Touch vs pointer detection: Touch devices show "Tap to talk"; desktop shows "Hold Space or tap to talk".

---

### Task 1: Mobile Header 2-Zone Layout and Compact Actions (`TopNav.vue`)

**Files:**
- Modify: `app/components/chat/TopNav.vue`
- Modify: `app/app.vue:163-175`
- Test: `tests/topnav-design.test.mjs`

**Interfaces:**
- Consumes: `useSavedCorrections` for item count, `props.status`, `props.conversationState`, `props.persona`.
- Produces: Emits `open-saved`, `end-call`, `request-reset`.

- [ ] **Step 1: Write the failing test for 2-zone header and compact bookmark button**

In `tests/topnav-design.test.mjs`, add assertions for:
- Wordmark `Ziflo` hidden on `<md` (has `hidden md:inline` or `hidden sm:inline`).
- Status container has `min-w-0` and `truncate`.
- Saved button has `aria-label` including item count (e.g. `Saved corrections, 0 items`), compact 44×44px hit area class (`w-11 h-11`), and numeric badge when count > 0 (e.g. `9+`).
- TopNav has `pt-[max(1rem,env(safe-area-inset-top))]` or safe-area styling.

- [ ] **Step 2: Run test to verify it fails**

Run: `node --test tests/topnav-design.test.mjs`
Expected: FAIL on new assertions.

- [ ] **Step 3: Implement 2-zone mobile header in `TopNav.vue`**

- Left zone: `flex-1 min-w-0 flex items-center space-x-2.5`:
  - Kai avatar (shrink-0, 36×36px, `w-9 h-9 sm:w-10 sm:h-10`)
  - Persona name (`text-sm font-bold text-ink shrink-0`)
  - Status dot (`w-2.5 h-2.5 rounded-full shrink-0`)
  - Status text (`text-xs font-semibold text-ink-muted truncate min-w-0 flex-1`)
- Right zone: `flex items-center space-x-2 shrink-0`:
  - Saved bookmark button: `w-11 h-11 rounded-full border border-border bg-white text-coral flex items-center justify-center relative cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/20`
    - SVG bookmark icon (16×16px)
    - Badge: `v-if="savedCount > 0"` positioned absolute top-0 right-0, showing count or `9+`.
    - Dynamic `aria-label="Saved corrections, ${savedCount} items"`
  - End button: `min-h-[44px] min-w-[44px] px-3 sm:px-4 py-2 rounded-full border border-rose-300 bg-rose-50/70 hover:bg-rose-100 text-rose-700 text-xs sm:text-sm font-semibold flex items-center justify-center space-x-1.5 transition`
    - Phone hung-up icon + `<span class="hidden xs:inline">End</span>` or `<span class="hidden sm:inline">End</span>` so 360px stays strictly non-overlapping.
- Apply safe-area inset top: `px-4 sm:px-10 pt-[max(1rem,env(safe-area-inset-top))] pb-3 sm:py-5`.

- [ ] **Step 4: Run test to verify it passes**

Run: `node --test tests/topnav-design.test.mjs`
Expected: PASS

- [ ] **Step 5: Run full test suite and build**

Run: `node --test tests/*.test.mjs && npm run build`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add app/components/chat/TopNav.vue tests/topnav-design.test.mjs
git commit -m "feat(header): implement 2-zone mobile layout with compact bookmark and safe-area insets"
```

---

### Task 2: Fix Turn Aggregation and Truncation in Reducer (`useLiveSession.ts` & `analysisValidator.ts`)

**Files:**
- Modify: `app/composables/useLiveSession.ts:250-320, 880-930`
- Modify: `app/utils/analysisValidator.ts:195-285`
- Test: `tests/live-session-reducer.test.mjs`
- Test: `tests/analysis-parser-validator.test.mjs`

**Interfaces:**
- Consumes: WebSocket `transcript` and `learning_feedback` events.
- Produces: `messages` array where user turns are not split into fragments and full original text is preserved in `originalSegments` and `correctedSegments`.

- [ ] **Step 1: Write failing tests for turn aggregation and full original preservation**

In `tests/live-session-reducer.test.mjs`:
- Test: Consecutive user speech chunks arriving after `finalizeUserVoiceTurn()` before Kai responds must append to the existing user message rather than spawning a second bubble.
In `tests/analysis-parser-validator.test.mjs`:
- Test: When `original` ("I prefer spending my time indoor") and `corrected_full` ("I prefer spending my time indoors.") differ in suffix/prefix, `splitFullCorrection` preserves all prefix and suffix words in full.

- [ ] **Step 2: Run tests to verify they fail**

Run: `node --test tests/live-session-reducer.test.mjs tests/analysis-parser-validator.test.mjs`
Expected: FAIL

- [ ] **Step 3: Update `appendChatMessage` in `app/composables/useLiveSession.ts`**

- When `speaker === 'user'`:
  - If `last && last.role === 'user'`:
    - Instead of creating a new bubble when `!last.streaming`, append incoming text to `last.text` (`last.text = last.text ? last.text + ' ' + text : text`).
    - Keep `last.feedbackStatus = 'pending'` and ensure it remains unified.
- When `learning_feedback` arrives:
  - If `analysis.original` is longer or more complete than `target.text`, synchronize `target.text = analysis.original`.
- In `splitFullCorrection`:
  - Ensure prefix words (e.g. "I prefer ") and suffix words are never dropped even if error spans are small subsets.

- [ ] **Step 4: Run tests to verify they pass**

Run: `node --test tests/live-session-reducer.test.mjs tests/analysis-parser-validator.test.mjs`
Expected: PASS

- [ ] **Step 5: Run full test suite and build**

Run: `node --test tests/*.test.mjs && npm run build`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add app/composables/useLiveSession.ts app/utils/analysisValidator.ts tests/live-session-reducer.test.mjs tests/analysis-parser-validator.test.mjs
git commit -m "fix(session): aggregate user speech turns cleanly and prevent transcript truncation"
```

---

### Task 3: Merge Grammar Tip into Correction Bubble with Accordion (`ChatStream.vue`)

**Files:**
- Modify: `app/components/chat/ChatStream.vue:240-410`
- Test: `tests/chat-stream-design.test.mjs`

**Interfaces:**
- Consumes: `msg.analysis`, `msg.correction`, `msg.feedback`, `useSavedCorrections`.
- Produces: Integrated single correction bubble containing corrected line + warm tinted tip sub-block with accordion.

- [ ] **Step 1: Write the failing tests for integrated grammar tip**

In `tests/chat-stream-design.test.mjs`:
- Assert the grammar tip is located inside the user correction bubble (`#msg-{id}` or inside the bubble markup).
- Assert the tip section uses subtle tinted styling (`border-t border-amber-200/50 bg-amber-50/50` or similar), not a loud detached full-yellow card.
- Assert action buttons have min 44×44px hit targets and "Got it" has WCAG AA contrast (`text-ink-muted hover:text-ink font-semibold`).
- Assert "Why?" button toggles accordion with `aria-expanded` and reveals correct/incorrect examples.

- [ ] **Step 2: Run test to verify it fails**

Run: `node --test tests/chat-stream-design.test.mjs`
Expected: FAIL

- [ ] **Step 3: Implement integrated grammar tip in `ChatStream.vue`**

- Move the tip UI inside the user bubble template under the corrected line.
- Use a soft divider (`border-t border-amber-200/60 mt-3 pt-2.5`).
- Sub-block container: `bg-amber-50/60 rounded-xl p-3 border border-amber-200/70 w-full mt-2`.
- Row 1: `flex items-start gap-2`:
  - Lightbulb icon (`text-base shrink-0 select-none`)
  - Full-width rule text (`text-xs sm:text-[13px] font-medium text-ink leading-relaxed flex-1 break-words`)
- Row 2: `flex items-center justify-end gap-2 mt-2 pt-1 border-t border-amber-200/40`:
  - "Why?" button (`min-h-[44px] min-w-[44px] px-3 py-1.5 rounded-full text-xs font-semibold bg-white text-ink border border-amber-300 shadow-2xs hover:bg-amber-50/50 cursor-pointer`)
  - Save button (`min-h-[44px] min-w-[44px] p-2 rounded-full border border-amber-300 text-coral bg-white hover:bg-amber-50/50 cursor-pointer`, unified bookmark SVG)
  - "Got it" button (`min-h-[44px] px-3 py-1.5 rounded-full text-xs font-semibold text-ink-muted hover:text-ink cursor-pointer`)
- Accordion section: `v-if="expandedTips[msg.id]"` with smooth height transition, `aria-expanded` attribute, and English/Indonesian toggle.
- Auto-collapse older tips when new correction arrives by watching `messages`.

- [ ] **Step 4: Run test to verify it passes**

Run: `node --test tests/chat-stream-design.test.mjs`
Expected: PASS

- [ ] **Step 5: Run full test suite and build**

Run: `node --test tests/*.test.mjs && npm run build`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add app/components/chat/ChatStream.vue tests/chat-stream-design.test.mjs
git commit -m "feat(chat): merge grammar tip into correction bubble with accessible accordion"
```

---

### Task 4: Enhance Grammar Explanation Accuracy & Parts of Speech (`backend/internal/gemini/client.go`)

**Files:**
- Modify: `backend/internal/gemini/client.go:134-150`
- Test: `backend/internal/gemini/client_test.go`

**Interfaces:**
- Consumes: Gemini Live pedagogical rules in system prompt.
- Produces: Model responses naming word classes (adjective vs adverb, noun vs verb) with correct/incorrect examples.

- [ ] **Step 1: Write test for updated system prompt rules**

In `backend/internal/gemini/client_test.go`:
- Test: Verify pedagogical rules contain the requirement for stating parts of speech on adjective/adverb and noun/verb confusions, and fall back to describing what changed.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd backend && go test -v ./internal/gemini -run TestPedagogicalRules`
Expected: FAIL

- [ ] **Step 3: Update `backend/internal/gemini/client.go`**

Update `pedagogicalRules` in `SendSetupWithResume`:
- "Accurate Explanations: State each rule generally and accurately. Whenever the error is an adjective/adverb or noun/verb confusion, state both word classes explicitly (e.g., ''indoors' is an adverb (stay indoors); 'indoor' is an adjective that comes before a noun (indoor activities)'). If unsure about a rule, describe simply what changed ('Changed 'indoor' to 'indoors'') rather than inventing an inapplicable rule."
- "Stage 1 suggestions: Provide 1-2 guiding hints or ideas for the learner. Never format stage 1 as a first-person quoted sentence."

- [ ] **Step 4: Run test to verify it passes**

Run: `cd backend && go test -v ./internal/gemini`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add backend/internal/gemini/client.go backend/internal/gemini/client_test.go
git commit -m "feat(gemini): enforce explicit parts of speech in grammar explanation prompt"
```

---

### Task 5: Help Panel Mobile Layout, Stage Dots, and "Give Me More Time" (`HelpSuggestionsBar.vue` & `analysisValidator.ts`)

**Files:**
- Modify: `app/components/chat/HelpSuggestionsBar.vue`
- Modify: `app/utils/analysisValidator.ts`
- Test: `tests/help-suggestions-timer.test.mjs`
- Test: `tests/analysis-parser-validator.test.mjs`

**Interfaces:**
- Consumes: `stage`, `suggestions`, `showIndonesian`, `tryWithoutHelp`.
- Produces: Staged guidance with stage dots, 35vh bounded height, "ID"/"EN" language toggle, and "Give me more time" button.

- [ ] **Step 1: Write failing tests for help suggestions bar and stage-1 validator**

In `tests/help-suggestions-timer.test.mjs` & `tests/analysis-parser-validator.test.mjs`:
- Assert stage-1 suggestions validator rejects or converts first-person quoted sentences into hints.
- Assert HelpSuggestionsBar displays stage dots (1 of 3) and stage labels ("Hint", "Start with…", "Try saying…").
- Assert "Give me more time" button exists with min 44px height and provides confirmation state.
- Assert language toggle button uses "ID" / "EN" text with `aria-pressed`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `node --test tests/help-suggestions-timer.test.mjs tests/analysis-parser-validator.test.mjs`
Expected: FAIL

- [ ] **Step 3: Implement stage-1 validator and `HelpSuggestionsBar.vue` refinements**

- In `app/utils/analysisValidator.ts`:
  - Add `validateStage1Suggestion(text: string): string` to normalize quoted first-person utterances into helpful hints.
- In `app/components/chat/HelpSuggestionsBar.vue`:
  - Container: Add `max-h-[35vh] overflow-y-auto border-t border-border/40` so it doesn't push chat out of view.
  - Header row:
    - Left: Lightbulb + Stage dots (3 small dots with current stage filled) + Stage label ("Hint" for 1, "Start with…" for 2, "Try saying…" for 3).
    - Right: Translate toggle button ("ID" / "EN" with translate icon, min 44×44px hit area, `aria-pressed`) + dismiss button (min 44×44px hit area, min 8px spacing).
  - Footer action:
    - Replace the underlined link with a secondary button: `Give me more time` (`min-h-[44px] px-4 py-2 rounded-full border border-border text-xs font-semibold text-ink bg-surface-soft hover:bg-border transition cursor-pointer`).
    - When clicked, show a brief feedback indicator ("✓ Extra time added (+6s)").

- [ ] **Step 4: Run tests to verify they pass**

Run: `node --test tests/help-suggestions-timer.test.mjs tests/analysis-parser-validator.test.mjs`
Expected: PASS

- [ ] **Step 5: Run full test suite and build**

Run: `node --test tests/*.test.mjs && npm run build`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add app/components/chat/HelpSuggestionsBar.vue app/utils/analysisValidator.ts tests/help-suggestions-timer.test.mjs tests/analysis-parser-validator.test.mjs
git commit -m "feat(help): add stage dots, 35vh bounded sheet, and give-me-more-time button"
```

---

### Task 6: Visual Consistency, Touch Detection, Contrast & Responsive QA

**Files:**
- Modify: `app/components/chat/InputBar.vue`
- Modify: `app/components/chat/ChatStream.vue`
- Modify: `app/components/chat/DesktopSidePanel.vue`
- Modify: `app/components/chat/SavedCorrectionsDrawer.vue`
- Test: `tests/voice-controls-design.test.mjs`
- Test: `tests/layout-and-polish.test.mjs`

**Interfaces:**
- Consumes: Media query `(pointer: coarse)` and CSS theme tokens.
- Produces: Polished mobile visual presentation, WCAG AA contrast, unified bookmark icons.

- [ ] **Step 1: Write tests for touch helper text and bookmark icon consistency**

In `tests/voice-controls-design.test.mjs`:
- Assert helper text accommodates touch devices ("Tap to talk" on coarse pointer).
In `tests/layout-and-polish.test.mjs`:
- Assert mobile chat font size is 16px (`text-base`).
- Assert safe-area bottom inset padding is applied to footer controls.

- [ ] **Step 2: Run tests to verify they fail**

Run: `node --test tests/voice-controls-design.test.mjs tests/layout-and-polish.test.mjs`
Expected: FAIL

- [ ] **Step 3: Implement visual polish and touch ergonomics**

- In `InputBar.vue`:
  - Detect touch device via window matchMedia `(pointer: coarse)` or responsive CSS class: show "Tap to talk" on touch devices; "Hold Space or tap to talk" on keyboard desktop.
  - Apply `pb-[max(1rem,env(safe-area-inset-bottom))]` on footer container.
- Unify bookmark icon SVG across `TopNav.vue`, `ChatStream.vue`, `DesktopSidePanel.vue`, and `SavedCorrectionsDrawer.vue` (`path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"`).
- Tune chat bubble typography: mobile uses `text-base` (16px) with `leading-relaxed`, desktop uses `sm:text-lg`.
- Raise contrast on all muted text (`text-ink-muted` is `#545E75`, meeting 6.1:1 on `#FAF7F2` and 6.5:1 on `#FFFFFF`).

- [ ] **Step 4: Run tests to verify they pass**

Run: `node --test tests/voice-controls-design.test.mjs tests/layout-and-polish.test.mjs`
Expected: PASS

- [ ] **Step 5: Run full test suite and build**

Run: `node --test tests/*.test.mjs && cd backend && go test ./... && cd .. && npm run build`
Expected: ALL PASS

- [ ] **Step 6: Commit**

```bash
git add app/components/chat/InputBar.vue app/components/chat/DesktopSidePanel.vue app/components/chat/SavedCorrectionsDrawer.vue tests/voice-controls-design.test.mjs tests/layout-and-polish.test.mjs
git commit -m "style: unify bookmark icon, add touch detection, and apply safe-area bottom inset"
```

---

### Task 7: Comprehensive Multi-Width QA & Documentation

**Files:**
- Create: `docs/superpowers/qa/2026-10-31-mobile-ui-ux-qa-report.md`

- [ ] **Step 1: Perform documented verification at widths 360, 390, 430, 768, and landscape**
- Check TopNav: zero overlap at 360px, status ellipsis works, bookmark and End buttons accessible.
- Check Correction Bubble: original and corrected lines fully visible without truncation, tip neatly nested.
- Check Help Panel: bounded height ≤35vh, "ID"/"EN" toggle, "Give me more time" button works.
- Check Jump to latest: floating pill never overlays chat text.
- Check `prefers-reduced-motion` compliance.

- [ ] **Step 2: Commit QA report and final changes**

```bash
git add docs/superpowers/qa/2026-10-31-mobile-ui-ux-qa-report.md
git commit -m "docs: add mobile UI/UX multi-width QA report"
```

