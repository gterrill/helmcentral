import { describe, expect, it } from 'vitest'

import { floorplanFileUrl, floorplanPictureUrl, type FloorplanSummary } from '@/lib/floorplan'
import type { FloorplanLight } from '@/lib/floorplan'
import { circuitStates, levelPlates, levelsBand, levelsLayout, levelSummary, levelWorst, READINGS_BAND, SWITCH_BAND, type LevelPicture, type Plate } from '@/lib/floorplan-levels'
import type { LightState } from '@/lib/floorplan-lights'
import type { ShownReading } from '@/lib/floorplan-readings'

// The boat's three packages (floorplan-packages/levels): the flybridge is drawn
// at 200 px a metre, the other two at 127.
const FLY: LevelPicture = { size: [2500, 1800], span: [1.77, 14.27] }
const MAIN: LevelPicture = { size: [2485, 1245], span: [-0.55, 19.02] }
const HULLS: LevelPicture = { size: [2485, 1245], span: [-0.55, 19.02] }

const SQUASH = 0.574

/** Where a plate is drawn, inside the whole area. */
const drawn = (plate: Plate, level: LevelPicture) =>
  ({ left: plate.x, top: plate.y, width: level.size[0] * plate.kx, height: level.size[1] * plate.ky })

describe('asking for a small picture', () => {
  const plan = { id: 'a b', night: 'night.webp', day: 'day.webp' } as FloorplanSummary

  it('adds ?size=small only when asked', () => {
    expect(floorplanFileUrl(plan, 'x.webp')).toMatch(/\/api\/floorplans\/a%20b\/x\.webp$/)
    expect(floorplanFileUrl(plan, 'x.webp', true)).toMatch(/\/x\.webp\?size=small$/)
    expect(floorplanPictureUrl(plan, true)).toMatch(/\/night\.webp$/)
    expect(floorplanPictureUrl(plan, false, true)).toMatch(/\/day\.webp\?size=small$/)
  })
})

describe('which layout a tile of several levels gets', () => {
  // The body is 34 px less than the tile, and the names take 260 px.
  it.each([1, 3, 6])('%s levels: the widths, one pixel either side', (levels) => {
    const at = (body: number) => levelsLayout(body, 800, levels)
    if (levels === 1) {
      expect([at(1340), at(1339), at(1080), at(1079)]).toEqual(['beside', 'below', 'below', 'list'])
    } else {
      // A 1600 px tile has the column beside; a 1340 px tile has it below.
      expect([at(1566), at(1565), at(1306), at(1305)]).toEqual(['beside', 'below', 'below', 'list'])
    }
  })

  it.each([
    [1, 300, 'beside'], [1, 299, 'list'],
    [3, 382, 'beside'], [3, 381, 'list'],
    [6, 712, 'beside'], [6, 711, 'list'],
  ])('%s levels, %s px of body: %s', (levels, height, layout) => {
    expect(levelsLayout(1800, height, levels)).toBe(layout)
  })

  it.each([
    [1, 420, 'below'], [1, 419, 'list'],
    [3, 420, 'below'], [3, 419, 'list'],
    [6, 712, 'below'], [6, 711, 'list'],
  ])('%s levels with the column below, %s px of body: %s', (levels, height, layout) => {
    expect(levelsLayout(levels === 1 ? 1200 : 1400, height, levels)).toBe(layout)
  })

  // With readings to go under it: the names' height, then the band and its 16 px gap.
  it.each([
    [3, READINGS_BAND, 478, 'below'], [3, READINGS_BAND, 477, 'list'],
    [6, READINGS_BAND, 808, 'below'], [6, READINGS_BAND, 807, 'list'],
    [3, SWITCH_BAND, 538, 'below'], [3, SWITCH_BAND, 537, 'list'],
  ])('%s levels with a band of %s px to fit under them, %s px of body: %s', (levels, band, height, layout) => {
    expect(levelsLayout(1400, height, levels, 0, band)).toBe(layout)
  })

  it('reserves nothing for a band beside, or for one a single level has', () => {
    expect(levelsLayout(1800, 382, 3, 0, READINGS_BAND)).toBe('beside')
    expect(levelsLayout(1200, 420, 1, 0, READINGS_BAND)).toBe('below')
    expect(levelsLayout(1400, 420, 3, 0, 0)).toBe('below')
  })

  it('gives the band what the names leave, and no more than 40% of the body', () => {
    expect(levelsBand(478, 3)).toBe(80)
    expect(levelsBand(600, 3)).toBe(202)
    expect(levelsBand(1000, 3)).toBe(400)
  })

  it('counts the crowded row of the busiest level against the width left', () => {
    // 10 labels need 1300 px: with the column, 1340 - 256 = 1084 is too few.
    expect(levelsLayout(1566, 800, 3, 10)).toBe('below')
    expect(levelsLayout(1566, 800, 3, 8)).toBe('beside')
    expect(levelsLayout(1566, 800, 3, 11)).toBe('list')
  })
})

describe('where the levels sit', () => {
  const area = { w: 1000, h: 900 }

  it('draws the boat\'s three levels to one scale, in line fore and aft', () => {
    const { rows, plates } = levelPlates(area, [FLY, MAIN, HULLS])
    expect(rows).toEqual([{ top: 0, height: 300 }, { top: 300, height: 300 }, { top: 600, height: 300 }])
    const [fly, main, hulls] = [drawn(plates[0]!, FLY), drawn(plates[1]!, MAIN), drawn(plates[2]!, HULLS)]
    const metre = 1000 / 19.57
    expect(main.width).toBeCloseTo(1000, 6)
    expect(main.left).toBeCloseTo(0, 6)
    expect(hulls.width).toBeCloseTo(1000, 6)
    expect(fly.width).toBeCloseTo(12.5 * metre, 6)
    expect(fly.left).toBeCloseTo((1.77 + 0.55) * metre, 6)
    expect(main.height).toBeCloseTo((1000 * 1245 * SQUASH) / 2485, 6)
    // Squashed, never tilted in three dimensions, and in the middle of its row.
    for (const plate of plates) expect(plate!.ky).toBeCloseTo(plate!.kx * SQUASH, 10)
    expect(main.top + main.height / 2).toBeCloseTo(450, 6)
    expect(fly.top + fly.height / 2).toBeCloseTo(150, 6)
  })

  it('takes the scale from the row when the rows are short, and centres the group', () => {
    const { plates } = levelPlates({ w: 2000, h: 600 }, [FLY, MAIN, HULLS])
    const main = drawn(plates[1]!, MAIN)
    const fly = drawn(plates[0]!, FLY)
    // The decks' picture is the tallest in metres (9.8 to the flybridge's 9).
    expect(main.height).toBeCloseTo(192, 6)
    expect(fly.height).toBeLessThan(192)
    expect(main.left + main.width / 2).toBeCloseTo(1000, 6)
  })

  it('centres every level at one height when any of them has no span', () => {
    const bare: LevelPicture = { size: MAIN.size }
    const { plates } = levelPlates({ w: 2000, h: 900 }, [FLY, bare, HULLS])
    const boxes = [drawn(plates[0]!, FLY), drawn(plates[1]!, bare), drawn(plates[2]!, HULLS)]
    for (const box of boxes) {
      expect(box.height).toBeCloseTo(292, 6)
      expect(box.left + box.width / 2).toBeCloseTo(1000, 6)
    }
  })

  it('keeps the widest picture inside the width when there is no span', () => {
    const { plates } = levelPlates({ w: 500, h: 900 }, [{ size: [2000, 1000] }, { size: [1000, 1000] }])
    const wide = drawn(plates[0]!, { size: [2000, 1000] })
    const square = drawn(plates[1]!, { size: [1000, 1000] })
    expect(wide.width).toBeCloseTo(500, 6)
    expect(square.height).toBeCloseTo(wide.height, 6)
  })

  it('gives a missing plan its row and no say in the scale', () => {
    const without = levelPlates(area, [null, MAIN, HULLS])
    expect(without.rows).toHaveLength(3)
    expect(without.plates[0]).toBeNull()
    expect(drawn(without.plates[1]!, MAIN).width).toBeCloseTo(1000, 6)
    // Nor does it take the span away from the others.
    expect(drawn(without.plates[1]!, MAIN).left).toBeCloseTo(0, 6)
  })

  it('cuts six rows for six levels, and fits each picture in its own', () => {
    const six = [FLY, MAIN, HULLS, FLY, MAIN, HULLS]
    const { rows, plates } = levelPlates(area, six)
    expect(rows.map((r) => [r.top, r.height])).toEqual([0, 150, 300, 450, 600, 750].map((top) => [top, 150]))
    plates.forEach((plate, i) => {
      const box = drawn(plate!, six[i])
      expect(box.height).toBeLessThanOrEqual(142 + 1e-6)
      expect(box.top).toBeGreaterThanOrEqual(rows[i].top + 4 - 1e-6)
      expect(box.top + box.height).toBeLessThanOrEqual(rows[i].top + 146 + 1e-6)
    })
  })

  it('draws nothing in an area with no size', () => {
    expect(levelPlates({ w: 0, h: 0 }, [MAIN]).plates).toEqual([null])
  })
})

const read = (name: string, severity?: ShownReading['severity'], over: Partial<ShownReading> = {}): ShownReading =>
  ({ name, text: '50%', big: false, ...(severity ? { severity, levelPhrase: `above ${severity} level` } : {}), ...over })
const names = (lines: ReturnType<typeof levelSummary>['lines']) => lines.map((l) => ('text' in l ? l.text : l.shown.name))

describe('what stands beside a level', () => {
  const summary = (...readings: ShownReading[]) => levelSummary(readings, [])

  it('shows the first two readings when none has crossed', () => {
    expect(names(summary().lines)).toEqual([])
    expect(names(summary(read('a')).lines)).toEqual(['a'])
    expect(names(summary(read('a'), read('b'), read('c')).lines)).toEqual(['a', 'b'])
  })

  it('puts one crossed reading first, then the first of the others', () => {
    expect(names(summary(read('a'), read('b'), read('c', 'warn')).lines)).toEqual(['c', 'a'])
  })

  it('shows two crossed readings, worst first', () => {
    expect(names(summary(read('a', 'warn'), read('b'), read('c', 'alarm')).lines)).toEqual(['c', 'a'])
  })

  it('ranks an emergency before an alarm, and an alarm before a warning', () => {
    expect(names(summary(read('alarm', 'alarm'), read('emergency', 'emergency')).lines)).toEqual(['emergency', 'alarm'])
    expect(names(summary(read('warn', 'warn'), read('alarm', 'alarm')).lines)).toEqual(['alarm', 'warn'])
  })

  it('ranks a pump that is still on with the alarms, ties in the tile\'s order', () => {
    const on = read('pump', undefined, { pump: 'Still on' })
    expect(names(summary(read('warn', 'warn'), on, read('alarm', 'alarm')).lines)[0]).toBe('pump')
    expect(names(summary(read('alarm', 'alarm'), on).lines)).toEqual(['alarm', 'pump'])
    // Pumping is not a fault.
    expect(names(summary(read('a'), read('b'), read('c', undefined, { pump: 'Pumping' })).lines)).toEqual(['a', 'b'])
  })

  it('ties warn with alert, in the tile\'s order', () => {
    expect(names(summary(read('alert', 'alert'), read('warn', 'warn')).lines)).toEqual(['alert', 'warn'])
  })

  it('ranks silent readings after warnings and before healthy ones', () => {
    const dead = read('dead', undefined, { text: '—', note: 'No reading for 3m' })
    const solar = read('solar', undefined, { caution: '1 solar charger silent' })
    expect(names(summary(read('a'), dead).lines)).toEqual(['dead', 'a'])
    expect(names(summary(read('a'), solar, read('w', 'warn')).lines)).toEqual(['w', 'solar'])
  })

  it('takes a dash with no reason as an ordinary reading', () => {
    const unset = read('anchor', undefined, { text: '—' })
    expect(names(summary(read('a'), read('b'), unset).lines)).toEqual(['a', 'b'])
  })

  it.each([
    [[read('w1', 'alarm'), read('w2', 'alarm'), read('w3', 'warn')], '1 more alarm, 1 more warning', 'alarm'],
    [[read('w1', 'alarm'), read('w2', 'alarm'), read('w3', 'alarm')], '2 more alarms', 'alarm'],
    [[read('w1', 'warn'), read('w2', 'alert'), read('w3', 'warn'), read('w4', 'warn')], '3 more warnings', 'warn'],
    [[read('w1', 'warn'), read('w2', 'alert'), read('w3', 'alert')], '2 more warnings', 'alert'],
    [[read('e1', 'emergency'), read('e2', 'emergency'), read('a', 'alarm'), read('p', undefined, { pump: 'Still on' as const }), read('w', 'warn')], '3 more alarms, 1 more warning', 'emergency'],
    [[read('e', 'emergency'), read('p', undefined, { pump: 'Still on' as const }), read('p2', undefined, { pump: 'Still on' as const })], '2 more alarms', 'alarm'],
  ])('counts the others when more than two have crossed: %#', (readings, words, severity) => {
    const { lines } = summary(...readings)
    expect(lines).toHaveLength(2)
    expect(lines[0]).toMatchObject({ shown: readings.find((r) => 'shown' in lines[0] && r === lines[0].shown) })
    expect(lines[1]).toEqual({ text: words, severity })
  })

  it('counts five crossed as the worst and four more', () => {
    const five = [1, 2, 3, 4, 5].map((n) => read(`w${n}`, 'warn'))
    expect(names(summary(...five).lines)).toEqual(['w1', '4 more warnings'])
  })

  it('does not count silent readings', () => {
    const dead = read('dead', undefined, { text: '—', note: 'No reading' })
    expect(names(summary(read('a', 'warn'), read('b', 'warn'), dead).lines)).toEqual(['a', 'b'])
  })

  it('says the worst that has crossed a level', () => {
    expect(levelWorst([read('a'), read('b', undefined, { text: '—', note: 'No reading' })])).toBeNull()
    expect(levelWorst([read('a', 'warn'), read('b')])).toBe('warning')
    expect(levelWorst([read('a', 'alert')])).toBe('warning')
    expect(levelWorst([read('a', 'warn'), read('b', 'alarm')])).toBe('alarm')
    expect(levelWorst([read('a', 'emergency')])).toBe('alarm')
    expect(levelWorst([read('a', undefined, { pump: 'Still on' })])).toBe('alarm')
  })

  it('says of the lights what the header would, and nothing for a plan with none', () => {
    const on: LightState = { kind: 'on', level: 1 }
    const off: LightState = { kind: 'off', dimmedOut: false }
    expect(levelSummary([], []).lights).toBeNull()
    expect(levelSummary([], [on, on, on, off]).lights).toBe('3 lights on')
    expect(levelSummary([], [off]).lights).toBe('All lights off')
  })
})

describe('counting the lights of every level', () => {
  const at = (path: string, state: LightState) => ({ light: { path } as FloorplanLight, state })
  const on: LightState = { kind: 'on', level: 0.6 }
  const off: LightState = { kind: 'off', dimmedOut: false }
  const silent: LightState = { kind: 'silent', note: "The plan doesn't match this circuit" }

  it('takes a circuit that is on two levels once', () => {
    expect(circuitStates([at('a', on), at('b', off), at('b', off), at('c', silent)])).toEqual([on, off, silent])
  })

  it('believes the level whose plan can read the circuit, whichever comes first', () => {
    expect(circuitStates([at('a', on), at('a', silent)])).toEqual([on])
    expect(circuitStates([at('a', silent), at('a', on)])).toEqual([on])
  })
})
