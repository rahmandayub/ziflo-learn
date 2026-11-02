# Latency benchmark (audio matrix bench)

Measures the latency a learner actually feels: from the end of the user's turn
to the first audio byte from Kai, against the real Gemini Live API.

It drives the real session over a real WebSocket, exactly as the browser does
(`turn_start` -> PCM chunks -> `turn_complete`), so the number it reports is
the one the learner feels. Two conditions are compared:

	normal  - the tool call is acknowledged immediately (production behaviour)
	slow    - the tool acknowledgement is delayed, modelling a slow tool

The point of the comparison is that correction delivery must not sit on the
audio path: if it does, the slow condition drags the latency with it.

## Matrix mode

Turns cycle the deterministic TTS corpus in
`../tools/correction-bench/audio` (20 error + 10 correct sentences,
synthesised by `generate.sh` from `manifest.json`), so every comparison
speaks the same sentences the same way.

```bash
cd backend
# Nonblocking: the speak-first SILENT contract (the only nonblocking path;
# a scheduling knob is deliberately not offered — WHEN_IDLE wedged the
# session and SILENT-without-speech-first muted every turn).
go run ./cmd/latencybench -turns 30 -manifest ../tools/correction-bench/audio/manifest.json \
  -mode nonblocking -label nonblocking
# Reference: blocking default
go run ./cmd/latencybench -turns 30 -manifest ../tools/correction-bench/audio/manifest.json \
  -mode blocking -label ref-blocking
```

Every run reports: spoke %, silent-turn count, median/p95 first-audio latency
(silent turns counted at the per-turn timeout, never dropped), with-tool vs
without-tool medians, tool-call rate, recall, false positives and read-aloud
count. The backend also emits one `turn.timeline` line per turn (ids,
timings, token counts and booleans only — never content) and a
`turn.completed_without_audio` Warn line per silent turn.

## TPM-aware pacing

The provider limits tokens per minute, not calls. Every turn spends an
estimated token cost before starting (and before each retry) against a
rolling minute budget (`-tpm-budget`, default 15000; `-tpm-per-turn`,
default 4000). The estimates are conservative ceilings: a Live turn is
dominated by context re-billing, so late-session turns cost far more than
their own seconds of audio. On a server error the turn waits 60s and retries
once; the sample size stays fixed (retries overwrite, never append).

## Reading the output

`first_audio` is the number to watch. `tool_call` is when the correction frame
reached the browser. Turns with no tool call are the natural baseline: they are
the latency of the model alone.

The benchmark adds no production behaviour: the delay seam
(`SetToolResponseDelay`) is zero unless `-delay` is passed.
