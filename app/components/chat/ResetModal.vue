<script setup lang="ts">
const emit = defineEmits<{
  (e: 'cancel'): void
  (e: 'confirm'): void
}>()
</script>

<template>
  <div
    id="resetConfirmModal"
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
        <h3 class="text-lg font-bold text-slate-900">Reset Conversation?</h3>
        <p class="text-xs text-slate-500 mt-1">
          This will clear the current dialogue history and return Kai to the initial greeting.
        </p>
      </div>
      <div class="flex items-center space-x-2 pt-2">
        <button
          id="cancelResetBtn"
          type="button"
          class="flex-1 py-2.5 rounded-xl border border-slate-200 text-xs font-semibold text-slate-600 hover:bg-slate-50"
          @click="emit('cancel')"
        >
          Cancel
        </button>
        <button
          id="confirmResetBtn"
          type="button"
          class="flex-1 py-2.5 rounded-xl bg-rose-600 hover:bg-rose-700 text-xs font-semibold text-white shadow-md shadow-rose-600/20"
          @click="emit('confirm')"
        >
          Reset Now
        </button>
      </div>
    </div>
  </div>
</template>
