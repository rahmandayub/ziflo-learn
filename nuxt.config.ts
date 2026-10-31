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
    },
  },
})

// Fail-loud at build time when prod build lacks WS URL.
if (process.env.NODE_ENV === 'production' && !process.env.NUXT_PUBLIC_WS_URL) {
  console.warn('[nuxt-config] WARNING: NUXT_PUBLIC_WS_URL is empty in production build — browser will fall back to same-origin /ws/live or localhost:8080')
}
