# Staging runbook (BYOK, single origin)

A staging instance runs the API, the WebSocket and the pre-rendered Nuxt app in
**one container**, with Postgres beside it. One origin means the session cookie
and `/ws/live` are same-site, so there is no CORS rule and no `SameSite=None`
escape hatch.

A **TLS front door (Caddy)** sits in front, and it is not optional: staging runs
`ZIFLO_ENV=staging`, which forces `ZIFLO_COOKIE_SECURE=1` and the `__Host-`
session cookie. Browsers only send that cookie over HTTPS, so plain HTTP would
silently look like "not logged in". The app port is therefore not published at
all — Caddy is the only way in.

Every call uses the **signed-in user's own Gemini key** (pure BYOK). The server
holds no platform key.

## 1. Prerequisites

- Docker with Compose v2.
- A Google AI Studio key to test with (the tester pastes it into Settings).

## 2. First run

```bash
cp .env.staging.example .env.staging

# Mint the key-encryption key (KEK). This is the ONLY thing that can open
# stored user keys. Back it up; losing it forces every user to re-enter theirs.
make keygen                      # paste the output into ZIFLO_KEY_ENCRYPTION_KEY

# Set a long random ZIFLO_STAGING_DB_PASSWORD, and ZIFLO_STAGING_ORIGIN to
# exactly what the browser will use (http://localhost:8080 for a local run).

# `make staging-up` refuses to run while any secret is empty or still CHANGE_ME
# (staging-check), so a half-filled .env.staging fails fast instead of booting
# a database with a blank password.
make staging-up                  # build + start
docker compose --env-file .env.staging -f docker-compose.staging.yml ps
```

The staging stack is the Compose project **`ziflo-staging`** (pinned in the
compose file). That keeps its `db` container from colliding with the dev
stack's `ziflo-db-1`; both can run on one machine. If you change the host port,
remember `ZIFLO_STAGING_ORIGIN` must match it.

```bash
curl -kfsS https://localhost:8443/ready   # {"status":"ready"} (-k: internal CA)
```

Open **https://localhost:8443** and accept the certificate once (Caddy's
internal CA). For a real domain, set `ZIFLO_STAGING_SITE` and remove
`tls internal` from `Caddyfile` to get an automatic Let's Encrypt certificate.

Migrations run automatically at server start (advisory-locked, so a restart is
safe). There is no separate migrate step.

## 3. Smoke test

1. Open `https://localhost:8443/` — the marketing page renders (the SPA is
   served by the same server).
2. Register at `/signin`, then open `/app`.
3. **Without** a key: pressing Start is blocked with "Add your Gemini API key…"
   and the settings panel opens. No socket, no charge.
4. Paste a real key in **Settings → Gemini API key** → Save. The panel shows
   "Key ending in …1234" and a green Connected badge.
5. Start a call: Kai greets you. Make a deliberate grammar mistake — the
   correction frame appears as usual.
6. Replace the key with a deliberately wrong-but-well-formed one (e.g. change
   the last four characters) and start a call: you must get the
   **"key is invalid"** card, not a generic outage card, and no quota charge.

## 4. What "staging" changes vs dev

| Concern | Dev (`ZIFLO_ENV=dev`) | Staging (`ZIFLO_ENV=staging`) |
|---|---|---|
| Platform key | optional convenience | **refused at startup** |
| KEK | optional | **required at startup** and for `/ready` |
| Cookie | non-secure by default | forced `Secure` + `__Host-`; TLS required |
| Origins | localhost defaults warn | `ZIFLO_ALLOWED_ORIGINS` required |
| SPA | Nuxt dev server proxies | Go serves `.output/public` behind Caddy |

## 5. Operations

```bash
make staging-logs                                   # app logs
docker compose --env-file .env.staging -f docker-compose.staging.yml restart app
docker compose --env-file .env.staging -f docker-compose.staging.yml down   # data kept
docker compose --env-file .env.staging -f docker-compose.staging.yml down -v # WIPE DATA
```

Health endpoints:

- `GET /health` — process is up (DB-free).
- `GET /ready` — 200 only when the model is configured, the KEK is present
  (non-dev) and Postgres answers. Returns a machine-readable `reason`
  (`missing_key_encryption_key`, `missing_database`, `database_unavailable`)
  otherwise; point your orchestrator at this one.

## 6. Security notes

- The key crosses the wire **once**, over TLS, on `PUT /me/api-key`, and is
  sealed with AES-256-GCM before it touches Postgres. No read endpoint returns
  it: `GET /me/api-key` and `GET /auth/me` report `has_key` / `last4` only.
- The AEAD associated data is the user id, so a key row copied to another
  account cannot be decrypted.
- Logs deny `api_key`/`key` fields and scrub `AIza…` values (see
  `internal/obs/log.go`).
- Deleting the account cascades the key row away.
- `/metrics` is open unless `ZIFLO_METRICS_TOKEN` is set: set it, or do not
  publish the port beyond the host.

## 7. Known limits (documented, not hidden)

- The per-key token budget still uses one process-wide ceiling
  (`ZIFLO_TPM_CEILING`); a per-user ceiling needs a limiter refactor. Under
  BYOK the practical limit is the user's own Google quota, which surfaces as
  `upstream_rate_limited`.
- The limiter is in-memory per process: running two app containers means two
  independent buckets.
- Key rotation is not automated. `user_api_keys.key_version` records the KEK
  that sealed each row, so rotation is a rewrite pass — not implemented yet.
- Saving a key does not probe the provider. A wrong key is reported on the
  first call as `upstream_invalid_key`, which costs the user nothing.
