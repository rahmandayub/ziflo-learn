import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('AuthView renders login/register tabs and the Google button', () => {
  const code = readFileSync('app/components/auth/AuthView.vue', 'utf8')
  assert.match(code, /useAuth/, 'AuthView must drive the auth composable')
  assert.match(code, /tab/i, 'AuthView must offer login/register tabs')
  assert.match(code, /login|sign in/i, 'AuthView must render a login form')
  assert.match(code, /register|sign up/i, 'AuthView must render a register form')
  assert.match(code, /Continue with Google/, 'AuthView must render the Google button')
  assert.match(code, /loginWithGoogle/, 'the Google button must call loginWithGoogle')
  assert.match(code, /from '~\/utils\/i18n'/, 'auth copy must come from the i18n catalogue')
  assert.match(code, /@submit|@click/, 'AuthView must wire its submit handlers')
  assert.doesNotMatch(code, /defineEmits/, 'AuthView emits nothing')
  assert.match(code, /initialTab/, 'AuthView must accept a display-only initial tab')
  assert.match(code, /initialTab:\s*'login'/, 'the default tab must be login')
  assert.match(code, /ref<[^>]*>\(props\.initialTab\)/, 'the prop may only seed the active tab')
})

test('the signin page renders AuthView and honours ?tab=register', () => {
  const code = readFileSync('app/pages/signin.vue', 'utf8')
  assert.match(code, /AuthView/, 'the signin page must render the auth component')
  assert.match(code, /tab/, 'the signin page must read the tab display hint')
  assert.match(code, /'register'/, 'the register hint must map to the register tab')
  assert.match(code, /from '~\/utils\/i18n'|useAuthRouteGuard/, 'the signin page must stay inside the app conventions')
})

test('the signin page strips the spent ?tab hint so Back cannot reseed it', () => {
  const code = readFileSync('app/pages/signin.vue', 'utf8')
  assert.match(code, /router\.replace\(/, 'the signin page must rewrite the URL in place')
  assert.match(
    code,
    /query:\s*\{[^}]*\.\.\.route\.query[^}]*tab:\s*undefined/,
    'only tab is stripped; the other query params must survive'
  )
  assert.match(
    code,
    /import\.meta\.client/,
    'the rewrite is client-only and must not run during SSR'
  )
  assert.doesNotMatch(
    code,
    /watch\(/,
    'no watcher may reseed AuthView\'s tab from the prop'
  )
})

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

test('linked_password_cleared=1 shows the notice once and strips the query', async () => {
  const { consumeAuthHints, createAuthController } = await import('../app/composables/useAuth.ts')
  const replaced = []
  const hints = consumeAuthHints(
    '?linked_password_cleared=1&reauth_mismatch=1&foo=bar',
    (url) => replaced.push(url)
  )
  assert.equal(hints.linkedPasswordCleared, true)
  assert.equal(hints.reauthMismatch, true)
  assert.equal(hints.cleanedSearch.includes('linked_password_cleared'), false, 'the hint must be stripped')
  assert.equal(hints.cleanedSearch.includes('reauth_mismatch'), false, 'the hint must be stripped')
  assert.ok(hints.cleanedSearch.includes('foo=bar'), 'unrelated query params must survive')
  assert.equal(replaced.length, 1, 'history.replaceState must run exactly once')

  const replay = consumeAuthHints(hints.cleanedSearch, (url) => replaced.push(url))
  assert.equal(replay.linkedPasswordCleared, false, 'a refresh must not replay the notice')
  assert.equal(replay.reauthMismatch, false)

  const { t } = await import('../app/utils/i18n.ts')
  assert.match(t('auth.linkedPasswordCleared'), /Google/, 'the notice copy must mention Google')

  const auth = createAuthController({
    fetchFn: async () => ({ ok: false, status: 401, json: async () => ({}) }),
    location: { search: '?linked_password_cleared=1', assign() {} },
    history: { replaceState: (...args) => replaced.push(args) },
    autoBoot: false,
  })
  assert.match(auth.notice.value, /Google/, 'boot must surface the one-time notice')
})
