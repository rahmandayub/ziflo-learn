// Email verification, browser side: the flag that drives the banner, the
// resend action, and the copy the learner actually reads.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const okResponse = (payload, status = 200) => ({
  ok: status >= 200 && status < 300,
  status,
  json: async () => payload,
})

const mePayload = (emailVerified) => ({
  user: { email: 'learner@example.com', name: 'Learner', avatar_url: '' },
  preferences: { target_language: 'English' },
  hasGoogle: false,
  hasPassword: true,
  correctionsMigrated: true,
  has_api_key: true,
  email_verified: emailVerified,
})

const buildController = async (emailVerified) => {
  const { createAuthController } = await import('../app/composables/useAuth.ts')
  const auth = createAuthController({
    fetchFn: async () => okResponse(mePayload(emailVerified)),
    location: { search: '', assign() {} },
    history: { replaceState() {} },
  })
  await auth.booted
  return auth
}

test('an unverified account is exposed as emailVerified=false', async () => {
  const auth = await buildController(false)
  assert.equal(auth.emailVerified.value, false, 'the banner depends on this flag being false')
})

test('a verified account is exposed as emailVerified=true', async () => {
  const auth = await buildController(true)
  assert.equal(auth.emailVerified.value, true)
})

test('resendVerification reports sent, limited, unavailable and failed apart', async () => {
  const { createAuthController } = await import('../app/composables/useAuth.ts')
  const outcomes = [
    [204, 'sent'],
    [429, 'limited'],
    [503, 'unavailable'],
    [502, 'failed'],
  ]
  for (const [status, want] of outcomes) {
    const auth = createAuthController({
      fetchFn: async (url) =>
        url === '/auth/me' ? okResponse(mePayload(false)) : okResponse({}, status),
      location: { search: '', assign() {} },
      history: { replaceState() {} },
    })
    await auth.booted
    assert.equal(await auth.resendVerification(), want, `status ${status} must map to ${want}`)
  }
})

test('resendVerification posts to the resend endpoint with the CSRF header', async () => {
  const { createAuthController } = await import('../app/composables/useAuth.ts')
  const calls = []
  const auth = createAuthController({
    fetchFn: async (url, init) => {
      calls.push({ url, init })
      return url === '/auth/me' ? okResponse(mePayload(false)) : okResponse({}, 204)
    },
    location: { search: '', assign() {} },
    history: { replaceState() {} },
  })
  await auth.booted
  await auth.resendVerification()
  const call = calls.find((c) => c.url === '/auth/verify-email/resend')
  assert.ok(call, 'resend must call /auth/verify-email/resend')
  assert.equal(call.init.method, 'POST')
  assert.equal(call.init.headers['X-Requested-With'], 'Ziflo')
})

test('the verification copy exists and names no raw i18n key', async () => {
  const { t } = await import('../app/utils/i18n.ts')
  const keys = [
    'call.emailUnverified',
    'verify.banner.title',
    'verify.banner.body',
    'verify.banner.resend',
    'verify.banner.sending',
    'verify.banner.sent',
    'verify.banner.limited',
    'verify.banner.failed',
    'verify.verified',
    'verify.invalid',
  ]
  for (const key of keys) {
    const text = t(key, { email: 'learner@example.com' })
    assert.notEqual(text, key, `${key} is missing from the catalogue`)
    assert.ok(!text.includes('{email}') || key === 'verify.banner.body')
  }
})

// A refusal the server sends before any provider work must not look like a
// crash in the UI: it has its own branch, like key_required does.
test('email_unverified is handled as a refusal with its own message', () => {
  const source = readFileSync(new URL('../app/composables/useLiveSession.ts', import.meta.url), 'utf8')
  assert.ok(
    source.includes("msg.code === 'email_unverified'"),
    'useLiveSession must branch on the email_unverified refusal code'
  )
  assert.ok(
    source.includes("t('call.emailUnverified')"),
    'the refusal must use its own message, not the generic error card'
  )
})

// A dead verification link redirects a signed-in user to /app?verify=invalid.
// If the app does not explain it, the redirect is indistinguishable from a
// button that does nothing — the exact report that came from production.
test('the app explains a rejected verification link', () => {
  const source = readFileSync(new URL('../app/pages/app.vue', import.meta.url), 'utf8')
  assert.ok(
    source.includes("params.get('verify') === 'invalid'"),
    'app.vue must read verify=invalid from the query'
  )
  assert.ok(
    source.includes("t('verify.invalid')"),
    'the notice must reuse the existing copy instead of inventing a second message'
  )
  assert.ok(
    source.includes('verifyInvalid'),
    'the notice needs its own state so it can be shown once and then cleaned from the URL'
  )
})
