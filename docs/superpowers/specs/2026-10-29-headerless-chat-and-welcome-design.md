# Design Specification: Header-less Chat & Welcome Experience (TopNav Fusion)

**Date:** 2026-10-29  
**Status:** Pending Approval  
**Target:** Eliminate the redundant secondary chat header and cluttered welcome header in favor of a clean, unified TopNav integration and full-bleed conversation canvas.

---

## 1. Intent & Context
Currently, the application presents a "double header" visual stacking:
1. Top app-level navigation (`TopNav.vue` with logo, tagline, Focus Mode, Settings, Reset).
2. Right below it, an in-chat secondary header (`TutorHeader.vue` with border separator, avatar, name, status pill, language meta, and End button).
3. In `WelcomeView.vue`, a bulky avatar tile and separate header structure creates a rigid transition when starting calls.

This consumes significant vertical space and creates visual clutter. The goal is a modern, fluid "header-less" chat experience where `TutorHeader` is eliminated, and its essential active session controls are seamlessly merged into `TopNav.vue`.

---

## 2. Goals, Non-Goals, and Anti-Goals

### Goals
- **Eliminate Double Header:** Completely remove `TutorHeader.vue` as a standalone secondary bar inside `ChatPage.vue`.
- **TopNav Fusion:** Adapt `TopNav.vue` dynamically:
  - In *idle* mode: Clean default branding and global controls.
  - In *active session* mode (`status !== 'idle'`): Show tutor presence (compact avatar + persona name + real-time status pill) and the End Call (`#hangUpBtn`) action directly in the top bar.
- **Header-less Ambient Welcome:** Streamline `WelcomeView.vue` so it feels like a fluid conversation starter rather than a rigid boxed form, removing oversized avatar boxes.
- **Full-Bleed Chat Canvas:** Allow `ChatStream.vue` to occupy the full height between `TopNav` and the bottom input bar.

### Non-Goals
- Altering the bottom input bar controls (`InputBar`, `PttHintCard`, `ModeSwitcher`, `InterruptToggle`).
- Changing the WebSocket connection logic or backend session lifecycle.

### Anti-Goals
- Do not hide or remove the ability to end an ongoing call (`#hangUpBtn` must remain immediately accessible).
- Do not crowd the mobile navbar with excessive text (compact avatar + status dot on small screens, full meta on tablet/desktop).

---

## 3. Detailed Component Architecture

### A. TopNav.vue (Fused Navbar)
`TopNav.vue` receives additional props / composable bindings:
- **Props/State:** `persona`, `status`, `targetLanguage`, `userLevel`.
- **Emits:** `@end-call` (or calls `endCall` from composable).
- **Layout Behavior:**
  - **Left Section:**
    - Idle: Ziflo logo + tagline.
    - In-Call: Ziflo logo, subtle vertical divider, compact tutor monogram avatar (8x8 rounded-lg with presence dot), tutor name ("Kai"), and dynamic status badge (`● Speaking` in sky, `● Listening` in emerald, `● Connecting` in amber).
  - **Right Section:**
    - Retains Focus Mode button and Settings button.
    - When `status !== 'idle'`, displays the End Call button (`#hangUpBtn`) with phone-hangup icon and text.

### B. ChatPage.vue & TutorHeader.vue
- Remove `<TutorHeader />` rendering from `ChatPage.vue`.
- Delete `app/components/chat/TutorHeader.vue` (or deprecate it safely) once merged into `TopNav.vue`.
- `ChatStream.vue` directly takes full vertical flex space under `TopNav`.

### C. WelcomeView.vue (Streamlined Ambient Welcome)
- Simplify the layout from a heavy avatar-dominated box to a modern, typographic prompt-first view:
  - Clean greeting: `Practice with {{ persona }}`.
  - Contextual subtitle: `Real-time AI voice partner for conversational fluency`.
  - Pill capsules for Language & Level selector (`#welcomeLanguageSelect`, `#welcomeLevelSelect`).
  - High-emphasis `"Start Conversation"` CTA button (`#startSessionBtn`).

---

## 4. Approaches Considered

- **Approach 1: TopNav Fusion (Selected):**
  - Merge session identity and call controls directly into `TopNav.vue`. Eliminates all secondary header clutter while preserving 100% of controls and maximizing chat screen space.
- **Approach 2: Floating Ambient Island:**
  - Floating dynamic island / pill floating on top of the chat. Rejected as more visually complex with potential scroll overlap.
- **Approach 3: Bottom-Docked Controls:**
  - Move End Call and status down to the bottom dock. Rejected to prevent crowding the audio input bar and mode switcher controls.

---

## 5. Verification Plan
- Unit tests in `tests/live-session-reducer.test.mjs` verifying:
  - `ChatPage.vue` does not render `TutorHeader`.
  - `TopNav.vue` contains tutor identity and `#hangUpBtn` when session is active.
  - `WelcomeView.vue` retains required IDs (`#startSessionBtn`, `#welcomeLanguageSelect`, `#welcomeLevelSelect`).
- `npm run build` production build verification.

