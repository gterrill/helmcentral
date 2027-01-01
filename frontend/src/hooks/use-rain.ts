// GET /api/rain: the one rain answer both the Rain Radar tile and Current
// Conditions read. The types are the wire's own.
import { useState } from 'react'

import { useApiQuery } from '@/lib/api-query'

export type RadarState = 'ok' | 'loading' | 'no_position' | 'no_cover' | 'old' | 'unreachable' | 'clock'
/** 0 dry, 1 light, 2 moderate, 3 heavy, 4 very heavy. */
export type RainLevel = 0 | 1 | 2 | 3 | 4
export type Point = [number, number]

export interface RainAnswer {
  headline: string
  detail: string
}

/** A bar's band: 0 dry, 1 light, 2 moderate, 3 heavy. */
export type RainBarLevel = 0 | 1 | 2 | 3

export interface RainBars {
  step_minutes: number
  points: { time: string; chance_pct: number | null; mm_per_h: number; level: RainBarLevel }[]
}

export interface RadarFrame {
  id: string
  time: string
  /** Null where no radar reaches the boat. */
  level_here: RainLevel | null
}

/** Where the boat and the rain picture are at one moment, in the 512 px picture. */
export interface RadarMoment {
  /** Null where no radar reaches the boat. */
  level_here: RainLevel | null
  boat_px: Point
  rain_shift_px: Point
}

export interface RadarLegendEntry {
  level: RainLevel
  label: string
  light: string
  dark: string
}

export interface RainRadar {
  state: RadarState
  problem: string
  set: string | null
  /** The map under the pictures. Null with no set, or while it is still being built. */
  base: string | null
  picture_px: number
  nm_per_px: number
  set_reach_nm: number
  /** From the boat to the nearest water without radar; null only with no set. */
  uncovered_within_nm: number | null
  /** Oldest first. */
  frames: RadarFrame[]
  now: RadarMoment | null
  ahead: (RadarMoment & { time: string })[]
  approach: { from_deg: number; kts: number; minutes: number } | null
  coastline_problem: string
  places_problem: string
  legend: RadarLegendEntry[]
}

export interface Rain {
  as_of: string
  answer: RainAnswer
  bars: RainBars | null
  radar: RainRadar
}

// ── reading the payload ──────────────────────────────────────────────────────
//
// A payload that is not this shape is an error the operator sees. Nothing is
// filled in: a missing reading read as 0 would say "dry".

// The tiles put "Rain can't be read" in front of this.
class Malformed extends Error {
  constructor(what: string) {
    super(`unexpected answer (${what})`)
  }
}

type Fields = Record<string, unknown>

function record(v: unknown, what: string): Fields {
  if (typeof v !== 'object' || v === null || Array.isArray(v)) throw new Malformed(what)
  return v as Fields
}

function list(v: unknown, what: string): unknown[] {
  if (!Array.isArray(v)) throw new Malformed(what)
  return v
}

function text(v: unknown, what: string): string {
  if (typeof v !== 'string') throw new Malformed(what)
  return v
}

function filled(v: unknown, what: string): string {
  const s = text(v, what)
  if (s === '') throw new Malformed(what)
  return s
}

function num(v: unknown, what: string): number {
  if (typeof v !== 'number' || !Number.isFinite(v)) throw new Malformed(what)
  return v
}

function instant(v: unknown, what: string): string {
  const s = text(v, what)
  if (Number.isNaN(Date.parse(s))) throw new Malformed(what)
  return s
}

function oneOf<T extends string>(v: unknown, allowed: readonly T[], what: string): T {
  if (!allowed.includes(v as T)) throw new Malformed(what)
  return v as T
}

function level(v: unknown, what: string): RainLevel {
  if (v !== 0 && v !== 1 && v !== 2 && v !== 3 && v !== 4) throw new Malformed(what)
  return v
}

function levelHere(v: unknown, what: string): RainLevel | null {
  return v === null ? null : level(v, what)
}

function barLevel(v: unknown, what: string): RainBarLevel {
  const l = level(v, what)
  if (l === 4) throw new Malformed(what)
  return l
}

function point(v: unknown, what: string): Point {
  const p = list(v, what)
  if (p.length !== 2) throw new Malformed(what)
  return [num(p[0], what), num(p[1], what)]
}

const RADAR_STATES: readonly RadarState[] = ['ok', 'loading', 'no_position', 'no_cover', 'old', 'unreachable', 'clock']

function parseAnswer(raw: unknown): RainAnswer {
  const a = record(raw, 'answer')
  return { headline: filled(a.headline, 'answer.headline'), detail: text(a.detail, 'answer.detail') }
}

function parseBars(raw: unknown): RainBars | null {
  if (raw === null) return null
  const b = record(raw, 'bars')
  const step = num(b.step_minutes, 'bars.step_minutes')
  if (step <= 0) throw new Malformed('bars.step_minutes')
  return {
    step_minutes: step,
    points: list(b.points, 'bars.points').map((raw) => {
      const p = record(raw, 'bars.points')
      // -1 is the providers' "no chance reported".
      const chance = num(p.chance_pct, 'bars.chance_pct')
      return {
        time: instant(p.time, 'bars.time'),
        chance_pct: chance < 0 ? null : chance,
        mm_per_h: num(p.mm_per_h, 'bars.mm_per_h'),
        level: barLevel(p.level, 'bars.level'),
      }
    }),
  }
}

function parseMoment(raw: unknown, what: string): RadarMoment {
  const m = record(raw, what)
  return {
    level_here: levelHere(m.level_here, `${what}.level_here`),
    boat_px: point(m.boat_px, `${what}.boat_px`),
    rain_shift_px: point(m.rain_shift_px, `${what}.rain_shift_px`),
  }
}

function parseRadar(raw: unknown): RainRadar {
  const r = record(raw, 'radar')
  const set = r.set === null ? null : filled(r.set, 'radar.set')
  const approach = r.approach === null ? null : record(r.approach, 'radar.approach')
  const radar: RainRadar = {
    state: oneOf(r.state, RADAR_STATES, 'radar.state'),
    problem: text(r.problem, 'radar.problem'),
    set,
    base: r.base === null ? null : filled(r.base, 'radar.base'),
    picture_px: num(r.picture_px, 'radar.picture_px'),
    nm_per_px: num(r.nm_per_px, 'radar.nm_per_px'),
    set_reach_nm: num(r.set_reach_nm, 'radar.set_reach_nm'),
    uncovered_within_nm: set === null ? null : num(r.uncovered_within_nm, 'radar.uncovered_within_nm'),
    // With no pictures held there is nothing to draw, and no geometry to check.
    frames: set === null ? [] : list(r.frames, 'radar.frames').map((raw) => {
      const f = record(raw, 'radar.frames')
      return { id: filled(f.id, 'frame.id'), time: instant(f.time, 'frame.time'), level_here: levelHere(f.level_here, 'frame.level_here') }
    }),
    now: set === null ? null : parseMoment(r.now, 'radar.now'),
    ahead: set === null ? [] : list(r.ahead, 'radar.ahead').map((raw) => ({
      ...parseMoment(raw, 'radar.ahead'),
      time: instant(record(raw, 'radar.ahead').time, 'ahead.time'),
    })),
    approach: set === null || approach === null ? null : {
      from_deg: num(approach.from_deg, 'approach.from_deg'),
      kts: num(approach.kts, 'approach.kts'),
      minutes: num(approach.minutes, 'approach.minutes'),
    },
    coastline_problem: text(r.coastline_problem, 'radar.coastline_problem'),
    places_problem: text(r.places_problem, 'radar.places_problem'),
    legend: list(r.legend, 'radar.legend').map((raw) => {
      const l = record(raw, 'radar.legend')
      return { level: level(l.level, 'legend.level'), label: filled(l.label, 'legend.label'), light: filled(l.light, 'legend.light'), dark: filled(l.dark, 'legend.dark') }
    }),
  }
  if (set !== null && (radar.frames.length === 0 || radar.nm_per_px <= 0 || radar.picture_px <= 0)) {
    throw new Malformed('radar pictures')
  }
  return radar
}

export function parseRain(raw: unknown): Rain {
  const r = record(raw, 'body')
  return { as_of: instant(r.as_of, 'as_of'), answer: parseAnswer(r.answer), bars: parseBars(r.bars), radar: parseRadar(r.radar) }
}

const PATH = '/api/rain'
const POLL_MS = 60_000
/** While the boat's position, the pictures or the map under them are on the way. */
const SOON_MS = 5_000

/**
 * The rain answer, polled once a minute and shared by every tile that reads it.
 * `error` set means the words in `rain` (if any are held) are from an earlier
 * poll and must not be shown as current.
 */
export function useRain(): { rain: Rain | null; error: string | null } {
  const [pollMs, setPollMs] = useState(POLL_MS)
  const { data, error } = useApiQuery<Rain>({
    queryKey: [PATH],
    path: PATH,
    refetchInterval: pollMs,
    pauseWhenHidden: true,
    refetchOnFocus: true,
    select: parseRain,
  })
  const radar = data?.radar
  const coming = radar !== undefined
    && (radar.state === 'no_position' || radar.state === 'loading' || (radar.set !== null && radar.base === null))
  const wanted = coming ? SOON_MS : POLL_MS
  if (wanted !== pollMs) setPollMs(wanted)
  return { rain: data ?? null, error: error?.message ?? null }
}
