import i18n from '@/lib/i18n'
import {
  type ConnectionErrorKind,
  type ConnectivityEvent,
  type ConnectivityState,
  initialConnectivityState,
  shouldProbeServer,
  transitionConnectivity,
} from '@/lib/network/connectionMachine'
import { getSyncEngine } from '@/lib/sync/engine'
import * as Network from 'expo-network'
import { AppState, type AppStateStatus } from 'react-native'
import { create } from 'zustand'
import { useAuthStore } from './authStore'

interface ConnectionStore extends ConnectivityState {
  machine: ConnectivityState
  isConnected: boolean
  isServerReachable: boolean
  lastConnectedAt: string | null
  checkInterval: number
  dispatch: (event: ConnectivityEvent) => void
  initialize: () => Promise<void>
  cleanup: () => void
  checkServerReachability: () => Promise<void>
}

let networkSubscription: { remove: () => void } | null = null
let appStateSubscription: { remove: () => void } | null = null
let retryTimer: ReturnType<typeof setTimeout> | null = null
let initialized = false

function clearRetryTimer() {
  if (retryTimer) {
    clearTimeout(retryTimer)
    retryTimer = null
  }
}

function derived(machine: ConnectivityState) {
  return {
    machine,
    network: machine.network,
    server: machine.server,
    phase: machine.phase,
    errorKind: machine.errorKind,
    retryAttempt: machine.retryAttempt,
    nextRetryAt: machine.nextRetryAt,
    lastOnlineAt: machine.lastOnlineAt,
    lastTransitionAt: machine.lastTransitionAt,
    lastError: machine.lastError,
    isConnected: machine.network === 'online' && machine.server === 'reachable',
    isServerReachable: machine.server === 'reachable',
    lastConnectedAt: machine.lastOnlineAt ? new Date(machine.lastOnlineAt).toISOString() : null,
  }
}

function eventMessage(kind: Exclude<ConnectionErrorKind, 'auth'>): string {
  if (kind === 'timeout') return i18n.t('error.timeoutMsg')
  if (kind === 'network') return i18n.t('error.connectFailedMsg')
  if (kind === 'config') return i18n.t('error.noEndpoint')
  return i18n.t('error.serverUnavailable')
}

export const useConnectionStore = create<ConnectionStore>((set, get) => {
  function commit(event: ConnectivityEvent) {
    const current = get().machine
    const machine = transitionConnectivity(current, event)
    set(derived(machine))
    scheduleRetry(machine)
    return machine
  }

  function scheduleRetry(machine: ConnectivityState) {
    clearRetryTimer()
    if (!shouldProbeServer(machine, Date.now()) || machine.nextRetryAt === null) return
    const delay = Math.max(0, machine.nextRetryAt - Date.now() + 10)
    retryTimer = setTimeout(() => {
      retryTimer = null
      const latest = get().machine
      if (!shouldProbeServer(latest, Date.now())) {
        scheduleRetry(latest)
        return
      }
      commit({ type: 'RETRY_DUE', at: Date.now() })
      void get().checkServerReachability()
    }, delay)
  }

  async function healthCheck() {
    const machine = get().machine
    if (machine.server === 'authExpired') return
    if (machine.network === 'offline') {
      commit({
        type: 'HEALTH_FAILED',
        kind: 'network',
        at: Date.now(),
        message: i18n.t('offline.cannotConnect'),
      })
      return
    }

    const serverUrl = useAuthStore.getState().serverUrl
    if (!serverUrl) {
      commit({
        type: 'HEALTH_FAILED',
        kind: 'config',
        at: Date.now(),
        message: i18n.t('error.noServerConfig'),
      })
      return
    }

    commit({ type: 'HEALTH_CHECK_STARTED', at: Date.now() })
    const controller = new AbortController()
    const timeoutId = setTimeout(() => controller.abort(), 5_000)
    try {
      const response = await fetch(`${serverUrl.replace(/\/$/, '')}/health`, {
        method: 'GET',
        signal: controller.signal,
      })
      if (!response.ok) {
        if (response.status === 401 || response.status === 403) {
          commit({ type: 'AUTH_EXPIRED', at: Date.now(), message: i18n.t('offline.authExpired') })
          return
        }
        const kind: Exclude<ConnectionErrorKind, 'auth'> =
          response.status >= 500 ? 'server' : 'config'
        commit({ type: 'HEALTH_FAILED', kind, at: Date.now(), message: eventMessage(kind) })
        return
      }
      const wasOffline = get().phase !== 'online'
      commit({ type: 'HEALTH_OK', at: Date.now() })
      if (wasOffline) {
        void getSyncEngine().sync()
      }
    } catch (error) {
      const isAbort = error instanceof Error && error.name === 'AbortError'
      const kind: Exclude<ConnectionErrorKind, 'auth'> = isAbort ? 'timeout' : 'network'
      commit({ type: 'HEALTH_FAILED', kind, at: Date.now(), message: eventMessage(kind) })
    } finally {
      clearTimeout(timeoutId)
    }
  }

  function handleAppState(state: AppStateStatus) {
    if (state !== 'active') return
    commit({ type: 'APP_FOREGROUND', at: Date.now() })
    void healthCheck()
  }

  function mapNetworkState(state: Network.NetworkState) {
    const online = state.isConnected === true && state.isInternetReachable !== false
    commit({ type: 'NETWORK_CHANGED', status: online ? 'online' : 'offline', at: Date.now() })
    if (online) void healthCheck()
  }

  return {
    ...derived(initialConnectivityState(Date.now())),
    checkInterval: 30_000,
    dispatch: commit,
    initialize: async () => {
      if (initialized) return
      initialized = true
      try {
        mapNetworkState(await Network.getNetworkStateAsync())
      } catch {
        mapNetworkState({ isConnected: false, isInternetReachable: false })
      }
      networkSubscription = Network.addNetworkStateListener(mapNetworkState)
      appStateSubscription = AppState.addEventListener('change', handleAppState)
    },
    cleanup: () => {
      networkSubscription?.remove()
      networkSubscription = null
      appStateSubscription?.remove()
      appStateSubscription = null
      clearRetryTimer()
      initialized = false
    },
    checkServerReachability: healthCheck,
  }
})
