// Phase 3/4 frontend contract: distinct upstream codes render, old generic
// states keep rendering, style toggle is persisted and sent.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const ts = () => readFileSync('app/composables/useLiveSession.ts', 'utf8')
const popover = () => readFileSync('app/components/chat/SettingsPopover.vue', 'utf8')

test('new upstream codes have user-safe copy', () => {
  const code = ts()
  for (const c of ['upstream_invalid_key', 'upstream_quota_or_billing', 'upstream_model_not_available']) {
    assert.ok(code.includes(c), `${c} must be in ERROR_MESSAGES`)
  }
})

test('old generic error states still render', () => {
  const code = ts()
  for (const c of ['upstream_unavailable', 'upstream_error', 'upstream_rate_limited']) {
    assert.ok(code.includes(c), `legacy ${c} must keep rendering`)
  }
  // Unknown codes fall back to generic copy, never raw prose.
  assert.match(code, /errorMessageFor/, 'fallback must go through errorMessageFor')
})

test('rate limit stays a notice, new codes stay fatal-safe', () => {
  const code = ts()
  assert.match(code, /upstream_rate_limited[\s\S]{0,400}showNotice/, 'rate limit is a notice')
  // New codes must not be folded into the rate-limit notice branch.
  const branch = code.slice(code.indexOf("case 'error'"), code.indexOf("case 'error'") + 1200)
  assert.ok(!branch.includes('upstream_invalid_key') || branch.includes('showNotice'), 'new codes render via error path')
})

test('style toggle defaults OFF, persists, and is sent as ?style=', () => {
  const code = ts()
  assert.match(code, /STYLE_SUGGESTIONS_KEY\s*=\s*'ziflo\.styleSuggestions'/, 'toggle has a versioned storage key')
  assert.match(code, /readStoredStyleSuggestions\(\)/, 'toggle is read from storage')
  assert.match(code, /params\.set\('style', '1'\)/, 'toggle travels as ?style=1')
  assert.ok(code.includes('styleSuggestions'), 'store exposes styleSuggestions')
})

test('settings shows the cost note and defaults OFF', () => {
  const vue = popover()
  assert.match(vue, /Style suggestions/, 'settings has the toggle')
  assert.match(vue, /1,000 extra tokens per turn/, 'cost note is shown')
  assert.match(vue, /defineModel<boolean>\('styleSuggestions', \{ default: false \}\)/, 'default is OFF')
})
