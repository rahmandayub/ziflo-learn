# Header-less Chat & Welcome UI (TopNav Fusion) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Eliminate the secondary chat header (`TutorHeader`) and bloated welcome avatar box by fusing in-call session identity and controls directly into `TopNav.vue`, creating a full-bleed, header-less conversation experience.

**Architecture:** Session identity (tutor avatar, persona name, real-time status pill) and in-call controls (`#hangUpBtn`) are integrated into `TopNav.vue`, which adapts dynamically based on session status. `TutorHeader.vue` is removed from `ChatPage.vue`, allowing `ChatStream.vue` to expand seamlessly to full canvas height. `WelcomeView.vue` is streamlined into an ambient typographic hero.

**Tech Stack:** Nuxt 4, Vue 3, Tailwind CSS, Node.js test runner (`node:test`).

**Spec:** `docs/superpowers/specs/2026-10-29-headerless-chat-and-welcome-design.md`

## Global Constraints
- Do not remove or break `#hangUpBtn` functionality (must remain immediately clickable while in-call).
- Do not break existing IDs in `WelcomeView`: `#welcomeLanguageSelect`, `#welcomeLevelSelect`, `#startSessionBtn`.
- TopNav must remain clean and readable on both mobile (`<640px`) and desktop screens.
- All unit tests in `tests/live-session-reducer.test.mjs` and `npm run build` must pass.

## Review Focus
1. In-call hang-up button click triggers `endCall` in `app.vue` via `@end-call` emit from `TopNav.vue`.
2. Idle state in `TopNav.vue` hides in-call avatar and `#hangUpBtn`, showing brand logo and default navigation.
3. Mobile viewports collapse verbose persona text in `TopNav.vue` so buttons are not pushed off-screen.
4. Welcome screen preserves full reactivity for language and level model bindings.
5. Zero references to `TutorHeader` remaining in `ChatPage.vue`.

---

### Task 1: Fuse Session Identity and In-Call Actions into TopNav

**Files:**
- Modify: `app/components/chat/TopNav.vue`
- Modify: `app/app.vue:120-145`
- Test: `tests/live-session-reducer.test.mjs`

**Interfaces:**
- Consumes: `persona` (string), `targetLanguage` (string), `userLevel` (string), `status` (string) from `useLiveSession`.
- Produces: `emit('end-call')` on `#hangUpBtn` click in `TopNav.vue`.

- [ ] **Step 1: Write the failing tests in `tests/live-session-reducer.test.mjs`**

Add tests checking:
- `TopNav.vue` includes `#hangUpBtn` conditionally when `status !== 'idle'`.
- `TopNav.vue` displays persona initial avatar and status badge when active.
- `TopNav.vue` defines `end-call` emit.
- `app.vue` passes `persona`, `targetLanguage`, `userLevel` and handles `@end-call`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `node --test tests/live-session-reducer.test.mjs`
Expected: FAIL with missing `#hangUpBtn` in `TopNav.vue` or missing props/emits.

- [ ] **Step 3: Update `TopNav.vue` and `app.vue`**

In `TopNav.vue`:
- Add props: `persona?: string`, `targetLanguage?: string`, `userLevel?: string`.
- Add emit: `(e: 'end-call'): void`.
- In template left-side: When `status !== 'idle'`, display the compact monogram squircle avatar (`w-8 h-8 rounded-xl bg-slate-900 text-white font-bold text-xs flex items-center justify-center relative`) with presence dot, persona name, and status pill (`Speaking`, `Listening`, etc.).
- In template right-side: When `status !== 'idle'`, render `#hangUpBtn` (`px-3 py-1.5 rounded-xl bg-rose-50 hover:bg-rose-100 text-rose-700 border border-rose-200 text-xs font-semibold flex items-center space-x-1.5 cursor-pointer`) emitting `end-call`.

In `app.vue`:
- Bind `:persona="persona"`, `:target-language="targetLanguage"`, `:user-level="userLevel"`, and `@end-call="hangUp"` to `<TopNav>`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `node --test tests/live-session-reducer.test.mjs`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add app/components/chat/TopNav.vue app/app.vue tests/live-session-reducer.test.mjs
git commit -m "feat(ui): fuse tutor session identity and hang up action into TopNav"
```

---

### Task 2: Remove TutorHeader from ChatPage and Transition to Full-Bleed Canvas

**Files:**
- Modify: `app/components/chat/ChatPage.vue`
- Delete/Deprecate: `app/components/chat/TutorHeader.vue`
- Test: `tests/live-session-reducer.test.mjs`

**Interfaces:**
- Consumes: None (removes dead header component).
- Produces: `ChatPage.vue` without `TutorHeader`, giving `ChatStream` full vertical space.

- [ ] **Step 1: Write the failing tests in `tests/live-session-reducer.test.mjs`**

Update existing `TutorHeader` test to assert:
- `ChatPage.vue` does NOT import or render `TutorHeader`.
- `ChatPage.vue` renders `ChatStream` directly under the active view without secondary header bars.

- [ ] **Step 2: Run tests to verify they fail**

Run: `node --test tests/live-session-reducer.test.mjs`
Expected: FAIL due to `TutorHeader` still present in `ChatPage.vue`.

- [ ] **Step 3: Remove `TutorHeader` from `ChatPage.vue`**

In `app/components/chat/ChatPage.vue`:
- Remove `import TutorHeader from './TutorHeader.vue'`.
- Remove `<TutorHeader ... />` from active chat template.
- Adjust container layout: `main` container padding `pt-2 sm:pt-4` for optimal spacing under `TopNav`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `node --test tests/live-session-reducer.test.mjs`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add app/components/chat/ChatPage.vue tests/live-session-reducer.test.mjs
git commit -m "refactor(ui): eliminate secondary TutorHeader for header-less chat stream"
```

---

### Task 3: Streamline WelcomeView into Ambient Header-less Hero

**Files:**
- Modify: `app/components/chat/WelcomeView.vue`
- Test: `tests/live-session-reducer.test.mjs`

**Interfaces:**
- Consumes: `persona` (prop), `targetLanguage` (v-model), `userLevel` (v-model).
- Produces: `emit('start')` on `#startSessionBtn` click.

- [ ] **Step 1: Write the failing tests in `tests/live-session-reducer.test.mjs`**

Update tests to verify:
- `WelcomeView.vue` does NOT render the oversized avatar card (`w-20` or `w-24` squircle).
- `WelcomeView.vue` retains `#startSessionBtn`, `#welcomeLanguageSelect`, and `#welcomeLevelSelect`.
- Ambient typographic hero contains persona name and subtitle.

- [ ] **Step 2: Run tests to verify they fail**

Run: `node --test tests/live-session-reducer.test.mjs`
Expected: FAIL because `WelcomeView.vue` still contains the large avatar tile.

- [ ] **Step 3: Redesign `WelcomeView.vue` template**

In `app/components/chat/WelcomeView.vue`:
- Remove the large monogram squircle tile (`w-20 h-20 sm:w-24 sm:h-24`).
- Center the typography elegantly:
  - Clean badge / indicator: `AI Language Partner` with subtle emerald live dot.
  - Heading: `Practice with {{ persona }}` (`text-3xl sm:text-4xl font-extrabold text-slate-900 tracking-tight`).
  - Subtitle: `Real-time voice conversation in {{ targetLanguage }} for {{ userLevel }} fluency`.
  - Capsules for `#welcomeLanguageSelect` and `#welcomeLevelSelect`.
  - Primary button `#startSessionBtn` ("Start Conversation" with mic icon).

- [ ] **Step 4: Run tests to verify they pass**

Run: `node --test tests/live-session-reducer.test.mjs`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add app/components/chat/WelcomeView.vue tests/live-session-reducer.test.mjs
git commit -m "feat(ui): streamline WelcomeView into ambient header-less hero"
```

---

### Task 4: Full Suite Verification & Build Check

**Files:**
- Test: `tests/live-session-reducer.test.mjs`
- Build: Nuxt client & server bundle

- [ ] **Step 1: Run all unit tests**

Run: `node --test tests/live-session-reducer.test.mjs`
Expected: All tests PASS with 0 failures.

- [ ] **Step 2: Run production build**

Run: `npm run build`
Expected: `Client built`, `Server built`, `Nuxt Nitro server built` with exit code 0.

- [ ] **Step 3: Clean up or remove obsolete `TutorHeader.vue`**

Remove `app/components/chat/TutorHeader.vue` if completely replaced.

- [ ] **Step 4: Final commit**

```bash
git add -A
git commit -m "chore(ui): complete header-less chat and welcome UI migration"
```

