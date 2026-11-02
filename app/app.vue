<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import TopNav from '~/components/chat/TopNav.vue';
import ChatPage from '~/components/chat/ChatPage.vue';
import SettingsPopover from '~/components/chat/SettingsPopover.vue';
import ResetModal from '~/components/chat/ResetModal.vue';
import FocusMode from '~/components/chat/FocusMode.vue';
import SavedCorrectionsDrawer from '~/components/chat/SavedCorrectionsDrawer.vue';
import SessionSummaryModal from '~/components/chat/SessionSummaryModal.vue';
import { useLiveSession, type ChatMsg } from '~/composables/useLiveSession';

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
const chatPageRef = ref<{
    pressTalk: () => void;
    releaseTalk: () => void;
} | null>(null);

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
    <div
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
            @open-saved="showSavedDrawer = true"
        />

        <ChatPage
            ref="chatPageRef"
            :persona="persona"
            @open-saved="showSavedDrawer = true"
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
                    @open-saved="() => { closeSettings(); showSavedDrawer = true; }"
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

<style>
:root {
    --font-display: 'Georgia', 'Iowan Old Style', 'Baskerville', serif;
    --font-ui:
        Inter, ui-sans-serif, system-ui, -apple-system, 'Segoe UI', sans-serif;
}

* {
    box-sizing: border-box;
    font-family: var(--font-ui);
}

/* Thin, hover-revealed scrollbar with clean spacing */
::-webkit-scrollbar {
    width: 5px;
    height: 5px;
}
::-webkit-scrollbar-track {
    background: transparent;
}
::-webkit-scrollbar-thumb {
    background: rgba(148, 163, 184, 0.35);
    border-radius: 9999px;
    transition: background 0.2s ease;
}
::-webkit-scrollbar-thumb:hover {
    background: rgba(100, 116, 139, 0.75);
}

/* Soundwave bars animation */
.audio-bar {
    animation: bounceWave 1.2s ease-in-out infinite alternate;
    transform-origin: center;
}
.audio-bar-paused {
    animation-play-state: paused;
}
.audio-bar:nth-child(1) {
    animation-delay: 0.1s;
    height: 35%;
}
.audio-bar:nth-child(2) {
    animation-delay: 0.3s;
    height: 85%;
}
.audio-bar:nth-child(3) {
    animation-delay: 0.15s;
    height: 50%;
}
.audio-bar:nth-child(4) {
    animation-delay: 0.4s;
    height: 100%;
}
.audio-bar:nth-child(5) {
    animation-delay: 0.25s;
    height: 60%;
}

@keyframes bounceWave {
    0% {
        transform: scaleY(0.3);
    }
    100% {
        transform: scaleY(1);
    }
}

/* 3D Realistic Keycap Styling with Pressed State */
.keycap-3d {
    background: linear-gradient(180deg, #ffffff 0%, #f1f5f9 100%);
    box-shadow:
        0 3px 0 #cbd5e1,
        0 4px 6px -1px rgba(0, 0, 0, 0.08);
    transition: all 0.08s ease-in-out;
}
.keycap-3d.keycap-pressed {
    transform: translateY(3px);
    box-shadow:
        0 0 0 #cbd5e1,
        0 1px 2px rgba(0, 0, 0, 0.12);
    background: linear-gradient(180deg, #e0f2fe 0%, #bae6fd 100%);
    color: #0284c7;
    border-color: #38bdf8;
}

/* Radial glow for Focus Mode */
.focus-glow-orb {
    background: radial-gradient(
        circle,
        rgba(14, 165, 233, 0.18) 0%,
        rgba(2, 6, 23, 0) 70%
    );
}

/* Gradient fade mask for smooth chat scroll under sticky footer (short <=24px fade) */
.chat-scroll-mask {
    mask-image: linear-gradient(
        to bottom,
        black calc(100% - 24px),
        transparent 100%
    );
    -webkit-mask-image: linear-gradient(
        to bottom,
        black calc(100% - 24px),
        transparent 100%
    );
}

/* Respect users who prefer reduced motion: freeze decorative pulses/waves */
@media (prefers-reduced-motion: reduce) {
    .audio-bar,
    .animate-ping,
    .animate-pulse {
        animation: none !important;
    }
}
</style>
