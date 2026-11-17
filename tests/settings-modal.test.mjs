import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('Conversation controls gear buttons have explicit @click handlers', () => {
  const inputBar = readFileSync('app/components/chat/InputBar.vue', 'utf8')

  // Voice mode gear button must have template @click handler
  assert.match(
    inputBar,
    /<button[^>]*id="bottomSettingsBtn"[^>]*@click="[^"]*"|<button[^>]*@click="[^"]*"[^>]*id="bottomSettingsBtn"/,
    'Voice mode #bottomSettingsBtn must have a template @click handler'
  )

  // Text mode gear button must have template @click handler
  assert.match(
    inputBar,
    /<button[^>]*id="textSettingsBtn"[^>]*@click="[^"]*"|<button[^>]*@click="[^"]*"[^>]*id="textSettingsBtn"/,
    'Text mode #textSettingsBtn must have a template @click handler'
  )
})

test('SettingsPopover does not bind document click listener that dismisses itself on trigger bubble', () => {
  const popover = readFileSync('app/components/chat/SettingsPopover.vue', 'utf8')

  assert.doesNotMatch(
    popover,
    /document\.addEventListener\(['"]click['"]/,
    'SettingsPopover must not listen for document click events which intercept bubbling trigger clicks'
  )
})

test('WelcomeView language/level row has template @click handler', () => {
  const welcome = readFileSync('app/components/chat/WelcomeView.vue', 'utf8')

  assert.match(
    welcome,
    /<button[^>]*id="languageLevelBtn"[^>]*@click="[^"]*"|<button[^>]*@click="[^"]*"[^>]*id="languageLevelBtn"/,
    'WelcomeView #languageLevelBtn must have a template @click handler'
  )
})

test('app.vue modal overlay dismisses on backdrop click', () => {
  const appVue = readFileSync('app/pages/app.vue', 'utf8')

  assert.match(
    appVue,
    /closeSettings/,
    'app.vue must wire closeSettings to the settings modal'
  )
})
