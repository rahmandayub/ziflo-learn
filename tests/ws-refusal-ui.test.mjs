// Task 15: in-socket refusal codes and the non-fatal time-limit notice are
// specific UI states, never the generic error card. Also pins the delete ->
// reauth_required -> sign-in-with-return flow in useAuth.
import test from 'node:test'
import assert from 'node:assert/strict'
import { registerNuxtResolver } from './helpers/nuxt-resolver.mjs'
import { installBrowserStubs } from './helpers/browser-stubs.mjs'

registerNuxtResolver()
const restoreBrowser = installBrowserStubs()

const sockets = []
class FakeWebSocket {
  static OPEN = 1
  constructor(url) {
    this.url = url
    this.readyState = 1
    this.sent = []
    this.events = []
    sockets.push(this)
  }
  send(payload) {
    this.sent.push(payload)
    this.events.push({ type: 'send', payload })
  }
  close() {
    this.readyState = 3
    this.events.push({ type: 'close' })
  }
}
globalThis.WebSocket = FakeWebSocket

const jsonResponse = (payload, status = 200) => ({
  ok: status >= 200 && status < 300,
  status,
  json: async () => payload,
})

const healthyUsage = jsonResponse({
  callActive: false,
  callsLeft: 50,
  minutesLeft: 240,
  dailyCalls: 0,
  dailyMinutes: 0,
})
globalThis.fetch = async () => healthyUsage

const { useLiveSession } = await import('../app/composables/useLiveSession.ts')
const { createAuthController } = await import('../app/composables/useAuth.ts')

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
test.after(() => {
  store.endCall()
  restoreBrowser()
})

const store = useLiveSession()
const socket = () => sockets[sockets.length - 1]
const emit = (msg) => socket().onmessage({ data: JSON.stringify(msg) })

async function goLive() {
  store.endCall()
  await sleep(5)
  await store.startCall()
  await sleep(10)
  socket().onopen?.()
  emit({ type: 'status', status: 'listening', session_id: 'test' })
}

test('call_already_active frame sets a specific blocked state, not generic error', async () => {
  await goLive()
  emit({ type: 'error', code: 'call_already_active' })

  assert.ok(store.callBlocked.value, 'a specific blocked state must be set')
  assert.match(store.callBlocked.value, /already (running|active)/i, 'copy must say a call is already running')
  assert.notEqual(store.status.value, 'error', 'must not show the generic error card')
  assert.equal(store.errorMessage.value, '', 'no generic error message on a refusal')
})

test('quota_exceeded frame shows the quota message', async () => {
  await goLive()
  emit({ type: 'error', code: 'quota_exceeded' })

  assert.ok(store.callBlocked.value, 'a specific blocked state must be set')
  assert.match(store.callBlocked.value, /quota|reset|today|tomorrow/i, 'the quota message must be specific')
  assert.notEqual(store.status.value, 'error', 'must not show the generic error card')
})

test('call_time_limit frame shows a non-blocking warning, not an error card', async () => {
  await goLive()
  const before = store.status.value
  emit({ type: 'call_time_limit', remaining_seconds: 60 })

  assert.notEqual(store.status.value, 'error', 'the time-limit notice must not be an error card')
  assert.equal(store.status.value, before, 'the call must stay in its current state')
  assert.match(store.notice.value, /time|minute|ending|left/i, 'a non-blocking warning must be shown')
  assert.equal(socket().readyState, 1, 'the socket must stay open past the warning')
})

test('reauth_required on delete offers sign-in with return=delete-account', async () => {
  const assigned = []
  const calls = []
  const auth = createAuthController({
    autoBoot: false,
    fetchFn: async (url, init) => {
      calls.push({ url, init })
      if (url === '/auth/me') {
        return jsonResponse({ user: { email: 'a@b.com' }, preferences: {}, hasGoogle: false, hasPassword: true })
      }
      if (url === '/me/account') {
        return jsonResponse({ code: 'reauth_required', message: 'sign in again' }, 403)
      }
      return jsonResponse({})
    },
    location: { search: '', assign: (url) => assigned.push(url) },
    history: { replaceState() {} },
  })

  await auth.refresh()
  assert.equal(auth.state.value, 'ready')
  const deleted = await auth.deleteAccount('current password')

  assert.equal(deleted, false, 'a reauth-required deletion does not succeed')
  assert.equal(auth.state.value, 'loggedOut', 'reauth_required must send the user to the login screen')
  assert.equal(auth.returnView.value, 'delete-account', 'the fixed return enum must be remembered')

  const deleteCall = calls.find((c) => c.url === '/me/account')
  assert.ok(deleteCall, 'DELETE /me/account must be called')
  assert.equal(deleteCall.init.method, 'DELETE')
  assert.equal(deleteCall.init.headers['X-Requested-With'], 'Ziflo', 'delete must send the CSRF header')

  auth.loginWithGoogle()
  assert.ok(
    assigned.some((url) => url.includes('return=delete-account')),
    'sign-in must carry return=delete-account so the delete view resumes'
  )
})

test('fresh startCall connects without resume=1, and unexpected onclose reconnects with resume=1', async () => {
  await goLive()
  const firstSock = socket()
  const firstUrl = new URL(firstSock.url)
  assert.equal(firstUrl.searchParams.get('resume'), null, 'fresh startCall must not include resume=1')

  const countBefore = sockets.length
  firstSock.readyState = 3
  firstSock.onclose?.()

  const deadline = Date.now() + 1500
  while (sockets.length === countBefore && Date.now() < deadline) {
    await sleep(25)
  }
  assert.ok(sockets.length > countBefore, 'unexpected onclose must schedule reconnect startCall')

  const reconnectSock = socket()
  const reconnectUrl = new URL(reconnectSock.url)
  assert.equal(reconnectUrl.searchParams.get('resume'), '1', 'reconnect startCall must include resume=1')
  store.endCall()
})

test('endCall sends {"type":"session_end"} on open socket before closing it', async () => {
  await goLive()
  const sock = socket()
  const eventsBefore = sock.events.length

  store.endCall()

  const tail = sock.events.slice(eventsBefore)
  const sessionEndIdx = tail.findIndex(
    (e) => e.type === 'send' && e.payload === JSON.stringify({ type: 'session_end' })
  )
  const closeIdx = tail.findIndex((e) => e.type === 'close')
  assert.notEqual(sessionEndIdx, -1, 'endCall must send {"type":"session_end"} on open socket')
  assert.notEqual(closeIdx, -1, 'endCall must close the socket')
  assert.ok(sessionEndIdx < closeIdx, 'session_end must be sent before close()')
  assert.equal(sock.readyState, 3, 'socket must be closed after endCall')
})
