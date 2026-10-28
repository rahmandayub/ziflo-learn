# Product Requirements Document (PRD) — Ziflo

| Atribut         | Keterangan                                        |
| --------------- | ------------------------------------------------- |
| Nama Proyek     | Ziflo (Real-time AI Language Learning Companion)  |
| Status          | Draft / Active                                    |
| Penulis         | Pair Programming (User & Antigravity)             |
| Terakhir Diubah | 2026-10-29                                        |

## Daftar Isi

1. [Ringkasan Eksekutif & Visi](#1-ringkasan-eksekutif--visi)
2. [Target Pengguna & Pernyataan Masalah](#2-target-pengguna--pernyataan-masalah)
3. [Ruang Lingkup & Tahapan](#3-ruang-lingkup--tahapan-anti-drift-guardrails)
4. [Alur Pengguna (MVP)](#4-alur-pengguna-mvp)
5. [Persyaratan Non-Fungsional (NFR)](#5-persyaratan-non-fungsional-nfr)
6. [Dokumen Terkait](#6-dokumen-terkait)

---

## 1. Ringkasan Eksekutif & Visi

**Ziflo** adalah aplikasi belajar bahasa interaktif berbasis percakapan suara dua arah (*real-time bidirectional audio*) dengan latensi ultra-rendah dan kemampuan interupsi alami, yang didukung oleh **Gemini Live (Multimodal Live API)**.

Berbeda dengan metode belajar yang kaku berbasis latihan soal (*multiple-choice*) atau *chatbot turn-based* yang lambat, Ziflo menghadirkan pengalaman seperti menelepon tutor *native speaker* yang sabar, adaptif, dan responsif kapan saja.

### Filosofi Inti

- **Conversational Immersion First** — Kemampuan berbicara hanya dapat dilatih dengan berbicara langsung, bukan sekadar menghafal.
- **Low Latency & Natural Interruption** — Percakapan terasa nyata tanpa jeda hening yang canggung. Pengguna bebas memotong pembicaraan AI kapan saja.
- **Patience & Psychological Safety** — Menghilangkan kecemasan berbicara bahasa asing. AI tidak mempermalukan pengguna, melainkan memberikan dorongan positif.
- **Transparent Consent & BYOK (Bring Your Own Key)** — Menjaga kedaulatan data pengguna sekaligus menjaga operasional aplikasi tetap berkelanjutan (*zero API infrastructure cost*).

---

## 2. Target Pengguna & Pernyataan Masalah

### 2.1. Persona Target

| Persona | Deskripsi |
| ------- | --------- |
| **The Hesitant Intermediate (A2–B1)** | Memahami tata bahasa dan teks tertulis, tetapi kaku dan takut salah saat berbicara dengan orang asing. |
| **The Autonomous Learner** | Pelajar mandiri yang ingin melatih skenario spesifik (misalnya simulasi wawancara kerja, presentasi, atau traveling) secara intensif tanpa membayar tutor mahal per jam. |

### 2.2. Masalah yang Diselesaikan

- **Jeda respons AI yang kaku** — Chatbot audio tradisional membutuhkan 3–5 detik per giliran (STT → LLM → TTS). Gemini Live memangkas jeda ini menjadi < 800 ms.
- **Ketakutan berbicara** — Pengguna sering merasa minder saat berbicara dengan penutur asli manusia.
- **Biaya API tinggi** — Model audio streaming sangat boros token. Skema BYOK memindahkan biaya ke pengguna sekaligus memberi mereka kontrol penuh atas kunci API.

---

## 3. Ruang Lingkup & Tahapan (Anti-Drift Guardrails)

Untuk mencegah pelebaran ruang lingkup yang tidak terkendali, pengembangan dibagi menjadi tiga fase terukur:

```text
[Fase 1: MVP Inti] --> [Fase 2: BYOK & Auth] --> [Fase 3: Multimodal & Live HUD]
```

### 3.1. Fase 1 — MVP Core (Fokus Saat Ini)

| Prioritas | Fitur | Keterangan |
| --------- | ----- | ---------- |
| P0 | Voice Duplex Streaming | Pengguna berbicara via mikrofon dan mendengar balasan Gemini Live secara real-time. |
| P0 | Natural Interruption | Jika pengguna berbicara saat AI menjawab, audio AI langsung berhenti dan AI kembali mendengarkan. |
| P0 | Language Tutor Persona | AI berperan sebagai tutor bahasa yang ramah, ringkas (1–3 kalimat per respons agar pengguna lebih banyak bicara), dan sabar. |
| P0 | Minimalist Voice Call UI | Tombol Connect/Disconnect (Call/Hang Up), indikator status sesi (`idle`, `connecting`, `listening`, `speaking`), dan visualizer level volume sederhana. |
| P0 | Single-user `.env` Configuration | Kunci API Gemini disimpan di `.env` backend Go untuk percepatan pengembangan. |

### 3.2. Fase 2 — User Onboarding, Auth & BYOK (Berikutnya)

- **P1 – BYOK (Bring Your Own Key)** — Formulir input Google AI Studio API Key oleh pengguna.
- **P1 – Explicit Privacy & Data Consent** — Modal edukasi dan persetujuan bahwa tier gratis Google AI Studio memakai data percakapan untuk pelatihan model Google.
- **P1 – User Authentication** — Autentikasi sederhana (JWT/OAuth) untuk menyimpan profil dan preferensi bahasa pengguna.
- **P1 – Key Storage Security** — Penyimpanan API key di sisi klien (`localStorage`) atau terenkripsi AES-256 di database.

### 3.3. Fase 3 — Multimodal & Smart Learning HUD (Mendatang)

- **P2 – Live HUD via Tool Calling**
  - Gemini memanggil fungsi latar (`log_vocabulary`, `log_grammar_correction`) tanpa menghentikan audio.
  - Kartu catatan muncul otomatis di layar Nuxt.
- **P2 – Point & Speak (Vision Stream)** — Aliran frame kamera ke Gemini untuk menanyakan nama benda atau situasi di dunia nyata.
- **P2 – Scenario & Roleplay Selection** — Pilihan skenario (Job Interview, Coffee Shop, Airport, Free Talk) dengan target level CEFR (A1–C1).

---

## 4. Alur Pengguna (MVP)

1. Pengguna membuka aplikasi web Ziflo di browser.
2. Pengguna menekan tombol **"Mulai Belajar" (Start Call)**.
3. Browser meminta izin mikrofon → pengguna menyetujui.
4. Status berubah menjadi **"Menghubungkan…"** → **"Tersambung (Mendengarkan)"**.
5. AI menyapa pengguna dengan hangat dalam bahasa target.
6. Pengguna merespons → AI membalas langsung dengan intonasi natural.
7. Pengguna dapat memotong pembicaraan AI kapan saja.
8. Pengguna menekan tombol **"Selesai" (End Call)** untuk mengakhiri sesi.

---

## 5. Persyaratan Non-Fungsional (NFR)

| ID | Kategori | Persyaratan |
| -- | -------- | ----------- |
| NFR-1 | Latensi Audio | Waktu dari pengguna selesai berbicara hingga chunk audio AI pertama berbunyi di browser maksimal ≤ 1000 ms (target ideal ≤ 600 ms). |
| NFR-2 | Stabilitas Audio | Audio masuk dan keluar tidak mengalami *clipping*, *choppiness*, atau *pitch distortion*. |
| NFR-3 | Ketahanan (Resilience) | WebSocket harus mendeteksi *disconnect* dan menampilkan indikasi visual yang jelas kepada pengguna (tidak berhenti diam tanpa status). |
| NFR-4 | Kompatibilitas Platform | Berjalan lancar di browser modern (Chrome, Edge, Firefox, Safari desktop & mobile). |

---

## 6. Dokumen Terkait

- `docs/SPEC.md` — Spesifikasi teknis arsitektur, audio pipeline, dan protokol WebSocket.
- `backend/.env.example` — Contoh konfigurasi environment backend Go.
