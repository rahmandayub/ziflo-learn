<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import {
  FALLBACK_CATALOG,
  accentsForLanguage,
  charactersForAccent,
  type PrebuiltVoiceItem,
  type TutorCatalog,
} from '~/utils/tutorCatalog'

const props = withDefaults(
  defineProps<{
    compact?: boolean
    disabled?: boolean
  }>(),
  {
    compact: false,
    disabled: false,
  }
)

const targetLanguage = defineModel<string>('targetLanguage', { default: 'English' })
const accent = defineModel<string>('accent', { default: 'en-US' })
const voice = defineModel<string>('voice', { default: 'Aoede' })
const character = defineModel<string>('character', { default: 'Maya' })

const catalog = ref<TutorCatalog>(FALLBACK_CATALOG)
const showAllVoices = ref(false)
const searchQuery = ref('')
const genderFilter = ref('')
const voices = ref<PrebuiltVoiceItem[]>([])
const voicesLoading = ref(false)
const voicesError = ref<'none' | 'key_required' | 'failed'>('none')

onMounted(async () => {
  try {
    const res = await fetch('/api/catalog')
    if (res.ok) {
      const data = (await res.json()) as TutorCatalog
      if (data?.languages?.length && data?.characters?.length) {
        catalog.value = data
      }
    }
  } catch {
    // Fallback catalog stays active.
  }
})

const accents = computed(() => accentsForLanguage(targetLanguage.value, catalog.value))
const curated = computed(() => charactersForAccent(targetLanguage.value, accent.value, catalog.value))

const selectAccent = (accentId: string) => {
  if (props.disabled) return
  accent.value = accentId
  const matching = charactersForAccent(targetLanguage.value, accentId, catalog.value)
  if (matching.length > 0 && !matching.some((c) => c.name === character.value && c.voice_name === voice.value)) {
    const first = matching[0]!
    character.value = first.name
    voice.value = first.voice_name
  }
}

const selectCurated = (preset: { name: string; voice_name: string; accent_id: string }) => {
  if (props.disabled) return
  accent.value = preset.accent_id
  character.value = preset.name
  voice.value = preset.voice_name
}

const selectDynamicVoice = (v: PrebuiltVoiceItem) => {
  if (props.disabled) return
  voice.value = v.voice_name
  character.value = v.display_name || v.voice_name
}

const fetchVoices = async () => {
  voicesLoading.value = true
  voicesError.value = 'none'
  try {
    const params = new URLSearchParams()
    if (accent.value) params.set('language_code', accent.value)
    if (genderFilter.value) params.set('gender', genderFilter.value)
    if (searchQuery.value.trim()) params.set('search', searchQuery.value.trim())
    const res = await fetch(`/me/voices?${params.toString()}`, {
      headers: { Accept: 'application/json' },
    })
    if (!res.ok) {
      const payload = (await res.json().catch(() => null)) as { code?: string } | null
      voicesError.value = payload?.code === 'key_required' ? 'key_required' : 'failed'
      voices.value = []
      return
    }
    const data = (await res.json()) as { voices?: PrebuiltVoiceItem[] }
    voices.value = data.voices ?? []
  } catch {
    voicesError.value = 'failed'
    voices.value = []
  } finally {
    voicesLoading.value = false
  }
}

watch(showAllVoices, (open) => {
  if (open && voices.value.length === 0 && voicesError.value === 'none') {
    void fetchVoices()
  }
})
</script>

<template>
  <div class="space-y-3">
    <!-- Accent pills -->
    <div>
      <p class="text-xs font-semibold text-ink-muted mb-1.5">Accent</p>
      <div class="flex flex-wrap gap-1.5">
        <button
          v-for="a in accents"
          :key="a.id"
          type="button"
          :disabled="disabled"
          class="px-3 py-1.5 rounded-full text-xs font-semibold border transition cursor-pointer disabled:opacity-50"
          :class="
            accent === a.id
              ? 'bg-ink text-white border-ink'
              : 'bg-white text-ink border-border hover:bg-slate-50'
          "
          @click="selectAccent(a.id)"
        >
          {{ a.label }} ({{ a.region_tag }})
        </button>
      </div>
    </div>

    <!-- Curated characters for selected accent -->
    <div>
      <p class="text-xs font-semibold text-ink-muted mb-1.5">Character</p>
      <div class="grid gap-2" :class="compact ? 'grid-cols-1 sm:grid-cols-2' : 'grid-cols-1 sm:grid-cols-2'">
        <button
          v-for="c in curated"
          :key="c.id"
          type="button"
          :disabled="disabled"
          class="text-left rounded-xl border p-2.5 transition cursor-pointer disabled:opacity-50 flex items-start gap-2.5"
          :class="
            character === c.name && voice === c.voice_name
              ? 'border-coral bg-coral-soft/60 ring-1 ring-coral/40'
              : 'border-border bg-white hover:bg-slate-50'
          "
          @click="selectCurated(c)"
        >
          <span
            class="w-8 h-8 rounded-full bg-ink text-white text-xs font-bold flex items-center justify-center shrink-0"
            aria-hidden="true"
          >
            {{ c.name.slice(0, 1).toUpperCase() }}
          </span>
          <span class="min-w-0 flex-1">
            <span class="block text-sm font-semibold text-ink truncate">
              {{ c.name }}
              <span class="text-[11px] font-normal text-ink-muted ml-1">{{ c.voice_name }}</span>
            </span>
            <span class="block text-xs text-ink-muted line-clamp-2">{{ c.tagline }}</span>
          </span>
        </button>
      </div>
    </div>

    <!-- Dynamic Gemini 4 Live Voices Browser -->
    <div class="pt-1 border-t border-border/60">
      <button
        type="button"
        class="text-xs font-semibold text-coral hover:underline cursor-pointer"
        @click="showAllVoices = !showAllVoices"
      >
        {{ showAllVoices ? 'Hide all Gemini 4 voices' : 'Browse all Gemini 4 voices (2,000+)' }}
      </button>

      <div v-if="showAllVoices" class="mt-2.5 space-y-2 rounded-xl border border-border bg-slate-50/70 p-3">
        <div class="flex flex-wrap gap-2">
          <input
            v-model="searchQuery"
            type="search"
            placeholder="Search voices..."
            class="flex-1 min-w-[140px] rounded-lg border border-border bg-white px-2.5 py-1.5 text-xs focus:outline-none focus:ring-2 focus:ring-coral/30"
            @keydown.enter.prevent="fetchVoices"
          />
          <select
            v-model="genderFilter"
            class="rounded-lg border border-border bg-white px-2 py-1.5 text-xs focus:outline-none"
            @change="fetchVoices"
          >
            <option value="">All genders</option>
            <option value="female">Female</option>
            <option value="male">Male</option>
            <option value="neutral">Neutral</option>
          </select>
          <button
            type="button"
            class="rounded-lg bg-ink text-white px-3 py-1.5 text-xs font-semibold cursor-pointer"
            @click="fetchVoices"
          >
            Search
          </button>
        </div>

        <p v-if="voicesLoading" class="text-xs text-ink-muted">Loading Gemini 4 voices…</p>
        <p v-else-if="voicesError === 'key_required'" class="text-xs text-ink-muted">
          Add your Gemini API key in Settings to browse all 2,000+ Gemini 4 Live voices.
        </p>
        <p v-else-if="voicesError === 'failed'" class="text-xs text-coral">
          Could not load voices right now. Curated characters remain available above.
        </p>
        <div v-else-if="voices.length > 0" class="max-h-48 overflow-y-auto space-y-1.5 pr-1">
          <button
            v-for="v in voices"
            :key="v.id"
            type="button"
            class="w-full text-left rounded-lg border px-2.5 py-2 text-xs transition cursor-pointer flex items-center justify-between gap-2"
            :class="
              voice === v.voice_name
                ? 'border-coral bg-white ring-1 ring-coral/40'
                : 'border-border/70 bg-white hover:bg-slate-50'
            "
            @click="selectDynamicVoice(v)"
          >
            <span class="min-w-0">
              <span class="font-semibold text-ink">{{ v.display_name }}</span>
              <span v-if="v.accent" class="ml-1.5 text-ink-muted">· {{ v.accent }}</span>
              <span v-if="v.description" class="block text-[11px] text-ink-muted truncate">{{ v.description }}</span>
            </span>
            <span class="text-[11px] text-ink-muted shrink-0">{{ v.gender }}</span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
