/** Opt-in flag: anything other than an explicit truthy value stays quiet. */
function isTruthyEnv(value: string | undefined): boolean {
  const v = (value || '').trim().toLowerCase()
  return v === '1' || v === 'true' || v === 'yes' || v === 'on'
}

// https://nuxt.com/docs/api/configuration/nuxt-config
export default defineNuxtConfig({
  compatibilityDate: '2025-07-15',
  devtools: { enabled: false },
  modules: ['@nuxtjs/tailwindcss'],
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
})

// Fail-loud at build time when prod build lacks WS URL.
if (process.env.NODE_ENV === 'production' && !process.env.NUXT_PUBLIC_WS_URL) {
  console.warn('[nuxt-config] WARNING: NUXT_PUBLIC_WS_URL is empty in production build — browser will fall back to same-origin /ws/live or localhost:8080')
}
