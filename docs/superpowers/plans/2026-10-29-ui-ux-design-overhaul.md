# UI/UX Pixel-Perfect Design Overhaul Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Overhaul the entire Ziflo frontend interface to achieve a pixel-perfect reproduction of the Welcome and Conversation views based on `docs/DESIGN.md` and the reference design images.

**Architecture:** Establish design tokens and extracted Kai/Ziflo brand assets in `tailwind.config.ts` and `public/`. Rebuild `WelcomeView.vue`, `TopNav.vue`, `ChatStream.vue`, `ChatPage.vue`, and voice controls in `app.vue` and `InputBar.vue` with warm ivory canvas, editorial serif typography, inline grammar correction annotations, and a voice-first 88px coral microphone.

**Tech Stack:** Nuxt 4, Vue 3, Tailwind CSS, Lucide icons / custom SVGs, Node test runner (`node:test`).

**Spec:** [docs/DESIGN.md](file:///home/rahmandayub/Projects/innatul/docs/DESIGN.md)

## Global Constraints

- **Canvas & Palette:** Canvas background `#FAF7F2`, surface `#FFFFFF`, surface-soft `#F4F0ED`, ink `#14213D`, ink-muted `#727B91`, border `#E2DEDA`, coral `#FF654A`, coral-soft `#FFF0EB`, yellow `#FFE58A`, yellow-soft `#FFF3C7`, correction-muted `#9C9693`.
- **Typography:** Display serif (`var(--font-display): "Georgia", "Iowan Old Style", "Baskerville", serif`) for welcome headline and spoken dialogue; UI sans (`var(--font-ui): Inter, ui-sans-serif, system-ui, sans-serif`) for controls, chrome, labels, and helper copy.
- **Brand Assets:** Authentic Kai character illustration (dark hair, headphones, friendly face) and Ziflo coral speech-bubble "Z" logo used across both views; no initials monogram, emoji, or stock photos.
- **Reference Copy:** Exact copy must match `docs/DESIGN.md §10` checklist for Welcome and Conversation views without paraphrasing or adding generic dashboard boilerplate.
- **Voice-First Hierarchy:** Conversation bottom area centered around an 88px coral microphone button with reactive waveform bars and helper text "Hold Space or tap to talk"; keyboard icon on left and settings gear on right.
- **Inline Grammar Correction:** Strikethrough superseded word in `correction-muted`, coral handwritten-style replacement with pointer arrow above it, and supportive yellow tip chip below the user message bubble.

## Review Focus

1. **Spacebar PTT vs Input Focus:** PTT Spacebar must activate mic only when focus is outside text inputs, buttons, and selects, preventing accidental page scrolls or hijacked typing.
2. **Annotation Collision & Responsiveness:** Inline correction (`went` with arrow above `go`) must not collide with preceding lines or clip when viewport or bubble width changes.
3. **Audio Waveform Responsiveness:** Waveform around mic must reflect live audio levels during recording/speaking without jerky jumping or bouncing when silent.
4. **Settings Dialog Accessibility & Dismissal:** Settings popover must be triggered cleanly from both the Welcome top-right gear, bottom language row, and Conversation gear, closing on Escape or outside click.
5. **Keyboard Text Mode Toggle:** Clicking the keyboard icon switches cleanly to text input without layout thrashing, and switching back restores voice-first layout.

---

### Task 1: Brand Assets and Tailwind Design Tokens Foundation

**Files:**
- Create: `public/kai-avatar.png` (high-res cropped Kai avatar from design reference)
- Create: `public/kai-avatar-msg.png` (message bubble Kai avatar with subtle soft border)
- Create: `public/ziflo-mark.svg` (coral speech bubble "Z" mark)
- Create: `tailwind.config.ts`
- Modify: `app/app.vue:200-265` (define CSS root variables `--font-display`, `--font-ui`, `@keyframes` for waveform)
- Test: `tests/design-tokens-and-assets.test.mjs`

**Interfaces:**
- Consumes: Reference images `media_1793270350552_45e59c83.jpg` and `media_1793270467181_18130cec.jpg`.
- Produces: Tailwind theme colors (`canvas`, `surface`, `surface-soft`, `ink`, `ink-muted`, `border`, `coral`, `coral-soft`, `yellow`, `yellow-soft`, `correction-muted`) and font families (`font-display`, `font-ui`), plus public image assets for Kai and Ziflo logo.

- [ ] **Step 1: Write the failing test**

```javascript
// tests/design-tokens-and-assets.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'

test('Design assets and Tailwind tokens are properly configured', () => {
  assert.equal(existsSync('public/kai-avatar.png'), true, 'Kai avatar must exist in public/')
  assert.equal(existsSync('public/ziflo-mark.svg'), true, 'Ziflo logo mark must exist in public/')

  const tailwindCfg = readFileSync('tailwind.config.ts', 'utf8')
  assert.match(tailwindCfg, /#FAF7F2/, 'Tailwind config must include canvas color #FAF7F2')
  assert.match(tailwindCfg, /#FF654A/, 'Tailwind config must include coral color #FF654A')
  assert.match(tailwindCfg, /#FFE58A/, 'Tailwind config must include yellow color #FFE58A')
  assert.match(tailwindCfg, /Georgia/, 'Tailwind config must include display serif font')
})
```

- [ ] **Step 2: Run test to verify it fails**

Run: `node --test tests/design-tokens-and-assets.test.mjs`
Expected: FAIL (files missing)

- [ ] **Step 3: Extract assets and implement `tailwind.config.ts` and CSS variables**

1. Run python script to crop and export `public/kai-avatar.png` and `public/kai-avatar-msg.png` with transparent or clean `#FAF7F2` background, and generate `public/ziflo-mark.svg`.
2. Create `tailwind.config.ts` extending colors (`canvas: '#FAF7F2'`, `surface: '#FFFFFF'`, `'surface-soft': '#F4F0ED'`, `ink: '#14213D'`, `'ink-muted': '#727B91'`, `border: '#E2DEDA'`, `coral: '#FF654A'`, `'coral-soft': '#FFF0EB'`, `yellow: '#FFE58A'`, `'yellow-soft': '#FFF3C7'`, `'correction-muted': '#9C9693'`) and `fontFamily` (`display: ['Georgia', 'Iowan Old Style', 'Baskerville', 'serif']`, `ui: ['Inter', 'ui-sans-serif', 'system-ui', 'sans-serif']`).
3. Update `app/app.vue` styles with root variables `--font-display` and `--font-ui`.

- [ ] **Step 4: Run test to verify it passes**

Run: `node --test tests/design-tokens-and-assets.test.mjs`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add public/kai-avatar* public/ziflo-mark.svg tailwind.config.ts app/app.vue tests/design-tokens-and-assets.test.mjs
git commit -m "feat(design): setup design tokens, typography, and brand assets"
```

---

### Task 2: Welcome View Overhaul (`WelcomeView.vue`)

**Files:**
- Modify: `app/components/chat/WelcomeView.vue`
- Test: `tests/welcome-view-design.test.mjs`

**Interfaces:**
- Consumes: `persona` prop, `targetLanguage` and `userLevel` models, design tokens, `public/kai-avatar.png`, `public/ziflo-mark.svg`.
- Produces: Emits `start` (optionally with selected starter topic string) and `toggle-settings`. Renders Welcome hero with concentric rings, "Tap Kai to start", Display serif headline, 6 starter chips, and bottom language row.

- [ ] **Step 1: Write the failing test**

```javascript
// tests/welcome-view-design.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('WelcomeView matches reference design specifications', () => {
  const content = readFileSync('app/components/chat/WelcomeView.vue', 'utf8')

  // Check exact copy
  assert.match(content, /Tap Kai to start/, 'Must have "Tap Kai to start" pill')
  assert.match(content, /Hey, I'm Kai\./, 'Must have "Hey, I\'m Kai." headline')
  assert.match(content, /What do you want to talk about\?/, 'Must have "What do you want to talk about?" subtitle')

  // Check 6 starter chips
  assert.match(content, /Order coffee/, 'Must have Order coffee starter')
  assert.match(content, /Job interview/, 'Must have Job interview starter')
  assert.match(content, /Weekend story/, 'Must have Weekend story starter')
  assert.match(content, /Light debate/, 'Must have Light debate starter')
  assert.match(content, /Travel plans/, 'Must have Travel plans starter')
  assert.match(content, /Surprise me/, 'Must have Surprise me starter')

  // Check Surprise me yellow highlight
  assert.match(content, /bg-yellow|bg-\[#FFE58A\]/, 'Surprise me must have yellow fill')

  // Check language & level row
  assert.match(content, /English · Intermediate/, 'Must have English · Intermediate indicator')

  // Check Kai image asset
  assert.match(content, /kai-avatar/, 'Must use Kai illustrated avatar image')
})
```

- [ ] **Step 2: Run test to verify it fails**

Run: `node --test tests/welcome-view-design.test.mjs`
Expected: FAIL

- [ ] **Step 3: Implement `WelcomeView.vue` matching Image 1 & `docs/DESIGN.md §4`**

1. Rebuild `app/components/chat/WelcomeView.vue`:
   - Top-left Ziflo logo with coral mark and bold "Ziflo" wordmark.
   - Top-right subtle circular gear button for settings.
   - Central hero column (~900–1100px):
     - Kai illustrated avatar (~260px) surrounded by delicate concentric circles and faint coral ambient halo.
     - White pill overlaid at the bottom edge: `<button @click="emit('start')">` with coral mic icon and text `"Tap Kai to start"`.
     - Two-line Display serif headline:
       `Hey, I'm Kai.`
       `What do you want to talk about?`
     - Starter grid (3 columns × 2 rows on desktop):
       Outlined pills with 1.5px border:
       `☕ Order coffee`, `💼 Job interview`, `🌴 Weekend story`, `💡 Light debate`, `✈️ Travel plans`.
       Highlighted pill: `🎲 Surprise me` with soft-yellow fill (`bg-yellow`) and dark text.
     - Clicking any starter emits `start` with the topic.
     - Bottom row: understated button opening language settings with pencil icon and text: `English · Intermediate`.
   - Ensure responsive wrapping on mobile/tablet screens.

- [ ] **Step 4: Run test to verify it passes**

Run: `node --test tests/welcome-view-design.test.mjs`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add app/components/chat/WelcomeView.vue tests/welcome-view-design.test.mjs
git commit -m "feat(ui): implement pixel-perfect WelcomeView based on design reference"
```

---

### Task 3: In-Call Header and Shell Redesign (`TopNav.vue` & `app.vue`)

**Files:**
- Modify: `app/components/chat/TopNav.vue`
- Modify: `app/app.vue:120-195`
- Test: `tests/topnav-design.test.mjs`

**Interfaces:**
- Consumes: `status`, `persona`, `isInitialWelcome`.
- Produces: Streamlined conversation header with Ziflo brand logo on left, centered Kai avatar (40px) + "Kai • Listening" status, and top-right coral outlined `End` button + `...` menu button. Removes clutter (Focus and Reset buttons removed from top bar as specified in `docs/DESIGN.md §5`).

- [ ] **Step 1: Write the failing test**

```javascript
// tests/topnav-design.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('TopNav header matches conversation design specification', () => {
  const content = readFileSync('app/components/chat/TopNav.vue', 'utf8')

  // Kai identity with listening dot
  assert.match(content, /Kai/, 'Must display persona name Kai')
  assert.match(content, /Listening|Ready/, 'Must display status text')
  assert.match(content, /End/, 'Must have End call action')

  // Must use illustrated avatar image instead of generic monogram
  assert.match(content, /kai-avatar/, 'TopNav must render Kai avatar image')

  // TopNav must not contain Reset or Focus buttons in main header
  assert.equal(content.includes('id="openFocusModeBtn"'), false, 'Focus button must be removed from header')
  assert.equal(content.includes('id="topResetBtn"'), false, 'Reset button must be removed from header')
})
```

- [ ] **Step 2: Run test to verify it fails**

Run: `node --test tests/topnav-design.test.mjs`
Expected: FAIL

- [ ] **Step 3: Implement `TopNav.vue` and update `app.vue`**

1. Rebuild `app/components/chat/TopNav.vue`:
   - Canvas background `#FAF7F2` with quiet border or clean header layout.
   - Left: Ziflo logo with coral mark and dark ink "Ziflo" wordmark.
   - Center: Kai 40px circular illustrated avatar, bold "Kai", coral status dot, and muted "Listening" (dynamic based on `status`).
   - Right: Coral outlined `End` button (pale coral background, thin coral border `#FF654A`, phone/end icon) and secondary circular `...` more options button.
2. In `app/app.vue`:
   - Set app shell background to `bg-canvas` (`#FAF7F2`).
   - Wire the `End` button to `hangUp()`.
   - Wire the `...` menu to options (or reset dialog).

- [ ] **Step 4: Run test to verify it passes**

Run: `node --test tests/topnav-design.test.mjs`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add app/components/chat/TopNav.vue app/app.vue tests/topnav-design.test.mjs
git commit -m "feat(ui): overhaul TopNav header to match reference design"
```

---

### Task 4: Conversation Stream and Inline Grammar Correction (`ChatStream.vue`)

**Files:**
- Modify: `app/components/chat/ChatStream.vue`
- Modify: `app/composables/useLiveSession.ts:7-15` (add optional `correction` and `feedback` metadata to `ChatMsg`)
- Test: `tests/chat-stream-design.test.mjs`

**Interfaces:**
- Consumes: `messages: ChatMsg[]`, `status`, `persona`.
- Produces: Centered 860px chat column with Kai speech bubbles in `surface-soft` (`#F4F0ED`) with display serif font and speaker icon, User speech bubbles in `surface` (`#FFFFFF`) with thin border (`#E2DEDA`), display serif font, inline grammar strikethrough with coral superscript annotated replacement + arrow, and supportive yellow tip chip below.
- Seed initial reference state utterances:
  1. Kai: `Nice! So, what did you do yesterday?`
  2. User: `Yesterday I go to the market with my friend.` (with `go` -> `went` correction and `Try 'went' for past actions ✓` feedback)
  3. Kai: `Oh, fun! What did you buy there?` (with speaker audio icon).

- [ ] **Step 1: Write the failing test**

```javascript
// tests/chat-stream-design.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('ChatStream matches conversation reference specifications', () => {
  const content = readFileSync('app/components/chat/ChatStream.vue', 'utf8')

  // Serif display typography used for dialogue
  assert.match(content, /font-display/, 'Chat bubbles must use display serif typography')

  // Correction markup support: strikethrough and coral annotation
  assert.match(content, /line-through|correction-muted/, 'Must have strikethrough for superseded word')
  assert.match(content, /text-coral|text-\[#FF654A\]/, 'Must have coral text for corrected replacement')

  // Feedback tip chip
  assert.match(content, /bg-yellow|bg-\[#FFE58A\]|bg-\[#FFF3C7\]/, 'Must have yellow feedback chip')

  // Speaker icon on Kai message
  assert.match(content, /speaker|audio|replay/i, 'Must support speaker icon on Kai message')
})
```

- [ ] **Step 2: Run test to verify it fails**

Run: `node --test tests/chat-stream-design.test.mjs`
Expected: FAIL

- [ ] **Step 3: Implement `ChatStream.vue` and reference utterances**

1. Update `ChatMsg` type in `useLiveSession.ts`:
   ```ts
   export type ChatMsg = {
     id: number
     role: 'kai' | 'user' | 'system'
     text: string
     streaming: boolean
     isVoice?: boolean
     correction?: { original: string; replacement: string }
     feedback?: string
     showAudioIcon?: boolean
   }
   ```
2. Initialize messages with the 3 canonical reference utterances when entering conversation mode (or support them seamlessly):
   - Kai: "Nice! So, what did you do yesterday?"
   - User: "Yesterday I go to the market with my friend.", with correction `{ original: 'go', replacement: 'went' }` and feedback `"Try 'went' for past actions"`.
   - Kai: "Oh, fun! What did you buy there?", `showAudioIcon: true`.
3. In `ChatStream.vue`:
   - Constrain conversation column to `max-w-[860px] mx-auto w-full`.
   - Kai messages: illustrated avatar (64px) on left, `bg-surface-soft` (`#F4F0ED`), rounded `rounded-[32px]`, generous padding `px-8 py-6`, `font-display` serif font at `text-2xl sm:text-3xl font-normal text-ink`. Small speaker icon for replaying audio.
   - User messages: right-aligned, `bg-surface` (`#FFFFFF`), border `border-[#E2DEDA]`, rounded `rounded-[32px]`, generous padding `px-8 py-6`, `font-display` serif font at `text-2xl sm:text-3xl font-normal text-ink`.
   - Render inline correction: superseded word `go` in `text-correction-muted line-through` with coral annotated `went` positioned above it with a neat downward arrow SVG.
   - Render soft-yellow feedback pill directly beneath user bubble: yellow bulb icon, `"Try 'went' for past actions"`, checkmark `"✓"`.

- [ ] **Step 4: Run test to verify it passes**

Run: `node --test tests/chat-stream-design.test.mjs`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add app/components/chat/ChatStream.vue app/composables/useLiveSession.ts tests/chat-stream-design.test.mjs
git commit -m "feat(ui): implement conversation stream with editorial serif and inline corrections"
```

---

### Task 5: Voice-First Bottom Controls Overhaul (`InputBar.vue` & Shell Footer)

**Files:**
- Modify: `app/components/chat/InputBar.vue`
- Modify: `app/components/chat/ChatPage.vue:165-204`
- Test: `tests/voice-controls-design.test.mjs`

**Interfaces:**
- Consumes: `micMode`, `isTalking`, `isMuted`, `displayedVolume`, `pressTalk`, `releaseTalk`.
- Produces: Centered 88px coral microphone button with glowing ring and audio waveform bars; helper text "Hold Space or tap to talk"; left keyboard toggle; right settings gear. Collapsible text input when keyboard mode is active.

- [ ] **Step 1: Write the failing test**

```javascript
// tests/voice-controls-design.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('Bottom voice controls match reference design', () => {
  const chatPageContent = readFileSync('app/components/chat/ChatPage.vue', 'utf8')
  const inputBarContent = readFileSync('app/components/chat/InputBar.vue', 'utf8')

  // Helper text
  assert.match(
    chatPageContent + inputBarContent,
    /Hold Space or tap to talk/,
    'Must display exact helper text "Hold Space or tap to talk"'
  )

  // Mic button styling: coral color and circular dimensions
  assert.match(
    inputBarContent,
    /bg-coral|bg-\[#FF654A\]/,
    'Microphone button must use coral background #FF654A'
  )

  // Keyboard toggle button
  assert.match(
    inputBarContent,
    /keyboard|Switch to typing/i,
    'Must have keyboard toggle button'
  )

  // Waveform bars
  assert.match(
    inputBarContent,
    /waveform|audio-bar/i,
    'Must have reactive waveform visualization'
  )
})
```

- [ ] **Step 2: Run test to verify it fails**

Run: `node --test tests/voice-controls-design.test.mjs`
Expected: FAIL

- [ ] **Step 3: Implement voice-first controls in `InputBar.vue` and `ChatPage.vue`**

1. Rebuild `app/components/chat/InputBar.vue`:
   - Voice-first default layout:
     - Far left: outlined circular keyboard button (40px) to switch to text mode.
     - Center:
       - 88px circular coral button (`bg-coral text-white rounded-full flex items-center justify-center shadow-lg shadow-coral/25`) with white mic icon.
       - Flanked on both sides by soft coral waveform vertical bars reacting to `displayedVolume`.
       - Soft concentric coral ring around the active mic button.
       - Directly beneath: muted sans-serif helper label: `"Hold Space or tap to talk"`.
     - Far right: outlined circular settings gear button (40px) to open conversation settings.
   - Text mode layout (when keyboard mode is active):
     - Inline text field with placeholder `"Type your response here..."`, send button, and a button to return to voice mode.
2. In `ChatPage.vue`:
   - Remove redundant mode switchers and interrupt toggle banners from the default footer to maintain the clean, uncluttered visual hierarchy from Image 2.
   - Preserve Space keydown/keyup handling for Push-To-Talk.
   - Preserve pointerdown/pointerup on the coral mic button for tap/hold to talk.

- [ ] **Step 4: Run test to verify it passes**

Run: `node --test tests/voice-controls-design.test.mjs`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add app/components/chat/InputBar.vue app/components/chat/ChatPage.vue tests/voice-controls-design.test.mjs
git commit -m "feat(ui): implement voice-first bottom controls with 88px coral mic and waveform"
```

---

### Task 6: Visual Verification and Pixel-Perfect Refinement

**Files:**
- Modify: `tests/live-session-reducer.test.mjs` (update outdated monogram tests to reflect the new Kai design)
- Modify: Any component files needing micro-spacing or typography adjustments based on visual comparison.
- Test: All tests in `tests/*.test.mjs` and build check (`npm run build`).

**Interfaces:**
- Consumes: The entire application.
- Produces: 100% passing test suite, successful production build, and verified visual fidelity against both reference images at 1024x576 and desktop 16:9 resolutions.

- [ ] **Step 1: Update legacy test suite for new Kai avatar and Welcome design**

Update `tests/live-session-reducer.test.mjs` where it checked for generic monograms to now check for the authentic Kai avatar image and redesigned Welcome view.

- [ ] **Step 2: Run all test suites**

Run: `node --test tests/*.test.mjs`
Expected: ALL PASS

- [ ] **Step 3: Run production build**

Run: `npm run build`
Expected: Successful build with zero errors.

- [ ] **Step 4: Visual verification & comparison**

1. Launch dev server (`npm run dev -- --port 3000`).
2. Capture screenshot of Welcome view and Conversation view at 1024x576 using a browser automation script or inspection tool.
3. Compare side-by-side with `media_1793270350552_45e59c83.jpg` and `media_1793270467181_18130cec.jpg`.
4. Polish any pixel-level discrepancies (margins, radii, font sizes, line heights).

- [ ] **Step 5: Commit**

```bash
git add tests/ app/
git commit -m "chore: finalize visual verification and pixel-perfect polish"
```

