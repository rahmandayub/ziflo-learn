<script setup lang="ts">
import { computed, onMounted } from 'vue'
import ErrorState from '~/components/chat/ErrorState.vue'
import { t } from '~/utils/i18n'
import { warn } from '~/utils/logger'

const props = defineProps<{
  error: {
    statusCode?: number
    statusMessage?: string
    message?: string
    url?: string
  }
}>()

const isNotFound = computed(
  () => (props.error?.statusCode ?? 0) === 404
)

const errorId = computed(() => {
  const code = props.error?.statusCode ?? 'unknown'
  return `${code}${props.error?.url ? ` · ${props.error.url}` : ''}`
})

onMounted(() => {
  warn('error.page_shown', {
    status_code: props.error?.statusCode ?? 0,
  })
})

const goHome = async () => {
  await clearError({ redirect: '/' })
}

const retry = () => {
  // Re-render the route; Nuxt re-runs setup after clearError.
  clearError()
  if (typeof window !== 'undefined' && !isNotFound.value) {
    window.location.reload()
  }
}
</script>

<template>
  <div class="bg-canvas text-ink min-h-screen flex flex-col">
    <header class="w-full flex items-center justify-start px-6 py-5 shrink-0">
      <div class="flex items-center space-x-2.5">
        <img src="/ziflo-mark.svg" alt="Ziflo mark" class="w-7 h-7 object-contain" />
        <span class="text-xl font-extrabold tracking-tight">Ziflo</span>
      </div>
    </header>
    <main class="flex-1 flex items-center justify-center px-4 pb-12">
      <ErrorState
        v-if="isNotFound"
        variant="not-found"
        :primary-label="t('error.goHome')"
        @primary="goHome"
      />
      <ErrorState
        v-else
        variant="server"
        :detail="props.error?.statusMessage || props.error?.message || undefined"
        :error-id="errorId"
        :primary-label="t('error.retry')"
        :secondary-label="t('error.goHome')"
        @primary="retry"
        @secondary="goHome"
      />
    </main>
  </div>
</template>
