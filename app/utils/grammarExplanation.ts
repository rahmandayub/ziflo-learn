/**
 * Grammar explanation structures and localization helpers for Ziflo.
 * 
 * TODO: When backend supports localized explanations, pull ruleId and detailed
 * examples directly from the backend learning_feedback payload.
 */

export interface GrammarExplanation {
  rule: string
  ruleId: string
  correctExample: string
  incorrectExample: string
}

const COMMON_RULES: Record<'past_tense' | 'verb_agreement' | 'preposition' | 'vocabulary', GrammarExplanation> = {
  past_tense: {
    rule: "Use the simple past tense (e.g., 'went') for actions that were completed in the past.",
    ruleId: "Gunakan bentuk lampau (simple past tense, misal 'went') untuk tindakan yang sudah selesai di masa lalu.",
    correctExample: "Yesterday I went to the market with my friend.",
    incorrectExample: "Yesterday I go to the market with my friend.",
  },
  verb_agreement: {
    rule: "Remember subject-verb agreement: third-person singular subjects (he, she, it) take verb forms ending in -s or -es in the simple present.",
    ruleId: "Ingat kesesuaian subjek dan kata kerja: subjek orang ketiga tunggal (he, she, it) memakai kata kerja berakhiran -s atau -es pada simple present tense.",
    correctExample: "She likes to practice English every morning.",
    incorrectExample: "She like to practice English every morning.",
  },
  preposition: {
    rule: "Prepositions show time, direction, or location. Choose the preposition that matches the specific noun phrase.",
    ruleId: "Preposisi (kata depan) menunjukkan waktu, arah, atau lokasi. Pilih preposisi yang sesuai dengan frasa kata benda.",
    correctExample: "I arrived at the airport on Monday.",
    incorrectExample: "I arrived in the airport on Monday.",
  },
  vocabulary: {
    rule: "Use natural collocations and standard English phrasing for this context.",
    ruleId: "Gunakan pilihan kata (kolokasi) yang lebih alami dan umum dalam bahasa Inggris untuk konteks ini.",
    correctExample: "I made a mistake during the conversation.",
    incorrectExample: "I did a mistake during the conversation.",
  },
}

export function getGrammarExplanation(
  original?: string,
  replacement?: string,
  feedback?: string,
  fullText?: string
): GrammarExplanation {
  const orig = (original || '').trim().toLowerCase()
  const repl = (replacement || '').trim().toLowerCase()
  const tip = (feedback || '').trim()

  // Detect past tense verbs
  if (
    (orig === 'go' && repl === 'went') ||
    (orig === 'buy' && repl === 'bought') ||
    (orig === 'see' && repl === 'saw') ||
    (orig === 'eat' && repl === 'ate') ||
    tip.toLowerCase().includes('past')
  ) {
    const incorrect = fullText || `Yesterday I ${orig || 'go'} to the market.`
    const correct = fullText
      ? fullText.replace(new RegExp(`\\b${original}\\b`, 'i'), replacement || repl)
      : `Yesterday I ${replacement || 'went'} to the market.`
    return {
      rule: tip ? `${tip}. Use the past tense form for completed past actions.` : COMMON_RULES.past_tense.rule,
      ruleId: tip
        ? `Tips: ${tip}. Gunakan bentuk lampau (past tense) untuk peristiwa yang sudah lampau.`
        : COMMON_RULES.past_tense.ruleId,
      correctExample: correct,
      incorrectExample: incorrect,
    }
  }

  // Preposition cues
  if (['in', 'on', 'at', 'to', 'for', 'with', 'by'].includes(orig) || ['in', 'on', 'at', 'to', 'for', 'with', 'by'].includes(repl)) {
    const incorrect = fullText || `I arrived ${orig || 'in'} the station.`
    const correct = fullText
      ? fullText.replace(new RegExp(`\\b${original}\\b`, 'i'), replacement || repl)
      : `I arrived ${replacement || 'at'} the station.`
    return {
      rule: tip ? `${tip}. Choose the preposition that naturally pairs with this phrase.` : COMMON_RULES.preposition.rule,
      ruleId: tip
        ? `Tips: ${tip}. Gunakan kata depan yang tepat untuk pasangan kata ini.`
        : COMMON_RULES.preposition.ruleId,
      correctExample: correct,
      incorrectExample: incorrect,
    }
  }

  // Fallback dynamic construction
  const incorrect = fullText || `I ${orig || 'make'} this.`
  const correct = fullText
    ? fullText.replace(new RegExp(`\\b${original}\\b`, 'i'), replacement || repl)
    : `I ${replacement || 'do'} this.`

  return {
    rule: tip
      ? `${tip}. In English, say '${replacement}' rather than '${original}'.`
      : `Say '${replacement}' instead of '${original}' in this context.`,
    ruleId: tip
      ? `Tips: ${tip}. Dalam bahasa Inggris, gunakan '${replacement}' alih-alih '${original}'.`
      : `Gunakan '${replacement}' alih-alih '${original}' untuk konteks ini.`,
    correctExample: correct,
    incorrectExample: incorrect,
  }
}

