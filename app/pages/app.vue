<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import TopNav from '~/components/chat/TopNav.vue';
import ChatPage from '~/components/chat/ChatPage.vue';
import SettingsPopover from '~/components/chat/SettingsPopover.vue';
import ResetModal from '~/components/chat/ResetModal.vue';
import FocusMode from '~/components/chat/FocusMode.vue';
import SavedCorrectionsDrawer from '~/components/chat/SavedCorrectionsDrawer.vue';
import SessionSummaryView from '~/components/chat/SessionSummaryView.vue';
import { useLiveSession, type ChatMsg } from '~/composables/useLiveSession';
import { useAuth } from '~/composables/useAuth';
import { useAuthRouteGuard } from '~/composables/useAuthRouteGuard';
import { t } from '~/utils/i18n';

// Private page: hold the shell until the session is known, and send a
// signed-out visitor to /signin. The shell never reaches a signed-out visitor.
const { pending } = useAuthRouteGuard('ready');
const auth = useAuth();

// Email verification. The server sends a link on signup; until it is opened the
// account can browse but not start a call, so this strip is the one place that
// explains why and offers the resend. It never appears when verification is
// disabled server-side, because the flag only ever becomes true from a click.
const resendState = ref<'' | 'sending' | 'sent' | 'limited' | 'failed' | 'unavailable'>('');
const showVerifyBanner = computed(
    () =>
        auth.state.value === 'ready' &&
        auth.emailVerified.value === false,
);
const userEmail = computed(() => auth.user.value?.email ?? '');
const resendFeedback = computed(() => {
    switch (resendState.value) {
        case 'sent':
            return t('verify.banner.sent');
        case 'limited':
            return t('verify.banner.limited');
        case 'failed':
            return t('verify.banner.failed');
        case 'unavailable':
            return t('verify.banner.failed');
        default:
            return '';
    }
});
const resendVerification = async () => {
    if (resendState.value === 'sending') return;
    resendState.value = 'sending';
    resendState.value = await auth.resendVerification();
};

// Landing after the link: refresh the flag (the banner disappears), confirm it
// once, and drop `verified` from the URL so a reload does not repeat it. A dead
// link lands on `verify=invalid` instead, and says so: without this the redirect
// is indistinguishable from a button that did nothing.
const justVerified = ref(false);
const verifyInvalid = ref(false);
onMounted(async () => {
    if (!import.meta.client) return;
    const params = new URLSearchParams(window.location.search);
    if (params.get('verify') === 'invalid') {
        verifyInvalid.value = true;
        params.delete('verify');
        const rest = params.toString();
        window.history.replaceState({}, '', window.location.pathname + (rest ? `?${rest}` : ''));
        return;
    }
    if (params.get('verified') !== '1') return;
    await auth.refresh();
    justVerified.value = true;
    params.delete('verified');
    const query = params.toString();
    window.history.replaceState({}, '', window.location.pathname + (query ? `?${query}` : ''));
    setTimeout(() => {
        justVerified.value = false;
    }, 8000);
});

const {
    status,
    phase,
    conversationState,
    targetLanguage,
    userLevel,
    accent,
    character,
    persona,
    voice,
    noiseThreshold,
    micMode,
    talkTrigger,
    allowInterruption,
    styleSuggestions,
    isMuted,
    showSettings,
    closeSettings,
    clearMessages,
    focusSpeaker,
    focusText,
    startCall,
    endCall,
    userVolume,
    aiVolume,
    isTalking,
    messages,
} = useLiveSession();

const isInitialWelcome = computed(
    () => status.value === 'idle' && messages.value.length === 0,
);
const showApiKeyBanner = computed(
    () =>
        auth.state.value === 'ready' &&
        auth.hasApiKey.value === false &&
        status.value === 'idle',
);

const showReset = ref(false);
const focusOpen = ref(false);
const showSavedDrawer = ref(false);
const showSummary = ref(false);
const summaryMessages = ref<ChatMsg[]>([]);

// ChatPage owns pressTalk/releaseTalk (PTT key/pointer guards); the shell
// forwards FocusMode mic events to the same handlers so both mics share one
// path. FocusMode emits press-talk/release-talk, ChatPage exposes them.
// Mobile saved entries (<xl) open the unified sheet instead of the drawer.
const chatPageRef = ref<{
    pressTalk: () => void;
    releaseTalk: () => void;
    openSavedSheet: () => void;
    openUnifiedSheet: (view?: string, stop?: string) => void;
} | null>(null);

const isMobileViewport = () =>
    typeof window !== 'undefined' && window.matchMedia('(min-width: 1280px)').matches === false;

const openSavedEntry = () => {
    if (isMobileViewport()) {
        chatPageRef.value?.openSavedSheet();
        return;
    }
    showSavedDrawer.value = true;
};

// Call timer: base ≈ WS-open (status → connecting is set synchronously in
// startCall on the user gesture, just before WS connect). Ticks while a call
// is live; reset to 00:00:00 by the Reset flow; cleared when the call ends.
const timerSeconds = ref(0);
let callBase: number | null = null;
let timerId: ReturnType<typeof setInterval> | null = null;

const stopTimer = () => {
    if (timerId !== null) {
        clearInterval(timerId);
        timerId = null;
    }
};

const startTimer = () => {
    stopTimer();
    callBase = Date.now();
    timerSeconds.value = 0;
    timerId = setInterval(() => {
        if (callBase !== null)
            timerSeconds.value = Math.floor((Date.now() - callBase) / 1000);
    }, 1000);
};

watch(status, (s, prev) => {
    if (
        (s === 'connecting' || s === 'reconnecting') &&
        prev !== 'connecting' &&
        prev !== 'reconnecting'
    )
        startTimer();
    if (s === 'idle' || s === 'error') stopTimer();
});

// The live session owns no lifecycle hook: when auth stops being ready (logout,
// expired session, delete-account) the guard moves us to /signin and the shell
// unmounts, but the WebSocket and the microphone stream would stay open. Hang
// up exactly when the session that justified the call is gone.
//
// NOTE: there is deliberately NO endCall() on unmount. The session is a shared
// singleton, so a detour to /settings (profile, password, API key) must not
// kill the live call or wipe history — otherwise "back" from settings would
// land on the greetings screen instead of the ongoing chat. The auth watcher
// below already covers every unmount that must hang up.
watch(() => auth.state.value, (s, prev) => {
    if (prev === 'ready' && s !== 'ready') endCall();
});

// The delete-account view lives in /settings (Danger Zone). A re-auth flow
// (stale session at delete time) reopens it on the next login, which lands on
// /app — hand over immediately so the pending dialog actually resumes instead
// of stranding a silent flag on the chat shell.
watch(() => auth.showDeleteAccount.value, (v) => {
    if (v) navigateTo('/settings');
}, { immediate: true });

// Reset confirm: end the live call, clear history back to the idle system
// greeting, zero the timer, close Focus + the modal. No auto-restart.
const confirmReset = () => {
    endCall();
    clearMessages();
    stopTimer();
    callBase = null;
    timerSeconds.value = 0;
    showReset.value = false;
    focusOpen.value = false;
};

// Hang Up: snapshot history for summary, end media + socket, show summary modal.
const hangUp = () => {
    summaryMessages.value = [...messages.value];
    endCall();
    stopTimer();
    callBase = null;
    focusOpen.value = false;
    if (summaryMessages.value.length > 0) {
        showSummary.value = true;
    }
};

const onPracticeAgain = () => {
    showSummary.value = false;
    startCall();
};

const volumes = computed(() => ({
    user: userVolume.value,
    ai: aiVolume.value,
    talking: isTalking.value,
}));

const settingsDisabled = computed(
    () =>
        status.value === 'connecting' ||
        status.value === 'reconnecting' ||
        status.value === 'listening' ||
        status.value === 'speaking',
);

const onShellKeydown = (e: KeyboardEvent) => {
    if (e.key === 'Escape') {
        closeSettings();
        showReset.value = false;
        focusOpen.value = false;
        showSavedDrawer.value = false;
        showSummary.value = false;
    }
};

// Lock background scroll while the Reset modal is open (FocusMode locks itself).
watch(showReset, (open) => {
    if (typeof document === 'undefined') return;
    if (open) document.body.style.overflow = 'hidden';
    else if (!focusOpen.value) document.body.style.overflow = '';
});

onMounted(() => {
    window.addEventListener('keydown', onShellKeydown);
});

onUnmounted(() => {
    window.removeEventListener('keydown', onShellKeydown);
    stopTimer();
});
</script>

<template>
    <!-- Same full-height frame as the shell, so resolving auth does not jump.
         Uses dynamic viewport height so mobile browser chrome (address bar)
         does not make the frame taller than the visible area (which would
         enable page scroll). Fallback to 100vh where dvh is unsupported. -->
    <div
        v-if="pending"
        class="bg-canvas text-ink app-viewport flex flex-col items-center justify-center gap-3"
        role="status"
        aria-live="polite"
    >
        <span
            class="animate-spin w-9 h-9 rounded-full border-2 border-border border-t-coral"
            aria-hidden="true"
        ></span>
        <p class="text-sm text-ink-muted">{{ t('auth.loading') }}</p>
    </div>

    <div
        v-else
        class="bg-canvas text-ink app-viewport flex flex-col justify-between selection:bg-coral/20 overflow-hidden overscroll-none"
    >
        <!-- Account notices: consistent card styling on desktop and mobile -->
        <div
            v-if="showVerifyBanner || showApiKeyBanner || verifyInvalid || justVerified"
            class="w-full shrink-0 px-3 sm:px-6 pt-2.5 space-y-2"
        >
            <!-- Email verification: why calls are off until the link is opened. -->
            <div
                v-if="showVerifyBanner"
                class="mx-auto w-full max-w-3xl rounded-2xl border border-coral/25 bg-coral-soft/75 px-3.5 py-2.5 text-ink shadow-2xs flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5"
                role="status"
                aria-live="polite"
            >
                <div class="flex items-start sm:items-center gap-2.5 min-w-0">
                    <span
                        class="w-8 h-8 rounded-full bg-coral/15 text-coral flex items-center justify-center shrink-0 mt-0.5 sm:mt-0"
                        aria-hidden="true"
                    >
                        <svg class="w-4 h-4 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round">
                            <rect x="2" y="4" width="20" height="16" rx="2"></rect>
                            <path d="m22 7-8.97 5.7a1.94 1.94 0 0 1-2.06 0L2 7"></path>
                        </svg>
                    </span>
                    <div class="min-w-0 text-xs sm:text-sm leading-snug">
                        <p class="font-semibold text-ink">{{ t('verify.banner.title') }}</p>
                        <p class="text-ink-muted break-words">{{ t('verify.banner.body', { email: userEmail }) }}</p>
                        <p v-if="resendFeedback" class="text-coral font-medium mt-0.5">{{ resendFeedback }}</p>
                    </div>
                </div>
                <button
                    type="button"
                    class="w-full sm:w-auto min-h-[36px] shrink-0 rounded-full border border-border bg-white px-3.5 py-1.5 text-xs font-semibold text-ink hover:bg-canvas transition shadow-2xs cursor-pointer disabled:opacity-60 disabled:cursor-not-allowed"
                    :disabled="resendState === 'sending' || resendState === 'sent' || resendState === 'limited'"
                    @click="resendVerification"
                >
                    {{ resendState === 'sending' ? t('verify.banner.sending') : t('verify.banner.resend') }}
                </button>
            </div>

            <!-- BYOK API key missing: consistent notice with direct link to Settings -->
            <div
                v-if="showApiKeyBanner"
                class="mx-auto w-full max-w-3xl rounded-2xl border border-amber-200/90 bg-amber-50/85 px-3.5 py-2.5 text-ink shadow-2xs flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5"
                role="status"
                aria-live="polite"
            >
                <div class="flex items-start sm:items-center gap-2.5 min-w-0">
                    <span
                        class="w-8 h-8 rounded-full bg-amber-200/60 text-amber-800 flex items-center justify-center shrink-0 mt-0.5 sm:mt-0"
                        aria-hidden="true"
                    >
                        <svg class="w-4 h-4 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round">
                            <circle cx="7.5" cy="15.5" r="5.5"></circle>
                            <path d="m21 2-9.6 9.6"></path>
                            <path d="m15.5 7.5 3 3L22 7l-3-3"></path>
                        </svg>
                    </span>
                    <div class="min-w-0 text-xs sm:text-sm leading-snug">
                        <p class="font-semibold text-ink">{{ t('auth.apiKeyTitle') }}</p>
                        <p class="text-ink-muted">{{ t('auth.apiKeyMissing') }}</p>
                    </div>
                </div>
                <NuxtLink
                    to="/settings#api-key"
                    class="w-full sm:w-auto min-h-[36px] shrink-0 rounded-full border border-border bg-white px-3.5 py-1.5 text-xs font-semibold text-ink hover:bg-canvas transition shadow-2xs inline-flex items-center justify-center"
                >
                    {{ t('settings.title') }}
                </NuxtLink>
            </div>

            <!-- A rejected link: explain it, and leave the banner's resend button
                 right below as the way out. -->
            <div
                v-if="verifyInvalid"
                class="mx-auto w-full max-w-3xl rounded-2xl border border-rose-200 bg-rose-50/90 px-3.5 py-2.5 text-xs sm:text-sm text-ink shadow-2xs flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2"
                role="alert"
                aria-live="assertive"
            >
                <span>{{ t('verify.invalid') }}</span>
                <button
                    type="button"
                    class="w-full sm:w-auto min-h-[34px] shrink-0 rounded-full border border-border bg-white px-3.5 py-1 text-xs font-semibold hover:bg-canvas transition cursor-pointer"
                    @click="verifyInvalid = false"
                >
                    {{ t('verify.dismiss') }}
                </button>
            </div>

            <!-- One-shot confirmation after the link was opened. -->
            <div
                v-if="justVerified"
                class="mx-auto w-full max-w-3xl rounded-2xl border border-emerald-200 bg-emerald-50/90 px-3.5 py-2.5 text-xs sm:text-sm font-medium text-emerald-900 text-center shadow-2xs"
                role="status"
                aria-live="polite"
            >
                {{ t('verify.verified') }}
            </div>
        </div>

        <!-- Top Nav: Rendered only during active sessions -->
        <TopNav
            v-if="!isInitialWelcome"
            :status="status"
            :phase="phase"
            :conversation-state="conversationState"
            :is-talking="isTalking"
            :persona="persona"
            :target-language="targetLanguage"
            :user-level="userLevel"
            @open-focus="focusOpen = true"
            @request-reset="showReset = true"
            @end-call="hangUp"
            @open-saved="openSavedEntry"
        />

        <ChatPage
            v-if="!showSummary"
            ref="chatPageRef"
            :persona="persona"
            @open-saved="openSavedEntry"
        />

        <!-- Session recap is a full view (not a modal overlay): it owns the
             content slot while shown, with its own scroll + sticky actions. -->
        <SessionSummaryView
            v-else
            :messages="summaryMessages"
            :persona="persona"
            @close="showSummary = false"
            @practice-again="onPracticeAgain"
        />

        <!-- Settings bottom sheet (same gesture as Live Notes: drag down or
             X to close). Visibility lives in the shared store; ChatPage entry
             points toggle it directly. -->
        <div
            v-if="showSettings"
            class="fixed inset-0 z-40 bg-slate-900/30 backdrop-blur-xs"
            aria-hidden="true"
            @click="closeSettings"
        ></div>
        <SettingsPopover
            v-if="showSettings"
            :disabled="settingsDisabled"
            :minimal="isInitialWelcome"
            v-model:micMode="micMode"
            v-model:talkTrigger="talkTrigger"
            v-model:allowInterruption="allowInterruption"
            v-model:styleSuggestions="styleSuggestions"
            v-model:isMuted="isMuted"
            v-model:targetLanguage="targetLanguage"
            v-model:userLevel="userLevel"
            v-model:noiseThreshold="noiseThreshold"
            v-model:accent="accent"
            v-model:character="character"
            v-model:voice="voice"
            @close="closeSettings"
            @open-saved="() => { closeSettings(); openSavedEntry(); }"
        />

        <!-- Saved Corrections Drawer (Priority 6.2) -->
        <SavedCorrectionsDrawer
            :open="showSavedDrawer"
            @close="showSavedDrawer = false"
        />

        <ResetModal
            v-if="showReset"
            @cancel="showReset = false"
            @confirm="confirmReset"
        />

        <FocusMode
            :open="focusOpen"
            :timer-seconds="timerSeconds"
            :focus-speaker="focusSpeaker"
            :focus-text="focusText"
            :volumes="volumes"
            :status="status"
            :persona="persona"
            @close="focusOpen = false"
            @press-talk="chatPageRef?.pressTalk()"
            @release-talk="chatPageRef?.releaseTalk()"
            @start="() => startCall()"
            @hang-up="hangUp"
        />
    </div>
</template>

<style scoped>
/* Full-viewport shell locked to the *dynamic* viewport height.
   100vh includes the area hidden behind the mobile browser chrome
   (address bar), so on phones h-screen is taller than what is visible
   and the page becomes scrollable. 100dvh tracks the visible area.
   The 100vh declaration stays as a fallback for browsers without dvh. */
.app-viewport {
    height: 100vh;
    height: 100dvh;
    max-height: 100vh;
    max-height: 100dvh;
    min-height: 0;
    overflow: hidden;
    overscroll-behavior: none;
}
</style>
