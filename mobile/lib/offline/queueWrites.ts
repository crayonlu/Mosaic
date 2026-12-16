import type { CreateMemoRequest, MemoWithResources, UpdateMemoRequest } from '@mosaic/api'
import { queryClient } from '@/lib/query/client'
import { deleteLocalMemo, getMemo, upsertMemos } from '@/lib/storage/repositories'
import { createPendingMutation } from './writeQueue'

function localId(prefix: string): string {
  return `${prefix}-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
}

function invalidateMemoQueries() {
  void queryClient.invalidateQueries({ queryKey: ['memos'] })
  void queryClient.invalidateQueries({ queryKey: ['stats'] })
}

export async function queueCreateMemo(data: CreateMemoRequest): Promise<MemoWithResources> {
  const now = Date.now()
  const id = localId('local')
  const memo: MemoWithResources = {
    id,
    content: data.content,
    tags: data.tags ?? [],
    resources: [],
    isArchived: false,
    diaryDate: data.diaryDate ?? undefined,
    aiSummary: data.aiSummary ?? undefined,
    revisionCount: 1,
    createdAt: now,
    updatedAt: now,
  }
  await upsertMemos([memo])
  await enqueue('memo.create', id, { data, tempId: id })
  queryClient.setQueryData(['memo', id], memo)
  invalidateMemoQueries()
  return memo
}

export async function queueUpdateMemo(
  id: string,
  data: UpdateMemoRequest
): Promise<MemoWithResources | undefined> {
  const memo = await getMemo(id)
  if (!memo) return undefined
  const now = Date.now()
  const updated: MemoWithResources = {
    ...memo,
    ...data,
    isArchived: data.isArchived ?? memo.isArchived,
    diaryDate: data.diaryDate === undefined ? memo.diaryDate : (data.diaryDate ?? undefined),
    aiSummary: data.aiSummary === undefined ? memo.aiSummary : (data.aiSummary ?? undefined),
    updatedAt: now,
  }
  await upsertMemos([updated])
  await enqueue('memo.update', id, { data, baseVersion: memo.revisionCount })
  queryClient.setQueryData(['memo', id], updated)
  invalidateMemoQueries()
  return updated
}

export async function queueDeleteMemo(id: string): Promise<void> {
  await deleteLocalMemo(id)
  await enqueue('memo.delete', id, {})
  queryClient.removeQueries({ queryKey: ['memo', id] })
  invalidateMemoQueries()
}

async function enqueue(
  type: 'memo.create' | 'memo.update' | 'memo.delete',
  entityId: string,
  payload: Record<string, unknown>
) {
  const now = Date.now()
  const key = `${type}:${entityId}:${now}`
  const { enqueuePendingMutation } = await import('@/lib/storage/repositories')
  await enqueuePendingMutation(
    createPendingMutation({
      id: localId('queue'),
      type,
      entityId,
      payload,
      idempotencyKey: key,
      now,
    })
  )
  void queryClient.invalidateQueries({ queryKey: ['pending-mutations'] })
}
