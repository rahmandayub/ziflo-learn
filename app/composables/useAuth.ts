import { ref, type Ref } from 'vue'
import { t } from '../utils/i18n.ts'

export type AuthState = 'loading' | 'loggedOut' | 'ready'

export interface AuthUser {
  email?: string
  name?: string
  avatar_url?: string
  [key: string]: unknown
}

export interface AuthPreferences {
  target_language?: string
  level?: string
  accent?: string
  voice?: string
  character?: string
  style_suggestions?: boolean
  [key: string]: unknown
}

export interface AuthFetchResponse {
  ok: boolean
  status: number
  json(): Promise<unknown>
}

export type AuthFetch = (url: string, init?: RequestInit) => Promise<AuthFetchResponse>

export interface AuthControllerDeps {
  fetchFn?: AuthFetch
  location?: { search?: string; pathname?: string; assign?: (url: string) => void }
  history?: { replaceState: (data: unknown, unused: string, url: string) => void }
  autoBoot?: boolean
}

export interface AuthHints {
  linkedPasswordCleared: boolean
  reauthMismatch: boolean
  viewDeleteAccount: boolean
  cleanedSearch: string
}

// The only supported post-reauth destination. It is a fixed enum because the
// backend OAuth state store keys on this exact string, never an arbitrary path.
export type AuthReturnView = '' | 'delete-account'

export interface RequireLoginOptions {
  returnView?: AuthReturnView
  notice?: string
}

const AUTH_HEADERS: Record<string, string> = {
  'X-Requested-With': 'Ziflo',
  Accept: 'application/json',
  'Content-Type': 'application/json',
}

export function consumeAuthHints(
  search: string,
  onClean?: (cleanedSearch: string) => void
): AuthHints {
  const params = new URLSearchParams(search.startsWith('?') ? search.slice(1) : search)
  const linkedPasswordCleared = params.get('linked_password_cleared') === '1'
  const reauthMismatch = params.get('reauth_mismatch') === '1'
  const viewDeleteAccount = params.get('view') === 'delete-account'
  if (!linkedPasswordCleared && !reauthMismatch && !viewDeleteAccount) {
    return { linkedPasswordCleared, reauthMismatch, viewDeleteAccount, cleanedSearch: search }
  }
  params.delete('linked_password_cleared')
  params.delete('reauth_mismatch')
  if (viewDeleteAccount) params.delete('view')
  const rest = params.toString()
  const cleanedSearch = rest ? `?${rest}` : ''
  if (onClean) onClean(cleanedSearch)
  return { linkedPasswordCleared, reauthMismatch, viewDeleteAccount, cleanedSearch }
}

export function createAuthController(deps: AuthControllerDeps = {}) {
  const fetchFn: AuthFetch =
    deps.fetchFn ??
    ((url, init) => globalThis.fetch(url, init) as unknown as Promise<AuthFetchResponse>)
  const loc = deps.location ?? (typeof window !== 'undefined' ? window.location : undefined)

  const state: Ref<AuthState> = ref<AuthState>('loading')
  const user: Ref<AuthUser | null> = ref<AuthUser | null>(null)
  const preferences: Ref<AuthPreferences> = ref<AuthPreferences>({})
  const error = ref('')
  const notice = ref('')
  const hasGoogle = ref(false)
  const hasPassword = ref(false)
  const correctionsMigrated = ref(false)
  // BYOK: whether the account has a stored Gemini key. The call button is
  // gated on this; the key itself never reaches the browser.
  const hasApiKey = ref(false)
  // emailVerified drives the "confirm your email" banner and mirrors the
  // server's gate: with a mailer configured, an unverified account can sign in
  // and browse but cannot start a call.
  const emailVerified = ref(false)
  // Last four characters of the stored key, for the settings label only.
  const apiKeyLast4 = ref('')
  // Fixed enum consumed by loginWithGoogle after a reauth-required action.
  const returnView = ref<AuthReturnView>('')
  // Whether the delete-account confirmation view is open. Set by the local
  // control or by the post-callback `view=delete-account` hint.
  const showDeleteAccount = ref(false)

  const request = async (
    url: string,
    init?: RequestInit
  ): Promise<{ res: AuthFetchResponse; payload: Record<string, unknown> | null }> => {
    try {
      const res = await fetchFn(url, {
        ...init,
        headers: { ...AUTH_HEADERS, ...(init?.headers ?? {}) },
      })
      let payload: Record<string, unknown> | null = null
      try {
        payload = (await res.json()) as Record<string, unknown> | null
      } catch {
        payload = null
      }
      return { res, payload }
    } catch {
      return {
        res: { ok: false, status: 0, json: async () => null },
        payload: null,
      }
    }
  }

  const clearIdentity = () => {
    user.value = null
    preferences.value = {}
    hasGoogle.value = false
    hasPassword.value = false
    correctionsMigrated.value = false
    hasApiKey.value = false
    apiKeyLast4.value = ''
    emailVerified.value = false
    returnView.value = ''
    showDeleteAccount.value = false
  }

  const refresh = async (): Promise<boolean> => {
    const { res, payload } = await request('/auth/me', { method: 'GET' })
    if (res.ok) {
      user.value = (payload?.user as AuthUser) ?? null
      preferences.value = (payload?.preferences as AuthPreferences) ?? {}
      hasGoogle.value = payload?.hasGoogle === true
      hasPassword.value = payload?.hasPassword === true
      correctionsMigrated.value = payload?.correctionsMigrated === true
      hasApiKey.value = payload?.has_api_key === true
      emailVerified.value = payload?.email_verified === true
      state.value = 'ready'
      error.value = ''
      // A reauth_required deletion parks the fixed return enum. Both a password
      // login and a Google callback that resolves here resume the delete view.
      if (returnView.value === 'delete-account') showDeleteAccount.value = true
      return true
    }
    state.value = 'loggedOut'
    clearIdentity()
    error.value = res.status === 401 ? t('authRequired') : ''
    return false
  }

  const login = async (email: string, password: string): Promise<boolean> => {
    error.value = ''
    const { res, payload } = await request('/auth/login', {
      method: 'POST',
      body: JSON.stringify({ email, password }),
    })
    if (!res.ok) {
      error.value =
        payload?.code === 'invalid_credentials' ? t('invalid_credentials') : t('auth.loginFailed')
      return false
    }
    return refresh()
  }

  const register = async (name: string, email: string, password: string): Promise<boolean> => {
    error.value = ''
    const { res } = await request('/auth/register', {
      method: 'POST',
      body: JSON.stringify({ email, password, ...(name ? { name } : {}) }),
    })
    if (!res.ok) {
      error.value = t('auth.registerFailed')
      return false
    }
    return refresh()
  }

  // Ask for another verification link. The outcome is a small enum rather than
  // a boolean so the banner can say "already sent" versus "that failed"; the
  // server owns the real budget (3/hour per user).
  const resendVerification = async (): Promise<'sent' | 'limited' | 'unavailable' | 'failed'> => {
    const { res } = await request('/auth/verify-email/resend', { method: 'POST' })
    if (res.ok) return 'sent'
    if (res.status === 429) return 'limited'
    if (res.status === 503) return 'unavailable'
    return 'failed'
  }

  // Account recovery. Each call returns a small outcome enum instead of a
  // boolean so a page can say "check your inbox" versus "too many tries"
  // without re-deriving it from HTTP statuses.
  const forgotPassword = async (
    email: string
  ): Promise<'sent' | 'limited' | 'unavailable' | 'failed'> => {
    const { res } = await request('/auth/password/forgot', {
      method: 'POST',
      body: JSON.stringify({ email }),
    })
    if (res.ok) return 'sent'
    if (res.status === 429) return 'limited'
    if (res.status === 503) return 'unavailable'
    return 'failed'
  }

  // The server signs the user in on success (they proved the mailbox and chose
  // the password), so the session is refreshed rather than left stale.
  const resetPassword = async (
    token: string,
    password: string
  ): Promise<'changed' | 'invalid_link' | 'failed'> => {
    const { res, payload } = await request('/auth/password/reset', {
      method: 'POST',
      body: JSON.stringify({ token, password }),
    })
    if (res.ok) {
      await refresh()
      return 'changed'
    }
    const code = (payload as { code?: string } | null)?.code
    if (code === 'invalid_token') return 'invalid_link'
    return 'failed'
  }

  const changePassword = async (
    currentPassword: string,
    newPassword: string
  ): Promise<'changed' | 'wrong_current' | 'no_password' | 'failed'> => {
    const { res, payload } = await request('/auth/password/change', {
      method: 'POST',
      body: JSON.stringify({ current_password: currentPassword, new_password: newPassword }),
    })
    if (res.ok) {
      await refresh()
      return 'changed'
    }
    const code = (payload as { code?: string } | null)?.code
    if (code === 'invalid_credentials') return 'wrong_current'
    if (code === 'password_not_set') return 'no_password'
    return 'failed'
  }

  // Drop the in-memory session and send the user to the login screen. Used by
  // the live-session pre-flight (expired session) and by delete-account's
  // reauth_required response, with a fixed return enum for the latter.
  const requireLogin = (opts: RequireLoginOptions = {}) => {
    state.value = 'loggedOut'
    clearIdentity()
    error.value = ''
    returnView.value = opts.returnView ?? ''
    notice.value = opts.notice ?? t('authRequired')
  }

  const openDeleteAccount = () => {
    error.value = ''
    showDeleteAccount.value = true
  }

  const closeDeleteAccount = () => {
    showDeleteAccount.value = false
  }

  const loginWithGoogle = (target?: AuthReturnView) => {
    const view = target ?? returnView.value
    const url = `/auth/google/start${view ? `?return=${encodeURIComponent(view)}` : ''}`
    if (loc && typeof loc.assign === 'function') {
      loc.assign(url)
      return
    }
    if (typeof window !== 'undefined') window.location.assign(url)
  }

  // Self-service account deletion. A stale session gets 403 reauth_required:
  // keep the account intact, send the user back through sign-in, and remember
  // the fixed return enum so the delete view resumes after re-auth.
  const deleteAccount = async (password?: string): Promise<boolean> => {
    error.value = ''
    // Password-bearing accounts must re-confirm the password: the backend
    // rejects an empty body with 400 validation_failed. Google-only accounts
    // rely on the fresh-login check and send no body at all.
    const needsPassword = hasPassword.value
    if (needsPassword && !password) {
      error.value = t('auth.passwordRequired')
      return false
    }
    const { res, payload } = await request('/me/account', {
      method: 'DELETE',
      ...(needsPassword ? { body: JSON.stringify({ password }) } : {}),
    })
    if (res.status === 403 && payload?.code === 'reauth_required') {
      requireLogin({ returnView: 'delete-account', notice: t('auth.reauthRequired') })
      return false
    }
    if (!res.ok) {
      error.value = t('auth.deleteFailed')
      return false
    }
    state.value = 'loggedOut'
    clearIdentity()
    notice.value = ''
    return true
  }

  const logout = async (): Promise<void> => {
    await request('/auth/logout', { method: 'POST' })
    state.value = 'loggedOut'
    clearIdentity()
    error.value = ''
  }

  const updatePreferences = async (patch: AuthPreferences): Promise<boolean> => {
    const { res, payload } = await request('/me/preferences', {
      method: 'PUT',
      body: JSON.stringify(patch),
    })
    if (!res.ok) {
      error.value = t('auth.preferencesFailed')
      return false
    }
    preferences.value = (payload?.preferences as AuthPreferences) ?? {
      ...preferences.value,
      ...patch,
    }
    return true
  }

  const clearNotice = () => {
    notice.value = ''
  }

  // BYOK key management. The key is sent once over the authenticated session
  // and never read back; the server returns presence and last4 only.
  const saveApiKey = async (apiKey: string): Promise<boolean> => {
    error.value = ''
    const { res, payload } = await request('/me/api-key', {
      method: 'PUT',
      body: JSON.stringify({ api_key: apiKey }),
    })
    if (!res.ok) {
      error.value =
        (payload?.message as string) || t('auth.apiKeySaveFailed')
      return false
    }
    hasApiKey.value = payload?.has_key === true
    apiKeyLast4.value = (payload?.last4 as string) ?? ''
    return true
  }

  const deleteApiKey = async (): Promise<boolean> => {
    error.value = ''
    const { res } = await request('/me/api-key', { method: 'DELETE' })
    if (!res.ok) {
      error.value = t('auth.apiKeyDeleteFailed')
      return false
    }
    hasApiKey.value = false
    apiKeyLast4.value = ''
    return true
  }

  const loadApiKeyMeta = async (): Promise<void> => {
    const { res, payload } = await request('/me/api-key', { method: 'GET' })
    if (!res.ok) return
    hasApiKey.value = payload?.has_key === true
    apiKeyLast4.value = (payload?.last4 as string) ?? ''
  }

  const hints = consumeAuthHints(loc?.search ?? '', (cleaned) => {
    const hist = deps.history ?? (typeof window !== 'undefined' ? window.history : undefined)
    if (hist && typeof hist.replaceState === 'function') {
      hist.replaceState(null, '', `${loc?.pathname || '/'}${cleaned}`)
    }
  })
  if (hints.linkedPasswordCleared) notice.value = t('auth.linkedPasswordCleared')
  else if (hints.reauthMismatch) notice.value = t('auth.reauthMismatch')
  if (hints.viewDeleteAccount) showDeleteAccount.value = true

  const booted = deps.autoBoot === false ? Promise.resolve(false) : refresh()

  return {
    state,
    user,
    preferences,
    error,
    notice,
    hasGoogle,
    hasPassword,
    correctionsMigrated,
    hasApiKey,
    apiKeyLast4,
    emailVerified,
    resendVerification,
    forgotPassword,
    resetPassword,
    changePassword,
    returnView,
    showDeleteAccount,
    register,
    login,
    loginWithGoogle,
    logout,
    deleteAccount,
    openDeleteAccount,
    closeDeleteAccount,
    requireLogin,
    refresh,
    updatePreferences,
    saveApiKey,
    deleteApiKey,
    loadApiKeyMeta,
    clearNotice,
    booted,
  }
}

let sharedAuth: ReturnType<typeof createAuthController> | null = null

export function useAuth() {
  if (!sharedAuth) {
    const browser = typeof window !== 'undefined'
    sharedAuth = createAuthController({
      fetchFn: (url, init) => globalThis.fetch(url, init) as unknown as Promise<AuthFetchResponse>,
      location: browser ? window.location : undefined,
      history: browser ? window.history : undefined,
      autoBoot: browser,
    })
  }
  return sharedAuth
}
