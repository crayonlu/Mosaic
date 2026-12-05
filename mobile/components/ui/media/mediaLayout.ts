export interface MediaTileLayout {
  width: number
  height: number
  contentFit: 'cover' | 'contain'
  contentPosition: 'top' | 'center'
  clipped: boolean
}

const GRID_GAP = 0

// Pure layout math shared by the grid and its tests. Keeping the screen height
// as an argument makes the long-image clamp deterministic in unit tests.
export function computeTileLayout(
  count: number,
  containerWidth: number,
  aspectRatio: number | undefined,
  screenHeight: number
): MediaTileLayout {
  if (count === 1) {
    if (aspectRatio && aspectRatio > 0) {
      const naturalHeight = containerWidth / aspectRatio
      const minHeight = Math.max(120, containerWidth * 0.2)
      const maxHeight = Math.min(screenHeight * 0.6, containerWidth * 1.6)
      const clipped = naturalHeight > maxHeight
      // Extremely long screenshots become unreadable if letterboxed into a
      // short card. Show a top-aligned crop with a "long image" affordance and
      // let the fullscreen preview handle full reading.
      const veryLong = aspectRatio < 0.4
      return {
        width: containerWidth,
        height: Math.min(Math.max(naturalHeight, minHeight), maxHeight),
        contentFit: veryLong && clipped ? 'cover' : 'contain',
        contentPosition: veryLong && clipped ? 'top' : 'center',
        clipped,
      }
    }
    return {
      width: containerWidth,
      height: 300,
      contentFit: 'cover',
      contentPosition: 'center',
      clipped: false,
    }
  }
  if (count === 2) {
    const size = (containerWidth - GRID_GAP) / 2
    return {
      width: size,
      height: 150,
      contentFit: 'cover',
      contentPosition: 'center',
      clipped: false,
    }
  }
  const size = (containerWidth - GRID_GAP * 2) / 3
  return {
    width: size,
    height: size,
    contentFit: 'cover',
    contentPosition: 'center',
    clipped: false,
  }
}
