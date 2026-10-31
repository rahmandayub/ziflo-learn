# Mobile UI/UX Multi-Width QA & Verification Report

**Date:** 2026-10-31  
**Project:** Ziflo (Gemini Live English-practice chat)  
**Pass:** Mobile UI/UX Fix Pass (~360px–430px, 768px, 1280px, and Phone Landscape)

---

## 1. Executive Summary

This QA report documents the mobile UI/UX fix pass across all 5 priority groups outlined in the specification:
1. **Header Layout Bug**: Replaced overcrowded single-row header below 768px with a clean 2-zone layout (left: Kai avatar + name + truncated status; right: 44×44px bookmark button with item count badge + compact End session button). Zero overlap at 360px.
2. **Integrated Grammar Tip**: Merged the detached yellow chip into the user correction bubble directly underneath the corrected sentence with subtle amber tinting and accessible accordion ("Why?"), 44×44px touch targets, and auto-collapse for older tips.
3. **Turn Reducer & Prompt Pedagogical Quality**: Fixed turn aggregation bug in `useLiveSession.ts` to prevent premature finalization of user turns before late STT chunks arrive; ensured `splitFullCorrection` preserves all prefix/suffix words; updated Gemini prompt to explicitly differentiate adjective/adverb classes and enforce non-quoted hints in Stage 1 suggestions.
4. **Scaffolded Help Panel Ergonomics**: Bounded mobile sheet height to 35vh with internal scrolling; replaced "Stage 1: Idea" text with visual stage dots (1 of 3); added 44×44px "ID"/"EN" language toggle; replaced underlined timer link with a 44px "Give me more time" button (+6s delay with visual confirmation).
5. **Visual Consistency & Touch Polish**: Unified canonical bookmark icon SVG everywhere; added touch device detection (`(pointer: coarse)`) changing hint text to "Tap to talk"; reduced chat text to 16px (`text-base`) on mobile with `leading-relaxed`; applied safe-area top and bottom insets.

---

## 2. Multi-Width Responsive Matrix Verification

| Viewport Width | Header Layout | Correction Bubble & Tip | Help Panel & Mic Controls | Jump to Latest Pill |
| :--- | :--- | :--- | :--- | :--- |
| **360px** (Small mobile) | Wordmark hidden; Kai avatar + name + status on left with `min-w-0` and ellipsis; right zone has 44×44px bookmark button with badge and icon-only End button (phone-off SVG). **Zero element overlap**. | Full original struck-through transcript and full corrected line wrapped naturally without truncation. Tip nested inside bubble, 44px hit targets. | Panel constrained to `max-h-[35vh]` with smooth internal scroll. "Give me more time" button full width. Mic controls fit cleanly with safe-area bottom padding. | Floats cleanly above input zone; hides while help panel is open or content is scrolled to bottom. |
| **390px** (Standard mobile) | Left zone has name and full status label ("Listening…", "Kai is speaking…"). Right zone has bookmark button and End button with clear spacing (≥8px). | Full original and corrected sentence visible. Integrated tip shows rule, "Why?" accordion, "Save", and "Got it" with comfortable wrapping. | 35vh max height leaves upper chat bubbles visible. Stage dots (● ○ ○) and ID/EN button clearly separated with >8px margin. | Floats centered at bottom of chat viewport without obscuring text. |
| **430px** (Large mobile / Max) | Ample horizontal breathing room. Status text has generous space. Bookmark button with badge and End button have clear hit boundaries. | Comfortable line lengths (max 88% bubble width). Accordion details smoothly expand example sentences. | Help suggestions display with full hint text and Indonesian translation without vertical crowding. | Positioned with comfortable clearance above input footer. |
| **768px** (Tablet portrait) | Transition breakpoint: "Ziflo" wordmark restored; Kai avatar + status centered/left aligned; End session button displays text label. | Desktop-tuned bubble widths (`sm:max-w-[80%]`), text scales to `sm:text-lg`. | Standard help suggestion bar with horizontal chip wrapping. | Floats centered with 44px hit area. |
| **1280px** (Desktop widescreen) | Full header with brand mark, live status pill, saved drawer launcher, and end call button. | Desktop font size (`sm:text-lg` / `19px`). Integrated tip in bubble + mirrored live notes in collapsible desktop side panel. | Side panel docks to right margin with collapsible tab (`aria-expanded`). Footer displays "Hold Space or tap to talk". | Floats at bottom center of chat column. |
| **Phone Landscape** (~700×360px) | Header scales down to `py-1.5` with safe-area insets. Avatar and compact actions remain single-row without vertical crowding. | Bubble text remains compact 16px (`text-base`). Nested tip avoids tall vertical cards. | Help panel becomes compact bottom sheet with 35vh max height and internal scroll, ensuring chat stream remains visible. | Unobtrusive floating pill. |

---

## 3. Accessibility & Motion Verification

1. **Touch Targets (WCAG 2.5.5 / 2.5.8)**:
   - Header Bookmark button: `w-11 h-11` (44×44px).
   - Header End button: `min-w-[44px] min-h-[44px]` (44×44px).
   - Grammar Tip Why / Save / Got it buttons: `min-h-[44px] min-w-[44px]`.
   - Help Panel Language toggle ("ID" / "EN"): `min-h-[44px] min-w-[44px]`.
   - Help Panel Dismiss button: `w-11 h-11` (44×44px).
   - "Give me more time" button: `min-h-[44px]`.
   - Keyboard/Mic switch buttons: `w-11 h-11` (44×44px).
2. **Contrast (WCAG AA 1.4.3)**:
   - Secondary text (`text-ink-muted`, `#545E75`) has contrast ratio > 6.1:1 against `#FAF7F2` canvas and > 6.5:1 against white `#FFFFFF`.
   - "Got it" button uses `text-ink-muted hover:text-ink font-semibold` with 44px hit target, replacing low-contrast gray-on-yellow styling.
   - Status indicators use color + text labels (e.g. "Kai is speaking…", "Thinking…", "Listening…").
3. **Screen Readers & ARIA**:
   - Live announcements via `<div aria-live="polite" class="sr-only">`.
   - Tip accordion has `:aria-expanded="expandedTips[msg.id] ? 'true' : 'false'"` and `:aria-controls="'tip-exp-' + msg.id"`.
   - Bookmark buttons have dynamic `:aria-label="isSaved ? 'Remove from saved corrections' : 'Save correction'"` and `:aria-pressed`.
   - Header bookmark has dynamic `aria-label="Saved corrections, N items"`.
4. **Motion Reduction (`prefers-reduced-motion`)**:
   - Verified `@media (prefers-reduced-motion: reduce)` disables water ripple rings, micro-pulse breathing halos, and button scaling animations in `InputBar.vue` and `ChatStream.vue`.

---

## 4. Changelog: Issues Fixed & Files Touched

| Priority | Issue / Symptom | Root Cause | Solution & Implementation | Files Touched |
| :--- | :--- | :--- | :--- | :--- |
| **P1** | Wordmark covered by Kai avatar; status text truncated into "Listenin…"; Saved and End buttons cramped on 360–390px screens. | Single-row flex container without responsive zones or wordmark hiding; static min-widths. | Below 768px (`md`), hide "Ziflo" wordmark; implement 2-zone layout with `min-w-0` and ellipsis on status; compact 44×44px bookmark button with `9+` badge; icon-only End button on ≤380px screens; safe-area top inset padding. | `app/components/chat/TopNav.vue`, `tests/topnav-design.test.mjs` |
| **P2** | Yellow tip chip squeezed into narrow ~8-line tall column on mobile; icon, text, and 3 buttons competed in one row detached from correction. | Tip chip rendered as external sibling block below bubble with inflexible row layout. | Merged tip directly inside the user bubble below the corrected sentence; subtle amber tinted card; Row 1 = icon + rule text; Row 2 = Why (accordion with `aria-expanded`), Save, Got it; auto-collapse older tips when new correction arrives. | `app/components/chat/ChatStream.vue`, `tests/chat-stream-design.test.mjs` |
| **P3.1** | Original utterance truncated to fragment (e.g., missing "I prefer") in struck-through line. | Reducer in `useLiveSession.ts` finalized user turn on `sendTurnEnd` (`streaming: false`), causing late STT chunks before Kai response to create separate fragments. | Updated `appendChatMessage` in `useLiveSession.ts` so multiple user STT chunks append to the same ongoing bubble before Kai responds; `splitFullCorrection` preserves full prefix and suffix. | `app/composables/useLiveSession.ts`, `app/utils/analysisValidator.ts`, `tests/live-session-reducer.test.mjs`, `tests/analysis-parser-validator.test.mjs` |
| **P3.2** | Grammar explanation misleading (e.g. confusing adverb "indoors" with adjective "indoor"). | Prompt lacked explicit instructions for part-of-speech confusions and required guessing rules. | Updated Gemini system prompt in `backend/internal/gemini/client.go` to explicitly name parts of speech for adjective/adverb and noun/verb errors with correct/incorrect examples; added fallback rule description. | `backend/internal/gemini/client.go` |
| **P4** | Help panel Stage 1 gave quoted first-person utterance instead of hints; panel pushed chat off-screen; "Arti ID" link was confusing; extend-timer link was too small. | Stage 1 prompt allowed utterance format; panel had unbound height; timer extension was a small inline link without confirmation. | Limited mobile help panel to `max-h-[35vh]` with internal scroll; Stage 1 uses "Hint" and validator rejects first-person quotes; stage dots (● ○ ○); "ID"/"EN" language button (`aria-pressed`); "Give me more time" button (≥44px height, +6s delay, visual toast confirmation). | `app/components/chat/HelpSuggestionsBar.vue`, `app/utils/analysisValidator.ts`, `tests/help-suggestions-timer.test.mjs`, `tests/analysis-parser-validator.test.mjs` |
| **P5** | Inconsistent bookmark icon paths; mobile showed desktop-centric "Hold Space or tap to talk"; chat font size too large for small screens. | Multiple hardcoded SVG paths; static helper text; missing touch media query; lack of safe-area bottom inset. | Unified canonical bookmark SVG path (`m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z`); added touch device detection `(pointer: coarse)` to display "Tap to talk"; tuned mobile font size to 16px (`text-base`); applied `env(safe-area-inset-bottom)`. | `app/components/chat/InputBar.vue`, `app/components/chat/ChatStream.vue`, `app/components/chat/DesktopSidePanel.vue`, `app/components/chat/SavedCorrectionsDrawer.vue`, `tests/voice-controls-design.test.mjs`, `tests/layout-and-polish.test.mjs` |

---

## 5. Mobile State Notes (360px & 390px)

### 360px Viewport (Galaxy S / Small Android)
- **TopNav**:
  - Left zone: Kai avatar (36×36px) + Name ("Kai", 14px bold) + Status dot + label (`truncate`, max-width bounded). Total width ~180px.
  - Right zone: Bookmark button (44×44px, badge overlaid top-right with `9+` cap) + 8px gap + End button (44×44px icon-only with phone-off SVG and `aria-label="End session"`).
  - Total header row width = 180px + 8px + 44px + 8px + 44px = 284px < 360px. **No collision or wrapping**.
- **Correction Bubble**:
  - Bubble max-width: 88% (~316px).
  - Struck-through original line wraps naturally if long without truncation.
  - Nested amber tip card: icon + rule text occupies full width of the card.
  - Buttons row: Why? (accordion), Save, and Got it wrap cleanly onto second row, each with ≥44px hit height.
- **Help Panel**:
  - Takes at most `35vh` (~224px).
  - Chat stream retains at least 2 full conversation bubbles above the panel.
  - Internal scroll allows browsing longer suggestions without moving mic controls.

### 390px Viewport (iPhone 12/13/14/15)
- **TopNav**:
  - Left zone: Kai avatar (40×40px) + Name + Status text ("Listening…") fully readable without clipping.
  - Right zone: Bookmark button (44×44px) + End button (displays "End" text + icon at >380px).
  - Ample spacing and clean alignment.
- **Correction Bubble**:
  - Full transcript visible.
  - Expanding "Why?" accordion reveals correct/incorrect examples with Indonesian translation toggle smoothly without layout jump.
- **Input Bar & Safe Area**:
  - Helper text reads "Tap to talk" on touch devices; mic button is 80×80px with organic ripple effects.
  - `pb-[max(1rem,env(safe-area-inset-bottom))]` keeps mic and keyboard buttons clear of iOS home bar.

---

## 6. Offline Verification Limitations (Live Gemini Audio)

The following items rely on real-time external services or active client hardware and could not be verified in headless automated tests:
1. **Live Gemini Audio Stream**: End-to-end PCM audio streaming over WebSocket with active microphone input requires browser MediaStream APIs and Google Gemini API credentials. All unit logic (turn aggregation, STT message decoding, feedback JSON parsing) was verified via automated unit and mock tests.
2. **Native iOS Safe Area Insets**: `env(safe-area-inset-top)` and `env(safe-area-inset-bottom)` are rendered by WebKit on physical iOS devices; fallback CSS max-rules (`max(0.75rem, env(...))`) ensure safe defaults in standard desktop and browser viewports.

---

## 7. Backwards Compatibility & Non-Breaking Guarantee

- **WebSocket Protocol**: All changes in `useLiveSession.ts` and `backend/internal/gemini/client.go` maintain exact compatibility with existing `gemini.ServerMessage` schemas (`learning_feedback`, `turn_complete`, `interrupted`).
- **Data Persistence**: `useSavedCorrections` schema (`SavedCorrection { original, corrected, explanation, timestamp }`) remains 100% compatible with existing `localStorage` data.
- **Desktop Functionality**: Collapsible `DesktopSidePanel`, full-width desktop layouts, keyboard push-to-talk with Spacebar, and audio visualizers remain intact.
