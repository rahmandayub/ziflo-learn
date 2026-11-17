// Task 15: the call pre-flight must consult GET /me/usage before any mic init.
// Quota exhaustion and an expired session are resolved at the door, not inside
// an already-open socket.
import test from 'node:test'
import assert from 'node:assert/strict'
import { registerNuxtResolver } from './helpers/nuxt-resolver.mjs'
import { installBrowserStubs } from './helpers/browser-stubs.mjs'

registerNuxtResolver()
const restoreBrowser = installBrowserStubs()

const sockets = []
class FakeWebSocket {
  static OPEN = 1
  constructor() {
    this.readyState = 1
    this.sent = []
    sockets.push(this)
  }
  send(payload) {
    this.sent.push(payload)
  }
  close() {
    this.readyState = 3
  }
}
globalThis.WebSocket = FakeWebSocket

const jsonResponse = (payload, status = 200) => ({
  ok: status >= 200 && status < 300,
  status,
  json: async () => payload,
})

const { useLiveSession } = await import('../app/composables/useLiveSession.ts')

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
test.after(() => {
  store.endCall()
  restoreBrowser()
})

const store = useLiveSession()

test('startCall blocks before mic when callsLeft is 0', async () => {
  store.endCall()
  await sleep(5)

  let micInits = 0
  const NativeAudioContext = globalThis.AudioContext
  globalThis.AudioContext = class extends NativeAudioContext {
    constructor() {
      super()
      micInits++
    }
  }
  const usageCalls = []
  globalThis.fetch = async (url, init) => {
    usageCalls.push({ url, init })
    return jsonResponse({
      callActive: false,
      callsLeft: 0,
      minutesLeft: 240,
      dailyCalls: 50,
      dailyMinutes: 10,
    })
  }

  const socketsBefore = sockets.length
  await store.startCall()

  assert.ok(
    usageCalls.some((c) => c.url === '/me/usage' && c.init?.method === 'GET'),
    'startCall must consult GET /me/usage first'
  )
  assert.equal(micInits, 0, 'no AudioContext may be created when the quota is exhausted')
  assert.equal(sockets.length, socketsBefore, 'no WebSocket may open when the quota is exhausted')
  assert.ok(store.callBlocked.value, 'a specific blocked state must be set')
  assert.match(store.callBlocked.value, /quota|reset|today|tomorrow/i, 'the quota message must be specific')
  assert.notEqual(store.status.value, 'error', 'a pre-flight block is not the generic error card')
  assert.equal(store.errorMessage.value, '', 'no error card message on a quota block')

  globalThis.AudioContext = NativeAudioContext
})

test('a 401 pre-flight shows the login screen instead of a WS error', async () => {
  store.endCall()
  await sleep(5)

  globalThis.fetch = async () => jsonResponse({ code: 'auth_required' }, 401)
  const socketsBefore = sockets.length
  await store.startCall()

  assert.equal(sockets.length, socketsBefore, 'no WebSocket may open on a 401')
  assert.equal(store.loginRequired.value, true, 'a 401 must request the login screen')
  assert.notEqual(store.status.value, 'error', 'a 401 is not a WS error card')
  assert.equal(store.errorMessage.value, '', 'no error card message on a 401')
})
