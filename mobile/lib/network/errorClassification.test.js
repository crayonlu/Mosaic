import { describe, expect, test } from 'bun:test'
import { classifyReadError, describeReadError } from './errorClassification.ts'

describe('offline read error classification', () => {
  test('offline phase wins regardless of error shape', () => {
    expect(classifyReadError(new Error('boom'), 'offline')).toBe('offline')
  })

  test('auth status and phase are classified as auth', () => {
    expect(classifyReadError({ status: 401 }, 'online')).toBe('auth')
    expect(classifyReadError(new Error('expired'), 'authExpired')).toBe('auth')
  })

  test('5xx and degraded phase are server errors', () => {
    expect(classifyReadError({ status: 503 }, 'online')).toBe('server')
    expect(classifyReadError(new Error('unreachable'), 'degraded')).toBe('server')
  })

  test('timeout and network messages are distinguished', () => {
    expect(classifyReadError({ name: 'AbortError' }, 'online')).toBe('timeout')
    expect(classifyReadError(new Error('Network request failed'), 'online')).toBe('offline')
  })

  test('description keeps the raw message for actionable retry copy', () => {
    expect(describeReadError(new Error('Gateway timeout'), 'online')).toEqual({
      kind: 'timeout',
      message: 'Gateway timeout',
    })
  })
})
