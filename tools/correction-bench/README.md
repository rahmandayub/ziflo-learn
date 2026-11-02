# Audio correction benchmark

Measures detection quality per correction path over REAL AUDIO: the 30
deterministic TTS fixtures in `audio/` (20 sentences with a known grammar
error, 10 correct), synthesised by `generate.sh` from `manifest.json`.

This is the direct-dial cross-check for the session-path matrix bench
(`backend/cmd/latencybench`): it bypasses the session and speaks to the Live
API directly, so a recall gap here means the model did not hear the error,
while a gap only in the session bench means the product path lost it.

```bash
# First, generate the fixtures (PCM files are gitignored and not committed):
tools/correction-bench/generate.sh
cd backend
go run ./cmd/correctionbench -mode blocking
go run ./cmd/correctionbench -mode nonblocking
```

`nonblocking` is the speak-first SILENT contract (as in the product). There
is no scheduling flag: WHEN_IDLE wedged the session in measurement and is not
offered anywhere.

Reports: spoke %, silent turns, first-audio median/p95 (silent counted at the
timeout), with-tool vs without-tool medians, tool-call rate, recall, false
positives, read-aloud count.

## Regenerating fixtures

```bash
tools/correction-bench/generate.sh
```

Pinned voice (`espeak-ng -v en -s 150`) resampled to 16kHz mono s16le. Do not
hand-edit the PCM files: edit the manifest text and regenerate.
