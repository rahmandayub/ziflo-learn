// Turn-id propagation (Phase 1b of docs/DEBUGGING-STANDARDS.md).
//
// The client mints the turn id and sends it on every turn signal, so the two
// sides cannot drift apart. Today each side counts independently from 1 and
// they agree only by coincidence.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const sessionTs = () => readFileSync('app/composables/useLiveSession.ts', 'utf8')

test('turn_start carries the client turn id', () => {
  const ts = sessionTs()
  assert.match(
    ts,
    /type:\s*'turn_start',\s*turn_id:\s*turnSeq/,
    'turn_start must send turn_id'
  )
})

test('turn_complete carries the client turn id', () => {
  const ts = sessionTs()
  assert.match(
    ts,
    /type:\s*'turn_complete',\s*turn_id:\s*turnSeq/,
    'turn_complete must send turn_id'
  )
})

test('turn_cancel carries the client turn id', () => {
  const ts = sessionTs()
  assert.match(
    ts,
    /type:\s*'turn_cancel',\s*turn_id:\s*turnSeq/,
    'turn_cancel must send turn_id'
  )
})

test('turn id is allocated before the start frame is sent', () => {
  const ts = sessionTs()
  // turnSeq++ must precede the ws.send of turn_start, or the first turn goes
  // out as 0 and the backend falls back.
  const startFn = ts.match(/const sendTurnStart = [\s\S]*?\n  \}/)
  assert.ok(startFn, 'sendTurnStart must exist')
  const body = startFn[0]
  const inc = body.indexOf('turnSeq++')
  const send = body.indexOf("type: 'turn_start'")
  assert.ok(inc !== -1, 'turnSeq must be incremented')
  assert.ok(send !== -1, 'turn_start must be sent')
  assert.ok(inc < send, 'turnSeq must be incremented before turn_start is sent')
})

test('client adopts the turn id echoed by the server', () => {
  const ts = sessionTs()
  // The server echoes turn_id on turn_complete; the client should be able to
  // detect divergence rather than assume its own counter is right.
  assert.match(
    ts,
    /msg\.turn_id/,
    'client must read the echoed turn_id'
  )
})
