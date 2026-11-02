<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { t } from '~/utils/i18n'

type Variant = 'offline' | 'server' | 'not-found'

const props = withDefaults(
  defineProps<{
    variant?: Variant
    title?: string
    description?: string
    /** Extra technical line (e.g. mapped server message). Never raw payload alone. */
    detail?: string
    /** Correlation id shown in collapsible Details for support. */
    errorId?: string
    primaryLabel?: string
    primaryLoading?: boolean
    primaryDisabled?: boolean
    secondaryLabel?: string
    compact?: boolean
    autofocusPrimary?: boolean
  }>(),
  {
    variant: 'server',
    primaryLoading: false,
    primaryDisabled: false,
    compact: false,
    autofocusPrimary: true,
  }
)

const emit = defineEmits<{
  (e: 'primary'): void
  (e: 'secondary'): void
}>()

const resolvedTitle = computed(() => {
  if (props.title) return props.title
  if (props.variant === 'offline') return t('error.offline.title')
  if (props.variant === 'not-found') return t('error.notfound.title')
  return t('error.server.title')
})

const resolvedDescription = computed(() => {
  if (props.description) return props.description
  if (props.variant === 'offline') return t('error.offline.body')
  if (props.variant === 'not-found') return t('error.notfound.body')
  return t('error.server.body')
})

const resolvedPrimaryLabel = computed(() => {
  if (props.primaryLabel) return props.primaryLabel
  return t('error.retry')
})

const primaryBtn = ref<HTMLButtonElement | null>(null)

onMounted(() => {
  if (props.autofocusPrimary && props.primaryDisabled === false) {
    // Don't steal focus from typing targets; full-page errors are the main case.
    const active = typeof document !== 'undefined' ? document.activeElement : null
    if (active instanceof HTMLElement) {
      const tag = active.tagName.toUpperCase()
      if (tag === 'INPUT' || tag === 'TEXTAREA' || active.isContentEditable) return
    }
    primaryBtn.value?.focus({ preventScroll: true })
  }
})

const headingId = computed(() => `error-title-${props.variant}`)
const descId = computed(() => `error-desc-${props.variant}`)
</script>

<template>
  <!-- Compact: inline card for in-call server errors (replaces rose box) -->
  <div
    v-if="compact"
    role="alert"
    aria-live="polite"
    :aria-labelledby="headingId"
    :aria-describedby="descId"
    class="w-full p-4 rounded-xl bg-surface border border-border text-ink flex items-start gap-2.5 text-left shadow-2xs"
  >
    <span aria-hidden="true" class="mt-0.5 shrink-0 w-8 h-8 rounded-full flex items-center justify-center" :class="variant === 'offline' ? 'bg-yellow-soft' : variant === 'not-found' ? 'bg-coral-soft' : 'bg-surface-soft'">
      <!-- offline -->
      <svg v-if="variant === 'offline'" class="w-4 h-4 text-ink-muted" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
        <line x1="2" x2="22" y1="2" y2="22" />
        <path d="M8.5 16.5a5 5 0 0 1 7 0" /><path d="M5 12.9a10 10 0 0 1 3.6-2.3" /><path d="M19 12.9a10 10 0 0 0-1.8-1.3" /><path d="M12 20h.01" />
      </svg>
      <!-- not-found -->
      <svg v-else-if="variant === 'not-found'" class="w-4 h-4 text-coral" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
        <circle cx="12" cy="12" r="10" /><polygon points="16.24 7.76 14.12 14.12 7.76 16.24 9.88 9.88 16.24 7.76" />
      </svg>
      <!-- server -->
      <svg v-else class="w-4 h-4 text-ink-muted" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
        <rect x="2" y="3" width="20" height="7" rx="2" /><rect x="2" y="14" width="20" height="7" rx="2" /><line x1="6" x2="6.01" y1="6.5" y2="6.5" /><line x1="6" x2="6.01" y1="17.5" y2="17.5" />
      </svg>
    </span>
    <div class="leading-relaxed min-w-0 flex-1">
      <h2 :id="headingId" class="font-semibold text-sm mb-0.5">{{ resolvedTitle }}</h2>
      <p :id="descId" class="text-xs text-ink-muted">{{ resolvedDescription }}</p>
      <p v-if="detail" class="text-xs text-ink-muted mt-1">{{ detail }}</p>
      <slot name="extra" />
      <div class="flex flex-wrap items-center gap-2 mt-3">
        <button
          ref="primaryBtn"
          type="button"
          :disabled="primaryDisabled || primaryLoading"
          class="min-h-[48px] px-6 py-3 rounded-full bg-coral hover:bg-[#ff5538] disabled:opacity-50 disabled:cursor-not-allowed text-white font-medium text-sm flex items-center gap-2 shadow-2xs transition-colors focus:outline-none focus:ring-2 focus:ring-coral/40"
          @click="emit('primary')"
        >
          <svg v-if="primaryLoading" class="w-4 h-4 animate-spin" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" aria-hidden="true">
            <path d="M21 12a9 9 0 1 1-6.2-8.56" stroke-linecap="round" />
          </svg>
          {{ primaryLoading ? t('error.retrying') : resolvedPrimaryLabel }}
        </button>
        <button
          v-if="secondaryLabel"
          type="button"
          class="min-h-[48px] px-4 py-2 text-xs font-semibold text-ink-muted hover:text-ink rounded-full transition-colors focus:outline-none focus:ring-2 focus:ring-coral/40"
          @click="emit('secondary')"
        >
          {{ secondaryLabel }}
        </button>
      </div>
      <details v-if="errorId && variant === 'server'" class="mt-2 text-xs text-ink-muted">
        <summary class="cursor-pointer select-none focus:outline-none focus:ring-2 focus:ring-coral/40 rounded">{{ t('error.details') }}</summary>
        <p class="mt-1 font-mono">Error ID: {{ errorId }}</p>
      </details>
    </div>
  </div>

  <!-- Full: centered takeover for offline-at-startup and error.vue -->
  <div
    v-else
    role="alert"
    aria-live="polite"
    :aria-labelledby="headingId"
    :aria-describedby="descId"
    class="w-full max-w-[560px] mx-auto grid place-items-center text-center px-[clamp(2rem,5vw,4rem)] py-8 gap-3"
  >
    <div aria-hidden="true" class="w-[140px] h-[140px] rounded-full border border-border flex items-center justify-center bg-surface" :class="variant === 'offline' ? '!bg-yellow-soft' : variant === 'not-found' ? '!bg-coral-soft' : '!bg-surface-soft'">
      <!-- offline: cloud-off -->
      <svg v-if="variant === 'offline'" class="w-16 h-16 text-ink-muted" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
        <line x1="2" x2="22" y1="2" y2="22" />
        <path d="M17.5 19a4.5 4.5 0 0 0 .42-8.98 6 6 0 0 0-7.23-4.65 6.5 6.5 0 0 0-4.34 10.2" />
        <path d="M8.5 16.5a5 5 0 0 1 7 0" />
      </svg>
      <!-- not-found: compass -->
      <svg v-else-if="variant === 'not-found'" class="w-16 h-16 text-coral" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
        <circle cx="12" cy="12" r="10" />
        <polygon points="16.24 7.76 14.12 14.12 7.76 16.24 9.88 9.88 16.24 7.76" />
      </svg>
      <!-- server: stack -->
      <svg v-else class="w-16 h-16 text-ink-muted" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
        <rect x="2" y="3" width="20" height="7" rx="2" />
        <rect x="2" y="14" width="20" height="7" rx="2" />
        <line x1="6" x2="6.01" y1="6.5" y2="6.5" stroke-width="2.5" />
        <line x1="6" x2="6.01" y1="17.5" y2="17.5" stroke-width="2.5" />
      </svg>
    </div>
    <h1 :id="headingId" tabindex="-1" class="font-display text-2xl sm:text-[28px] font-bold tracking-tight text-ink outline-none">{{ resolvedTitle }}</h1>
    <p :id="descId" class="text-sm sm:text-[15px] text-ink-muted max-w-[38ch] leading-relaxed">{{ resolvedDescription }}</p>
    <p v-if="detail" class="text-xs text-ink-muted max-w-[38ch]">{{ detail }}</p>
    <slot name="extra" />
    <div class="flex flex-col sm:flex-row items-center gap-2 mt-2">
      <button
        ref="primaryBtn"
        type="button"
        :disabled="primaryDisabled || primaryLoading"
        class="min-h-[48px] px-8 py-3 rounded-full bg-coral hover:bg-[#ff5538] disabled:opacity-50 disabled:cursor-not-allowed text-white font-medium text-sm flex items-center gap-2 shadow-2xs transition-colors focus:outline-none focus:ring-2 focus:ring-coral/40"
        @click="emit('primary')"
      >
        <svg v-if="primaryLoading" class="w-4 h-4 animate-spin" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" aria-hidden="true">
          <path d="M21 12a9 9 0 1 1-6.2-8.56" stroke-linecap="round" />
        </svg>
        {{ primaryLoading ? t('error.retrying') : resolvedPrimaryLabel }}
      </button>
      <button
        v-if="secondaryLabel"
        type="button"
        class="min-h-[48px] px-4 py-2 text-sm font-semibold text-ink-muted hover:text-ink rounded-full transition-colors focus:outline-none focus:ring-2 focus:ring-coral/40"
        @click="emit('secondary')"
      >
        {{ secondaryLabel }}
      </button>
    </div>
    <details v-if="errorId && variant === 'server'" class="mt-1 text-xs text-ink-muted">
      <summary class="cursor-pointer select-none focus:outline-none focus:ring-2 focus:ring-coral/40 rounded">{{ t('error.details') }}</summary>
      <p class="mt-1 font-mono">Error ID: {{ errorId }}</p>
    </details>
  </div>
</template>

<style scoped>
@media (prefers-reduced-motion: reduce) {
  .animate-spin {
    animation: none !important;
  }
}
</style>
