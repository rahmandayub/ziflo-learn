# Ziflo

Ziflo is an English-speaking-practice app built around a live voice conversation with Kai, an AI tutor. The frontend is Nuxt/Vue, the backend is Go, and they talk over a single WebSocket that proxies one bidirectional Gemini Live session.

## Single model

Ziflo uses exactly one model: `gemini-3.8-live` over one bidirectional Live streaming session. There is no second model, no REST text-model call, and no secondary grammar service. Grammar correction happens only through the `report_learning_feedback` tool call inside the Live session.

## Correction path

- Default is `blocking`: the grammar tool call blocks Kai's reply (original behaviour).
- Opt in with `ZIFLO_CORRECTION_MODE=nonblocking`: the same tool declared `NON_BLOCKING` with `SILENT` scheduling, plus a speak-first system instruction so Kai speaks before the correction is produced. Default stays `blocking` unless explicitly opted in.

A "sidecar" second-model experiment was prototyped and rejected by product constraint (single model only); see `docs/superpowers/specs/2026-11-02-correction-path-comparison.md`.

## Run

```bash
# Backend (needs GEMINI_API_KEY in backend/.env; see backend/.env.example)
cd backend && go run ./cmd/server

# Frontend
npm run dev
```

## Tests

```bash
cd backend && go test ./...
node --test tests/
```

`nuxt build` (via `npm run build`) is the production frontend build.

## Benchmark fixtures

Audio benchmark fixtures are generated, not committed:

```bash
tools/correction-bench/generate.sh
cd backend
go run ./cmd/correctionbench -mode blocking
go run ./cmd/correctionbench -mode nonblocking
```

See `tools/correction-bench/README.md` and `tools/latency-bench/README.md`.
