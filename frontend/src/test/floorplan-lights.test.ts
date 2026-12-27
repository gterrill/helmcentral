import { describe, expect, it } from 'vitest'

import type { FloorplanLight } from '@/lib/floorplan'
import { lightPaths, lightState, lightsSummary, showLight, type LightState } from '@/lib/floorplan-lights'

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
const off = { kind: 'off' }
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
    expect(judge(true, [1, 1], [0, 1])).toEqual(off)
  })

  it('is on at its level, or full if it doesn\'t dim', () => {
    expect(judge(true, [1, 1], [0.6, 1])).toEqual(on(0.6))
    expect(judge(true, [1, 1], [1, 1])).toEqual(on(1))
    expect(judge(false, [1, 1])).toEqual(on(1))
  })
})

describe('the header', () => {
  const s = (letters: string): LightState[] => [...letters].map((c) => (
    { n: { kind: 'on' as const, level: 1 }, f: { kind: 'off' as const }, s: { kind: 'silent' as const, note: 'No reading' } }[c]!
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
    [true, silent('No reading for 3m'), '—', 'No reading for 3m'],
    [true, mismatch, '—', "The plan doesn't match this circuit"],
  ])('dimmable %s, %o', (dimmable, state, text, note) => {
    expect(row(dimmable, state as LightState)).toEqual(['Galley', text, note])
  })
})
