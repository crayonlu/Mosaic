import type { ReadErrorKind } from '@/lib/network/errorClassification'
import { create } from 'zustand'

export type ReadSource = 'network' | 'cache' | 'error'

export interface ReadStatus {
  source: ReadSource
  isStale: boolean
  errorKind: ReadErrorKind | null
  message: string | null
  at: number
}

interface ReadStatusStore extends ReadStatus {
  report: (status: ReadStatus) => void
  reset: () => void
}

const initial: ReadStatus = {
  source: 'network',
  isStale: false,
  errorKind: null,
  message: null,
  at: 0,
}

export const useReadStatusStore = create<ReadStatusStore>(set => ({
  ...initial,
  report: status => set(status),
  reset: () => set(initial),
}))
