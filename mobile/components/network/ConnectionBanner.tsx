import { useTranslation } from 'react-i18next'
import { CloudOff, RefreshCw, ShieldAlert, WifiOff } from 'lucide-react-native'
import { useCallback } from 'react'
import { StyleSheet, Text, TouchableOpacity, View } from 'react-native'
import { router } from 'expo-router'
import { useConnectivitySync } from '@/lib/offline/useConnectivitySync'
import { usePendingWrites } from '@/lib/offline/usePendingWrites'
import { useReadStatusStore } from '@/lib/query/readStatusStore'
import { useThemeStore } from '@/stores/themeStore'
import { useConnectionStore } from '@/stores/connectionStore'

export function ConnectionBanner() {
  const { t } = useTranslation()
  const { theme } = useThemeStore()
  const phase = useConnectionStore(s => s.phase)
  const lastOnlineAt = useConnectionStore(s => s.lastOnlineAt)
  const checkServerReachability = useConnectionStore(s => s.checkServerReachability)
  const readStatus = useReadStatusStore(s => ({
    isStale: s.isStale,
    source: s.source,
  }))
  const pending = usePendingWrites()
  useConnectivitySync()

  const retry = useCallback(() => {
    void checkServerReachability()
    void pending.refetch()
  }, [checkServerReachability, pending])

  if (phase === 'online' && pending.count === 0 && !readStatus.isStale) return null

  const lastSync = lastOnlineAt ? new Date(lastOnlineAt).toLocaleTimeString() : null
  let text = ''
  let Icon = RefreshCw
  let actionLabel: string | null = t('offline.retry')
  let onAction = retry

  if (phase === 'offline') {
    Icon = WifiOff
    text = t('offline.offlineCached')
  } else if (phase === 'degraded') {
    Icon = CloudOff
    text = t('offline.serverCached')
  } else if (phase === 'reconnecting') {
    Icon = RefreshCw
    text = t('offline.reconnecting')
    actionLabel = null
  } else if (phase === 'authExpired') {
    Icon = ShieldAlert
    text = t('offline.authExpired')
    actionLabel = t('offline.signIn')
    onAction = () => router.replace('/setup')
  } else if (pending.count > 0) {
    Icon = RefreshCw
    text = t('offline.pending', { count: pending.count })
    actionLabel = null
  } else if (readStatus.isStale) {
    Icon = CloudOff
    text = `${t('offline.cached')}${lastSync ? ` · ${lastSync}` : ''}`
    actionLabel = null
  }

  return (
    <View style={[styles.banner, { backgroundColor: theme.surfaceMuted }]}>
      <Icon size={14} color={theme.textSecondary} />
      <Text style={[styles.text, { color: theme.textSecondary }]} numberOfLines={2}>
        {text}
      </Text>
      {actionLabel ? (
        <TouchableOpacity onPress={onAction} hitSlop={8} accessibilityRole="button">
          <Text style={[styles.action, { color: theme.primary }]}>{actionLabel}</Text>
        </TouchableOpacity>
      ) : null}
    </View>
  )
}

const styles = StyleSheet.create({
  banner: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
    paddingHorizontal: 16,
    paddingVertical: 8,
  },
  text: { flex: 1, fontSize: 12, lineHeight: 18 },
  action: { fontSize: 12, fontWeight: '600' },
})
