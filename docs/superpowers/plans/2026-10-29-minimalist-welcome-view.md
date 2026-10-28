# Minimalist Welcome View Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Provide a clean, distraction-free welcome screen when the application is idle with no messages, completely hiding the chat UI (header in-call controls, chat bubble stream, input bar, PTT hints) until the user starts a session.

**Architecture:** Create an isolated `WelcomeView.vue` component displaying the persona's monogram squircle tile, practice level info, and a prominent "Start Conversation" CTA. In `ChatPage.vue`, introduce an `isInitialWelcome` state check (`status === 'idle' && messages.length === 0`) that toggles between `WelcomeView` and the active chat workspace.

**Tech Stack:** Nuxt 4, Vue 3 (Composition API / `<script setup>`), Tailwind CSS, Node test runner (`node:test`).

**Spec:** `docs/superpowers/specs/2026-10-29-minimalist-welcome-view-design.md`

## Global Constraints

- Never render chat bubbles or text input fields when `status === 'idle' && messages.length === 0`.
- Preserve the typographic monogram avatar style established for personas (`rounded-2xl` / `rounded-3xl` slate squircle tile).
- Zero cartoon clip-art, emojis, or restless animations.
- Keep TopNav and session settings fully functional.
- Maintain Gemini 3.8 Live protocol integration (`startCall` cleanly starts media context and WebSocket).

## Review Focus

1. Initial load: Visiting the app renders only the centered Welcome View, with no chat bubbles, no header in-call buttons, and no footer input bar.
2. Persona change: Switching persona (e.g., from Kai to Elena in settings) updates the Welcome View monogram initial and headline immediately.
3. Call start: Clicking "Start Conversation" on the Welcome View triggers `startCall()` and transitions the UI to active streaming chat.
4. Call completion / Hang up: Ending a call preserves existing chat bubbles for review with a clean "Start New Practice" action rather than abruptly wiping messages.
5. Reset action: Clicking "Reset" clears messages and returns the view cleanly to the Welcome View.

---

### Task 1: Create `WelcomeView.vue` Component

**Files:**
- Create: `app/components/chat/WelcomeView.vue`
- Test: `tests/live-session-reducer.test.mjs`

**Interfaces:**
- Consumes: `persona?: string`, `targetLanguage?: string`, `userLevel?: string`
- Produces: Emits `(e: 'start'): void` when `#startSessionBtn` is clicked.

- [ ] **Step 1: Write the failing unit test for WelcomeView component structure**

In `tests/live-session-reducer.test.mjs`, add assertions verifying `app/components/chat/WelcomeView.vue` exists, renders the monogram avatar computed from `props.persona`, displays `#startSessionBtn`, and emits `'start'`.

- [ ] **Step 2: Run test to verify it fails**

Run: `node --test tests/live-session-reducer.test.mjs`  
Expected: FAIL because `WelcomeView.vue` does not exist yet.

- [ ] **Step 3: Implement `WelcomeView.vue`**

Create `app/components/chat/WelcomeView.vue` with:
- Props: `persona` (default `'Kai'`), `targetLanguage` (default `'English'`), `userLevel` (default `'Intermediate'`).
- Emits: `(e: 'start'): void`.
- Large monogram squircle tile:
  `w-16 h-16 sm:w-20 sm:h-20 rounded-3xl bg-gradient-to-br from-slate-900 to-slate-800 text-white font-bold text-2xl sm:text-3xl flex items-center justify-center border border-slate-700/40 shadow-sm select-none`
- Title: `Practice with {{ persona }}`
- Subtitle: `Real-time AI voice partner for conversational fluency`
- Meta Pill: `{{ targetLanguage }} · {{ userLevel }}`
- CTA Button: `#startSessionBtn` with mic icon and text `Start Conversation`.

- [ ] **Step 4: Run test to verify it passes**

Run: `node --test tests/live-session-reducer.test.mjs`  
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add app/components/chat/WelcomeView.vue tests/live-session-reducer.test.mjs
git commit -m "feat(ui): create WelcomeView component for initial pre-call state"
```

---

### Task 2: Integrate `WelcomeView` into `ChatPage.vue` and Guard Chat UI

**Files:**
- Modify: `app/components/chat/ChatPage.vue`
- Test: `tests/live-session-reducer.test.mjs`

**Interfaces:**
- Consumes: `WelcomeView.vue`, `status`, `messages`, `startCall`, `targetLanguage`, `userLevel`, `props.persona`
- Produces: Conditional rendering: `isInitialWelcome` displays `WelcomeView`; active or post-call states display chat stream and header.

- [ ] **Step 1: Write failing test verifying ChatPage renders WelcomeView and gates chat UI**

In `tests/live-session-reducer.test.mjs`, add assertions verifying:
- `ChatPage.vue` imports or registers `WelcomeView`.
- Computes `isInitialWelcome` based on `status === 'idle' && messages.length === 0`.
- Only renders `ChatStream` and `TutorHeader` when `!isInitialWelcome`.
- Only renders footer `InputBar` / `PttHintCard` when `!isInitialWelcome`.

- [ ] **Step 2: Run test to verify it fails**

Run: `node --test tests/live-session-reducer.test.mjs`  
Expected: FAIL

- [ ] **Step 3: Update `ChatPage.vue`**

- Import `WelcomeView` from `./WelcomeView.vue`.
- Define `isInitialWelcome = computed(() => status.value === 'idle' && messages.value.length === 0)`.
- In `<template>`:
  - If `isInitialWelcome`: render `<WelcomeView :persona="props.persona" :target-language="targetLanguage" :user-level="userLevel" @start="startCall" />`.
  - If `!isInitialWelcome`: render `<TutorHeader>`, `<ChatStream>`, and the footer controls (`PttHintCard`, `InputBar`, `ModeSwitcher`, `InterruptToggle`).
  - In post-session idle state (`status === 'idle' && messages.length > 0`), display a clean "Start New Practice" button in place of the dormant start button.

- [ ] **Step 4: Run test to verify it passes**

Run: `node --test tests/live-session-reducer.test.mjs`  
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add app/components/chat/ChatPage.vue tests/live-session-reducer.test.mjs
git commit -m "feat(ui): gate chat UI behind WelcomeView until session starts"
```

---

### Task 3: Full End-to-End Verification & Production Build

**Files:**
- Verify: `npm run build`
- Verify: `node --test tests/live-session-reducer.test.mjs`

- [ ] **Step 1: Run complete test suite**

Run: `node --test tests/live-session-reducer.test.mjs`  
Expected: All tests pass with 0 failures.

- [ ] **Step 2: Run production Nuxt build**

Run: `npm run build`  
Expected: Clean build in `.output/` with 0 syntax or SSR errors.

- [ ] **Step 3: Verification review**

Verify that:
- Initial state shows zero bubbles and zero footer input.
- Monogram avatar matches current persona.
- Transition to active call works upon clicking "Start Conversation".

