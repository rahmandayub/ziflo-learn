<template>
  <NuxtPage />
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
