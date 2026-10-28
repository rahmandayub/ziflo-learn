# Technical Specification (SPEC)
**Project Name:** Innatul  
**Status:** Draft / Active  
**Last Updated:** 2026-10-29  

---

## 1. System Architecture Overview

Sistem mengadopsi arsitektur **Hub-and-Spoke WebSocket Proxy** di mana backend Go menjadi jembatan antara klien browser (Nuxt) dan Google Gemini Live API.

```
+--------------------+                     +--------------------+                     +--------------------------+
|    Nuxt 4 Client   |  Internal WebSocket |     Go Backend     |   Google WebSocket   |     Gemini Live API      |
|  (Web Audio / UI)  | <=================> |  (Goroutine Proxy) | <=================> | (BidiGenerateContent WS) |
+--------------------+   (JSON / Raw PCM)  +--------------------+  (Protobuf / JSON)  +--------------------------+
```

### Justifikasi Arsitektur Proxy (Go Backend)
1. **Keamanan API Key**: API Key (baik `.env` maupun user BYOK) tidak terekspos di sisi browser client.
2. **Kesiapan Ekstensibilitas**: Penanganan Tool Calling (misal: menyimpan vocab ke DB, analitik sesi, evaluasi akhir) dapat diproses di Go tanpa memberatkan klien.
3. **Efisiensi Streaming**: Go menggunakan `goroutine` dan `channel` untuk mengalirkan paket audio biner secara paralel dengan konsumsi memori dan latensi minimal.

---

## 2. Tech Stack & Directory Structure

### Tech Stack
* **Frontend**: Nuxt 4 (Vue 3.5, TypeScript, Vite)
* **Audio Layer**: Web Audio API (`AudioContext`, `AudioWorkletNode`)
* **Styling**: Tailwind CSS / Nuxt UI
* **Backend**: Go (Go 1.27+)
* **WebSocket Library**: `coder/websocket` (atau `gorilla/websocket`)
* **Gemini Model**: `gemini-2.0-flash-exp` (Multimodal Live API Endpoint)

### Directory Layout
```text
innatul/
├── PRD.md
├── SPEC.md
├── app/                        # Nuxt Frontend
│   ├── app.vue
│   ├── components/
│   │   ├── CallInterface.vue   # UI kontrol & visualizer
│   │   └── StatusIndicator.vue # Status (idle, listening, speaking)
│   ├── composables/
│   │   ├── useAudioRecorder.ts # Web Audio API / AudioWorklet recorder (PCM 16k mono)
│   │   ├── useAudioPlayer.ts   # Queue audio player (PCM 24k)
│   │   └── useLiveSession.ts   # State machine & WebSocket client
│   └── public/
│       └── audio-processor.js  # AudioWorkletProcessor script
├── backend/                    # Go Backend Server
│   ├── cmd/
│   │   └── server/
│   │       └── main.go         # Entry point HTTP & WebSocket server
│   ├── internal/
│   │   ├── config/             # Environment / flags loader
│   │   ├── gemini/             # Client WebSocket ke Gemini Live API
│   │   │   ├── client.go
│   │   │   └── protocol.go     # Struct request/response Gemini
│   │   └── session/            # Handler session & relay proxy
│   │       └── session.go
│   ├── go.mod
│   └── go.sum
├── nuxt.config.ts
└── package.json
```

---

## 3. Audio Pipeline Specifications

Format audio harus disesuaikan secara presisi dengan kebutuhan Gemini Live API.

### 3.1. Audio Input (Microphone $\rightarrow$ Go $\rightarrow$ Gemini)
* **Format**: Linear PCM (16-bit signed integer, Little-Endian)
* **Sample Rate**: 16,000 Hz (16 kHz)
* **Channels**: 1 Channel (Mono)
* **Chunk Interval**: Setiap ~100ms - 200ms (sekitar 1600 - 3200 sample per paket)
* **MIME Type deklarasi ke Gemini**: `audio/pcm;rate=16000`

### 3.2. Audio Output (Gemini $\rightarrow$ Go $\rightarrow$ Browser)
* **Format**: Linear PCM (16-bit signed integer, Little-Endian)
* **Sample Rate**: 24,000 Hz (24 kHz)
* **Channels**: 1 Channel (Mono)
* **Playback Strategy**:
  * Menggunakan `AudioContext` dengan buffer playback queue.
  * Setiap chunk biner PCM 24kHz dikonversi ke `Float32Array` dan dijadwalkan secara berurutan (`startTime = Math.max(audioCtx.currentTime, nextStartTime)`).
* **Interruption Handling**:
  * Jika server mengirim event `interrupted: true` atau pengguna mulai berbicara lagi, buffer antrean yang belum diputar langsung di-`stop()` dan di-reset ke nol untuk mencegah suara AI menumpuk.

---

## 4. Communication Protocol (Nuxt $\leftrightarrow$ Go Backend)

Komunikasi antara Nuxt dan Go menggunakan koneksi WebSocket tunggal di endpoint:  
`ws://localhost:8080/ws/live`

### 4.1. Client to Server Messages

#### 1. Setup Session (`client_setup`)
Dikirim segera setelah WebSocket terbuka.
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

#### 2. Real-time Audio Chunk (Binary / Base64)
Untuk efisiensi, audio dari mic dikirim dalam bentuk pesan WebSocket biner (*binary message*) berupa byte raw Int16 PCM, atau format JSON:
```json
{
  "type": "audio_chunk",
  "data": "<base64_pcm_bytes>"
}
```
*(Catatan: Mengirim binary frame langsung direkomendasikan untuk menghindari overhead Base64).*

### 4.2. Server to Client Messages

#### 1. Session Status Change
```json
{
  "type": "status",
  "status": "ready" | "listening" | "speaking" | "error",
  "message": "Optional descriptive text"
}
```

#### 2. Audio Output Chunk
```json
{
  "type": "audio",
  "data": "<base64_pcm_24k_bytes>"
}
```

#### 3. Interrupted Signal
```json
{
  "type": "interrupted"
}
```
*Aksi Klien*: Hentikan semua audio yang sedang diputar di browser seketika.

---

## 5. Backend to Gemini Live API Protocol

Backend Go terhubung ke URL:
`wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1alpha.GenerativeService.BidiGenerateContent?key={API_KEY}`

### 5.1. Initial Handshake Message (`setup`)
```json
{
  "setup": {
    "model": "models/gemini-2.0-flash-exp",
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

### 5.2. Streaming Realtime Input (Go $\rightarrow$ Gemini)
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

### 5.3. Receiving Server Content (Gemini $\rightarrow$ Go)
Gemini mengirimkan respons yang mengandung:
* `serverContent.modelTurn.parts[].inlineData`: data audio PCM 24kHz (Base64).
* `serverContent.interrupted`: boolean (`true` jika pengguna menyela AI).
* `serverContent.turnComplete`: boolean (`true` jika satu giliran respon selesai).

---

## 6. Client State Machine

Sesi di sisi Nuxt diatur dengan state machine berikut:

```
    [ IDLE ]
       │
       ▼ (User clicks "Start Call")
 [ INITIALIZING ] ──(Mic denied / WS error)──> [ ERROR ]
       │
       ▼ (WS Connected & Setup Done)
 [ READY / LISTENING ] ◄────────────────┐
       │                                │
       ▼ (AI starts responding)         │ (Turn complete OR Interrupted)
   [ SPEAKING ] ────────────────────────┘
       │
       ▼ (User clicks "End Call")
    [ IDLE ]
```

---

## 7. Development Milestones & Checklist (Phase 1 MVP)

- [ ] **Milestone 1: Backend Go Skeleton & Gemini BidiStream**
  - Inisialisasi Go module di `backend/`.
  - Implementasi koneksi WebSocket client ke Gemini Live BidiGenerateContent.
  - Setup handler WebSocket lokal untuk menerima pesan dari Nuxt.
- [ ] **Milestone 2: Nuxt Audio Pipeline**
  - Implementasi `AudioWorklet` untuk capture mikrofon (16kHz PCM Int16).
  - Implementasi `useAudioPlayer` untuk memutar chunk audio 24kHz PCM.
- [ ] **Milestone 3: End-to-End Voice Loop & Interruption**
  - Hubungkan audio recorder Nuxt $\rightarrow$ Go $\rightarrow$ Gemini.
  - Hubungkan respon Gemini $\rightarrow$ Go $\rightarrow$ Audio player Nuxt.
  - Verifikasi interupsi alami (bicara saat AI bicara).
- [ ] **Milestone 4: Minimal UI & Testing**
  - Tampilan tombol Call/Hangup, visualisasi level volume suara, status state.
  - Evaluasi stabilitas dan latensi.

