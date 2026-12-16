import type { ConnectivityPhase } from './connectionMachine'

export type ReadErrorKind = 'offline' | 'timeout' | 'server' | 'auth' | 'unknown'

export interface ReadErrorPresentation {
  kind: ReadErrorKind
  message: string | null
}

interface ErrorLike {
  name?: string
  status?: number
  statusCode?: number
  message?: string
  error?: string
}

export function classifyReadError(
  error: unknown,
  phase: ConnectivityPhase = 'unknown'
): ReadErrorKind {
  if (phase === 'offline' || phase === 'authExpired') {
    return phase === 'authExpired' ? 'auth' : 'offline'
  }
  if (!error || typeof error !== 'object') return phase === 'degraded' ? 'server' : 'unknown'
  const candidate = error as ErrorLike
  const status = candidate.status ?? candidate.statusCode
  if (status === 401 || status === 403) return 'auth'
  if (status !== undefined && status >= 500) return 'server'
  const raw =
    `${candidate.name ?? ''} ${candidate.message ?? ''} ${candidate.error ?? ''}`.toLowerCase()
  if (
    raw.includes('abort') ||
    raw.includes('timeout') ||
    raw.includes('timed out') ||
    raw.includes('etimedout')
  ) {
    return 'timeout'
  }
  if (
    raw.includes('network request failed') ||
    raw.includes('failed to fetch') ||
    raw.includes('econnrefused') ||
    raw.includes('enotfound') ||
    raw.includes('offline')
  ) {
    return 'offline'
  }
  if (phase === 'degraded') return 'server'
  return 'unknown'
}

export function describeReadError(error: unknown, phase: ConnectivityPhase): ReadErrorPresentation {
  return { kind: classifyReadError(error, phase), message: extractErrorMessage(error) }
}

export function extractErrorMessage(error: unknown): string | null {
  if (typeof error === 'string') return error || null
  if (!error || typeof error !== 'object') return null
  const candidate = error as ErrorLike
  if (candidate.message) return candidate.message
  if (candidate.error) return candidate.error
  return null
}
