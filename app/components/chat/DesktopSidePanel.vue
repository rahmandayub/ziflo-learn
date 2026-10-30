<script setup lang="ts">
import { computed, ref } from 'vue'
import type { ChatMsg } from '~/composables/useLiveSession'
import { useSavedCorrections } from '~/composables/useSavedCorrections'

const props = defineProps<{
  messages: ChatMsg[]
}>()

const emit = defineEmits<{
  (e: 'open-saved'): void
}>()

const isCollapsed = ref(false)
const { isSaved, toggle } = useSavedCorrections()

const sessionCorrections = computed(() =>
  props.messages.filter((m) => m.role === 'user' && m.correction && !m.hidden)
)

const toggleSave = (m: ChatMsg) => {
  if (!m.correction) return
  toggle({
    original: m.correction.original,
    corrected: m.correction.replacement,
    explanation: m.feedback,
  })
}
</script>

<template>
  <!-- Rendered only on wide screens (>= 1200px / xl breakpoint) -->
  <aside
    class="hidden xl:flex flex-col border-l border-border/80 bg-surface/80 backdrop-blur-xs transition-all duration-300 shrink-0 h-full overflow-hidden select-none"
    :class="isCollapsed ? 'w-14' : 'w-72 2xl:w-80'"
    aria-label="Practice notes and corrections side panel"
  >
    <!-- Header with Collapse Toggle -->
    <div class="p-3.5 border-b border-border/70 flex items-center justify-between">
      <div v-if="!isCollapsed" class="flex items-center space-x-2 min-w-0">
        <span class="text-base select-none">📝</span>
        <h2 class="text-xs font-bold uppercase tracking-wider text-ink">Live Notes</h2>
      </div>

      <button
        type="button"
        class="p-1.5 rounded-lg text-ink-muted hover:text-ink hover:bg-slate-100 transition cursor-pointer mx-auto"
        :title="isCollapsed ? 'Expand panel' : 'Collapse panel'"
        :aria-label="isCollapsed ? 'Expand panel' : 'Collapse panel'"
        @click="isCollapsed = !isCollapsed"
      >
        <svg
          class="w-4 h-4 stroke-[2] transition-transform duration-200"
          :class="isCollapsed ? 'rotate-180' : ''"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
        >
          <path d="m9 18 6-6-6-6" stroke-linecap="round" stroke-linejoin="round"/>
        </svg>
      </button>
    </div>

    <!-- Collapsed View Indicator -->
    <div v-if="isCollapsed" class="flex-1 flex flex-col items-center py-6 space-y-4">
      <div class="relative">
        <span class="text-lg select-none">💡</span>
        <span
          v-if="sessionCorrections.length > 0"
          class="absolute -top-1 -right-1.5 w-4 h-4 rounded-full bg-coral text-white text-[10px] font-bold flex items-center justify-center"
        >
          {{ sessionCorrections.length }}
        </span>
      </div>

      <button
        type="button"
        class="p-2 rounded-xl text-ink-muted hover:text-coral hover:bg-coral-soft transition cursor-pointer"
        title="Open Saved Corrections"
        @click="emit('open-saved')"
      >
        <svg class="w-5 h-5 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
          <path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"/>
        </svg>
      </button>
    </div>

    <!-- Expanded View Content -->
    <div v-else class="flex-1 overflow-y-auto p-4 space-y-5">
      <!-- Live Corrections Section -->
      <div class="space-y-2.5">
        <div class="flex items-center justify-between">
          <h3 class="text-xs font-bold uppercase tracking-wider text-ink-muted">
            Corrections ({{ sessionCorrections.length }})
          </h3>

          <button
            type="button"
            class="text-[11px] font-semibold text-coral hover:underline cursor-pointer"
            @click="emit('open-saved')"
          >
            Saved list →
          </button>
        </div>

        <div v-if="sessionCorrections.length === 0" class="p-3.5 rounded-xl bg-canvas border border-border/70 text-center">
          <p class="text-xs text-ink-muted">No errors yet! Speaking fluently.</p>
        </div>

        <div v-else class="space-y-2">
          <div
            v-for="msg in sessionCorrections"
            :key="'panel-' + msg.id"
            class="p-3 rounded-xl bg-canvas border border-border text-xs space-y-1.5 shadow-2xs"
          >
            <div class="flex items-start justify-between gap-1.5">
              <div class="space-y-0.5">
                <span class="line-through decoration-rose-500 text-ink-muted font-medium">{{ msg.correction?.original }}</span>
                <span class="mx-1 text-ink-muted">→</span>
                <span class="font-bold text-coral">{{ msg.correction?.replacement }}</span>
              </div>

              <button
                type="button"
                class="p-1 rounded text-ink-muted hover:text-coral transition cursor-pointer"
                :title="isSaved(msg.correction!.original, msg.correction!.replacement) ? 'Saved' : 'Save'"
                @click="toggleSave(msg)"
              >
                <svg
                  class="w-3.5 h-3.5"
                  :class="isSaved(msg.correction!.original, msg.correction!.replacement) ? 'fill-coral text-coral' : 'stroke-[2] text-ink-muted'"
                  viewBox="0 0 24 24"
                  stroke="currentColor"
                >
                  <path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"/>
                </svg>
              </button>
            </div>

            <p v-if="msg.feedback" class="text-[11px] text-ink-muted leading-snug">
              {{ msg.feedback }}
            </p>
          </div>
        </div>
      </div>

      <!-- Quick Helpful Reference -->
      <div class="p-3.5 rounded-2xl bg-amber-50/80 border border-amber-200/70 space-y-1 text-xs">
        <span class="font-bold text-amber-950 block">Speaking Tip</span>
        <p class="text-amber-800 leading-relaxed text-[11px]">
          Keep your answers to 1-2 complete sentences. Kai will naturally bounce questions back to you!
        </p>
      </div>
    </div>
  </aside>
</template>

