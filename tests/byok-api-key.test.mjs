// BYOK frontend contract: the key panel exists, the call is gated on a stored
// key, and the key never travels in the WS URL.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const session = () => readFileSync('app/composables/useLiveSession.ts', 'utf8')
const auth = () => readFileSync('app/composables/useAuth.ts', 'utf8')
const panel = () => readFileSync('app/components/settings/ApiKeyPanel.vue', 'utf8')
const popover = () => readFileSync('app/components/chat/SettingsPopover.vue', 'utf8')
const i18n = () => readFileSync('app/utils/i18n.ts', 'utf8')

test('the key panel is mounted in the live settings popover', () => {
  assert.match(popover(), /ApiKeyPanel/, 'settings must render the key panel')
  assert.match(popover(), /<ApiKeyPanel/, 'the panel must be in the template')
})

test('the key panel lives in full settings mode, minimal links to /settings', () => {
  // API key config has a single home (/settings). The welcome "Practice setup"
  // (minimal) modal must not duplicate the panel — instead it links there, so
  // the keyless tap still has a one-tap fix without a dead end.
  assert.match(
    popover(),
    /<ApiKeyPanel[^>]*v-if="!props\.minimal"/,
    'the key panel must be gated to full (in-call) mode'
  )
  assert.match(popover(), /<ApiKeyPanel/, 'the panel must stay in the template')
  assert.match(
    popover(),
    /id="practiceSetupSettingsLink"[^>]*to="\/settings"|to="\/settings"[^>]*id="practiceSetupSettingsLink"/,
    'minimal mode must link to /settings'
  )
})

test('the panel posts to /me/api-key and clears the plaintext after save', () => {
  const vue = panel()
  assert.match(vue, /auth\.saveApiKey\(/, 'panel saves through the auth composable')
  assert.match(vue, /draft\.value = ''/, 'draft plaintext is cleared after save')
  assert.match(vue, /type="password"/, 'the input is masked')
  assert.match(vue, /autocomplete="off"/, 'browser autofill cannot retain the key')
})

test('auth composable owns the key endpoints and exposes presence only', () => {
  const ts = auth()
  assert.match(ts, /'\/me\/api-key'/, 'composable calls the key route')
  assert.match(ts, /saveApiKey/, 'saveApiKey is exported')
  assert.match(ts, /deleteApiKey/, 'deleteApiKey is exported')
  assert.match(ts, /has_api_key/, 'presence comes from /auth/me')
  assert.ok(!/localStorage[\s\S]{0,200}apiKey/i.test(ts), 'the key is never persisted client-side')
})

test('a call is blocked before the socket when no key is stored', () => {
  const ts = session()
  assert.match(ts, /auth\.apiKeyMissing/, 'missing-key copy is shown')
  const block = ts.indexOf('auth.apiKeyMissing')
  const pre = ts.lastIndexOf('const usage = await fetchUsage()', block)
  assert.ok(pre > 0, 'the key check runs alongside the usage pre-flight')
})

test('key_required refusal opens settings instead of a dead-end error', () => {
  const ts = session()
  assert.match(ts, /key_required/, 'server refusal code is handled')
  assert.match(ts, /key_unreadable/, 'undecryptable key is handled')
  const idx = ts.indexOf("msg.code === 'key_required'")
  const slice = ts.slice(idx, idx + 600)
  assert.match(slice, /showSettings\.value = true/, 'settings opens so the user can fix the key')
  assert.ok(!slice.includes('handleFatalError'), 'a keyless call is not a fatal error card')
})

test('no API key is ever appended to the WS query string', () => {
  const ts = session()
  const params = ts.slice(ts.indexOf('params.set('), ts.indexOf("params.set('style'"))
  assert.ok(!/api_key|apiKey|token/i.test(params), 'WS query carries no credential')
})

test('BYOK copy is centralised in the i18n catalogue', () => {
  const cat = i18n()
  for (const key of [
    'auth.apiKeyTitle',
    'auth.apiKeyHint',
    'auth.apiKeyMissing',
    'auth.apiKeyConnected',
    'auth.apiKeyInvalidFormat',
  ]) {
    assert.ok(cat.includes(key), `${key} must exist in the catalogue`)
  }
})
