import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { isHolding, redirectTargetFor } from '../app/composables/useAuthRouteGuard.ts'

test('redirectTargetFor maps auth state to the right destination', () => {
  assert.equal(redirectTargetFor('loggedOut', 'loading'), null, 'never redirect before boot')
  assert.equal(redirectTargetFor('loggedOut', 'loggedOut'), null, 'signed-out visitors stay put')
  assert.equal(redirectTargetFor('loggedOut', 'ready'), '/app', 'signed-in visitors skip landing/signin')
  assert.equal(redirectTargetFor('ready', 'loading'), null)
  assert.equal(redirectTargetFor('ready', 'ready'), null)
  assert.equal(redirectTargetFor('ready', 'loggedOut'), '/signin', 'signed-out visitors go to signin, never /auth')
})

test('isHolding keeps the placeholder up until the redirect actually happens', () => {
  // Loading always holds: the page must not paint before /auth/me resolves.
  assert.equal(isHolding('loggedOut', 'loading'), true, 'nothing may paint during boot')
  assert.equal(isHolding('ready', 'loading'), true, 'nothing may paint during boot')
  // The page the visitor may look at still holds nothing.
  assert.equal(isHolding('loggedOut', 'loggedOut'), false, 'signed-out visitors see the landing')
  assert.equal(isHolding('ready', 'ready'), false, 'signed-in users see the shell')
  // A state that is about to redirect must keep holding, or the target page
  // paints for one frame before navigateTo lands (the landing flash).
  assert.equal(isHolding('loggedOut', 'ready'), true, 'signed-in visitors must not flash the landing')
  assert.equal(isHolding('ready', 'loggedOut'), true, 'signed-out visitors must not flash the chat shell')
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

test('leaving the app page preserves the call, auth loss still hangs up', () => {
  const shell = readFileSync('app/pages/app.vue', 'utf8')
  // A detour to /settings must not kill the live call or wipe history —
  // otherwise "back" lands on greetings instead of the ongoing chat.
  assert.doesNotMatch(shell, /onBeforeUnmount/, 'unmount must not hang up the live call')
  assert.match(shell, /prev === 'ready'[\s\S]{0,80}endCall\(\)/, 'auth leaving ready must hang up')
  // The singleton is the backstop: sign-out from /settings (shell unmounted)
  // must still close the socket/mic and clear history.
  const session = readFileSync('app/composables/useLiveSession.ts', 'utf8')
  assert.match(session, /useAuth\(\)\.state\.value[\s\S]{0,120}endCall\(\)/, 'the live session must hang up when auth leaves ready')
})

test('a pending delete view hands over to settings', () => {
  // The delete dialog lives in /settings now, so a re-auth resume that lands
  // on /app must forward instead of stranding a silent flag on the chat.
  const code = readFileSync('app/pages/app.vue', 'utf8')
  assert.match(code, /showDeleteAccount[\s\S]{0,160}navigateTo\(['"]\/settings['"]\)/, 'a reopened delete view must land on the settings page')
})
