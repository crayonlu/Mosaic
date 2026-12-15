import { useEffect } from 'react'
import { useConnectionStore } from '@/stores/connectionStore'
import { flushPendingWrites } from './flushReal'

export function useConnectivitySync() {
  const phase = useConnectionStore(s => s.phase)
  const pendingSince = useConnectionStore(s => s.lastTransitionAt)

  useEffect(() => {
    if (phase === 'online') void flushPendingWrites()
    else if (phase === 'offline' || phase === 'degraded') void flushPendingWrites()
  }, [phase, pendingSince])
}
