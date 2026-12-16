import { describe, expect, test } from 'bun:test'
import {
  backoffDelay,
  canUseRemoteWrite,
  initialConnectivityState,
  shouldProbeServer,
  transitionConnectivity,
} from './connectionMachine.ts'

const t0 = 1_700_000_000_000
const send = (state, event) => transitionConnectivity(state, { ...event })

describe('connectivity state machine', () => {
  test('cold start is unknown and cannot write remotely', () => {
    const state = initialConnectivityState(t0)
    expect(state.phase).toBe('unknown')
    expect(canUseRemoteWrite(state)).toBe(false)
  })

  test('network loss from online is immediately offline with no pending retry', () => {
    let s = initialConnectivityState(t0)
    s = send(s, { type: 'NETWORK_CHANGED', status: 'online', at: t0 })
    s = send(s, { type: 'HEALTH_OK', at: t0 + 10 })
    expect(s.phase).toBe('online')
    s = send(s, { type: 'NETWORK_CHANGED', status: 'offline', at: t0 + 20 })
    expect(s.phase).toBe('offline')
    expect(s.nextRetryAt).toBeNull()
    expect(s.server).toBe('unknown')
  })

  test('recovery starts reconnecting and schedules an immediate probe', () => {
    let s = initialConnectivityState(t0)
    s = send(s, { type: 'NETWORK_CHANGED', status: 'offline', at: t0 })
    s = send(s, { type: 'NETWORK_CHANGED', status: 'online', at: t0 + 100 })
    expect(s.phase).toBe('reconnecting')
    expect(s.server).toBe('checking')
    expect(shouldProbeServer(s, t0 + 100)).toBe(false) // checking blocks duplicate probes
    expect(s.nextRetryAt).toBe(t0 + 100)
  })

  test('successful health probe reaches online and resets backoff', () => {
    let s = initialConnectivityState(t0)
    s = send(s, { type: 'NETWORK_CHANGED', status: 'online', at: t0 })
    s = send(s, { type: 'HEALTH_CHECK_STARTED', at: t0 + 1 })
    s = send(s, { type: 'HEALTH_FAILED', kind: 'server', at: t0 + 2 })
    s = send(s, { type: 'HEALTH_OK', at: t0 + 3 })
    expect(s.phase).toBe('online')
    expect(s.retryAttempt).toBe(0)
    expect(s.nextRetryAt).toBeNull()
    expect(s.lastOnlineAt).toBe(t0 + 3)
    expect(canUseRemoteWrite(s)).toBe(true)
  })

  test('health failure enters degraded with exponential backoff', () => {
    let s = initialConnectivityState(t0)
    s = send(s, { type: 'NETWORK_CHANGED', status: 'online', at: t0 })
    s = send(s, { type: 'HEALTH_CHECK_STARTED', at: t0 + 1 })
    s = send(s, { type: 'HEALTH_FAILED', kind: 'timeout', at: t0 + 100, message: 'timeout' })
    expect(s.phase).toBe('degraded')
    expect(s.errorKind).toBe('timeout')
    expect(s.retryAttempt).toBe(1)
    expect(s.nextRetryAt).toBe(t0 + 100 + backoffDelay(1))
    expect(shouldProbeServer(s, t0 + 100 + backoffDelay(1) - 1)).toBe(false)
    expect(shouldProbeServer(s, t0 + 100 + backoffDelay(1))).toBe(true)
    s = send(s, { type: 'RETRY_DUE', at: t0 + 100 + backoffDelay(1) })
    expect(s.phase).toBe('reconnecting')
    s = send(s, { type: 'HEALTH_CHECK_STARTED', at: t0 + 100 + backoffDelay(1) + 1 })
    s = send(s, { type: 'HEALTH_FAILED', kind: 'server', at: t0 + 2000 })
    expect(s.retryAttempt).toBe(2)
    expect(s.nextRetryAt).toBe(t0 + 2000 + backoffDelay(2))
  })

  test('backoff caps at five minutes', () => {
    expect(backoffDelay(1)).toBe(5_000)
    expect(backoffDelay(2)).toBe(10_000)
    expect(backoffDelay(20)).toBe(300_000)
  })

  test('auth expiry wins over recovery and network changes', () => {
    let s = initialConnectivityState(t0)
    s = send(s, { type: 'AUTH_EXPIRED', at: t0, message: 'expired' })
    expect(s.phase).toBe('authExpired')
    s = send(s, { type: 'NETWORK_CHANGED', status: 'offline', at: t0 + 10 })
    expect(s.phase).toBe('authExpired')
    s = send(s, { type: 'NETWORK_CHANGED', status: 'online', at: t0 + 20 })
    expect(s.phase).toBe('authExpired')
    expect(s.nextRetryAt).toBeNull()
  })

  test('foreground from degraded reconnects immediately', () => {
    let s = initialConnectivityState(t0)
    s = send(s, { type: 'NETWORK_CHANGED', status: 'online', at: t0 })
    s = send(s, { type: 'HEALTH_FAILED', kind: 'server', at: t0 + 100 })
    expect(s.phase).toBe('degraded')
    s = send(s, { type: 'APP_FOREGROUND', at: t0 + 200 })
    expect(s.phase).toBe('reconnecting')
    expect(s.nextRetryAt).toBe(t0 + 200)
  })
})
