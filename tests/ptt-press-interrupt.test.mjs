// A deliberate press over Kai's audio is a real barge-in, not echo: the
// press path must send {type:'interrupt'} like the RMS gate does, so the
// backend's suspected-false-barge-in counter stays accurate in PTT mode.
import test, { afterEach } from 'node:test'
import assert from 'node:assert/strict'
import { registerNuxtResolver } from './helpers/nuxt-resolver.mjs'
import { installBrowserStubs } from './helpers/browser-stubs.mjs'

registerNuxtResolver()
const restoreBrowser = installBrowserStubs()

const sockets = []
class FakeWebSocket {
  static OPEN = 1
  constructor() { this.readyState = 1; this.sent = []; sockets.push(this) }
  send(p) { this.sent.push(p) }
  close() { this.readyState = 3 }
}
globalThis.WebSocket = FakeWebSocket

const { useLiveSession } = await import('../app/composables/useLiveSession.ts')

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
test.after(() => restoreBrowser())

const store = useLiveSession()
const socket = () => sockets[sockets.length - 1]
const emit = (msg) => socket().onmessage({ data: JSON.stringify(msg) })
const sentTypes = (type) => socket().sent.filter((s) => {
  try { return JSON.parse(s).type === type } catch { return false }
})

async function goLive() {
  await store.startCall()
  await sleep(10)
  socket().onopen?.()
  emit({ type: 'status', status: 'listening', session_id: 'test' })
}

async function reset() {
  store.endCall()
  await sleep(5)
  store.clearMessages()
  await sleep(5)
}
afterEach(async () => { await reset() })

test('press over Kai audio sends interrupt so it is not counted as echo', async () => {
  await goLive()
  // Kai is speaking: a long-enough chunk marks playback active.
  emit({ type: 'audio', data: 'AAAA' })
  await sleep(60)
  store.isTalking.value = true
  await sleep(30)
  const frames = sentTypes('interrupt')
  assert.ok(frames.length >= 1, 'press over Kai must send an interrupt frame')
  assert.equal(JSON.parse(frames[0]).data.source, 'ptt-press')
  store.isTalking.value = false
  await sleep(10)
})

test('press while Kai is silent sends no interrupt', async () => {
  await goLive()
  store.isTalking.value = true
  await sleep(30)
  assert.ok(sentTypes('turn_start').length >= 1, 'a normal press still opens a turn')
  assert.equal(sentTypes('interrupt').length, 0, 'silence press is a fresh turn, not a barge-in')
  store.isTalking.value = false
  await sleep(10)
})
