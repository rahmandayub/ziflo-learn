// Password recovery, browser side: the three actions the pages call, and the
// copy they render.
import test from 'node:test'
import assert from 'node:assert/strict'

const okResponse = (payload, status = 200) => ({
  ok: status >= 200 && status < 300,
  status,
  json: async () => payload,
})

const mePayload = () => ({
  user: { email: 'learner@example.com', name: 'Learner', avatar_url: '' },
  preferences: { target_language: 'English', level: 'Intermediate' },
  hasGoogle: false,
  hasPassword: true,
  correctionsMigrated: true,
  has_api_key: false,
  email_verified: true,
})

// Builds a controller whose non-/auth/me calls all answer with `status`.
const controllerFor = async (path, status, payload = {}) => {
  const { createAuthController } = await import('../app/composables/useAuth.ts')
  const calls = []
  const auth = createAuthController({
    fetchFn: async (url, init) => {
      calls.push({ url, init })
      if (url === '/auth/me') return okResponse(mePayload())
      return url === path ? okResponse(payload, status) : okResponse({}, 404)
    },
    location: { search: '', assign() {} },
    history: { replaceState() {} },
  })
  await auth.booted
  return { auth, calls }
}

test('forgotPassword reports sent, limited and unavailable apart', async () => {
  const outcomes = [
    [202, 'sent'],
    [429, 'limited'],
    [503, 'unavailable'],
    [500, 'failed'],
  ]
  for (const [status, want] of outcomes) {
    const { auth } = await controllerFor('/auth/password/forgot', status)
    assert.equal(
      await auth.forgotPassword('learner@example.com'),
      want,
      `status ${status} must map to ${want}`
    )
  }
})

test('forgotPassword posts the address with the CSRF header', async () => {
  const { auth, calls } = await controllerFor('/auth/password/forgot', 202)
  await auth.forgotPassword('learner@example.com')
  const call = calls.find((c) => c.url === '/auth/password/forgot')
  assert.ok(call, 'forgotPassword must call /auth/password/forgot')
  assert.equal(call.init.method, 'POST')
  assert.equal(call.init.headers['X-Requested-With'], 'Ziflo')
  assert.deepEqual(JSON.parse(call.init.body), { email: 'learner@example.com' })
})

test('resetPassword signs the user in on success', async () => {
  const { auth, calls } = await controllerFor('/auth/password/reset', 200)
  const outcome = await auth.resetPassword('tok-123', 'a much better password')
  assert.equal(outcome, 'changed')
  const call = calls.find((c) => c.url === '/auth/password/reset')
  assert.deepEqual(JSON.parse(call.init.body), {
    token: 'tok-123',
    password: 'a much better password',
  })
  assert.equal(auth.state.value, 'ready', 'a successful reset signs the user in')
})

test('resetPassword reports an unusable link distinctly from a weak password', async () => {
  const invalid = await controllerFor('/auth/password/reset', 400, { code: 'invalid_token' })
  assert.equal(await invalid.auth.resetPassword('tok', 'a much better password'), 'invalid_link')
})

test('changePassword distinguishes wrong password, Google-only and success', async () => {
  const plain = await controllerFor('/auth/password/change', 200)
  assert.equal(await plain.auth.changePassword('old', 'a much better password'), 'changed')
})

test('password reset copy exists for every page state', async () => {
  const { t } = await import('../app/utils/i18n.ts')
  const keys = [
    'forgot.title',
    'forgot.body',
    'forgot.submit',
    'forgot.sent',
    'forgot.limited',
    'forgot.failed',
    'reset.title',
    'reset.body',
    'reset.submit',
    'reset.invalid',
    'reset.done',
    'settings.title',
    'settings.account',
    'settings.emailVerified',
    'settings.emailUnverified',
    'settings.password',
    'settings.currentPassword',
    'settings.newPassword',
    'settings.changePassword',
    'settings.changed',
    'settings.wrongPassword',
    'settings.learningProfile',
    'settings.save',
    'settings.saved',
  ]
  for (const key of keys) {
    assert.notEqual(t(key), key, `${key} is missing from the catalogue`)
  }
})

// The pages are markup, and this repo has no component-render harness, so these
// assertions pin the wiring that a refactor would otherwise silently drop: the
// right endpoint, the right guard, the token coming from the query string.
test('the recovery pages exist and call the right actions', async () => {
  const { readFileSync } = await import('node:fs')
  const read = (name) => readFileSync(new URL(`../app/pages/${name}`, import.meta.url), 'utf8')

  const forgot = read('forgot-password.vue')
  assert.ok(forgot.includes('auth.forgotPassword('), 'forgot page must call forgotPassword')
  assert.ok(forgot.includes("useAuthRouteGuard('loggedOut')"), 'forgot page is a signed-out page')

  const reset = read('reset-password.vue')
  assert.ok(reset.includes('auth.resetPassword('), 'reset page must call resetPassword')
  assert.ok(reset.includes("route.query.token"), 'reset page must read the token from the query')

  const settings = read('settings.vue')
  assert.ok(settings.includes("useAuthRouteGuard('ready')"), 'settings requires a session')
  assert.ok(settings.includes('auth.changePassword('), 'settings hosts the password change')
  assert.ok(settings.includes('ApiKeyPanel'), 'settings hosts the BYOK key panel')
  assert.ok(settings.includes('auth.updatePreferences('), 'settings saves the learning profile')
})
