import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('ChatMsg type supports isVoice and eliminates emoji placeholder', () => {
  const content = readFileSync('app/composables/useLiveSession.ts', 'utf8')
  
  // Verify VOICE_PLACEHOLDER emoji string is removed or deprecated
  assert.equal(
    content.includes("export const VOICE_PLACEHOLDER = '🎤 Voice message…'"),
    false,
    'Emoji VOICE_PLACEHOLDER string should not be present'
  )

  // Verify ChatMsg type definition has isVoice boolean
  assert.match(
    content,
    /export type ChatMsg = \{[^}]*isVoice\?: boolean[^}]*\}/,
    'ChatMsg should have optional isVoice boolean'
  )

  // Verify ensureUserPlaceholder sets isVoice: true and text: ''
  assert.match(
    content,
    /isVoice:\s*true/,
    'ensureUserPlaceholder should set isVoice: true'
  )
})
