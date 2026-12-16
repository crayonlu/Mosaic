import { describe, expect, test } from 'bun:test'
import { flushPendingMutations } from './flush.ts'
import { createPendingMutation } from './writeQueue.ts'

function fakeStore(initial) {
  let items = initial
  return {
    list: async () => items,
    update: async (id, patch) => {
      items = items.map(item => (item.id === id ? { ...item, ...patch } : item))
    },
    delete: async id => {
      items = items.filter(item => item.id !== id)
    },
    get: () => items,
  }
}

const baseNow = 1_700_000_000_000
const queued = createPendingMutation({
  id: 'q1',
  type: 'memo.create',
  entityId: 'local-1',
  payload: { data: { content: 'hello' }, tempId: 'local-1' },
  idempotencyKey: 'key-1',
  now: baseNow,
})

describe('offline queued write flush', () => {
  test('reconnect flush succeeds once and removes the queued mutation', async () => {
    const store = fakeStore([queued])
    let calls = 0
    const api = {
      createMemo: async (_payload, key) => {
        calls += 1
        expect(key).toBe('key-1')
        return { id: 'remote-1' }
      },
      updateMemo: async () => ({}),
      deleteMemo: async () => {},
      updateDiary: async () => ({}),
    }
    const applied = []
    const result = await flushPendingMutations({
      api,
      store,
      now: () => baseNow,
      online: () => true,
      onApplied: (_, response) => applied.push(response),
    })
    expect(result).toEqual({ attempted: 1, succeeded: 1, failed: 0 })
    expect(calls).toBe(1)
    expect(applied).toEqual([{ id: 'remote-1' }])
    expect(store.get()).toEqual([])
  })

  test('offline writes never flush until reconnect', async () => {
    const store = fakeStore([queued])
    let calls = 0
    const api = {
      createMemo: async () => {
        calls += 1
        return {}
      },
      updateMemo: async () => ({}),
      deleteMemo: async () => {},
      updateDiary: async () => ({}),
    }
    const result = await flushPendingMutations({ api, store, online: () => false })
    expect(result.attempted).toBe(0)
    expect(calls).toBe(0)
    expect(store.get()).toHaveLength(1)
  })

  test('failed request keeps one mutation with the same idempotency key and retries later', async () => {
    let time = baseNow
    const store = fakeStore([queued])
    let calls = 0
    const api = {
      createMemo: async () => {
        calls += 1
        throw new Error('Network request failed')
      },
      updateMemo: async () => ({}),
      deleteMemo: async () => {},
      updateDiary: async () => ({}),
    }
    await flushPendingMutations({ api, store, now: () => time })
    expect(calls).toBe(1)
    expect(store.get()).toHaveLength(1)
    expect(store.get()[0].idempotencyKey).toBe('key-1')
    expect(store.get()[0].attempts).toBe(1)

    time += 4_999
    const early = await flushPendingMutations({ api, store, now: () => time })
    expect(early.attempted).toBe(0)

    time += 1
    const retry = await flushPendingMutations({ api, store, now: () => time })
    expect(retry.attempted).toBe(1)
    expect(store.get()).toHaveLength(1)
    expect(store.get()[0].idempotencyKey).toBe('key-1')
    expect(calls).toBe(2)
  })
})
