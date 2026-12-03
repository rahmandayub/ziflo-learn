/**
 * Language, accent, and curated character catalog for Ziflo (mirrors backend/internal/catalog).
 * Pure module: safe to import from Node tests without Nuxt aliases.
 */

export interface AccentSpec {
  id: string
  language_id: string
  language_code: string
  label: string
  region_tag: string
  prompt_hint: string
}

export interface CharacterPreset {
  id: string
  name: string
  voice_name: string
  language_id: string
  accent_id: string
  gender: string
  tagline: string
  personality_hint: string
}

export interface LanguageSpec {
  id: string
  code: string
  display_name: string
  enabled: boolean
  default_accent: string
  accents: AccentSpec[]
}

export interface TutorCatalog {
  languages: LanguageSpec[]
  characters: CharacterPreset[]
}

export interface PrebuiltVoiceItem {
  id: string
  voice_name: string
  display_name: string
  language_code: string
  accent: string
  gender: string
  description?: string
}

export const DEFAULT_LANGUAGE = 'English'
export const DEFAULT_ACCENT = 'en-US'
export const DEFAULT_VOICE = 'Aoede'
export const DEFAULT_CHARACTER = 'Maya'

export const FALLBACK_CATALOG: TutorCatalog = {
  languages: [
    {
      id: 'English',
      code: 'en',
      display_name: 'English',
      enabled: true,
      default_accent: 'en-US',
      accents: [
        {
          id: 'en-US',
          language_id: 'English',
          language_code: 'en-US',
          label: 'American',
          region_tag: 'US',
          prompt_hint: 'Speak naturally with a standard American English accent.',
        },
        {
          id: 'en-GB',
          language_id: 'English',
          language_code: 'en-GB',
          label: 'British',
          region_tag: 'UK',
          prompt_hint: 'Speak naturally with a clear, modern British English accent.',
        },
        {
          id: 'en-AU',
          language_id: 'English',
          language_code: 'en-AU',
          label: 'Australian',
          region_tag: 'AU',
          prompt_hint: 'Speak naturally with a friendly Australian English accent.',
        },
        {
          id: 'en-IN',
          language_id: 'English',
          language_code: 'en-IN',
          label: 'Indian',
          region_tag: 'IN',
          prompt_hint: 'Speak naturally with a clear, warm Indian English accent.',
        },
      ],
    },
  ],
  characters: [
    {
      id: 'maya-us',
      name: 'Maya',
      voice_name: 'Aoede',
      language_id: 'English',
      accent_id: 'en-US',
      gender: 'female',
      tagline: 'Warm, clear everyday American conversationalist',
      personality_hint: 'Warm, encouraging American English tutor.',
    },
    {
      id: 'claire-us',
      name: 'Claire',
      voice_name: 'Kore',
      language_id: 'English',
      accent_id: 'en-US',
      gender: 'female',
      tagline: 'Crisp, upbeat pacing for daily fluency',
      personality_hint: 'Upbeat, supportive American English tutor.',
    },
    {
      id: 'leo-us',
      name: 'Leo',
      voice_name: 'Puck',
      language_id: 'English',
      accent_id: 'en-US',
      gender: 'male',
      tagline: 'Playful, relaxed US casual conversation',
      personality_hint: 'Friendly, relaxed American English tutor.',
    },
    {
      id: 'marcus-us',
      name: 'Marcus',
      voice_name: 'Fenrir',
      language_id: 'English',
      accent_id: 'en-US',
      gender: 'male',
      tagline: 'Steady, confident tone for interviews & work',
      personality_hint: 'Calm, articulate American English tutor.',
    },
    {
      id: 'oliver-uk',
      name: 'Oliver',
      voice_name: 'Charon',
      language_id: 'English',
      accent_id: 'en-GB',
      gender: 'male',
      tagline: 'Measured British articulation for structured practice',
      personality_hint: 'Patient, articulate British English tutor.',
    },
    {
      id: 'ruby-uk',
      name: 'Ruby',
      voice_name: 'Zephyr',
      language_id: 'English',
      accent_id: 'en-GB',
      gender: 'female',
      tagline: 'Bright, natural London-leaning British English',
      personality_hint: 'Bright, encouraging British English tutor.',
    },
    {
      id: 'liam-au',
      name: 'Liam',
      voice_name: 'Orus',
      language_id: 'English',
      accent_id: 'en-AU',
      gender: 'male',
      tagline: 'Easygoing Australian cadence for travel & stories',
      personality_hint: 'Easygoing, encouraging Australian English tutor.',
    },
    {
      id: 'priya-in',
      name: 'Priya',
      voice_name: 'Autonoe',
      language_id: 'English',
      accent_id: 'en-IN',
      gender: 'female',
      tagline: 'Clear, expressive Indian English for global teams',
      personality_hint: 'Clear, supportive Indian English tutor.',
    },
  ],
}

export function accentsForLanguage(lang: string, catalog: TutorCatalog = FALLBACK_CATALOG): AccentSpec[] {
  const found = catalog.languages.find((l) => l.enabled && l.id.toLowerCase() === (lang || '').toLowerCase())
  return found?.accents ?? catalog.languages[0]?.accents ?? []
}

export function accentLabelFor(lang: string, accentId: string, catalog: TutorCatalog = FALLBACK_CATALOG): string {
  const accents = accentsForLanguage(lang, catalog)
  const match = accents.find((a) => a.id.toLowerCase() === (accentId || '').toLowerCase())
  return match ? `${match.label} (${match.region_tag})` : accentId || DEFAULT_ACCENT
}

export function charactersForAccent(
  lang: string,
  accentId: string,
  catalog: TutorCatalog = FALLBACK_CATALOG
): CharacterPreset[] {
  return catalog.characters.filter(
    (c) =>
      (!lang || c.language_id.toLowerCase() === lang.toLowerCase()) &&
      (!accentId || c.accent_id.toLowerCase() === accentId.toLowerCase())
  )
}

export function normalizeLegacyCharacter(character?: string, voice?: string): { character: string; accent: string } {
  const c = (character || '').trim()
  const v = (voice || '').trim()
  if (!c || c.toLowerCase() === 'kai') {
    const byVoice = FALLBACK_CATALOG.characters.find((item) => item.voice_name.toLowerCase() === v.toLowerCase())
    if (byVoice) return { character: byVoice.name, accent: byVoice.accent_id }
    return { character: DEFAULT_CHARACTER, accent: DEFAULT_ACCENT }
  }
  return { character: c, accent: DEFAULT_ACCENT }
}
