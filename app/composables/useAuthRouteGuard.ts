import { computed, watch, type Ref } from 'vue'
// Relative `.ts` specifier, matching useAuth.ts: the node test runner imports
// this module directly and does not resolve the `~` alias.
import { useAuth, type AuthState } from './useAuth.ts'

/**
 * Which page a visitor may see, decided from the auth state alone.
 *
 * Pure so the mapping is unit-testable without a router. `loading` never
 * redirects: a refresh would flash the wrong page before `/auth/me` resolves.
 */
export function redirectTargetFor(
  required: 'ready' | 'loggedOut',
  state: AuthState
): string | null {
  if (state === 'loading') return null
  if (required === 'loggedOut' && state === 'ready') return '/app'
  if (required === 'ready' && state === 'loggedOut') return '/signin'
  return null
}

/**
 * Whether the page must keep showing its placeholder instead of its content.
 *
 * That is true while the boot is in flight **and** whenever the guard is about
 * to send the visitor elsewhere. The second half matters: `redirectTargetFor`
 * decides synchronously but `navigateTo` resolves on a later tick, so a
 * state that is about to redirect would flash the wrong page for one frame.
 * Holding until the navigation lands is what stops a signed-in visitor from
 * seeing the marketing page (or a signed-out one from seeing the chat shell).
 */
export function isHolding(required: 'ready' | 'loggedOut', state: AuthState): boolean {
  return state === 'loading' || redirectTargetFor(required, state) !== null
}

/**
 * Page-level auth gate. `pending` holds the frame (spinner) while the auth
 * boot is in flight and while a redirect is in flight, and the watch moves the
 * visitor to the page that fits their session. Navigation is client-only and
 * replaces history, so Back does not bounce between the two sides of the gate.
 *
 * There is exactly one post-login destination (`/app`), so no `?next=` is
 * carried through the redirect.
 */
export function useAuthRouteGuard(required: 'ready' | 'loggedOut'): {
  pending: Ref<boolean>
} {
  const auth = useAuth()

  watch(
    auth.state,
    (s) => {
      if (!import.meta.client) return
      const target = redirectTargetFor(required, s)
      if (target) navigateTo(target, { replace: true })
    },
    { immediate: true }
  )

  return { pending: computed(() => isHolding(required, auth.state.value)) }
}
