<script setup lang="ts">
import { computed, ref } from 'vue'
import { useAuth } from '~/composables/useAuth'
import { t } from '~/utils/i18n'

const auth = useAuth()

// Display-only hint (e.g. `?tab=register` from the landing page). It seeds the
// starting tab once; the submit path still reads `activeTab` only.
const props = withDefaults(defineProps<{ initialTab?: 'login' | 'register' }>(), {
  initialTab: 'login',
})
const activeTab = ref<'login' | 'register'>(props.initialTab)
const name = ref('')
const email = ref('')
const password = ref('')
const localError = ref('')
const submitting = ref(false)

const emailValid = computed(() => /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email.value.trim()))
const passwordValid = computed(() => password.value.length >= 10 && password.value.length <= 128)

const canSubmit = computed(() => emailValid.value && passwordValid.value && !submitting.value)

const selectTab = (tab: 'login' | 'register') => {
  activeTab.value = tab
  localError.value = ''
  auth.error.value = ''
}

const validate = () => {
  if (!emailValid.value) return t('auth.invalidEmail')
  if (!passwordValid.value) return t('auth.invalidPassword')
  return ''
}

const submit = async () => {
  const problem = validate()
  if (problem) {
    localError.value = problem
    return
  }
  localError.value = ''
  submitting.value = true
  try {
    if (activeTab.value === 'login') {
      await auth.login(email.value.trim(), password.value)
    } else {
      await auth.register(name.value.trim(), email.value.trim(), password.value)
    }
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div class="w-full flex-1 h-full flex items-center justify-center px-5 py-8 overflow-y-auto bg-canvas select-none">
    <div class="w-full max-w-md">
      <div class="flex items-center justify-center space-x-2.5 mb-8">
        <img src="/ziflo-mark.svg" alt="Ziflo mark" class="w-9 h-9 object-contain" />
        <span class="text-2xl font-extrabold tracking-tight text-ink">Ziflo</span>
      </div>

      <div
        v-if="auth.notice.value"
        role="status"
        class="mb-5 flex items-start gap-2 rounded-xl border border-coral/30 bg-coral/5 px-4 py-3 text-sm text-ink"
      >
        <p class="flex-1 leading-relaxed">{{ auth.notice.value }}</p>
        <button
          type="button"
          class="shrink-0 text-xs font-semibold text-coral hover:text-ink focus:outline-none focus:ring-2 focus:ring-coral/40"
          :aria-label="t('auth.dismissNotice')"
          @click="auth.clearNotice()"
        >
          ×
        </button>
      </div>

      <div
        class="w-full rounded-2xl border border-border bg-surface px-5 py-6 sm:px-7 shadow-2xs"
      >
        <div class="flex rounded-full bg-surface-soft p-1 mb-6" role="tablist" :aria-label="t('auth.loginTab')">
          <button
            type="button"
            role="tab"
            :aria-selected="activeTab === 'login' ? 'true' : 'false'"
            class="flex-1 py-2 rounded-full text-sm font-semibold transition focus:outline-none focus:ring-2 focus:ring-coral/40"
            :class="activeTab === 'login' ? 'bg-white text-ink shadow-2xs' : 'text-ink-muted hover:text-ink'"
            @click="selectTab('login')"
          >
            {{ t('auth.loginTab') }}
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="activeTab === 'register' ? 'true' : 'false'"
            class="flex-1 py-2 rounded-full text-sm font-semibold transition focus:outline-none focus:ring-2 focus:ring-coral/40"
            :class="activeTab === 'register' ? 'bg-white text-ink shadow-2xs' : 'text-ink-muted hover:text-ink'"
            @click="selectTab('register')"
          >
            {{ t('auth.registerTab') }}
          </button>
        </div>

        <form class="space-y-4" novalidate @submit.prevent="submit">
          <div v-if="activeTab === 'register'">
            <label for="authName" class="block text-xs font-semibold text-ink-muted mb-1.5">
              {{ t('auth.nameLabel') }}
            </label>
            <input
              id="authName"
              v-model="name"
              type="text"
              autocomplete="name"
              maxlength="100"
              class="w-full rounded-xl border border-border bg-white px-3.5 py-2.5 text-sm text-ink focus:outline-none focus:ring-2 focus:ring-coral/40"
            />
          </div>

          <div>
            <label for="authEmail" class="block text-xs font-semibold text-ink-muted mb-1.5">
              {{ t('auth.emailLabel') }}
            </label>
            <input
              id="authEmail"
              v-model="email"
              type="email"
              inputmode="email"
              autocomplete="email"
              class="w-full rounded-xl border border-border bg-white px-3.5 py-2.5 text-sm text-ink focus:outline-none focus:ring-2 focus:ring-coral/40"
            />
          </div>

          <div>
            <label for="authPassword" class="block text-xs font-semibold text-ink-muted mb-1.5">
              {{ t('auth.passwordLabel') }}
            </label>
            <input
              id="authPassword"
              v-model="password"
              type="password"
              :autocomplete="activeTab === 'login' ? 'current-password' : 'new-password'"
              class="w-full rounded-xl border border-border bg-white px-3.5 py-2.5 text-sm text-ink focus:outline-none focus:ring-2 focus:ring-coral/40"
            />
          </div>

          <div v-if="activeTab === 'login'" class="text-right">
            <NuxtLink to="/forgot-password" class="text-xs font-medium text-ink-muted underline">
              {{ t('forgot.link') }}
            </NuxtLink>
          </div>

          <p
            v-if="localError || auth.error.value"
            role="alert"
            class="text-sm text-rose-600"
          >
            {{ localError || auth.error.value }}
          </p>

          <button
            type="submit"
            :disabled="!canSubmit"
            class="w-full py-2.5 rounded-full bg-coral text-white text-sm font-semibold transition hover:brightness-105 disabled:opacity-50 disabled:cursor-not-allowed focus:outline-none focus:ring-2 focus:ring-coral/40"
          >
            {{ submitting ? t('auth.working') : activeTab === 'login' ? t('auth.loginSubmit') : t('auth.registerSubmit') }}
          </button>
        </form>

        <div class="flex items-center gap-3 my-5">
          <span class="h-px flex-1 bg-border"></span>
          <span class="text-xs text-ink-muted">{{ t('auth.googleDivider') }}</span>
          <span class="h-px flex-1 bg-border"></span>
        </div>

        <button
          id="googleLoginBtn"
          type="button"
          class="w-full py-2.5 rounded-full border border-border bg-white text-ink text-sm font-semibold flex items-center justify-center gap-2 transition hover:bg-slate-50 focus:outline-none focus:ring-2 focus:ring-coral/40"
          aria-label="Continue with Google"
          @click="auth.loginWithGoogle()"
        >
          {{ t('auth.googleButton') }}
        </button>

        <button
          type="button"
          class="w-full mt-4 text-xs font-semibold text-ink-muted hover:text-coral focus:outline-none focus:ring-2 focus:ring-coral/40 rounded-full py-1"
          @click="selectTab(activeTab === 'login' ? 'register' : 'login')"
        >
          {{ activeTab === 'login' ? t('auth.switchToRegister') : t('auth.switchToLogin') }}
        </button>
      </div>

      <p class="mt-5 text-center text-xs text-ink-muted">{{ t('auth.privacyHint') }}</p>
    </div>
  </div>
</template>
