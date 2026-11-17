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

- Go driver: `github.com/jackc/pgx/v5` (pool). Password hash: `golang.org/x/crypto/argon2` (argon2id, PHC string format). Google: `github.com/coreos/go-oidc/v3` + `golang.org/x/oauth2` — authorization code flow with `state`, `nonce`, and PKCE S256 (`oauth2.S256ChallengeOption` / `VerifierOption`; Google recommends PKCE even for confidential clients). The PKCE verifier and nonce live in the same signed state cookie, so there is one round-trip artifact to validate. The ID token is checked for `iss`, `aud`, `exp`, `nonce`, and `email_verified == true` before any email-based account linking.
- Migrations: plain `.sql` files under `backend/migrations/`, sequential,
  tracked in a `schema_migrations` table, applied by a small Go runner invoked
  from `main.go` at startup and from a `make db-migrate` target. No external
  migration tool.

## 6. Schema (migration 0001)

**Spike result (2026-11-16, Postgres 16-alpine in Docker).** The originally
drafted generated column `sha256(convert_to(original,'UTF8'))` is rejected:
`ERROR: generation expression is not immutable` (`convert_to` and `textsend`
are both STABLE; only `sha256(bytea)`/`md5` are IMMUTABLE). Migration 0001
therefore does **not** use generated hash columns. The application computes
`sha256` over the UTF-8 bytes in Go and writes the hash columns explicitly —
no extension, no immutability dependency, and the upsert still has a bounded
unique key.

Pseudo-DDL (constraints/indices spelled out; `create index` statements are
separate in the real migration):

```sql
users(
  id uuid primary key default gen_random_uuid(),
  email citext unique not null,          -- citext via extension, lowercase compare
  password_hash text,                     -- null for Google-only accounts
  google_sub text unique,                 -- null for password-only accounts
  name text not null default '',
  avatar_url text not null default '',
  created_at timestamptz not null default now()
)
sessions(
  id uuid primary key default gen_random_uuid(),
  token_hash bytea unique not null,        -- SHA-256 of the cookie token; raw token never stored
  user_id uuid not null references users(id) on delete cascade,
  created_at timestamptz not null default now(),
  authenticated_at timestamptz not null default now(), -- set by password login, register, and Google callback; never refreshed by sliding
  expires_at timestamptz not null,
  absolute_expires_at timestamptz not null, -- 90-day hard cap, never refreshed
  -- create index sessions_expires_at_idx on sessions(expires_at);
  -- create index sessions_user_id_idx on sessions(user_id);  -- logout/revocation lookups
)
user_preferences(
  user_id uuid primary key references users(id) on delete cascade,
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
  original_hash bytea not null check (octet_length(original_hash) = 32),   -- sha256(normalized original), app-computed
  corrected_hash bytea not null check (octet_length(corrected_hash) = 32), -- sha256(normalized corrected), app-computed
  extra jsonb not null default '{}' check (pg_column_size(extra) <= 2048),
  saved_at timestamptz not null default now(),
  unique (user_id, original_hash, corrected_hash)  -- bounded btree entries
)
corrections_migrated(user_id uuid primary key references users(id) on delete cascade) -- one-shot bulk-upload marker
call_usage(
  user_id uuid not null references users(id) on delete cascade,  -- DELETE /account leaves no orphans
  day date not null,                 -- UTC calendar day
  calls int not null default 0,
  call_seconds bigint not null default 0,
  primary key (user_id, day)
)
```

**One normalization function.** Every write path (bulk PUT, single POST,
seeder) runs the same Go helper before hashing: `strings.TrimSpace` + Unicode
NFC (via `golang.org/x/text/unicode/norm`). Hashes are SHA-256 over the
normalized string's UTF-8 bytes. No other path may compute a hash.

Notes: migration 0001 runs `CREATE EXTENSION IF NOT EXISTS citext;` only. The
`length()` checks count characters, not bytes; the indexed columns are the
32-byte hashes, so btree entry size is bounded regardless of input width. `gen_random_uuid()` is core on PG16+ and provided by pgcrypto on older servers — the compose/CI image is PG16, so no pgcrypto. `corrections_migrated` is the single one-shot marker for the localStorage bulk upload; single-item sync (`POST /me/corrections`) is always allowed and ignores the marker. Hash columns are app-computed (see the spike result above). FE-only fields (`whyWrong`, `rule`, `sessionId`, `turnId`, the `sc_*` client id) live in `extra`. Bulk `PUT` caps at 200 items (matching `MAX_SAVED_CORRECTIONS` in the FE). Cookie value is a 256-bit `crypto/rand` token sent raw in the cookie; the DB stores only its SHA-256 hash, so a leaked `sessions` table yields no usable sessions. An hourly cleanup delete of expired `sessions` rows runs in a goroutine. Session lifetime 30 days sliding (refreshed on use after half-life) with a 90-day absolute maximum; `authenticated_at` is never refreshed, so `DELETE /account` can require a fresh login.

## 7. API (REST, JSON, cookie session)

| Route | Method | Auth | Purpose |
|---|---|---|---|
| `/auth/register` | POST | none | `{email, password, name?}` → creates user + session cookie. Validates email shape, password 10–128 chars; argon2id hash. Duplicate email → generic `validation_failed` 400 (no account-existence oracle; acknowledged trade-off without email verification). |
| `/auth/login` | POST | none | `{email, password}` → session cookie. Constant-time compare; on unknown email a dummy argon2id verify runs anyway so response time does not leak existence. |
| `/auth/logout` | POST | session | Deletes session row + clears cookie. Active WS connections of that user are closed (see §8 revocation). |
| `/auth/me` | GET | session | `{user, preferences, hasGoogle, correctionsMigrated}`; 401 when absent. |
| `/auth/google/start` | GET | none | Redirects to Google's consent screen with state cookie (CSRF) + nonce. |
| `/auth/google/callback` | GET | none | Validates state, exchanges code, verifies ID token (iss/aud/exp/nonce — nonce stored in the same state cookie, `email_verified` required), upserts user by `google_sub`; **account-linking policy**: if a password-only account with the same email exists, the callback links it, clears its `password_hash`, **deletes every `sessions` row belonging to that user and closes its live WS connections** — an attacker who registered with a squatted email loses their existing session the moment the verified owner links. The redirect carries `linked_password_cleared=1` so the FE shows the consequence notice (§9). Sets session cookie (`authenticated_at` = now), redirects `/`. |
| `/me/preferences` | PUT | session | Upserts preferences; validates against the server's existing allowlists (`validVoice`/`validPersona`/level buckets in `session.go`), not the FE's config constants. |
| `/me/corrections` | GET | session | All corrections for the user, newest first. |
| `/me/corrections` | PUT | session | Bulk upsert `{items: [...]}` (max 200; `extra` ≤ 2KB). Idempotent on the hash columns. Accepted **only** while `corrections_migrated` is unset for the user, then marks it — the one-shot bulk migration path; a second device's stale cache cannot resurrect deleted corrections. |
| `/me/corrections` | POST | session | Upserts **one** correction (idempotent on the hash columns). This is the ongoing sync path and ignores the migration marker, so corrections saved after the first login always reach the server. Max 1 item; `extra` ≤ 2KB. |
| `/me/corrections/{id}` | DELETE | session | Deletes one correction (forward-only; no tombstone sync in this phase). |
| `/account` | DELETE | session | Deletes the user; cascades wipe sessions/preferences/corrections. Confirmation rule: `sessions.authenticated_at` within the last 10 minutes (never refreshed by sliding expiry; a stale session must re-login); password re-confirmation is requested only when the account has a password (Google-only accounts rely on the fresh-login check). PDPA-style self-service deletion. |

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
`quota_exceeded` (429, daily call/minute/global cap below), `reauth_required`
(403, `DELETE /account` from a session older than 10 minutes).
**Per-user cost controls (mandatory-login completion).** Guards sit in the
WS upgrade path, after session lookup:
1. **One active call per user** — tracked in the in-memory live-session
   registry, **keyed by `user_id` (not session id)**, so two devices or two
   browser tabs under the same account cannot run two calls. Registration is
   `defer`-released, so a panic or crashed process cannot leak a lock and
   permanently lock the user out; the single-instance target makes the
   registry authoritative. The registry keeps two indices — by session id
   (logout revocation) and by user id (account linking and `DELETE /account`
   close every WS the user owns). A second concurrent call → 429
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
   **Duration accounting is incremental and charged up front**: at the start
   of each minute of a live call (including the first), the session runs
   `UPDATE call_usage SET call_seconds = call_seconds + 60 WHERE user_id = $1
   AND day = $2 AND call_seconds < $limit`. Zero affected rows means the
   daily minute quota is exhausted → the session closes with
   `quota_exceeded`. Charging at the start means a call closed at 5 seconds
   still consumes its first minute, and reconnect loops cannot accumulate
   free seconds. A crash or restart loses at most the current partial minute.
   The WS upgrade also rejects when `call_seconds >= ZIFLO_DAILY_CALL_MINUTES *
   60` (not only when `calls` is exhausted). The warning threshold is
   `min(ZIFLO_MAX_CALL_SECONDS, remaining daily minutes in seconds) - 60`; at
   that point the server sends a non-fatal `call_time_limit` frame
   (`{remaining_seconds}`) so the FE warns before the close (a hard close with
   no warning reads as an error).
   `ZIFLO_DAILY_CALLS_PER_USER=50` and `ZIFLO_DAILY_CALL_MINUTES=240` overlap
   by design: with a 15-minute max call, the minute cap binds first (16 full
   calls), so the call-count cap is the looser guard for short sessions.
   **Residual risk**: daily quotas are per account and accounts are free, so a
   determined actor can register many. The residual bound is the per-key TPM
   limiter plus the per-IP register rate limit, with an optional global daily
   circuit breaker `ZIFLO_DAILY_CALLS_GLOBAL` (default 0 = off) for a
   single-instance deployment that wants a hard ceiling. Recorded in §14.
   The per-minute `UPDATE` is one small write per active call per minute —
   acceptable for the single-instance target, and noted as an assumption.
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
(token bucket, 10/min, counting **all** attempts including successful ones) and
a per-(IP, email) rate limit (5/15min — the pair, not email alone, so an
attacker cannot hard-lock a victim's login from their own IP; failed attempts
only, never successful logins). Registration additionally has its own stricter
per-IP bucket (3/hour) because it is the throwaway-account path. A semaphore capping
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
admission caps. An unparsable CIDR **halts startup** (fail-closed), never
silently falls back to the default.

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
  FE asks **"Import corrections from this browser?"** before claiming the
  legacy key. The dialog has a **"Don't ask again"** checkbox stored per user
  (`ziflo.correctionsImportDismissed.<userID>`); after that it never prompts
  again. Only on confirm does it `PUT /me/corrections` (FE-only fields go in
  the `extra` object; `sc_*` ids are replaced by server uuids). Declining
  leaves the legacy key untouched and the marker unset (a later login can
  accept). The server marks the user migrated; later logins never re-upload a
  stale local cache, so a correction deleted on device A cannot reappear from
  device B. The local copy is cleared only after a 2xx response and replaced
  by the server list.
  Ongoing saves go through `POST /me/corrections` (single item), which works
  regardless of the marker — post-migration corrections always reach the
  server.
- **localStorage is namespaced per user** (`ziflo.savedCorrections.<userID>`,
  preferences likewise). "Claimed" means the bulk PUT uploaded the legacy key's
  contents and the server confirmed 2xx. The state table below is the whole
  rule; no other path deletes a legacy key:

  | legacy key | account migrated | user decision | action |
  |---|---|---|---|
  | absent | any | any | nothing |
  | present | false | confirm import | bulk PUT → on 2xx move contents into `ziflo.savedCorrections.<userID>`, delete legacy key |
  | present | false | decline (no "don't ask") | keep legacy key, keep marker unset, prompt next login |
  | present | false | decline + "don't ask" | keep legacy key, set dismiss flag, never prompt again |
  | present | true | any | keep legacy key untouched (never upload, never delete) |
  | claimed | false | n/a (server now migrated) | key already moved; nothing |

  Guest/local-only state lives under the `guest` key and is cleared on logout
  only when no migration claimed it. A user's keys are only read when that
  user id matches the logged-in user, so user B's login can never upload user
  A's data. Documented consequence: on a shared browser, the first person to
  log in with an unmigrated account can claim the legacy data — but only
  after an explicit confirmation naming the data, never silently.
- **Linking notice**: when the Google redirect carries
  `linked_password_cleared=1`, the FE shows a one-time notice: "Password login
  for this email was disabled because the account was linked to Google. Use
  Continue with Google from now on." The FE reads the parameter and
  immediately strips it with `history.replaceState` so a refresh or a
  bookmark does not replay the notice. This is an accepted trade-off (there is
  no password-reset email in this phase), documented in §14.
- **Re-auth return path**: `DELETE /account` may answer `reauth_required`
  (403). The FE then offers "Sign in again", calling
  `/auth/google/start?return=/account` (or the password form) where `return`
  is validated against an internal allowlist — only same-origin relative paths
  from a fixed set (`/`, `/account`, `/settings`) are honoured, so the
  parameter can never become an open redirect.
- **Call time limit**: the `call_time_limit` frame renders as a non-blocking
  notice ("Kai's call ends in about a minute") and the session ends with the
  normal summary, not an error card.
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
misconfigured prod) **and** `CI` is not `true` (its session token must never
land in CI logs).

- `dev@ziflo.local` / password from `ZIFLO_SEED_PASSWORD` (password-only)
- `dev.google@ziflo.local` (google_sub `local-dev-seed`; its session token is
  written to the gitignored file, not printed, for WS/gating tests without a
  real Google round-trip)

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
  closing live WS, WS upgrade rejection without session, one-active-call keyed
  by user id (registry release on disconnect/crash) and daily call/minute
  quota (up-front minute charge, zero-rows close, upgrade-time minute check),
  re-auth requirement for `DELETE /account`, seeder idempotency + env-only
  password + token-to-file + CI refusal, PKCE verifier/nonce round-trip.
  Existing admission and session tests move to an authed fixture (create user
  + session row, attach cookie); no localhost bypass.
- FE: node:test cases for `useAuth` reducer, auth-screen state transitions,
  first-login migration (2xx before local clear; server-wins replacement;
  one-shot via the migrated marker; every row of the §9 state table, including
  already-migrated leave-untouched and decline + "don't ask"), per-user
  localStorage namespacing, `linked_password_cleared` stripped via
  `history.replaceState`, logout clearing state — following the existing
  pure-module test style.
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
- Heartbeat cadence for `call_seconds` (one write per minute is the spec; the
  exact tick offset and final partial-minute rounding are implementation
  details — document the rounding in code).
- A nitro `devProxy` spike with `ws: true` is the first implementation task
  (all dev gating depends on it). The PG16 generated-column spike is **done**
  (see §6), so migration 0001 no longer carries that risk.

## 14. Out of scope, explicitly deferred

- BYOK per-user keys and the per-user limiter tier work.
- Email verification / reset flows (register-time account enumeration via a
  duplicate-email message is an accepted, documented trade-off until then).
- Password recovery after a Google link clears `password_hash`: accepted
  trade-off — the verified Google account is the remaining way in, and there is
  no reset email in this phase. The FE notice (§9) makes the consequence
  visible at the moment it happens.
- Two-way corrections sync with tombstones across devices.
- Anonymous guest sessions.
- Rate limiting beyond the per-IP/per-email auth limits and the existing
  per-IP/per-key admission.
- **Residual risk: unlimited free accounts.** Per-user quotas do not bound the
  total; the effective ceilings are the per-key TPM limiter, the per-IP
  register bucket (3/hour), and optionally `ZIFLO_DAILY_CALLS_GLOBAL` as a
  circuit breaker. Stronger abuse control (email verification, captcha,
  invite codes) is deferred with email verification.
