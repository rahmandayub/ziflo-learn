import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { t } from '../app/utils/i18n.ts'

test('the landing page renders LandingView behind the auth guard', () => {
  const page = readFileSync('app/pages/index.vue', 'utf8')
  assert.match(page, /LandingView/, 'index.vue must render the landing component')
  assert.match(page, /useAuthRouteGuard\(['"]loggedOut['"]\)/, 'signed-in visitors must be redirected')
})

test('the landing page is marketing only: no session, no audio, no stock imagery', () => {
  const code = readFileSync('app/components/marketing/LandingView.vue', 'utf8')
  assert.doesNotMatch(code, /useLiveSession/, 'the landing page must not touch the live session')
  assert.doesNotMatch(code, /https?:\/\//, 'no external image or asset URLs')
  assert.match(code, /ziflo-mark\.svg/, 'brand mark must come from public/')
  assert.doesNotMatch(code, /['"`]\/auth['"`?\/]/, 'the landing page must never link to /auth')
  assert.match(code, /from '~\/utils\/i18n'/, 'all copy must come from the i18n catalogue')
})

test('the landing page shows the Ziflo mascot from public/', () => {
  const landing = readFileSync('app/components/marketing/LandingView.vue', 'utf8')
  assert.match(
    landing,
    /import\s+TutorPreview\s+from\s+['"]~\/components\/marketing\/TutorPreview\.vue['"]/,
    'LandingView must import the TutorPreview component',
  )
  assert.match(landing, /<TutorPreview\b/, 'LandingView must render <TutorPreview> in its template')
  assert.match(landing, /\/signin/, 'the call to action must point at /signin')

  const preview = readFileSync('app/components/marketing/TutorPreview.vue', 'utf8')
  assert.match(preview, /<img\b/, 'TutorPreview must render an <img> element')
  assert.match(
    preview,
    /<img\b[^>]*\bsrc="\/kai-avatar\.png"/s,
    'the Ziflo mascot must come from /kai-avatar.png in public/',
  )
})

test('the tutor mockup is decorative and not clickable', () => {
  const code = readFileSync('app/components/marketing/TutorPreview.vue', 'utf8')
  assert.match(code, /aria-hidden/, 'the mockup must be hidden from assistive tech')
  assert.doesNotMatch(code, /<button|<a\s|<NuxtLink/, 'the mockup carries no actions')
  assert.match(code, /landing\.mockup\./, 'sample text must come from i18n')
  assert.match(code, /landing\.mockup\.topic1/, 'the mockup must show a first topic chip')
  assert.match(code, /landing\.mockup\.topic2/, 'the mockup must show a second topic chip')
})

test('every landing string is present', () => {
  for (const key of [
    'landing.nav.signIn',
    'landing.nav.getStarted',
    'landing.hero.headline',
    'landing.hero.subline',
    'landing.hero.cta',
    'landing.value.live.title',
    'landing.value.live.body',
    'landing.value.corrections.title',
    'landing.value.corrections.body',
    'landing.value.progress.title',
    'landing.value.progress.body',
    'landing.mockup.userLine',
    'landing.mockup.correction',
    'landing.mockup.topic1',
    'landing.mockup.topic2',
    'landing.mockup.alt',
    'landing.footer',
  ]) {
    assert.notEqual(t(key), key, `missing landing copy: ${key}`)
  }
})
