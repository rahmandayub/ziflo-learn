<script setup lang="ts">
import KaiPreview from '~/components/marketing/KaiPreview.vue'
import { t } from '~/utils/i18n'

// The public front door for a signed-out visitor. Copy lives in the catalogue;
// the only actions lead to /signin (never /auth, which is the API prefix).
const valuePoints = [
  { title: t('landing.value.live.title'), body: t('landing.value.live.body') },
  { title: t('landing.value.corrections.title'), body: t('landing.value.corrections.body') },
  { title: t('landing.value.progress.title'), body: t('landing.value.progress.body') },
]
</script>

<template>
  <!-- KaiPreview renders the /kai-avatar.png portrait in its ring treatment. -->
  <div class="min-h-full w-full max-w-5xl mx-auto flex flex-col px-6 py-5 sm:px-8">
    <header class="flex items-center justify-between shrink-0">
      <div class="flex items-center gap-2.5">
        <img src="/ziflo-mark.svg" alt="" class="w-7 h-7 sm:w-8 sm:h-8 object-contain" />
        <span class="text-xl font-extrabold tracking-tight text-ink">Ziflo</span>
      </div>
      <nav class="flex items-center gap-4 sm:gap-6">
        <NuxtLink to="/signin" class="text-sm font-semibold text-ink-muted hover:text-ink">
          {{ t('landing.nav.signIn') }}
        </NuxtLink>
        <NuxtLink
          to="/signin?tab=register"
          class="rounded-full bg-coral text-white px-4 py-2 text-sm font-semibold hover:bg-coral/90"
        >
          {{ t('landing.nav.getStarted') }}
        </NuxtLink>
      </nav>
    </header>

    <main class="flex-1 flex items-center">
      <div class="w-full grid md:grid-cols-2 gap-8 md:gap-12 items-center py-8 md:py-10">
        <div>
          <h1 class="font-display text-3xl sm:text-4xl md:text-5xl font-bold text-ink tracking-tight leading-[1.1]">
            {{ t('landing.hero.headline') }}
          </h1>
          <p class="mt-5 text-base text-ink-muted max-w-xl leading-relaxed">
            {{ t('landing.hero.subline') }}
          </p>
          <NuxtLink
            to="/signin?tab=register"
            class="mt-8 inline-flex items-center rounded-full bg-coral text-white px-6 py-3 text-sm font-semibold hover:bg-coral/90"
          >
            {{ t('landing.hero.cta') }}
          </NuxtLink>
        </div>
        <!-- Decorative on mobile too, but hidden below sm to keep the fold tight. -->
        <div class="hidden sm:block">
          <KaiPreview />
        </div>
      </div>
    </main>

    <ul class="grid sm:grid-cols-3 gap-5 border-t border-border pt-5 shrink-0">
      <li v-for="point in valuePoints" :key="point.title">
        <p class="font-semibold text-ink">{{ point.title }}</p>
        <p class="text-sm text-ink-muted mt-1">{{ point.body }}</p>
      </li>
    </ul>

    <p class="text-xs text-ink-muted text-center mt-5 shrink-0">{{ t('landing.footer') }}</p>
  </div>
</template>
