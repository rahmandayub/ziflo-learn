<script setup lang="ts">
import { computed, ref } from 'vue'
import { useAuth } from '~/composables/useAuth'
import { useAuthRouteGuard } from '~/composables/useAuthRouteGuard'
import { t } from '~/utils/i18n'

// Signed-out page: someone with a session goes to the app instead.
const { pending } = useAuthRouteGuard('loggedOut')
const auth = useAuth()

const email = ref('')
const state = ref<'' | 'sending' | 'sent' | 'limited' | 'unavailable' | 'failed'>('')

// The server answers 202 for every address, so this page can never be used to
// find out whether an account exists. The copy says so out loud rather than
// pretending a mail was definitely sent.
const submitting = computed(() => state.value === 'sending')
const done = computed(() => state.value === 'sent')

const submit = async () => {
  if (submitting.value) return
  state.value = 'sending'
  state.value = await auth.forgotPassword(email.value.trim())
}
</script>

<template>
  <div v-if="pending" class="bg-canvas text-ink h-screen flex items-center justify-center" role="status" aria-live="polite">
    <span class="animate-spin w-9 h-9 rounded-full border-2 border-border border-t-coral" aria-hidden="true"></span>
  </div>

  <div v-else class="bg-canvas text-ink min-h-screen flex items-center justify-center px-4 py-10">
    <div class="w-full max-w-md rounded-2xl border border-border bg-white p-6 shadow-2xs">
      <h1 class="text-xl font-semibold">{{ t('forgot.title') }}</h1>
      <p class="mt-2 text-sm text-ink-muted">{{ t('forgot.body') }}</p>

      <form class="mt-6 space-y-4" novalidate @submit.prevent="submit">
        <label class="block">
          <span class="text-sm font-medium">{{ t('forgot.email') }}</span>
          <input
            v-model="email"
            type="email"
            autocomplete="email"
            required
            class="mt-1 w-full rounded-lg border border-border px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-coral/40"
          />
        </label>
        <button
          type="submit"
          :disabled="submitting || !email.trim()"
          class="w-full rounded-lg bg-ink px-4 py-2 text-sm font-medium text-white disabled:opacity-60"
        >
          {{ submitting ? t('forgot.sending') : t('forgot.submit') }}
        </button>
      </form>

      <p v-if="done" class="mt-4 rounded-lg bg-coral/10 px-3 py-2 text-sm" role="status" aria-live="polite">
        {{ t('forgot.sent') }}
      </p>
      <p v-else-if="state === 'limited'" class="mt-4 rounded-lg bg-coral/10 px-3 py-2 text-sm" role="status" aria-live="polite">
        {{ t('forgot.limited') }}
      </p>
      <p v-else-if="state === 'failed' || state === 'unavailable'" class="mt-4 rounded-lg bg-coral/10 px-3 py-2 text-sm" role="status" aria-live="polite">
        {{ t('forgot.failed') }}
      </p>

      <NuxtLink to="/signin" class="mt-6 inline-block text-sm text-ink-muted underline">{{ t('forgot.back') }}</NuxtLink>
    </div>
  </div>
</template>
