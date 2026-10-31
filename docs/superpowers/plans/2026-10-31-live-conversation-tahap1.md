# Live Conversation Tahap 1 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Implement frontend-only fixes for live conversation screen (items 1,2,3,4,6,7,9,10,11,12), preserving brand and PTT behavior.

**Architecture:** Add single-source `useScreenState` composable mapping existing `status`/`conversationState`/`isTalking` to UI states; then simplify ChatStream, compact Hint, clarify translate, sync TopNav/InputBar, integrate tip into panel, polish layout/a11y. No backend changes, no PTT removal.

**Tech Stack:** Nuxt 4 + Vue 3 + Tailwind (canvas/coral tokens), Node:test file-content tests.

**Spec:** User message 2026-10-31 16:01 (Tahap 1 = items 1,2,3,4,6,7,9,10,11,12 frontend only; Tahap 2 = item 5 backend later; Tahap 3 = item 8 tap-toggle proposal only).

## Global Constraints

- Keep warm cream background, orange accent, rounded cards, Inter-style font; no brand redesign.
- Do not break save/bookmark, saved list, why-explanations, hint, translate.
- No new heavy dependencies; reuse design tokens/components.
- Friendly short encouraging copy.
- Do not delete push_to_talk; Tahap 3 is proposal only.
- Backward compatible with old correction payloads.

## Review Focus

- Recording with held Space still streams mic and shows Listening, not stuck Thinking.
- Rapid Kai interrupt then user talk does not leave dual streaming bubbles.
- Empty voice placeholder with noise-only hold never paints Voice note pill.
- Narrow <1280px viewport still reaches Live Notes content via bottom sheet/tab.
- prefers-reduced-motion disables ripples/pulses without breaking state dots.

---

### Task 1: Screen-state machine (items 1,7)

**Files:**
- Create: `app/composables/useScreenState.ts`
- Modify: `app/composables/useLiveSession.ts` (export helpers only if needed, no behavior change)
- Modify: `app/components/chat/TopNav.vue`
- Modify: `app/components/chat/InputBar.vue`
- Test: `tests/screen-state.test.mjs`

**Interfaces:**
- Consumes: `status: Ref<SessionStatus>`, `conversationState: Ref<ConversationState>`, `isTalking: Ref<boolean>`
- Produces: `useScreenState(opts) -> { screenState: ComputedRef<'idle'|'recording'|'processing'|'speaking'|'feedback'>, statusLabel: ComputedRef<string>, statusDotClass: ComputedRef<string> }`

Mapping (single source of truth):
- `idle` when conversationState idle/connecting/reconnecting/error/muted or status idle/error → gray dot `bg-ink-muted`, label Ready/Ended/Connecting per existing.
- `recording` when isTalking true and conversationState listening → pulsing red dot `bg-rose-600 animate-pulse`, label Listening….
- `processing` when conversationState thinking → amber spinner/dots, label Thinking….
- `speaking` when conversationState ai_speaking → sky/waveform, label `Kai is speaking…`.
- `feedback` when conversationState listening and !isTalking → neutral ready, shows corrections/tips.
- Only `recording` uses red dot.

- [ ] **Step 1: Write failing test** for mapping + dot/label agreement + red-only-when-recording.
- [ ] **Step 2: Run test** `node --test tests/screen-state.test.mjs` Expected FAIL.
- [ ] **Step 3: Implement `useScreenState.ts`** with above mapping.
- [ ] **Step 4: Wire TopNav + InputBar** to use it (TopNav replaces local activeState logic; InputBar caption/visuals derive from screenState prop).
- [ ] **Step 5: Run tests** Expected PASS + existing `mic-state-and-ripple` still PASS.
- [ ] **Step 6: Commit** `feat: add screen-state machine and sync header/mic`.

### Task 2: ChatStream dedupe + hierarchy (items 2,3)

**Files:**
- Modify: `app/components/chat/ChatStream.vue`
- Test: `tests/chat-stream-design.test.mjs` (update) + `tests/live-ux-tahap1.test.mjs`

**Interfaces:**
- Consumes: `screenState` prop (to hide feedback while recording), `onSeekCorrection(id: number)` emit.
- Produces: compact user correction UI; prominent Kai bubble.

Rules:
- User bubble: keep struck original → corrected (emerald bold) + small category chip button; remove `bg-amber-50/60` explanation card + Why?/Save/Got it buttons from bubble.
- Chip click emits `seek-correction` with msg.id; ChatPage/DesktopSidePanel highlights.
- Kai bubble: most prominent — `bg-white border-ink/10 shadow-md text-[17px+] font-medium text-ink` (not pale gray), larger than user secondary.
- Alignment: both max-w same (`max-w-[680px]`), shared center column `mx-auto`; AI left, user right.
- While `screenState==='recording'`, hide `msg.feedback` section entirely (v-if).
- Keep `autoCollapseOlderTips` removal safe; keep checking/good indicators.
- Ensure only one transient card in center (feedback hidden when hint visible — coordinated via ChatPage prop `hintOpen`).

- [ ] **Step 1: Update/extend tests** for no Why/Save/Got it in ChatStream, chip present, Kai prominent class.
- [ ] **Step 2: Run** Expected FAIL.
- [ ] **Step 3: Implement ChatStream changes.**
- [ ] **Step 4: Run** Expected PASS.
- [ ] **Step 5: Commit** `feat: dedupe chat correction and promote Kai bubble`.

### Task 3: Hint compact + translate label + footer (items 4,6,12-part)

**Files:**
- Modify: `app/components/chat/HelpSuggestionsBar.vue`
- Modify: `app/components/chat/ChatPage.vue`
- Modify: `app/components/chat/InputBar.vue`
- Test: `tests/live-ux-tahap1.test.mjs`

**Interfaces:**
- HelpSuggestionsBar props add: `screenState: string`, `compact: boolean`
- Emits unchanged.

Rules:
- Replace large floating card with compact `💡 Hint` button near mic (in ChatPage footer above InputBar, or inside InputBar). Tapping expands small panel anchored above mic with `mb-6` (>=24px) so never touches mic.
- Auto-hide (v-if screenState!=='recording' for expanded panel; collapsed button remains but dimmed).
- `More help →` = secondary text button; `Give me more time` = tertiary/ghost with tooltips (`title` explaining each).
- Translate: replace bare `ID/EN` with icon + `Terjemahkan` label, `title="Translate tutor's message to Indonesian"`, `aria-pressed` active state; behavior = toggles `showIndonesian` for suggestions/activeRead (document Kai-message translation needs backend, deferred to Tahap 2).
- Footer: keyboard + settings within one button-width gap each side of mic (`gap-3`, already close — tighten px from 6/8 to 4, add small labels/tooltips), keep aria-labels.
- ChatPage ensures Hint + feedback never co-visible: `hintOpen && screenState!=='recording'` hides ChatStream feedback via prop.

- [ ] **Step 1: Write tests** for compact hint button, 24px spacing class, translate label/tooltip, auto-hide on recording.
- [ ] **Step 2: Run** Expected FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** Expected PASS.
- [ ] **Step 5: Commit** `feat: compact hint and labeled translate`.

### Task 4: Live Notes single-save + tip integration (items 2-part,10,11)

**Files:**
- Modify: `app/components/chat/DesktopSidePanel.vue`
- Modify: `app/components/chat/ChatPage.vue` (highlight sync, dim on recording, responsive)
- Test: `tests/live-ux-tahap1.test.mjs`

**Interfaces:**
- Panel props add: `screenState: string`, `highlightId: number|null`
- Emits: `open-saved`, `seek` already via scrollToMessage.

Rules:
- Exactly one Save per correction: bookmark icon-only on panel card with `title/aria-label Save correction`; remove Save from bubble (Task 2 covers).
- Why? = text/secondary with chevron; expanded shows original sentence with error marked + corrected + rule + example pair + related speaking tip inside (preposition tip under preposition, etc.).
- Remove standalone Speaking Tip card; only show standalone dismissible non-persistent tip when zero corrections relate.
- Show original user sentence with error marked (use splitFullCorrection originalSegments).
- Dim/collapse content when `screenState==='recording'` (`opacity-60 pointer-events-none` + collapsed note).
- Keep collapsible smooth transition; ChatPage re-centers chat when hidden (already flex; ensure `max-w-[720px]` center).
- Responsive: `hidden xl:flex` stays for desktop; add mobile bottom-sheet/tab: on `<xl`, render collapsible `<details>` or fixed bottom sheet toggle in ChatPage (simple `lg:hidden` button opening drawer-style panel reusing same list). Minimal: expose panel as bottom sheet via Teleport or conditional fixed bar.
- Text sizes >=14px body / >=12px labels; contrast AA (use text-ink / text-ink-muted already AA).

- [ ] **Step 1: Write tests** for single save, Why? chevron, tip-inside-Why, no standalone tip when corrections exist, original sentence present.
- [ ] **Step 2: Run** Expected FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** Expected PASS.
- [ ] **Step 5: Commit** `feat: single-save panel with integrated tips`.

### Task 5: A11y + layout polish (items 9,10,12-rest)

**Files:**
- Modify: `app/app.vue` (scrollbar, reduced-motion already partial)
- Modify: `app/components/chat/ChatStream.vue`, `DesktopSidePanel.vue`, `InputBar.vue`, `TopNav.vue`
- Test: `tests/live-ux-tahap1.test.mjs`

Rules:
- Min sizes: body/explanation 14px (`text-sm`), labels/chips 12px (`text-xs` min); fix any 11px/`text-[11px]` to 12px.
- AA contrast: replace `text-coral` on white small text where failing with darker `#D9381E` hover already used; ensure secondary gray uses `text-ink-muted` (#545E75) not lighter.
- aria-labels on all icon-only buttons (bookmark, external, keyboard, settings, close, end) + visible focus `focus:ring-2`.
- Keyboard nav: chip/button focusable, `scrollToMessage` focuses target (already does), hint button keyboard accessible.
- `prefers-reduced-motion` for pulsing/animated (InputBar already; extend to status dots/waves).
- Scrollbar: remove stray thin vertical in center — keep global 5px hover-revealed or hide chat scrollbar (`scrollbar-width: thin` + existing mask); ensure not overlaying text.
- Center chat `max-w-[700px]` (~680-720) consistent across ChatStream/InputBar/HelpSuggestionsBar.

- [ ] **Step 1: Write tests** for aria-labels, min sizes, reduced-motion, max-width.
- [ ] **Step 2: Run** Expected FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run full** `node --test tests/*.mjs` Expected PASS.
- [ ] **Step 5: Commit** `feat: a11y and layout polish tahap1`.
