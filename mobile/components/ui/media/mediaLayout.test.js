import { describe, expect, test } from 'bun:test'
import { computeTileLayout } from './mediaLayout.ts'

const WIDTH = 350
const SCREEN = 800 // max height = min(480, 560) = 480

describe('single-image adaptive layout', () => {
  test('wide image keeps full width with natural height', () => {
    const layout = computeTileLayout(1, WIDTH, 2.5, SCREEN)
    expect(layout.width).toBe(WIDTH)
    expect(layout.height).toBeCloseTo(140, 0)
    expect(layout.contentFit).toBe('contain')
    expect(layout.clipped).toBe(false)
  })

  test('square image uses a square box', () => {
    const layout = computeTileLayout(1, WIDTH, 1, SCREEN)
    expect(layout.height).toBe(WIDTH)
    expect(layout.contentFit).toBe('contain')
    expect(layout.clipped).toBe(false)
  })

  test('tall image is clamped and letterboxed', () => {
    const layout = computeTileLayout(1, WIDTH, 0.5, SCREEN)
    expect(layout.height).toBe(480)
    expect(layout.contentFit).toBe('contain')
    expect(layout.contentPosition).toBe('center')
    expect(layout.clipped).toBe(true)
  })

  test('extremely long screenshot uses a top-aligned cover preview', () => {
    const layout = computeTileLayout(1, WIDTH, 0.25, SCREEN)
    expect(layout.height).toBe(480)
    expect(layout.contentFit).toBe('cover')
    expect(layout.contentPosition).toBe('top')
    expect(layout.clipped).toBe(true)
  })

  test('panorama gets a minimum readable height without cropping', () => {
    const layout = computeTileLayout(1, WIDTH, 4, SCREEN)
    expect(layout.height).toBe(120)
    expect(layout.contentFit).toBe('contain')
    expect(layout.clipped).toBe(false)
  })

  test('multi-image keeps the uniform cover grid', () => {
    const two = computeTileLayout(2, WIDTH, 2.5, SCREEN)
    expect(two.height).toBe(150)
    expect(two.contentFit).toBe('cover')
    const three = computeTileLayout(3, WIDTH, 0.5, SCREEN)
    expect(three.height).toBeCloseTo(116.67, 1)
    expect(three.contentFit).toBe('cover')
  })
})
