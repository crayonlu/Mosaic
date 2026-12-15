import { beforeEach, describe, expect, test } from 'bun:test'
import { withOfflineFallback } from './offlineRead.ts'
import { useReadStatusStore } from './readStatusStore.ts'

beforeEach(() => useReadStatusStore.getState().reset())

describe('withOfflineFallback shipped read path', () => {
  test('network success reports a fresh read and bypasses cache', async () => {
    let fallbackCalled = false
    const read = withOfflineFallback(async () => ({ items: ['remote'] }), {
      fallback: async () => {
        fallbackCalled = true
        return { items: ['local'] }
      },
    })
    expect(await read()).toEqual({ items: ['remote'] })
    expect(fallbackCalled).toBe(false)
    expect(useReadStatusStore.getState().source).toBe('network')
    expect(useReadStatusStore.getState().isStale).toBe(false)
  })

  test('request failure resolves from cached local data with stale metadata', async () => {
    const read = withOfflineFallback(
      async () => Promise.reject(new Error('Network request failed')),
      {
        fallback: async () => ({ items: ['local'] }),
      }
    )
    expect(await read()).toEqual({ items: ['local'] })
    const status = useReadStatusStore.getState()
    expect(status.source).toBe('cache')
    expect(status.isStale).toBe(true)
    expect(status.errorKind).toBe('offline')
    expect(status.message).toBe('Network request failed')
  })

  test('timeout with cache is classified as timeout, server failure as server', async () => {
    const timeout = withOfflineFallback(async () => Promise.reject({ name: 'AbortError' }), {
      fallback: async () => 'cached',
    })
    expect(await timeout()).toBe('cached')
    expect(useReadStatusStore.getState().errorKind).toBe('timeout')

    const server = withOfflineFallback(async () => Promise.reject({ status: 503 }), {
      fallback: async () => 'cached',
    })
    expect(await server()).toBe('cached')
    expect(useReadStatusStore.getState().errorKind).toBe('server')
  })

  test('no cache rethrows and reports an error source', async () => {
    const read = withOfflineFallback(async () => Promise.reject(new Error('server exploded')), {
      fallback: async () => undefined,
    })
    await expect(read()).rejects.toThrow('server exploded')
    expect(useReadStatusStore.getState().source).toBe('error')
    expect(useReadStatusStore.getState().isStale).toBe(false)
  })
})
