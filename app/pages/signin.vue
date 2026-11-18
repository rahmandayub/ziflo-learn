<script setup lang="ts">
import AuthView from '~/components/auth/AuthView.vue'
import { useAuthRouteGuard } from '~/composables/useAuthRouteGuard'
import { t } from '~/utils/i18n'

// Signed-out page: a visitor with a session belongs on /app.
const { pending } = useAuthRouteGuard('loggedOut')

// Display hint only: `?tab=register` opens the register tab, anything else
// (including no query) opens login. AuthView still owns every tab change.
const route = useRoute()
const initialTab = computed(() => (route.query.tab === 'register' ? 'register' : 'login'))

// The hint is spent once AuthView has been seeded with it, so drop `tab` from
// the URL in place: Back then returns to the landing page instead of replaying
// a `?tab=register` that no longer describes the visible tab. Only `tab` goes;
// every other query param (linked_password_cleared, view, ...) survives.
const router = useRouter()
onMounted(() => {
  if (!import.meta.client) return
  watchEffect(
    () => {
      if (pending.value || route.query.tab === undefined) return
      router.replace({ query: { ...route.query, tab: undefined } })
    },
    { flush: 'post' }
  )
})
</script>

<template>
  <!-- Same full-height frame as the page body, so resolving auth does not jump. -->
  <div v-if="pending" class="bg-canvas text-ink h-screen flex flex-col items-center justify-center gap-3" role="status" aria-live="polite">
    <span class="animate-spin w-9 h-9 rounded-full border-2 border-border border-t-coral" aria-hidden="true"></span>
    <p class="text-sm text-ink-muted">{{ t('auth.loading') }}</p>
  </div>
  <!-- AuthView centres itself; the page only supplies the full-height canvas. -->
  <div v-else class="bg-canvas text-ink h-screen flex flex-col">
    <AuthView :initial-tab="initialTab" />
  </div>
</template>
