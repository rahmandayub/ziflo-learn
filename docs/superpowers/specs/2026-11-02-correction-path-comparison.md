# Correction path comparison: blocking vs NON_BLOCKING

**Date:** 2026-11-02
**Question:** can the grammar tool call be removed from Kai's voice critical path
without losing detection quality?

## 1. Does the model support it?

`gemini-3.8-live` **does** support it. From the official docs
(https://ai.google.dev/gemini-api/docs/live-api/tools and
.../live-api/capabilities, fetched 2026-11-02):

| Feature | Gemini 3.8 Live | 3.8 Extended Thinking | 3.1 Flash Live Preview |
|---|---|---|---|
| Asynchronous function calling (`behavior: NON_BLOCKING`) | **Supported (default)** | Supported (async only) | Not supported |
| Function scheduling (`SILENT`, `WHEN_IDLE`, `INTERRUPT`) | **Supported** | Not supported | Not supported |

Declaration: `{"name": "...", "behavior": "NON_BLOCKING"}`.
Response: `scheduling` is a **top-level field of FunctionResponse**, not nested
inside `response` — the SDK docs snippet nests it and that is silently ignored.
See `backend/internal/gemini/types.go` and the tests in `nonblocking_test.go`.

## 2. Measured latency (20 turns, real Gemini Live, real audio)

`backend/cmd/latencybench`, 16kHz speech ("Can I using a card"), manual VAD.

| Path | median | p95 | turns where Kai spoke | tool call rate |
|---|---|---|---|---|
| blocking | 1580ms | 3111ms | 12/12 | 12/12 |
| nonblocking | 834ms | 1044ms | 7/12 (5 silent) | 2/7 |

Non-blocking **does** unblock the voice path: audio arrives before the
correction frame (834ms vs 1378ms on the same turn). The target
(`median with-tool <= median without + 200ms`) is met on the turns that speak.

**But it breaks the product**: 1–2 of every 4 turns produced a correction and
*no speech at all*. Reproduced 3 times. Blocking mode never did this (0/6).

## 3. Detection quality (30 utterances: 20 with a known error, 10 correct)

`backend/cmd/correctionbench`, text turns, real model.

| Path | recall | false positives | report latency |
|---|---|---|---|
| blocking | 20/20 (100%) | 0/10 (0%) | median 626ms |
| nonblocking | 20/20 (100%) | 0/10 (0%) | median 623ms |

Detection quality is identical when the turn is answered. Non-blocking loses
turns, not accuracy.

## 4. Verdict

Path 1 is **not shippable as-is**. It meets the latency target but drops spoken
turns, which is worse than slow speech. Recommendation: keep `blocking` as the
default (it already is), leave the flag available for further work, and treat
the silent-turn defect as the blocker to investigate before reconsidering.

Path 2 (sidecar) was not built: path 1 cleared the recall bar, so the
"recall < 90%" trigger did not fire. The remaining reason to build it is the
silent-turn defect, which is a decision for the product owner.
