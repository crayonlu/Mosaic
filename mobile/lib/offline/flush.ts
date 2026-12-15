import { classifyReadError, extractErrorMessage } from '@/lib/network/errorClassification'
import {
  completeMutation,
  retryMutation,
  selectDueMutations,
  type PendingMutation,
  type PendingMutationPatch,
} from './writeQueue'

export interface QueueStoreAdapter {
  list(): Promise<PendingMutation[]>
  update(id: string, patch: PendingMutationPatch): Promise<void>
  delete(id: string): Promise<void>
}

export interface QueueApiAdapter {
  createMemo(payload: Record<string, unknown>, idempotencyKey: string): Promise<unknown>
  updateMemo(id: string, payload: Record<string, unknown>, idempotencyKey: string): Promise<unknown>
  deleteMemo(id: string, idempotencyKey: string): Promise<void>
  updateDiary(
    date: string,
    payload: Record<string, unknown>,
    idempotencyKey: string
  ): Promise<unknown>
}

export interface FlushResult {
  attempted: number
  succeeded: number
  failed: number
}

export interface FlushOptions {
  api: QueueApiAdapter
  store: QueueStoreAdapter
  now?: () => number
  online?: () => boolean
  limit?: number
  onApplied?: (mutation: PendingMutation, result: unknown) => void | Promise<void>
  onError?: (mutation: PendingMutation, error: unknown) => void
}

async function callApi(mutation: PendingMutation, api: QueueApiAdapter): Promise<unknown> {
  const key = mutation.idempotencyKey
  const payload = mutation.payload
  switch (mutation.type) {
    case 'memo.create':
      return api.createMemo((payload.data ?? payload) as Record<string, unknown>, key)
    case 'memo.update':
      return api.updateMemo(
        mutation.entityId,
        (payload.data ?? payload) as Record<string, unknown>,
        key
      )
    case 'memo.delete':
      return api.deleteMemo(mutation.entityId, key)
    case 'diary.update':
      return api.updateDiary(
        mutation.entityId,
        (payload.data ?? payload) as Record<string, unknown>,
        key
      )
  }
}

/** Flushes due queued writes. Pure adapters keep the retry/idempotency path testable. */
export async function flushPendingMutations(options: FlushOptions): Promise<FlushResult> {
  const result: FlushResult = { attempted: 0, succeeded: 0, failed: 0 }
  const now = options.now ?? Date.now
  const online = options.online ?? (() => true)
  if (!online()) return result

  const due = selectDueMutations(await options.store.list(), now(), {
    online: true,
    limit: options.limit,
  })

  for (const mutation of due) {
    result.attempted += 1
    await options.store.update(mutation.id, { status: 'syncing', updatedAt: now() })
    try {
      const response = await callApi(mutation, options.api)
      await options.onApplied?.(mutation, response)
      await options.store.update(mutation.id, completeMutation(mutation, now()))
      await options.store.delete(mutation.id)
      result.succeeded += 1
    } catch (error) {
      const kind = classifyReadError(error)
      const patch = retryMutation(mutation, {
        error: `${kind}: ${extractErrorMessage(error) ?? 'unknown'}`,
        now: now(),
      })
      await options.store.update(mutation.id, patch)
      options.onError?.(mutation, error)
      result.failed += 1
    }
  }
  return result
}
