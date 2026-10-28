# Product Requirements Document (PRD)
**Project Name:** Innatul (Real-time AI Language Learning Companion)  
**Status:** Draft / Active  
**Author:** Pair Programming (User & Antigravity)  
**Last Updated:** 2026-10-29  

---

## 1. Executive Summary & Vision

**Innatul** adalah aplikasi belajar bahasa interaktif berbasis percakapan suara dua arah (*real-time bidirectional audio*) dengan latensi ultra-rendah dan kemampuan interupsi alami, didukung oleh **Gemini Live (Multimodal Live API)**. 

Alih-alih metode belajar berbasis latihan soal kaku (*multiple-choice*) atau *turn-based chatbot* yang lambat, Innatul memberikan pengalaman seperti menelepon tutor *native speaker* yang sabar, adaptif, dan responsif kapan saja.

### Core Philosophy
* **Conversational Immersion First**: Kemampuan berbicara hanya bisa dilatih dengan berbicara langsung, bukan sekadar menghafal.
* **Low Latency & Natural Interruption**: Percakapan terasa nyata tanpa jeda hening yang canggung. Pengguna bebas memotong pembicaraan AI kapan saja.
* **Patience & Psychological Safety**: Menghilangkan kecemasan berbicara bahasa asing. AI tidak mempermalukan pengguna, melainkan memberi dorongan positif.
* **Transparent Consent & BYOK (Bring Your Own Key)**: Menjaga kedaulatan data pengguna dan menjaga operasional aplikasi tetap berkelanjutan (*zero API infrastructure cost*).

---

## 2. Target Audience & Problem Statement

### Target Personas
1. **The Hesitant Intermediate (A2 - B1)**: Mengerti grammar dan teks tertulis, tetapi lidah kaku dan takut salah saat harus berbicara dengan orang asing.
2. **The Autonomous Learner**: Pelajar mandiri yang ingin melatih skenario spesifik (misal: simulasi interview kerja, presentasi, atau traveling) secara intensif tanpa membayar tutor mahal per jam.

### Problems Solved
* **Jeda Respon AI yang Kaku**: Chatbot audio tradisional membutuhkan 3–5 detik per giliran (STT $\rightarrow$ LLM $\rightarrow$ TTS). Gemini Live memotong jeda ini menjadi < 800ms.
* **Ketakutan Berbicara**: Pengguna sering merasa minder jika berbicara dengan penutur asli manusia.
* **Biaya API Tinggi**: Model audio streaming sangat memakan token. Model BYOK memecahkan masalah biaya bagi pemilik aplikasi sekaligus memberi kontrol penuh ke pengguna.

---

## 3. Scope & Phasing (Anti-Drift Guardrails)

Untuk mencegah ruang lingkup melebar tidak terkendali, pengembangan dibagi menjadi 3 fase terukur:

```
[ Fase 1: MVP Inti ] ──> [ Fase 2: BYOK & Auth ] ──> [ Fase 3: Multimodal & Live HUD ]
```

### Phase 1: MVP Core (Fokus Saat Ini)
* **P0 - Voice Duplex Streaming**: Pengguna dapat berbicara lewat mikrofon dan mendengar suara balasan Gemini Live secara real-time.
* **P0 - Natural Interruption**: Jika pengguna berbicara saat AI sedang membalas, audio AI langsung berhenti dan AI mendengarkan pengguna.
* **P0 - Language Tutor Persona**: AI diprogram memiliki persona guru bahasa yang ramah, ringkas (1–3 kalimat per respon agar pengguna lebih banyak bicara), dan sabar.
* **P0 - Minimalist Voice Call UI**:
  * Tombol Connect / Disconnect (Call / Hang up).
  * Indikator status sesi: `Idle`, `Connecting`, `Connected (Listening)`, `Speaking`.
  * Visualizer audio sederhana (volume level).
* **P0 - Single-user .env Configuration**: Kunci API Gemini disimpan di `.env` backend Go untuk percepatan pengembangan.

### Phase 2: User Onboarding, Auth & BYOK (Next)
* **P1 - BYOK (Bring Your Own Key)**: Form input Google AI Studio API Key oleh pengguna.
* **P1 - Explicit Privacy & Data Consent**: Modal edukasi dan persetujuan bahwa tier gratis Google AI Studio menggunakan data percakapan untuk pelatihan model Google.
* **P1 - User Authentication**: Auth sederhana (JWT / OAuth) untuk menyimpan profil dan preferensi bahasa pengguna.
* **P1 - Key Storage Security**: Penyimpanan API key di sisi client (localStorage) atau terenkripsi AES-256 di database.

### Phase 3: Multimodal & Smart Learning HUD (Future)
* **P2 - Live HUD (Heads-Up Display) via Tool Calling**:
  * Gemini memanggil fungsi background (`log_vocabulary`, `log_grammar_correction`) tanpa menghentikan suara.
  * Kartu catatan muncul otomatis di layar Nuxt.
* **P2 - Point & Speak (Vision Stream)**: Kamera stream frame ke Gemini untuk menanyakan nama benda atau situasi di dunia nyata.
* **P2 - Scenario & Roleplay Selection**: Pilihan skenario (Job Interview, Coffee Shop, Airport, Free Talk) dengan target level CEFR (A1 - C1).

---

## 4. User Journey (MVP)

1. Pengguna membuka web app Innatul di browser.
2. Pengguna menekan tombol **"Mulai Belajar" (Start Call)**.
3. Browser meminta izin mikrofon $\rightarrow$ Pengguna menyetujui.
4. Status berubah menjadi **"Menghubungkan..."** $\rightarrow$ **"Tersambung (Mendengarkan)"**.
5. AI menyapa pengguna dengan hangat dalam bahasa target.
6. Pengguna merespons $\rightarrow$ AI membalas langsung dengan intonasi natural.
7. Pengguna dapat memotong pembicaraan AI kapan saja.
8. Pengguna menekan **"Selesai" (End Call)** untuk mengakhiri sesi.

---

## 5. Non-Functional Requirements (NFR)

1. **Latensi Audio**: Waktu dari saat pengguna selesai berbicara hingga chunk audio AI pertama berbunyi di browser maksimal $\le 1000\text{ ms}$ (target ideal $\le 600\text{ ms}$).
2. **Stabilitas Audio**: Audio masuk dan keluar tidak mengalami *clipping*, *choppiness*, atau *pitch-distortion*.
3. **Resilience**: WebSocket harus mendeteksi *disconnect* dan memberikan indikasi visual yang jelas ke pengguna (bukan freeze hening).
4. **Platform Compatibility**: Berjalan lancar di browser modern (Chrome, Edge, Firefox, Safari desktop & mobile).

