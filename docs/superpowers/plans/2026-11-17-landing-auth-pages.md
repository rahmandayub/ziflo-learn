# Landing / Signin / App Routes Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Split the single-screen Nuxt app into three real routes — public landing at `/`, auth form at `/signin`, chat at `/app` — so a first-time visitor meets an explanation of Ziflo before a login card.

**Architecture:** `app/app.vue` becomes the root (`<NuxtPage />` + the global stylesheet). Today's whole shell moves verbatim into `app/pages/app.vue`. A single composable, `useAuthRouteGuard`, decides per page whether to wait, render, or redirect, because `useAuth` is a client-booted singleton. The landing page is static marketing built from existing tokens and assets; the auth component moves out of `chat/` and gains one display-only `initialTab` prop.

**Tech Stack:** Nuxt 4 (file-based routing, no `pages/` today), Vue 3 SFCs, Tailwind with the project's custom tokens, `node --test` source-regex suites, Go backend (one redirect line changed).

**Spec:** `docs/superpowers/specs/2026-11-17-landing-auth-pages-design.md`

## Global Constraints

- Auth page route is **`/signin`**, never `/auth`: `/auth/*` belongs to the Go API and the Nuxt dev proxy (`nuxt.config.ts:67-69`) forwards that prefix before the page router runs.
- No stock photography and no external image URLs anywhere in the landing page; use only `public/ziflo-mark.svg` and `public/kai-avatar.png`.
- Every user-facing string goes through `t()` from `app/utils/i18n.ts`; landing keys live under the `landing.*` namespace.
- Use only existing Tailwind tokens: `canvas`, `surface`, `surface-soft`, `ink`, `ink-muted`, `border`, `coral`, `coral-soft`, `yellow`, `yellow-soft`, `font-display`. No new colours, fonts, or dependencies.
- Redirects use `navigateTo(path, { replace: true })` and run in the browser only (`import.meta.client`).
- Login stays mandatory; no guest call, no anonymous demo.
- `AuthView`'s auth logic does not change. The only addition is `initialTab?: 'login' | 'register'` (default `'login'`), display-only.
- Delete-account stays in `app/components/chat/TopNav.vue` inside `/app`; it does not move to `/signin`.
- Verify with `npm test` (runs `node --test "tests/*.test.mjs"`) and `cd backend && go test ./...`. Both must pass at the end of every task.

## Review Focus

1. **A signed-in visitor opening `/`** must not see the marketing page flash before being sent to `/app`; the guard's `loading` placeholder must hold the frame.
2. **A signed-out visitor opening `/app` directly** (typed URL, old bookmark, back button) must land on `/signin`, and the server-rendered response must contain no chat shell, `TopNav`, or welcome screen.
3. **A session expiring mid-call** (401 pre-flight) must send the user to `/signin` with the existing notice text visible, and must not leave a live socket or mic stream open.
4. **Google sign-in returning from the OAuth callback** must land on `/app`, and a `view=delete-account` hint must still open the delete dialog for the right user.
5. **`/signin?tab=register`** must open the register tab, while `/signin` with no parameter and `/signin?tab=garbage` must open the login tab without error.

---

### Task 1: Route skeleton — root app, `/app` shell, stub pages, repointed tests

**Files:**
- Create: `app/pages/app.vue`
- Create: `app/pages/index.vue`
- Create: `app/pages/signin.vue`
- Modify: `app/app.vue` (script removed, template becomes `<NuxtPage />`, `<style>` kept)
- Modify: `app/components/chat/ChatPage.vue` (remove `AuthView` import + loading/loggedOut branches; see Task 2 for the full template unwrap)
- Test: `tests/scroll-and-jump.test.mjs`, `tests/live-session-reducer.test.mjs`, `tests/settings-modal.test.mjs`, `tests/tap-to-toggle.test.mjs`, `tests/auth-view.test.mjs`

**Interfaces:**
- Produces: `app/pages/index.vue`, `app/pages/signin.vue`, `app/pages/app.vue` as route entries; `pages/app.vue` holds the shell content the four repointed suites assert on.

- [ ] **Step 1: Write the failing test for the route skeleton**

Add to `tests/tap-to-toggle.test.mjs` (append a new test, do not edit the existing one yet):

```js
test('routes are split into landing, signin and app pages', () => {
  assert.ok(existsSync('app/pages/index.vue'), 'landing page must exist')
  assert.ok(existsSync('app/pages/signin.vue'), 'signin page must exist')
  assert.ok(existsSync('app/pages/app.vue'), 'app page must exist')
  const root = readFileSync('app/app.vue', 'utf8')
  assert.match(root, /<NuxtPage\s*\/?>/, 'root app.vue must render NuxtPage')
  assert.doesNotMatch(root, /useLiveSession/, 'root app.vue must hold no session state')
  assert.match(root, /\.chat-scroll-mask/, 'global styles must stay in the root so components keep them')
  const signin = readFileSync('app/pages/signin.vue', 'utf8')
  assert.doesNotMatch(signin, /\/auth['"\s]/, 'the signin route must never be spelled /auth')
})
```

Add `import { existsSync } from 'node:fs'` to that file's imports if absent.

- [ ] **Step 2: Run it and confirm it fails**

Run: `node --test tests/tap-to-toggle.test.mjs`
Expected: FAIL — `app/pages/index.vue` does not exist.

- [ ] **Step 3: Move the shell into `app/pages/app.vue` and make `app.vue` the root**

Copy the entire current `app/app.vue` `<script setup>` block and template body into `app/pages/app.vue`. Keep every line of logic identical; the only edits are relative import paths (`~/components/...` already absolute, so unchanged) and dropping nothing. Keep `<style>` in the root file only.

Then replace `app/app.vue` with:

```vue
<template>
  <NuxtPage />
</template>
```

followed by the existing `<style>` block verbatim (`:root` font vars, `*`, scrollbar, `.audio-bar`, `@keyframes bounceWave`, `.keycap-3d`, `.focus-glow-orb`, `.chat-scroll-mask`, `prefers-reduced-motion`). These stay global because `ChatStream.vue:136`, `FocusMode.vue:237` and `PttHintCard.vue:25` use those classes.

- [ ] **Step 4: Create the two stub pages**

`app/pages/index.vue` and `app/pages/signin.vue`, each temporarily:

```vue
<template>
  <div class="bg-canvas text-ink h-screen" />
</template>
```

Task 2 and Task 3 replace these bodies.

- [ ] **Step 5: Repoint the four `app/app.vue` readers at `app/pages/app.vue`**

In `tests/scroll-and-jump.test.mjs:35`, `tests/live-session-reducer.test.mjs:292` and `:386`, `tests/settings-modal.test.mjs:44`, `tests/tap-to-toggle.test.mjs:300`: change `readFileSync('app/app.vue', 'utf8')` to `readFileSync('app/pages/app.vue', 'utf8')`. No assertion text changes.

- [ ] **Step 6: Run the affected suites**

Run: `node --test tests/scroll-and-jump.test.mjs tests/live-session-reducer.test.mjs tests/settings-modal.test.mjs tests/tap-to-toggle.test.mjs tests/layout-and-polish.test.mjs`
Expected: PASS.

- [ ] **Step 7: Run the whole suite to see the known breakages**

Run: `npm test`
Expected: only `tests/auth-view.test.mjs` fails (its `ChatPage renders AuthView` assertion). Task 2 fixes it; do not patch it here.

- [ ] **Step 8: Commit**

```bash
git add app/app.vue app/pages tests/scroll-and-jump.test.mjs tests/live-session-reducer.test.mjs tests/settings-modal.test.mjs tests/tap-to-toggle.test.mjs
git commit -m "refactor(routes): split shell into app page and add route stubs"
```

---

### Task 2: Auth route guard and ChatPage cleanup

**Files:**
- Create: `app/composables/useAuthRouteGuard.ts`
- Modify: `app/pages/index.vue`, `app/pages/signin.vue`, `app/pages/app.vue`
- Modify: `app/components/chat/ChatPage.vue:4` (drop import) and its template branches at `:322-336`
- Test: `tests/auth-route-guard.test.mjs` (new), `tests/auth-view.test.mjs`

**Interfaces:**
- Consumes: `useAuth()` from `app/composables/useAuth.ts` — `state: Ref<'loading'|'loggedOut'|'ready'>`, `booted: Promise<boolean>`.
- Produces:
  - `export function redirectTargetFor(required: 'ready' | 'loggedOut', state: AuthState): string | null` — pure, unit-testable.
  - `export function useAuthRouteGuard(required: 'ready' | 'loggedOut'): { pending: Ref<boolean> }` — `pending` is true while `state === 'loading'`; a client-only `watch` with `immediate: true` navigates to the target with `{ replace: true }`.

- [ ] **Step 1: Write the failing test**

Create `tests/auth-route-guard.test.mjs`:

```js
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { redirectTargetFor } from '../app/composables/useAuthRouteGuard.ts'

test('redirectTargetFor maps auth state to the right destination', () => {
  assert.equal(redirectTargetFor('loggedOut', 'loading'), null, 'never redirect before boot')
  assert.equal(redirectTargetFor('loggedOut', 'loggedOut'), null, 'signed-out visitors stay put')
  assert.equal(redirectTargetFor('loggedOut', 'ready'), '/app', 'signed-in visitors skip landing/signin')
  assert.equal(redirectTargetFor('ready', 'loading'), null)
  assert.equal(redirectTargetFor('ready', 'ready'), null)
  assert.equal(redirectTargetFor('ready', 'loggedOut'), '/signin', 'signed-out visitors go to signin, never /auth')
})

test('the guard is client-only and replaces history', () => {
  const code = readFileSync('app/composables/useAuthRouteGuard.ts', 'utf8')
  assert.match(code, /import\.meta\.client/, 'navigation must not run during SSR')
  assert.match(code, /replace:\s*true/, 'redirects must replace history so back does not bounce')
  assert.match(code, /\/signin/, 'signed-out destination must be /signin')
  assert.doesNotMatch(code, /navigateTo\(['"]\/auth/, 'the guard must never navigate to /auth')
})

test('pages gate their content on the guard placeholder', () => {
  for (const f of ['app/pages/index.vue', 'app/pages/signin.vue', 'app/pages/app.vue']) {
    const code = readFileSync(f, 'utf8')
    assert.match(code, /useAuthRouteGuard/, `${f} must use the shared guard`)
    assert.match(code, /pending/, `${f} must hold the frame while auth loads`)
  }
})
```

- [ ] **Step 2: Run it and confirm it fails**

Run: `node --test tests/auth-route-guard.test.mjs`
Expected: FAIL — cannot resolve `useAuthRouteGuard.ts`.

- [ ] **Step 3: Implement `app/composables/useAuthRouteGuard.ts`**

```ts
import { computed, watch, type Ref } from 'vue'
import { useAuth, type AuthState } from '~/composables/useAuth'

export function redirectTargetFor(
  required: 'ready' | 'loggedOut',
  state: AuthState
): string | null
```

Rules: `'loading'` → `null`; `required === 'loggedOut' && state === 'ready'` → `'/app'`; `required === 'ready' && state === 'loggedOut'` → `'/signin'`; otherwise `null`.

`useAuthRouteGuard` returns `{ pending: computed(() => auth.state.value === 'loading') }` and registers the redirect as `watch(auth.state, (s) => { if (!import.meta.client) return; const target = redirectTargetFor(required, s); if (target) navigateTo(target, { replace: true }) }, { immediate: true })`. No `?next=` parameter: there is exactly one post-login destination, `/app`.

- [ ] **Step 4: Wire the guard into the three pages**

- `app/pages/index.vue` and `app/pages/signin.vue`: call `useAuthRouteGuard('loggedOut')`; render the page body inside `v-if="!pending"` and a centred spinner inside `v-else` (reuse the existing markup from `ChatPage.vue:325-334`: `animate-spin w-9 h-9 rounded-full border-2 border-border border-t-coral`, wrapped in a `bg-canvas h-screen` container so it is layout-stable).
- `app/pages/app.vue`: call `useAuthRouteGuard('ready')` and gate the existing root `<div class="bg-canvas text-ink h-screen ...">` on `v-if="!pending"`. The shell must not be in the SSR output for a signed-out visitor; the placeholder container takes its place.

Delete-account continuity needs no extra code: `ChatPage.vue`'s existing `watch(loginRequired, …)` calls `auth.requireLogin()`, which sets `state = 'loggedOut'` and keeps `notice`; the guard's watch then navigates to `/signin`, where `AuthView` already renders `auth.notice`.

**Teardown on redirect.** `useLiveSession` registers no lifecycle hook, and `endCall()` (line 2304 of `app/composables/useLiveSession.ts`) closes the socket and stops the recorder and player. When the guard moves a visitor off `/app`, the shell unmounts but the call would stay open — the mic keeps recording and the socket stays connected past the redirect. In `app/pages/app.vue`, watch the auth state alongside the guard and call `endCall()` once when it stops being `'ready'`:

```ts
watch(() => auth.state.value, (s, prev) => {
  if (prev === 'ready' && s !== 'ready') endCall()
})
```

Do the same in the page's `onBeforeUnmount` (`endCall()`), so any non-auth navigation away from `/app` also stops the mic and socket.

- [ ] **Step 5: Remove the auth branches from ChatPage**

In `app/components/chat/ChatPage.vue`:
- Delete `import AuthView from './AuthView.vue'` (line 4).
- Delete the `v-if="auth.state.value === 'loading'"` spinner block and the `<AuthView v-else-if="auth.state.value === 'loggedOut'" />` line (around 322-336).
- Unwrap the `<template v-else>` branch: its children become direct children of `<main>`.
- Keep `const auth = useAuth()` and the `loginRequired` watch; keep the start-call guard requiring `auth.state.value === 'ready'`.

- [ ] **Step 6: Rewrite the ChatPage half of `tests/auth-view.test.mjs`**

Replace the second test body with:

```js
test('auth is gated by routes, not by ChatPage', () => {
  const chatPage = readFileSync('app/components/chat/ChatPage.vue', 'utf8')
  assert.doesNotMatch(chatPage, /AuthView/, 'ChatPage must not render the auth form any more')
  assert.match(chatPage, /state\.value !== 'ready'/, 'startCall must stay guarded by the ready state')
  assert.match(chatPage, /loginRequired/, 'a 401 pre-flight must still raise the login signal')
  const appPage = readFileSync('app/pages/app.vue', 'utf8')
  assert.match(appPage, /ChatPage/, 'the app page must render ChatPage')
  assert.match(appPage, /useAuthRouteGuard\('ready'\)/, 'the app page must require a session')
  const signin = readFileSync('app/pages/signin.vue', 'utf8')
  assert.match(signin, /useAuthRouteGuard\('loggedOut'\)/, 'the signin page must bounce signed-in users to /app')
})
```

- [ ] **Step 7: Run the tests**

Run: `node --test tests/auth-route-guard.test.mjs tests/auth-view.test.mjs && npm test`
Expected: PASS.

Add this assertion to `tests/auth-route-guard.test.mjs` before running, so the teardown cannot be dropped later:

```js
test('leaving the app page tears the call down', () => {
  const code = readFileSync('app/pages/app.vue', 'utf8')
  assert.match(code, /onBeforeUnmount/, 'the app page must clean up on unmount')
  assert.match(code, /endCall\(\)/, 'leaving the app page must hang up the live call')
  assert.match(code, /prev === 'ready'[\s\S]{0,80}endCall\(\)/, 'auth leaving ready must hang up')
})
```

- [ ] **Step 8: Manually confirm both review-focus paths**

Run: `make dev`, then in a browser: with no cookie, open `/app` → lands on `/signin`; with a signed-in cookie, open `/` → lands on `/app` with no landing flash. Record both results in the commit message body.

- [ ] **Step 9: Commit**

```bash
git add app/composables/useAuthRouteGuard.ts app/pages app/components/chat/ChatPage.vue tests/auth-route-guard.test.mjs tests/auth-view.test.mjs
git commit -m "feat(routes): gate pages on auth state and drop in-page auth swap"
```

---

### Task 3: Move `AuthView` to `components/auth` and add `/signin`

**Files:**
- Move: `app/components/chat/AuthView.vue` → `app/components/auth/AuthView.vue`
- Modify: `app/pages/signin.vue`
- Test: `tests/auth-view.test.mjs`

**Interfaces:**
- Produces: `AuthView` with `withDefaults(defineProps<{ initialTab?: 'login' | 'register' }>(), { initialTab: 'login' })`, seeding `activeTab` only.

- [ ] **Step 1: Write the failing test**

Update the first test in `tests/auth-view.test.mjs`: change its path to `app/components/auth/AuthView.vue` and append:

```js
  assert.match(code, /initialTab/, 'AuthView must accept a display-only initial tab')
  assert.match(code, /initialTab:\s*'login'/, 'the default tab must be login')
  assert.match(code, /ref<[^>]*>\(props\.initialTab\)/, 'the prop may only seed the active tab')
```

Add a new test:

```js
test('the signin page renders AuthView and honours ?tab=register', () => {
  const code = readFileSync('app/pages/signin.vue', 'utf8')
  assert.match(code, /AuthView/, 'the signin page must render the auth component')
  assert.match(code, /tab/, 'the signin page must read the tab display hint')
  assert.match(code, /'register'/, 'the register hint must map to the register tab')
  assert.match(code, /from '~\/utils\/i18n'|useAuthRouteGuard/, 'the signin page must stay inside the app conventions')
})
```

- [ ] **Step 2: Run it and confirm it fails**

Run: `node --test tests/auth-view.test.mjs`
Expected: FAIL — no such file `app/components/auth/AuthView.vue`.

- [ ] **Step 3: Move the component and add the prop**

`git mv app/components/chat/AuthView.vue app/components/auth/AuthView.vue`. In its script, add the props block and derive the initial tab from the route query:

```ts
const route = useRoute()
const props = withDefaults(defineProps<{ initialTab?: 'login' | 'register' }>(), {
  initialTab: 'login',
})
const activeTab = ref<'login' | 'register'>(props.initialTab)
```

Nothing else changes: same tabs, same validation, same `auth.login` / `auth.register` / `auth.loginWithGoogle` calls, same i18n keys.

- [ ] **Step 4: Write `app/pages/signin.vue`**

Render `AuthView` inside the same centred canvas wrapper `AuthView` already uses (`w-full flex-1 h-full flex items-center justify-center px-5 py-8 overflow-y-auto bg-canvas select-none`), passing `:initial-tab="route.query.tab === 'register' ? 'register' : 'login'"` from `useRoute()`. Keep `useAuthRouteGuard('loggedOut')` and the `pending` spinner. Any value other than the literal string `register` falls back to `login`.

- [ ] **Step 5: Run the tests**

Run: `node --test tests/auth-view.test.mjs && npm test`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add app/components/auth app/components/chat/AuthView.vue app/pages/signin.vue tests/auth-view.test.mjs
git commit -m "feat(auth): move AuthView behind a /signin route with an initial tab hint"
```

---

### Task 4: Landing page, copy, and Kai mockup

**Files:**
- Create: `app/components/marketing/LandingView.vue`
- Create: `app/components/marketing/KaiPreview.vue`
- Modify: `app/utils/i18n.ts` (append a `landing.*` block inside `const en`)
- Modify: `app/pages/index.vue`
- Test: `tests/landing-page.test.mjs` (new), `tests/i18n-and-limits.test.mjs` (append one test)

**Interfaces:**
- Consumes: `t(key)` from `app/utils/i18n.ts`; `useAuthRouteGuard('loggedOut')` from Task 2.
- Produces: `LandingView.vue` (no props, static) and `KaiPreview.vue` (no props, `aria-hidden` decorative).

- [ ] **Step 1: Write the failing test**

Create `tests/landing-page.test.mjs`:

```js
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { t } from '../app/utils/i18n.ts'

test('the landing page renders LandingView behind the auth guard', () => {
  const page = readFileSync('app/pages/index.vue', 'utf8')
  assert.match(page, /LandingView/, 'index.vue must render the landing component')
  assert.match(page, /useAuthRouteGuard\(['"]loggedOut['"]\)/, 'signed-in visitors must be redirected')
})

test('the landing page is marketing only: no session, no audio, no stock imagery', () => {
  const code = readFileSync('app/components/marketing/LandingView.vue', 'utf8')
  assert.doesNotMatch(code, /useLiveSession/, 'the landing page must not touch the live session')
  assert.doesNotMatch(code, /https?:\/\//, 'no external image or asset URLs')
  assert.match(code, /ziflo-mark\.svg/, 'brand mark must come from public/')
  assert.match(code, /kai-avatar\.png/, 'Kai must come from public/')
  assert.match(code, /\/signin/, 'the call to action must point at /signin')
  assert.doesNotMatch(code, /['"`]\/auth['"`?\/]/, 'the landing page must never link to /auth')
  assert.match(code, /from '~\/utils\/i18n'/, 'all copy must come from the i18n catalogue')
})

test('the Kai mockup is decorative and not clickable', () => {
  const code = readFileSync('app/components/marketing/KaiPreview.vue', 'utf8')
  assert.match(code, /aria-hidden/, 'the mockup must be hidden from assistive tech')
  assert.doesNotMatch(code, /<button|<a\s|<NuxtLink/, 'the mockup carries no actions')
  assert.match(code, /landing\.mockup\./, 'sample text must come from i18n')
})

test('every landing string is present', () => {
  for (const key of [
    'landing.nav.signIn',
    'landing.nav.getStarted',
    'landing.hero.headline',
    'landing.hero.subline',
    'landing.hero.cta',
    'landing.value.live.title',
    'landing.value.live.body',
    'landing.value.corrections.title',
    'landing.value.corrections.body',
    'landing.value.progress.title',
    'landing.value.progress.body',
    'landing.mockup.userLine',
    'landing.mockup.correction',
    'landing.mockup.alt',
    'landing.footer',
  ]) {
    assert.notEqual(t(key), key, `missing landing copy: ${key}`)
  }
})
```

- [ ] **Step 2: Run it and confirm it fails**

Run: `node --test tests/landing-page.test.mjs`
Expected: FAIL — no such file `app/components/marketing/LandingView.vue`.

- [ ] **Step 3: Add the `landing.*` copy to `app/utils/i18n.ts`**

Exact values:

```ts
  // --- Landing page ------------------------------------------------------
  'landing.nav.signIn': 'Sign in',
  'landing.nav.getStarted': 'Get started',
  'landing.hero.headline': 'Speak English out loud, every single day.',
  'landing.hero.subline':
    'Kai is a voice tutor who listens to you, replies like a person, and corrects your grammar inside the conversation — no text chat, no lessons.',
  'landing.hero.cta': 'Start speaking',
  'landing.value.live.title': 'Live voice conversation',
  'landing.value.live.body': 'Talk naturally. Kai answers out loud, in real time.',
  'landing.value.corrections.title': 'Corrections while you speak',
  'landing.value.corrections.body': 'Fixes arrive mid-conversation, so you learn in the moment.',
  'landing.value.progress.title': 'Saved to your account',
  'landing.value.progress.body': 'Every correction is kept, so you can revisit what tripped you up.',
  'landing.mockup.userLine': 'I go to cafe yesterday',
  'landing.mockup.correction': 'I went to the café yesterday',
  'landing.mockup.alt':
    'Example exchange: a learner says "I go to cafe yesterday" and Kai shows the corrected sentence "I went to the café yesterday".',
  'landing.footer': 'Ziflo · Practice English out loud with Kai.',
```

- [ ] **Step 4: Write `KaiPreview.vue`**

A fixed-width card: `kai-avatar.png` in the same concentric-ring treatment as `WelcomeView.vue:59-88` (outer `w-52 h-52 rounded-full border border-coral/15` ring with a `bg-radial from-coral/[0.12]` aura, inner `border-coral/20` ring, avatar at `w-32 h-32 rounded-full object-cover`). Below it, a user bubble using `bg-surface border border-border rounded-2xl px-4 py-3 text-sm text-ink` with `t('landing.mockup.userLine')`, and a correction chip using `bg-coral-soft text-ink border border-coral/30 rounded-xl px-3 py-2 text-sm` prefixed by a `✎` glyph with `t('landing.mockup.correction')`. Root element carries `aria-hidden="true"`. No buttons or links. Hidden on screens below `sm` via `hidden sm:block` if it crowds the fold; that is the builder's call.

- [ ] **Step 5: Write `LandingView.vue`**

Structure, all classes from existing tokens:
1. Header row: `ziflo-mark.svg` + `Ziflo` wordmark (`font-extrabold tracking-tight text-ink`), `Sign in` as a quiet `<NuxtLink to="/signin" class="text-sm font-semibold text-ink-muted hover:text-ink">`, and `Get started` as a coral pill `<NuxtLink to="/signin?tab=register" class="rounded-full bg-coral text-white px-4 py-2 text-sm font-semibold">`.
2. Hero: two-column from `md` (copy left, `KaiPreview` right), stacked below. `h1` uses `font-display text-3xl sm:text-4xl md:text-5xl font-bold text-ink tracking-tight leading-[1.1]` with `t('landing.hero.headline')`; sub-line in `text-base text-ink-muted max-w-xl leading-relaxed`; primary coral pill CTA `t('landing.hero.cta')` → `/signin?tab=register`.
3. Three value points in a `grid sm:grid-cols-3 gap-6` list, each a title in `font-semibold text-ink` and body in `text-sm text-ink-muted`.
4. Footer line in `text-xs text-ink-muted`, centred.

The page must fit one viewport at 1280×800 without vertical scroll. Copy comes only from `t('landing.*')`.

- [ ] **Step 6: Render it from `app/pages/index.vue`**

`<LandingView v-if="!pending" />` with the spinner placeholder from Task 2 for `v-else`, inside a `bg-canvas h-screen overflow-y-auto` container.

- [ ] **Step 7: Run the tests**

Run: `node --test tests/landing-page.test.mjs tests/i18n-and-limits.test.mjs && npm test`
Expected: PASS.

- [ ] **Step 8: Check the page in the browser**

With `make dev` and no session cookie, open `/`: the landing renders at 1280×800 with no vertical scroll, the coral CTA opens `/signin?tab=register` with the register tab active, and `Sign in` opens `/signin` on the login tab. Take a screenshot at 390×844 too and confirm the header does not wrap badly.

- [ ] **Step 9: Commit**

```bash
git add app/components/marketing app/pages/index.vue app/utils/i18n.ts tests/landing-page.test.mjs
git commit -m "feat(landing): add one-screen marketing page with Kai mockup"
```

---

### Task 5: Send Google sign-in to `/app`

**Files:**
- Modify: `backend/internal/auth/oauth.go:592`
- Test: `backend/internal/auth/oauth_test.go` (append one assertion)
- Modify: `README.md` auth section (one line noting the route split)

**Interfaces:**
- Consumes: nothing from earlier tasks in Go; the redirect destination `'/app'` is the route created in Task 1.

- [ ] **Step 1: Write the failing test**

Append to `oauth_test.go`, mirroring the setup of `TestLinkClearsPasswordAndKillsSessions` (`testOAuth`, `HashPassword`, `CreateUser`, `CreateSession`, `doOAuthStart`, `oauthStateCookieFrom`, `doOAuthCallback` are already in this file):

```go
func TestCallbackRedirectsToAppRoute(t *testing.T) {
	ctx := context.Background()
	s, o := testOAuth(t, func(o *OAuth) {
		o.Verify = func(ctx context.Context, raw, nonce string) (GoogleClaims, error) {
			return GoogleClaims{
				Sub: "google-sub-approute", Email: "approute@example.com",
				EmailVerified: true, Name: "App Route User", Nonce: nonce,
			}, nil
		}
	})
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if _, err := s.CreateUser(ctx, "approute@example.com", hash, "App Route User"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	rr := doOAuthStart(t, o, "", nil)
	stateCookie := oauthStateCookieFrom(t, rr)
	cb := doOAuthCallback(t, o, "?state="+stateCookie.Value+"&code=c", stateCookie)
	if cb.Code != http.StatusFound {
		t.Fatalf("callback = %d, want 302 (body %q)", cb.Code, cb.Body.String())
	}
	loc := cb.Result().Header.Get("Location")
	if !strings.HasPrefix(loc, "/app") {
		t.Fatalf("callback redirect %q must land on the app route, not the landing page", loc)
	}
}
```

- [ ] **Step 2: Run it and confirm it fails**

Run: `cd backend && go test ./internal/auth/ -run TestCallbackRedirectsToAppRoute -v`
Expected: FAIL — `callback redirect "/" must land on the app route, not the landing page`.

- [ ] **Step 3: Change the redirect target**

`backend/internal/auth/oauth.go:592`: `loc := "/"` → `loc := "/app"`. Query hints keep appending unchanged.

- [ ] **Step 4: Run the backend tests**

Run: `cd backend && go test ./...`
Expected: PASS.

- [ ] **Step 5: Update the README**

In the auth section, add one line: signed-out visitors land on `/`, the auth form lives at `/signin`, and the app lives at `/app`; `/auth/*` remains the API prefix.

- [ ] **Step 6: Full verification**

Run: `make test` (backend with race + `npm test`). Expected: all PASS.

- [ ] **Step 7: Commit**

```bash
git add backend/internal/auth/oauth.go backend/internal/auth/oauth_test.go README.md
git commit -m "fix(auth): return Google sign-in to the app route"
```

---

## Self-review notes

- Every spec section maps to a task: routes and guard (Tasks 1-2), component move and `initialTab` (Task 3), landing, copy and mockup (Task 4), backend redirect, README and the test repointing (Tasks 1 and 5).
- The spec's `?tab=register` hint is display-only and never reaches the submit path; Task 3's test pins that.
- The four suites that read the old shell are repointed in Task 1, before the shell assertion disappears from `app/app.vue`.
