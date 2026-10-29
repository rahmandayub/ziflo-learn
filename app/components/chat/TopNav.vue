<script setup lang="ts">
import { computed, ref, onMounted, onUnmounted } from 'vue'

type NavStatus = 'idle' | 'connecting' | 'reconnecting' | 'listening' | 'speaking' | 'error'

const props = withDefaults(
  defineProps<{
    status: NavStatus | string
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
  (e: 'toggle-settings'): void
  (e: 'request-reset'): void
  (e: 'end-call'): void
}>()

const showMenu = ref(false)

const canHangUp = computed(
  () =>
    props.status === 'connecting' ||
    props.status === 'reconnecting' ||
    props.status === 'listening' ||
    props.status === 'speaking'
)

const statusLabel = computed(() => {
  if (props.status === 'idle') return 'Ended'
  if (props.status === 'speaking') return 'Speaking'
  if (props.status === 'listening') return 'Listening'
  if (props.status === 'connecting') return 'Connecting'
  if (props.status === 'reconnecting') return 'Reconnecting'
  if (props.status === 'error') return 'Error'
  return 'Listening'
})

const onEndClick = () => {
  if (canHangUp.value) {
    emit('end-call')
  } else {
    emit('request-reset')
  }
}

const onDocClick = (e: MouseEvent) => {
  const target = e.target as HTMLElement | null
  if (!target?.closest('#topNavMenuBtn') && !target?.closest('#topNavMenuDropdown')) {
    showMenu.value = false
  }
}

onMounted(() => {
  if (typeof document !== 'undefined') {
    document.addEventListener('click', onDocClick)
  }
})

onUnmounted(() => {
  if (typeof document !== 'undefined') {
    document.removeEventListener('click', onDocClick)
  }
})
</script>

<template>
  <header class="w-full shrink-0 z-40 bg-canvas px-6 py-4 sm:px-10 sm:py-5 border-b border-border/40 select-none">
    <div class="w-full flex items-center justify-between">
      <!-- Left: Brand Logo -->
      <div class="flex items-center space-x-2.5 min-w-0">
        <img
          src="/ziflo-mark.svg"
          alt="Ziflo mark"
          class="w-8 h-8 sm:w-9 sm:h-9 object-contain"
        />
        <span class="text-2xl sm:text-3xl font-extrabold tracking-tight text-ink">Ziflo</span>
      </div>

      <!-- Center: Kai Avatar Identity + Status -->
      <div class="flex items-center space-x-2.5">
        <img
          src="/kai-avatar.png"
          alt="Kai Avatar"
          class="w-9 h-9 sm:w-10 sm:h-10 rounded-full object-cover border border-border/80 shadow-2xs"
        />
        <span class="text-sm sm:text-base font-bold text-ink">{{ persona }}</span>
        <span
          class="w-2 h-2 rounded-full"
          :class="props.status === 'idle' ? 'bg-ink-muted' : 'bg-coral animate-pulse'"
        ></span>
        <span class="text-xs sm:text-sm font-medium text-ink-muted">{{ statusLabel }}</span>
      </div>

      <!-- Right: End Call Pill & More (...) Button -->
      <div class="flex items-center space-x-2 relative">
        <button
          id="hangUpBtn"
          type="button"
          class="px-4 sm:px-5 py-1.5 sm:py-2 rounded-full border border-coral/80 bg-coral/5 hover:bg-coral/15 text-coral text-xs sm:text-sm font-semibold flex items-center space-x-1.5 transition shadow-2xs cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/20"
          :aria-label="canHangUp ? 'End session' : 'Exit to Welcome'"
          :title="canHangUp ? 'End session' : 'Exit to Welcome'"
          @click="onEndClick"
        >
          <svg
            class="w-3.5 h-3.5 stroke-[2.5]"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <path d="M10.68 13.31a16 16 0 0 0 3.41 2.6l1.27-1.27a2 2 0 0 1 2.11-.45 12.84 12.84 0 0 0 2.81.7 2 2 0 0 1 1.72 2v3a2 2 0 0 1-2.18 2 19.79 19.79 0 0 1-8.63-3.07 19.42 19.42 0 0 1-6-6 19.8 19.8 0 0 1-3.11-8.69A2 2 0 0 1 4.1 2h3a2 2 0 0 1 2 1.72 12.84 12.84 0 0 0 .7 2.81 2 2 0 0 1-.45 2.11L8.09 9.91"></path>
            <line x1="22" x2="2" y1="2" y2="22"></line>
          </svg>
          <span>{{ canHangUp ? 'End' : 'Exit' }}</span>
        </button>

        <!-- More (...) button with popup menu -->
        <div class="relative">
          <button
            id="topNavMenuBtn"
            type="button"
            class="w-9 h-9 sm:w-10 sm:h-10 rounded-full border border-border/80 bg-white/60 hover:bg-white text-ink/70 flex items-center justify-center transition shadow-2xs cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/20"
            aria-label="More options"
            title="More options"
            @click="showMenu = !showMenu"
          >
            <svg
              class="w-5 h-5"
              viewBox="0 0 24 24"
              fill="currentColor"
            >
              <circle cx="5" cy="12" r="2" />
              <circle cx="12" cy="12" r="2" />
              <circle cx="19" cy="12" r="2" />
            </svg>
          </button>

          <!-- Dropdown menu -->
          <div
            v-if="showMenu"
            id="topNavMenuDropdown"
            class="absolute right-0 top-12 z-50 w-48 bg-white border border-border rounded-2xl shadow-xl py-1.5 overflow-hidden"
          >
            <button
              class="w-full text-left px-4 py-2.5 text-xs sm:text-sm text-ink hover:bg-slate-50 flex items-center gap-2 cursor-pointer transition"
              @click="showMenu = false; emit('toggle-settings')"
            >
              <span>Settings</span>
            </button>
            <button
              id="menuResetBtn"
              class="w-full text-left px-4 py-2.5 text-xs sm:text-sm text-rose-600 hover:bg-rose-50 flex items-center gap-2 cursor-pointer transition border-t border-border/50"
              @click="showMenu = false; emit('request-reset')"
            >
              <span>Exit to Welcome</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  </header>
</template>
