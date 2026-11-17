<script setup lang="ts">
import LandingView from '~/components/marketing/LandingView.vue'
import { useAuthRouteGuard } from '~/composables/useAuthRouteGuard'
import { t } from '~/utils/i18n'

// Public page: a signed-in visitor belongs on /app.
const { pending } = useAuthRouteGuard('loggedOut')
</script>

<template>
  <!-- Same full-height frame as the page body, so resolving auth does not jump. -->
  <div v-if="pending" class="bg-canvas text-ink h-screen flex flex-col items-center justify-center gap-3" role="status" aria-live="polite">
    <span class="animate-spin w-9 h-9 rounded-full border-2 border-border border-t-coral" aria-hidden="true"></span>
    <p class="text-sm text-ink-muted">{{ t('auth.loading') }}</p>
  </div>
  <div v-else class="bg-canvas text-ink h-screen overflow-y-auto">
    <LandingView />
  </div>
</template>
