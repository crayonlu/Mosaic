import type { ConnectivityEvent } from './connectionMachine'

/** Builds the auth-expired connectivity event used by every shipped 401 path. */
export function authExpiredEvent(at: number = Date.now(), message?: string): ConnectivityEvent {
  return { type: 'AUTH_EXPIRED', at, message }
}

/** Reports a real 401 to the connectivity store without importing native modules. */
export function reportAuthExpired(
  dispatch: (event: ConnectivityEvent) => void,
  message?: string
): void {
  dispatch(authExpiredEvent(Date.now(), message))
}
