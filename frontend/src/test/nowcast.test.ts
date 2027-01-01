import { describe, it, expect } from 'vitest'

import { buildNowcastBars, type NowcastPoint } from '@/lib/nowcast'

const NOW = new Date('2026-06-14T14:00:00Z')

function point(minutesFromNow: number, chancePct: number | null, mmPerH: number): NowcastPoint {
  return { time: new Date(NOW.getTime() + minutesFromNow * 60000), chancePct, mmPerH, level: mmPerH > 0 ? 1 : 0 }
}

describe('buildNowcastBars', () => {
  it('clips a partially-elapsed current bucket to start at offset 0', () => {
    // A 15-minute bucket that started 5 minutes ago still covers "now" for
    // another 10 minutes - it must appear as a 10-minute-wide bar starting
    // at 0, not be dropped or shown starting before "now".
    const bars = buildNowcastBars([point(-5, 40, 1.2)], NOW, 15)
    expect(bars).toHaveLength(1)
    expect(bars[0].offsetMinutes).toBe(0)
    expect(bars[0].widthMinutes).toBe(10)
  })

  it('drops points that ended before now (stale data)', () => {
    // The whole window is in the past relative to "now" - e.g. a cached
    // bundle whose nowcast has fully aged out. Every point must be dropped,
    // not clamped into the window as if it were still current.
    const stalePoints = [point(-120, 80, 3), point(-105, 60, 2), point(-90, 20, 0.5)]
    const bars = buildNowcastBars(stalePoints, NOW, 15)
    expect(bars).toHaveLength(0)
  })

  it('drops points that start at or beyond the window end', () => {
    const bars = buildNowcastBars([point(60, 50, 1), point(75, 50, 1)], NOW, 15)
    expect(bars).toHaveLength(0)
  })

  it('clips the last bar to the window boundary', () => {
    const bars = buildNowcastBars([point(50, 30, 0.8)], NOW, 15)
    expect(bars).toHaveLength(1)
    expect(bars[0].offsetMinutes).toBe(50)
    expect(bars[0].widthMinutes).toBe(10) // 50 -> 60, clipped from a 15-minute bucket
  })

  it('keeps one-minute cadence bars as one-minute-wide, in order', () => {
    const points = [point(0, 10, 0), point(1, 10, 0), point(2, 35, 0.5)]
    const bars = buildNowcastBars(points, NOW, 1)
    expect(bars.map((b) => b.offsetMinutes)).toEqual([0, 1, 2])
    expect(bars.every((b) => b.widthMinutes === 1)).toBe(true)
  })
})
