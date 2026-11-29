<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, onUnmounted, ref, watch } from 'vue';
import TopNav from '~/components/chat/TopNav.vue';
import ChatPage from '~/components/chat/ChatPage.vue';
import SettingsPopover from '~/components/chat/SettingsPopover.vue';
import ResetModal from '~/components/chat/ResetModal.vue';
import FocusMode from '~/components/chat/FocusMode.vue';
import SavedCorrectionsDrawer from '~/components/chat/SavedCorrectionsDrawer.vue';
import SessionSummaryModal from '~/components/chat/SessionSummaryModal.vue';
import { useLiveSession, type ChatMsg } from '~/composables/useLiveSession';
import { useAuth } from '~/composables/useAuth';
import { useAuthRouteGuard } from '~/composables/useAuthRouteGuard';
import { t } from '~/utils/i18n';

// Private page: hold the shell until the session is known, and send a
// signed-out visitor to /signin. The shell never reaches a signed-out visitor.
const { pending } = useAuthRouteGuard('ready');
const auth = useAuth();

const {
    status,
    phase,
    conversationState,
    targetLanguage,
    userLevel,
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
watch(() => auth.state.value, (s, prev) => {
    if (prev === 'ready' && s !== 'ready') endCall();
});

onBeforeUnmount(() => {
    endCall();
});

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
    <!-- Same full-height frame as the shell, so resolving auth does not jump. -->
    <div
        v-if="pending"
        class="bg-canvas text-ink h-screen flex flex-col items-center justify-center gap-3"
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
        class="bg-canvas text-ink h-screen flex flex-col justify-between selection:bg-coral/20 overflow-hidden"
    >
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
            ref="chatPageRef"
            :persona="persona"
            @open-saved="openSavedEntry"
        />

        <!-- Settings Dialog (Centered modal overlay for both Welcome and Conversation views).
         Visibility lives in the shared store; ChatPage entry points toggle it directly. -->
        <div
            v-if="showSettings"
            class="fixed inset-0 z-50 bg-slate-900/30 backdrop-blur-xs flex items-center justify-center p-4"
            @click="closeSettings"
        >
            <div class="relative w-80 sm:w-96" @click.stop>
                <SettingsPopover
                    class="!static !w-full !max-h-[85vh] shadow-2xl"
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
                    v-model:persona="persona"
                    v-model:voice="voice"
                    @close="closeSettings"
                    @open-saved="() => { closeSettings(); openSavedEntry(); }"
                />
            </div>
        </div>

        <!-- Saved Corrections Drawer (Priority 6.2) -->
        <SavedCorrectionsDrawer
            :open="showSavedDrawer"
            @close="showSavedDrawer = false"
        />

        <!-- Session Summary Modal (Priority 6.2) -->
        <SessionSummaryModal
            :open="showSummary"
            :messages="summaryMessages"
            :persona="persona"
            @close="showSummary = false"
            @practice-again="onPracticeAgain"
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
