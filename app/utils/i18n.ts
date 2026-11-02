/**
 * User-facing copy for the correction and status surfaces.
 *
 * One file so a string can be found, reviewed and translated in one place
 * instead of being scattered across components. Nothing here is logic: these
 * are the sentences a learner reads or hears described, kept separate from the
 * code that decides when to show them.
 *
 * Placeholders use {braces} and are filled by `t()`.
 */

export type Messages = Record<string, string>

const en: Messages = {
  // --- Conversation status (header + mic caption) -------------------------
  'status.ready': 'Ready',
  'status.listening': 'Listening…',
  'status.thinking': 'Thinking…',
  'status.speaking': '{persona} is speaking…',
  'status.reconnecting': 'Reconnecting…',
  'status.error': 'Error',
  'status.caption.ready': 'Ready when you are',
  'status.caption.error': 'Connection problem',
  // One-line, dismissible, shown once per device next to the Interrupt
  // toggle: echo from speakers is the main false-barge-in source.
  'headphones.hint': 'Tip: wearing headphones stops Kai echoing back into your mic.',
  'headphones.dismiss': 'Dismiss headphones tip',
  // Shown under a Kai bubble that was cut off by an interruption and then
  // continued in the same bubble.
  'chat.interruptedContinued': 'Interrupted — continued',

  // --- Grammar feedback in the chat bubble --------------------------------
  'chat.checking': 'Checking…',
  'chat.looksGood': 'Looks good',
  'chat.speakingSkeleton': '{persona} is speaking…',
  'chat.voiceNote': 'Voice note',

  // --- Correction chip ----------------------------------------------------
  'correction.count.one': '1 correction',
  'correction.count.other': '{count} corrections',
  'correction.chipHint': 'See the explanation in Live Notes',
  'correction.screenReader': 'You said {text}. {count} in Live Notes.',

  // --- Live Notes card ----------------------------------------------------
  'notes.youSaid': 'You said:',
  'notes.better': 'Better:',
  'notes.why': 'Why?',
  'notes.rule': 'Rule:',
  'notes.anotherExample': 'Another example',
  'notes.speakingTip': 'Speaking tip:',
  'notes.maybeMisheard': 'Maybe misheard',
  'notes.saved': 'Saved',
  'notes.save': 'Save',
  'notes.noErrors': 'No errors yet! Speaking fluently. 🌱',

  // --- Repeat marker ------------------------------------------------------
  // Shown when the same category keeps coming back in one session.
  'repeat.2': "This is the 2nd time this session you've hit {category}.",
  'repeat.3': "This is the 3rd time this session you've hit {category}.",
  'repeat.n': "This is the {n}th time this session you've hit {category}.",

  // --- Hint budget --------------------------------------------------------
  'hint.label': 'Hint',
  'hint.remaining': '{count} left',
  'hint.show': 'Show hint suggestions, {count} left',
  'hint.exhausted': 'No hints left this session',
  'hint.exhaustedTitle': 'No hints left this session — try answering in your own words',
  'hint.showTitle': 'Get suggestions or sentence starters',

  // --- Speech mode (Settings) --------------------------------------------
  'micMode.open_mic': 'Hands-free: just speak. The turn ends on its own after a pause.',
  'micMode.push_to_talk': 'Hold the mic (or Space) while you speak, release to send.',
  'micMode.text': 'Type your replies instead of speaking.',
}

const catalogues: Record<string, Messages> = { en }

/**
 * Translate one key. Unknown keys return the key itself so a missing string is
 * visible in review rather than silently blank.
 */
export function t(key: string, vars?: Record<string, string | number>, locale = 'en'): string {
  const catalogue = catalogues[locale] ?? en
  const template = catalogue[key] ?? en[key] ?? key
  if (!vars) return template
  return template.replace(/\{(\w+)\}/g, (match, name: string) =>
    Object.prototype.hasOwnProperty.call(vars, name) ? String(vars[name]) : match
  )
}

/** Available locales, for a future picker. */
export const LOCALES = Object.keys(catalogues)

export const messages = en
