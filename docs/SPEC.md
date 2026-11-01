# Technical Specification (SPEC) — Ziflo

| Attribute    | Description          |
| ------------ | -------------------- |
| Project Name | Ziflo                |
| Status       | Draft / Active       |
| Last Updated | 2026-10-29           |
| Parent Doc   | `docs/PRD.md`        |

## Table of Contents

1. [System Architecture Overview](#1-system-architecture-overview)
2. [Tech Stack & Directory Structure](#2-tech-stack--directory-structure)
3. [Audio Pipeline Specification](#3-audio-pipeline-specification)
4. [Protocol (Nuxt ↔ Go Backend)](#4-protocol-nuxt--go-backend)
5. [Backend to Gemini Live API Protocol](#5-backend-to-gemini-live-api-protocol)
6. [Client State Machine](#6-client-state-machine)
7. [Development Milestones (Phase 1 MVP)](#7-development-milestones-phase-1-mvp)

---

## 1. System Architecture Overview

The system uses a **Hub-and-Spoke WebSocket Proxy** architecture, where the Go backend bridges the browser client (Nuxt) and the Google Gemini Live API.

```text
+------------------+   Internal WebSocket   +------------------+   Google WebSocket   +------------------------+
|  Nuxt 4 Client   | <=====================> |    Go Backend    | <===================> |    Gemini Live API     |
| (Web Audio / UI) |   (JSON / Raw PCM)     | (Goroutine Proxy) |  (Protobuf / JSON)   | (BidiGenerateContent WS) |
+------------------+                        +------------------+                      +------------------------+
```

### 1.1. Proxy Architecture Rationale (Go Backend)

1. **API Key Security** — API keys (from `.env` or the BYOK user scheme) are never exposed in the browser.
2. **Extensibility** — *Tool calling* handling (e.g. saving vocabulary to a DB, session analytics, final evaluation) can be processed in Go without burdening the client.
3. **Streaming efficiency** — Go uses `goroutine` and `channel` to stream binary audio packets in parallel with minimal memory and latency overhead.

---

## 2. Tech Stack & Directory Structure

### 2.1. Tech Stack

| Layer | Technology |
| ----- | ---------- |
| Frontend | Nuxt 4 (Vue 3.5, TypeScript, Vite) |
| Audio | Web Audio API (`AudioContext`, `AudioWorkletNode`) |
| Styling | Tailwind CSS / Nuxt UI |
| Backend | Go 1.27+ |
| WebSocket | `coder/websocket` (alternative: `gorilla/websocket`) |
| AI Model | `gemini-3.8-live` (Multimodal Live API Endpoint) |

### 2.2. Directory Structure

```text
ziflo/
├── docs/
│   ├── PRD.md
│   └── SPEC.md
├── app/                          # Nuxt Frontend
│   ├── app.vue
│   ├── components/
│   │   ├── CallInterface.vue     # Control UI & visualizer
│   │   └── StatusIndicator.vue   # Status (idle, listening, speaking)
│   └── composables/
│       ├── useAudioRecorder.ts   # Mic capture via AudioWorklet (PCM 16 kHz mono)
│       ├── useAudioPlayer.ts     # Playback queue for audio (PCM 24 kHz)
│       └── useLiveSession.ts     # State machine & WebSocket client
├── public/
│   └── audio-processor.js        # AudioWorkletProcessor script
├── backend/                      # Go Backend Server
│   ├── cmd/
│   │   ├── server/
│   │   │   └── main.go           # HTTP & WebSocket server entry point
│   │   └── diagnose/
│   │       └── main.go           # Gemini connection diagnostics utility
│   ├── internal/
│   │   ├── config/               # Environment / flags loader
│   │   ├── gemini/               # WebSocket client to Gemini Live API
│   │   │   ├── client.go
│   │   │   └── types.go          # Gemini request/response structs
│   │   └── session/              # Session handler & relay proxy
│   │       └── session.go
│   ├── .env.example
│   ├── go.mod
│   └── go.sum
├── nuxt.config.ts
└── package.json
```

---

## 3. Audio Pipeline Specification

Audio format must be precisely matched to Gemini Live API requirements.

### 3.1. Input Audio (Microphone → Go → Gemini)

| Parameter | Value |
| --------- | ----- |
| Format | Linear PCM (16-bit signed integer, Little-Endian) |
| Sample Rate | 16,000 Hz (16 kHz) |
| Channels | 1 (Mono) |
| Chunk Interval | Every ~100–200 ms (about 1,600–3,200 samples per packet) |
| MIME Type to Gemini | `audio/pcm;rate=16000` |

### 3.2. Output Audio (Gemini → Go → Browser)

| Parameter | Value |
| --------- | ----- |
| Format | Linear PCM (16-bit signed integer, Little-Endian) |
| Sample Rate | 24,000 Hz (24 kHz) |
| Channels | 1 (Mono) |

**Playback strategy:**

- Uses `AudioContext` with a sequential playback buffer queue.
- Each binary PCM 24 kHz chunk is converted to `Float32Array` and scheduled in order (`startTime = Math.max(audioCtx.currentTime, nextStartTime)`).

**Interruption handling:**

- If the server sends an `interrupted` event or the user starts speaking again, all not-yet-played queued buffers are `stop()`-ed and reset to zero immediately so AI audio does not pile up.

---

## 4. Protocol (Nuxt ↔ Go Backend)

Nuxt and Go communicate over a single WebSocket connection on the endpoint:

```text
ws://localhost:8080/ws/live
```

### 4.1. Client → Server Messages

#### 4.1.1. Setup Session (`setup`)

Sent immediately after the WebSocket opens.

```json
{
  "type": "setup",
  "data": {
    "targetLanguage": "English",
    "userLevel": "Intermediate",
    "voiceName": "Aoede"
  }
}
```

#### 4.1.2. Real-time Audio Chunk (Binary / Base64)

Mic audio is sent as a binary WebSocket message (*binary frame*) containing raw Int16 PCM bytes. A JSON alternative is available when binary is not possible:

```json
{
  "type": "audio_chunk",
  "data": "<base64_pcm_bytes>"
}
```

> Note: sending raw *binary frames* directly is recommended to avoid Base64 overhead.

#### 4.1.3. Turn Signals (`turn_start` / `turn_complete` / `turn_cancel`)

Turn boundaries are owned by the client. The backend disables Gemini's
automatic VAD in the setup message
(`realtimeInputConfig.automaticActivityDetection.disabled = true`), so a pause
in the streamed audio never ends a turn server-side. See
https://ai.google.dev/gemini-api/docs/live-api/capabilities

| Client → backend | Backend → Gemini | When |
| --- | --- | --- |
| `{"type":"turn_start"}` | `realtimeInput: { activityStart: {} }` | mic press / tap-start / first voiced open-mic chunk |
| `{"type":"turn_complete"}` | `realtimeInput: { activityEnd: {} }` | mic release / tap auto-stop / open-mic silence |
| `{"type":"turn_cancel"}` | `realtimeInput: { activityEnd: {} }` + discard the reply | press released with no sustained speech |

`turn_start` and `turn_complete` are idempotent server-side: a duplicate press
does not open a second activity, and a release with no open activity is a no-op.

`audioStreamEnd` is **not** sent. Gemini documents that it is not used when
automatic activity detection is disabled; an interruption of the stream is
marked with `activityEnd` instead.

### 4.2. Server → Client Messages

#### 4.2.1. Session Status Change

```json
{
  "type": "status",
  "status": "ready | listening | speaking | error",
  "message": "Optional descriptive text"
}
```

#### 4.2.2. Output Audio Chunk

```json
{
  "type": "audio",
  "data": "<base64_pcm_24k_bytes>"
}
```

#### 4.2.3. Interruption Signal

```json
{
  "type": "interrupted"
}
```

**Client action:** stop all currently playing audio in the browser immediately.

---

## 5. Backend to Gemini Live API Protocol

The Go backend connects to the URL:

```text
wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1alpha.GenerativeService.BidiGenerateContent?key={API_KEY}
```

### 5.1. Initial Handshake (`setup`)

```json
{
  "setup": {
    "model": "models/gemini-3.8-live",
    "generationConfig": {
      "responseModalities": ["AUDIO"],
      "speechConfig": {
        "voiceConfig": {
          "prebuiltVoiceConfig": {
            "voiceName": "Aoede"
          }
        }
      }
    },
    "systemInstruction": {
      "parts": [
        {
          "text": "You are Kai, an encouraging, patient native English tutor. Speak concisely (1-3 sentences), natural pacing. Help the user converse."
        }
      ]
    }
  }
}
```

### 5.2. Streaming Realtime Input (Go → Gemini)

```json
{
  "realtimeInput": {
    "mediaChunks": [
      {
        "mimeType": "audio/pcm;rate=16000",
        "data": "<base64_encoded_pcm_data>"
      }
    ]
  }
}
```

### 5.3. Receiving Server Content (Gemini → Go)

Gemini responses contain:

- `serverContent.modelTurn.parts[].inlineData` — PCM 24 kHz audio data (Base64).
- `serverContent.interrupted` — boolean (`true` when the user interrupts the AI).
- `serverContent.turnComplete` — boolean (`true` when one response turn finishes).

---

## 6. Client State Machine

The Nuxt-side session is governed by the following state machine:

```text
      [ IDLE ]
         |
         v  (User clicks "Start Call")
  [ INITIALIZING ] -- (Mic denied / WS error) --> [ ERROR ]
         |
         v  (WS connected & setup done)
[ READY / LISTENING ] <----------------+
         |                             |
         v  (AI starts responding)      | (Turn complete OR interrupted)
    [ SPEAKING ] ----------------------+
         |
         v  (User clicks "End Call")
      [ IDLE ]
```

| State | Meaning |
| ----- | ------- |
| `IDLE` | No active session. |
| `INITIALIZING` | Requesting mic permission and opening the WebSocket. |
| `READY / LISTENING` | Connected, ready to receive user voice input. |
| `SPEAKING` | AI is answering via audio. |
| `ERROR` | Mic permission denied or WebSocket failed. |

---

## 7. Development Milestones (Phase 1 MVP)

- [x] **Milestone 1 — Go Backend Skeleton & Gemini BidiStream**
  - Initialize the Go module in `backend/`.
  - Implement the WebSocket client connection to Gemini Live `BidiGenerateContent`.
  - Set up the local WebSocket handler to receive messages from Nuxt.
- [x] **Milestone 2 — Nuxt Audio Pipeline**
  - Implement `AudioWorklet` for microphone capture (PCM 16 kHz Int16).
  - Implement `useAudioPlayer` to play PCM 24 kHz audio chunks.
- [x] **Milestone 3 — End-to-End Voice Loop & Interruption**
  - Connect the Nuxt audio recorder → Go → Gemini.
  - Connect Gemini responses → Go → Nuxt audio player.
  - Verify natural interruption (speaking while the AI is talking).
- [x] **Milestone 4 — Minimal UI & Testing**
  - Call/Hang Up buttons, volume level visualization, and status indicators.
  - Evaluate stability and latency.
