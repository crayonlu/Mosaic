export type PendingMutationType = 'memo.create' | 'memo.update' | 'memo.delete' | 'diary.update'

export type PendingMutationStatus = 'pending' | 'syncing' | 'failed' | 'completed'

export interface PendingMutation {
  id: string
  type: PendingMutationType
  entityId: string
  payload: Record<string, unknown>
  idempotencyKey: string
  status: PendingMutationStatus
  attempts: number
  nextRetryAt: number
  lastError: string | null
  createdAt: number
  updatedAt: number
}

export interface PendingMutationPatch {
  status?: PendingMutationStatus
  attempts?: number
  nextRetryAt?: number
  lastError?: string | null
  updatedAt?: number
}

const BASE_DELAY_MS = 5_000
const MAX_DELAY_MS = 300_000

export function mutationRetryDelay(attempt: number): number {
  if (attempt <= 0) return BASE_DELAY_MS
  return Math.min(BASE_DELAY_MS * 2 ** Math.min(attempt - 1, 6), MAX_DELAY_MS)
}

export function createPendingMutation(input: {
  id: string
  type: PendingMutationType
  entityId: string
  payload: Record<string, unknown>
  idempotencyKey: string
  now: number
}): PendingMutation {
  return {
    id: input.id,
    type: input.type,
    entityId: input.entityId,
    payload: input.payload,
    idempotencyKey: input.idempotencyKey,
    status: 'pending',
    attempts: 0,
    nextRetryAt: input.now,
    lastError: null,
    createdAt: input.now,
    updatedAt: input.now,
  }
}

export function dedupeMutations(mutations: PendingMutation[]): PendingMutation[] {
  const seen = new Set<string>()
  return mutations.filter(mutation => {
    if (seen.has(mutation.idempotencyKey)) return false
    seen.add(mutation.idempotencyKey)
    return true
  })
}

export function selectDueMutations(
  mutations: PendingMutation[],
  now: number,
  options: { online: boolean; limit?: number } = { online: true }
): PendingMutation[] {
  if (!options.online) return []
  const limit = options.limit ?? 20
  return dedupeMutations(mutations)
    .filter(
      mutation =>
        (mutation.status === 'pending' || mutation.status === 'failed') &&
        mutation.nextRetryAt <= now
    )
    .sort((a, b) => a.nextRetryAt - b.nextRetryAt || a.createdAt - b.createdAt)
    .slice(0, limit)
}

export function retryMutation(
  mutation: PendingMutation,
  input: { error: string; now: number }
): PendingMutationPatch {
  const attempts = mutation.attempts + 1
  return {
    status: 'pending',
    attempts,
    nextRetryAt: input.now + mutationRetryDelay(attempts),
    lastError: input.error,
    updatedAt: input.now,
  }
}

export function completeMutation(mutation: PendingMutation, now: number): PendingMutationPatch {
  return { status: 'completed', lastError: null, updatedAt: now }
}

export function pendingCount(mutations: PendingMutation[]): number {
  return dedupeMutations(mutations).filter(
    mutation =>
      mutation.status === 'pending' || mutation.status === 'syncing' || mutation.status === 'failed'
  ).length
}
