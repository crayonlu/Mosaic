import { describe, expect, test } from 'bun:test'
import { handleApiError } from './apiErrorHandler.ts'

function deps(overrides = {}) {
  return {
    t: key => key,
    isConnected: true,
    dispatch: event => events.push(event),
    redirect: path => redirects.push(path),
    toastError: message => toasts.push(message),
    ...overrides,
  }
}

let events = []
let redirects = []
let toasts = []
function reset() {
  events = []
  redirects = []
  toasts = []
}

describe('shipped API error handler', () => {
  test('a real 401 request failure reports AUTH_EXPIRED and redirects', () => {
    reset()
    handleApiError({ status: 401, message: 'Unauthorized' }, deps())
    expect(events).toHaveLength(1)
    expect(events[0].type).toBe('AUTH_EXPIRED')
    expect(redirects).toEqual(['/setup'])
    expect(toasts).toEqual([])
  })

  test('403 shows a permission message without auth-expired state', () => {
    reset()
    handleApiError({ status: 403 }, deps())
    expect(events).toEqual([])
    expect(toasts).toEqual(['errorHandler.noPermission'])
  })

  test('network failures while offline are visible instead of silent', () => {
    reset()
    handleApiError(new Error('Network request failed'), deps({ isConnected: false }))
    expect(toasts).toEqual(['offline.cannotConnect'])
  })

  test('5xx responses show the server error message', () => {
    reset()
    handleApiError({ status: 503 }, deps())
    expect(toasts).toEqual(['errorHandler.serverError'])
    expect(events).toEqual([])
  })
})
