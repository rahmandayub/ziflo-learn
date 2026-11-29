# Product Requirements Document (PRD) — Ziflo

| Attribute    | Description                                        |
| ------------ | -------------------------------------------------- |
| Project Name | Ziflo (Real-time AI Language Learning Companion)   |
| Status       | Draft / Active                                     |
| Author       | Pair Programming (User & Antigravity)              |
| Last Updated | 2026-11-17                                         |

## Table of Contents

1. [Executive Summary & Vision](#1-executive-summary--vision)
2. [Target Users & Problem Statement](#2-target-users--problem-statement)
3. [Scope & Phases](#3-scope--phases-anti-drift-guardrails)
4. [User Flow (MVP)](#4-user-flow-mvp)
5. [Non-Functional Requirements (NFR)](#5-non-functional-requirements-nfr)
6. [Related Documents](#6-related-documents)

---

## 1. Executive Summary & Vision

**Ziflo** is an interactive voice-based language learning app built on real-time two-way conversation (*real-time bidirectional audio*) with ultra-low latency and natural interruption support, powered by **Gemini Live (Multimodal Live API)**.

Unlike rigid learning methods based on practice questions (*multiple-choice*) or slow turn-based chatbots, Ziflo feels like calling a patient, adaptive, and responsive *native speaker* tutor anytime.

### Core Philosophy

- **Conversational Immersion First** — Speaking skills can only be trained by speaking directly, not by memorization alone.
- **Low Latency & Natural Interruption** — Conversations feel real with no awkward silent gaps. Users are free to interrupt the AI anytime.
- **Patience & Psychological Safety** — Removes the anxiety of speaking a foreign language. The AI never shames users and instead gives positive encouragement.
- **Transparent Consent & BYOK (Bring Your Own Key)** — Preserves user data sovereignty while keeping application operations sustainable (*zero API infrastructure cost*).

---

## 2. Target Users & Problem Statement

### 2.1. Target Personas

| Persona | Description |
| ------- | ----------- |
| **The Hesitant Intermediate (A2–B1)** | Understands grammar and written text but feels stiff and afraid of making mistakes when speaking with strangers. |
| **The Autonomous Learner** | Independent learner who wants to intensively practice specific scenarios (e.g. job interview simulations, presentations, or traveling) without paying an expensive hourly tutor. |

### 2.2. Problems Solved

- **Rigid AI response gaps** — Traditional audio chatbots take 3–5 seconds per turn (STT → LLM → TTS). Gemini Live cuts this gap to < 800 ms.
- **Fear of speaking** — Users often feel insecure speaking with human native speakers.
- **High API costs** — Streaming audio models are very token-hungry. The BYOK scheme shifts costs to users while giving them full control over their API keys.

---

## 3. Scope & Phases (Anti-Drift Guardrails)

To prevent uncontrolled scope creep, development is split into three measured phases:

```text
[Phase 1: Core MVP] --> [Phase 2: BYOK & Auth] --> [Phase 3: Multimodal & Live HUD]
```

### 3.1. Phase 1 — Core MVP (Current Focus)

| Priority | Feature | Description |
| -------- | ------- | ----------- |
| P0 | Voice Duplex Streaming | Users speak via microphone and hear Gemini Live replies in real time. |
| P0 | Natural Interruption | When users speak while the AI answers, AI audio stops immediately and the AI goes back to listening. |
| P0 | Language Tutor Persona | AI acts as a friendly tutor that is concise (1–3 sentences per response so users speak more) and patient. |
| P0 | Minimalist Voice Call UI | Connect/Disconnect buttons (Call/Hang Up), session status indicators (`idle`, `connecting`, `listening`, `speaking`), and a simple volume-level visualizer. |
| P0 | Single-user `.env` Configuration | Gemini API key stored in the Go backend `.env` for faster development. |

### 3.2. Phase 2 — User Onboarding, Auth & BYOK (In progress)

> Status: authentication, sessions, Postgres persistence **and BYOK** are
> **done**. The privacy/consent modal remains deferred.

- **P1 – BYOK (Bring Your Own Key)** — ✅ Done. Settings form for the user's Google AI Studio key; the call is refused (`key_required`) until one is stored, and a provider-rejected key renders `upstream_invalid_key`. Pure BYOK: deployed instances refuse a platform key.
- **P1 – Explicit Privacy & Data Consent** — ⬜ Deferred. Education modal and consent notice that the free Google AI Studio tier uses conversation data to train Google models.
- **P1 – User Authentication** — ✅ Done. Email+password and optional Google OAuth, cookie-backed sessions in Postgres (`__Host-ziflo_session` in production), per-user preferences and corrections, account deletion, and mandatory login before a call.
- **P1 – Key Storage Security** — ✅ Done. AES-256-GCM at rest in Postgres (`user_api_keys`), KEK from `ZIFLO_KEY_ENCRYPTION_KEY`, user id as AEAD associated data, `last4` for display only. The localStorage option is dropped: `docs/SPEC.md:35` forbids the key ever reaching the browser. See `docs/superpowers/specs/2026-11-18-byok-staging-design.md`.

### 3.3. Phase 3 — Multimodal & Smart Learning HUD (Future)

- **P2 – Live HUD via Tool Calling**
  - Gemini calls background functions (`log_vocabulary`, `log_grammar_correction`) without stopping audio.
  - Cards appear automatically on the Nuxt screen.
- **P2 – Point & Speak (Vision Stream)** — Camera frame streaming to Gemini to ask for names of objects or real-world situations.
- **P2 – Scenario & Roleplay Selection** — Scenario choices (Job Interview, Coffee Shop, Airport, Free Talk) with CEFR target levels (A1–C1).

---

## 4. User Flow (MVP)

1. Users open the Ziflo web app in a browser.
2. Users press the **"Start Learning" (Start Call)** button.
3. The browser requests microphone permission → users grant it.
4. Status changes to **"Connecting…"** → **"Connected (Listening)"**.
5. The AI greets users warmly in the target language.
6. Users respond → the AI replies immediately with natural intonation.
7. Users can interrupt the AI anytime.
8. Users press the **"Done" (End Call)** button to end the session.

---

## 5. Non-Functional Requirements (NFR)

| ID | Category | Requirement |
| -- | -------- | ----------- |
| NFR-1 | Audio Latency | Time from user finishing speech until the first AI audio chunk plays in the browser must be ≤ 1000 ms (ideal target ≤ 600 ms). |
| NFR-2 | Audio Stability | Inbound and outbound audio must not suffer *clipping*, *choppiness*, or *pitch distortion*. |
| NFR-3 | Resilience | WebSocket must detect *disconnects* and show a clear visual indicator to users (never stall silently with no status). |
| NFR-4 | Platform Compatibility | Runs smoothly on modern browsers (Chrome, Edge, Firefox, Safari desktop & mobile). |

---

## 6. Related Documents

- `docs/SPEC.md` — Technical specification for architecture, audio pipeline, and WebSocket protocol.
- `backend/.env.example` — Example Go backend environment configuration.
