<script setup lang="ts">
import { nextTick, onMounted, ref } from 'vue'

const emit = defineEmits<{
  (e: 'cancel'): void
  (e: 'confirm'): void
}>()

const cancelBtnRef = ref<HTMLButtonElement | null>(null)

onMounted(() => {
  nextTick(() => cancelBtnRef.value?.focus())
})
</script>

<template>
  <div
    id="resetConfirmModal"
    role="dialog"
    aria-modal="true"
    aria-labelledby="resetTitle"
    class="fixed inset-0 z-50 bg-slate-900/50 backdrop-blur-xs flex items-center justify-center p-4"
    @click.self="emit('cancel')"
  >
    <div
      class="bg-white rounded-3xl max-w-sm w-full p-6 text-center space-y-4 shadow-2xl border border-slate-100"
    >
      <div
        class="w-12 h-12 bg-rose-100 text-rose-600 rounded-2xl flex items-center justify-center mx-auto"
      >
        <svg
          class="w-6 h-6"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"></path>
          <path d="M3 3v5h5"></path>
        </svg>
      </div>
      <div>
        <h3 id="resetTitle" class="text-lg font-bold text-slate-900">Reset Conversation?</h3>
        <p class="text-xs text-slate-600 mt-1">
          This will end the call and clear the current dialogue history back to the initial greeting.
        </p>
      </div>
      <div class="flex items-center space-x-2 pt-2">
        <button
          id="cancelResetBtn"
          ref="cancelBtnRef"
          type="button"
          class="flex-1 py-2.5 rounded-xl border border-slate-200 text-xs font-semibold text-slate-600 hover:bg-slate-50 focus-visible:ring-2 focus-visible:ring-blue-500"
          @click="emit('cancel')"
        >
          Cancel
        </button>
        <button
          id="confirmResetBtn"
          type="button"
          class="flex-1 py-2.5 rounded-xl bg-rose-600 hover:bg-rose-700 text-xs font-semibold text-white shadow-md shadow-rose-600/20 focus-visible:ring-2 focus-visible:ring-rose-400"
          @click="emit('confirm')"
        >
          Reset Now
        </button>
      </div>
    </div>
  </div>
</template>
