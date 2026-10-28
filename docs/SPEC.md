# Technical Specification (SPEC) — Ziflo

| Atribut         | Keterangan                       |
| --------------- | -------------------------------- |
| Nama Proyek     | Ziflo                            |
| Status          | Draft / Active                   |
| Terakhir Diubah | 2026-10-29                       |
| Dokumen Induk   | `docs/PRD.md`                    |

## Daftar Isi

1. [Gambaran Arsitektur Sistem](#1-gambaran-arsitektur-sistem)
2. [Tech Stack & Struktur Direktori](#2-tech-stack--struktur-direktori)
3. [Spesifikasi Audio Pipeline](#3-spesifikasi-audio-pipeline)
4. [Protokol Komunikasi (Nuxt ↔ Go Backend)](#4-protokol-komunikasi-nuxt--go-backend)
5. [Protokol Backend ke Gemini Live API](#5-protokol-backend-ke-gemini-live-api)
6. [State Machine Klien](#6-state-machine-klien)
7. [Milestone Pengembangan (Fase 1 MVP)](#7-milestone-pengembangan-fase-1-mvp)

---

## 1. Gambaran Arsitektur Sistem

Sistem mengadopsi arsitektur **Hub-and-Spoke WebSocket Proxy**, di mana backend Go menjadi jembatan antara klien browser (Nuxt) dan Google Gemini Live API.

```text
+------------------+   Internal WebSocket   +------------------+   Google WebSocket   +------------------------+
|  Nuxt 4 Client   | <=====================> |    Go Backend    | <===================> |    Gemini Live API     |
| (Web Audio / UI) |   (JSON / Raw PCM)     | (Goroutine Proxy) |  (Protobuf / JSON)   | (BidiGenerateContent WS) |
+------------------+                        +------------------+                      +------------------------+
```

### 1.1. Justifikasi Arsitektur Proxy (Go Backend)

1. **Keamanan API Key** — API key (baik dari `.env` maupun skema BYOK pengguna) tidak terekspos di sisi browser.
2. **Ekstensibilitas** — Penanganan *tool calling* (misalnya menyimpan kosakata ke DB, analitik sesi, evaluasi akhir) dapat diproses di Go tanpa membebani klien.
3. **Efisiensi streaming** — Go memakai `goroutine` dan `channel` untuk mengalirkan paket audio biner secara paralel dengan konsumsi memori dan latensi minimal.

---

## 2. Tech Stack & Struktur Direktori

### 2.1. Tech Stack

| Lapisan | Teknologi |
| ------- | --------- |
| Frontend | Nuxt 4 (Vue 3.5, TypeScript, Vite) |
| Audio | Web Audio API (`AudioContext`, `AudioWorkletNode`) |
| Styling | Tailwind CSS / Nuxt UI |
| Backend | Go 1.27+ |
| WebSocket | `coder/websocket` (alternatif: `gorilla/websocket`) |
| Model AI | `gemini-3.8-live` (Multimodal Live API Endpoint) |

### 2.2. Struktur Direktori

```text
ziflo/
├── docs/
│   ├── PRD.md
│   └── SPEC.md
├── app/                          # Nuxt Frontend
│   ├── app.vue
│   ├── components/
│   │   ├── CallInterface.vue     # UI kontrol & visualizer
│   │   └── StatusIndicator.vue   # Status (idle, listening, speaking)
│   └── composables/
│       ├── useAudioRecorder.ts   # Perekam mic via AudioWorklet (PCM 16 kHz mono)
│       ├── useAudioPlayer.ts     # Antrean pemutar audio (PCM 24 kHz)
│       └── useLiveSession.ts     # State machine & WebSocket client
├── public/
│   └── audio-processor.js        # AudioWorkletProcessor script
├── backend/                      # Go Backend Server
│   ├── cmd/
│   │   ├── server/
│   │   │   └── main.go           # Entry point HTTP & WebSocket server
│   │   └── diagnose/
│   │       └── main.go           # Utilitas diagnostik koneksi Gemini
│   ├── internal/
│   │   ├── config/               # Loader environment / flags
│   │   ├── gemini/               # Klien WebSocket ke Gemini Live API
│   │   │   ├── client.go
│   │   │   └── types.go          # Struct request/response Gemini
│   │   └── session/              # Handler sesi & relay proxy
│   │       └── session.go
│   ├── .env.example
│   ├── go.mod
│   └── go.sum
├── nuxt.config.ts
└── package.json
```

---

## 3. Spesifikasi Audio Pipeline

Format audio harus disesuaikan secara presisi dengan kebutuhan Gemini Live API.

### 3.1. Audio Input (Mikrofon → Go → Gemini)

| Parameter | Nilai |
| --------- | ----- |
| Format | Linear PCM (16-bit signed integer, Little-Endian) |
| Sample Rate | 16.000 Hz (16 kHz) |
| Kanal | 1 (Mono) |
| Interval Chunk | Setiap ~100–200 ms (sekitar 1.600–3.200 sampel per paket) |
| MIME Type ke Gemini | `audio/pcm;rate=16000` |

### 3.2. Audio Output (Gemini → Go → Browser)

| Parameter | Nilai |
| --------- | ----- |
| Format | Linear PCM (16-bit signed integer, Little-Endian) |
| Sample Rate | 24.000 Hz (24 kHz) |
| Kanal | 1 (Mono) |

**Strategi playback:**

- Menggunakan `AudioContext` dengan antrean buffer playback.
- Setiap chunk biner PCM 24 kHz dikonversi ke `Float32Array` dan dijadwalkan berurutan (`startTime = Math.max(audioCtx.currentTime, nextStartTime)`).

**Penanganan interupsi:**

- Jika server mengirim event `interrupted` atau pengguna mulai berbicara lagi, buffer antrean yang belum diputar langsung di-`stop()` dan direset ke nol agar suara AI tidak menumpuk.

---

## 4. Protokol Komunikasi (Nuxt ↔ Go Backend)

Komunikasi antara Nuxt dan Go memakai satu koneksi WebSocket pada endpoint:

```text
ws://localhost:8080/ws/live
```

### 4.1. Pesan Client → Server

#### 4.1.1. Setup Session (`setup`)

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

#### 4.1.2. Real-time Audio Chunk (Binary / Base64)

Audio mic dikirim sebagai pesan WebSocket biner (*binary frame*) berisi byte mentah Int16 PCM. Alternatif JSON tersedia bila biner tidak memungkinkan:

```json
{
  "type": "audio_chunk",
  "data": "<base64_pcm_bytes>"
}
```

> Catatan: pengiriman *binary frame* langsung direkomendasikan untuk menghindari overhead Base64.

#### 4.1.3. Sinyal Turn Complete (`turn_complete`)

Dikirim saat pengguna melepas tombol Push-to-Talk (atau saat VAD klien mendeteksi hening):

```json
{
  "type": "turn_complete"
}
```

Backend Go meneruskan pesan ini ke Gemini Live API sebagai `realtimeInput: { audioStreamEnd: true }` untuk memicu respons AI seketika tanpa menunggu jeda VAD.

### 4.2. Pesan Server → Client

#### 4.2.1. Perubahan Status Sesi

```json
{
  "type": "status",
  "status": "ready | listening | speaking | error",
  "message": "Optional descriptive text"
}
```

#### 4.2.2. Chunk Audio Output

```json
{
  "type": "audio",
  "data": "<base64_pcm_24k_bytes>"
}
```

#### 4.2.3. Sinyal Interupsi

```json
{
  "type": "interrupted"
}
```

**Aksi klien:** hentikan semua audio yang sedang diputar di browser seketika.

---

## 5. Protokol Backend ke Gemini Live API

Backend Go terhubung ke URL:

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

### 5.3. Menerima Server Content (Gemini → Go)

Respons Gemini mengandung:

- `serverContent.modelTurn.parts[].inlineData` — data audio PCM 24 kHz (Base64).
- `serverContent.interrupted` — boolean (`true` jika pengguna menyela AI).
- `serverContent.turnComplete` — boolean (`true` jika satu giliran respons selesai).

---

## 6. State Machine Klien

Sesi di sisi Nuxt diatur dengan state machine berikut:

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

| State | Arti |
| ----- | ---- |
| `IDLE` | Belum ada sesi aktif. |
| `INITIALIZING` | Meminta izin mic dan membuka WebSocket. |
| `READY / LISTENING` | Terhubung, siap menerima input suara pengguna. |
| `SPEAKING` | AI sedang menjawab via audio. |
| `ERROR` | Izin mic ditolak atau WebSocket gagal. |

---

## 7. Milestone Pengembangan (Fase 1 MVP)

- [x] **Milestone 1 — Backend Go Skeleton & Gemini BidiStream**
  - Inisialisasi Go module di `backend/`.
  - Implementasi koneksi WebSocket client ke Gemini Live `BidiGenerateContent`.
  - Setup handler WebSocket lokal untuk menerima pesan dari Nuxt.
- [x] **Milestone 2 — Nuxt Audio Pipeline**
  - Implementasi `AudioWorklet` untuk capture mikrofon (PCM 16 kHz Int16).
  - Implementasi `useAudioPlayer` untuk memutar chunk audio PCM 24 kHz.
- [x] **Milestone 3 — End-to-End Voice Loop & Interruption**
  - Menghubungkan audio recorder Nuxt → Go → Gemini.
  - Menghubungkan respons Gemini → Go → audio player Nuxt.
  - Verifikasi interupsi alami (berbicara saat AI berbicara).
- [x] **Milestone 4 — Minimal UI & Testing**
  - Tombol Call/Hang Up, visualisasi level volume, dan indikator status.
  - Evaluasi stabilitas dan latensi.
