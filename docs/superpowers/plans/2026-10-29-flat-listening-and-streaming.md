# Flat Listening and Streaming UI Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Overhaul the voice listening phase and AI streaming animation in Innatul, replacing the `🎤 Voice message…` placeholder and trailing three dots (`•••`) with a minimalist flat design.

**Architecture:** Update `useLiveSession.ts` to represent voice messages structurally (`isVoice: boolean`) instead of relying on an emoji placeholder string. Update `ChatStream.vue` to render a flat 4-bar minimalist volume meter for active user voice and a clean text caret (`|`) for streaming AI responses.

**Tech Stack:** Vue 3.5, Nuxt 4, Tailwind CSS, TypeScript.

**Spec:** [`docs/superpowers/specs/2026-10-29-flat-listening-and-streaming-design.md`](file:///home/rahmandayub/Projects/innatul/docs/superpowers/specs/2026-10-29-flat-listening-and-streaming-design.md)

## Global Constraints
- Minimalist, flat design without generic "AI slop" (no emojis in speech placeholders, no trailing pulsating dots glued to punctuation).
- Preserve all existing WebSocket contracts, barge-in logic, and PTT / open-mic state machines.
- Nuxt 4 / Vue 3 TypeScript compilation must pass cleanly (`npm run build`).

## Review Focus
- Empty tap cancellation: When a user quickly taps space/mic without talking, the interim voice bubble must be removed without leaving orphaned DOM artifacts.
- Live transcription swap: If real-time STT arrives while speaking, the flat audio meter must seamlessly morph into recognized text.
- Kai interruption: If Kai is interrupted mid-turn, the streaming caret must vanish immediately and a single flat ellipsis (`…`) marks the cut-off.
- Connecting skeleton: Initial connection state must use flat skeleton bars rather than pulsating dots.
- Accessibility: Visual-only indicators must have proper `aria-label` or `aria-hidden` attributes.

---

### Task 1: Overhaul Composable Message Representation (`useLiveSession.ts`)

**Files:**
- Modify: `app/composables/useLiveSession.ts:8-120`
- Test: `tests/live-session-reducer.test.mjs`

**Interfaces:**
- Produces: `ChatMsg` with `{ id: number; role: 'kai' | 'user' | 'system'; text: string; streaming: boolean; isVoice?: boolean }`.
- Removes: `VOICE_PLACEHOLDER = '🎤 Voice message…'` string injection.

- [ ] **Step 1: Write the failing unit test for `useLiveSession` voice message state**
Create `tests/live-session-reducer.test.mjs` checking that voice messages are tagged with `isVoice: true` and have empty initial text rather than `🎤 Voice message…`.

- [ ] **Step 2: Run test to verify it fails**
Run: `node --test tests/live-session-reducer.test.mjs`
Expected: FAIL (isVoice undefined, placeholder emoji still present).

- [ ] **Step 3: Update `app/composables/useLiveSession.ts`**
  - Add `isVoice?: boolean` to `ChatMsg`.
  - Update `ensureUserPlaceholder` to emit `{ id: nextMsgId++, role: 'user', text: '', streaming: true, isVoice: true }`.
  - Update `appendChatMessage` to check `last.isVoice` instead of `VOICE_PLACEHOLDER`.
  - Update PTT release empty tap cleanup to check `last.isVoice && last.text === ''`.

- [ ] **Step 4: Run test to verify it passes**
Run: `node --test tests/live-session-reducer.test.mjs`
Expected: PASS.

- [ ] **Step 5: Commit**
```bash
git add app/composables/useLiveSession.ts tests/live-session-reducer.test.mjs
git commit -m "refactor: replace emoji voice placeholder with structured isVoice state"
```

---

### Task 2: Implement Minimalist Flat Visuals in `ChatStream.vue`

**Files:**
- Modify: `app/components/chat/ChatStream.vue:72-142`

**Interfaces:**
- Consumes: `ChatMsg` from `useLiveSession.ts`.
- Produces: Minimalist flat 4-bar audio meter for active user voice; clean blinking text caret for AI streaming; flat connecting skeleton.

- [ ] **Step 1: Update connecting skeleton in `ChatStream.vue`**
Replace the 3-dot pulse in lines 77-82 with flat skeleton placeholder bars:
```html
<div class="bg-white px-4 py-3 rounded-2xl rounded-tl-sm max-w-[85%] sm:max-w-[70%] shadow-sm border border-slate-200/60 flex items-center space-x-1.5" aria-label="Connecting">
  <span class="w-12 h-2.5 rounded-full bg-slate-200 animate-pulse"></span>
  <span class="w-6 h-2.5 rounded-full bg-slate-200 animate-pulse [animation-delay:150ms]"></span>
</div>
```

- [ ] **Step 2: Update AI message bubble in `ChatStream.vue`**
Remove the 3-dot `<span v-if="msg.streaming" ...>` and replace with a flat minimalist text caret:
```html
{{ msg.text }}<span
  v-if="msg.streaming"
  class="inline-block w-1 h-3.5 bg-slate-400 ml-1 align-middle animate-pulse"
  aria-hidden="true"
></span>
```

- [ ] **Step 3: Update User message bubble in `ChatStream.vue`**
If `msg.isVoice && !msg.text`, render a flat 4-bar minimalist audio meter:
```html
<div v-if="msg.isVoice && !msg.text" class="flex items-center space-x-1 py-1" aria-label="Recording voice">
  <span class="w-0.5 h-3 bg-blue-600 rounded-full animate-pulse"></span>
  <span class="w-0.5 h-4.5 bg-blue-600 rounded-full animate-pulse [animation-delay:150ms]"></span>
  <span class="w-0.5 h-2 bg-blue-600 rounded-full animate-pulse [animation-delay:300ms]"></span>
  <span class="w-0.5 h-3.5 bg-blue-600 rounded-full animate-pulse [animation-delay:75ms]"></span>
</div>
<template v-else>
  {{ msg.text }}<span
    v-if="msg.streaming"
    class="inline-block w-1 h-3.5 bg-blue-400 ml-1 align-middle animate-pulse"
    aria-hidden="true"
  ></span>
</template>
```

- [ ] **Step 4: Verify Nuxt build**
Run: `npm run build`
Expected: Build succeeds with 0 errors.

- [ ] **Step 5: Commit**
```bash
git add app/components/chat/ChatStream.vue
git commit -m "feat(ui): flat minimalist listening meter and ai streaming caret"
```

---

### Task 3: Full End-to-End Verification

**Files:**
- Verify: Full client app & backend connectivity.

- [ ] **Step 1: Check build & run dev server**
Run: `npm run build`
Ensure build exits with code 0.

- [ ] **Step 2: Inspect rendered DOM output**
Verify no instances of `🎤` or trailing `•••` exist in source or compiled output.

- [ ] **Step 3: Commit all changes**
```bash
git commit --allow-empty -m "chore: verify flat listening and streaming UI overhaul"
```

