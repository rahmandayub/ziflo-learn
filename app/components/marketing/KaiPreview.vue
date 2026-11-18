<script setup lang="ts">
import { t } from '~/utils/i18n'

// Decorative product mockup: Kai in her ring treatment, one learner line, and
// the correction Kai would show. It carries no actions — the landing page's
// only links live in LandingView.
</script>

<template>
  <div
    aria-hidden="true"
    class="w-full max-w-sm mx-auto rounded-3xl bg-surface border border-border px-6 pb-6 pt-8 flex flex-col items-center select-none"
  >
    <!-- Concentric rings + Kai, matching the WelcomeView hero treatment. -->
    <div class="relative flex items-center justify-center mb-4">
      <div class="w-52 h-52 rounded-full border border-coral/15 flex items-center justify-center absolute pointer-events-none">
        <div class="w-full h-full rounded-full bg-radial from-coral/[0.12] via-coral/[0.04] to-transparent"></div>
      </div>
      <div class="w-40 h-40 rounded-full border border-coral/20 flex items-center justify-center absolute pointer-events-none"></div>
      <img
        src="/kai-avatar.png"
        :alt="t('landing.mockup.alt')"
        class="relative z-10 w-32 h-32 rounded-full object-cover"
      />
    </div>

    <!-- Illustrative exchange: the learner's line, then Kai's correction. -->
    <div class="w-full bg-surface border border-border rounded-2xl px-4 py-3 text-sm text-ink">
      {{ t('landing.mockup.userLine') }}
    </div>
    <div class="w-full mt-2 bg-coral-soft text-ink border border-coral/30 rounded-xl px-3 py-2 text-sm">
      <span class="font-semibold text-coral mr-1.5">✎</span>{{ t('landing.mockup.correction') }}
    </div>

    <!-- Two topic chips, echoing the starters a signed-in learner sees. -->
    <div class="flex items-center gap-2 mt-3">
      <span class="bg-surface-soft border border-border rounded-full px-3 py-1.5 text-xs text-ink-muted">
        {{ t('landing.mockup.topic1') }}
      </span>
      <span class="bg-surface-soft border border-border rounded-full px-3 py-1.5 text-xs text-ink-muted">
        {{ t('landing.mockup.topic2') }}
      </span>
    </div>
  </div>
</template>
