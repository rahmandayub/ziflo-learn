import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, writeFileSync, rmSync } from 'node:fs'
import { spawnSync } from 'node:child_process'

const GATE = 'tools/audit-gate.mjs'

test('the audit gate is wired into CI instead of the bare audit', () => {
  const ci = readFileSync('.github/workflows/ci.yml', 'utf8')
  assert.match(ci, /tools\/audit-gate\.mjs/, 'CI must run the gate')
  assert.doesNotMatch(
    ci,
    /npm audit --audit-level/,
    'the bare audit cannot pass while an upstream advisory has no patch'
  )
})

test('the gate keeps its floor and does not disable itself', () => {
  // Strip comments first: the header explains why --force is wrong, and that
  // mention must not read as a bypass.
  const code = readFileSync(GATE, 'utf8')
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/^\s*\/\/.*$/gm, '')
  assert.match(code, /AUDIT_LEVEL = 'high'/, 'the threshold must stay high')
  assert.doesNotMatch(code, /--force|audit-level=critical|audit-level=none|audit-level=moderate/, 'no silent bypass')
  assert.doesNotMatch(code, /AUDIT_LEVEL = '(critical|moderate|low)'/, 'the floor must not be lowered')
  assert.match(code, /process\.exit\(1\)/, 'a finding must fail the build')
})

test('any allowance names a package, a reason and a review date', () => {
  const code = readFileSync(GATE, 'utf8')
  // Zero allowances is the healthy state, so this does not require one to
  // exist. Every entry that does exist has to be fully documented.
  const declared = [...code.matchAll(/'?(GHSA-[a-z0-9-]+)'?:\s*\{/g)].map((m) => m[1])
  const entries = code.match(/GHSA-[a-z0-9-]+[\s\S]{0,240}?reviewed: '\d{4}-\d{2}-\d{2}'/g) ?? []
  assert.equal(entries.length, declared.length, 'an allowance must not skip its reason or review date')
  for (const e of entries) {
    assert.match(e, /package: '/, 'an allowance must name the package')
    assert.match(e, /reason: '.{20,}/, 'an allowance must carry a real reason')
    assert.match(e, /reviewed: '\d{4}-\d{2}-\d{2}'/, 'an allowance must record when it was reviewed')
  }
})

test('an allowlisted advisory that no longer exists fails as stale', () => {
  // Inject a fabricated allowance instead of renaming a real one, so this
  // holds whether or not the gate needs an allowance today.
  const source = readFileSync(GATE, 'utf8').replace(
    /const ALLOWED = \{/,
    `const ALLOWED = {
  'GHSA-stale-00000000': {
    package: 'stale-pkg',
    reason: 'fabricated by the audit-gate test to prove a stale allowance fails',
    reviewed: '2026-01-01',
  },`,
  )
  assert.notEqual(source, readFileSync(GATE, 'utf8'), 'the injection must apply to the gate source')
  const tmp = 'tools/.audit-gate-stale.test.mjs'
  writeFileSync(tmp, source)
  try {
    const run = spawnSync(process.execPath, [tmp], { encoding: 'utf8' })
    assert.equal(run.status, 1, 'a stale allowance must fail the build')
    assert.match(run.stderr, /no longer reported|not allowlisted/, 'the failure must name the cause')
  } finally {
    rmSync(tmp, { force: true })
  }
})
