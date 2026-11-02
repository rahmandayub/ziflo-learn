// Enhancement dogfooding log: per-turn expanded/dismissed/ignored, no text.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

import { createDogfoodTracker } from '../app/utils/enhancementDogfood.ts'

const memPersist = () => {
  let rows = []
  return { load: () => rows.slice(), save: (e) => { rows = e.slice() } }
}

test('expanded is logged with counts only, never text', () => {
  const tracker = createDogfoodTracker(() => 1000, memPersist())
  tracker.shown(7, 3, true)
  tracker.interacted(7, 'expanded')
  assert.deepEqual(tracker.entries(), [
    { turn: 7, action: 'expanded', alts: 3, corrected: true, ts: 1000 },
  ])
})

test('first action wins; dismiss then expand keeps dismiss', () => {
  const tracker = createDogfoodTracker(() => 1000, memPersist())
  tracker.shown(8, 2, false)
  tracker.interacted(8, 'dismissed')
  tracker.interacted(8, 'expanded')
  assert.equal(tracker.entries().length, 1)
  assert.equal(tracker.entries()[0].action, 'dismissed')
})

test('sweep marks older untouched turns ignored, keeps newer pending', () => {
  const tracker = createDogfoodTracker(() => 1000, memPersist())
  tracker.shown(9, 1, false)
  tracker.shown(10, 2, true)
  tracker.sweep(10)
  const rows = tracker.entries()
  assert.equal(rows.length, 1)
  assert.equal(rows[0].turn, 9)
  assert.equal(rows[0].action, 'ignored')
})

test('store logs shown+sweep on enhancement attach, panel logs expand/dismiss', () => {
  const store = readFileSync('app/composables/useLiveSession.ts', 'utf8')
  assert.match(store, /enhancementDogfood\.shown\(/, 'attach must start the ignored clock')
  assert.match(store, /enhancementDogfood\.sweep\(/, 'newer turns must close older cards as ignored')
  const panel = readFileSync('app/components/chat/DesktopSidePanel.vue', 'utf8')
  assert.match(panel, /interacted\(.*'expanded'\)/, 'Why-open on an enhancement turn logs expanded')
  assert.match(panel, /interacted\(.*'dismissed'\)/, 'Hide logs dismissed')
  assert.match(panel, /Hide\n?\s*<\/button>|>Hide<\/button>/, 'card has a Hide control')
})

test('dogfood export dir is gitignored with a review README', () => {
  const ignore = readFileSync('tools/feedback-eval/dogfood/.gitignore', 'utf8')
  assert.match(ignore, /\.json/, 'exports must stay untracked')
  const readme = readFileSync('tools/feedback-eval/dogfood/README.md', 'utf8')
  assert.match(readme, /no text/i, 'README states the no-text rule')
  assert.match(readme, /localStorage/, 'README documents the export flow')
})
