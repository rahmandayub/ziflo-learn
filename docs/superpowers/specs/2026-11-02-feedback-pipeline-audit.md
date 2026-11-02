# Feedback pipeline: where the time goes and why it stays one model

**Date:** 2026-11-02
**Scope:** the grammar/enhancement path only. Mic, VAD and barge-in are out of scope.

## 1. Current shape (verified)

```
browser mic ──PCM──► Go backend ──PCM──► Gemini Live (one session)
                                            │
                        ┌───────────────────┴────────────────────┐
                        │ modelTurn audio  → browser (Kai speaks)│
                        │ toolCall: report_learning_feedback     │
                        │   → Go parses → FilterCorrections      │
                        │   → learning_feedback frame → panel    │
                        └────────────────────────────────────────┘
```

One model, one socket, one tool call per turn. There is no REST text model and
no secondary grammar service (`README.md`, `backend/internal/gemini/client.go`).

## 2. Where the latency comes from

Measured with the eval harness (text turns, 68 items):

| Stage | v1 median | v2 median | Notes |
|---|---|---|---|
| learner utterance → tool call | 1530 ms | 1741 ms (final run) | includes the model's reasoning over the prompt |
| tool call → panel | ~0 ms | ~0 ms | in-process; the frame is already parsed |

v2's prompt is longer (taxonomy + enhancement rules + L1 guidance), so the
model spends more tokens before the tool call. This is the **quality/latency
trade-off** and it is the main risk of the change.

### The blocking problem (unchanged, and the real latency story)

In the default `blocking` mode the tool call is declared `BLOCKING`, so Kai's
first audio waits for the feedback call to finish. That is why v1's
`1530 ms` is the *learner-visible* number, not just a correction number.

`docs/superpowers/specs/2026-11-02-correction-path-comparison.md` measured the
fix: `NON_BLOCKING` + `SILENT` scheduling drops first-audio to **834 ms
median** — but produced silent turns in 5 of 12 probes. It is behind
`ZIFLO_CORRECTION_MODE=nonblocking` and is **not** the default.

**Recommendation:** do not switch the default until the silent-turn defect is
fixed. v2 does not change this trade-off; it is orthogonal.

## 3. Why not a second model

A sidecar (fast model speaks, strong model corrects) is the obvious way to get
both low latency and high quality. It was prototyped and rejected on product
grounds: the product constraint is **one model**. This is recorded in
`README.md` and the correction-path spec.

Consequences for this audit:

- The enhancement layer must ride inside the existing tool call. That is why
  it is a **schema + prompt** change, not a new service.
- Any recommendation that adds a second call must be flagged as needing a
  product decision, not slipped in as an implementation detail.

If the constraint is ever lifted, the natural split is:

| Step | Model | Why |
|---|---|---|
| Conversation reply | Live (audio) | must be low latency and voiced |
| Correction | Live tool call | already there, no extra hop |
| Enhancement | cheaper text model, async | not on the audio path; can take 1–2 s |

Expected cost at 30 turns/session: the Live session dominates; a text-model
enhancement pass adds roughly one short prompt per turn (≈300–600 tokens in,
≈200 out), i.e. cents per session, not dollars.

## 4. Caching and fallbacks

- **Prompt caching.** The system prompt is identical across turns of a session
  (`BuildSystemPrompt` is called once at setup), so the provider can cache it.
  v2 makes that prompt longer, which makes caching *more* valuable, not less.
- **Fallbacks.** `GenerateFallbackSuggestions` already supplies level-based
  scaffolding when the model returns none. It is **not currently wired** into
  the live path (only tested). Wiring it is a cheap safety net for the
  suggestion-coverage regression seen in the first v2 run.
- **Degradation.** If the model omits the enhancement fields (or an old server
  sends v1), `parseEnhancement` returns `undefined` and the panel renders
  exactly as before. This is verified by
  `tests/feedback-enhancement-v2.test.mjs`.

## 5. Streaming

The feedback frame is already delivered asynchronously and turn-addressed
(`dispatchLearningFeedback` → `handleLearningFeedbackForTurn`, stamped with
`turn_id`). A correction that lands after Kai has spoken still attaches to the
right bubble. **No streaming change is needed for v2** — the payload simply
carries more fields.

## 6. Voice-specific notes

- **STT.** Input transcription *does* arrive on audio turns (verified live:
  fixture "I am agree with you." → `inputTranscription: "I am agree with you."`).
  The comment in `client.go` claiming `inputAudioTranscription` is unsupported
  on `gemini-3.8-live v1alpha` is stale for the transcription *stream* the
  server sends unsolicited; it is accurate only about the setup flag.
- **Punctuation/casing.** The prompt correctly says not to correct them for
  speech. Keep that.
- **Pronunciation.** Not available from the current pipeline. The tool schema
  has no pronunciation field and no audio features are passed to the feedback
  step. Adding pronunciation feedback would need a second signal (e.g. the
  provider's own ASR confidence), which the Live API does not expose per word
  here. Treat as out of scope.
