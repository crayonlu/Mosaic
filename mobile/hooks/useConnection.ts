import { useEffect } from 'react'
import { useConnectionStore } from '../stores/connectionStore'

export function useConnection() {
  const isConnected = useConnectionStore(s => s.isConnected)
  const isServerReachable = useConnectionStore(s => s.isServerReachable)
  const initialize = useConnectionStore(s => s.initialize)
  const phase = useConnectionStore(s => s.phase)
  const errorKind = useConnectionStore(s => s.errorKind)
  const nextRetryAt = useConnectionStore(s => s.nextRetryAt)
  const lastOnlineAt = useConnectionStore(s => s.lastOnlineAt)
  const cleanup = useConnectionStore(s => s.cleanup)

  useEffect(() => {
    initialize()
    return cleanup
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  return {
    isConnected,
    isServerReachable,
    phase,
    errorKind,
    nextRetryAt,
    lastOnlineAt,
    canUseNetwork: phase === 'online',
  }
}
