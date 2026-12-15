import {
  classifyReadError,
  extractErrorMessage,
  type ReadErrorKind,
} from '@/lib/network/errorClassification'
import { useReadStatusStore, type ReadSource } from './readStatusStore'

export interface OfflineReadMeta {
  source: ReadSource
  isStale: boolean
  errorKind: ReadErrorKind | null
  message: string | null
  at: number
}

function reportRead(meta: OfflineReadMeta) {
  useReadStatusStore.getState().report(meta)
}

/**
 * Wraps a network query with SQLite write-through and offline fallback.
 * On success: reports a fresh read and writes through to local storage.
 * On failure: resolves from fallback data and reports stale/error metadata.
 */
export function withOfflineFallback<T>(
  networkFn: () => Promise<T>,
  opts: {
    writeThrough?: (data: T) => Promise<void>
    fallback?: () => Promise<T | undefined>
  }
): () => Promise<T> {
  return async () => {
    try {
      const data = await networkFn()
      if (opts.writeThrough) {
        opts.writeThrough(data).catch(e => console.warn('SQLite write-through failed:', e))
      }
      reportRead({
        source: 'network',
        isStale: false,
        errorKind: null,
        message: null,
        at: Date.now(),
      })
      return data
    } catch (error) {
      const kind = classifyReadError(error)
      if (opts.fallback) {
        try {
          const cached = await opts.fallback()
          if (cached !== undefined) {
            reportRead({
              source: 'cache',
              isStale: true,
              errorKind: kind,
              message: extractErrorMessage(error),
              at: Date.now(),
            })
            return cached
          }
        } catch (fallbackError) {
          console.warn('Offline fallback failed:', fallbackError)
        }
      }
      reportRead({
        source: 'error',
        isStale: false,
        errorKind: kind,
        message: extractErrorMessage(error),
        at: Date.now(),
      })
      throw error
    }
  }
}
