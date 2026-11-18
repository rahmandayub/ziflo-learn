# BYOK + Staging Deploy — Design

| Attribute | Value |
|---|---|
| Status | **Approved** (2026-11-18) |
| Date | 2026-11-18 |
| Parent | `docs/PRD.md` Phase 2 (P1 BYOK, P1 Consent, P1 Key Storage Security) |
| Supersedes | The storage question left open at `docs/PRD.md:79` |

## 1. Intent

Ziflo currently spends one platform Gemini key for every caller. This design
moves the key to the person: **pure BYOK**, no platform key at all, including
development. A call cannot start until the signed-in user has stored a key.

It also produces everything needed to run a staging instance locally:
a single-origin container image, a compose stack with Postgres, startup
migrations, and a runbook.

## 2. Decisions

| Decision | Options | Chosen | Why |
|---|---|---|---|
| Key mode | optional / pure BYOK / flag | **pure BYOK** | User's call. Removes infra cost and the "who spent the platform key" question entirely. |
| At-rest storage | localStorage / AES-256-GCM in Postgres | **AES-256-GCM in Postgres** | `docs/SPEC.md:35` forbids the key ever reaching the browser. localStorage would leak it to XSS and to the WS query string. |
| Envelope | plain AES key in env / versioned KEK | **versioned KEK (`key_version`)** | Lets a KEK rotate without re-encrypting every row in one transaction; old rows stay readable under their recorded version. |
| AAD | none / user id | **user id** | Binds a ciphertext row to its owner, so a swapped row cannot be decrypted under another account. |
| Serving | split origins / single origin | **single origin** | Same-origin `/ws/live`, `/auth`, `/me` keeps the cookie contract simple and avoids CORS entirely. The Nuxt app is pre-rendered static and served by Go. |
| Per-user TPM ceiling | now / later | **later (documented)** | `PerKeyLimiter` holds one config for all buckets; per-bucket ceilings need a limiter refactor. This change fixes the wiring so `ZIFLO_TPM_CEILING` actually applies. |

## 3. Anti-goals

- No plaintext key in the database, logs, metric labels, or error strings.
- No key in a URL, cookie, query parameter, or browser storage.
- No key returned by any read endpoint — only `has_key` and `last4`.
- No silent fallback to a platform key: if a user has no key, the call is refused
  with an actionable code, never served by someone else's credential.

## 4. Storage

Migration `0002_user_api_keys.sql`:

```sql
CREATE TABLE IF NOT EXISTS user_api_keys (
  user_id     uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  key_version smallint NOT NULL DEFAULT 1,
  nonce       bytea NOT NULL CHECK (octet_length(nonce) = 12),
  ciphertext  bytea NOT NULL CHECK (octet_length(ciphertext) BETWEEN 16 AND 512),
  last4       text NOT NULL DEFAULT '' CHECK (length(last4) <= 4),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);
```

Cascade delete comes from the existing `users` FK, so `DELETE /me/account`
removes the key with no extra code.

## 5. Crypto

`auth.SecretBox` wraps one AES-256-GCM AEAD:

- KEK from `ZIFLO_KEY_ENCRYPTION_KEY` (base64, exactly 32 bytes after decode).
- `Seal(plaintext, aad)` returns a fresh 12-byte random nonce plus ciphertext.
- `Open(nonce, ciphertext, aad)` is constant-time inside Go's AEAD and returns
  an error (never a panic) on tampering or a wrong KEK.
- `Version()` is recorded with the row so a future KEK can decrypt old rows.

Startup refuses to run without a valid KEK outside dev; a malformed value is
fatal in every environment (fail-closed, same rule as `ZIFLO_TRUSTED_PROXY_CIDR`).

## 6. Request path

```
WS upgrade (authed cookie)
  → Reserve(userID)
  → resolve key: store.GetUserAPIKey → SecretBox.Open
       missing → refusal frame {"type":"error","code":"key_required"}, close, no charge
       undecryptable → refusal frame key_unreadable, logged without the value
  → admitCall (quota) → session.SetCredentials(userID, keyHash, plaintext)
  → dial Gemini with the user's key
```

The session never learns the plaintext beyond the dial: `keyHash` (SHA-256,
first 16 hex chars) is what the per-key limiter buckets on, exactly as before.

Initial dial failures now classify: a 401/403 handshake maps to
`upstream_invalid_key`; 404 to `upstream_model_not_available`. Previously every
dial failure collapsed to `upstream_unavailable`, so the existing BYOK copy
could never appear.

## 7. API surface

| Route | Method | Body | Response |
|---|---|---|---|
| `/me/api-key` | `PUT` | `{"api_key":"..."}` | `{"has_key":true,"last4":"…","updated_at":"…"}` |
| `/me/api-key` | `GET` | — | same shape, `has_key:false` when absent |
| `/me/api-key` | `DELETE` | — | `{"has_key":false}` |

`GET /auth/me` gains `has_api_key` so the client can gate the call button
without a second request. Mutating routes use the existing `csrfGuard`.

Key format validation is server-side and cheap: printable ASCII, 20–200 chars,
no whitespace. A real provider probe is deliberately **not** part of saving —
a wrong key surfaces on the first call as `upstream_invalid_key`, which costs
the user nothing and cannot be used to burn platform quota.

## 8. Frontend

- `useAuth` gains `hasApiKey` and `saveApiKey` / `deleteApiKey`.
- Settings popover gains an "API key" block: masked input, Save, Remove,
  status line (`Connected key ending …1234`), and a note that the key is stored
  encrypted and never leaves the server.
- Starting a call with no key opens Settings and shows `key_required` copy
  instead of dialing.
- Key-related error copy lives in the existing `ERROR_MESSAGES` map next to the
  codes it describes.

## 9. Staging

- `Dockerfile`: node stage runs `npm ci && npm run generate`; Go stage builds the
  server; runtime image carries the binary plus `.output/public`.
- Go serves the static bundle when `ZIFLO_STATIC_DIR` is set, with an SPA
  fallback to `index.html` for non-API paths.
- `docker-compose.staging.yml`: `app` + `db`, healthchecks on `/health` and
  `pg_isready`, `ZIFLO_ENV=staging` (production gates apply), DB URL from env.
- Migrations run at server start, so no separate migrate step is needed.
- `docs/STAGING.md` is the runbook.

## 10. Deferred, explicitly

- Per-user TPM ceilings (needs a per-bucket limiter config).
- KEK rotation tooling (the `key_version` column is the seam).
- Provider-side key preflight probe.
- Consent modal copy for Google free-tier training data (PRD P1, still open).
