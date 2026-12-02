<script setup lang="ts">
import { computed, ref, toRef } from 'vue'
import type { ConversationState } from '~/composables/useLiveSession'
import { useLiveSession } from '~/composables/useLiveSession'
import { useAuth } from '~/composables/useAuth'
import { useSavedCorrections } from '~/composables/useSavedCorrections'
import { useScreenState } from '~/composables/useScreenState'
import { phaseLabel, phaseDot, type SessionPhase } from '~/utils/sessionPhase'
import { t } from '~/utils/i18n'

type NavStatus = 'idle' | 'connecting' | 'reconnecting' | 'listening' | 'speaking' | 'error'

const props = withDefaults(
  defineProps<{
    status: NavStatus | string
    conversationState?: ConversationState | string
    isTalking?: boolean
    persona?: string
    targetLanguage?: string
    userLevel?: string
    // Explicit conversation phase from the live session (P3.12).
    phase?: string
  }>(),
  {
    persona: 'Kai',
    targetLanguage: 'English',
    userLevel: 'Intermediate',
    isTalking: false,
  }
)

const emit = defineEmits<{
  (e: 'request-reset'): void
  (e: 'end-call'): void
  (e: 'open-saved'): void
}>()

const { items: savedItems } = useSavedCorrections()
const savedCount = computed(() => savedItems.value.length)
const savedBadgeText = computed(() => (savedCount.value > 9 ? '9+' : String(savedCount.value)))

const showConfirmEnd = ref(false)

// Mobile overflow menu (kebab ⋮): the bar only fits identity + Saved + End.
// Settings / Sign out / Delete live here on small screens; destructive and
// rare actions stay two taps away mid-lesson. Desktop keeps every control
// visible, so the menu button itself is md:hidden.
const showMenu = ref(false)
const toggleMenu = () => {
  showMenu.value = !showMenu.value
}
const closeMenu = () => {
  showMenu.value = false
}

// Single source of truth: screenState drives header + mic together.
// Only `recording` labels Listening… with a red dot; waiting-for-user reads Ready.
// props.status / props.conversationState feed useScreenState only — never branch on
// them directly for display. canHangUp derives from the computed label so the End
// action stays consistent with what the header shows (Error → Exit path).
const screenStateMeta = useScreenState({
  status: toRef(props, 'status'),
  conversationState: toRef(props, 'conversationState'),
  isTalking: toRef(props, 'isTalking'),
  persona: toRef(props, 'persona'),
})

// The explicit phase is authoritative when the shell provides it: it is fed by
// real Gemini Live events, so the header describes what is happening instead
// of a recomputed guess. The screenState mapping stays as the fallback for
// callers that only pass the legacy props.
const statusLabel = computed(() =>
  props.phase ? phaseLabel(props.phase as SessionPhase, props.persona) : screenStateMeta.statusLabel.value
)
const statusDotClass = computed(() =>
  props.phase ? phaseDot(props.phase as SessionPhase) : screenStateMeta.statusDotClass.value
)

const canHangUp = computed(() => statusLabel.value !== 'Error')

const onEndClick = () => {
  closeMenu()
  if (canHangUp.value) {
    showConfirmEnd.value = true
  } else {
    emit('request-reset')
  }
}

const confirmEnd = () => {
  showConfirmEnd.value = false
  emit('end-call')
}

const cancelEnd = () => {
  showConfirmEnd.value = false
}

const auth = useAuth()
const { endCall, clearMessages } = useLiveSession()

const onLogout = async () => {
  showConfirmEnd.value = false
  endCall()
  clearMessages()
  await auth.logout()
}

// Destructive account deletion is always behind a clear confirmation. The
// same view is opened by the post-Google-callback `view=delete-account` hint,
// so a re-auth flow resumes exactly here.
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
  <header
    v-if="auth.state.value === 'ready'"
    class="w-full shrink-0 z-40 relative bg-canvas px-4 py-3 sm:px-10 sm:py-5 border-b border-border/40 select-none pt-[max(0.75rem,env(safe-area-inset-top))]"
  >
    <div class="w-full flex items-center justify-between gap-2">
      <!-- Left Zone: Brand Logo (desktop) + Kai Avatar Identity + Status.
           Mobile stacks name over status (chat-app pattern) so the status
           label never truncates to a meaningless fragment. -->
      <div class="flex items-center space-x-2 sm:space-x-3 min-w-0 flex-1">
        <!-- Brand Logo on desktop (hidden on mobile below md) -->
        <div class="hidden md:flex items-center space-x-2 shrink-0">
          <img
            src="/ziflo-mark.svg"
            alt="Ziflo mark"
            class="w-8 h-8 sm:w-9 sm:h-9 object-contain"
          />
          <span class="text-2xl sm:text-3xl font-extrabold tracking-tight text-ink">Ziflo</span>
        </div>

        <!-- Kai Avatar + Status Indicator (always visible, truncated if space-constrained) -->
        <div class="flex items-center space-x-2 sm:space-x-2.5 min-w-0 flex-1" role="status" :aria-label="`Tutor status: ${statusLabel}`">
          <img
            src="/kai-avatar.png"
            alt="Kai Avatar"
            class="w-9 h-9 sm:w-10 sm:h-10 rounded-full object-cover border border-border/80 shadow-2xs shrink-0"
          />
          <div class="min-w-0 flex-1 flex flex-col justify-center leading-tight md:flex-row md:items-center md:gap-x-2">
            <span class="text-sm sm:text-base font-bold text-ink shrink-0 truncate">{{ persona }}</span>
            <span class="flex items-center gap-1.5 min-w-0">
              <span
                class="w-2 h-2 md:w-2.5 md:h-2.5 rounded-full transition-colors duration-200 shrink-0"
                :class="statusDotClass"
                aria-hidden="true"
              ></span>
              <span class="text-xs sm:text-sm font-semibold text-ink-muted truncate">{{ statusLabel }}</span>
            </span>
          </div>
        </div>
      </div>

      <!-- Right Zone: core session actions stay on the bar (Saved + End);
           Settings / Sign out / Delete move into the kebab menu on mobile. -->
      <div class="flex items-center space-x-2 sm:space-x-2.5 shrink-0">
        <button
          id="deleteAccountBtn"
          type="button"
          class="hidden md:flex w-11 h-11 rounded-full border border-rose-200 bg-white hover:bg-rose-50 text-rose-600 items-center justify-center transition shadow-2xs cursor-pointer focus:outline-none focus:ring-2 focus:ring-rose-400/30"
          :title="t('auth.deleteAccount')"
          :aria-label="t('auth.deleteAccount')"
          @click="auth.openDeleteAccount()"
        >
          <svg class="w-4 h-4 stroke-[2] shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round">
            <path d="M3 6h18"></path>
            <path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"></path>
            <path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"></path>
            <line x1="10" y1="11" x2="10" y2="17"></line>
            <line x1="14" y1="11" x2="14" y2="17"></line>
          </svg>
        </button>

        <NuxtLink
          id="settingsLink"
          to="/settings"
          class="hidden md:inline-flex rounded-lg p-2 text-ink-muted hover:text-ink hover:bg-canvas items-center"
          :title="t('settings.title')"
          :aria-label="t('settings.title')"
        >
          <svg class="w-5 h-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <circle cx="12" cy="12" r="3"></circle>
            <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06A1.65 1.65 0 0 0 4.6 15a1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06A1.65 1.65 0 0 0 9 4.6a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06A1.65 1.65 0 0 0 19.4 9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"></path>
          </svg>
        </NuxtLink>

        <button
          id="logoutBtn"
          type="button"
          class="hidden md:flex w-11 h-11 rounded-full border border-border bg-white hover:bg-slate-50 text-ink items-center justify-center transition shadow-2xs cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/20"
          title="Sign out"
          aria-label="Sign out"
          @click="onLogout"
        >
          <svg class="w-4 h-4 stroke-[2] shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round">
            <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"></path>
            <polyline points="16 17 21 12 16 7"></polyline>
            <line x1="21" y1="12" x2="9" y2="12"></line>
          </svg>
        </button>

        <button
          id="topSavedBtn"
          type="button"
          class="w-11 h-11 rounded-full border border-border bg-white hover:bg-slate-50 text-ink flex items-center justify-center transition shadow-2xs cursor-pointer relative focus:outline-none focus:ring-2 focus:ring-coral/20"
          title="Saved corrections"
          :aria-label="savedCount > 0 ? `Saved corrections, ${savedCount} items` : 'Saved corrections, 0 items'"
          @click="emit('open-saved')"
        >
          <svg class="w-4 h-4 text-coral stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
            <path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"/>
          </svg>
          <span
            v-if="savedCount > 0"
            class="absolute -top-1 -right-1 min-w-[20px] h-5 px-1 rounded-full bg-coral text-white text-xs font-bold flex items-center justify-center shadow-xs pointer-events-none"
          >
            {{ savedBadgeText }}
          </span>
        </button>

        <button
          id="hangUpBtn"
          type="button"
          class="min-h-[44px] min-w-[44px] px-3 sm:px-5 py-2 rounded-full border border-rose-300 bg-rose-50/70 hover:bg-rose-100 text-rose-700 text-xs sm:text-sm font-semibold flex items-center justify-center space-x-1.5 transition shadow-2xs cursor-pointer focus:outline-none focus:ring-2 focus:ring-rose-400"
          :aria-label="canHangUp ? 'End session' : 'Exit to Welcome'"
          :title="canHangUp ? 'End session' : 'Exit to Welcome'"
          @click="onEndClick"
        >
          <svg
            class="w-3.5 h-3.5 stroke-[2.5] shrink-0"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <path d="M10.68 13.31a16 16 0 0 0 3.41 2.6l1.27-1.27a2 2 0 0 1 2.11-.45 12.84 12.84 0 0 0 2.81.7 2 2 0 0 1 1.72 2v3a2 2 0 0 1-2.18 2 19.79 19.79 0 0 1-8.63-3.07 19.42 19.42 0 0 1-6-6 19.8 19.8 0 0 1-3.11-8.69A2 2 0 0 1 4.1 2h3a2 2 0 0 1 2 1.72 12.84 12.84 0 0 0 .7 2.81 2 2 0 0 1-.45 2.11L8.09 9.91"></path>
            <line x1="22" x2="2" y1="2" y2="22"></line>
          </svg>
          <span class="hidden min-[400px]:inline">{{ canHangUp ? 'End' : 'Exit' }}</span>
        </button>

        <!-- Mobile overflow (kebab): Saved stays on the bar; Settings,
             Sign out and Delete live here below md. -->
        <button
          id="navMenuBtn"
          type="button"
          class="md:hidden w-11 h-11 rounded-full border border-border bg-white hover:bg-slate-50 text-ink flex items-center justify-center transition shadow-2xs cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/20 shrink-0"
          :aria-expanded="showMenu ? 'true' : 'false'"
          aria-haspopup="menu"
          aria-label="More options"
          title="More options"
          @click="toggleMenu"
        >
          <svg class="w-5 h-5 shrink-0" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
            <circle cx="12" cy="5" r="1.8"></circle>
            <circle cx="12" cy="12" r="1.8"></circle>
            <circle cx="12" cy="19" r="1.8"></circle>
          </svg>
        </button>
      </div>
    </div>

    <!-- Mobile dropdown panel + backdrop (closes on tap-outside / Escape) -->
    <div
      v-if="showMenu"
      class="md:hidden fixed inset-0 z-40"
      aria-hidden="true"
      @click="closeMenu"
    ></div>
    <div
      v-if="showMenu"
      class="md:hidden absolute right-2 sm:right-4 top-full mt-1 z-50 w-60 rounded-2xl border border-border bg-white shadow-xl py-1.5 text-sm"
      role="menu"
      aria-label="More options"
      @keydown.escape="closeMenu"
    >
      <button
        id="menuSavedBtn"
        type="button"
        role="menuitem"
        class="w-full min-h-[44px] px-4 py-2 flex items-center gap-3 text-ink hover:bg-slate-50 transition text-left cursor-pointer focus:outline-none focus:bg-slate-50"
        :aria-label="savedCount > 0 ? `Saved corrections, ${savedCount} items` : 'Saved corrections, 0 items'"
        @click="closeMenu(); emit('open-saved')"
      >
        <svg class="w-4 h-4 text-coral stroke-[2] shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" aria-hidden="true">
          <path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"/>
        </svg>
        <span class="flex-1 font-medium">Saved corrections</span>
        <span
          v-if="savedCount > 0"
          class="min-w-[20px] h-5 px-1 rounded-full bg-coral text-white text-xs font-bold inline-flex items-center justify-center"
          aria-hidden="true"
        >
          {{ savedBadgeText }}
        </span>
      </button>
      <NuxtLink
        id="menuSettingsLink"
        to="/settings"
        role="menuitem"
        class="w-full min-h-[44px] px-4 py-2 flex items-center gap-3 text-ink hover:bg-slate-50 transition focus:outline-none focus:bg-slate-50"
        :aria-label="t('settings.title')"
        @click="closeMenu"
      >
        <svg class="w-4 h-4 shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
          <circle cx="12" cy="12" r="3"></circle>
          <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l.06.06a2 2 0 1 1-2.83-2.83l-.06-.06A1.65 1.65 0 0 0 4.6 15a1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06A1.65 1.65 0 0 0 9 4.6a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06A1.65 1.65 0 0 0 19.4 9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"></path>
        </svg>
        <span class="font-medium">{{ t('settings.title') }}</span>
      </NuxtLink>
      <button
        id="menuLogoutBtn"
        type="button"
        role="menuitem"
        class="w-full min-h-[44px] px-4 py-2 flex items-center gap-3 text-ink hover:bg-slate-50 transition text-left cursor-pointer focus:outline-none focus:bg-slate-50"
        aria-label="Sign out"
        @click="closeMenu(); onLogout()"
      >
        <svg class="w-4 h-4 stroke-[2] shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
          <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"></path>
          <polyline points="16 17 21 12 16 7"></polyline>
          <line x1="21" y1="12" x2="9" y2="12"></line>
        </svg>
        <span class="font-medium">Sign out</span>
      </button>
      <div class="my-1 border-t border-border/60" aria-hidden="true"></div>
      <button
        id="menuDeleteAccountBtn"
        type="button"
        role="menuitem"
        class="w-full min-h-[44px] px-4 py-2 flex items-center gap-3 text-rose-600 hover:bg-rose-50 transition text-left cursor-pointer focus:outline-none focus:bg-rose-50"
        :aria-label="t('auth.deleteAccount')"
        @click="closeMenu(); auth.openDeleteAccount()"
      >
        <svg class="w-4 h-4 stroke-[2] shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
          <path d="M3 6h18"></path>
          <path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"></path>
          <path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"></path>
          <line x1="10" y1="11" x2="10" y2="17"></line>
          <line x1="14" y1="11" x2="14" y2="17"></line>
        </svg>
        <span class="font-medium">{{ t('auth.deleteAccount') }}</span>
      </button>
    </div>

    <!-- Confirmation Dialog for End Session (Priority 4) -->
    <div
      v-if="showConfirmEnd"
      class="fixed inset-0 z-50 bg-slate-900/40 backdrop-blur-xs flex items-center justify-center p-4"
      role="alertdialog"
      aria-modal="true"
      aria-labelledby="confirmEndTitle"
      aria-describedby="confirmEndDesc"
      @click="cancelEnd"
    >
      <div
        class="bg-surface rounded-2xl border border-border p-6 max-w-sm w-full shadow-2xl space-y-4"
        @click.stop
      >
        <div class="flex items-center gap-3 text-rose-700">
          <div class="w-10 h-10 rounded-full bg-rose-100 flex items-center justify-center shrink-0">
            <svg class="w-5 h-5 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
              <path d="M10.68 13.31a16 16 0 0 0 3.41 2.6l1.27-1.27a2 2 0 0 1 2.11-.45 12.84 12.84 0 0 0 2.81.7 2 2 0 0 1 1.72 2v3a2 2 0 0 1-2.18 2 19.79 19.79 0 0 1-8.63-3.07 19.42 19.42 0 0 1-6-6 19.8 19.8 0 0 1-3.11-8.69A2 2 0 0 1 4.1 2h3a2 2 0 0 1 2 1.72 12.84 12.84 0 0 0 .7 2.81 2 2 0 0 1-.45 2.11L8.09 9.91"></path>
              <line x1="22" x2="2" y1="2" y2="22"></line>
            </svg>
          </div>
          <h3 id="confirmEndTitle" class="text-base font-bold text-ink">End session?</h3>
        </div>

        <p id="confirmEndDesc" class="text-sm text-ink/75 leading-relaxed">
          Are you sure you want to end this speaking practice? Your practice summary will be displayed.
        </p>

        <div class="flex items-center justify-end gap-2.5 pt-2">
          <button
            type="button"
            class="px-4 py-2 rounded-full border border-border text-sm font-semibold text-ink hover:bg-surface-soft transition cursor-pointer focus:outline-none focus:ring-2 focus:ring-slate-300"
            @click="cancelEnd"
          >
            Cancel
          </button>
          <button
            id="confirmEndBtn"
            type="button"
            class="px-5 py-2 rounded-full bg-rose-600 hover:bg-rose-700 text-white text-sm font-semibold transition cursor-pointer shadow-sm focus:outline-none focus:ring-2 focus:ring-rose-400"
            @click="confirmEnd"
          >
            End session
          </button>
        </div>
      </div>
    </div>

    <!-- Delete account: opened by the control above or the callback hint.
         The composable clears both the session and this view on success or
         reauth_required; a failed delete stays here with its error. -->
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
  </header>
</template>
