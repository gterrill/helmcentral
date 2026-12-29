/**
 * A tile with several levels (ADR 0323): which layout it gets, where each
 * level's picture sits on the overview, and what is said beside it.
 */
import { floorplanLayout, type FloorplanLayout, type FloorplanLight, type FloorplanSummary } from '@/lib/floorplan'
import { lightsSummary, type LightState } from '@/lib/floorplan-lights'
import type { ShownReading } from '@/lib/floorplan-readings'

/** The level names beside the picture, 244 px, with the 16 px gap before them. */
const NAMES_WIDTH = 260
/** The tile's padding and border: its body is this much narrower than the tile. */
const TILE_EDGE = 34
/** What one level's name, lights and two readings need. */
const NAME_HEIGHT = 110
/** The All levels button under the names, with its gap. */
const ALL_HEIGHT = 52

/** The shortest band under the picture that is any use: of readings alone, or with the security switch and why it refused a press. */
export const READINGS_BAND = 80
export const SWITCH_BAND = 140
/** The gap above the band. */
const BAND_GAP = 16

const namesHeight = (levels: number) => levels * NAME_HEIGHT + ALL_HEIGHT

/** How tall the readings under the picture may be: what the names leave, and no more than 40% of the body. */
export function levelsBand(height: number, levels: number): number {
  return Math.min(height * 0.4, height - namesHeight(levels) - BAND_GAP)
}

/**
 * The layout for a body of this size. With one level it is floorplanLayout's.
 * With more, the names take their width out of the tile's, and each needs its
 * height. `band` is the least room needed by what goes under the picture when
 * the column can't stand beside it, 0 for nothing; it must fit under the names.
 */
export function levelsLayout(width: number, height: number, levels: number, busiest = 0, band = 0): FloorplanLayout {
  if (levels < 2) return floorplanLayout(width, height, busiest)
  if (height < namesHeight(levels)) return 'list'
  const layout = floorplanLayout(width + TILE_EDGE - NAMES_WIDTH, height, busiest)
  return layout === 'below' && band > 0 && levelsBand(height, levels) < band ? 'list' : layout
}

/** Tilted back 55 degrees, flat: its height is this much of its width's scale. */
export const TILT = 0.574
/** Pixels of its row a squashed picture leaves free. */
const ROW_GAP = 8

export type LevelPicture = Pick<FloorplanSummary, 'size' | 'span'>

/** A picture's box, of the plan's size, moved to x, y and scaled. */
export interface Plate {
  x: number
  y: number
  kx: number
  ky: number
}

/** The size a level's picture is drawn at on its plate. */
export const plateSize = ({ size }: LevelPicture, { kx, ky }: Plate) => ({ width: size[0] * kx, height: size[1] * ky })

export interface PlateRow {
  top: number
  height: number
}

/**
 * The area cut into equal rows, one a level from the top, and each picture's
 * place. Levels whose packages all say where they sit are drawn to one scale
 * and in line fore and aft; otherwise each is centred, all of one height. A
 * missing plan (null) keeps its row and has no say in the scale.
 */
export function levelPlates(area: { w: number; h: number }, levels: readonly (LevelPicture | null)[]): { rows: PlateRow[]; plates: (Plate | null)[] } {
  const height = area.h / Math.max(1, levels.length)
  const rows = levels.map((_, i) => ({ top: i * height, height }))
  const found = levels.filter((l): l is LevelPicture => l !== null)
  const room = height - ROW_GAP
  if (found.length === 0 || area.w <= 0 || room <= 0) return { rows, plates: levels.map(() => null) }

  const place = (i: number, x: number, k: number, level: LevelPicture): Plate =>
    ({ x, y: rows[i].top + (height - level.size[1] * k * TILT) / 2, kx: k, ky: k * TILT })

  if (found.every((l) => l.span)) {
    const stern = Math.min(...found.map((l) => l.span![0]))
    const metres = Math.max(...found.map((l) => l.span![1])) - stern
    /** Picture pixels to the metre. */
    const drawnAt = (l: LevelPicture) => l.size[0] / (l.span![1] - l.span![0])
    // Screen pixels to the metre.
    const scale = Math.min(area.w / metres, ...found.map((l) => (room * drawnAt(l)) / (l.size[1] * TILT)))
    const margin = (area.w - metres * scale) / 2
    return {
      rows,
      plates: levels.map((l, i) => l && place(i, margin + (l.span![0] - stern) * scale, scale / drawnAt(l), l)),
    }
  }

  const tall = Math.min(room, ...found.map((l) => (area.w * l.size[1] * TILT) / l.size[0]))
  return {
    rows,
    plates: levels.map((l, i) => {
      if (!l) return null
      const k = tall / (l.size[1] * TILT)
      return place(i, (area.w - l.size[0] * k) / 2, k, l)
    }),
  }
}

type CountSeverity = NonNullable<ShownReading['severity']>

/** A reading, or the line that counts the others that have crossed a level. */
export type SummaryLine = { shown: ShownReading } | { text: string; severity: CountSeverity }

/** Lower comes first. Up to 2 has crossed a level; 3 is silent. */
function rank(shown: ShownReading): number {
  if (shown.severity === 'emergency') return 0
  if (shown.severity === 'alarm' || shown.pump === 'Still on') return 1
  if (shown.severity) return 2
  // A dash with no reason (no anchor set) is an ordinary reading.
  if ((shown.text === '—' && shown.note) || shown.caution) return 3
  return 4
}

const CROSSED = 2

/** The worst that has crossed a level among these readings, a pump that is still on counting as an alarm. */
export function levelWorst(readings: readonly ShownReading[]): 'alarm' | 'warning' | null {
  const worst = Math.min(...readings.map(rank))
  return worst <= 1 ? 'alarm' : worst <= CROSSED ? 'warning' : null
}

const counted = (n: number, word: string) => `${n} more ${word}${n === 1 ? '' : 's'}`

function countLine(others: readonly ShownReading[]): SummaryLine {
  const alarms = others.filter((r) => rank(r) <= 1).length
  const warnings = others.length - alarms
  const words = [alarms > 0 && counted(alarms, 'alarm'), warnings > 0 && counted(warnings, 'warning')].filter(Boolean).join(', ')
  // The colour of the worst it counts. They arrive worst first, but warn and
  // alert tie in rank, and amber is the stronger of the two.
  const worst = others[0]
  const severity = rank(worst) === 1 ? 'alarm'
    : rank(worst) === 2 && others.some((r) => r.severity === 'warn') ? 'warn'
      : worst.severity!
  return { text: words, severity }
}

/** What stands under a level's name: its lights, and up to two readings. */
export function levelSummary(readings: readonly ShownReading[], lights: readonly LightState[]): { lights: string | null; lines: SummaryLine[] } {
  // Array.prototype.sort is stable, so ties keep the tile's order.
  const ranked = [...readings].sort((a, b) => rank(a) - rank(b))
  const crossed = ranked.filter((r) => rank(r) <= CROSSED)
  const lines: SummaryLine[] = crossed.length > 2
    ? [{ shown: crossed[0] }, countLine(crossed.slice(1))]
    : ranked.slice(0, 2).map((shown) => ({ shown }))
  return { lights: lightsSummary(lights), lines }
}

/**
 * What the circuits of every level are doing, one that is on two levels once.
 * Their plans may not agree on it, so a level that can read it is believed.
 */
export function circuitStates(lights: readonly { light: Pick<FloorplanLight, 'path'>; state: LightState }[]): LightState[] {
  const states = new Map<string, LightState>()
  for (const { light, state } of lights) {
    if ((states.get(light.path)?.kind ?? 'silent') === 'silent') states.set(light.path, state)
  }
  return [...states.values()]
}
