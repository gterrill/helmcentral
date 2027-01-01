/**
 * The next-60-minute rain strip on Current Conditions (ADR 0126): a row of
 * intensity bars over the coming hour, mirroring HelmCast's
 * precipitation-chart.js. The words beside it come from /api/rain
 * (hooks/use-rain.ts); this only lays out the bars that answer carries.
 */

import type { RainBarLevel } from '@/hooks/use-rain'

/** One point of the rain answer's bars. */
export interface NowcastPoint {
  time: Date
  /** null when the provider didn't supply a chance for this point - distinct from a real 0%. */
  chancePct: number | null
  mmPerH: number
  level: RainBarLevel
}

/**
 * A drawable bar: a point clipped into the next hour's display
 * window relative to "now". offsetMinutes/widthMinutes are both in minutes,
 * already clamped so a bar never starts before 0 or extends past the window
 * end - see buildNowcastBars.
 */
export interface NowcastBar {
  offsetMinutes: number
  widthMinutes: number
  chancePct: number | null
  mmPerH: number
  level: RainBarLevel
}

const WINDOW_MINUTES = 60

/**
 * Builds the drawable bar list for the next 60 minutes from `now`.
 *
 * Each point covers [point.time, point.time + stepMinutes). A point whose
 * coverage ends before `now` is dropped entirely (stale data, AGENTS.md's
 * fallback policy). A point straddling `now` - a step interval that started
 * before now but hasn't ended yet - is clipped to start at offset 0 rather
 * than dropped, so a bucket that is 5 minutes into a 15-minute interval still
 * shows as a 10-minute bar starting "now", not as either a dropped bar or one
 * that starts before the "Now" tick. The final bar is clipped to end at the
 * window for the same reason.
 */
export function buildNowcastBars(points: NowcastPoint[], now: Date, stepMinutes: number): NowcastBar[] {
  const nowMs = now.getTime()
  const bars: NowcastBar[] = []

  for (const p of points) {
    const startOffset = (p.time.getTime() - nowMs) / 60000
    const endOffset = startOffset + stepMinutes
    if (endOffset <= 0) continue // fully in the past relative to "now"
    if (startOffset >= WINDOW_MINUTES) continue // fully beyond the display window

    const clippedStart = Math.max(0, startOffset)
    const clippedEnd = Math.min(WINDOW_MINUTES, endOffset)
    if (clippedEnd <= clippedStart) continue

    bars.push({
      offsetMinutes: clippedStart,
      widthMinutes: clippedEnd - clippedStart,
      chancePct: p.chancePct,
      mmPerH: p.mmPerH,
      level: p.level,
    })
  }

  return bars
}
