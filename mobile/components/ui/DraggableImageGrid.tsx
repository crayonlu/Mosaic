import { useCallback, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { LayoutChangeEvent, StyleSheet, View } from 'react-native'
import { DraggableGrid } from 'react-native-draggable-grid'

import { MediaGridTile } from './media/MediaGridTile'
import { MediaPreviewModal } from './media/MediaPreviewModal'
import { getMediaTileSize, resolveMediaSource } from './media/mediaPreviewUtils'
import type { MediaGridItem } from './media/types'
import { useMediaPreviewStore } from '@/stores/mediaPreviewStore'
import { useImageQualityStore } from '@/stores/imageQualityStore'

export type { MediaGridItem } from './media/types'

type GridItem = MediaGridItem

interface DraggableImageGridProps {
  items: MediaGridItem[]
  authHeaders?: Record<string, string>
  uploadProgressById?: Record<string, number>
  onItemsChange?: (items: MediaGridItem[]) => void
  onDragActivate?: () => void
  onDragStart?: () => void
  onDragEnd?: () => void
  draggable?: boolean
}

export function DraggableImageGrid({
  items,
  authHeaders,
  uploadProgressById,
  onItemsChange,
  onDragActivate,
  onDragStart,
  onDragEnd,
  draggable = true,
}: DraggableImageGridProps) {
  const { t } = useTranslation()
  const [activePreviewIndex, setActivePreviewIndex] = useState<number | null>(null)
  const [gridWidth, setGridWidth] = useState(0)
  const [intrinsicSizes, setIntrinsicSizes] = useState<
    Record<string, { width: number; height: number }>
  >({})

  const gridData: GridItem[] = useMemo(() => items, [items])

  const aspectRatio = useMemo(() => {
    if (items.length !== 1) return undefined
    const first = items[0]
    if (!first) return undefined
    const size = intrinsicSizes[first.key]
    const width = size?.width ?? first.width
    const height = size?.height ?? first.height
    return width && height ? width / height : undefined
  }, [intrinsicSizes, items])

  const mediaTileSize = useMemo(
    () => getMediaTileSize(items.length, gridWidth, aspectRatio),
    [aspectRatio, items.length, gridWidth]
  )
  const originalImageKeys = useMediaPreviewStore(state => state.originalImageKeys)

  const useHighQuality = useImageQualityStore(state => state.useHighQualityImages)

  const resolvedMediaSources = useMemo(
    () =>
      items.map(item => {
        const source = resolveMediaSource(item, authHeaders)
        // Show full-quality in grid if: setting enabled, or image was previously viewed at full resolution
        if (item.type === 'image') {
          if (useHighQuality || originalImageKeys[source.previewUri]) {
            return { ...source, gridUri: source.previewUri, gridHeaders: source.previewHeaders }
          }
        }
        return source
      }),
    [authHeaders, items, originalImageKeys, useHighQuality]
  )
  const showRemoveButton = Boolean(onItemsChange)

  const handleDragRelease = useCallback(
    (data: GridItem[]) => {
      if (onItemsChange) {
        onItemsChange(data)
      }
    },
    [onItemsChange]
  )

  const handleRemove = useCallback(
    (index: number) => {
      if (onItemsChange) {
        onItemsChange(items.filter((_, itemIndex) => itemIndex !== index))
      }
    },
    [onItemsChange, items]
  )

  const handleItemPress = useCallback(
    (index: number) => {
      if (resolvedMediaSources[index]) {
        setActivePreviewIndex(index)
      }
    },
    [resolvedMediaSources]
  )

  const renderGridItem = useCallback(
    (item: GridItem, index: number, pressable: boolean) => {
      const source = resolvedMediaSources[index] ?? resolveMediaSource(item, authHeaders)

      return (
        <View key={`${item.key}_${index}`} style={styles.tileMargin}>
          <MediaGridTile
            item={item}
            width={mediaTileSize.width}
            height={mediaTileSize.height}
            previewUri={source.gridUri}
            previewHeaders={source.gridHeaders}
            uploadProgress={uploadProgressById?.[item.key]}
            isLoading={false}
            contentFit={mediaTileSize.contentFit}
            contentPosition={mediaTileSize.contentPosition}
            badgeText={
              items.length === 1 && mediaTileSize.clipped
                ? t('components.memoCard.longImage')
                : undefined
            }
            onIntrinsicSize={
              items.length === 1
                ? size => setIntrinsicSizes(prev => ({ ...prev, [item.key]: size }))
                : undefined
            }
            onPress={pressable ? () => handleItemPress(index) : undefined}
            onRemove={showRemoveButton ? () => handleRemove(index) : undefined}
            showRemoveButton={showRemoveButton}
          />
        </View>
      )
    },
    [
      authHeaders,
      handleItemPress,
      handleRemove,
      mediaTileSize.height,
      mediaTileSize.width,
      resolvedMediaSources,
      showRemoveButton,
      uploadProgressById,
    ]
  )

  const handleGridLayout = useCallback(
    (event: LayoutChangeEvent) => {
      const nextWidth = Math.floor(event.nativeEvent.layout.width)
      if (nextWidth > 0 && nextWidth !== gridWidth) {
        setGridWidth(nextWidth)
      }
    },
    [gridWidth]
  )

  return (
    <View style={styles.container} onLayout={handleGridLayout}>
      {draggable ? (
        <DraggableGrid
          key={items.length <= 2 ? Math.max(1, items.length) : 3}
          numColumns={items.length <= 2 ? Math.max(1, items.length) : 3}
          data={gridData}
          renderItem={(item: GridItem, order: number) => renderGridItem(item, order, false)}
          delayLongPress={220}
          onDragItemActive={() => {
            onDragActivate?.()
          }}
          onDragStart={() => {
            onDragStart?.()
          }}
          onItemPress={(item: GridItem) => {
            const index = items.findIndex(candidate => candidate.key === item.key)
            if (index >= 0) {
              handleItemPress(index)
            }
          }}
          onDragRelease={data => {
            handleDragRelease(data)
            onDragEnd?.()
          }}
          style={styles.grid}
        />
      ) : (
        <View style={styles.grid}>
          {items.map((item, index) => renderGridItem(item, index, true))}
        </View>
      )}

      {activePreviewIndex !== null ? (
        <MediaPreviewModal
          items={resolvedMediaSources}
          initialIndex={activePreviewIndex}
          onRequestClose={() => setActivePreviewIndex(null)}
        />
      ) : null}
    </View>
  )
}

const styles = StyleSheet.create({
  container: {
    width: '100%',
  },
  grid: {
    width: '100%',
    flexDirection: 'row',
    flexWrap: 'wrap',
  },
  tileMargin: {
    margin: 0,
  },
})
