import test from 'node:test'
import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'

test('Design assets and Tailwind tokens are properly configured', () => {
  assert.equal(existsSync('public/kai-avatar.png'), true, 'Kai avatar must exist in public/')
  assert.equal(existsSync('public/kai-avatar-msg.png'), true, 'Kai message avatar must exist in public/')
  assert.equal(existsSync('public/ziflo-mark.svg'), true, 'Ziflo logo mark must exist in public/')

  const tailwindCfg = readFileSync('tailwind.config.ts', 'utf8')
  assert.match(tailwindCfg, /#FAF7F2/, 'Tailwind config must include canvas color #FAF7F2')
  assert.match(tailwindCfg, /#FF654A/, 'Tailwind config must include coral color #FF654A')
  assert.match(tailwindCfg, /#FFE58A/, 'Tailwind config must include yellow color #FFE58A')
  assert.match(tailwindCfg, /Georgia/, 'Tailwind config must include display serif font')
})

