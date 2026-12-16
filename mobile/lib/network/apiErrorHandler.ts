import type { ConnectivityEvent } from './connectionMachine'
import { reportAuthExpired } from './authFailure'

export interface ApiErrorDeps {
  t: (key: string) => string
  isConnected: boolean
  dispatch: (event: ConnectivityEvent) => void
  redirect: (path: '/setup') => void
  toastError: (message: string) => void
}

/**
 * Shared 401/403/offline/server handling used by useErrorHandler. Keeping the
 * branching pure makes the real request-failure path testable without a router.
 */
export function handleApiError(error: unknown, deps: ApiErrorDeps): void {
  const status =
    error && typeof error === 'object'
      ? ((error as { status?: number; statusCode?: number }).status ??
        (error as { statusCode?: number }).statusCode)
      : undefined

  if (status === 401) {
    reportAuthExpired(deps.dispatch, deps.t('offline.authExpired'))
    deps.redirect('/setup')
    return
  }

  if (status === 403) {
    deps.toastError(deps.t('errorHandler.noPermission'))
    return
  }

  if (!deps.isConnected) {
    deps.toastError(deps.t('offline.cannotConnect'))
    return
  }

  if ((status !== undefined && status >= 500) || status !== undefined) {
    deps.toastError(deps.t('errorHandler.serverError'))
  }
}
