import { createRequire } from 'node:module'

// `make dev` exports PORT from backend/.env (it can be 8085 on this machine).
// The proxy must follow it or /auth/*, /me/* and /ws/* hit a dead port.
const backendPort = process.env.PORT || '8080'

/** Opt-in flag: anything other than an explicit truthy value stays quiet. */
function isTruthyEnv(value: string | undefined): boolean {
  const v = (value || '').trim().toLowerCase()
  return v === '1' || v === 'true' || v === 'yes' || v === 'on'
}

// Nuxt 4 imports PostCSS plugin names as ESM, but `tailwindcss/nesting` is a
// directory without an `exports` map, so Node rejects it with
// ERR_UNSUPPORTED_DIR_IMPORT and drops the plugin (NUXT_B7027). Swapping the
// bare specifier for its resolved file keeps the same plugin, same options.
const require = createRequire(import.meta.url)
const tailwindNestingPath = require.resolve('tailwindcss/nesting')

// https://nuxt.com/docs/api/configuration/nuxt-config
export default defineNuxtConfig({
  compatibilityDate: '2025-07-15',
  devtools: { enabled: false },
  modules: [
    '@nuxtjs/tailwindcss',
    // Runs after @nuxtjs/tailwindcss registers its `modules:done` hook, which
    // is where the bare `tailwindcss/nesting` key is added.
    function tailwindNestingEsmFix(_options, nuxt) {
      nuxt.hook('modules:done', () => {
        const plugins = nuxt.options.postcss?.plugins as Record<string, unknown> | undefined
        if (!plugins || !('tailwindcss/nesting' in plugins)) return
        plugins[tailwindNestingPath] = plugins['tailwindcss/nesting'] ?? {}
        delete plugins['tailwindcss/nesting']
      })
    },
    // @nuxt/vite-builder 4.7.0 still injects the deprecated `css.devSourcemap`
    // key (client + server builds), which Vite 8 warns about. Translate it to
    // `dev.sourcemap.css` and drop the legacy key before Vite resolves the
    // config. An explicitly set `dev.sourcemap.css` always wins; the legacy
    // value only fills an unset slot — mirroring Vite's own fallback rule.
    // Remove this shim once the builder sets the new key itself.
    function cssDevSourcemapCompatFix(_options, nuxt) {
      nuxt.hook('vite:extendConfig', (config) => {
        const legacy = (config as { css?: { devSourcemap?: boolean } }).css?.devSourcemap
        if (legacy === undefined) return
        const dev = ((config as { dev?: unknown }).dev ?? {}) as {
          sourcemap?: boolean | { js?: boolean; css?: boolean }
        }
        if (typeof dev.sourcemap !== 'boolean') {
          dev.sourcemap = { ...dev.sourcemap, css: dev.sourcemap?.css ?? legacy }
        }
        ;(config as { dev?: unknown }).dev = dev
        const css = (config as { css?: Record<string, unknown> }).css
        if (css) delete css.devSourcemap
      })
    },
  ],
  app: {
    head: {
      title: 'Ziflo',
    },
  },
  runtimeConfig: {
    public: {
      // NUXT_PUBLIC_* is baked at build time. Empty in production causes silent
      // wrong-host fallback in useLiveSession (same-origin vs localhost:8080).
      // Set NUXT_PUBLIC_WS_URL at build time for split frontend/backend deploys.
      wsUrl: process.env.NUXT_PUBLIC_WS_URL || '',
      // Verbose manual-VAD turn diagnostics for live acceptance testing.
      // Off unless explicitly truthy. Logs turn ids and timings only — never
      // audio content or transcript text.
      debug: isTruthyEnv(process.env.NUXT_PUBLIC_DEBUG),
    },
  },
  // Transport-level hardening for every rendered response. A strict
  // Content-Security-Policy is intentionally NOT set here: Nuxt inlines
  // hydration data and styles, so a wrong policy would blank the app. Set the
  // CSP at the reverse proxy after testing against the real build.
  routeRules: {
    '/**': {
      headers: {
        'X-Content-Type-Options': 'nosniff',
        'X-Frame-Options': 'DENY',
        'Referrer-Policy': 'strict-origin-when-cross-origin',
        'Permissions-Policy': 'camera=(), geolocation=(), microphone=(self)',
        'Cross-Origin-Opener-Policy': 'same-origin',
      },
    },
  },
  devServer: { host: '0.0.0.0' },
  nitro: {
    devProxy: {
      '/api': { target: `http://localhost:${backendPort}/api`, changeOrigin: true },
      '/auth': { target: `http://localhost:${backendPort}/auth`, changeOrigin: true },
      '/me': { target: `http://localhost:${backendPort}/me`, changeOrigin: true },
      // Key is '/ws', not '/ws/live': nitro strips the matched prefix and
      // re-joins the remainder onto the target path, so a '/ws/live' key turns
      // '/ws/live?lang=…' into upstream '/ws/live/?…' (trailing slash), which
      // Go's exact '/ws/live' route rejects with 404. Do not narrow this key.
      '/ws': { target: `http://localhost:${backendPort}/ws`, ws: true },
    },
  },
})

// Fail-loud at build time when prod build lacks WS URL.
if (process.env.NODE_ENV === 'production' && !process.env.NUXT_PUBLIC_WS_URL) {
  console.warn('[nuxt-config] WARNING: NUXT_PUBLIC_WS_URL is empty in production build — browser will fall back to same-origin /ws/live or localhost:8080')
}
