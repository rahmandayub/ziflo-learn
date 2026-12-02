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
const personaDraft = ref('')
const voiceDraft = ref('')
const PERSONAS = ['Kai', 'Elena', 'Kenji'] as const
const GEMINI_VOICES = ['Aoede', 'Charon', 'Fenrir', 'Kore', 'Puck'] as const
const level = computed({
  get: () => levelDraft.value || (auth.preferences.value.level as string) || 'Intermediate',
  set: (value: string) => {
    levelDraft.value = value
  },
})
const persona = computed({
  get: () => {
    const p = personaDraft.value || (auth.preferences.value.persona as string) || 'Kai'
    return (PERSONAS as readonly string[]).includes(p) ? p : 'Kai'
  },
  set: (value: string) => {
    personaDraft.value = value
  },
})
const voice = computed({
  get: () => {
    const v = voiceDraft.value || (auth.preferences.value.voice as string) || 'Aoede'
    return (GEMINI_VOICES as readonly string[]).includes(v) ? v : 'Aoede'
  },
  set: (value: string) => {
    voiceDraft.value = value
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
    voice: voice.value,
    persona: persona.value,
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

// Destructive account deletion lives here — and only here. It is always
// behind a clear confirmation: the post-Google-callback `view=delete-account`
// hint and the re-auth resume flow land on this page so the dialog resumes.
const deleting = ref(false)
const deletePassword = ref('')
const confirmDelete = async () => {
  if (deleting.value) return
  deleting.value = true
  await auth.deleteAccount(deletePassword.value)
  deletePassword.value = ''
  deleting.value = false
}
const cancelDelete = () => auth.closeDeleteAccount()
</script>

<template>
  <div v-if="pending" class="bg-canvas text-ink h-screen flex items-center justify-center" role="status" aria-live="polite">
    <span class="animate-spin w-9 h-9 rounded-full border-2 border-border border-t-coral" aria-hidden="true"></span>
  </div>

  <div v-else class="bg-canvas text-ink min-h-screen px-4 py-10">
    <div class="mx-auto w-full max-w-2xl space-y-6">
      <header class="flex items-center gap-3">
        <NuxtLink
          id="settingsBackBtn"
          to="/app"
          class="w-11 h-11 shrink-0 rounded-full border border-border bg-white text-ink hover:bg-slate-50 flex items-center justify-center transition shadow-2xs focus:outline-none focus:ring-2 focus:ring-coral/20"
          :title="t('settings.back')"
          :aria-label="t('settings.back')"
        >
          <svg class="w-5 h-5 stroke-[2] shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <path d="m15 18-6-6 6-6"></path>
          </svg>
        </NuxtLink>
        <h1 class="text-2xl font-semibold">{{ t('settings.title') }}</h1>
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
          <label class="block">
            <span class="text-sm font-medium">AI Tutor</span>
            <select
              v-model="persona"
              class="mt-1 w-full rounded-lg border border-border px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-coral/40"
            >
              <option v-for="p in PERSONAS" :key="p" :value="p">{{ p }}</option>
            </select>
          </label>
          <label class="block">
            <span class="text-sm font-medium">Voice</span>
            <select
              v-model="voice"
              class="mt-1 w-full rounded-lg border border-border px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-coral/40"
            >
              <option v-for="v in GEMINI_VOICES" :key="v" :value="v">{{ v }}</option>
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

      <!-- Danger zone: the only place account deletion lives. -->
      <section class="rounded-2xl border border-rose-200 bg-white p-5 shadow-2xs">
        <h2 class="text-lg font-medium text-rose-700">{{ t('settings.dangerZone') }}</h2>
        <p class="mt-1 text-sm text-ink-muted">{{ t('settings.dangerNote') }}</p>
        <div class="mt-3">
          <button
            id="deleteAccountBtn"
            type="button"
            class="rounded-lg border border-rose-200 bg-white px-3 py-1.5 text-sm font-medium text-rose-600 hover:bg-rose-50 disabled:opacity-60"
            :disabled="deleting"
            @click="auth.openDeleteAccount()"
          >
            {{ t('auth.deleteAccount') }}
          </button>
        </div>
      </section>

      <div>
        <button
          id="signOutBtn"
          type="button"
          class="w-full rounded-full border border-border bg-white px-5 py-2.5 text-sm font-semibold text-ink hover:bg-slate-50 transition shadow-2xs flex items-center justify-center gap-2 focus:outline-none focus:ring-2 focus:ring-coral/20"
          @click="signOut"
        >
          <svg class="w-4 h-4 stroke-[2] shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"></path>
            <polyline points="16 17 21 12 16 7"></polyline>
            <line x1="21" y1="12" x2="9" y2="12"></line>
          </svg>
          <span>{{ t('settings.signOut') }}</span>
        </button>
      </div>
    </div>

    <!-- Delete account: opened by the Danger Zone control or the callback
         hint. The composable clears both the session and this view on success
         or reauth_required; a failed delete stays here with its error. -->
    <div
      v-if="auth.showDeleteAccount.value"
      class="fixed inset-0 z-50 bg-slate-900/40 backdrop-blur-xs flex items-center justify-center p-4"
      role="alertdialog"
      aria-modal="true"
      aria-labelledby="confirmDeleteTitle"
      aria-describedby="confirmDeleteDesc"
      @click="cancelDelete"
    >
      <div
        class="bg-surface rounded-2xl border border-border p-6 max-w-sm w-full shadow-2xl space-y-4"
        @click.stop
      >
        <div class="flex items-center gap-3 text-rose-700">
          <div class="w-10 h-10 rounded-full bg-rose-100 flex items-center justify-center shrink-0">
            <svg class="w-5 h-5 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round">
              <path d="M3 6h18"></path>
              <path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"></path>
              <path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"></path>
              <line x1="10" y1="11" x2="10" y2="17"></line>
              <line x1="14" y1="11" x2="14" y2="17"></line>
            </svg>
          </div>
          <h3 id="confirmDeleteTitle" class="text-base font-bold text-ink">{{ t('auth.deleteConfirmTitle') }}</h3>
        </div>

        <p id="confirmDeleteDesc" class="text-sm text-ink/75 leading-relaxed">
          {{ t('auth.deleteConfirmBody') }}
        </p>

        <!-- Password accounts re-confirm inline; Google-only accounts keep the
             fresh-login-only path and never see this field. -->
        <label v-if="auth.hasPassword.value" for="deletePassword" class="block space-y-1.5">
          <span class="text-xs font-semibold text-slate-700">{{ t('auth.passwordLabel') }}</span>
          <input
            id="deletePassword"
            v-model="deletePassword"
            type="password"
            autocomplete="current-password"
            class="w-full bg-slate-50 border border-slate-200 rounded-xl px-3 py-2 text-sm text-slate-700 focus:ring-2 focus:ring-rose-400 outline-none"
          />
          <span class="block text-xs text-slate-500">{{ t('auth.deletePasswordHint') }}</span>
        </label>

        <p v-if="auth.error.value" role="alert" class="text-xs text-rose-600">{{ auth.error.value }}</p>

        <div class="flex items-center justify-end gap-2.5 pt-2">
          <button
            type="button"
            class="px-4 py-2 rounded-full border border-border text-sm font-semibold text-ink hover:bg-surface-soft transition cursor-pointer focus:outline-none focus:ring-2 focus:ring-slate-300"
            @click="cancelDelete"
          >
            {{ t('auth.deleteCancel') }}
          </button>
          <button
            id="confirmDeleteBtn"
            type="button"
            :disabled="deleting"
            class="px-5 py-2 rounded-full bg-rose-600 hover:bg-rose-700 text-white text-sm font-semibold transition cursor-pointer shadow-sm focus:outline-none focus:ring-2 focus:ring-rose-400 disabled:opacity-60"
            @click="confirmDelete"
          >
            {{ deleting ? t('auth.deleting') : t('auth.deleteConfirm') }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
