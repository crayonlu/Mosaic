import { describe, expect, test } from 'bun:test'
import { readFileSync } from 'node:fs'

const read = path => readFileSync(new URL(`../../${path}`, import.meta.url), 'utf8')

describe('offline UI state wiring', () => {
  test('app shell renders the stateful connection banner', () => {
    const layout = read('app/_layout.tsx')
    expect(layout).toContain('<ConnectionBanner />')
    expect(layout).not.toContain('styles.offlineBanner')
  })

  test('banner has explicit copy for every distinct state', () => {
    const banner = read('components/network/ConnectionBanner.tsx')
    for (const key of [
      'offline.offlineCached',
      'offline.serverCached',
      'offline.reconnecting',
      'offline.authExpired',
      'offline.pending',
      'offline.retry',
    ]) {
      expect(banner).toContain(key)
    }
    expect(banner).toContain('WifiOff')
    expect(banner).toContain('ShieldAlert')
  })

  test('primary write screens never silently disable input because of network', () => {
    const home = read('app/(tabs)/index.tsx')
    expect(home).not.toContain('disabled={!canUseNetwork')
    expect(home).toContain("t('offline.queued')")

    const editor = read('components/editor/FullScreenEditor.tsx')
    expect(editor).toContain('const canSubmit = hasContent && !uploading')
    expect(editor).toContain("t('offline.mediaNeedsNetwork')")
  })

  test('memo list has a dedicated offline-without-cache empty state', () => {
    const list = read('components/memo/MemoList.tsx')
    expect(list).toContain("t('offline.noCache')")
    expect(list).toContain("t('offline.noCacheHint')")
    expect(list).toContain('WifiOff')
  })

  test('store consumes network, app state and health events with backoff', () => {
    const store = read('stores/connectionStore.ts')
    expect(store).toContain('Network.addNetworkStateListener')
    expect(store).toContain("AppState.addEventListener('change'")
    expect(store).toContain('shouldProbeServer')
    expect(store).toContain('transitionConnectivity')
    expect(store).toContain('HEALTH_FAILED')
  })

  test('banner selectors are primitive and auth expiry is reachable from shipped 401 paths', () => {
    const banner = read('components/network/ConnectionBanner.tsx')
    expect(banner).not.toContain('useReadStatusStore(s => ({')
    expect(banner).toContain('useReadStatusStore(s => s.isStale)')

    const handler = read('hooks/useErrorHandler.ts')
    expect(handler).toContain('handleApiError(')
    const layout = read('app/_layout.tsx')
    expect(layout).toContain('apiClient.onAuthFailed')
    expect(layout).toContain('reportAuthExpired(')
  })

  test('app shell mounts the banner and the real error handler dispatches auth expiry', () => {
    const layout = read('app/_layout.tsx')
    expect(layout).toContain('<ConnectionBanner />')
    const handler = read('hooks/useErrorHandler.ts')
    expect(handler).toContain('handleApiError(')
    const apiHandler = read('lib/network/apiErrorHandler.ts')
    expect(apiHandler).toContain('reportAuthExpired(')
  })

  test('write mutations route offline edits through the durable queue', () => {
    const mutations = read('lib/query/mutations/memoMutations.ts')
    for (const fn of ['queueCreateMemo', 'queueUpdateMemo', 'queueDeleteMemo']) {
      expect(mutations).toContain(fn)
    }
  })
})
