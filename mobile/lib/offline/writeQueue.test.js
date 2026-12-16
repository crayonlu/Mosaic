import { describe, expect, test } from 'bun:test'
import {
  completeMutation,
  createPendingMutation,
  dedupeMutations,
  mutationRetryDelay,
  pendingCount,
  retryMutation,
  selectDueMutations,
} from './writeQueue.ts'

const now = 1_700_000_000_000
const make = (overrides = {}) =>
  createPendingMutation({
    id: overrides.id ?? 'm1',
    type: overrides.type ?? 'memo.create',
    entityId: overrides.entityId ?? 'e1',
    payload: overrides.payload ?? { content: 'hello' },
    idempotencyKey: overrides.idempotencyKey ?? 'key-1',
    now,
  })

describe('offline write queue', () => {
  test('created mutation is pending and due immediately', () => {
    const mutation = make()
    expect(mutation.status).toBe('pending')
    expect(mutation.nextRetryAt).toBe(now)
    expect(selectDueMutations([mutation], now, { online: true })).toEqual([mutation])
  })

  test('offline never flushes even when mutations are due', () => {
    expect(selectDueMutations([make()], now, { online: false })).toEqual([])
  })

  test('repeated retries keep the same idempotency key and never duplicate', () => {
    let mutation = make()
    for (let i = 0; i < 3; i += 1) {
      const patch = retryMutation(mutation, { error: 'offline', now })
      mutation = { ...mutation, ...patch }
    }
    const list = dedupeMutations([mutation, mutation, make()])
    expect(list).toHaveLength(1)
    expect(list[0].idempotencyKey).toBe('key-1')
    expect(mutation.attempts).toBe(3)
    expect(mutation.nextRetryAt).toBe(now + mutationRetryDelay(3))
  })

  test('retry backoff is capped', () => {
    expect(mutationRetryDelay(1)).toBe(5_000)
    expect(mutationRetryDelay(20)).toBe(300_000)
  })

  test('failed mutation is retried only after nextRetryAt', () => {
    let mutation = make()
    mutation = { ...mutation, ...retryMutation(mutation, { error: 'timeout', now }) }
    expect(
      selectDueMutations([mutation], now + mutationRetryDelay(1) - 1, { online: true })
    ).toEqual([])
    expect(selectDueMutations([mutation], now + mutationRetryDelay(1), { online: true })).toEqual([
      mutation,
    ])
  })

  test('completion removes the mutation from pending count', () => {
    const mutation = make()
    expect(pendingCount([mutation])).toBe(1)
    expect(pendingCount([{ ...mutation, ...completeMutation(mutation, now) }])).toBe(0)
  })
})
