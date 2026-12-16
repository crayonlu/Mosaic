import { toast } from '@/components/ui/Toast'
import { classifyReadError } from '@/lib/network/errorClassification'
import { queueCreateMemo, queueDeleteMemo, queueUpdateMemo } from '@/lib/offline/queueWrites'
import { useConnectionStore } from '@/stores/connectionStore'
import i18n from '@/lib/i18n'
import type { CreateMemoRequest, UpdateMemoRequest } from '@mosaic/api'
import { memosApi } from '@mosaic/api'
import { useMutation, useQueryClient } from '@tanstack/react-query'

export function useCreateMemo() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: async (data: CreateMemoRequest) => {
      const phase = useConnectionStore.getState().phase
      if (phase !== 'online') {
        toast.show({ type: 'success', title: i18n.t('offline.queued') })
        return queueCreateMemo(data)
      }
      try {
        return await memosApi.create(data)
      } catch (error) {
        const kind = classifyReadError(error, phase)
        if (kind === 'offline' || kind === 'timeout') {
          toast.show({ type: 'success', title: i18n.t('offline.queued') })
          return queueCreateMemo(data)
        }
        throw error
      }
    },
    onSuccess: memo => {
      // Write-through to normalized cache
      queryClient.setQueryData(['memo', memo.id], memo)
      queryClient.invalidateQueries({ queryKey: ['memos', 'infinite'] })
      queryClient.invalidateQueries({ queryKey: ['memos', 'date'] })
      queryClient.invalidateQueries({ queryKey: ['memos', 'tags'] })
      queryClient.invalidateQueries({ queryKey: ['stats'] })
    },
    onError: () => {
      toast.show({ type: 'error', title: i18n.t('memoMutations.createFailed') })
    },
  })
}

export function useUpdateMemo() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: async ({ id, data }: { id: string; data: UpdateMemoRequest }) => {
      const phase = useConnectionStore.getState().phase
      if (phase !== 'online') {
        toast.show({ type: 'success', title: i18n.t('offline.queuedUpdate') })
        return queueUpdateMemo(id, data)
      }
      try {
        return await memosApi.update(id, data)
      } catch (error) {
        const kind = classifyReadError(error, phase)
        if (kind === 'offline' || kind === 'timeout') {
          toast.show({ type: 'success', title: i18n.t('offline.queuedUpdate') })
          return queueUpdateMemo(id, data)
        }
        throw error
      }
    },
    onSuccess: (memo, { id }) => {
      // Write-through to normalized cache — immediate update, no refetch
      queryClient.setQueryData(['memo', id], memo)
      queryClient.invalidateQueries({ queryKey: ['memo', id, 'detail'] })
      queryClient.invalidateQueries({ queryKey: ['memo', id, 'revisions'] })
      queryClient.invalidateQueries({ queryKey: ['memos', 'infinite'] })
      queryClient.invalidateQueries({ queryKey: ['memos', 'date'] })
      queryClient.invalidateQueries({ queryKey: ['memos', 'tags'] })
    },
  })
}

export function useDeleteMemo() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: async (id: string) => {
      const phase = useConnectionStore.getState().phase
      if (phase !== 'online') {
        toast.show({ type: 'success', title: i18n.t('offline.queuedDelete') })
        return queueDeleteMemo(id)
      }
      try {
        return await memosApi.delete(id)
      } catch (error) {
        const kind = classifyReadError(error, phase)
        if (kind === 'offline' || kind === 'timeout') {
          toast.show({ type: 'success', title: i18n.t('offline.queuedDelete') })
          return queueDeleteMemo(id)
        }
        throw error
      }
    },
    onSuccess: (_data, id) => {
      // Remove from normalized cache
      queryClient.removeQueries({ queryKey: ['memo', id] })
      queryClient.removeQueries({ queryKey: ['memo', id, 'detail'] })
      queryClient.invalidateQueries({ queryKey: ['memos', 'infinite'] })
      queryClient.invalidateQueries({ queryKey: ['memos', 'date'] })
      queryClient.invalidateQueries({ queryKey: ['memos', 'search'] })
      queryClient.invalidateQueries({ queryKey: ['stats'] })
    },
    onError: () => {
      toast.show({ type: 'error', title: i18n.t('memoMutations.deleteFailed') })
    },
  })
}

export function useArchiveMemo() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: ({ id, diaryDate }: { id: string; diaryDate?: string }) =>
      memosApi.archive(id, diaryDate),
    onSuccess: (_, { id, diaryDate }) => {
      queryClient.invalidateQueries({ queryKey: ['memo', id] })
      queryClient.invalidateQueries({ queryKey: ['memo', id, 'detail'] })
      queryClient.invalidateQueries({ queryKey: ['memos', 'infinite'] })
      queryClient.invalidateQueries({ queryKey: ['memos', 'date'] })
      queryClient.invalidateQueries({ queryKey: ['diaries'] })
      if (diaryDate) {
        queryClient.invalidateQueries({ queryKey: ['diary', diaryDate] })
      }
    },
  })
}

export function useUnarchiveMemo() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: ({ id, diaryDate }: { id: string; diaryDate?: string }) => memosApi.unarchive(id),
    onSuccess: (_, { id, diaryDate }) => {
      queryClient.invalidateQueries({ queryKey: ['memo', id] })
      queryClient.invalidateQueries({ queryKey: ['memos', 'infinite'] })
      queryClient.invalidateQueries({ queryKey: ['memos', 'date'] })
      queryClient.invalidateQueries({ queryKey: ['diaries'] })
      if (diaryDate) {
        queryClient.invalidateQueries({ queryKey: ['diary', diaryDate] })
      }
    },
  })
}
