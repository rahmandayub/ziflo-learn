import { onMounted, onUnmounted, ref } from 'vue'

/**
 * Browser connectivity signal (SSR-safe).
 * Caller decides recovery: ChatPage shows a non-blocking banner mid-call and
 * auto-retries once on `online`; full offline takeover is rendered by the view.
 */
export function useOnlineStatus() {
  const isOnline = ref(true)

  const update = () =>
    (isOnline.value =
      typeof navigator !== 'undefined' && 'onLine' in navigator
        ? navigator.onLine
        : true)

  const onOnline = () => (isOnline.value = true)
  const onOffline = () => (isOnline.value = false)

  onMounted(() => {
    update()
    if (typeof window !== 'undefined') {
      window.addEventListener('online', onOnline)
      window.addEventListener('offline', onOffline)
    }
  })

  onUnmounted(() => {
    if (typeof window !== 'undefined') {
      window.removeEventListener('online', onOnline)
      window.removeEventListener('offline', onOffline)
    }
  })

  return { isOnline }
}
