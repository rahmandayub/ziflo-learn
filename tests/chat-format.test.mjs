// Kai's bubble must read as formatted chat, not as raw Markdown. The model can
// emit `**bold**`, `*italic*`, numbered lists, and line breaks; the bubble used
// to print the markers literally and collapse every line into one paragraph.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { registerNuxtResolver } from './helpers/nuxt-resolver.mjs'

registerNuxtResolver()
const { formatChatText, parseInline } = await import('../app/utils/chatFormat.ts')

test('bold and italic markers become styled runs, not literal asterisks', () => {
  const runs = parseInline('**The problem** is that it *assumes* this.')
  assert.deepEqual(runs, [
    { text: 'The problem', bold: true },
    { text: ' is that it ' },
    { text: 'assumes', italic: true },
    { text: ' this.' },
  ])
})

test('an unpaired marker stays literal text', () => {
  const runs = parseInline('2 * 3 = 6')
  assert.deepEqual(runs, [{ text: '2 * 3 = 6' }])
})

test('numbered lines keep their marker and do not merge into one paragraph', () => {
  const lines = formatChatText('Intro line\n1. First point\n2. Second point')
  assert.deepEqual(
    lines.map((l) => [l.kind, l.marker]),
    [
      ['paragraph', undefined],
      ['ordered', '1.'],
      ['ordered', '2.'],
    ]
  )
  assert.deepEqual(lines[1].inline, [{ text: 'First point' }])
})

test('bullet and heading lines are recognised', () => {
  const lines = formatChatText('## Summary\n- one\n* two')
  assert.equal(lines[0].kind, 'paragraph')
  assert.deepEqual(lines[0].inline, [{ text: 'Summary', bold: true }])
  assert.deepEqual(
    lines.slice(1).map((l) => [l.kind, l.marker]),
    [
      ['bullet', '•'],
      ['bullet', '•'],
    ]
  )
})

test('blank lines become a single spacer and trailing blanks are dropped', () => {
  const lines = formatChatText('a\n\n\nb\n\n')
  assert.deepEqual(lines.map((l) => l.kind), ['paragraph', 'blank', 'paragraph'])
})

test('the Kai bubble renders formatted lines instead of one raw span', () => {
  const chat = readFileSync('app/components/chat/ChatStream.vue', 'utf8')
  assert.match(chat, /formatChatText/, 'ChatStream uses the formatter')
  assert.match(chat, /chat-line/, 'the bubble has a line element for each block')
})
