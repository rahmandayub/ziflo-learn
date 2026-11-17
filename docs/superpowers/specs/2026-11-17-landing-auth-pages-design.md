# Landing / Auth / App split — design

Date: 2026-11-17
Status: awaiting approval

## Intent

Today a signed-out visitor to Ziflo sees only a login card with a logo. They
cannot tell what Ziflo is, who Kai is, or why they should make an account. The
login is mandatory (a call cannot start without a session cookie), so the job of
the first screen is to explain the product before asking for credentials — and
once it explains, the login form has to stop competing with the explanation.

Decision taken with the maintainer: **separate the landing page from the auth
page as two real routes**, rather than swapping one component inside a single
page. A real auth URL is shareable ("sign in here") and a real `/` can be
indexed and linked independently.

Decision taken with the maintainer after the builder check: **the auth page
lives at `/signin`, not `/auth`.** `/auth` is already the backend's API prefix
(`/auth/login`, `/auth/register`, `/auth/google/*`) and the Nuxt dev proxy
forwards that prefix to Go before the page router is reached. Verified against
the installed `nitropack`/`h3` sources and by routing a probe request: an
`app.use('/auth', …)` proxy layer matches `/auth`, `/auth/` and
`/auth?tab=register` alike. A page at `/auth` would therefore be unreachable in
`nuxt dev`, and is at risk behind production reverse proxies that forward
`/auth/*` to the Go service. `/signin` keeps the backend, the proxies and the
API docs untouched.

## Goals

- A public landing page at `/` that explains Ziflo in one screen and routes to
  the auth page: headline, one-sentence explanation, a product mockup featuring
  Kai, three value points, a primary call to action.
- An auth page at `/signin` that contains only the existing
  login/register/Google experience (unchanged behaviour, same component, plus
  one optional display-only prop described below).
- The chat experience at `/app`, reachable only with a session; a signed-out
  visitor is sent to `/signin` and lands on `/app` after signing in.
- Every new string lives in the i18n catalogue. Design uses only existing tokens
  (`canvas`, `ink`, `ink-muted`, `border`, `coral`, `coral-soft`, `yellow`,
  `surface`, `surface-soft`, `font-display`) and existing assets
  (`public/ziflo-mark.svg`, `public/kai-avatar.png`).

## Non-goals

- No pricing, marketing nav, testimonials, FAQ, or multi-section scroll. One
  screen only. No email capture or "waitlist".
- No change to auth semantics: login stays mandatory, no guest call, no
  anonymous demo.
- No new imagery: the hero is built from existing components and tokens, not
  stock photos, so there is nothing to credit and nothing to license.
- No change to the live-session, correction, or saved-corrections behaviour.
- No SEO/campaign infrastructure beyond the landing page being server-rendered
  as a normal route.

## Anti-goals

- A landing page that hides or delays the sign-in path, so an existing user has
  to hunt for it.
- A landing page that duplicates the welcome screen's "tap Kai to start" CTA,
  because that CTA is only meaningful once authenticated.
- A second design language. Anything that reads as a different product than the
  chat shell (different type, different palette, stock photography) fails.

## Constraints

- Nuxt 4 app with **no `pages/` directory today**: `app/app.vue` is the entire
  shell (top nav, chat page, settings modal, reset modal, focus mode, saved
  drawer, summary modal, call timer, keydown handling). Adding pages means
  turning `app.vue` into the root and moving that shell into the `/app` page.
- `vue-router` is already a dependency; file-based routing only needs the
  `pages/` directory to start working.
- Auth state is a module-level singleton (`useAuth()`), initialised on the
  browser only (`autoBoot` is false server-side). Route guards must therefore be
  client-side.
- The Google OAuth callback (`backend/internal/auth/oauth.go`) redirects the
  browser to `/`. With `/` becoming the landing page, a freshly signed-in Google
  user would land back on marketing copy; the redirect target should become
  `/app` (or `/app` with the existing query hints appended).
- Tests are source-regex tests over component files and plain unit tests. Four
  suites read `app/app.vue` for shell content that this change moves: 
  `tests/live-session-reducer.test.mjs` (TopNav props and the
  `!isInitialWelcome` gate), `tests/settings-modal.test.mjs` (the settings
  overlay), `tests/tap-to-toggle.test.mjs` (`v-model:talkTrigger`) and
  `tests/scroll-and-jump.test.mjs` (`.chat-scroll-mask`). Those reads must be
  repointed at the page file that now owns each assertion.
  `tests/auth-view.test.mjs` additionally asserts that `ChatPage.vue` renders
  `AuthView` and a spinner; that describes today's structure and is rewritten.

## Approaches considered

1. **Two real routes (`pages/index.vue`, `pages/signin.vue`, `pages/app.vue`)** —
   chosen. Costs a shell refactor (move `app.vue` template into the app page),
   buys shareable URLs, independent landing rendering, working back button, and
   no auth/landing coupling.
2. **One route, two views** — `loggedOut` renders `LandingView`, a button swaps
   in `AuthView` in place. Cheapest and lowest risk, but one URL for two
   concepts, no separate linkable sign-in, back button does nothing, and landing
   cannot be rendered independently. Rejected by the maintainer.
3. **Landing as a static `public/` page outside Nuxt** — would duplicate header,
   tokens and i18n, and can never show "you are signed in, open the app". Rejected.

## The shape to build

### Routes

| Route | Page file | Who sees it |
|---|---|---|
| `/` | `app/pages/index.vue` → `LandingView` | Signed-out visitors. Signed-in visitors are redirected to `/app`. |
| `/signin` | `app/pages/signin.vue` → existing `AuthView` | Signed-out visitors. Signed-in visitors are redirected to `/app`. |
| `/app` | `app/pages/app.vue` → today's `app.vue` shell | Signed-in users. Signed-out visitors are redirected to `/signin`. |

`/auth/*` remains a backend-only prefix and must never be given a page.

### Auth-state gating on every page

`useAuth` is a module singleton that starts at `state = 'loading'` and calls
`/auth/me` once in the browser (`booted` is the promise for that call). Each
page applies one rule, expressed once in a small shared composable
(`app/composables/useAuthRouteGuard.ts`) so the three pages cannot drift apart:

- Wait for `booted` before deciding anything. Render a neutral, layout-stable
  placeholder (the existing spinner, centred on `canvas`) during `loading`, so
  there is no flash of marketing copy for a signed-in visitor and no flash of
  the chat shell for a signed-out one.
- After boot: `/` and `/signin` redirect to `/app` when `state === 'ready'`;
  `/app` redirects to `/signin` when `state === 'loggedOut'`.
- Redirects use `navigateTo(..., { replace: true })` and run on the client only.
  There is no `?next=` parameter: one successful sign-in always lands on `/app`.
- When `requireLogin()` fires mid-session (expired session / 401 pre-flight),
  the app page pushes `/signin` while keeping the notice text in `useAuth`, so
  the auth page shows it exactly as it does today.

### Server rendering

Pages render on the server where `useAuth` never boots. Both `pages/index.vue`
and `pages/signin.vue` are safe on the server because the landing copy is public
and the auth form is inert until a submit handler runs. `pages/app.vue` is not:
the server would emit the full chat shell to a signed-out visitor before the
client redirects. The app page therefore renders its shell only once the guard
resolves `ready` (the shell sits inside the guard's `ready` branch), which
costs one server-rendered frame of the placeholder and guarantees the chat UI is
never delivered to an unauthenticated visitor.

### Files

- `app/app.vue` — becomes the root: keeps the global `<style>` block (fonts,
  scrollbar, `.audio-bar`, `.keycap-3d`, `.focus-glow-orb`, `.chat-scroll-mask`,
  reduced-motion) and renders `<NuxtPage />`. No session state.
- `app/pages/app.vue` — receives today's `app.vue` script and template verbatim,
  wrapped in the route guard's `ready` branch. Behaviour, timers, modals, and
  keyboard handling stay identical.
- `app/pages/index.vue` — renders `LandingView` behind the guard.
- `app/pages/signin.vue` — renders `AuthView` inside the same centred canvas
  layout it has today, behind the guard.
- `app/composables/useAuthRouteGuard.ts` — the single gating rule from
  §Auth-state gating; takes the page's required state (`'ready'` or
  `'loggedOut'`) and exposes the `loading` placeholder decision.
- `app/components/marketing/LandingView.vue` — the landing page itself: header,
  hero, three value points, closing CTA, footer line. Static, no session or
  audio imports.
- `app/components/marketing/KaiPreview.vue` — the decorative product mockup:
  Kai avatar ring, a short user utterance, a coral correction chip, two topic
  chips. Purely presentational; marked `aria-hidden` and paired with real text
  elsewhere so screen readers get the claim in words.

### Component moves

`AuthView.vue` moves from `app/components/chat/` to `app/components/auth/`
(it is no longer a chat surface). Its only change is one optional,
display-only prop: `initialTab?: 'login' | 'register'` (default `'login'`),
which seeds the `activeTab` ref and nothing else — it never touches auth logic
or the submit path. `ChatPage.vue` drops its loading spinner branch and its
`loggedOut` branch, because it can now only render inside `/app` where auth is
already `ready`; the start-call guard (`auth.state.value !== 'ready'`) stays as
a defence.

### Navigation details

- Landing header: Ziflo mark + wordmark on the left; on the right a quiet
  "Sign in" link (`/signin`) and the primary "Get started" button
  (`/signin?tab=register`). `?tab=register` is a display hint passed to
  `AuthView`'s `initialTab` prop and must not affect auth logic.
- Landing hero CTA: "Start speaking" → `/signin?tab=register`.
- The hero mockup is not clickable. The only actions are sign-in routes, because
  a signed-out visitor cannot start a call.
- A user who arrives at `/signin` from an expired session sees `auth.notice`
  exactly as today.

### Copy (English, via i18n)

Keys under `landing.*`: headline ("Speak English out loud, every single day."),
sub-line ("Kai is a voice tutor who listens to you, replies like a person, and
corrects your grammar inside the conversation — no text chat, no lessons."),
three value points (live voice conversation / corrections while you speak /
progress saved to your account), CTA labels, and one footer line. The mockup's
sample correction is illustrative copy and is labelled as an example in the
accessibility text.

### Backend

One-line change in `backend/internal/auth/oauth.go`: the post-callback redirect
target becomes `/app` instead of `/`, keeping the existing query hints appended.
The existing tests in `backend/internal/auth/oauth_test.go` assert only on query
hints via `strings.Contains`, never on the exact path, so they continue to pass
unchanged. Nothing else in the backend changes.

### Tests

- Rewrite `tests/auth-view.test.mjs`'s second test: assert the `/app` page
  renders `ChatPage`, that `ChatPage.vue` no longer renders `AuthView`, that
  `pages/signin.vue` renders the auth component, and that the app page's
  signed-out redirect targets `/signin`.
- Repoint the four suites that read `app/app.vue` (`live-session-reducer`,
  `settings-modal`, `tap-to-toggle`, `scroll-and-jump`) at `app/pages/app.vue`,
  which receives that content verbatim. `app/app.vue` keeps only the global
  style block and `<NuxtPage />`, so no shell assertion survives there.
- Keep the `AuthView` component test, updating its file path after the move, and
  extend it for the `initialTab` prop default.
- Add a landing test in the existing source-regex style: `pages/index.vue`
  renders `LandingView`; `LandingView.vue` has no `useLiveSession` import, uses
  only i18n for copy, links to `/signin`, references no external image URLs, and
  never links to `/auth`.
- Add an i18n completeness assertion for the `landing.*` keys through `t()`.

## Left to the builder

- Exact vertical rhythm and type scale of the hero; it should read as one screen
  at 1280×800 and at 390×844 without a scroll on desktop.
- Whether the mockup sits to the right of the copy on desktop (two-column) or
  below it (stacked). Recommendation: stacked on mobile, two-column from `md`
  up, copy left.
- The precise wording of the three value points, provided it stays within one
  short line each.
- The exact look of the `loading` placeholder shared by the three pages. It must
  be layout-stable (the hero or form must not jump when it resolves) and must
  reuse the existing spinner rather than introduce a new one.
- Delete-account stays where it is: the confirmation dialog and its trigger live
  in `app/components/chat/TopNav.vue` and open only for a signed-in user inside
  the `/app` shell. The OAuth `view=delete-account` hint therefore resumes on
  `/app`, and must not move to `/signin`.
