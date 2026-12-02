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

test('Settings renders as a bottom sheet like Live Notes, not a centered modal', () => {
  const popover = readFileSync('app/components/chat/SettingsPopover.vue', 'utf8')

  // Docked to the bottom edge with the sheet shape and viewport bound.
  assert.match(popover, /inset-x-0 bottom-0/, 'settings sheet must dock to the bottom edge')
  assert.match(popover, /rounded-t-3xl/, 'settings sheet must have the top-rounded modal shape')
  assert.match(popover, /max-h-\[85dvh\]/, 'settings sheet must stay bounded to the viewport')
  assert.match(popover, /grabber/i, 'settings sheet must have a drag grabber')

  // Dismissals: X button, drag down, Escape. No document-click hack.
  assert.match(popover, /id="closeSettingsBtn"/, 'settings sheet must expose an X close button')
  assert.match(popover, /emit\('close'\)/, 'close affordances must emit close')
  assert.match(popover, /sheetDragY|onSheetDragMove/, 'sheet must follow the drag offset')
  assert.match(popover, /snapSettingsSheet/, 'sheet must snap or close on release')

  // True dialog semantics now that it is a modal sheet.
  assert.match(popover, /aria-modal="true"/, 'settings sheet must claim modal semantics')

  // The shell pairs it with a tap-to-close backdrop (no centering wrapper).
  const shell = readFileSync('app/pages/app.vue', 'utf8')
  assert.doesNotMatch(shell, /items-center justify-center p-4"\s*\n?\s*@click="closeSettings"/, 'settings must not use a centered modal wrapper')
  assert.match(shell, /v-if="showSettings"[\s\S]{0,200}backdrop/, 'settings sheet must sit over a backdrop')
  assert.match(shell, /@click="closeSettings"/, 'backdrop tap must wire closeSettings')
})
