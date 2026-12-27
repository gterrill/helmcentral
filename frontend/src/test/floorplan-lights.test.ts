import { describe, expect, it } from 'vitest'

import type { FloorplanLight } from '@/lib/floorplan'
import { agreesWith, lampAt, lightPaths, lightState, lightsSummary, showLight, type LightState } from '@/lib/floorplan-lights'

const PATH = 'electrical.switches.czone.galley'
const light = (dimmable: boolean): FloorplanLight => ({ label: 'Galley', image: 'galley.webp', path: PATH, dimmable, lamps: [[0.5, 0.5]] })
const STATE = `${PATH}.state`
const LEVEL = `${PATH}.dimmingLevel`

type Leaf = [value: number | null, age: number | null] | undefined
function judge(dimmable: boolean, state: Leaf, level?: Leaf): LightState {
  const values: Record<string, number | null> = {}
  const ages: Record<string, number | null> = {}
  if (state) [values[STATE], ages[STATE]] = state
  if (level) [values[LEVEL], ages[LEVEL]] = level
  return lightState(light(dimmable), { values, ages })
}

const silent = (note: string) => ({ kind: 'silent', note })
const mismatch = silent("The plan doesn't match this circuit")
const off = { kind: 'off', dimmedOut: false }
const dimmedOut = { kind: 'off', dimmedOut: true }
const on = (level: number) => ({ kind: 'on', level })

it('reads the state and the level of a light', () => {
  expect(lightPaths(light(false))).toEqual([STATE, LEVEL])
})

describe('a light with no good state is silent', () => {
  it.each([
    ['missing', undefined, 'No reading'],
    ['null', [null, 1] as Leaf, 'No reading'],
    ['of unknown age', [1, null] as Leaf, 'No reading time'],
    ['121 s old', [1, 121] as Leaf, 'No reading for 2m'],
    ['3 minutes old', [0, 190] as Leaf, 'No reading for 3m'],
    ['2', [2, 1] as Leaf, 'No reading'],
    ['between off and on', [0.5, 1] as Leaf, 'No reading'],
  ])('state %s', (_name, state, note) => {
    expect(judge(false, state)).toEqual(silent(note))
    expect(judge(true, state, [0.5, 1])).toEqual(silent(note))
  })

  it('is live at 120 s', () => {
    expect(judge(false, [1, 120])).toEqual(on(1))
  })
})

describe('a dimmable light whose level was sent but can\'t be read is silent', () => {
  it.each([
    ['stale', [0.5, 121] as Leaf, 'No reading for 2m'],
    ['stale and null', [null, 190] as Leaf, 'No reading for 3m'],
    ['of unknown age', [0.5, null] as Leaf, 'No reading time'],
    ['fresh but not a number', [null, 1] as Leaf, 'No reading'],
  ])('level %s', (_name, level, note) => {
    expect(judge(true, [1, 1], level)).toEqual(silent(note))
    expect(judge(true, [0, 1], level)).toEqual(silent(note))
  })
})

describe('a light that doesn\'t match the plan', () => {
  it.each([
    ['no level', undefined],
    ['a level never sent', [null, null] as Leaf],
    ['a level of 1.5', [1.5, 1] as Leaf],
    ['a level below 0', [-0.1, 1] as Leaf],
  ])('dimmable with %s', (_name, level) => {
    expect(judge(true, [1, 1], level)).toEqual(mismatch)
    expect(judge(true, [0, 1], level)).toEqual(mismatch)
  })

  it('not dimmable, but a fresh level arrives', () => {
    expect(judge(false, [1, 1], [0.5, 1])).toEqual(mismatch)
    expect(judge(false, [0, 1], [0, 120])).toEqual(mismatch)
  })

  it('ignores an old level on a light that doesn\'t dim', () => {
    expect(judge(false, [1, 1], [0.5, 121])).toEqual(on(1))
    expect(judge(false, [1, 1], [0.5, null])).toEqual(on(1))
    expect(judge(false, [1, 1], [null, 1])).toEqual(on(1))
  })
})

describe('on and off', () => {
  it('is off at state 0, or at level 0', () => {
    expect(judge(false, [0, 1])).toEqual(off)
    expect(judge(true, [0, 1], [0.8, 1])).toEqual(off)
  })

  it('tells a light dimmed to nothing from one that is off', () => {
    expect(judge(true, [1, 1], [0, 1])).toEqual(dimmedOut)
    expect(judge(true, [0, 1], [0, 1])).toEqual(off)
  })

  it('is on at its level, or full if it doesn\'t dim', () => {
    expect(judge(true, [1, 1], [0.6, 1])).toEqual(on(0.6))
    expect(judge(true, [1, 1], [1, 1])).toEqual(on(1))
    expect(judge(false, [1, 1])).toEqual(on(1))
  })
})

describe('the header', () => {
  const s = (letters: string): LightState[] => [...letters].map((c) => (
    { n: { kind: 'on' as const, level: 1 }, f: { kind: 'off' as const, dimmedOut: false }, s: { kind: 'silent' as const, note: 'No reading' } }[c]!
  ))
  it.each([
    ['', null],
    ['nnnf', '3 lights on'],
    ['nff', '1 light on'],
    ['fff', 'All lights off'],
    ['f', 'All lights off'],
    ['nnnss', '3 lights on, 2 silent'],
    ['fss', 'No lights on, 2 silent'],
    ['ffs', 'No lights on, 1 silent'],
    ['ss', 'Lights not reporting'],
    ['s', 'Lights not reporting'],
  ])('%s: %s', (letters, text) => {
    expect(lightsSummary(s(letters))).toBe(text)
  })
})

describe('a light\'s row', () => {
  const row = (dimmable: boolean, state: LightState) => {
    const shown = showLight(light(dimmable), state)
    return [shown.name, shown.text, shown.note]
  }

  it.each([
    [true, on(0.6), '60%', undefined],
    [true, on(1), '100%', undefined],
    [true, on(0.001), '1%', undefined],
    [false, on(1), 'On', undefined],
    [true, off, 'Off', undefined],
    [true, dimmedOut, 'Off', undefined],
    [true, silent('No reading for 3m'), '—', 'No reading for 3m'],
    [true, mismatch, '—', "The plan doesn't match this circuit"],
  ])('dimmable %s, %o', (dimmable, state, text, note) => {
    expect(row(dimmable, state as LightState)).toEqual(['Galley', text, note])
  })
})

describe('the lamp under a tap', () => {
  // Drawn 400 x 200 on screen at (100, 50), laid out at 400 x 200.
  const rect = { left: 100, top: 50, width: 400, height: 200 }
  const layout = { w: 400, h: 200 }
  const lights = [{ lamps: [[0.25, 0.5], [0.75, 0.5]] as [number, number][] }, { lamps: [[0.3, 0.5]] as [number, number][] }]
  const tap = (x: number, y: number) => lampAt({ x, y }, rect, layout, false, lights)

  it('is the nearest lamp within 22 px', () => {
    expect(tap(200, 150)).toEqual({ light: 0, lamp: 0 })
    expect(tap(212, 150)).toEqual({ light: 1, lamp: 0 })
    expect(tap(400, 150)).toEqual({ light: 0, lamp: 1 })
    expect(tap(400, 172)).toEqual({ light: 0, lamp: 1 })
  })

  it('is none farther off than that', () => {
    expect(tap(400, 173)).toBeNull()
    expect(tap(300, 150)).toBeNull()
  })

  it('measures 22 px of layout, not of the scaled screen', () => {
    // The same box drawn at twice the size: 40 screen px are 20 layout px.
    const big = { left: 0, top: 0, width: 800, height: 400 }
    expect(lampAt({ x: 200, y: 240 }, big, layout, false, lights)).toEqual({ light: 0, lamp: 0 })
    expect(lampAt({ x: 200, y: 246 }, big, layout, false, lights)).toBeNull()
  })

  it('is mirrored in x and y on an upside-down display', () => {
    // Lamp 0 of light 0 is at (0.25, 0.5): on screen it is three quarters across.
    expect(lampAt({ x: 400, y: 150 }, rect, layout, true, lights)).toEqual({ light: 0, lamp: 0 })
    expect(lampAt({ x: 200, y: 150 }, rect, layout, true, lights)).toEqual({ light: 0, lamp: 1 })
    const top = [{ lamps: [[0.5, 0]] as [number, number][] }]
    expect(lampAt({ x: 300, y: 250 }, rect, layout, true, top)).toEqual({ light: 0, lamp: 0 })
    expect(lampAt({ x: 300, y: 50 }, rect, layout, true, top)).toBeNull()
  })

  it('is none in a box with no size', () => {
    expect(lampAt({ x: 0, y: 0 }, { left: 0, top: 0, width: 0, height: 0 }, { w: 0, h: 0 }, false, lights)).toBeNull()
  })
})

describe('whether the reading agrees with a command', () => {
  const on = (level: number) => ({ kind: 'on' as const, level })
  const off = { kind: 'off' as const, dimmedOut: false }
  const dimmed = { kind: 'off' as const, dimmedOut: true }
  const silent = { kind: 'silent' as const, note: 'No reading' }

  it('takes On when the light reads on', () => {
    expect(agreesWith({ on: true }, on(0.2))).toBe(true)
    for (const state of [off, dimmed, silent]) expect(agreesWith({ on: true }, state)).toBe(false)
  })

  it('takes Off when the state is 0, not for a light dimmed to nothing', () => {
    expect(agreesWith({ on: false }, off)).toBe(true)
    for (const state of [on(1), dimmed, silent]) expect(agreesWith({ on: false }, state)).toBe(false)
  })

  it('takes a level read on within 1.5 points', () => {
    expect(agreesWith({ level: 0.6 }, on(0.6))).toBe(true)
    expect(agreesWith({ level: 0.6 }, on(0.615))).toBe(true)
    expect(agreesWith({ level: 0.6 }, on(0.585))).toBe(true)
    expect(agreesWith({ level: 0.6 }, on(0.616))).toBe(false)
    expect(agreesWith({ level: 0.6 }, on(0.584))).toBe(false)
    for (const state of [off, dimmed, silent]) expect(agreesWith({ level: 0.01 }, state)).toBe(false)
  })
})
