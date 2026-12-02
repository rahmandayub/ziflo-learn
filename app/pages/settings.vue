<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import ApiKeyPanel from '~/components/settings/ApiKeyPanel.vue'
import { useAuth } from '~/composables/useAuth'
import { useAuthRouteGuard } from '~/composables/useAuthRouteGuard'
import { t } from '~/utils/i18n'

// The account page: things that are set once and rarely touched — mailbox
// status, password, the learning profile, and the BYOK key. Anything used
// during a call (mic mode, voice, persona, sensitivity) stays in the call's own
// settings popover, because that is where it is needed.
const { pending } = useAuthRouteGuard('ready')
const auth = useAuth()

const email = computed(() => auth.user.value?.email ?? '')
const verified = computed(() => auth.emailVerified.value)

const resendState = ref<'' | 'sending' | 'sent' | 'limited' | 'failed'>('')
const resend = async () => {
  if (resendState.value === 'sending') return
  resendState.value = 'sending'
  const outcome = await auth.resendVerification()
  resendState.value = outcome === 'unavailable' ? 'failed' : outcome
}
const resendFeedback = computed(() => {
  switch (resendState.value) {
    case 'sent':
      return t('verify.banner.sent')
    case 'limited':
      return t('verify.banner.limited')
    case 'failed':
      return t('verify.banner.failed')
    default:
      return ''
  }
})

// Password change. The current password is required even though the session is
// valid: an unlocked browser must not be enough to take the account away.
const currentPassword = ref('')
const newPassword = ref('')
const passwordState = ref<'' | 'saving' | 'changed' | 'wrong_current' | 'no_password' | 'failed'>('')
const canSavePassword = computed(
  () => currentPassword.value.length > 0 && newPassword.value.length >= 10 && passwordState.value !== 'saving'
)
const passwordFeedback = computed(() => {
  switch (passwordState.value) {
    case 'changed':
      return t('settings.changed')
    case 'wrong_current':
      return t('settings.wrongPassword')
    case 'no_password':
      return t('settings.noPassword')
    case 'failed':
      return t('settings.failed')
    default:
      return ''
  }
})
const changePassword = async () => {
  if (!canSavePassword.value) return
  passwordState.value = 'saving'
  passwordState.value = await auth.changePassword(currentPassword.value, newPassword.value)
  if (passwordState.value === 'changed') {
    currentPassword.value = ''
    newPassword.value = ''
  }
}

// Learning profile: level is the one value that actually changes between
// sessions. The server allowlists the target language to English, so it is
// shown as a fact rather than a dropdown that would only ever have one option.
// The draft is empty until the user touches the select, so the value always
// follows the server. Initializing a ref from preferences once would silently
// downgrade a user whose preferences land after setup — and "Save" would then
// write the wrong level.
const levelDraft = ref('')
const level = computed({
  get: () => levelDraft.value || (auth.preferences.value.level as string) || 'Intermediate',
  set: (value: string) => {
    levelDraft.value = value
  },
})
const profileState = ref<'' | 'saving' | 'saved' | 'failed'>('')
const saveProfile = async () => {
  profileState.value = 'saving'
  // The endpoint validates the whole preference row, so the untouched fields
  // travel with the changed one instead of being dropped.
  const ok = await auth.updatePreferences({
    target_language: (auth.preferences.value.target_language as string) ?? 'English',
    level: level.value,
    voice: (auth.preferences.value.voice as string) ?? 'Aoede',
    persona: (auth.preferences.value.persona as string) ?? 'Kai',
    style_suggestions: auth.preferences.value.style_suggestions === true,
  })
  profileState.value = ok ? 'saved' : 'failed'
}

onMounted(() => {
  // A deep link straight to /settings still needs the identity payload.
  if (auth.state.value === 'ready' && !auth.user.value) void auth.refresh()
})

const signOut = async () => {
  await auth.logout()
  navigateTo('/signin')
}
</script>

<template>
  <div v-if="pending" class="bg-canvas text-ink h-screen flex items-center justify-center" role="status" aria-live="polite">
    <span class="animate-spin w-9 h-9 rounded-full border-2 border-border border-t-coral" aria-hidden="true"></span>
  </div>

  <div v-else class="bg-canvas text-ink min-h-screen px-4 py-10">
    <div class="mx-auto w-full max-w-2xl space-y-6">
      <header class="flex items-center justify-between">
        <h1 class="text-2xl font-semibold">{{ t('settings.title') }}</h1>
        <NuxtLink to="/app" class="text-sm text-ink-muted underline">{{ t('settings.back') }}</NuxtLink>
      </header>

      <!-- Account: who you are and whether the mailbox is proven. -->
      <section class="rounded-2xl border border-border bg-white p-5 shadow-2xs">
        <h2 class="text-lg font-medium">{{ t('settings.account') }}</h2>
        <div class="mt-3 flex flex-wrap items-center gap-x-3 gap-y-2 text-sm">
          <span class="text-ink-muted">{{ t('settings.email') }}</span>
          <span class="font-medium">{{ email }}</span>
          <span
            v-if="verified"
            class="rounded-full bg-coral/15 px-2 py-0.5 text-xs font-medium"
          >{{ t('settings.emailVerified') }}</span>
        </div>
        <div v-if="!verified" class="mt-3 space-y-2">
          <p class="text-sm text-ink-muted">{{ t('settings.emailUnverified') }}</p>
          <button
            type="button"
            class="rounded-lg border border-border px-3 py-1.5 text-sm font-medium hover:bg-coral/10 disabled:opacity-60"
            :disabled="resendState === 'sending' || resendState === 'sent' || resendState === 'limited'"
            @click="resend"
          >
            {{ resendState === 'sending' ? t('verify.banner.sending') : t('settings.resend') }}
          </button>
          <p v-if="resendFeedback" class="text-sm text-ink-muted" role="status" aria-live="polite">{{ resendFeedback }}</p>
        </div>
      </section>

      <!-- Password. Google-only accounts are told where to go instead. -->
      <section class="rounded-2xl border border-border bg-white p-5 shadow-2xs">
        <h2 class="text-lg font-medium">{{ t('settings.password') }}</h2>
        <form class="mt-3 space-y-3" novalidate @submit.prevent="changePassword">
          <label class="block">
            <span class="text-sm font-medium">{{ t('settings.currentPassword') }}</span>
            <input
              v-model="currentPassword"
              type="password"
              autocomplete="current-password"
              class="mt-1 w-full rounded-lg border border-border px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-coral/40"
            />
          </label>
          <label class="block">
            <span class="text-sm font-medium">{{ t('settings.newPassword') }}</span>
            <input
              v-model="newPassword"
              type="password"
              autocomplete="new-password"
              class="mt-1 w-full rounded-lg border border-border px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-coral/40"
            />
          </label>
          <button
            type="submit"
            :disabled="!canSavePassword"
            class="rounded-lg bg-ink px-4 py-2 text-sm font-medium text-white disabled:opacity-60"
          >
            {{ passwordState === 'saving' ? t('settings.saving') : t('settings.changePassword') }}
          </button>
          <p
            v-if="passwordFeedback"
            class="rounded-lg bg-coral/10 px-3 py-2 text-sm"
            role="status"
            aria-live="polite"
          >{{ passwordFeedback }}</p>
        </form>
      </section>

      <!-- Learning profile: rarely changed, so it lives here, not in the call. -->
      <section class="rounded-2xl border border-border bg-white p-5 shadow-2xs">
        <h2 class="text-lg font-medium">{{ t('settings.learningProfile') }}</h2>
        <p class="mt-1 text-sm text-ink-muted">{{ t('settings.profileNote') }}</p>
        <div class="mt-3 space-y-3">
          <label class="block">
            <span class="text-sm font-medium">{{ t('settings.level') }}</span>
            <select
              v-model="level"
              class="mt-1 w-full rounded-lg border border-border px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-coral/40"
            >
              <option value="Beginner">Beginner (A1 - A2)</option>
              <option value="Intermediate">Intermediate (B1 - B2)</option>
              <option value="Advanced">Advanced (C1 - C2)</option>
            </select>
          </label>
          <div class="text-sm">
            <span class="font-medium">{{ t('settings.targetLanguage') }}</span>
            <p class="text-ink-muted">{{ auth.preferences.value.target_language ?? 'English' }} — {{ t('settings.languageOnly') }}</p>
          </div>
          <button
            type="button"
            :disabled="profileState === 'saving'"
            class="rounded-lg border border-border px-3 py-1.5 text-sm font-medium hover:bg-coral/10 disabled:opacity-60"
            @click="saveProfile"
          >
            {{ profileState === 'saving' ? t('settings.saving') : t('settings.save') }}
          </button>
          <p v-if="profileState === 'saved'" class="text-sm text-ink-muted" role="status" aria-live="polite">{{ t('settings.saved') }}</p>
          <p v-else-if="profileState === 'failed'" class="text-sm text-coral" role="status" aria-live="polite">{{ t('settings.failed') }}</p>
        </div>
      </section>

      <!-- BYOK key: set once, then never touched during a call. -->
      <section class="rounded-2xl border border-border bg-white p-5 shadow-2xs">
        <h2 class="text-lg font-medium">{{ t('settings.apiKey') }}</h2>
        <div class="mt-3">
          <ApiKeyPanel />
        </div>
      </section>

      <div class="flex justify-end">
        <button type="button" class="text-sm text-ink-muted underline" @click="signOut">{{ t('settings.signOut') }}</button>
      </div>
    </div>
  </div>
</template>
