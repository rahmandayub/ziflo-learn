/**
 * Test-only module resolver for the Nuxt app sources.
 *
 * The app is built by Nuxt, which resolves the `~/` alias and extensionless
 * TypeScript imports. Node's own resolver does neither, so a test that imports
 * a real composable (rather than reading its source) needs both rules. This
 * hook is registered from the test file itself, so `node --test tests/*.mjs`
 * keeps working with no extra flags and no new dependency.
 */
import { register } from 'node:module'
import { pathToFileURL } from 'node:url'

let registered = false

// Nuxt's `~/` alias points at app/, not the project root.
const APP_ROOT = pathToFileURL(new URL('../../app/', import.meta.url).pathname).href

const HOOK = `
const appRoot = ${JSON.stringify(APP_ROOT)};

export async function resolve(specifier, context, nextResolve) {
  // Resolve Nuxt's alias to a plain path first, then apply the extension rule.
  let target = specifier;
  if (specifier.startsWith('~/')) {
    target = new URL(specifier.slice(2), appRoot).href;
  }
  if (!/\\.[a-z0-9]+$/i.test(target)) {
    try {
      return await nextResolve(target + '.ts', context);
    } catch {
      // fall through to the default resolution
    }
  }
  return nextResolve(target, context);
}
`

export function registerNuxtResolver() {
  if (registered) return
  registered = true
  register('data:text/javascript,' + encodeURIComponent(HOOK))
}
