<script setup lang="ts">
import { computed, ref } from 'vue'
import type { ConversationState } from '~/composables/useLiveSession'
import { useSavedCorrections } from '~/composables/useSavedCorrections'

type NavStatus = 'idle' | 'connecting' | 'reconnecting' | 'listening' | 'speaking' | 'error'

const props = withDefaults(
  defineProps<{
    status: NavStatus | string
    conversationState?: ConversationState | string
    persona?: string
    targetLanguage?: string
    userLevel?: string
  }>(),
  {
    persona: 'Kai',
    targetLanguage: 'English',
    userLevel: 'Intermediate',
  }
)

const emit = defineEmits<{
  (e: 'request-reset'): void
  (e: 'end-call'): void
  (e: 'open-saved'): void
}>()

const { items: savedItems } = useSavedCorrections()
const savedCount = computed(() => savedItems.value.length)
const savedBadgeText = computed(() => (savedCount.value > 9 ? '9+' : String(savedCount.value)))

const showConfirmEnd = ref(false)

const canHangUp = computed(
  () =>
    props.status === 'connecting' ||
    props.status === 'reconnecting' ||
    props.status === 'listening' ||
    props.status === 'speaking' ||
    props.conversationState === 'listening' ||
    props.conversationState === 'ai_speaking' ||
    props.conversationState === 'thinking'
)

const activeState = computed(() => {
  if (props.conversationState) return props.conversationState
  if (props.status === 'speaking') return 'ai_speaking'
  return props.status
})

const statusLabel = computed(() => {
  switch (activeState.value) {
    case 'ai_speaking':
      return `${props.persona} is speaking…`
    case 'thinking':
      return 'Thinking…'
    case 'listening':
      return 'Listening…'
    case 'idle':
      return canHangUp.value ? 'Ready' : 'Ended'
    case 'muted':
      return 'Muted'
    case 'connecting':
      return 'Connecting…'
    case 'reconnecting':
      return 'Reconnecting…'
    case 'error':
      return 'Error'
    default:
      return 'Listening…'
  }
})

const statusDotClass = computed(() => {
  switch (activeState.value) {
    case 'ai_speaking':
      return 'bg-sky-500 animate-pulse'
    case 'thinking':
      return 'bg-amber-500 animate-pulse'
    case 'listening':
      return 'bg-coral animate-pulse'
    case 'muted':
      return 'bg-rose-400'
    case 'connecting':
    case 'reconnecting':
      return 'bg-amber-400 animate-pulse'
    case 'error':
      return 'bg-rose-600'
    case 'idle':
    default:
      return 'bg-ink-muted'
  }
})

const onEndClick = () => {
  if (canHangUp.value) {
    showConfirmEnd.value = true
  } else {
    emit('request-reset')
  }
}

const confirmEnd = () => {
  showConfirmEnd.value = false
  emit('end-call')
}

const cancelEnd = () => {
  showConfirmEnd.value = false
}
</script>

<template>
  <header class="w-full shrink-0 z-40 bg-canvas px-4 py-3 sm:px-10 sm:py-5 border-b border-border/40 select-none pt-[max(0.75rem,env(safe-area-inset-top))]">
    <div class="w-full flex items-center justify-between gap-2">
      <!-- Left Zone: Brand Logo (desktop) + Kai Avatar Identity + Status -->
      <div class="flex items-center space-x-2 sm:space-x-3 min-w-0 flex-1">
        <!-- Brand Logo on desktop (hidden on mobile below md) -->
        <div class="hidden md:flex items-center space-x-2 shrink-0">
          <img
            src="/ziflo-mark.svg"
            alt="Ziflo mark"
            class="w-8 h-8 sm:w-9 sm:h-9 object-contain"
          />
          <span class="text-2xl sm:text-3xl font-extrabold tracking-tight text-ink">Ziflo</span>
        </div>

        <!-- Kai Avatar + Status Indicator (always visible, truncated if space-constrained) -->
        <div class="flex items-center space-x-2 sm:space-x-2.5 min-w-0 flex-1" role="status" :aria-label="`Tutor status: ${statusLabel}`">
          <img
            src="/kai-avatar.png"
            alt="Kai Avatar"
            class="w-9 h-9 sm:w-10 sm:h-10 rounded-full object-cover border border-border/80 shadow-2xs shrink-0"
          />
          <span class="text-sm sm:text-base font-bold text-ink shrink-0">{{ persona }}</span>
          <span
            class="w-2.5 h-2.5 rounded-full transition-colors duration-200 shrink-0"
            :class="statusDotClass"
            aria-hidden="true"
          ></span>
          <span class="text-xs sm:text-sm font-semibold text-ink-muted truncate min-w-0 flex-1">{{ statusLabel }}</span>
        </div>
      </div>

      <!-- Right Zone: Saved Corrections & End / Exit Pill Button -->
      <div class="flex items-center space-x-2 sm:space-x-2.5 shrink-0">
        <button
          id="topSavedBtn"
          type="button"
          class="w-11 h-11 rounded-full border border-border bg-white hover:bg-slate-50 text-ink flex items-center justify-center transition shadow-2xs cursor-pointer relative focus:outline-none focus:ring-2 focus:ring-coral/20"
          title="Saved corrections"
          :aria-label="savedCount > 0 ? `Saved corrections, ${savedCount} items` : 'Saved corrections, 0 items'"
          @click="emit('open-saved')"
        >
          <svg class="w-4 h-4 text-coral stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
            <path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"/>
          </svg>
          <span
            v-if="savedCount > 0"
            class="absolute -top-1 -right-1 min-w-[18px] h-[18px] px-1 rounded-full bg-coral text-white text-[10px] font-bold flex items-center justify-center shadow-xs pointer-events-none"
          >
            {{ savedBadgeText }}
          </span>
        </button>

        <button
          id="hangUpBtn"
          type="button"
          class="min-h-[44px] min-w-[44px] px-3 sm:px-5 py-2 rounded-full border border-rose-300 bg-rose-50/70 hover:bg-rose-100 text-rose-700 text-xs sm:text-sm font-semibold flex items-center justify-center space-x-1.5 transition shadow-2xs cursor-pointer focus:outline-none focus:ring-2 focus:ring-rose-400"
          :aria-label="canHangUp ? 'End session' : 'Exit to Welcome'"
          :title="canHangUp ? 'End session' : 'Exit to Welcome'"
          @click="onEndClick"
        >
          <svg
            class="w-3.5 h-3.5 stroke-[2.5] shrink-0"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <path d="M10.68 13.31a16 16 0 0 0 3.41 2.6l1.27-1.27a2 2 0 0 1 2.11-.45 12.84 12.84 0 0 0 2.81.7 2 2 0 0 1 1.72 2v3a2 2 0 0 1-2.18 2 19.79 19.79 0 0 1-8.63-3.07 19.42 19.42 0 0 1-6-6 19.8 19.8 0 0 1-3.11-8.69A2 2 0 0 1 4.1 2h3a2 2 0 0 1 2 1.72 12.84 12.84 0 0 0 .7 2.81 2 2 0 0 1-.45 2.11L8.09 9.91"></path>
            <line x1="22" x2="2" y1="2" y2="22"></line>
          </svg>
          <span class="hidden min-[400px]:inline">{{ canHangUp ? 'End' : 'Exit' }}</span>
        </button>
      </div>
    </div>

    <!-- Confirmation Dialog for End Session (Priority 4) -->
    <div
      v-if="showConfirmEnd"
      class="fixed inset-0 z-50 bg-slate-900/40 backdrop-blur-xs flex items-center justify-center p-4"
      role="alertdialog"
      aria-modal="true"
      aria-labelledby="confirmEndTitle"
      aria-describedby="confirmEndDesc"
      @click="cancelEnd"
    >
      <div
        class="bg-surface rounded-2xl border border-border p-6 max-w-sm w-full shadow-2xl space-y-4"
        @click.stop
      >
        <div class="flex items-center gap-3 text-rose-700">
          <div class="w-10 h-10 rounded-full bg-rose-100 flex items-center justify-center shrink-0">
            <svg class="w-5 h-5 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
              <path d="M10.68 13.31a16 16 0 0 0 3.41 2.6l1.27-1.27a2 2 0 0 1 2.11-.45 12.84 12.84 0 0 0 2.81.7 2 2 0 0 1 1.72 2v3a2 2 0 0 1-2.18 2 19.79 19.79 0 0 1-8.63-3.07 19.42 19.42 0 0 1-6-6 19.8 19.8 0 0 1-3.11-8.69A2 2 0 0 1 4.1 2h3a2 2 0 0 1 2 1.72 12.84 12.84 0 0 0 .7 2.81 2 2 0 0 1-.45 2.11L8.09 9.91"></path>
              <line x1="22" x2="2" y1="2" y2="22"></line>
            </svg>
          </div>
          <h3 id="confirmEndTitle" class="text-base font-bold text-ink">End session?</h3>
        </div>

        <p id="confirmEndDesc" class="text-sm text-ink/75 leading-relaxed">
          Are you sure you want to end this speaking practice? Your practice summary will be displayed.
        </p>

        <div class="flex items-center justify-end gap-2.5 pt-2">
          <button
            type="button"
            class="px-4 py-2 rounded-full border border-border text-sm font-semibold text-ink hover:bg-surface-soft transition cursor-pointer focus:outline-none focus:ring-2 focus:ring-slate-300"
            @click="cancelEnd"
          >
            Cancel
          </button>
          <button
            id="confirmEndBtn"
            type="button"
            class="px-5 py-2 rounded-full bg-rose-600 hover:bg-rose-700 text-white text-sm font-semibold transition cursor-pointer shadow-sm focus:outline-none focus:ring-2 focus:ring-rose-400"
            @click="confirmEnd"
          >
            End session
          </button>
        </div>
      </div>
    </div>
  </header>
</template>
