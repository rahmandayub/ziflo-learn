# Error States UX Plan — Offline / Server Error / Not Found (Ziflo)

## Goal
Enhance Ziflo's error UX from the current single rose box + `Try Again` (`app/components/chat/ChatPage.vue:270-296`) to empathetic, recoverable states for:
1. No Internet Connection (browser offline + WS drop mid-call)
2. Server Error (WS/backend failure via `useLiveSession` `status='error'`)
3. Page Not Found (unknown route / bad deep-link; currently no `pages/` and no `error.vue`)

Preserve chat history and drafts across all recoveries. Zero new runtime deps.

## Decisions (confirmed)
- Scope is Ziflo-mapped, not generic demo pages.
- Single reusable `ErrorState.vue` with `offline | server | not-found` variants, reused by call error card, offline UI, and Nuxt `error.vue`.
- Offline = non-blocking sticky banner mid-call (history kept, auto-retry on `online`), full `ErrorState` only if offline before session starts.
- Illustrations = inline SVG duotone (<5KB, `aria-hidden`), matching `canvas #FAF7F2 / ink #14213D / coral #FF654A` tokens. No Lucide install.
- Server retry = safe retry: preserve `messages[]` + input draft, disable while `connecting/reconnecting`, surface error ID in collapsible `<details>`.
- Copy lives in `app/utils/i18n.ts` (EN only), a11y required (`role="alert"`, focus to `h1`, 4.5:1, 48px targets).

## Current state (verified)
- `app/app.vue`: shell with `TopNav` + `ChatPage`, no routing, no `error.vue`.
- `app/composables/useLiveSession.ts:182-201`: `ERROR_MESSAGES` map + `errorMessageFor()`; `status`, `errorMessage`, `startCall()` own retry. `statusMessage/errorMessage` set at lines 1696-1702, 1895-1902, 1929-1939.
- `app/components/chat/ChatPage.vue:161-164,270-296`: mic-denied hint + rose `role="alert"` card + `#retryCallBtn` calling `startCall()` unguarded.
- `app/composables/useScreenState.ts`: `error` maps to `Ready/Error` label — will need `Connection problem` caption reuse.
- `tailwind.config.ts`: custom `canvas/surface/ink/coral/yellow` tokens to reuse; no icon lib in `package.json`.

## Plan — ordered tasks

### 1. Copy + tokens in `app/utils/i18n.ts`
Add `error.*` keys (EN):
- `error.offline.title`: "You're offline"
- `error.offline.body`: "Check your connection. Your conversation is saved and will reconnect automatically."
- `error.server.title`: "Something went wrong on our end"
- `error.server.body`: reuse `errorMessageFor()` result as detail line; generic fallback "We're working on it. Your chat is safe."
- `error.notfound.title`: "This page doesn't exist"
- `error.notfound.body`: "It may have moved, or the link is broken. Let's get you back to Kai."
- Actions: `error.retry`: "Try Again", `error.goHome`: "Go to Homepage", `error.continueOffline`: "View Saved Items" (optional if saved-cache exists, else omit), `error.details`: "Details".
- Keep `ERROR_MESSAGES` in `useLiveSession.ts` as source for server detail; `ErrorState` displays `t()` headline + server message as secondary line, never raw payload alone.

### 2. New `app/components/chat/ErrorState.vue` (reusable)
Props: `variant: 'offline'|'server'|'not-found'`, `title`, `description`, `errorId?`, `primaryAction {label, onClick, loading?}`, `secondaryAction {label, href|onClick}?`, `compact?: boolean`.
Structure (visual hierarchy):
1. Inline SVG illustration 120–200px (full) / 32px icon (compact card). Variants: unplugged cable/cloud-off (amber/gray) for offline; server/gear with bandage (neutral + coral accent) for server; empty map/compass (playful, only place humor allowed) for 404.
2. `h1` 24–32px (`tabindex=-1`, autofocus on full-page), `p` 14–16px `text-ink-muted` max 38ch.
3. Actions row: primary solid (`bg-emerald-600` to match existing retry, or `bg-ink`; decide in impl — recommend keep emerald for consistency), secondary ghost link. Min 48px targets.
4. `<details>` with `Error ID: {code}` for server variant only.
A11y: root `role="alert" aria-live="polite"`, `aria-hidden` on SVG, `prefers-reduced-motion: reduce` disables pulse, colors never red-only (icon + text).
Styling: `display:grid; place-items:center; max-width:560px; padding:clamp(2rem,5vw,4rem)`, Tailwind tokens only.

### 3. New `app/composables/useOnlineStatus.ts`
- `isOnline = ref(navigator.onLine)` + `window online/offline` listeners, SSR-guarded (`typeof window`).
- Exposes `wasOfflineAtStart` if needed by caller.
- No auto `startCall` inside composable; caller decides (ChatPage auto-retries once on `online` if `status==='error'` and error was connectivity-related).

### 4. Wire offline into `ChatPage.vue` + `app.vue`
- Sticky banner (new small block, reuses `ErrorState` compact or plain div): `v-if="!isOnline && !isInitialWelcome"` → amber banner `You're offline — editing is paused` with pulsing dot + `Retry` button. `InputBar` already disabled via `:disabled` — extend condition to `|| !isOnline`. Do NOT clear `messages[]`.
- Full offline `ErrorState variant="offline"` only when `isInitialWelcome && !isOnline` (replaces `WelcomeView` content area, keeps header brand).
- Auto-retry: `watch(isOnline, on => on && status==='error' && startCall())` — single attempt, guarded by `status!=='connecting'|'reconnecting'`.
- Out of scope: queuing typed drafts while offline beyond preserving current `InputBar` value; no service worker.

### 5. Upgrade server-error card in `ChatPage.vue:269-296`
- Replace rose div with `<ErrorState variant="server" compact>` passing `errorMessageFor` output as description + mic-denied extra line (`isMicDenied` logic stays).
- Primary `Try Again` → calls `startCall()` but `:disabled="status==='connecting'||status==='reconnecting'"` with spinner label `Retrying…`. No history clear.
- Secondary: `Back to Start` (calls `endCall()` + stays on welcome) or `Contact Support` link with prefilled `errorId` (use `sessionId`/turn counter if available, else timestamp). Keep minimal: secondary = text link only.
- Preserve focus: after error appears, focus `Try Again` (`autofocus`).

### 6. New `app/error.vue` (Nuxt global error page for 404/500)
- Nuxt 4 convention: `app/error.vue` receives `error` prop (`statusCode`, `message`). Render `<ErrorState variant="not-found" v-if="statusCode===404">` else `variant="server"`.
- 404: primary `Go to Homepage` → `clearError({redirect:'/'})`, secondary search/suggestion line + `Back` button if history exists. Log `error.url` via existing `logger.warn` for broken-link triage.
- 500: primary `Try Again` → `clearError()` / reload, secondary `Go to Homepage`, collapsible details with `errorId`.
- Keep `TopNav` off this page; center layout with brand mark (`/ziflo-mark.svg`) to preserve context.

### 7. Validation
- `cd backend && go test ./...` (untouched, sanity) + `node --test tests/` + `npm run build` (Nuxt production build must pass with new `error.vue`).
- Manual checklist: (a) DevTools offline mid-call → banner shows, history intact, online → auto-retry; (b) offline on load → full offline state; (c) kill backend WS → server card with disabled-while-retrying + details; (d) visit `/#/bad-route` and direct bad URL → 404 `error.vue`; (e) keyboard-only + screen reader pass (`role=alert`, focus, contrast); (f) `prefers-reduced-motion` no animation; (g) mobile 360px no scroll trap, actions above fold.
- Metrics hook (optional, no backend change): log `error_shown / retry_clicked / retry_success` via existing `utils/logger.ts`.

## Risks / edge cases
- No `pages/` router today: `error.vue` only triggers for Nuxt-level errors (bad route, SSR 500). In-call WS errors stay in `ChatPage` — do not conflate.
- `navigator.onLine` false positives (captive portal): WS `onclose` path still drives server card; offline banner is hint, not sole signal.
- Double `startCall` on flaky online/offline bounce: guard with status check + 250ms debounce (reuse `TAP_TOGGLE_DEBOUNCE_MS` pattern).
- Inline SVG bloat: cap at ~5KB, no Lottie, no external fetch (offline-safe).

## Out of scope
- Service worker / offline message queue / cached transcripts.
- Backend error-code changes or new analytics pipeline.
- Dark-mode variant beyond ensuring tokens don't break (follow-up).
- Changing `ERROR_MESSAGES` copy beyond mapping to new display (keep server mapping stable).

## Open questions: none — all material decisions confirmed. Ready for implementation.
