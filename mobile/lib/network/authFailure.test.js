import { describe, expect, test } from 'bun:test'
import { reportAuthExpired } from './authFailure.ts'
import { initialConnectivityState, transitionConnectivity } from './connectionMachine.ts'

describe('auth failure reporting', () => {
  test('reports AUTH_EXPIRED through the shipped helper', () => {
    const events = []
    reportAuthExpired(event => events.push(event), 'Session expired')
    expect(events).toHaveLength(1)
    expect(events[0].type).toBe('AUTH_EXPIRED')
    expect(events[0].message).toBe('Session expired')
  })

  test('an online session transitions to authExpired after a reported 401', () => {
    const t0 = 1_700_000_000_000
    let state = initialConnectivityState(t0)
    state = transitionConnectivity(state, { type: 'NETWORK_CHANGED', status: 'online', at: t0 })
    state = transitionConnectivity(state, { type: 'HEALTH_OK', at: t0 + 1 })
    expect(state.phase).toBe('online')

    const events = []
    reportAuthExpired(event => events.push(event))
    state = transitionConnectivity(state, { ...events[0], at: t0 + 2 })
    expect(state.phase).toBe('authExpired')
    expect(state.nextRetryAt).toBeNull()
  })
})
