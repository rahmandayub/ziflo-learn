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
  'headphones.hint': 'Tip: wearing headphones stops tutor audio echoing back into your mic.',
  'headphones.dismiss': 'Dismiss headphones tip',
  // Shown under a Kai bubble that was cut off by an interruption and then
  // continued in the same bubble.
  'chat.interruptedContinued': 'Interrupted — continued',

  // --- Grammar feedback in the chat bubble --------------------------------
  'chat.checking': 'Checking…',
  'chat.looksGood': 'Looks good',
  // No verdict was produced for this turn (the feedback step did not run or
  // produced nothing usable). Deliberately neutral: it must never read as a
  // pass, because we do not know whether the sentence was correct.
  'chat.feedbackUnavailable': 'Feedback unavailable',
  'chat.feedbackUnavailableHint': 'Feedback could not be checked for this turn. Your sentence was not marked correct or wrong.',
  'chat.speakingSkeleton': '{persona} is speaking…',
  'chat.voiceNote': 'Voice note',

  // --- Correction chip ----------------------------------------------------
  'correction.count.one': '1 correction',
  'correction.count.other': '{count} corrections',
  // Short quiet label for the bubble chip: "1 fix", "3 fixes".
  'correction.fix.one': '1 fix',
  'correction.fix.other': '{count} fixes',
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
  'micMode.push_to_talk': 'Hold to talk on your terms — you decide when your tutor listens.',
  'micMode.text': 'Type your replies instead of speaking.',

  // --- Error states (offline / server / not-found) ------------------------
  // Headlines are plain-language outcomes, never raw codes. Bodies state
  // what was preserved + the next step.
  'error.offline.title': "You're offline",
  'error.offline.body': 'Check your connection. Your conversation is saved and will reconnect automatically.',
  'error.offline.banner': "You're offline — editing is paused",
  'error.server.title': 'Something went wrong on our end',
  'error.server.body': "We're working on it. Your chat is safe.",
  'error.notfound.title': "This page doesn't exist",
  'error.notfound.body': "It may have moved, or the link is broken. Let's get you back to your practice.",
  'error.retry': 'Try Again',
  'error.retrying': 'Retrying…',
  'error.goHome': 'Go to Homepage',
  'error.backToStart': 'Back to Start',
  'error.details': 'Details',
  'error.offline.retryHint': 'Retry now, or stay — we reconnect when you are back online.',

  // --- Auth (login / register / Google) -----------------------------------
  'auth.loginTab': 'Sign in',
  'auth.registerTab': 'Create account',
  'auth.nameLabel': 'Name (optional)',
  'auth.emailLabel': 'Email',
  'auth.passwordLabel': 'Password',
  'auth.loginSubmit': 'Sign in',
  'auth.registerSubmit': 'Create account',
  'auth.googleButton': 'Continue with Google',
  'auth.googleDivider': 'or',
  'auth.switchToRegister': "New here? Create an account",
  'auth.switchToLogin': 'Already have an account? Sign in',
  'auth.privacyHint': 'Your practice stays private to your account.',
  'authRequired': 'Please sign in to continue.',
  'invalid_credentials': 'That email or password is incorrect.',
  'auth.loginFailed': 'Could not sign in. Please try again.',
  'auth.registerFailed': 'Could not create your account. Please try again.',
  'auth.preferencesFailed': 'Could not save your preferences. Please try again.',
  'auth.invalidEmail': 'Please enter a valid email address.',
  'auth.invalidPassword': 'Password must be between 10 and 128 characters.',
  'auth.dismissNotice': 'Dismiss notice',
  'auth.working': 'Please wait…',
  'auth.loading': 'Loading…',
  // One-time notices driven by query hints on the Google redirect.
  'auth.linkedPasswordCleared':
    'Password login for this email was disabled because the account was linked to Google. Use Continue with Google from now on.',
  'auth.reauthMismatch':
    'That confirmation was started by a different account. Sign in again to continue.',
  'auth.reauthRequired': 'Please sign in again to confirm this action.',
  // BYOK: the account's own Gemini key.
  'auth.apiKeyTitle': 'Gemini API key',
  'auth.apiKeyHint':
    'Ziflo uses your own Google AI Studio key. It is encrypted on our server and never sent back to your browser.',
  'auth.apiKeyLabel': 'API key',
  'auth.apiKeyPlaceholder': 'Paste your key (starts with AIza…)',
  'auth.apiKeySave': 'Save key',
  'auth.apiKeyRemove': 'Remove',
  'auth.apiKeySaved': 'Key saved.',
  'auth.apiKeyMissing': 'Add your Gemini API key to start a call.',
  'auth.apiKeyConnected': 'Key ending in {last4}',
  'auth.apiKeyGetLink': 'Get a key from Google AI Studio',
  'auth.apiKeySaveFailed': 'Could not save your key. Please try again.',
  'auth.apiKeyDeleteFailed': 'Could not remove your key. Please try again.',
  'auth.apiKeyInvalidFormat':
    'That does not look like a Gemini API key. Paste the full key from Google AI Studio.',
  'auth.deleteFailed': "Could not delete the account. Please try again.",
  'auth.deleteAccount': 'Delete account',
  'auth.passwordRequired': 'Enter your password to confirm account deletion.',
  'auth.deletePasswordHint': 'Required to confirm deletion of a password account.',
  'auth.deleteConfirmTitle': 'Delete your account?',
  'auth.deleteConfirmBody':
    'This permanently deletes your account, preferences, saved corrections and usage history. This cannot be undone.',
  'auth.deleteConfirm': 'Yes, delete my account',
  'auth.deleteCancel': 'Cancel',
  'auth.deleting': 'Deleting…',
  // --- Usage pre-flight and in-socket call refusals ------------------------
  // These are specific, non-generic states: a call is never shown the raw
  // server code, and a refusal is not the generic server error card.
  'call.alreadyActive': 'A call is already running. Finish it before starting another.',
  'call.quotaExceeded': "You've used up today's calls or minutes. Your quota resets tomorrow.",
  'call.timeLimit': 'Your call will end soon — {seconds} seconds left. Just so you know.',
  'call.ended': 'Call ended',
  'call.serverDraining': 'Server is restarting. Please start a new call.',
  // Refused before any provider work: the account still needs its mailbox
  // confirmed, and the banner in the app is where that happens.
  'call.emailUnverified': 'Confirm your email address before starting a call.',

  // --- Email verification banner (+ the two query-string landings) --------
  'verify.banner.title': 'Confirm your email',
  'verify.banner.body': 'Open the link we sent to {email} to turn on calls.',
  'verify.banner.resend': 'Send the link again',
  'verify.banner.sending': 'Sending…',
  'verify.banner.sent': 'Sent. Check your inbox.',
  'verify.banner.limited': 'Sent recently. Give it a minute before asking again.',
  'verify.banner.failed': 'Could not send it just now. Try again in a moment.',
  'verify.verified': 'Email confirmed. Calls are ready.',
  'verify.invalid': 'That link is invalid or has expired. Ask for a new one below.',
  'verify.dismiss': 'Got it',

  // --- Password recovery --------------------------------------------------
  'forgot.link': 'Forgot password?',
  'forgot.title': 'Forgot your password?',
  'forgot.body': 'Enter the address you signed up with. If it has an account, a reset link is on its way — the answer is the same either way.',
  'forgot.email': 'Email',
  'forgot.submit': 'Send the reset link',
  'forgot.sending': 'Sending…',
  'forgot.sent': 'Check your inbox. The link works once and expires in an hour.',
  'forgot.limited': 'Too many requests from here. Wait a few minutes and try again.',
  'forgot.failed': 'Could not send it just now. Try again in a moment.',
  'forgot.back': 'Back to sign in',
  'reset.title': 'Choose a new password',
  'reset.body': 'Pick something at least 10 characters long. Every other session gets signed out.',
  'reset.newPassword': 'New password',
  'reset.confirmPassword': 'Repeat the new password',
  'reset.mismatch': 'The two passwords do not match.',
  'reset.submit': 'Save the new password',
  'reset.saving': 'Saving…',
  'reset.invalid': 'This link is invalid, already used, or expired. Ask for a new one.',
  'reset.tooShort': 'Use at least 10 characters.',
  'reset.done': 'Password changed. You are signed in.',
  'reset.requestNew': 'Ask for a new link',

  // --- Settings page (account + rarely-changed preferences) ---------------
  'settings.title': 'Settings',
  'settings.back': 'Back to the app',
  'settings.account': 'Account',
  'settings.email': 'Email',
  'settings.emailVerified': 'Confirmed',
  'settings.emailUnverified': 'Not confirmed yet — calls stay off until you open the link we emailed.',
  'settings.resend': 'Send the link again',
  'settings.password': 'Password',
  'settings.currentPassword': 'Current password',
  'settings.newPassword': 'New password',
  'settings.changePassword': 'Change password',
  'settings.saving': 'Saving…',
  'settings.changed': 'Password changed. Other devices are signed out.',
  'settings.wrongPassword': 'That current password is not right.',
  'settings.noPassword': 'This account signs in with Google. Use "Forgot your password?" to set one.',
  'settings.failed': 'That did not work. Try again in a moment.',
  'settings.learningProfile': 'Learning profile',
  'settings.profileNote': 'Used to pitch each call. Applies from the next call.',
  'settings.level': 'Level',
  'settings.targetLanguage': 'Target language',
  'settings.languageOnly': 'English is active today; more languages are coming soon.',
  'settings.accent': 'Accent',
  'settings.character': 'Character & voice',
  'settings.save': 'Save',
  'settings.saved': 'Saved.',
  'settings.apiKey': 'Your Gemini key',
  'settings.signOut': 'Sign out',
  'settings.dangerZone': 'Danger zone',
  'settings.dangerNote': 'Deleting your account permanently removes your profile, preferences, and saved data. This cannot be undone.',
  'practiceSetup.settingsNote': 'API key, level, accent & character live in Settings.',
  'practiceSetup.openSettings': 'Open Settings',

  // --- Corrections sync (per-user localStorage migration + pending) -------
  'corrections.importTitle': 'Import corrections from this browser?',
  'corrections.importBody':
    'We found saved corrections from before you signed in. Import them into your account so they stay in sync across your devices.',
  'corrections.importConfirm': 'Import corrections',
  'corrections.importDecline': 'Not now',
  'corrections.importDontAsk': "Don't ask again",
  'corrections.pending': 'Waiting to sync…',
  'corrections.limitReached': 'Not synced — your saved-correction limit was reached.',
  'corrections.importFailed': 'Could not import now. Your saved corrections are still on this device.',

  // --- Landing page ------------------------------------------------------
  'landing.nav.signIn': 'Sign in',
  'landing.nav.getStarted': 'Get started',
  'landing.hero.headline': 'Speak English out loud, every single day.',
  'landing.hero.subline':
    'Choose a realistic Gemini 4 Live voice and accent — your tutor listens, replies like a native speaker, and corrects your grammar inside the conversation.',
  'landing.hero.cta': 'Start speaking',
  'landing.value.live.title': 'Live voice conversation',
  'landing.value.live.body': 'Talk naturally. Your tutor answers out loud in real time.',
  'landing.value.corrections.title': 'Corrections while you speak',
  'landing.value.corrections.body': 'Fixes arrive mid-conversation, so you learn in the moment.',
  'landing.value.progress.title': 'Saved to your account',
  'landing.value.progress.body': 'Every correction is kept, so you can revisit what tripped you up.',
  'landing.mockup.userLine': 'I go to cafe yesterday',
  'landing.mockup.correction': 'I went to the café yesterday',
  'landing.mockup.topic1': 'Order coffee',
  'landing.mockup.topic2': 'Travel plans',
  'landing.mockup.alt':
    'Example exchange: a learner says "I go to cafe yesterday" and Ziflo shows the corrected sentence "I went to the café yesterday".',
  'landing.footer': 'Ziflo · Practice speaking out loud with lifelike accents.',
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
