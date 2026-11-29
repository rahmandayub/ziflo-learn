# BYOK + Staging — Implementation Plan

Spec: `docs/superpowers/specs/2026-11-18-byok-staging-design.md`

## Steps

1. **Crypto** — `auth.SecretBox` (AES-256-GCM), KEK parsing, unit tests for
   round trip, tamper rejection, AAD binding, wrong-key rejection.
2. **Migration** — `0002_user_api_keys.sql`; migration runner test still passes.
3. **Store** — `SetUserAPIKey` / `GetUserAPIKey` / `DeleteUserAPIKey` /
   `GetUserAPIKeyMeta`; DB-backed tests.
4. **Config** — `KeyEncryptionKey`, `StaticDir`; validation rules; env example.
5. **Session** — `SetCredentials(userID, keyHash, apiKey)`; replace every
   `s.cfg.GeminiAPIKey` read; `key_required` guard.
6. **Dial errors** — carry the HTTP status from the handshake so an invalid key
   maps to `upstream_invalid_key`.
7. **Limiter wiring** — build one process limiter from config and inject it;
   remove the dead `rateLimitConfigFor` path.
8. **WS gate** — resolve + decrypt the key before charging; refusal frames.
9. **HTTP** — `/me/api-key` handlers, `has_api_key` in `/auth/me`.
10. **Frontend** — auth composable, settings block, call gate, copy.
11. **Serve static** — Go file server with SPA fallback and security headers.
12. **Staging artefacts** — Dockerfile, compose, runbook, `.dockerignore`.
13. **Docs** — README, PRD status, `.env.example`, ROLLOUT checklist.
14. **Verify** — backend race tests, frontend tests, typecheck, generate,
    image build, compose up, end-to-end smoke.
