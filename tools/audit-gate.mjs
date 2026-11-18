#!/usr/bin/env node
// Dependency audit gate.
//
// `npm audit --audit-level=high` fails on any high advisory, including ones
// upstream has not fixed yet. Today that is picomatch's ReDoS: 4.0.7 is the
// newest release and the advisory lists no patched version, while
// `npm audit fix --force` "fixes" it by DOWNGRADING nuxt 4.6 -> 4.3 and
// vue-router 5 -> 4. So the plain gate can only be satisfied by breaking the
// app, which is why it was red on main before this change.
//
// This gate keeps the check meaningful instead of loosening it:
//
//   - any advisory at or above the threshold that is not listed in ALLOWED
//     fails the build
//   - an ALLOWED entry must name the advisory, the package and a reason, and
//     the advisory must still be reported; once upstream fixes it (or it stops
//     being reported) the stale entry fails so it is removed rather than
//     silently protecting nothing
//
// Raising the threshold or passing --force is not an alternative: that trades
// a visible red gate for an invisible one.
//
// Usage: node tools/audit-gate.mjs
import { execFileSync } from 'node:child_process'

const AUDIT_LEVEL = 'high'

// Advisories with no upstream fix yet. Re-check when the patch lands.
const ALLOWED = {
  // Build-time only: picomatch is reached through nuxt's toolchain (unplugin,
  // tinyglobby, vite) and tailwind's chokidar globs. Exploiting the ReDoS
  // requires an attacker-controlled extglob pattern; every pattern here comes
  // from our own config or a dependency manifest, and no user input reaches it.
  'GHSA-fc5q-39xc-vjpf': {
    package: 'picomatch',
    reason: 'ReDoS needs an attacker-controlled extglob pattern; all patterns are static build-time globs',
    reviewed: '2026-11-18',
  },
}

// npm audit exits non-zero when it finds anything; the JSON is what matters.
let audit
try {
  audit = JSON.parse(execFileSync('npm', ['audit', '--json'], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }))
} catch (err) {
  if (!err.stdout) {
    console.error('audit gate: could not run `npm audit --json`')
    console.error(err.message)
    process.exit(1)
  }
  audit = JSON.parse(err.stdout)
}

// Collapse one advisory reached through many packages into one finding.
const SEVERITY_RANK = { info: 0, low: 1, moderate: 2, high: 3, critical: 4 }
const floor = SEVERITY_RANK[AUDIT_LEVEL]
const reported = new Map()

for (const [pkgName, entry] of Object.entries(audit.vulnerabilities ?? {})) {
  if (SEVERITY_RANK[entry.severity] < floor) continue
  for (const via of entry.via ?? []) {
    if (typeof via === 'string') continue // transitive package name, not an advisory
    const id = (via.url ?? '').split('/').pop() || via.title || 'unknown'
    if (!reported.has(id)) {
      reported.set(id, {
        id,
        title: via.title ?? id,
        url: via.url ?? '',
        range: via.range ?? '',
        severity: entry.severity,
        packages: new Set(),
      })
    }
    reported.get(id).packages.add(pkgName)
  }
}

const describe = (a) =>
  `  ${a.id} (${a.severity}) ${a.title}\n    ${a.url}\n    affected range: ${a.range}\n    reached via: ${[...a.packages].join(', ')}`

const unexpected = [...reported.values()].filter((a) => !ALLOWED[a.id])
const stale = Object.entries(ALLOWED).filter(([id]) => !reported.has(id))

if (unexpected.length) {
  console.error(`audit gate: ${unexpected.length} advisory(ies) at ${AUDIT_LEVEL}+ are not allowlisted`)
  for (const a of unexpected) console.error(describe(a))
  console.error('\naudit gate: fix them, or add the GHSA id to ALLOWED in tools/audit-gate.mjs')
  console.error('           with the package, a reason and today\'s date.')
}

if (stale.length) {
  console.error(`audit gate: ${stale.length} allowlisted advisory(ies) are no longer reported`)
  for (const [id, a] of stale) console.error(`  ${id} (${a.package}) — remove it from ALLOWED`)
  console.error('\naudit gate: an allowance that protects nothing hides the next real finding.')
}

for (const [id, allowance] of Object.entries(ALLOWED)) {
  if (!reported.has(id)) continue
  console.log(`audit gate: accepted ${id} (${allowance.package}) — ${allowance.reason}`)
  console.log(`  reviewed ${allowance.reviewed} · https://github.com/advisories/${id}`)
}

if (unexpected.length || stale.length) process.exit(1)

console.log(`audit gate: clean (${reported.size} advisory(ies) at ${AUDIT_LEVEL}+, all allowlisted)`)
