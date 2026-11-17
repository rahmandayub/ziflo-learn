// Follow-up to Task 15: the account-delete composable must be reachable from
// the UI, and the post-Google-callback `view=delete-account` hint must open that
// same view and be stripped from the URL.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { registerNuxtResolver } from './helpers/nuxt-resolver.mjs'

registerNuxtResolver()

test('TopNav has a Delete account control that calls deleteAccount behind a confirmation', () => {
  const code = readFileSync('app/components/chat/TopNav.vue', 'utf8')
  assert.match(code, /id="deleteAccountBtn"/, 'TopNav must expose a Delete account control')
  assert.match(code, /Delete account/i, 'the control must be labelled for the destructive action')
  assert.match(code, /openDeleteAccount/, 'the control must open the confirmation, not delete directly')
  assert.match(code, /role="alertdialog"/, 'the confirmation must be an accessible dialog')
  assert.match(code, /auth\.deleteAccount\(\)/, 'the confirmed action must call deleteAccount')
  assert.match(code, /showDeleteAccount/, 'the dialog must be driven by the auth view state')
  assert.match(code, /from '~\/utils\/i18n'/, 'delete copy must come from the i18n catalogue')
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
