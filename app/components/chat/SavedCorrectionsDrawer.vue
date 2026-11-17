<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useAuth } from '~/composables/useAuth'
import {
  useSavedCorrections,
  setCurrentUser,
  setSyncApi,
  retryPending,
  type SavedCorrection,
} from '~/composables/useSavedCorrections'
import { readLegacy, hasDismissedImport, userIDFromAuth } from '~/utils/authStorage'
import {
  createCorrectionsApi,
  migrate,
  setActiveUser,
} from '~/utils/correctionsSync'
import { t } from '~/utils/i18n'

const props = defineProps<{
  open: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
}>()

const { items, remove, clear } = useSavedCorrections()
const showClearConfirm = ref(false)
const auth = useAuth()
const api = createCorrectionsApi()
setSyncApi(api)

const showImport = ref(false)
const dontAsk = ref(false)
const importBusy = ref(false)
const importFailed = ref(false)
const currentUID = ref('')

const pendingCount = computed(() => items.value.filter((item) => item.pending).length)
const syncLabel = computed(() =>
  auth.state.value === 'ready' ? 'Synced to your account.' : 'Stored on this device only.'
)

const maybeOfferImport = (userID: string) => {
  if (!userID || auth.correctionsMigrated.value) return
  const legacy = readLegacy()
  if (!legacy || legacy.length === 0) return
  if (hasDismissedImport(userID)) return
  importFailed.value = false
  showImport.value = true
}

// Auth state drives the per-user namespace. Logout clears in-memory state
// only; disk keys are never touched by setCurrentUser(null).
watch(
  () => [auth.state.value, auth.user.value, auth.correctionsMigrated.value] as const,
  async ([state]) => {
    if (state === 'ready') {
      const userID = userIDFromAuth(auth.user.value)
      if (userID) {
        currentUID.value = userID
        setCurrentUser(userID)
        setActiveUser(userID)
        await retryPending()
        maybeOfferImport(userID)
        return
      }
    }
    currentUID.value = ''
    setCurrentUser(null)
    setActiveUser(null)
    showImport.value = false
  },
  { immediate: true }
)

// Refresh the full server list whenever the drawer is opened.
watch(
  () => props.open,
  (open) => {
    if (open && currentUID.value) void retryPending()
  }
)

const decideImport = async (accept: boolean) => {
  if (!currentUID.value || importBusy.value) return
  importBusy.value = true
  const result = await migrate(currentUID.value, api, {
    import: accept,
    dontAsk: dontAsk.value,
  })
  importBusy.value = false
  showImport.value = false
  dontAsk.value = false
  importFailed.value = result.status === 'failed'
  if (result.status === 'migrated' || result.status === 'already-migrated') {
    await auth.refresh()
    await retryPending()
  }
}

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

const onClearAll = () => {
  clear()
  showClearConfirm.value = false
}
</script>

<template>
  <div v-if="props.open" class="fixed inset-0 z-50 overflow-hidden" role="dialog" aria-modal="true" aria-labelledby="drawerTitle">
    <!-- Backdrop -->
    <div
      class="fixed inset-0 bg-slate-900/30 backdrop-blur-xs transition-opacity"
      aria-hidden="true"
      @click="emit('close')"
    ></div>

    <div class="fixed inset-y-0 right-0 max-w-full flex pl-10">
      <div class="w-screen max-w-md bg-surface shadow-2xl flex flex-col border-l border-border">
        <!-- Header -->
        <div class="p-5 border-b border-border flex items-center justify-between bg-canvas">
          <div class="flex items-center space-x-2.5">
            <div class="w-8 h-8 rounded-full bg-coral/10 text-coral flex items-center justify-center">
              <svg class="w-4 h-4 stroke-[2.5]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
                <path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"/>
              </svg>
            </div>
            <div>
              <h2 id="drawerTitle" class="text-base font-bold text-ink">Saved Corrections</h2>
              <p class="text-xs text-ink-muted">
                {{ items.length }} saved {{ items.length === 1 ? 'item' : 'items' }}
                <span v-if="pendingCount">· {{ pendingCount }} pending</span>
              </p>
            </div>
          </div>

          <button
            type="button"
            class="p-2 rounded-full text-ink-muted hover:text-ink hover:bg-slate-100 transition cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/40"
            aria-label="Close saved corrections"
            @click="emit('close')"
          >
            <svg class="w-5 h-5 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
              <path d="M18 6 6 18M6 6l12 12" stroke-linecap="round" stroke-linejoin="round"/>
            </svg>
          </button>
        </div>

        <!-- Privacy / sync notice -->
        <div class="px-5 py-2.5 bg-amber-50/70 border-b border-amber-200/60 flex items-center justify-between text-xs text-amber-900">
          <div class="flex items-center space-x-1.5">
            <svg class="w-3.5 h-3.5 text-amber-700 shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <rect width="18" height="11" x="3" y="11" rx="2" ry="2"/>
              <path d="M7 11V7a5 5 0 0 1 10 0v4"/>
            </svg>
            <span>{{ syncLabel }}</span>
          </div>

          <button
            v-if="items.length > 0 && !showClearConfirm"
            type="button"
            class="text-rose-600 hover:text-rose-800 font-semibold underline cursor-pointer"
            @click="showClearConfirm = true"
          >
            Clear all
          </button>
        </div>

        <!-- Clear all confirmation banner -->
        <div v-if="showClearConfirm" class="p-3 bg-rose-50 border-b border-rose-200 flex items-center justify-between text-xs text-rose-800">
          <span>Delete all saved corrections?</span>
          <div class="flex items-center space-x-2">
            <button
              type="button"
              class="px-2.5 py-1 rounded bg-rose-600 hover:bg-rose-700 text-white font-semibold cursor-pointer"
              @click="onClearAll"
            >
              Confirm
            </button>
            <button
              type="button"
              class="px-2.5 py-1 rounded border border-rose-300 text-rose-800 hover:bg-rose-100 cursor-pointer"
              @click="showClearConfirm = false"
            >
              Cancel
            </button>
          </div>
        </div>

        <!-- Items List: full server list, never truncated to the old 200 cap -->
        <div class="flex-1 overflow-y-auto p-4 sm:p-5 space-y-3.5">
          <div v-if="items.length === 0" class="h-full flex flex-col items-center justify-center text-center p-6 space-y-3">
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
                  class="p-1 rounded-full text-ink-muted hover:text-rose-600 hover:bg-rose-50 transition cursor-pointer"
                  title="Remove from saved"
                  :aria-label="`Remove saved correction for ${item.original}`"
                  @click="remove(item.id)"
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
    </div>
  </div>

  <!-- First-login import dialog: the ONLY path that claims the legacy key. -->
  <div v-if="showImport" class="fixed inset-0 z-[60] bg-slate-900/40 backdrop-blur-xs flex items-center justify-center p-4" role="dialog" aria-modal="true" aria-labelledby="importTitle">
    <div class="w-full max-w-sm rounded-2xl bg-white p-6 shadow-2xl space-y-4">
      <h2 id="importTitle" class="text-base font-bold text-slate-800">{{ t('corrections.importTitle') }}</h2>
      <p class="text-sm text-slate-600 leading-relaxed">{{ t('corrections.importBody') }}</p>
      <label class="flex items-center space-x-2 text-sm text-slate-700 cursor-pointer">
        <input v-model="dontAsk" type="checkbox" class="h-4 w-4" />
        <span>{{ t('corrections.importDontAsk') }}</span>
      </label>
      <div class="flex items-center justify-end space-x-2 pt-1">
        <button
          type="button"
          class="px-3 py-2 rounded-xl border border-slate-200 text-sm font-semibold text-slate-700 hover:bg-slate-50 cursor-pointer"
          :disabled="importBusy"
          @click="decideImport(false)"
        >
          {{ t('corrections.importDecline') }}
        </button>
        <button
          type="button"
          class="px-3 py-2 rounded-xl bg-coral text-white text-sm font-semibold hover:opacity-90 cursor-pointer disabled:opacity-50"
          :disabled="importBusy"
          @click="decideImport(true)"
        >
          {{ t('corrections.importConfirm') }}
        </button>
      </div>
      <p v-if="importFailed" class="text-xs text-rose-700">{{ t('corrections.importFailed') }}</p>
    </div>
  </div>
</template>
