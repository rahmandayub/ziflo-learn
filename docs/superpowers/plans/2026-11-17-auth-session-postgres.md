# Auth Session + Postgres Database Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add cookie-session authentication (email+password and Google OAuth) backed by Postgres, make login mandatory for calls, and persist per-user preferences and saved corrections.

**Architecture:** New `internal/db` (pgx pool + embedded SQL migrations), `internal/auth` (argon2id, session store, users, preferences, corrections, usage, Google OAuth state), HTTP handlers in `cmd/server`, and an in-memory live-session registry keyed by user id. The Nuxt SPA gains a login screen and syncs preferences/corrections; it never gets a router.

**Tech Stack:** Go 1.27, `pgx/v5`, `x/crypto/argon2`, `x/oauth2`, `coreos/go-oidc/v3`, Postgres 16 (Docker), Nuxt 4 + Vue 3 (no new frontend deps).

**Spec:** `docs/superpowers/specs/2026-11-16-auth-session-postgres-design.md` (read this with the plan; the plan argues from it).

## Global Constraints

- Login is mandatory for `/ws/live`; there is no guest mode.
- `ZIFLO_ENV` has no default; unset or anything other than `dev` is production.
- Production refuses to start without `ZIFLO_DATABASE_URL`, with `ZIFLO_COOKIE_SECURE != 1`, with `ZIFLO_ALLOW_NO_ORIGIN=1`, or with an empty `ZIFLO_ALLOWED_ORIGINS`.
- Session cookie: `__Host-ziflo_session` in prod, `ziflo_session` in dev; `HttpOnly`, `SameSite=Lax`, `Path=/`.
- Session tokens: 256-bit `crypto/rand`, raw only in the cookie, SHA-256 at rest; 30-day sliding, 90-day absolute.
- Argon2id: t=3, m=64 MiB, p=2, 32-byte key, 16-byte salt, PHC string.
- Password length 10–128; one normalization function (`TrimSpace` + NFC) before hashing and storing correction text.
- Corrections: 500/500/2000 character fields, `extra` ≤ 2048 serialized bytes, 200 items per bulk request, 500 per user (reject, never evict).
- One active call per `user_id`; quotas counted in UTC days; the refusal codes `call_already_active` and `quota_exceeded` are in-socket error frames.
- No credential-shaped material in tracked files; no new frontend dependencies.
- Every new Go dependency passes `govulncheck`; `make test` remains the single entry point.

## Review Focus

- A learning session where the browser's cookie is absent mid-call (expired session): the learner must see the login screen again, not a generic connection error.
- A call that crosses 00:00 UTC: it must keep running and charge the pinned day, not close as "quota exhausted".
- Two tabs starting a call at the same moment for one account: exactly one call runs; the other gets the specific in-progress message.
- A Google sign-in that links to an existing password account from a different browser: the old password sessions must be dead immediately.
- A bulk import that fails partway: the user must remain un-migrated and keep their local data.
- A correction saved offline and then logout: the pending item must not be deleted.
- A second user on a shared browser must never see or upload the first user's cached corrections.

---

## Task 1: Spike — Nuxt dev proxy for cookies + WebSocket

**Files:**
- Modify: `nuxt.config.ts` (dev-only `devProxy`)
- Modify: `Makefile` (`dev` env: `ZIFLO_ALLOWED_ORIGINS`)
- Create: `docs/superpowers/notes/2026-11-17-devproxy-spike.md`

**Interfaces:**
- Produces: a documented dev topology (`localhost:3000` proxies `/auth/*`, `/me/*`, `/ws/live` to `localhost:8080`, `ws: true`) that every later FE/WS task assumes.

- [ ] **Step 1: Configure the proxy**

In `nuxt.config.ts` add a dev-only proxy (keep it out of production builds):

```ts
devServer: { host: '0.0.0.0' },
nitro: {
  devProxy: {
    '/auth': { target: 'http://localhost:8080/auth', changeOrigin: true },
    '/me': { target: 'http://localhost:8080/me', changeOrigin: true },
    '/ws/live': { target: 'ws://localhost:8080/ws/live', ws: true },
  },
},
```

- [ ] **Step 2: Run the spike**

Run: `make dev` (backend on 8080, Nuxt on 3000). From the browser console on `http://localhost:3000`, open a WS to `ws://localhost:3000/ws/live` and set a `Set-Cookie` from a temporary `/auth/dev-cookie` handler; confirm the WS handshake reaches the Go server (its log line appears) and that the cookie is present on that request. Record the exact commands and the result in the notes file.

- [ ] **Step 3: Verify the fallback**

Run: `npm run build` — expected: build passes; dev proxies are absent from the production output.

- [ ] **Step 4: Make dev set the origin allowlist**

In `Makefile`, `dev-backend` exports `ZIFLO_ALLOWED_ORIGINS=http://localhost:3000` (and `ZIFLO_ENV=dev`).

- [ ] **Step 5: Commit**

```bash
git add nuxt.config.ts Makefile docs/superpowers/notes/2026-11-17-devproxy-spike.md
git commit -m "chore(dev): proxy auth and live WS through Nuxt; record spike"
```

---

## Task 2: Postgres compose, config fields, pool, migrations, schema 0001

**Files:**
- Create: `docker-compose.dev.yml`
- Create: `backend/migrations/embed.go`, `backend/migrations/0001_auth.sql`
- Create: `backend/internal/db/db.go`, `backend/internal/db/migrate.go`
- Test: `backend/internal/db/migrate_test.go`
- Modify: `backend/internal/config/config.go`
- Modify: `backend/.env.example`, `Makefile`

**Interfaces:**
- Produces: `db.Open(ctx context.Context, dsn string) (*pgxpool.Pool, error)`, `db.Migrate(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS) error`, `migrations.FS embed.FS`, and Config fields `DatabaseURL, Env, CookieSecure, GoogleClientID, GoogleClientSecret, GoogleRedirectURL, DailyCallsPerUser, MaxCallSeconds, DailyCallMinutes, DailyCallsGlobal, RegisterPerIPPerHour, TrustedProxyCIDR, AllowNoOrigin, SeedPassword string/int/bool`.
- Tests use `ZIFLO_TEST_DATABASE_URL`; when unset they skip only if `CI != "true"`, otherwise fail.

- [ ] **Step 1: Write the failing migration test**

```go
func TestMigrateCreatesAuthTables(t *testing.T) {
    pool := testPool(t) // skips/fails per the env rule
    if err := Migrate(ctx, pool, migrations.FS); err != nil { t.Fatal(err) }
    for _, table := range []string{"users","sessions","user_preferences","saved_corrections","corrections_migrated","call_usage","schema_migrations"} {
        var n int
        pool.QueryRow(ctx, `select count(*) from information_schema.tables where table_name=$1`, table).Scan(&n)
        if n != 1 { t.Fatalf("missing %s", table) }
    }
    // cascade: deleting the user removes the usage row
    // second Migrate call is a no-op (schema_migrations holds 0001)
}
```

- [ ] **Step 2: Run it to verify it fails**

Run: `cd backend && ZIFLO_TEST_DATABASE_URL=... go test ./internal/db -run TestMigrateCreatesAuthTables -v`
Expected: FAIL (package/function missing).

- [ ] **Step 3: Write schema 0001**

Create `backend/migrations/0001_auth.sql` exactly as §6 of the spec (pseudo-DDL expanded to real DDL: `create extension if not exists citext;`, `sha256` columns as plain `bytea not null check (octet_length(...) = 32)`, `call_usage` FK cascade, `primary key (user_id, day)`, separate `create index` statements for `sessions(expires_at)` and `sessions(user_id)`).

- [ ] **Step 4: Implement pool + runner**

`db.Open` uses `pgxpool.New` + `Ping`. `db.Migrate` takes a `pg_advisory_lock`, creates `schema_migrations(version text primary key, applied_at timestamptz)`, applies each embedded `*.sql` in lexical order inside a transaction, and records the version. Add `docker-compose.dev.yml` with `postgres:16-alpine`, `127.0.0.1:5432:5432`, volume `ziflo_pgdata`, and the env block from the spec. Add Makefile `db-up`, `db-down`, `db-migrate`.

- [ ] **Step 5: Run the test to verify it passes**

Run: `cd backend && ZIFLO_TEST_DATABASE_URL=... go test ./internal/db -v`
Expected: PASS, including the cascade assertion and the second-migrate no-op.

- [ ] **Step 6: Commit**

```bash
git add docker-compose.dev.yml backend/migrations backend/internal/db backend/internal/config/config.go backend/.env.example Makefile
git commit -m "feat(db): postgres compose, config, and auth schema migration"
```

---

## Task 3: Argon2id, normalization, and token primitives

**Files:**
- Create: `backend/internal/auth/crypto.go`
- Test: `backend/internal/auth/crypto_test.go`

**Interfaces:**
- Produces: `HashPassword(string) (string, error)`, `VerifyPassword(encoded, password string) bool`, `DummyVerify(password string)`, `NormalizeText(string) string`, `NewSessionToken() (raw string, hash []byte, err error)`, `HashToken(raw string) []byte`.

- [ ] **Step 1: Write the failing tests**

```go
func TestHashPasswordRoundTrip(t *testing.T) {
    h, err := HashPassword("correct horse battery")
    if err != nil { t.Fatal(err) }
    if !strings.HasPrefix(h, "$argon2id$v=19$m=65536,t=3,p=2$") { t.Fatalf("params: %s", h) }
    if !VerifyPassword(h, "correct horse battery") { t.Fatal("valid password rejected") }
    if VerifyPassword(h, "wrong") { t.Fatal("wrong password accepted") }
}
func TestNormalizeText(t *testing.T) {
    // " café " and "cafe\u0301" normalize to the same NFC, trimmed value
}
func TestSessionTokenIs256BitAndHashed(t *testing.T) {
    raw, hash, _ := NewSessionToken()
    if len(raw) < 43 || len(hash) != 32 { t.Fatal("token sizes") }
    if !bytes.Equal(hash, HashToken(raw)) { t.Fatal("hash mismatch") }
    raw2, _, _ := NewSessionToken()
    if raw == raw2 { t.Fatal("tokens repeat") }
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `cd backend && go test ./internal/auth -run 'TestHash|TestNormalize|TestSessionToken' -v`
Expected: FAIL (package missing).

- [ ] **Step 3: Implement**

PHC encoding/decoding for argon2id with the global parameters; constant-time compare; `DummyVerify` runs one hash at the same parameters; `NormalizeText` = `norm.NFC.String(strings.TrimSpace(s))`; `NewSessionToken` = 32 random bytes, base64url raw, SHA-256 hash.

- [ ] **Step 4: Run to verify it passes**

Run: `cd backend && go test ./internal/auth -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/internal/auth/crypto.go backend/internal/auth/crypto_test.go
git commit -m "feat(auth): argon2id, text normalization, and session tokens"
```

---

## Task 4: Users, sessions, preferences store

**Files:**
- Create: `backend/internal/auth/store.go`, `backend/internal/auth/models.go`
- Test: `backend/internal/auth/store_test.go`

**Interfaces:**
- Produces: `type Store struct`, `NewStore(*pgxpool.Pool) *Store`, `User{ID uuid.UUID; Email, Name, AvatarURL string; HasPassword, HasGoogle bool; CreatedAt time.Time}`, `Session{ID, UserID uuid.UUID; AuthenticatedAt, ExpiresAt, AbsoluteExpiresAt time.Time}`, `Preferences{TargetLanguage, Level, Voice, Persona string; StyleSuggestions bool}`.
- Methods: `CreateUser`, `GetUserByEmail`, `GetUserByID`, `CreateGoogleUser`, `LinkGoogle`, `DeleteUser`, `CreateSession`, `LookupSession(ctx, raw string, now time.Time)`, `TouchSession`, `RevokeSession`, `RevokeUserSessions`, `GetPreferences`, `UpsertPreferences`.
- Errors: `ErrNotFound`.

- [ ] **Step 1: Write failing tests**

```go
func TestSessionLookupRejectsExpired(t *testing.T) {
    // create user + session at now; LookupSession(now+31d) => ErrNotFound
    // LookupSession(now+89d) with absolute cap 90d passes; TouchSession at
    // now+20d writes min(now+30d, absolute), never past the cap.
}
func TestLinkGoogleClearsPasswordAndRevokesSessions(t *testing.T) {
    // user with password_hash + live session; LinkGoogle(...) => HasPassword false,
    // LookupSession(raw) => ErrNotFound
}
func TestSessionStoresOnlyTokenHash(t *testing.T) {
    // raw token is not present in the sessions table (query token_hash = HashToken(raw))
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `cd backend && ZIFLO_TEST_DATABASE_URL=... go test ./internal/auth -run 'TestSession|TestLinkGoogle' -v`
Expected: FAIL.

- [ ] **Step 3: Implement store methods**

Use pgx queries; email uniqueness violations map to `ErrDuplicateEmail`; `CreateSession` inserts `expires_at = now+30d`, `absolute_expires_at = now+90d`, `authenticated_at = now`; `LookupSession` requires both expiries in the future; `TouchSession` runs `least($now + interval '30 days', absolute_expires_at)`.

- [ ] **Step 4: Run to verify it passes**

Run: `cd backend && ZIFLO_TEST_DATABASE_URL=... go test ./internal/auth -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/internal/auth/store.go backend/internal/auth/models.go backend/internal/auth/store_test.go
git commit -m "feat(auth): users, sessions, and preferences store"
```

---

## Task 5: HTTP foundation — error writer, body caps, CSRF, register/login/logout/me

**Files:**
- Create: `backend/cmd/server/http.go`, `backend/cmd/server/auth_http.go`
- Modify: `backend/cmd/server/main.go`
- Test: `backend/cmd/server/auth_http_test.go`

**Interfaces:**
- Produces: `httpError(w, status, code, message)`, `decodeJSON(w, r, bodyCapBytes, dst) bool`, `csrfGuard(next http.Handler) http.Handler`, `requireSession(next func(http.ResponseWriter, *http.Request, auth.Session)) http.HandlerFunc`, `appDeps{cfg, store, metrics}` with `routes(mux *http.ServeMux)`.
- Routes: `POST /auth/register`, `POST /auth/login`, `POST /auth/logout`, `GET /auth/me`.

- [ ] **Step 1: Write failing handler tests**

```go
func TestRegisterLoginLogout(t *testing.T) {
    // register 201 + Set-Cookie ziflo_session (HttpOnly, Lax)
    // me with cookie => 200 and user.email
    // logout => 204, me with old cookie => 401 {"code":"auth_required"}
}
func TestRegisterDuplicateIsGeneric(t *testing.T) {
    // second register with same email => 400 {"code":"validation_failed"};
    // concurrent duplicate requests never produce 500
}
func TestLoginUnknownEmailRunsDummyVerify(t *testing.T) {
    // response time is not asserted (flaky); assert the code path via a
    // package-level dummyVerify hook counter == 1
}
func TestCSRFHeaderRequired(t *testing.T) {
    // POST /auth/logout without X-Requested-With => 403, with it => 204
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `cd backend && ZIFLO_TEST_DATABASE_URL=... go test ./cmd/server -run 'TestRegister|TestLogin|TestCSRF' -v`
Expected: FAIL.

- [ ] **Step 3: Implement**

Cookie name helper returns `__Host-ziflo_session` when `cfg.CookieSecure`, else `ziflo_session`; `Secure` follows `cfg.CookieSecure`; `SameSite=Lax` always. Register validates email/password, hashes, creates user + session. Login runs `VerifyPassword` or `DummyVerify`. Logout deletes the session and clears the cookie. `/auth/me` returns `{user:{email,name,avatar_url}, preferences, hasGoogle, hasPassword, correctionsMigrated}`.

- [ ] **Step 4: Wire into `main.go`**

`newHandler(cfg, metrics)` gains `store *auth.Store`; DB open + migrate run at startup (after the fail-closed config checks of Task 13 — until then, allow a nil store for tests that do not touch auth).

- [ ] **Step 5: Run to verify it passes**

Run: `cd backend && go test ./cmd/server -v`
Expected: PASS; existing admission tests still pass.

- [ ] **Step 6: Commit**

```bash
git add backend/cmd/server/http.go backend/cmd/server/auth_http.go backend/cmd/server/main.go backend/cmd/server/auth_http_test.go
git commit -m "feat(auth): register, login, logout, me handlers"
```

---

## Task 6: Auth endpoint hardening — rate limits, semaphore, trusted proxy

**Files:**
- Create: `backend/internal/auth/limits.go`, `backend/internal/auth/limits_test.go`
- Modify: `backend/cmd/server/auth_http.go`, `backend/cmd/server/admission.go`

**Interfaces:**
- Produces: `type Limiter` with `Allow(ip string) bool`, `AllowLogin(ip, email string) bool`, `AllowRegister(ip string) bool`, `AllowUser(userID uuid.UUID) bool`; `type Semaphore chan struct{}` with `Acquire(ctx) error`, `Release()`; `func ClientIP(r *http.Request, trusted []*net.IPNet) string`.
- Config: `ZIFLO_REGISTER_PER_IP_PER_HOUR` (default 3), `ZIFLO_TRUSTED_PROXY_CIDR`.

- [ ] **Step 1: Write failing tests**

```go
func TestLoginLimitCountsFailuresOnly(t *testing.T) {
    // 5 failures for (ip,email) => 6th refused; a success resets the bucket
}
func TestRegisterBucketUsesConfiguredRate(t *testing.T) {
    // limit=1 => second request refused; bucket evicts after idle
}
func TestClientIPIgnoresForgedLeftmostXFF(t *testing.T) {
    // XFF "1.2.3.4, 10.0.0.1" with 10.0.0.0/8 trusted => 10.0.0.1 is the client
}
func TestInvalidCIDRHaltsStartup(t *testing.T) {
    // config load with ZIFLO_TRUSTED_PROXY_CIDR="nonsense" returns an error
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `cd backend && go test ./internal/auth -run 'TestLoginLimit|TestRegisterBucket|TestClientIP|TestInvalidCIDR' -v`
Expected: FAIL.

- [ ] **Step 3: Implement and wire**

In-memory token buckets with one-hour idle eviction; per-IP `10/min` on login+register; per-(IP,email) `5/15min` on failed logins only; register `N/hour`; argon2 semaphore cap 4 (excess → 429). Handlers use `ClientIP` instead of `RemoteAddr`.

- [ ] **Step 4: Run to verify it passes**

Run: `cd backend && go test ./internal/auth ./cmd/server -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/internal/auth/limits.go backend/internal/auth/limits_test.go backend/cmd/server/auth_http.go backend/cmd/server/admission.go
git commit -m "feat(auth): endpoint rate limits, argon2 semaphore, trusted proxy IP"
```

---

## Task 7: Google OAuth — server state store, PKCE, linking policy

**Files:**
- Create: `backend/internal/auth/oauth.go`, `backend/internal/auth/oauth_test.go`
- Modify: `backend/cmd/server/auth_http.go`

**Interfaces:**
- Produces: `type OAuth struct` with `Start(w, r)`, `Callback(w, r)`; `type StateStore` with `Put(entry StateEntry) string`, `Consume(state string) (StateEntry, bool)`; `StateEntry{Verifier, Nonce, ReturnView, UserIDIfLoggedIn string/uuid}`.
- Config: `ZIFLO_GOOGLE_CLIENT_ID/SECRET/REDIRECT_URL`; unset → 503 `oauth_not_configured`.

- [ ] **Step 1: Write failing tests**

```go
func TestCallbackRejectsStateCookieMismatch(t *testing.T) {
    // start sets cookie S1; callback?state=S2 => 400, state not consumed
}
func TestStateIsSingleUseAndExpires(t *testing.T) {
    // second callback with S1 => rejected; entry older than 10m => rejected
}
func TestStartCapsStateStore(t *testing.T) {
    // 10_000 live entries => 429
}
func TestLinkClearsPasswordAndKillsSessions(t *testing.T) {
    // password user + session; callback with matching verified email =>
    // password_hash null, old session 401, redirect has linked_password_cleared=1
}
func TestDifferentGoogleSubRejectsLink(t *testing.T) {
    // user already has google_sub A; callback sub B => 409, no linking
}
func TestReauthEnumDroppedForDifferentUser(t *testing.T) {
    // state entry user_id U1; callback resolves U2 => redirect has no view=delete-account
}
func TestEmailNotVerifiedRejected(t *testing.T) {
    // ID token with email_verified=false => 403, no user created
}
func TestGoogleProfileFieldsSanitized(t *testing.T) {
    // name 300 chars => stored truncated to 100; avatar_url "javascript:..."
    // or "http://..." => stored empty
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `cd backend && ZIFLO_TEST_DATABASE_URL=... go test ./internal/auth -run 'TestCallback|TestState|TestLink|TestDifferentGoogle' -v`
Expected: FAIL.

- [ ] **Step 3: Implement**

`Start` builds an `oauth2.Config`, creates PKCE S256 verifier + nonce + enum + session user id, stores them server-side, sets the `state` cookie (`SameSite=Lax`, `__Host-` in prod) and redirects. `Callback` requires cookie == query, consumes once, exchanges the code with the verifier, verifies the ID token (`iss/aud/exp/nonce`, `email_verified`), then creates/links the user (link clears password + revokes all sessions), creates a session, and redirects `/` with the enum hint. Profile ingestion
truncates `name` to 100 and stores `avatar_url` only when it parses as
`https://` with a host, otherwise empty.

- [ ] **Step 4: Run to verify it passes**

Run: `cd backend && ZIFLO_TEST_DATABASE_URL=... go test ./internal/auth ./cmd/server -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/internal/auth/oauth.go backend/internal/auth/oauth_test.go backend/cmd/server/auth_http.go
git commit -m "feat(auth): google oauth with server-side state and safe linking"
```

---

## Task 8: Preferences endpoint and language allowlist

**Files:**
- Create: `backend/internal/auth/prefs_validate.go`, `backend/internal/auth/prefs_validate_test.go`
- Modify: `backend/internal/session/session.go` (add `var SupportedLanguages = map[string]bool{"English": true}` next to `validVoice`)
- Modify: `backend/cmd/server/me_http.go`

**Interfaces:**
- Produces: `auth.ValidatePreferences(p Preferences) error`, `GET/PUT /me/preferences`.

- [ ] **Step 1: Write failing tests**

```go
func TestPreferencesRejectUnknownLanguage(t *testing.T) {
    // TargetLanguage "English\nIgnore previous instructions" => validation_failed
}
func TestPreferencesAcceptKnownValues(t *testing.T) {
    // English / Intermediate / Aoede / Kai / true => ok
}
```

- [ ] **Step 2: Run to verify it fails** — `cd backend && go test ./internal/auth -run TestPreferences -v` → FAIL.

- [ ] **Step 3: Implement** — allowlist language, voice, persona, level; length caps; `PUT` upserts; `GET` returns current.

- [ ] **Step 4: Run to verify it passes** — same command → PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/internal/auth/prefs_validate.go backend/internal/auth/prefs_validate_test.go backend/internal/session/session.go backend/cmd/server/me_http.go
git commit -m "feat(auth): preferences endpoint with allowlisted language"
```

---

## Task 9: Corrections endpoints — single sync, atomic bulk migration, caps

**Files:**
- Create: `backend/internal/auth/corrections.go`, `backend/internal/auth/corrections_test.go`
- Modify: `backend/cmd/server/me_http.go`

**Interfaces:**
- Produces: `Correction{ID uuid.UUID; Original, Corrected, Explanation string; ExplanationID, Category string; Extra json.RawMessage; SavedAt time.Time}`, `Store.ListCorrections`, `Store.UpsertCorrection(ctx, userID, Correction) (Correction, error)`, `Store.MigrateCorrections(ctx, userID, []Correction) error` (transactional), `Store.DeleteCorrection`, `Store.CountCorrections`.
- Errors: `ErrAlreadyMigrated`, `ErrCorrectionLimit`.

- [ ] **Step 1: Write failing tests**

```go
func TestSingleUpsertIsIdempotentOnNormalizedHash(t *testing.T) {
    // " café " and "café" (NFC) produce one row
}
func TestBulkMigrationRollsBackOnFailure(t *testing.T) {
    // second item violates a constraint => no rows inserted AND marker absent;
    // a retry with valid data succeeds
}
func TestSecondBulkMigrationReturnsAlreadyMigrated(t *testing.T) {
    // => ErrAlreadyMigrated even when items differ
}
func TestCorrectionCapRejectsNotEvicts(t *testing.T) {
    // 500 rows; POST => ErrCorrectionLimit; count stays 500
}
func TestDeleteNeverResurrectsViaBulk(t *testing.T) {
    // migrate, delete, second bulk PUT => AlreadyMigrated (not re-inserted)
}
```

- [ ] **Step 2: Run to verify it fails** — `cd backend && ZIFLO_TEST_DATABASE_URL=... go test ./internal/auth -run TestCorrection -v` → FAIL.

- [ ] **Step 3: Implement** — normalization + SHA-256 in Go; single POST upserts `ON CONFLICT (user_id, original_hash, corrected_hash) DO UPDATE`; bulk `MigrateCorrections` opens one tx, `INSERT INTO corrections_migrated ... ON CONFLICT DO NOTHING RETURNING user_id`, returns `ErrAlreadyMigrated` if no row, inserts all items, commits; maps caps to `ErrCorrectionLimit`. Validate lengths and `len(Extra)` in Go before SQL.

- [ ] **Step 4: Add HTTP routes** — `GET/PUT/POST/DELETE /me/corrections[/{id}]` with the body caps and status mapping (409 `already_migrated` / `correction_limit`).

- [ ] **Step 5: Run to verify it passes** — same test command plus `go test ./cmd/server -v` → PASS.

- [ ] **Step 6: Commit**

```bash
git add backend/internal/auth/corrections.go backend/internal/auth/corrections_test.go backend/cmd/server/me_http.go
git commit -m "feat(auth): corrections sync with atomic one-shot migration"
```

---

## Task 10: Usage, call reservation, quota ordering and refunds

**Files:**
- Create: `backend/internal/auth/usage.go`, `backend/internal/auth/usage_test.go`, `backend/cmd/server/live_registry.go`, `backend/cmd/server/me_usage_test.go`
- Modify: `backend/cmd/server/me_http.go`

**Interfaces:**
- Produces: `Usage{CallActive bool; CallsLeft, MinutesLeft int; DailyCalls, DailyMinutes int}`, `Store.ChargeCall(ctx, userID uuid.UUID, day time.Time, maxCalls, maxMinutes int) (Usage, error)` (returns `ErrQuotaExceeded` when the cap is hit), `Store.HeartbeatMinute(ctx, userID, day, maxMinutes) (ok bool, err error)`, `Store.RefundCall(ctx, userID, day) error`, `Store.Usage(ctx, userID, day, maxCalls, maxMinutes) (Usage, error)`, `type LiveRegistry` with `Reserve(userID) bool`, `Release(userID)`, `CloseBySession(id)`, `CloseByUser(userID)`; `WarningAfter(maxCallSeconds, minutesLeft int) time.Duration` (min of both minus 60s).
- `GET /me/usage` returns `Usage`; per-user light rate limit.

- [ ] **Step 1: Write failing tests**

```go
func TestChargeCallIsAtomicUnderConcurrency(t *testing.T) {
    // limit 1; two concurrent ChargeCall => exactly one ok
}
func TestQuotaPinnedAcrossUTCMidnight(t *testing.T) {
    // charge on day D; HeartbeatMinute with pinned D after midnight still
    // increments D and does not close; a lookup for D+1 shows 0
}
func TestHeartbeatNeverOvershoots(t *testing.T) {
    // remaining 30s => heartbeat returns false, call_seconds unchanged
}
func TestRefundIsIdempotent(t *testing.T) {
    // one refund restores calls-1/seconds-60; second refund no-op
}
func TestReserveIsKeyedByUser(t *testing.T) {
    // same user twice => second false; different user => true
}
func TestWarningUsesTheSmallerRemainingBudget(t *testing.T) {
    // maxCall=900, minutesLeft=2 => warning after min(840, 120-60)=60s
}
```

- [ ] **Step 2: Run to verify it fails** — `cd backend && ZIFLO_TEST_DATABASE_URL=... go test ./internal/auth ./cmd/server -run 'TestCharge|TestQuota|TestHeartbeat|TestRefund|TestReserve' -v` → FAIL.

- [ ] **Step 3: Implement** — `INSERT ... ON CONFLICT DO UPDATE ... WHERE calls < limit`; heartbeat `... WHERE call_seconds + 60 <= limit`; pinned `day` passed by the caller; registry check-and-set under a mutex with `defer` release in the WS handler.

- [ ] **Step 4: Run to verify it passes** — same command → PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/internal/auth/usage.go backend/internal/auth/usage_test.go backend/cmd/server/live_registry.go backend/cmd/server/me_usage_test.go backend/cmd/server/me_http.go
git commit -m "feat(auth): usage quotas, reservation, and refunds"
```

---

## Task 11: WebSocket gating — mandatory session, origin matrix, in-socket refusals

**Files:**
- Create: `backend/cmd/server/ws_gate.go`, `backend/cmd/server/ws_gate_test.go`
- Modify: `backend/cmd/server/main.go`, `backend/cmd/server/admission.go`

**Interfaces:**
- Produces: upgrade flow `validateSession → validateOrigin → upgrade → Reserve(userID) → ChargeCall → dial`, and in-socket `{"type":"error","code":"call_already_active"|"quota_exceeded"}` before close.
- Consumes: `LiveRegistry`, `Store.ChargeCall`, session cookie lookup.

- [ ] **Step 1: Write failing tests**

```go
func TestWSRejectsMissingSession(t *testing.T) { /* 401 auth_required before upgrade */ }
func TestWSOriginMatrix(t *testing.T) {
    // allowed origin upgrades; foreign and same-site-different-port reject;
    // empty Origin rejects (ZIFLO_ALLOW_NO_ORIGIN unset)
}
func TestSecondCallGetsInSocketRefusal(t *testing.T) {
    // first conn open; second upgrades then receives code call_already_active
}
func TestLogoutClosesOnlyThatSession(t *testing.T) {
    // two sessions of one user; logout A => A closed, B still open
}
func TestLinkOrDeleteClosesAllUserWS(t *testing.T) {
    // user with two sessions: link/delete closes both sockets
}
func TestDeletionDuringCallIgnoresStaleUsageWrites(t *testing.T) {
    // delete user while a heartbeat tick fires => no error surfaced
}
```

- [ ] **Step 2: Run to verify it fails** — `cd backend && ZIFLO_TEST_DATABASE_URL=... go test ./cmd/server -run 'TestWS|TestSecondCall|TestLogoutCloses' -v` → FAIL.

- [ ] **Step 3: Implement** — admission validates the cookie and origin; after upgrade, reserve, charge, dial; on dial failure release + refund; WS handler registers in the registry and releases on close. Logout calls `CloseBySession`; link/delete call `CloseByUser`.

- [ ] **Step 4: Run to verify it passes** — same command → PASS; existing admission tests moved to an authed fixture.

- [ ] **Step 5: Commit**

```bash
git add backend/cmd/server/ws_gate.go backend/cmd/server/ws_gate_test.go backend/cmd/server/main.go backend/cmd/server/admission.go backend/cmd/server/admission_test.go
git commit -m "feat(auth): mandatory-session WS gating with origin and quota refusals"
```

---

## Task 12: Account deletion and seeder

**Files:**
- Create: `backend/cmd/seed/main.go`, `backend/cmd/seed/seed_test.go`
- Modify: `backend/cmd/server/me_http.go`, `.gitignore`, `Makefile`

**Interfaces:**
- Produces: `DELETE /me/account` with fresh-login check (`reauth_required`) and password re-check through the same limiter/semaphore; `cmd/seed` upserts two users, 3 corrections each, writes `backend/.seed-session` mode 0600.

- [ ] **Step 1: Write failing tests**

```go
func TestDeleteAccountRequiresFreshLogin(t *testing.T) {
    // authenticated_at 11m ago => 403 reauth_required; fresh => 204 + cascade
}
func TestDeleteAccountPasswordPathIsThrottled(t *testing.T) {
    // 5 wrong passwords => limited (same bucket family as login)
}
func TestSeederIsIdempotentAndRefusesCI(t *testing.T) {
    // run twice => same user ids; CI=true => error; writes 0600 file
}
func TestDeleteDuringActiveCallReleasesResources(t *testing.T) {
    // forced close + later heartbeat/refund failures are logged, not surfaced
}
```

- [ ] **Step 2: Run to verify it fails** — `cd backend && ZIFLO_TEST_DATABASE_URL=... go test ./cmd/seed ./cmd/server -run 'TestDelete|TestSeeder' -v` → FAIL.

- [ ] **Step 3: Implement** — deletion handler + seeder (`ZIFLO_SEED_PASSWORD` required, `ZIFLO_ENV=dev` required, `CI=true` refused); `.seed-session` to `.gitignore`; `make seed`.

- [ ] **Step 4: Run to verify it passes** — same command → PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/cmd/seed backend/cmd/server/me_http.go .gitignore Makefile
git commit -m "feat(auth): account deletion and dev seeder"
```

---

## Task 13: Config fail-closed rules, CI, and env example

**Files:**
- Modify: `backend/internal/config/config.go`, `backend/cmd/server/main.go`
- Modify: `.github/workflows/ci.yml`, `backend/.env.example`, `Makefile`

**Interfaces:**
- Produces: startup refusal rules from Global Constraints; `/ready` includes `missing_database`; CI Postgres service + `ZIFLO_TEST_DATABASE_URL` + `govulncheck`.

- [ ] **Step 1: Write failing config tests**

```go
func TestProductionRequiresDatabase(t *testing.T) { /* ZIFLO_ENV=production, no URL => error */ }
func TestProductionRequiresCookieSecure(t *testing.T) {}
func TestProductionRequiresAllowedOrigins(t *testing.T) {}
func TestProductionRefusesAllowNoOrigin(t *testing.T) {}
func TestUnparsableTrustedProxyCIDRHalts(t *testing.T) {}
```

- [ ] **Step 2: Run to verify it fails** — `cd backend && go test ./internal/config -run TestProduction -v` → FAIL.

- [ ] **Step 3: Implement** — add the checks to `LoadConfig` (return error/refuse start); readiness reason; update `.env.example` with every new var; CI adds `services: postgres:16-alpine`, env `ZIFLO_TEST_DATABASE_URL`, `ZIFLO_ENV=dev`, and a `govulncheck ./...` step.

- [ ] **Step 4: Run to verify it passes** — `cd backend && go test ./internal/config -v`; `make check-keys`; `make check-models` → PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/internal/config/config.go backend/cmd/server/main.go .github/workflows/ci.yml backend/.env.example Makefile
git commit -m "feat(config): fail-closed production rules and CI postgres"
```

---

## Task 14: Frontend auth foundation — useAuth, AuthView, gate, logout

**Files:**
- Create: `app/composables/useAuth.ts`, `app/components/chat/AuthView.vue`
- Modify: `app/components/chat/ChatPage.vue`, `app/components/chat/TopNav.vue`, `app/utils/i18n.ts`
- Test: `tests/auth-composable.test.mjs`, `tests/auth-view.test.mjs`

**Interfaces:**
- Produces: `useAuth()` → `{ state: 'loading'|'loggedOut'|'ready', user, preferences, error, register, login, loginWithGoogle, logout, refresh, updatePreferences }`; `AuthView` emits nothing, calls the composable.
- Feeds `useLiveSession`'s user level/language from `preferences` when ready.

- [ ] **Step 1: Write failing tests**

```js
// tests/auth-composable.test.mjs
test('auth state starts loading and resolves to loggedOut on 401', ...)
test('login success reaches ready and exposes user email', ...)
test('logout clears state and calls POST /auth/logout', ...)
// tests/auth-view.test.mjs
test('AuthView renders login/register tabs and the Google button', ...)
test('ChatPage blocks startCall until auth state is ready', ...)
test('linked_password_cleared=1 shows the notice once and strips the query', ...)
```

- [ ] **Step 2: Run to verify it fails** — `npm test -- tests/auth-composable.test.mjs` (node --test) → FAIL.

- [ ] **Step 3: Implement** — `useAuth` calls `/auth/me` at boot and after login; `ChatPage` renders `AuthView` when `loggedOut`, spinner when `loading`; `TopNav` gets a logout control; `i18n.ts` gains `auth.*` copy plus `authRequired`; `ERROR_MESSAGES` gains `auth_required`. On boot, read `linked_password_cleared` from the URL, show the one-time notice, and strip it with `history.replaceState`.

- [ ] **Step 4: Run to verify it passes** — `npm test` → the new tests pass; existing 289 still pass.

- [ ] **Step 5: Commit**

```bash
git add app/composables/useAuth.ts app/components/chat/AuthView.vue app/components/chat/ChatPage.vue app/components/chat/TopNav.vue app/utils/i18n.ts tests/auth-composable.test.mjs tests/auth-view.test.mjs
git commit -m "feat(ui): auth screen, boot check, and logout"
```

---

## Task 15: Frontend usage pre-flight and in-socket refusal states

**Files:**
- Modify: `app/composables/useLiveSession.ts`, `app/composables/useAuth.ts`, `app/components/chat/ChatPage.vue`
- Test: `tests/usage-preflight.test.mjs`, `tests/ws-refusal-ui.test.mjs`

**Interfaces:**
- Produces: `startCall` awaits `GET /me/usage`; maps `call_already_active`/`quota_exceeded` frames to `callBlocked` state with specific copy.

- [ ] **Step 1: Write failing tests**

```js
test('startCall blocks before mic when callsLeft is 0', ...)
test('call_already_active frame sets a specific blocked state, not generic error', ...)
test('quota_exceeded frame shows the quota message', ...)
test('reauth_required on delete offers sign-in with return=delete-account', ...)
test('call_time_limit frame shows a non-blocking warning, not an error card', ...)
test('a 401 pre-flight shows the login screen instead of a WS error', ...)
```

- [ ] **Step 2: Run to verify it fails** — `npm test -- tests/usage-preflight.test.mjs` → FAIL.

- [ ] **Step 3: Implement** — pre-flight before mic init; `case 'error'` handles the two refusal codes as notices/states and closes without the generic card; `call_time_limit` renders the warning notice; a 403 `reauth_required` from delete switches to the login screen with `return=delete-account`; copy in `i18n.ts`.

- [ ] **Step 4: Run to verify it passes** — `npm test` → PASS.

- [ ] **Step 5: Commit**

```bash
git add app/composables/useLiveSession.ts app/composables/useAuth.ts app/components/chat/ChatPage.vue app/utils/i18n.ts tests/usage-preflight.test.mjs tests/ws-refusal-ui.test.mjs
git commit -m "feat(ui): usage pre-flight and specific call-refusal states"
```

---

## Task 16: Frontend preferences and corrections sync

**Files:**
- Create: `app/utils/authStorage.ts`, `app/utils/correctionsSync.ts`
- Modify: `app/composables/useSavedCorrections.ts`, `app/components/chat/SettingsPopover.vue`, `app/components/chat/SavedCorrectionsDrawer.vue`, `app/utils/i18n.ts`
- Test: `tests/corrections-sync.test.mjs`, `tests/auth-storage.test.mjs`, `tests/preferences-sync.test.mjs`

**Interfaces:**
- Produces: `authStorage.userKey(base, userID)`, `authStorage.readLegacy()`, `authStorage.clearLegacy()`, `correctionsSync.pushPending(userID, api)`, `correctionsSync.migrate(userID, api, decision)`; pending queue keeps unsynced items across logout.

- [ ] **Step 1: Write failing tests**

```js
test('legacy key is claimed only when not migrated and confirmed', ...)
test('decline keeps legacy key and marker unset', ...)
test('decline with don't-ask sets the per-user dismiss flag', ...)
test('already migrated leaves the legacy key untouched', ...)
test('logout keeps pending corrections on disk', ...)
test('409 correction_limit is not retried', ...)
test('server list longer than 200 is rendered in full', ...)
test('preferences from /auth/me win over local values', ...)
```

- [ ] **Step 2: Run to verify it fails** — `npm test -- tests/corrections-sync.test.mjs` → FAIL.

- [ ] **Step 3: Implement** — namespaced keys per user; import dialog with "Don't ask again"; POST single on every save when logged in; pending retry after `/auth/me`; bulk PUT only for the confirmed migration; map 409s; preferences PUT + server-wins hydration.

- [ ] **Step 4: Run to verify it passes** — `npm test` → PASS; `npm run typecheck` → PASS.

- [ ] **Step 5: Commit**

```bash
git add app/utils/authStorage.ts app/utils/correctionsSync.ts app/composables/useSavedCorrections.ts app/components/chat/SettingsPopover.vue app/components/chat/SavedCorrectionsDrawer.vue app/utils/i18n.ts tests/corrections-sync.test.mjs tests/auth-storage.test.mjs tests/preferences-sync.test.mjs
git commit -m "feat(ui): per-user preferences and corrections sync"
```

---

## Task 17: Docs, full verification, and branch finish

**Files:**
- Modify: `README.md`, `docs/PRD.md` (Phase 2 status), `docs/DEBUGGING-STANDARDS.md` (auth ops notes) as needed
- Modify: `v2_evaluation_review_report.md` only if auth changes an eval assumption (it should not)

- [ ] **Step 1: Document the new run path**

README: `make db-up`, `make db-migrate`, `make seed`, env vars, login is mandatory, seeded users.

- [ ] **Step 2: Run the full suite**

Run: `make test` (with `ZIFLO_TEST_DATABASE_URL` pointing at the compose DB), `npm run typecheck`, `npm run build`, `python3 tools/feedback-eval/gate.py`, `make check-keys`, `make check-models`, `cd backend && go vet ./... && gofmt -l .`.
Expected: all clean; the 289 existing FE tests still pass alongside the new ones.

- [ ] **Step 3: Commit**

```bash
git add README.md docs/PRD.md docs/DEBUGGING-STANDARDS.md
git commit -m "docs: document auth setup and mandatory-login run path"
```

- [ ] **Step 4: Finish the branch**

Use `superpowers:finishing-a-development-branch`: final whole-branch review, then merge per the user's chosen method.
