/**
 * Scripted stand-in for the Go backend, used only for visual verification.
 *
 * Speaks the same JSON protocol the real session uses (status, transcript,
 * learning_feedback, turn_complete) so the browser runs the real UI against
 * real frames. It never talks to Gemini.
 */
import { WebSocketServer } from 'ws'

const PORT = Number(process.env.FAKE_PORT || 8099)

const wss = new WebSocketServer({ port: PORT })

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

wss.on('connection', async (socket) => {
  socket.send(JSON.stringify({ type: 'status', status: 'connecting', session_id: 'visual-check' }))
  await sleep(120)
  socket.send(JSON.stringify({ type: 'status', status: 'listening', session_id: 'visual-check' }))

  // Turn 1: a clean turn.
  await sleep(300)
  socket.send(JSON.stringify({ type: 'transcript', speaker: 'kai', message: 'Nice! So, what did you do yesterday?', turn_id: 0 }))

  // Turn 2: the screenshot case — ASR stops early, correction lands late.
  await sleep(600)
  socket.send(JSON.stringify({ type: 'transcript', speaker: 'user', message: 'Can I using', turn_id: 1 }))
  await sleep(500)
  socket.send(JSON.stringify({ type: 'transcript', speaker: 'user', message: 'a card?', turn_id: 1 }))
  socket.send(JSON.stringify({ type: 'turn_complete', turn_id: 1 }))

  // Kai answers BEFORE the correction arrives, as in the reported bug.
  await sleep(400)
  socket.send(JSON.stringify({ type: 'transcript', speaker: 'kai', message: 'Of course you can! Do you want to pay by cash instead?', turn_id: 1 }))

  await sleep(1600)
  socket.send(JSON.stringify({
    type: 'learning_feedback',
    turn_id: 1,
    status: 'corrected',
    original: 'Can I using a card?',
    corrected_full: 'Can I use a card?',
    errors: [{
      span_original: 'using',
      span_corrected: 'use',
      category: 'verb_form',
      rule: 'Use the base verb after "can".',
      why_wrong: 'After a modal verb like "can", the next verb stays in its base form, so "using" becomes "use".',
      example_correct: 'Could I pay with a card?',
      example_incorrect: 'Can I using a card?',
      confidence: 0.95,
    }],
  }))

  // Turn 3: same category again, so the repeat marker is visible.
  await sleep(700)
  socket.send(JSON.stringify({ type: 'transcript', speaker: 'user', message: 'Yesterday I go to the mall.', turn_id: 2 }))
  socket.send(JSON.stringify({ type: 'turn_complete', turn_id: 2 }))
  await sleep(1500)
  socket.send(JSON.stringify({
    type: 'learning_feedback',
    turn_id: 2,
    status: 'corrected',
    original: 'Yesterday I go to the mall.',
    corrected_full: 'Yesterday I went to the mall.',
    errors: [{
      span_original: 'go',
      span_corrected: 'went',
      category: 'verb_form',
      rule: 'Use the past form for finished actions.',
      why_wrong: 'Yesterday is in the past, so the verb takes its past form.',
      example_correct: 'Last week I bought a new phone.',
      example_incorrect: 'Last week I buy a new phone.',
      confidence: 0.97,
    }],
  }))

  // Turn 4: a correct turn.
  await sleep(900)
  socket.send(JSON.stringify({ type: 'transcript', speaker: 'user', message: 'I usually pay with my phone.', turn_id: 3 }))
  socket.send(JSON.stringify({ type: 'turn_complete', turn_id: 3 }))
  await sleep(600)
  socket.send(JSON.stringify({
    type: 'learning_feedback',
    turn_id: 3,
    status: 'correct',
    original: 'I usually pay with my phone.',
    corrected_full: 'I usually pay with my phone.',
  }))

  socket.on('message', () => {})
})

console.log(`fake backend on ws://localhost:${PORT}`)
