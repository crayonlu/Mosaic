import { subscribeEvents, type RunUpdatedEvent } from '@mosaic/api'
import { useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { chatKeys } from './client'

/** Refreshes a memo's bot replies as runs on it start and finish, auto replies included. */
export function useRunNotifications(memoId: string | undefined) {
  const queryClient = useQueryClient()

  useEffect(() => {
    if (!memoId) return
    return subscribeEvents('/api/stream', {
      onEvent: event => {
        if (event.type !== 'run.updated') return
        const run = event as RunUpdatedEvent
        if (run.memoId !== memoId) return
        void queryClient.invalidateQueries({ queryKey: ['memo', memoId, 'detail'] })
        void queryClient.invalidateQueries({
          queryKey: chatKeys.conversation(run.conversationId),
          exact: true,
        })
      },
    })
  }, [memoId, queryClient])
}
