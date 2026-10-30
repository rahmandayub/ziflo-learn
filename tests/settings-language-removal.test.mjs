// tests/settings-language-removal.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('SettingsPopover does not contain language selection dropdown', () => {
  const popover = readFileSync('app/components/chat/SettingsPopover.vue', 'utf8')
  assert.doesNotMatch(
    popover,
    /<option>Japanese<\/option>/,
    'SettingsPopover must not offer other languages in English-only MVP'
  )
  assert.doesNotMatch(
    popover,
    /<select[^>]*v-model="targetLanguage"[^>]*>/,
    'SettingsPopover must not have a targetLanguage select dropdown'
  )
})

test('useLiveSession pins targetLanguage to English', () => {
  const session = readFileSync('app/composables/useLiveSession.ts', 'utf8')
  assert.match(
    session,
    /const targetLanguage = ref\('English'\)/,
    'useLiveSession must initialize targetLanguage to English'
  )
})

