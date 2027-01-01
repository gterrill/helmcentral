// GET /api/rain, typed from the shape the backend serves. The boat zone in the
// tests is UTC, so the clock labels in the words match the instants.
import type { RadarLegendEntry, Rain, RainRadar } from '@/hooks/use-rain'

export const RAIN_LEGEND: RadarLegendEntry[] = [
  { level: 4, label: 'Very heavy', light: '#e0421a', dark: '#ff6430' },
  { level: 3, label: 'Heavy', light: '#f0b400', dark: '#ffd02e' },
  { level: 2, label: 'Moderate', light: '#1c78bd', dark: '#a5e3f7' },
  { level: 1, label: 'Light', light: '#86c9ec', dark: '#4aa6cf' },
]

function radar(overrides: Partial<RainRadar> = {}): RainRadar {
  return {
    state: 'ok',
    problem: '',
    set: 'a1b2c3d4',
    base: 'm1',
    picture_px: 512,
    nm_per_px: 0.27,
    set_reach_nm: 69,
    uncovered_within_nm: 69,
    frames: [
      { id: 'f1', time: '2027-01-02T02:50:00Z', level_here: 0 },
      { id: 'f2', time: '2027-01-02T03:00:00Z', level_here: 0 },
      { id: 'f3', time: '2027-01-02T03:10:00Z', level_here: 1 },
    ],
    now: { level_here: 1, boat_px: [256, 256], rain_shift_px: [1.2, -0.4] },
    ahead: [
      { time: '2027-01-02T03:20:00Z', level_here: 2, boat_px: [256, 256], rain_shift_px: [5.1, -2] },
      { time: '2027-01-02T03:30:00Z', level_here: 1, boat_px: [256, 256], rain_shift_px: [9, -3.6] },
      { time: '2027-01-02T03:40:00Z', level_here: 0, boat_px: [256, 256], rain_shift_px: [13, -5.2] },
    ],
    approach: null,
    coastline_problem: '',
    places_problem: '',
    legend: RAIN_LEGEND,
    ...overrides,
  }
}

const AS_OF = '2027-01-02T03:12:00Z'

export const raining: Rain = {
  as_of: AS_OF,
  answer: { headline: 'Rain until 3.40 AM', detail: 'Light, from the SW at 18 kt' },
  bars: null,
  radar: radar(),
}

export const coming: Rain = {
  as_of: AS_OF,
  answer: { headline: 'Rain from 3.35 AM', detail: 'Light, from the SW at 18 kt' },
  bars: null,
  radar: radar({
    now: { level_here: 0, boat_px: [256, 256], rain_shift_px: [1.2, -0.4] },
    approach: { from_deg: 225, kts: 18, minutes: 22 },
  }),
}

export const dryShowerNearby: Rain = {
  as_of: AS_OF,
  answer: { headline: 'Rain 19 nm SE', detail: 'Clear until 3.40 AM, 60% chance from 4 AM' },
  bars: null,
  radar: radar({
    frames: [{ id: 'f1', time: '2027-01-02T03:10:00Z', level_here: 0 }],
    now: { level_here: 0, boat_px: [256, 256], rain_shift_px: [0, 0] },
    ahead: [],
  }),
}

/** The pictures are held, and the boat is where no radar reaches: unknown, never dry. */
export const noCover: Rain = {
  as_of: AS_OF,
  answer: { headline: 'Rain likely from 4 AM', detail: '60% chance' },
  bars: null,
  radar: radar({
    state: 'no_cover',
    problem: 'No weather radar reaches here',
    uncovered_within_nm: 0,
    frames: [
      { id: 'f1', time: '2027-01-02T03:00:00Z', level_here: null },
      { id: 'f2', time: '2027-01-02T03:10:00Z', level_here: null },
    ],
    now: { level_here: null, boat_px: [256, 256], rain_shift_px: [0, 0] },
    ahead: [],
  }),
}

export const oldPicture: Rain = {
  as_of: '2027-01-02T03:50:00Z',
  answer: { headline: 'Rain unlikely', detail: 'For the next 24 hours' },
  bars: null,
  radar: radar({ state: 'old', problem: 'Picture is 40 min old', ahead: [] }),
}

export const unreachable: Rain = {
  as_of: AS_OF,
  answer: { headline: 'Rain forecast unavailable', detail: "The forecast can't be reached" },
  bars: null,
  radar: radar({
    state: 'unreachable',
    problem: "Radar pictures can't be reached",
    set: null,
    base: null,
    set_reach_nm: 0,
    uncovered_within_nm: null,
    frames: [],
    now: null,
    ahead: [],
  }),
}

export const loadingRadar: Rain = {
  ...unreachable,
  radar: { ...unreachable.radar, state: 'loading', problem: '' },
}

/** A real short-range nowcast, the one case with bars. */
export const nowcastBars: Rain = {
  as_of: AS_OF,
  answer: { headline: 'Rain from 3.25 AM', detail: 'Light' },
  bars: {
    step_minutes: 15,
    points: [
      { time: '2027-01-02T03:12:00Z', chance_pct: 10, mm_per_h: 0, level: 0 },
      { time: '2027-01-02T03:27:00Z', chance_pct: 60, mm_per_h: 1.2, level: 1 },
    ],
  },
  radar: radar(),
}

/** No answer block: must never read as dry. */
export const malformed = { as_of: AS_OF, bars: null, radar: radar() }
