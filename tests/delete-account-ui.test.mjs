// Follow-up to Task 15: the account-delete composable must be reachable from
// the UI, and the post-Google-callback `view=delete-account` hint must open that
// same view and be stripped from the URL.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { registerNuxtResolver } from './helpers/nuxt-resolver.mjs'

registerNuxtResolver()

test('Settings header uses a back button and sign-out is a real button', () => {
  const page = readFileSync('app/pages/settings.vue', 'utf8')

  // Back navigates with a 44px circular button, not an underline link.
  assert.match(page, /id="settingsBackBtn"/, 'settings must expose a back button')
  assert.match(page, /id="settingsBackBtn"[\s\S]{0,400}to="\/app"/, 'back button must return to the app')
  assert.doesNotMatch(page, /<NuxtLink[^>]*class="[^"]*underline/, 'settings must not use underline text links for navigation')

  // Sign out is a full-width button with a stable hook, not an inline link.
  assert.match(page, /id="signOutBtn"/, 'sign out must expose a stable hook')
  assert.doesNotMatch(page, /<button[^>]*class="text-sm text-ink-muted underline"/, 'sign out must not be an underline link')
})

test('Settings page owns the Delete account control behind a confirmation', () => {
  const page = readFileSync('app/pages/settings.vue', 'utf8')
  assert.match(page, /id="deleteAccountBtn"/, 'Settings must expose a Delete account control')
  assert.match(page, /Delete account/i, 'the control must be labelled for the destructive action')
  assert.match(page, /openDeleteAccount/, 'the control must open the confirmation, not delete directly')
  assert.match(page, /role="alertdialog"/, 'the confirmation must be an accessible dialog')
  assert.match(page, /auth\.deleteAccount\(/, 'the confirmed action must call deleteAccount')
  assert.match(page, /hasPassword/, 'the password field must be gated on the account type')
  assert.match(page, /type="password"/, 'a password account must be asked for its password')
  assert.match(page, /showDeleteAccount/, 'the dialog must be driven by the auth view state')
  assert.match(page, /from '~\/utils\/i18n'/, 'delete copy must come from the i18n catalogue')
})

test('the chat header never exposes account deletion', () => {
  const nav = readFileSync('app/components/chat/TopNav.vue', 'utf8')
  assert.doesNotMatch(nav, /deleteAccount/i, 'TopNav must not reference account deletion at all')
  assert.doesNotMatch(nav, /showDeleteAccount/, 'the delete dialog must not live in the chat header')
})

test('view=delete-account hint opens the delete view and is stripped from the URL', async () => {
  const { consumeAuthHints, createAuthController } = await import('../app/composables/useAuth.ts')

  const cleaned = []
  const hints = consumeAuthHints('?view=delete-account&foo=bar', (url) => cleaned.push(url))
  assert.equal(hints.viewDeleteAccount, true, 'the hint must be recognised')
  assert.equal(hints.cleanedSearch.includes('view=delete-account'), false, 'the hint must be stripped')
  assert.ok(hints.cleanedSearch.includes('foo=bar'), 'unrelated query params must survive')
  assert.equal(cleaned.length, 1, 'onClean must run exactly once')

  const replay = consumeAuthHints(hints.cleanedSearch, (url) => cleaned.push(url))
  assert.equal(replay.viewDeleteAccount, false, 'a refresh must not replay the hint')

  const replaced = []
  const auth = createAuthController({
    autoBoot: false,
    fetchFn: async () => ({
      ok: true,
      status: 200,
      json: async () => ({ user: { email: 'a@b.com' }, preferences: {} }),
    }),
    location: { search: '?view=delete-account&foo=bar', pathname: '/', assign() {} },
    history: { replaceState: (...args) => replaced.push(args) },
  })

  assert.equal(auth.showDeleteAccount.value, true, 'the callback hint must open the delete view')
  assert.ok(
    replaced.some((args) => {
      const url = String(args[2])
      return url.includes('foo=bar') && !url.includes('view=delete-account')
    }),
    'history.replaceState must strip the hint and keep other params'
  )

  auth.closeDeleteAccount()
  assert.equal(auth.showDeleteAccount.value, false, 'the view must be closable')
  auth.openDeleteAccount()
  assert.equal(auth.showDeleteAccount.value, true, 'the control must be able to re-open the view')
})

const okResponse = (payload) => ({ ok: true, status: 200, json: async () => payload })
const noContent = () => ({ ok: true, status: 204, json: async () => null })
const errorResponse = (status, payload) => ({ ok: false, status, json: async () => payload })
const meResponse = (overrides = {}) =>
  okResponse({
    user: { email: 'a@b.com' },
    preferences: {},
    hasPassword: true,
    hasGoogle: false,
    ...overrides,
  })

test('password account delete sends the password in the request body', async () => {
  const { createAuthController } = await import('../app/composables/useAuth.ts')
  const calls = []
  const auth = createAuthController({
    autoBoot: false,
    fetchFn: async (url, init) => {
      calls.push({ url, init })
      if (url === '/auth/me') return meResponse()
      if (url === '/me/account') return noContent()
      return okResponse({})
    },
  })

  await auth.refresh()
  assert.equal(auth.hasPassword.value, true, 'the account is password-bearing')
  const deleted = await auth.deleteAccount('correct horse battery staple')

  assert.equal(deleted, true)
  const del = calls.find((c) => c.url === '/me/account')
  assert.ok(del, 'DELETE /me/account must be called')
  assert.equal(del.init.method, 'DELETE')
  assert.equal(del.init.headers['X-Requested-With'], 'Ziflo', 'the CSRF header must survive')
  assert.deepEqual(
    JSON.parse(del.init.body),
    { password: 'correct horse battery staple' },
    'the backend contract requires {password} for password accounts'
  )
})

test('Google-only account delete sends no password body', async () => {
  const { createAuthController } = await import('../app/composables/useAuth.ts')
  const calls = []
  const auth = createAuthController({
    autoBoot: false,
    fetchFn: async (url, init) => {
      calls.push({ url, init })
      if (url === '/auth/me') return meResponse({ hasPassword: false, hasGoogle: true })
      if (url === '/me/account') return noContent()
      return okResponse({})
    },
  })

  await auth.refresh()
  assert.equal(auth.hasPassword.value, false, 'the account is Google-only')
  const deleted = await auth.deleteAccount()

  assert.equal(deleted, true)
  const del = calls.find((c) => c.url === '/me/account')
  assert.equal(del.init.body, undefined, 'a Google-only account has no password to confirm')
})

test('password re-login reopens the pending delete view', async () => {
  const { createAuthController } = await import('../app/composables/useAuth.ts')
  const calls = []
  let loggedIn = true
  const auth = createAuthController({
    autoBoot: false,
    fetchFn: async (url, init) => {
      calls.push({ url, init })
      if (url === '/auth/me') {
        return loggedIn ? meResponse() : errorResponse(401, { code: 'auth_required' })
      }
      if (url === '/auth/login') {
        loggedIn = true
        return okResponse({})
      }
      if (url === '/me/account') {
        loggedIn = false
        return errorResponse(403, { code: 'reauth_required' })
      }
      return okResponse({})
    },
  })

  await auth.refresh()
  assert.equal(auth.state.value, 'ready')
  await auth.deleteAccount('old password')

  assert.equal(auth.state.value, 'loggedOut', 'reauth_required sends the user to sign in')
  assert.equal(auth.returnView.value, 'delete-account', 'the return view is remembered')
  assert.equal(auth.showDeleteAccount.value, false, 'the dialog closes while logged out')

  const ok = await auth.login('a@b.com', 'new password')
  assert.equal(ok, true)
  assert.equal(auth.state.value, 'ready')
  assert.equal(auth.showDeleteAccount.value, true, 'a password re-login must reopen the delete view')
})
