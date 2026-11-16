# Auth Session + Postgres Database — Design

| Attribute | Value |
|---|---|
| Status | Revised after review — awaiting approval |
| Date | 2026-11-16 |
| Parent | `docs/PRD.md` Phase 2 (P1 Auth, P1 Key Storage Security prerequisites) |
| Decided in | Conversation 2026-11-16 (see Approaches) |

## 1. Intent and Why

Ziflo is a single-tenant app: the Gemini key comes from `backend/.env`, anyone
who reaches `/ws/live` spends the platform key, and no user state survives a
browser. This design adds a real identity layer so the platform can control who
uses the key, and so user-owned data (preferences, saved corrections) follows
the person across devices — the prerequisite for the PRD's Phase 2 and for any
later BYOK work.

**Login is mandatory to start a call.** Guests are rejected at the WS upgrade.
This closes the cost hole this design exists for. Open registration means
mandatory login alone does not fully control who spends the platform key, so
this design adds two per-user cost controls on top (see §7): one active call
per user, and a simple daily call quota.

## 2. Goals / Non-goals / Anti-goals

**Goals**

- Email+password and Google OAuth sign-in, session cookie based.
- Postgres (Docker) as the only new infrastructure dependency.
- Per-user preferences and saved corrections, synced from the browser.
- A test seeder so a reviewer can log in without registering.
- Migrate existing localStorage data into the DB on first login.

**Non-goals (this phase)**

- BYOK per-user API keys (needs its own design; plumbing prepared but not built).
- Email verification, password reset email, magic links.
- Admin panel, per-user rate-limit tiers beyond the existing per-key limiter.
- Multi-instance shared-session concerns (single backend instance is the target).

**Anti-goals (failure even if it works)**

- No credential-shaped material in logs or code (repo policy `check-no-keys.sh`).
- No plaintext passwords, no password hash reachable from the `/me` endpoints.
- No silent data loss: a failed sync must not clear local corrections.

## 3. Constraints

- Go 1.27 backend, no web framework (std `net/http` + `gorilla/websocket` only today).
- FE is Nuxt 4 single-page, no router today; new screens must not break the existing
  single-page shell and its tests (289 node:test cases).
- Postgres runs in Docker; `docker-compose` is the dev entry. CI (GitHub Actions,
  ubuntu-latest) must be able to run backend tests — a Postgres service container
  is added to the CI workflow.
- Existing admission guards (origin allowlist, per-IP caps, idle timeout) stay and
  layer on top of auth, not under it.
- Zero credential-shaped material committed; secrets only via `.env` (gitignored).

## 4. Approaches (decided in conversation)

| Decision | Options considered | Chosen | Why |
|---|---|---|---|
| Login methods | email+password / Google OAuth / magic link | **email+password + Google OAuth** | User's call. Email infra (verification, reset) deferred; Google-only accounts get a nullable password hash. |
| Database | SQLite (no service) / Postgres | **Postgres in Docker** | User's call; matches the scale-out intent behind picking Postgres over SQLite. |
| Session mechanism | httpOnly cookie + DB session table / JWT access+refresh | **cookie + `sessions` table** | Revocation = row delete; no XSS-readable token; WS upgrade carries the cookie for free. JWT's statelessness buys nothing for a same-origin SPA + WS. |
| Mandatory login | mandatory / guest mode | **mandatory** | User's call — the platform key must not be usable anonymously. |
| Data scope | minimal (account+session+prefs) / full (+ saved corrections) | **full** | User's call — corrections are the learning artifact; they must follow the user. |
| Dev split-origin cookie | Nuxt dev proxy / `SameSite=None;Secure` / token in WS query | **Nuxt dev proxy + same-origin in prod** | Cookie must flow to the WS upgrade; query-param tokens land in logs (repo anti-goal), `SameSite=None` weakens the policy. Dev proxies `/ws/live` and `/auth/*` to `localhost:8080` so every origin is `localhost:3000`. |
| Corrections sync | upload-only / two-way with delete propagation | **upload-only** | User accepted. Server is source of truth after first login; localStorage extra fields go into an `extra jsonb` column; deletes are forward-only. |
| Preference conflict | server wins / local wins | **server wins** | User accepted. The account is the identity; after login the FE reads preferences from `/auth/me`. |

## 5. Architecture

```text
Nuxt (useAuth) --HTTPS/HTTP--> Go std router
   /auth/*, /me/*, /health, /ready, /metrics
        |  cookie session lookup (Postgres)
   /ws/live (cookie read at upgrade; no valid session -> 401)
        |
   Postgres (Docker container)
```

- Go driver: `github.com/jackc/pgx/v5` (pool). Password hash: `golang.org/x/crypto/argon2` (argon2id, PHC string format). Google: `github.com/coreos/go-oidc/v3` + `golang.org/x/oauth2` — authorization code flow with `state` + `nonce` (PKCE is for public clients; this is a confidential client), validating `iss`, `aud`, `exp`, and requiring `email_verified == true` before any email-based account linking.
- Migrations: plain `.sql` files under `backend/migrations/`, sequential,
  tracked in a `schema_migrations` table, applied by a small Go runner invoked
  from `main.go` at startup and from a `make db-migrate` target. No external
  migration tool.

## 6. Schema (migration 0001)

```sql
users(
  id uuid pk default gen_random_uuid(),
  email citext unique not null,          -- citext via extension, lowercase compare
  password_hash text,                     -- null for Google-only accounts
  google_sub text unique,                 -- null for password-only accounts
  name text not null default '',
  avatar_url text not null default '',
  created_at timestamptz not null default now()
)
sessions(
  id uuid pk default gen_random_uuid(),
  token_hash bytea unique not null,        -- SHA-256 of the cookie token; raw token never stored
  user_id uuid not null references users(id) on delete cascade,
  created_at timestamptz not null default now(),
  expires_at timestamptz not null,
  absolute_expires_at timestamptz not null, -- 90-day hard cap, never refreshed
  index on (expires_at),
  index on (user_id)                        -- logout/revocation lookups
)
user_preferences(
  user_id uuid pk references users(id) on delete cascade,
  target_language text not null default 'English',
  level text not null default 'Intermediate',
  voice text not null default 'Aoede',
  persona text not null default 'Kai',
  style_suggestions boolean not null default false,
  updated_at timestamptz not null default now()
)
saved_corrections(
  id uuid pk default gen_random_uuid(),
  user_id uuid not null references users(id) on delete cascade,
  original text not null check (length(original) <= 500),
  corrected text not null check (length(corrected) <= 500),
  explanation text not null default '' check (length(explanation) <= 2000),
  explanation_id text,
  category text,
  extra jsonb not null default '{}' check (pg_column_size(extra) <= 2048),
  saved_at timestamptz not null default now(),
  original_hash bytea generated always as (sha256(convert_to(original, 'UTF8'))) stored,
  corrected_hash bytea generated always as (sha256(convert_to(corrected, 'UTF8'))) stored,
  unique (user_id, original_hash, corrected_hash)  -- hash columns, bounded btree entries
)
corrections_migrated(user_id uuid pk references users(id) on delete cascade) -- one-shot bulk-upload marker
call_usage(
  user_id uuid not null,
  day date not null,                 -- UTC calendar day
  calls int not null default 0,
  call_seconds bigint not null default 0,
  pk (user_id, day)
)
```

Notes: migration 0001 runs `CREATE EXTENSION IF NOT EXISTS citext;` only — `sha256()` is core PostgreSQL since PG11, so the hash columns need no extension. `corrections_migrated` is the single one-shot marker for the localStorage bulk upload; single-item sync (`POST /me/corrections`) is always allowed and ignores the marker. FE-only fields (`whyWrong`, `rule`, `sessionId`, `turnId`, the `sc_*` client id) live in `extra`. Bulk `PUT` caps at 200 items (matching `MAX_SAVED_CORRECTIONS` in the FE). Cookie value is a 256-bit `crypto/rand` token sent raw in the cookie; the DB stores only its SHA-256 hash, so a leaked `sessions` table yields no usable sessions. An hourly cleanup delete of expired `sessions` rows runs in a goroutine. Session lifetime 30 days sliding (refreshed on use after half-life) with a 90-day absolute maximum.

## 7. API (REST, JSON, cookie session)

| Route | Method | Auth | Purpose |
|---|---|---|---|
| `/auth/register` | POST | none | `{email, password, name?}` → creates user + session cookie. Validates email shape, password 10–128 chars; argon2id hash. Duplicate email → generic `validation_failed` 400 (no account-existence oracle; acknowledged trade-off without email verification). |
| `/auth/login` | POST | none | `{email, password}` → session cookie. Constant-time compare; on unknown email a dummy argon2id verify runs anyway so response time does not leak existence. |
| `/auth/logout` | POST | session | Deletes session row + clears cookie. Active WS connections of that user are closed (see §8 revocation). |
| `/auth/me` | GET | session | `{user, preferences, hasGoogle, correctionsMigrated}`; 401 when absent. |
| `/auth/google/start` | GET | none | Redirects to Google's consent screen with state cookie (CSRF) + nonce. |
| `/auth/google/callback` | GET | none | Validates state, exchanges code, verifies ID token (iss/aud/exp/nonce — nonce stored in the same state cookie, `email_verified` required), upserts user by `google_sub`; **account-linking policy**: if a password-only account with the same email exists, the callback links it, clears its `password_hash`, **deletes every `sessions` row belonging to that user and closes its live WS connections** — an attacker who registered with a squatted email loses their existing session the moment the verified owner links. Sets session cookie, redirects `/`. |
| `/me/preferences` | PUT | session | Upserts preferences; validates against the server's existing allowlists (`validVoice`/`validPersona`/level buckets in `session.go`), not the FE's config constants. |
| `/me/corrections` | GET | session | All corrections for the user, newest first. |
| `/me/corrections` | PUT | session | Bulk upsert `{items: [...]}` (max 200; `extra` ≤ 2KB). Idempotent on the hash columns. Accepted **only** while `corrections_migrated` is unset for the user, then marks it — the one-shot bulk migration path; a second device's stale cache cannot resurrect deleted corrections. |
| `/me/corrections` | POST | session | Upserts **one** correction (idempotent on the hash columns). This is the ongoing sync path and ignores the migration marker, so corrections saved after the first login always reach the server. Max 1 item; `extra` ≤ 2KB. |
| `/me/corrections/{id}` | DELETE | session | Deletes one correction (forward-only; no tombstone sync in this phase). |
| `/account` | DELETE | session | Deletes the user; cascades wipe sessions/preferences/corrections. Confirmation rule: valid session **plus** fresh login (session created < 10 min ago); password re-confirmation only when the account has a password (Google-only accounts skip it). PDPA-style self-service deletion. |

Cookie: `__Host-ziflo_session` in prod (the `__Host-` prefix forces `Secure`,
no `Domain`, `Path=/`; dev uses plain `ziflo_session` because `__Host-` is
rejected on http://localhost by some browsers), `HttpOnly`, `SameSite=Lax`,
`Secure` controlled by an explicit `ZIFLO_COOKIE_SECURE=1` — never inferred
from request TLS, which reverse proxies hide. Body size caps on all routes;
JSON decode failure → 400. Unauthenticated → 401 JSON `{"code": "...",
"message": "..."}` (new error shape; `admission.go`'s plaintext `http.Error`
rejections are replaced on the authed routes by this JSON writer). Codes:
`auth_required` (session missing/expired), `oauth_not_configured` (503 for
`/auth/google/*` when env vars are unset), `validation_failed` (400),
`call_already_active` (429, one active call per user),
`quota_exceeded` (429, daily call/minute cap below).

**Per-user cost controls (mandatory-login completion).** Guards sit in the
WS upgrade path, after session lookup:
1. **One active call per user** — tracked in the in-memory live-session
   registry (`defer`-released, so a panic or crashed process cannot leak a
   lock and permanently lock the user out; single-instance target makes the
   registry authoritative). A second concurrent call → 429
   `call_already_active`.
2. **Daily call + duration quota** — `ZIFLO_DAILY_CALLS_PER_USER` (default 50)
   and `ZIFLO_MAX_CALL_SECONDS` (default 900, enforced server-side by closing
   the session at the cap) recorded in the `call_usage(user_id, day)` table
   from migration 0001, plus `ZIFLO_DAILY_CALL_MINUTES` (default 240) summed
   from `call_seconds`. Counted when the Gemini connection is actually
   established (not at HTTP upgrade), incremented atomically via
   `INSERT ... ON CONFLICT (user_id, day) DO UPDATE SET calls = calls + 1,
   ... WHERE call_usage.calls < $limit` — the `WHERE` makes the check and
   increment one statement. Days are UTC calendar days.
The platform-key TPM limiter (existing, per-key) stays as the outer bound;
these controls make the key's cost attributable and bounded per person even
for an account created with a throwaway email.

**CSRF**: all mutating `/auth/*` and `/me/*` routes require the
`SameSite=Lax` cookie plus an `X-Requested-With: Ziflo` header check (Lax
already blocks cross-site POSTs in every modern browser; the header check is
defense in depth and costs one middleware line). Google callback validates the
`state` cookie against the query parameter. Browser `WebSocket` cannot set
custom headers, so the WS upgrade is exempt from the header check — its CSRF
exposure is a login-CSRF (starting a call as the victim), acceptable because a
call spends the victim's own per-user quota and writes no attacker-chosen
state.

**Auth endpoint hardening.** `/auth/register` and `/auth/login` are unauthenticated
and argon2id is CPU/memory-hungry, so both sit behind: a per-IP rate limit
(token bucket, 10/min) and a per-(IP, email) rate limit (5/15min — the pair,
not email alone, so an attacker cannot hard-lock a victim's login from their
own IP; failed attempts only, never successful logins); a semaphore capping
concurrent argon2id hash/verify calls at 4 (peak ≈ 4 × 64 MiB = 256 MiB; the
Docker/compose memory budget must be ≥ this, noted in `docker-compose.dev.yml`),
excess → 429, never queued unboundedly; password max length 128 (prevents DoS
via megabyte passwords — argon2 hashes the preprocessed password internally but
the JSON cap alone is not the intended contract). The verify path always runs
one hash (dummy hash for unknown emails). Account-existence enumeration via
the duplicate-email registration response is an **accepted trade-off** and is
documented as such (§14): response difference and argon2 timing differ from
success regardless of copy, and without email verification there is no
stronger remedy.

**Trusted proxy.** `clientIP` must only trust `X-Forwarded-For` when the
request came from a configured trusted proxy (`ZIFLO_TRUSTED_PROXY_CIDR`,
default: direct connections only). Without this rule a reverse proxy collapses
every user onto one IP, breaking the per-IP limits and the existing per-IP
admission caps.

**Origin topology.** Dev (`make dev`) proxies `/auth/*`, `/me/*`, and
`/ws/live` through the Nuxt dev server to `localhost:8080` (nitro `devProxy`,
WS entries need `ws: true` — a spike is the first implementation task, since
all dev gating depends on it), so the browser always talks to `localhost:3000`
(same-origin; the `Lax` cookie flows to the WS upgrade). Prod deploys behind
one origin the same way. A split-origin prod deployment is not supported by
this design.

## 8. Backend wiring

- `internal/db` — pool init (`pgxpool`), migrations runner, health probe hook
  (`/ready` additionally requires a DB ping when the DB is configured).
- `internal/auth` — argon2id hash/verify, session store (Postgres), Google
  OAuth client, middleware `requireSession(r) (userID, ok)`.
- `cmd/server/main.go` — new routes behind the existing `newHandler`; DB config
  via `ZIFLO_DATABASE_URL` (new; `config.go` gains the field). `ZIFLO_ENV`
  has **no default**: unset or any value other than `dev` is treated as
  production (fail-closed). Production without `ZIFLO_DATABASE_URL` refuses to
  start; production with `ZIFLO_COOKIE_SECURE != 1` also refuses to start (the
  pairing rule: prod implies Secure cookies or no server). `make dev`,
  `backend/.env.example`, and the CI workflow all set `ZIFLO_ENV=dev`
  explicitly. Dev without the DB warns and `/ready` reports `not-ready` with
  `reason: missing_database` (mirrors the existing `missing_api_key`
  behavior). `/ready` requires a DB ping when the URL is set; `/health` stays
  DB-free.
- `session.Session` gains `userID`; `/ws/live` upgrade handler requires a valid
  session cookie, passes the user id into the session for logging and the
  existing per-key limiter (key hash stays the platform key for now — BYOK is a
  later design). Admission tests get an authed fixture (session row +
  cookie); no localhost bypass.
- **Revocation closes live connections.** Logout/deletion deletes the session
  row and closes any open WS owned by that session id (the session registry
  already tracks live sessions; a `CloseNow(sessionID)` lookup is added).
  Sliding refresh never extends `absolute_expires_at`, so a stolen-cookie
  lifetime is bounded at 90 days even under continuous use.
- Google OAuth config: `ZIFLO_GOOGLE_CLIENT_ID`, `ZIFLO_GOOGLE_CLIENT_SECRET`,
  `ZIFLO_GOOGLE_REDIRECT_URL`. When unset, `/auth/google/*` returns 503
  `oauth_not_configured`; email+password still works. New Go deps: `pgx/v5`,
  `x/crypto/argon2`, `x/oauth2`, `coreos/go-oidc`; CI gains `govulncheck`
  for the Go dependency tree (replacing the npm-audit-only posture for Go).

## 9. Frontend wiring

- `app/composables/useAuth.ts` — `me()`, `login()`, `register()`,
  `logout()`, `updatePreferences()`, `syncCorrections()`; drives the screen
  state machine. No router is added: auth is a full-screen state of the
  existing shell (like WelcomeView) — `loading | loggedOut | ready` decides
  between a spinner, the auth screen, and the chat shell. `/auth/me` is
  checked once at app boot, **before** `startCall` is reachable, so the
  mic-permission flow never runs for a logged-out user (WS rejection is
  opaque to the browser, so gating happens client-side first).
- `AuthView.vue` — login/register tabs + "Continue with Google" button;
  follows the existing design tokens (`canvas/ink/coral`), inline validation,
  no new dependencies. Copy lives in `i18n.ts` as `auth.*` keys; the
  `ERROR_MESSAGES` map gains `auth_required` for any late 401.
- First-login migration: on `/auth/me` success, if localStorage holds saved
  corrections **and** the server reports `correctionsMigrated == false`, the
  local list is uploaded via `PUT /me/corrections` (FE-only fields go in the
  `extra` object; `sc_*` ids are replaced by server uuids). The server marks
  the user migrated; later logins never re-upload a stale local cache, so a
  correction deleted on device A cannot reappear from device B. The local
  copy is cleared after a 2xx response and replaced by the server list.
  Ongoing saves go through `POST /me/corrections` (single item), which works
  regardless of the marker — post-migration corrections always reach the
  server.
- **localStorage is namespaced per user** (`ziflo.savedCorrections.<userID>`,
  preferences likewise). Rules that prevent data loss:
  - The legacy pre-auth key (`ziflo.savedCorrections`) is **claimed only by
    the first login whose account is not yet migrated**: its contents upload
    with the bulk PUT, and on 2xx the legacy key is cleared (into the user's
    namespaced key).
  - If the account is already migrated, the legacy key is **left untouched** —
    never uploaded, never deleted.
  - Guest/local-only state lives under the `guest` key and is cleared on
    logout only when it was never claimed by a migration; a user's keys are
    only read when that user id matches the logged-in user, so user B's login
    can never upload user A's data.
  - Documented consequence: on a shared browser, the first person to log in
    with an unmigrated account claims the legacy data.
- Preferences: after login, SettingsPopover binds to `useAuth` values from
  `/auth/me` (server wins); changes `PUT /me/preferences` and mirror to
  localStorage as per-user cache. On any request failure the existing
  localStorage code path stays functional.
- A logout control lands in TopNav (clears state + per-user cache keys).
- Pre-flight: `startCall` re-checks `/auth/me` right before opening the WS —
  a long-lived tab with an expired session shows the login screen again
  instead of a generic WS error.

## 10. Seeder (test users)

`backend/cmd/seed` — non-interactive: upserts two users (emails via env,
defaults below) with argon2id-hashed passwords read from env (`ZIFLO_SEED_PASSWORD`,
required — no password literal is committed, keeping the `check-no-keys.sh`
anti-goal intact) and default preferences, plus 3 sample saved corrections
each. Idempotent (upsert by email). For the Google-only seed user the seeder
also inserts a session row and writes its raw cookie token to
`backend/.seed-session` (gitignored; never stdout, so CI logs can never
capture it) with a 24-hour expiry. `make seed` runs it against the dev DB.
The seeder refuses to run unless `ZIFLO_ENV=dev` is **explicitly** set
(fail-closed; the well-known dev password must never fire against a
misconfigured prod).

- `dev@ziflo.local` / password from `ZIFLO_SEED_PASSWORD` (password-only)
- `dev.google@ziflo.local` (google_sub `local-dev-seed`, session token printed
  for WS/gating tests without a real Google round-trip)

## 11. Docker + Makefile

- `docker-compose.dev.yml` at repo root: `postgres:16-alpine`, port 5432,
  volume `ziflo_pgdata`, `POSTGRES_DB=ziflo`, credentials via `.env`
  (`ZIFLO_DATABASE_URL=postgres://ziflo:...@localhost:5432/ziflo?sslmode=disable`).
- Makefile: `db-up` (compose up -d + wait for pg_isready), `db-down`,
  `db-migrate`, `seed`. `make dev` gains a `db-up` prerequisite so backend
  never starts against a missing DB. `backend/.env.example` gains the new
  vars (`ZIFLO_DATABASE_URL`, `ZIFLO_ENV`, `ZIFLO_COOKIE_SECURE`,
  `ZIFLO_GOOGLE_*`, `ZIFLO_DAILY_CALLS_PER_USER`, `ZIFLO_MAX_CALL_SECONDS`,
  `ZIFLO_DAILY_CALL_MINUTES`, `ZIFLO_TRUSTED_PROXY_CIDR`,
  `ZIFLO_SEED_PASSWORD`).

## 12. Testing

- Go: unit tests for hash/verify (argon2id params pinned: t=3, m=64MiB, p=2,
  PHC string format, password max 128), session store (hash-at-rest: the raw
  token never appears in the DB; both cookie-name branches — `__Host-` in
  prod, plain in dev — covered), middleware (httptest against real Postgres —
  one strategy: `ZIFLO_TEST_DATABASE_URL`; locally it points at the Docker dev
  DB, CI supplies its service container; **unset URL fails the suite in CI and
  skips only when `CI != true`**), Google callback state validation +
  `email_verified` rejection + link clearing password, deleting sessions and
  closing live WS, WS upgrade rejection without session, one-active-call
  (registry release on disconnect/crash) and daily call/minute quota, revocation
  closing a live WS, seeder idempotency + env-only password + token-to-file.
  PKCE is used on the Google flow even though this is a confidential client
  (Google recommends it universally; it is cheap). Existing admission and
  session tests move to an authed fixture (create user + session row, attach
  cookie); no localhost bypass.
- FE: node:test cases for `useAuth` reducer, auth-screen state transitions,
  first-login migration (2xx before local clear; server-wins replacement;
  one-shot via the migrated marker; legacy-key claim rules incl. the
  already-migrated leave-untouched case), per-user localStorage namespacing,
  logout clearing state — following the existing pure-module test style.
  The 289 existing tests keep passing; the affected ones (WS URL building,
  screen state) gain a `logged-in` fixture.
- `make test` stays the one entry point; CI gains the Postgres service
  container, `ZIFLO_TEST_DATABASE_URL`, and a `govulncheck` step for Go deps.

## 13. Left to the builder

- Migration runner file ordering convention; the `pg_advisory_lock` around
  migration application is mandatory, not optional.
- JSON error writer middleware shape and status-code mapping table.
- Rate-limit token-bucket storage (in-memory is fine for one instance) and
  the trusted-proxy CIDR parsing for `clientIP`.
- `sessions` cleanup goroutine cadence and shutdown wiring.
- Exact copy for all `auth.*` i18n keys.
- Daily-quota minute accounting on early disconnects (round up or down —
  pick one, document it in code).
- A nitro `devProxy` spike with `ws: true` is the first implementation task
  (all dev gating depends on it).

## 14. Out of scope, explicitly deferred

- BYOK per-user keys and the per-user limiter tier work.
- Email verification / reset flows (register-time account enumeration via a
  duplicate-email message is an accepted, documented trade-off until then).
- Two-way corrections sync with tombstones across devices.
- Anonymous guest sessions.
- Rate limiting beyond the per-IP/per-email auth limits and the existing
  per-IP/per-key admission.
