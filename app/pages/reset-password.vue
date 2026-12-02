<script setup lang="ts">
import { computed, ref } from 'vue'
import { useAuth } from '~/composables/useAuth'
import { t } from '~/utils/i18n'

// The link target: /reset-password?token=… The token is read from the query and
// posted straight back; it is never stored anywhere else, and the page keeps no
// session of its own (a successful reset signs the user in via the response).
const route = useRoute()
const router = useRouter()
const auth = useAuth()

const token = computed(() => (typeof route.query.token === 'string' ? route.query.token : ''))
const password = ref('')
const confirm = ref('')
const state = ref<'' | 'saving' | 'changed' | 'invalid_link' | 'failed'>('')

const tooShort = computed(() => password.value.length > 0 && password.value.length < 10)
const mismatch = computed(() => confirm.value.length > 0 && confirm.value !== password.value)
const canSubmit = computed(
  () => !!token.value && password.value.length >= 10 && password.value === confirm.value && state.value !== 'saving'
)

const submit = async () => {
  if (!canSubmit.value) return
  state.value = 'saving'
  state.value = await auth.resetPassword(token.value, password.value)
  // Signing in happened server-side; send them where the app lives.
  if (state.value === 'changed') {
    setTimeout(() => {
      router.push('/app')
    }, 1200)
  }
}
</script>

<template>
  <div class="bg-canvas text-ink min-h-screen flex items-center justify-center px-4 py-10">
    <div class="w-full max-w-md rounded-2xl border border-border bg-white p-6 shadow-2xs">
      <h1 class="text-xl font-semibold">{{ t('reset.title') }}</h1>
      <p class="mt-2 text-sm text-ink-muted">{{ t('reset.body') }}</p>

      <div v-if="!token" class="mt-6 rounded-lg bg-coral/10 px-3 py-2 text-sm" role="status" aria-live="polite">
        <p>{{ t('reset.invalid') }}</p>
        <NuxtLink to="/forgot-password" class="mt-2 inline-block underline">{{ t('reset.requestNew') }}</NuxtLink>
      </div>

      <div v-else-if="state === 'invalid_link'" class="mt-6 rounded-lg bg-coral/10 px-3 py-2 text-sm" role="status" aria-live="polite">
        <p>{{ t('reset.invalid') }}</p>
        <NuxtLink to="/forgot-password" class="mt-2 inline-block underline">{{ t('reset.requestNew') }}</NuxtLink>
      </div>

      <p v-else-if="state === 'changed'" class="mt-6 rounded-lg bg-coral/10 px-3 py-2 text-sm" role="status" aria-live="polite">
        {{ t('reset.done') }}
      </p>

      <form v-else class="mt-6 space-y-4" novalidate @submit.prevent="submit">
        <label class="block">
          <span class="text-sm font-medium">{{ t('reset.newPassword') }}</span>
          <input
            v-model="password"
            type="password"
            autocomplete="new-password"
            required
            class="mt-1 w-full rounded-lg border border-border px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-coral/40"
          />
          <span v-if="tooShort" class="mt-1 block text-xs text-coral">{{ t('reset.tooShort') }}</span>
        </label>
        <label class="block">
          <span class="text-sm font-medium">{{ t('reset.confirmPassword') }}</span>
          <input
            v-model="confirm"
            type="password"
            autocomplete="new-password"
            required
            class="mt-1 w-full rounded-lg border border-border px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-coral/40"
          />
          <span v-if="mismatch" class="mt-1 block text-xs text-coral">{{ t('reset.mismatch') }}</span>
        </label>
        <button
          type="submit"
          :disabled="!canSubmit"
          class="w-full rounded-lg bg-ink px-4 py-2 text-sm font-medium text-white disabled:opacity-60"
        >
          {{ state === 'saving' ? t('reset.saving') : t('reset.submit') }}
        </button>
        <p v-if="state === 'failed'" class="rounded-lg bg-coral/10 px-3 py-2 text-sm" role="status" aria-live="polite">
          {{ t('settings.failed') }}
        </p>
      </form>

      <NuxtLink to="/signin" class="mt-6 inline-block text-sm text-ink-muted underline">{{ t('forgot.back') }}</NuxtLink>
    </div>
  </div>
</template>
