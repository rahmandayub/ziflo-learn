import test from 'node:test'
import assert from 'node:assert/strict'

const okResponse = (payload) => ({
  ok: true,
  status: 200,
  json: async () => payload,
})

const errorResponse = (status, payload) => ({
  ok: false,
  status,
  json: async () => payload,
})

test('auth state starts loading and resolves to loggedOut on 401', async () => {
  const { createAuthController } = await import('../app/composables/useAuth.ts')
  const calls = []
  const fetchFn = async (url, init) => {
    calls.push({ url, init })
    if (url === '/auth/me') return errorResponse(401, { code: 'auth_required', message: 'Sign in' })
    return okResponse({})
  }

  const auth = createAuthController({
    fetchFn,
    location: { search: '', assign() {} },
    history: { replaceState() {} },
  })

  assert.equal(auth.state.value, 'loading', 'state must start loading before boot resolves')
  await auth.booted
  assert.equal(auth.state.value, 'loggedOut', 'a 401 on /auth/me must resolve to loggedOut')
  assert.equal(auth.user.value, null, 'no identity may be exposed when logged out')
  assert.ok(
    calls.some((c) => c.url === '/auth/me' && c.init.method === 'GET'),
    'boot must call GET /auth/me'
  )
})

test('login success reaches ready and exposes user email', async () => {
  const { createAuthController } = await import('../app/composables/useAuth.ts')
  const calls = []
  let loggedIn = false
  const mePayload = {
    user: { email: 'learner@example.com', name: 'Learner', avatar_url: '' },
    preferences: { target_language: 'English', level: 'Intermediate' },
    // hasGoogle and hasPassword are independent: a Google-only account.
    hasGoogle: true,
    hasPassword: false,
    correctionsMigrated: true,
  }
  const fetchFn = async (url, init) => {
    calls.push({ url, init })
    if (url === '/auth/login') {
      loggedIn = true
      return okResponse({})
    }
    if (url === '/auth/me') return loggedIn ? okResponse(mePayload) : errorResponse(401, {})
    return okResponse({})
  }

  const auth = createAuthController({
    fetchFn,
    location: { search: '', assign() {} },
    history: { replaceState() {} },
    autoBoot: false,
  })

  assert.equal(auth.state.value, 'loading')
  const result = await auth.login('learner@example.com', 'correct horse battery')
  assert.equal(result, true)
  assert.equal(auth.state.value, 'ready')
  assert.equal(auth.user.value.email, 'learner@example.com', 'ready state must expose the user email')
  assert.equal(auth.preferences.value.target_language, 'English')

  const loginCall = calls.find((c) => c.url === '/auth/login')
  assert.equal(loginCall.init.method, 'POST')
  assert.equal(loginCall.init.headers['X-Requested-With'], 'Ziflo', 'login must send the CSRF header')
  assert.ok(
    calls.some((c) => c.url === '/auth/me'),
    'login must re-check /auth/me after the session cookie is set'
  )
  assert.equal(auth.hasGoogle.value, true)
  assert.equal(auth.hasPassword.value, false, 'hasPassword must not be derived from hasGoogle')
})

test('logout clears state and calls POST /auth/logout', async () => {
  const { createAuthController } = await import('../app/composables/useAuth.ts')
  const calls = []
  let loggedIn = true
  const fetchFn = async (url, init) => {
    calls.push({ url, init })
    if (url === '/auth/me') return loggedIn ? okResponse({ user: { email: 'a@b.com' }, preferences: {} }) : errorResponse(401, {})
    if (url === '/auth/logout') {
      loggedIn = false
      return okResponse({})
    }
    return okResponse({})
  }

  const auth = createAuthController({
    fetchFn,
    location: { search: '', assign() {} },
    history: { replaceState() {} },
    autoBoot: false,
  })

  await auth.refresh()
  assert.equal(auth.state.value, 'ready')
  assert.equal(auth.user.value.email, 'a@b.com')

  await auth.logout()

  assert.equal(auth.state.value, 'loggedOut', 'logout must clear in-memory auth state')
  assert.equal(auth.user.value, null)
  assert.equal(auth.preferences.value.target_language, undefined)
  const logoutCall = calls.find((c) => c.url === '/auth/logout')
  assert.equal(logoutCall.init.method, 'POST')
  assert.equal(logoutCall.init.headers['X-Requested-With'], 'Ziflo', 'logout must send the CSRF header')
})
