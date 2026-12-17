import {
  botsApi,
  type CreateBotRequest,
  type ReorderBotsRequest,
  type UpdateBotRequest,
} from '@mosaic/api'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'

export function useBots() {
  return useQuery({
    queryKey: ['bots'],
    queryFn: () => botsApi.list(),
    staleTime: 60 * 1000,
  })
}

export function useBotReplies(memoId: string) {
  return useQuery({
    queryKey: ['bot-replies', memoId],
    queryFn: () => botsApi.getBotReplies(memoId),
    staleTime: 60 * 1000,
    enabled: !!memoId,
  })
}

export function useCreateBot() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (data: CreateBotRequest) => botsApi.create(data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['bots'] })
    },
  })
}

export function useUpdateBot() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({ id, data }: { id: string; data: UpdateBotRequest }) => botsApi.update(id, data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['bots'] })
    },
  })
}

export function useDeleteBot() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => botsApi.delete(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['bots'] })
    },
  })
}

export function useReorderBots() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (data: ReorderBotsRequest) => botsApi.reorder(data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['bots'] })
    },
  })
}

export function useTriggerReplies() {
  return useMutation({
    mutationFn: (memoId: string) => botsApi.triggerReplies(memoId),
  })
}
