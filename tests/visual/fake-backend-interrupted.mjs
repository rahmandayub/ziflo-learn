/**
 * Scripted stand-in for the interrupted-then-restarted Kai reply, used only
 * for the visual check of the continuation caption. Same protocol as
 * fake-backend.mjs; never talks to Gemini.
 */
import { WebSocketServer } from 'ws'

const PORT = Number(process.env.FAKE_PORT || 8099)

const wss = new WebSocketServer({ port: PORT })

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

wss.on('connection', async (socket) => {
  socket.send(JSON.stringify({ type: 'status', status: 'connecting', session_id: 'visual-interrupted' }))
  await sleep(120)
  socket.send(JSON.stringify({ type: 'status', status: 'listening', session_id: 'visual-interrupted' }))

  // One user turn whose answer is cut and restarted in the same turn.
  await sleep(300)
  socket.send(JSON.stringify({ type: 'transcript', speaker: 'user', message: 'How long should I wait?', turn_id: 1 }))
  socket.send(JSON.stringify({ type: 'turn_complete', turn_id: 1 }))

  await sleep(400)
  socket.send(JSON.stringify({ type: 'transcript', speaker: 'kai', message: 'You should wait about ten minutes.', turn_id: 1 }))

  await sleep(600)
  socket.send(JSON.stringify({ type: 'interrupted' }))

  await sleep(500)
  socket.send(JSON.stringify({ type: 'transcript', speaker: 'kai', message: 'Sorry about that! Ten minutes is plenty.', turn_id: 1 }))
  socket.send(JSON.stringify({ type: 'turn_complete', turn_id: 1 }))

  socket.on('message', () => {})
})

console.log(`fake interrupted backend on ws://localhost:${PORT}`)
