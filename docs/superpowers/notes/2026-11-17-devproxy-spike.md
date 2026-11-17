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
    '/ws/live': { target: 'ws://localhost:8080/ws/live', ws: true },
  },
},
```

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
| 3 | node `ws` client → `ws://localhost:3000/ws/live`, `Origin: http://localhost:3000`, `Cookie: ziflo_session=spike-test-value` | `open` → `close 1000`; backend logged `[SERVER] New client connected` **and** `[SPIKE] ws upgrade cookie ziflo_session present=true len=16` — handshake reaches Go with the cookie intact, `ws: true` works |
| 4 | `npm run build` | passes (`Build complete`); `devProxy` absent from `.output/server` (only pre-existing client-side `localhost:8080` WS fallback strings remain) |

## Caveat for later tasks: WS URLs *with* a query string 404 through this proxy

`ws://localhost:3000/ws/live?lang=English&level=Intermediate` (the shape the
app actually dials — `main.go` reads `lang/level/voice/persona/topic/style`
from the query) returns `Unexpected server response: 404` and never reaches
the Go handler (no server log line, no Gemini dial).

Root cause, read in `node_modules` (`nitropack@2.13.6` → `httpxy`): nitro
strips the `/ws/live` prefix from `req.url` before proxying, then httpxy's
`joinURL(targetPath, outgoingPath)` re-appends the remainder to the target
path. With a query string the remainder is `/?lang=…`, producing upstream
`/ws/live/?lang=…`, which Go's exact `mux.HandleFunc("/ws/live", …)` route
rejects. The bare path works because `joinURL` returns the base unchanged when
the remainder is exactly `/`. HTTP entries are unaffected (`/auth/dev-cookie`
→ strip → `/dev-cookie` → join → `/auth/dev-cookie` — identity).

This is out of scope for the spike (brief mandates the verbatim config and its
verification used the bare path, which passes), but **every later FE/WS task
must decide one**: e.g. backend trailing-slash-tolerant `/ws/live/` route, FE
connecting without query params, or a proxy `rewrite` once Nitro supports one
for upgrades. Do not silently assume `?lang=…` works through `:3000`.
