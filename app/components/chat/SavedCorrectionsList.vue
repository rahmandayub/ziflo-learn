<script setup lang="ts">
import { computed } from 'vue'
import { useAuth } from '~/composables/useAuth'
import { useSavedCorrections } from '~/composables/useSavedCorrections'
import { t } from '~/utils/i18n'

const emit = defineEmits<{
  (e: 'remove', id: string): void
}>()

const { items } = useSavedCorrections()
const auth = useAuth()

const pendingCount = computed(() => items.value.filter((item) => item.pending).length)
const syncLabel = computed(() =>
  auth.state.value === 'ready' ? 'Synced to your account.' : 'Stored on this device only.'
)

const formatDate = (timestamp: number): string => {
  try {
    const date = new Date(timestamp)
    return date.toLocaleDateString(undefined, {
      month: 'short',
      day: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    })
  } catch {
    return ''
  }
}

defineExpose({ items, pendingCount, syncLabel })
</script>

<template>
  <div>
    <!-- Privacy / sync notice -->
    <div class="px-4 py-2.5 bg-amber-50/70 border-b border-amber-200/60 text-xs text-amber-900">
      <div class="flex items-center space-x-1.5">
        <svg class="w-3.5 h-3.5 text-amber-700 shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
          <rect width="18" height="11" x="3" y="11" rx="2" ry="2"/>
          <path d="M7 11V7a5 5 0 0 1 10 0v4"/>
        </svg>
        <span>{{ syncLabel }}</span>
        <span v-if="pendingCount">· {{ pendingCount }} pending</span>
      </div>
    </div>

    <!-- Items List: full server list, never truncated to the old 200 cap -->
    <div class="p-4 space-y-3.5">
      <div v-if="items.length === 0" class="flex flex-col items-center justify-center text-center p-6 space-y-3">
        <div class="w-12 h-12 rounded-full bg-slate-100 text-ink-muted flex items-center justify-center">
          <svg class="w-6 h-6 stroke-[1.5]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
            <path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"/>
          </svg>
        </div>
        <h3 class="text-sm font-semibold text-ink">No saved corrections yet</h3>
        <p class="text-xs text-ink-muted max-w-xs leading-relaxed">
          Tap the bookmark icon on any correction tip during your conversations to save it here for future review.
        </p>
      </div>

      <template v-else>
        <div
          v-for="item in items"
          :key="item.id"
          class="bg-canvas border border-border rounded-2xl p-4 shadow-2xs space-y-2 hover:border-border/80 transition"
        >
          <div class="flex items-start justify-between gap-2">
            <div class="space-y-1 flex-1 min-w-0">
              <!-- Strikethrough original -->
              <div class="text-xs text-ink-muted flex items-center gap-1.5">
                <span class="line-through decoration-rose-500 font-medium">{{ item.original }}</span>
                <span class="text-ink-muted select-none">→</span>
                <span class="text-sm font-bold text-coral bg-coral-soft px-1.5 py-0.2 rounded">{{ item.corrected }}</span>
              </div>
            </div>

            <!-- Delete button -->
            <button
              type="button"
              class="min-w-[44px] min-h-[44px] p-1 rounded-full text-ink-muted hover:text-rose-600 hover:bg-rose-50 transition cursor-pointer flex items-center justify-center focus:outline-none focus:ring-2 focus:ring-coral/40"
              title="Remove from saved"
              :aria-label="`Remove saved correction for ${item.original}`"
              @click="emit('remove', item.id)"
            >
              <svg class="w-4 h-4 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
                <path d="M3 6h18M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/>
              </svg>
            </button>
          </div>

          <!-- Explanation -->
          <p v-if="item.explanation" class="text-xs text-ink/80 leading-relaxed font-normal pt-1 border-t border-border/50">
            {{ item.explanation }}
          </p>

          <p v-if="item.pending" class="text-[11px] text-amber-700">{{ t('corrections.pending') }}</p>
          <p v-if="item.limitExceeded" class="text-[11px] text-rose-700">{{ t('corrections.limitReached') }}</p>

          <div class="text-[10px] text-ink-muted/70 text-right pt-0.5">
            {{ formatDate(item.savedAt) }}
          </div>
        </div>
      </template>
    </div>
  </div>
</template>
