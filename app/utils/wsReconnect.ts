/**
 * Reconnect policy for the browser <-> backend WebSocket.
 *
 * The backend already resumes the provider side, but the browser socket is the
 * one that actually drops (proxy idle timeout, laptop sleep, network blip).
 * These helpers keep the policy pure so it can be tested without a socket.
 */

/** Total attempts after the initial connect before the UI gives up. */
export const MAX_RECONNECT_ATTEMPTS = 4

/** WebSocket close code sent by the server when draining on shutdown. */
export const WS_CLOSE_GOING_AWAY = 1001

/** Backoff for attempt n (1-based): 500ms, 1s, 2s, 4s, then capped at 8s. */
export function reconnectDelayMs(attempt: number): number {
  if (!Number.isFinite(attempt) || attempt < 1) return 0
  return Math.min(8000, 500 * 2 ** (attempt - 1))
}

/**
 * A drop is only worth retrying when it was not requested by the user, the
 * server is not intentionally shutting down (1001 / server_draining), the
 * call was actually live, and the attempt budget is not spent.
 */
export function shouldAttemptReconnect(state: {
  userEnded: boolean
  wasActive: boolean
  attempt: number
  max?: number
  closeCode?: number
  serverDraining?: boolean
}): boolean {
  if (state.closeCode === WS_CLOSE_GOING_AWAY || state.serverDraining) {
    return false
  }
  const max = state.max ?? MAX_RECONNECT_ATTEMPTS
  return !state.userEnded && state.wasActive && state.attempt < max
}
