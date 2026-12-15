import { apiClient, type MemoWithResourcesResponse } from '@mosaic/api'
import { queryClient } from '@/lib/query/client'
import { useConnectionStore } from '@/stores/connectionStore'
import { diariesApi, memosApi } from '@mosaic/api'
import {
  deleteLocalMemo,
  listPendingMutations,
  updatePendingMutation,
  deletePendingMutation,
  upsertMemos,
  upsertResources,
} from '@/lib/storage/repositories'
import { flushPendingMutations, type QueueApiAdapter, type QueueStoreAdapter } from './flush'
import type { PendingMutation } from './writeQueue'

const store: QueueStoreAdapter = {
  list: listPendingMutations,
  update: updatePendingMutation,
  delete: deletePendingMutation,
}

const api: QueueApiAdapter = {
  createMemo: (payload, key) =>
    apiClient.postWithHeaders<MemoWithResourcesResponse>('/api/memos', payload, {
      'Idempotency-Key': key,
    }),
  updateMemo: (id, payload) => memosApi.update(id, payload as never),
  deleteMemo: id => memosApi.delete(id),
  updateDiary: (date, payload) => diariesApi.update(date, payload as never),
}

async function onApplied(mutation: PendingMutation, response: unknown) {
  if (mutation.type === 'memo.create') {
    const tempId = mutation.payload.tempId as string | undefined
    if (tempId) await deleteLocalMemo(tempId)
    const memo = response as MemoWithResourcesResponse | undefined
    if (memo?.id) {
      await upsertMemos([memo])
      if (memo.resources?.length) await upsertResources(memo.resources)
    }
  }
  if (mutation.type === 'memo.update' && response) {
    await upsertMemos([response as MemoWithResourcesResponse])
  }
  await queryClient.invalidateQueries({ queryKey: ['memos'] })
  await queryClient.invalidateQueries({ queryKey: ['stats'] })
  await queryClient.invalidateQueries({ queryKey: ['diary'] })
  await queryClient.invalidateQueries({ queryKey: ['pending-mutations'] })
}

export async function flushPendingWrites() {
  return flushPendingMutations({
    api,
    store,
    online: () => useConnectionStore.getState().phase === 'online',
    onApplied,
    onError: () => void queryClient.invalidateQueries({ queryKey: ['pending-mutations'] }),
  })
}
