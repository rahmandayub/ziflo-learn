# Spike: Nuxt dev proxy for cookies + WebSocket (2026-11-17)

## Config (committed)

`nuxt.config.ts` — dev-only `nitro.devProxy` (never emitted into `npm run build` output;
verified absent from `.output/server`):

```ts
devServer: { host: '0.0.0.0' },
nitro: {
  devProxy: {
    '/auth': { target: 'http://localhost:8080/auth', changeOrigin: true },
    '/me': { target: 'http://localhost:8080/me', changeOrigin: true },
    '/ws': { target: 'http://localhost:8080/ws', ws: true },
  },
},
```

> **Fix (follow-up, same day).** The committed spike first used key `/ws/live`
> with target `ws://localhost:8080/ws/live`. The bare path worked, but any
> query string 404'd (see Caveat below for the mechanism). The key was widened
> to `/ws` → `http://localhost:8080/ws` so the stripped remainder (`/live?...`)
> re-joins to the exact Go route. All rows in the table below were re-verified
> against this final config.

`Makefile` `dev-backend` exports `ZIFLO_ENV=dev` and
`ZIFLO_ALLOWED_ORIGINS=http://localhost:3000`. The Go backend does not read the
`ZIFLO_*` names yet (it still uses `PORT`/`ALLOWED_ORIGINS`); the exports are
forward-compat for the auth tasks. Local `backend/.env` here sets `PORT=8085`,
so the spike ran the backend with `PORT=8080` in the environment to match the
proxy targets (env overrides `.env`).

## How it was proven

Backend on `:8080` (`PORT=8080 ZIFLO_ENV=dev ZIFLO_ALLOWED_ORIGINS=http://localhost:3000
go run ./cmd/server`), Nuxt dev on `:3000`. A throwaway `/auth/dev-cookie`
route (Set-Cookie `ziflo_session=spike-test-value`, since no auth routes exist
yet) plus temporary upgrade logging were used, then **deleted before commit**
— `git status` shows only `nuxt.config.ts`, `Makefile`, this file.

| # | Command | Result |
|---|---|---|
| 1 | `curl -i http://localhost:3000/auth/dev-cookie` | `200`, body `{"ok":true}`, `set-cookie: ziflo_session=spike-test-value; Path=/; HttpOnly; SameSite=Lax` — identical headers to direct `:8080` call; Go's security headers present, so the response came through the proxy from Go |
| 2 | `curl -i http://localhost:3000/me/usage` | `404` with Go's `Cross-Origin-Resource-Policy: same-origin` headers — routed to Go (no `/me` routes exist yet), not answered by Nuxt |
| 3 | node `ws` client → `ws://localhost:3000/ws/live?lang=English&level=Intermediate`, `Origin: http://localhost:3000`, `Cookie: ziflo_session=spike-test-value` | `open` → `close 1000`; backend logged `[SPIKE] … present=true len=16 query="lang=English&level=Intermediate"` **and** `[SERVER] New client connected … (lang: English, level: Intermediate …)` — handshake reaches Go with cookie **and** query params intact, `ws: true` works for the real app URL shape |
| 3b | same client → bare `ws://localhost:3000/ws/live` | `open` → `close 1000`; no regression on the query-less shape |
| 4 | `npm run build` | passes (`Build complete`); `devProxy` absent from `.output/server` (only pre-existing client-side `localhost:8080` WS fallback strings remain) |

## Caveat (resolved): WS URLs *with* a query string 404'd under the first config

The original key `/ws/live` → target `ws://localhost:8080/ws/live` passed the
bare path but returned `Unexpected server response: 404` for
`/ws/live?lang=English&level=Intermediate`, never reaching the Go handler.

Root cause, read in `node_modules` (`nitropack@2.13.6` → `httpxy`): nitro
strips the `/ws/live` prefix from `req.url` before proxying, then httpxy's
`joinURL(targetPath, outgoingPath)` re-appends the remainder to the target
path. With a query string the remainder is `/?lang=…`, producing upstream
`/ws/live/?lang=…`, which Go's exact `mux.HandleFunc("/ws/live", …)` route
rejects. The bare path works because `joinURL` returns the base unchanged when
the remainder is exactly `/`. HTTP entries are unaffected (`/auth/dev-cookie`
→ strip → `/dev-cookie` → join → `/auth/dev-cookie` — identity).

**Resolution (follow-up, same day):** key widened to `/ws` → target
`http://localhost:8080/ws` (row 3 above re-verified against the final config).
The remainder after stripping is `/live?...`, which re-joins to exactly
`/ws/live?...`. No backend or FE change needed; no residual concern — the proxy
now handles both the bare and query-string shapes the app dials
(`app/composables/useLiveSession.ts` builds same-origin `/ws/live?params`).
