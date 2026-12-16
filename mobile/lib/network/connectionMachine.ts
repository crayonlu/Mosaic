export type DeviceNetworkStatus = 'unknown' | 'online' | 'offline'
export type ServerReachability =
  | 'unknown'
  | 'checking'
  | 'reachable'
  | 'unreachable'
  | 'authExpired'
export type ConnectivityPhase =
  | 'unknown'
  | 'online'
  | 'degraded'
  | 'offline'
  | 'reconnecting'
  | 'authExpired'
export type ConnectionErrorKind = 'timeout' | 'server' | 'network' | 'auth' | 'config'

export interface ConnectivityState {
  network: DeviceNetworkStatus
  server: ServerReachability
  phase: ConnectivityPhase
  errorKind: ConnectionErrorKind | null
  retryAttempt: number
  nextRetryAt: number | null
  lastOnlineAt: number | null
  lastTransitionAt: number
  lastError: string | null
}

export type ConnectivityEvent =
  | { type: 'NETWORK_CHANGED'; status: 'online' | 'offline'; at: number }
  | { type: 'HEALTH_CHECK_STARTED'; at: number }
  | { type: 'HEALTH_OK'; at: number }
  | {
      type: 'HEALTH_FAILED'
      kind: Exclude<ConnectionErrorKind, 'auth'>
      at: number
      message?: string
    }
  | { type: 'RETRY_DUE'; at: number }
  | { type: 'APP_FOREGROUND'; at: number }
  | { type: 'AUTH_EXPIRED'; at: number; message?: string }
  | { type: 'RESET'; at: number }

const BASE_BACKOFF_MS = 5_000
const MAX_BACKOFF_MS = 300_000

export function backoffDelay(attempt: number): number {
  if (attempt <= 0) return BASE_BACKOFF_MS
  const delay = BASE_BACKOFF_MS * 2 ** Math.min(attempt - 1, 6)
  return Math.min(delay, MAX_BACKOFF_MS)
}

export function initialConnectivityState(at: number): ConnectivityState {
  return {
    network: 'unknown',
    server: 'unknown',
    phase: 'unknown',
    errorKind: null,
    retryAttempt: 0,
    nextRetryAt: null,
    lastOnlineAt: null,
    lastTransitionAt: at,
    lastError: null,
  }
}

function withTransition(
  state: ConnectivityState,
  patch: Partial<ConnectivityState>,
  at: number
): ConnectivityState {
  return { ...state, ...patch, lastTransitionAt: at }
}

function failedSchedule(
  state: ConnectivityState,
  at: number
): Pick<ConnectivityState, 'retryAttempt' | 'nextRetryAt'> {
  const retryAttempt = Math.min(state.retryAttempt + 1, 6)
  return { retryAttempt, nextRetryAt: at + backoffDelay(retryAttempt) }
}

/**
 * Pure connectivity state machine. Native/network/health adapters feed events
 * into it; the app only derives UI status from the returned state.
 */
export function transitionConnectivity(
  state: ConnectivityState,
  event: ConnectivityEvent
): ConnectivityState {
  switch (event.type) {
    case 'NETWORK_CHANGED': {
      if (event.status === 'offline') {
        return withTransition(
          state,
          {
            network: 'offline',
            server: state.server === 'authExpired' ? 'authExpired' : 'unknown',
            phase: state.server === 'authExpired' ? 'authExpired' : 'offline',
            errorKind: state.server === 'authExpired' ? state.errorKind : 'network',
            nextRetryAt: null,
          },
          event.at
        )
      }
      if (state.server === 'authExpired') {
        return withTransition(state, { network: 'online' }, event.at)
      }
      return withTransition(
        state,
        {
          network: 'online',
          server: 'checking',
          phase: 'reconnecting',
          errorKind: null,
          nextRetryAt: event.at,
        },
        event.at
      )
    }
    case 'HEALTH_CHECK_STARTED': {
      if (state.network === 'offline') return state
      return withTransition(
        state,
        {
          server: 'checking',
          phase: state.phase === 'degraded' ? 'reconnecting' : state.phase,
          nextRetryAt: null,
        },
        event.at
      )
    }
    case 'HEALTH_OK': {
      return withTransition(
        state,
        {
          network: state.network === 'offline' ? 'online' : state.network,
          server: 'reachable',
          phase: 'online',
          errorKind: null,
          retryAttempt: 0,
          nextRetryAt: null,
          lastOnlineAt: event.at,
          lastError: null,
        },
        event.at
      )
    }
    case 'HEALTH_FAILED': {
      if (state.network === 'offline') {
        return withTransition(state, { phase: 'offline', nextRetryAt: null }, event.at)
      }
      return withTransition(
        state,
        {
          server: 'unreachable',
          phase: 'degraded',
          errorKind: event.kind,
          lastError: event.message ?? null,
          ...failedSchedule(state, event.at),
        },
        event.at
      )
    }
    case 'RETRY_DUE': {
      if (state.network !== 'online' || state.server === 'authExpired') return state
      return withTransition(
        state,
        { server: 'checking', phase: 'reconnecting', nextRetryAt: null },
        event.at
      )
    }
    case 'APP_FOREGROUND': {
      if (state.network !== 'online' || state.server === 'authExpired') return state
      return withTransition(
        state,
        {
          server: 'checking',
          phase: state.phase === 'degraded' ? 'reconnecting' : state.phase,
          nextRetryAt: event.at,
        },
        event.at
      )
    }
    case 'AUTH_EXPIRED': {
      return withTransition(
        state,
        {
          server: 'authExpired',
          phase: 'authExpired',
          errorKind: 'auth',
          lastError: event.message ?? null,
          retryAttempt: 0,
          nextRetryAt: null,
        },
        event.at
      )
    }
    case 'RESET':
      return initialConnectivityState(event.at)
  }
}

export function shouldProbeServer(state: ConnectivityState, now: number): boolean {
  return (
    state.network === 'online' &&
    state.server !== 'reachable' &&
    state.server !== 'checking' &&
    state.server !== 'authExpired' &&
    state.nextRetryAt !== null &&
    now >= state.nextRetryAt
  )
}

export function canUseRemoteWrite(state: ConnectivityState): boolean {
  return state.phase === 'online'
}
