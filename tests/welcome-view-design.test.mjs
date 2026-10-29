import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('WelcomeView matches reference design specifications', () => {
  const content = readFileSync('app/components/chat/WelcomeView.vue', 'utf8')

  // Check exact copy
  assert.match(content, /Tap Kai to start/, 'Must have "Tap Kai to start" pill')
  assert.match(content, /whitespace-nowrap[\s\S]*Tap Kai to start/, '"Tap Kai to start" must have whitespace-nowrap to prevent line wrapping')
  assert.match(content, /Hey, I'm (Kai|\{\{\s*persona)/, 'Must have "Hey, I\'m Kai." headline')
  assert.match(content, /What do you want to talk about\?/, 'Must have "What do you want to talk about?" subtitle')

  // Check 6 starter chips
  assert.match(content, /Order coffee/, 'Must have Order coffee starter')
  assert.match(content, /Job interview/, 'Must have Job interview starter')
  assert.match(content, /Weekend story/, 'Must have Weekend story starter')
  assert.match(content, /Light debate/, 'Must have Light debate starter')
  assert.match(content, /Travel plans/, 'Must have Travel plans starter')
  assert.match(content, /Surprise me/, 'Must have Surprise me starter')

  // Check Surprise me yellow highlight
  assert.match(content, /bg-yellow|bg-\[#FFE58A\]/, 'Surprise me must have yellow fill')

  // Check language & level row
  assert.match(content, /English\s*·\s*Intermediate|targetLanguage/, 'Must have language and level indicator')

  // Check Kai image asset
  assert.match(content, /kai-avatar/, 'Must use Kai illustrated avatar image')
})
