<script setup lang="ts">
import CallInterface from '~/components/CallInterface.vue'
</script>

<template>
  <div class="min-h-screen bg-zinc-950 text-zinc-100 flex flex-col justify-between selection:bg-indigo-500/30 selection:text-indigo-300 font-sans antialiased">
    <!-- Navbar -->
    <header class="w-full max-w-5xl mx-auto px-6 py-6 flex items-center justify-between">
      <div class="flex items-center gap-3">
        <div class="w-8 h-8 rounded-lg bg-indigo-600 flex items-center justify-center font-black text-white text-base">
          z
        </div>
        <span class="font-bold text-lg tracking-tight bg-gradient-to-r from-zinc-100 to-zinc-400 bg-clip-text text-transparent">
          Ziflo
        </span>
        <span class="text-[10px] uppercase font-bold tracking-wider px-2 py-0.5 rounded bg-indigo-500/10 text-indigo-400 border border-indigo-500/20">
          Live Audio
        </span>
      </div>

      <div class="flex items-center gap-3">
        <span class="text-xs text-zinc-400 hidden sm:inline-flex items-center gap-1.5 px-3 py-1 rounded-full bg-zinc-900 border border-zinc-800">
          <span class="w-1.5 h-1.5 rounded-full bg-emerald-400 animate-pulse"></span>
          Gemini 3.8 Live
        </span>
      </div>
    </header>

    <!-- Main Content -->
    <main class="w-full max-w-3xl mx-auto px-6 py-8 flex flex-col items-center justify-center flex-1">
      <CallInterface />

      <!-- Feature Highlight / Tip -->
      <div class="mt-12 max-w-md text-center">
        <p class="text-xs text-zinc-500 leading-relaxed">
          ✨ <strong class="text-zinc-400">Natural Interruption:</strong> Kamu bebas berbicara atau memotong pembicaraan Kai kapan saja di tengah kalimat tanpa perlu menunggu selesai.
        </p>
      </div>
    </main>

    <!-- Footer -->
    <footer class="w-full max-w-5xl mx-auto px-6 py-6 border-t border-zinc-900 flex flex-col sm:flex-row items-center justify-between text-xs text-zinc-500 gap-2">
      <p>© 2026 Ziflo • Built with Nuxt 4 & Go</p>
      <p class="text-zinc-600">Continuous Bidirectional Audio Streaming</p>
    </footer>
  </div>
</template>
