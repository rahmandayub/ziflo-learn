# Ziflo

Ziflo is an English-speaking-practice app built around a live voice conversation with Kai, an AI tutor. The frontend is Nuxt/Vue, the backend is Go, and they talk over a single WebSocket that proxies one bidirectional Gemini Live session.

## Bring your own key (BYOK)

Every call uses **the signed-in user's own Gemini API key**. The server keeps no
platform key: a deployed instance refuses to start if `GEMINI_API_KEY` is set.

- The key is entered in **Settings → Gemini API key**, sent once over the
  authenticated session, and sealed with **AES-256-GCM** before it reaches
  Postgres (`user_api_keys`). No endpoint returns it — only `has_key` and the
  last four characters.
- A call without a stored key is refused with `key_required` **before** any
  quota is charged.
- A key that the provider rejects surfaces as `upstream_invalid_key` on the
  first call, so the learner gets actionable copy instead of a generic outage.

`make keygen` mints the key-encryption key (`ZIFLO_KEY_ENCRYPTION_KEY`). Losing
it makes stored keys unreadable; users must re-enter them.

## Single model

Ziflo uses exactly one model: `gemini-3.8-live` over one bidirectional Live streaming session. There is no second model, no REST text-model call, and no secondary grammar service. Grammar correction happens only through the `report_learning_feedback` tool call inside the Live session.

## Correction path

- Default is `blocking`: the grammar tool call blocks Kai's reply (original behaviour).
- Opt in with `ZIFLO_CORRECTION_MODE=nonblocking`: the same tool declared `NON_BLOCKING` with `SILENT` scheduling, plus a speak-first system instruction so Kai speaks before the correction is produced. Default stays `blocking` unless explicitly opted in.

A "sidecar" second-model experiment was prototyped and rejected by product constraint (single model only); see `docs/superpowers/specs/2026-11-02-correction-path-comparison.md`.

## Run

Login is mandatory: a call cannot start without an authenticated session cookie.
The backend needs Postgres in `backend/.env` (copy from `backend/.env.example`).
Local development may set `GEMINI_API_KEY` as a convenience fallback; deployed
instances use BYOK only and refuse a platform key.

```bash
cp backend/.env.example backend/.env   # set ZIFLO_SEED_PASSWORD (+ optional GEMINI_API_KEY)
make db-up                             # start dev Postgres (docker compose) and wait for readiness
make db-migrate                        # apply backend/migrations/*.sql to the dev DB
make seed                              # create dev users (needs ZIFLO_SEED_PASSWORD; refuses CI)
make dev                               # backend (:8080) + frontend (:3000)
```

`make db-migrate` is a dev convenience; the Go server also applies migrations
at startup. Migrations are in `backend/migrations/`.

### Auth/session environment variables

Beyond the BYOK variables above, the auth/session layer adds (all documented in
`backend/.env.example`):

- `ZIFLO_KEY_ENCRYPTION_KEY` — AES-256 KEK sealing each user's key at rest
  (`make keygen`); required outside `ZIFLO_ENV=dev`.
- `ZIFLO_STATIC_DIR` — serve the pre-rendered Nuxt build from the Go server
  (one origin); used by the staging image.
- `ZIFLO_DATABASE_URL` — Postgres DSN (dev default
  `postgres://ziflo:ziflo_dev_pw@localhost:5433/ziflo?sslmode=disable`; the
  compose file publishes on host port 5433 so it does not collide with a
  Postgres already listening on 5432).
- `ZIFLO_ENV` — must be `dev` locally; anything else is production and
  fail-closes at startup.
- `ZIFLO_ALLOWED_ORIGINS` — canonical frontend origin allowlist (required
  non-empty in production).
- `ZIFLO_COOKIE_SECURE` — `1` in production; the secure session cookie uses
  the `__Host-` prefix.
- `ZIFLO_GOOGLE_CLIENT_ID`, `ZIFLO_GOOGLE_CLIENT_SECRET`,
  `ZIFLO_GOOGLE_REDIRECT_URL` — optional Google OAuth. Unset means
  `/auth/google/*` returns 503 and email+password still works.
- `ZIFLO_SEED_PASSWORD` — password for the seeded dev users (required by
  `make seed`; never committed).
- Cost controls: `ZIFLO_DAILY_CALLS_PER_USER`, `ZIFLO_MAX_CALL_SECONDS`,
  `ZIFLO_DAILY_CALL_MINUTES`, `ZIFLO_DAILY_CALLS_GLOBAL`.
- `ZIFLO_REGISTER_PER_IP_PER_HOUR`, `ZIFLO_TRUSTED_PROXY_CIDR`,
  `ZIFLO_ALLOW_NO_ORIGIN` — rate limiting / proxy / test-escape controls.

On the frontend, signed-out visitors land on `/`, the auth form lives at
`/signin`, and the app lives at `/app`; `/auth/*` remains the backend API prefix.

### Seeded dev users

`make seed` idempotently creates:

- `dev@ziflo.local` — password login (password = `ZIFLO_SEED_PASSWORD`).
- `dev.google@ziflo.local` — Google-only account; a fresh 24-hour session
  token is written to `backend/.seed-session` (mode 0600, never stdout).

Both get default preferences and three sample corrections.

## Staging

A single-origin stack (Go serving the pre-rendered SPA + Postgres) runs with:

```bash
cp .env.staging.example .env.staging   # fill the DB password and `make keygen`
make staging-up                        # docker compose build + start
```

Full runbook, smoke test and operations: `docs/STAGING.md`.

## Tests

```bash
make test              # backend (race) + frontend
npm run typecheck
npm run build          # nuxt production build
make check-keys && make check-models
python3 tools/feedback-eval/gate.py
```

Backend tests that touch the DB require `ZIFLO_TEST_DATABASE_URL` pointing at
a migrated Postgres (they skip off-CI when it is unset).

## Benchmark fixtures

Audio benchmark fixtures are generated, not committed:

```bash
tools/correction-bench/generate.sh
cd backend
go run ./cmd/correctionbench -mode blocking
go run ./cmd/correctionbench -mode nonblocking
```

See `tools/correction-bench/README.md` and `tools/latency-bench/README.md`.
