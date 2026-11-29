<script setup lang="ts">
// BYOK key panel: the account's own Gemini API key.
//
// Pure BYOK: a call cannot start without a stored key, so this block is the
// first thing a new user needs. It talks to the auth composable, which owns
// the /me/api-key calls; the key itself is only ever in this input's local
// state and is cleared the moment the server confirms the save.
import { computed, ref, watch } from 'vue'
import { useAuth } from '~/composables/useAuth'
import { t } from '~/utils/i18n'

const auth = useAuth()

// A pasted key is not kept in a model: it must not survive a re-render or
// reach a devtools snapshot once saved.
const draft = ref('')
const saving = ref(false)
const notice = ref('')
const showDraft = ref(false)

const hasKey = computed(() => auth.hasApiKey.value)
const statusText = computed(() =>
  hasKey.value
    ? t('auth.apiKeyConnected', { last4: auth.apiKeyLast4.value })
    : t('auth.apiKeyMissing')
)

const canSave = computed(() => draft.value.trim().length >= 20 && !saving.value)

const save = async () => {
  if (!canSave.value) return
  saving.value = true
  notice.value = ''
  const ok = await auth.saveApiKey(draft.value.trim())
  saving.value = false
  if (ok) {
    // Drop the plaintext from memory as soon as the server owns the sealed
    // copy; nothing on this page needs it again.
    draft.value = ''
    showDraft.value = false
    notice.value = t('auth.apiKeySaved')
    await auth.loadApiKeyMeta()
  } else {
    notice.value = auth.error.value || t('auth.apiKeySaveFailed')
  }
}

const remove = async () => {
  saving.value = true
  notice.value = ''
  const ok = await auth.deleteApiKey()
  saving.value = false
  notice.value = ok ? '' : auth.error.value || t('auth.apiKeyDeleteFailed')
}

// Hydrate presence once the account is known (settings may mount before the
// boot refresh resolves).
watch(
  () => auth.state.value,
  (state) => {
    if (state === 'ready') void auth.loadApiKeyMeta()
  },
  { immediate: true }
)
</script>

<template>
  <section class="w-full bg-white border border-slate-200/90 rounded-2xl px-3.5 py-2.5 space-y-2 shadow-sm">
    <div class="flex items-center justify-between space-x-2">
      <div>
        <p class="font-semibold text-slate-800 text-xs leading-tight">
          {{ t('auth.apiKeyTitle') }}
        </p>
        <p class="text-[11px] text-slate-500">{{ statusText }}</p>
      </div>
      <span
        class="text-[10px] font-medium px-1.5 py-0.5 rounded-full"
        :class="hasKey ? 'bg-emerald-50 text-emerald-700' : 'bg-amber-50 text-amber-700'"
      >{{ hasKey ? 'Connected' : 'Required' }}</span>
    </div>

    <p class="text-[11px] text-slate-500 leading-snug">{{ t('auth.apiKeyHint') }}</p>

    <div v-if="!hasKey || showDraft" class="space-y-1.5">
      <label class="sr-only" for="apiKeyInput">{{ t('auth.apiKeyLabel') }}</label>
      <input
        id="apiKeyInput"
        v-model="draft"
        type="password"
        autocomplete="off"
        spellcheck="false"
        autocapitalize="off"
        :placeholder="t('auth.apiKeyPlaceholder')"
        class="w-full rounded-xl border border-slate-200 px-2.5 py-1.5 text-xs font-mono focus:outline-none focus:ring-2 focus:ring-blue-500"
        @keydown.enter.prevent="save"
      />
      <div class="flex items-center space-x-2">
        <button
          type="button"
          class="rounded-full bg-slate-900 text-white text-[11px] font-medium px-3 py-1 disabled:opacity-40"
          :disabled="!canSave"
          @click="save"
        >{{ saving ? t('auth.working') : t('auth.apiKeySave') }}</button>
        <button
          v-if="hasKey && showDraft"
          type="button"
          class="text-[11px] text-slate-500 hover:text-slate-800"
          @click="showDraft = false; draft = ''"
        >Cancel</button>
        <a
          href="https://aistudio.google.com/app/apikey"
          target="_blank"
          rel="noopener noreferrer"
          class="ml-auto text-[10px] text-blue-600 hover:underline"
        >{{ t('auth.apiKeyGetLink') }}</a>
      </div>
    </div>

    <div v-else class="flex items-center space-x-2">
      <button
        type="button"
        class="rounded-full border border-slate-200 text-[11px] font-medium px-3 py-1 text-slate-700"
        @click="showDraft = true"
      >Replace</button>
      <button
        type="button"
        class="text-[11px] text-rose-600 hover:text-rose-700 disabled:opacity-40"
        :disabled="saving"
        @click="remove"
      >{{ t('auth.apiKeyRemove') }}</button>
    </div>

    <p v-if="notice" class="text-[11px]" :class="notice === t('auth.apiKeySaved') ? 'text-emerald-600' : 'text-rose-600'">
      {{ notice }}
    </p>
  </section>
</template>
