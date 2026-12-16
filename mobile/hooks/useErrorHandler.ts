import { toast } from '@/components/ui/Toast'
import i18n from '@/lib/i18n'
import { handleApiError } from '@/lib/network/apiErrorHandler'
import { useRouter } from 'expo-router'
import { useCallback } from 'react'
import { useConnectionStore } from '../stores/connectionStore'

type ErrorHandler = (error: unknown) => void

export function useErrorHandler(): ErrorHandler {
  const router = useRouter()
  const isConnected = useConnectionStore(s => s.isConnected)
  const dispatch = useConnectionStore(s => s.dispatch)

  return useCallback(
    (error: unknown) =>
      handleApiError(error, {
        t: key => i18n.t(key),
        isConnected,
        dispatch,
        redirect: path => router.replace(path),
        toastError: message => toast.show({ type: 'error', title: message }),
      }),
    [dispatch, isConnected, router]
  )
}
