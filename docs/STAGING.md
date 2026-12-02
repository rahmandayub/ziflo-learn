# Staging runbook (BYOK, single origin)

A staging instance runs the API, the WebSocket and the pre-rendered Nuxt app in
**one container**, with Postgres beside it. One origin means the session cookie
and `/ws/live` are same-site, so there is no CORS rule and no `SameSite=None`
escape hatch.

A **TLS front door is not optional**, but it is not part of this Compose stack:
staging runs `ZIFLO_ENV=staging`, which forces `ZIFLO_COOKIE_SECURE=1` and the
`__Host-` session cookie. Browsers only send that cookie over HTTPS, so plain
HTTP would silently look like "not logged in". The app therefore publishes on
**127.0.0.1 only** — your host's web server (nginx behind the control panel) is
the only way in. A reference vhost is in `deploy/nginx/ziflo.conf`.

Every call uses the **signed-in user's own Gemini key** (pure BYOK). The server
holds no platform key.

## 1. Prerequisites

- Docker with Compose v2.
- An nginx vhost with a valid TLS certificate for your domain (the control
  panel normally issues and renews it).
- A Google AI Studio key to test with (the tester pastes it into Settings).

## 2. First run

```bash
cp .env.staging.example .env.staging

# Mint the key-encryption key (KEK). This is the ONLY thing that can open
# stored user keys. Back it up; losing it forces every user to re-enter theirs.
make keygen                      # paste the output into ZIFLO_KEY_ENCRYPTION_KEY

# Set a long random ZIFLO_STAGING_DB_PASSWORD, and ZIFLO_STAGING_ORIGIN to
# exactly what the browser will use — https, host, NO trailing slash, and no
# port when you serve on 443.

# ZIFLO_APP_PORT defaults to 9417. It is deliberately not 8080/3000/8000/8443:
# a VPS usually already has something on those. Only the host side changes; the
# container keeps listening on 8080.

# ZIFLO_TRUSTED_PROXY_CIDR must cover the compose bridge, because that is what
# the proxy appears as inside the container. This is NOT docker0: on a host with
# other Docker stacks the compose network gets its own subnet (172.19.0.0/16 in
# one real deployment). Without the right value every request looks like it came
# from one IP and the per-IP caps become process-wide limits. 172.16.0.0/12
# covers all Docker private ranges; to pin the exact subnet instead:
#   docker network inspect ziflo-staging_default --format '{{(index .IPAM.Config 0).Subnet}}'
#   docker logs ziflo-staging-app-1 | grep "New client connected"   # the peer it sees

# `make staging-up` refuses to run while any secret is empty or still CHANGE_ME
# (staging-check), so a half-filled .env.staging fails fast instead of booting
# a database with a blank password.
make staging-up                  # build + start
docker compose --env-file .env.staging -f docker-compose.staging.yml ps
```

The stack is the Compose project **`ziflo-staging`** (pinned in the compose
file). That keeps its `db` container from colliding with the dev stack's
`ziflo-db-1`; both can run on one machine.

Check the app is healthy before wiring the proxy:

```bash
curl -fsS http://127.0.0.1:9417/ready       # {"status":"ready"}
```

Then point the vhost at it (see `deploy/nginx/ziflo.conf`), replacing
`server_name`, the certificate paths, and the `proxy_pass` port if you changed
`ZIFLO_APP_PORT`. Reload nginx and open **https://your-domain**.

> **Managed panels rewrite the vhost.** CloudPanel (and similar) regenerate
> `sites-enabled/<domain>.conf` whenever you change the domain or re-issue a
> certificate, which silently drops hand-added directives. After any panel
> change, confirm these three survive: `Strict-Transport-Security`,
> `Permissions-Policy` (the `microphone=(self)` grant) and
> `location = /metrics { return 404; }`. The app sets every other security
> header itself.

Migrations run automatically at server start (advisory-locked, so a restart is
safe). There is no separate migrate step.

## 3. Smoke test

1. Open `https://your-domain/` — the marketing page renders (the SPA is served
   by the same container).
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

Step 5 is the one that proves the proxy is configured correctly: if
`proxy_read_timeout` or the WebSocket upgrade headers are missing, the call
drops after 60 seconds or never connects at all.

## 4. What "staging" changes vs dev

| Concern | Dev (`ZIFLO_ENV=dev`) | Staging (`ZIFLO_ENV=staging`) |
|---|---|---|
| Platform key | optional convenience | **refused at startup** |
| KEK | optional | **required at startup** and for `/ready` |
| Cookie | non-secure by default | forced `Secure` + `__Host-`; TLS required |
| Origins | localhost defaults warn | `ZIFLO_ALLOWED_ORIGINS` required |
| SPA | Nuxt dev server proxies | Go serves `.output/public` behind the host proxy |
| App port | 8080 on localhost | loopback only, `ZIFLO_APP_PORT` (default 9417) |

## 5. Operations

```bash
make staging-logs                                   # app logs
docker compose --env-file .env.staging -f docker-compose.staging.yml restart app
docker compose --env-file .env.staging -f docker-compose.staging.yml down   # data kept
docker compose --env-file .env.staging -f docker-compose.staging.yml down -v # WIPE DATA
```

Health endpoints (reachable from the host, not through the vhost):

- `GET /health` — process is up (DB-free).
- `GET /ready` — 200 only when the model is configured, the KEK is present
  (non-dev) and Postgres answers. Returns a machine-readable `reason`
  (`missing_key_encryption_key`, `missing_database`, `database_unavailable`)
  otherwise; point your orchestrator at this one.

`ZIFLO_METRICS_TOKEN` gates `/metrics` inside the app; the reference vhost also
returns 404 for it, so the endpoint is not reachable from the internet either
way.

## 6. Security notes

- The key crosses the wire **once**, over TLS, on `PUT /me/api-key`, and is
  sealed with AES-256-GCM before it touches Postgres. No read endpoint returns
  it: `GET /me/api-key` and `GET /auth/me` report `has_key` / `last4` only.
- The AEAD associated data is the user id, so a key row copied to another
  account cannot be decrypted.
- Logs deny `api_key`/`key` fields and scrub `AIza…` values (see
  `internal/obs/log.go`).
- Deleting the account cascades the key row away.
- Header responsibilities are split: the app sets `X-Content-Type-Options`,
  `X-Frame-Options`, `Referrer-Policy` and `Cross-Origin-Resource-Policy`; the
  vhost must add `Strict-Transport-Security` and `Permissions-Policy` (the
  `microphone=(self)` grant), because `nuxt generate` does not apply the
  `routeRules` headers declared in `nuxt.config.ts`.
- `/metrics` is unauthenticated unless `ZIFLO_METRICS_TOKEN` is set. Keep the
  vhost's `location = /metrics { return 404; }` unless you are scraping it
  deliberately.

## 7. Known limits (documented, not hidden)

- The per-key token budget still uses one process-wide ceiling
  (`ZIFLO_TPM_CEILING`); a per-user ceiling needs a limiter refactor. Under
  BYOK the practical limit is the user's own Google quota, which surfaces as
  `upstream_rate_limited`.
- The limiter, the live-call registry, the OAuth state store and the resume
  store are all in-memory per process: **this stack runs as a single instance**.
  Two app containers would mean two independent buckets and two active-call
  registries.
- `net/http` shutdown does not wait for hijacked connections, so a redeploy
  drops in-flight calls, and the in-memory resume store means a dropped call
  cannot resume across a restart. Restart between sessions.
- Key rotation is not automated. `user_api_keys.key_version` records the KEK
  that sealed each row, so rotation is a rewrite pass — not implemented yet.
- Saving a key does not probe the provider. A wrong key is reported on the
  first call as `upstream_invalid_key`, which costs the user nothing.

## Email verification

Registration proves nothing about the mailbox by itself, so a new password
account starts **unverified**. The server mails a single-use link (24 h), and
opening it sets `email_verified_at`.

While a mailer is configured:

| Action | Unverified | Verified |
|---|---|---|
| Sign in, browse, settings | yes | yes |
| Start a live call (`/ws/live`) | refused, `email_unverified` | yes |
| Resend the link | 3/hour per user | 400 `already_verified` |

The gate lives before the call slot and before any charge, so a refused call
costs nothing and never reaches the provider.

### Turning it on

Set both `ZIFLO_SMTP_ADDR` and `ZIFLO_SMTP_FROM` in `.env.staging`, plus the
mailbox credentials. `make staging-check` refuses a placeholder password once
the address is set.

```
ZIFLO_SMTP_ADDR=mail.ziflo.id:587   # 587 = STARTTLS, 465 = implicit TLS
ZIFLO_SMTP_FROM=Ziflo <no-reply@ziflo.id>
ZIFLO_SMTP_USERNAME=no-reply@ziflo.id
ZIFLO_SMTP_PASSWORD=<mailbox password>
ZIFLO_SMTP_TLS=                     # empty infers from the port
```

`ziflo.id` publishes `v=spf1 mx -all`, which already authorises the MX host to
send; delivery to a new mailbox therefore does not need a DNS change. Still
worth checking the first message lands in the inbox and not in spam — add
`_dmarc` and DKIM on the mail host if it does.

### Turning it off

Leave `ZIFLO_SMTP_ADDR` and `ZIFLO_SMTP_FROM` empty. Registration still works,
accounts stay unverified, and **nothing is blocked** — enforcing a gate nobody
can clear would lock every user out. The banner stays hidden because the flag
never becomes true. Setting only one of the two refuses startup: a half
configured mailer is a typo, not a configuration.

### Why the link and not a code

Same proof, less state: one token, one click, no resend-typing loop, and no
second rate-limit surface for guessing a six-digit code.

### Squatting

An unverified account does not own its address. Registering the same email
again after 60 seconds replaces the unverified row (sessions and tokens go with
it), so someone who registered a mailbox they do not control cannot lock the
owner out. The 60-second window is what makes a double-submitted form a
duplicate instead of an account replacement. A verified account is never
displaced.

## Password recovery

Two paths, both ending in a revoked session set:

| Path | Endpoint | Who | Proves |
|---|---|---|---|
| Forgot link (1 h, single use) | `POST /auth/password/forgot` → mail → `POST /auth/password/reset` | signed out | mailbox |
| Change password | `POST /auth/password/change` | signed in | current password |

`forgot` answers **202 with an empty body for every address**, valid or not,
and resolves the account in a background goroutine. Both choices close the same
hole: a 404 for unknown addresses, a different message, or a measurably slower
response would let anyone test which addresses have accounts. The mail itself is
only sent when the account exists.

`reset` validates the new password *before* spending the token, so a rejected
password does not burn the only link the user has. A successful reset marks the
email verified (the same click proves the same thing), revokes every session,
and signs the browser in with a fresh one.

`change` requires the current password even though the session is valid: an
unlocked browser must not be enough to take the account from its owner. It also
closes that user's live call, because the session rows it belonged to are gone.
Google-only accounts get `400 password_not_set` and are pointed at the reset
flow.

Tokens live in `email_tokens` with a `purpose`, and consuming filters on it: a
signup verification link can never be replayed as a password reset. Budgets:
3 reset emails per address per hour, on top of the shared 10/min per IP.

## Settings page

`/settings` holds what is set once and rarely revisited:

- mailbox status (and the resend button while unverified)
- password change
- learning profile — level, with the target language shown as a fact because
  the server allowlist is English only
- the BYOK Gemini key (`ApiKeyPanel`)

Anything used *during* a call — mic mode, mute, sensitivity, persona, voice,
interruptions, style suggestions — stays in the call's settings popover, because
that is where it is needed mid-conversation.
