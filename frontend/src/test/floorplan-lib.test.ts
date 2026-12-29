import { describe, expect, it } from 'vitest'

import {
  duplicateWidget,
  isMultiInstanceWidgetId,
  isValidFloorplanConfig,
  newFloorplanWidgetId,
  widgetDisplayName,
  type DashboardLayoutItem,
  type FloorplanReading,
} from '@/lib/dashboard-widgets'
import {
  containedRect, defaultPin, dragLabel, dragPin, fitPicture, floorplanLayout, LABEL_CLEAR, LABEL_GAP, labelSide, nearestPin,
  nudgePin, pictureFraction, spreadLabels, tapFraction,
} from '@/lib/floorplan'

const builtin = (b: 'depth' | 'solar'): FloorplanReading => ({ kind: 'builtin', builtin: b, label: '', pin: null })

describe('floorplan layout by the tile\'s own width', () => {
  it.each([
    [1079, 'list'],
    [1080, 'below'],
    [1339, 'below'],
    [1340, 'beside'],
  ])('%s px is %s', (width, layout) => {
    expect(floorplanLayout(width as number, 600)).toBe(layout)
  })
})

describe('tapping a letterboxed picture', () => {
  // A 2:1 picture in a 400 x 400 box sits 100 px down, 200 px tall.
  const box = { left: 10, top: 20, width: 400, height: 400 }
  it('finds the picture inside the box', () => {
    expect(containedRect(400, 400, [2000, 1000])).toEqual({ left: 0, top: 100, width: 400, height: 200 })
  })
  it('gives fractions of the picture, not of the box', () => {
    expect(tapFraction(110, 170, box, [2000, 1000])).toEqual({ x: 0.25, y: 0.25 })
  })
  it('ignores a tap on the letterbox', () => {
    expect(tapFraction(110, 60, box, [2000, 1000])).toBeNull()
  })
  it('works in a scaled dialog, where the client box is scaled too', () => {
    expect(tapFraction(60, 70, { left: 10, top: 20, width: 200, height: 200 }, [2000, 1000])).toEqual({ x: 0.25, y: 0 })
  })
})

describe('placing by keyboard', () => {
  const pin = { x: 0.5, y: 0.5, label_y: -0.1, side: 'right' as const, plan: 'p' }
  it('nudges by 0.5 percent', () => {
    expect(nudgePin(pin, 'ArrowRight')).toMatchObject({ x: 0.505, y: 0.5 })
    expect(nudgePin(pin, 'ArrowUp')).toMatchObject({ x: 0.5, y: 0.495 })
  })
  it('stays on the picture', () => {
    expect(nudgePin({ ...pin, x: 0.999 }, 'ArrowRight')).toMatchObject({ x: 1 })
    expect(nudgePin({ ...pin, y: 0 }, 'ArrowUp')).toMatchObject({ y: 0 })
  })
  it('ignores other keys', () => {
    expect(nudgePin(pin, 'Enter')).toBeNull()
  })
})

describe('dragging', () => {
  const pin = { x: 0.5, y: 0.5, label_y: 1.1, side: 'right' as const, plan: 'p' }

  it('says where a point is as fractions of the picture, on it or off it', () => {
    const box = { left: 10, top: 20, width: 400, height: 400 }
    expect(pictureFraction(110, 170, box, [2000, 1000])).toEqual({ x: 0.25, y: 0.25 })
    expect(pictureFraction(-30, 70, box, [2000, 1000])).toEqual({ x: -0.1, y: -0.25 })
    expect(pictureFraction(0, 0, { left: 0, top: 0, width: 0, height: 0 }, [2000, 1000])).toBeNull()
  })

  it('keeps a dragged pin on the picture, to the same figures as a tap', () => {
    expect(dragPin(pin, 0.12345, 0.98765)).toEqual({ ...pin, x: 0.123, y: 0.988 })
    expect(dragPin(pin, -0.2, 1.4)).toEqual({ ...pin, x: 0, y: 1 })
    expect(dragPin(pin, 1.2, -0.4)).toEqual({ ...pin, x: 1, y: 0 })
  })

  it('keeps a dragged label in range, in whole percent', () => {
    expect(dragLabel(pin, 0.3349)).toEqual({ ...pin, label_y: 0.33 })
    expect(dragLabel(pin, -0.6)).toEqual({ ...pin, label_y: -0.15 })
    expect(dragLabel(pin, 1.6)).toEqual({ ...pin, label_y: 1.15 })
  })

  it('changes side only once the pointer is more than 12 px past the line', () => {
    expect(labelSide('right', 88, 100)).toBe('right')
    expect(labelSide('right', 87, 100)).toBe('left')
    expect(labelSide('left', 112, 100)).toBe('left')
    expect(labelSide('left', 113, 100)).toBe('right')
  })

  it('finds the nearest pin within 22 px, the first of two as near', () => {
    // A 2:1 picture in a 400 x 200 box, so 0.01 across is 4 px.
    const box = { left: 0, top: 0, width: 400, height: 200 }
    const points = [{ x: 0.5, y: 0.5 }, { x: 0.55, y: 0.5 }]
    expect(nearestPin(points, 214, 100, box, [2000, 1000])).toBe(1)
    expect(nearestPin(points, 210, 100, box, [2000, 1000])).toBe(0)
    expect(nearestPin(points, 178, 100, box, [2000, 1000])).toBe(0)
    expect(nearestPin(points, 177, 100, box, [2000, 1000])).toBeNull()
  })
})

describe('the default label of a new pin', () => {
  it.each([
    [0.5, 0.49, -0.1, 'right'],
    [0.5, 0.5, 1.1, 'right'],
    [0.86, 0.2, -0.1, 'left'],
    [0.85, 0.8, 1.1, 'right'],
  ])('at %s, %s: label %s, side %s', (x, y, labelY, side) => {
    expect(defaultPin(x as number, y as number)).toEqual({ x, y, label_y: labelY, side })
  })
})

describe('the floorplan tile record', () => {
  const tile = (): DashboardLayoutItem => ({
    id: newFloorplanWidgetId([]), x: 0, y: 0, w: 12, h: 14,
    floorplan: { plans: ['p1'], readings: [{ kind: 'builtin', builtin: 'depth', label: '', pin: { x: 0.1, y: 0.2, label_y: -0.1, side: 'right', plan: 'p1' } }] },
  })

  it('is multi-instance and has a name', () => {
    expect(isMultiInstanceWidgetId(tile().id)).toBe(true)
    expect(widgetDisplayName(tile())).toBe('Floorplan')
  })

  it('duplicates without sharing readings', () => {
    const source = tile()
    const copy = duplicateWidget(source, [source])!
    expect(copy.id).not.toBe(source.id)
    copy.floorplan!.readings[0].pin!.x = 0.9
    copy.floorplan!.readings.push(builtin('solar'))
    expect(source.floorplan!.readings).toHaveLength(1)
    expect(source.floorplan!.readings[0].pin!.x).toBe(0.1)
  })

  it('allows each built-in once, and at most 24 readings', () => {
    expect(isValidFloorplanConfig({ plans: ['p'], readings: [builtin('depth')] })).toBe(true)
    expect(isValidFloorplanConfig({ plans: ['p'], readings: [builtin('depth'), builtin('depth')] })).toBe(false)
    const many: FloorplanReading[] = Array.from({ length: 25 }, (_, i) => ({ kind: 'equipment', equipment_id: `e${i}`, suffix: 's', label: '', pin: null }))
    expect(isValidFloorplanConfig({ plans: ['p'], readings: many })).toBe(false)
  })

  it('refuses a label height out of range', () => {
    expect(isValidFloorplanConfig({ plans: ['p'], readings: [{ ...builtin('depth'), pin: { x: 0, y: 0, label_y: 1.16, side: 'left', plan: 'p' } }] })).toBe(false)
  })

  // n equipment readings pinned on plan, or in the column.
  const on = (plan: string, n: number): FloorplanReading[] => Array.from({ length: n }, (_, i) => ({
    kind: 'equipment', equipment_id: `e${i}`, suffix: `${plan}s`, label: '',
    pin: plan ? { x: 0.5, y: 0.5, label_y: 0.5, side: 'left', plan } : null,
  }))

  it('holds six plans, each once and none empty', () => {
    const six = ['a', 'b', 'c', 'd', 'e', 'f']
    expect(isValidFloorplanConfig({ plans: six, readings: [] })).toBe(true)
    expect(isValidFloorplanConfig({ plans: [...six, 'g'], readings: [] })).toBe(false)
    expect(isValidFloorplanConfig({ plans: ['a', 'a'], readings: [] })).toBe(false)
    expect(isValidFloorplanConfig({ plans: ['a', ''], readings: [] })).toBe(false)
    expect(isValidFloorplanConfig({ plans: ['p'.repeat(65)], readings: [] })).toBe(false)
  })

  it('refuses a pin on a plan the tile does not list', () => {
    expect(isValidFloorplanConfig({ plans: ['a'], readings: on('b', 1) })).toBe(false)
    expect(isValidFloorplanConfig({ plans: [], readings: on('a', 1) })).toBe(false)
  })

  it('holds 24 pins a level, and 24 readings in the column', () => {
    expect(isValidFloorplanConfig({ plans: ['a', 'b'], readings: [...on('a', 24), ...on('b', 24), ...on('', 24)] })).toBe(true)
    expect(isValidFloorplanConfig({ plans: ['a', 'b'], readings: on('b', 25) })).toBe(false)
    expect(isValidFloorplanConfig({ plans: ['a', 'b'], readings: [...on('a', 1), ...on('', 25)] })).toBe(false)
  })
})

describe('labels in a row above or below the picture', () => {
  const label = (line: number, width: number, side: 'left' | 'right' = 'right') => ({ line, width, side })
  const spans = (labels: ReturnType<typeof label>[], lo = 0, hi = 1000) =>
    spreadLabels(labels, lo, hi).map(({ line, width }, i) => (labels[i].side === 'left' ? [line - width, line] : [line, line + width]))

  it('leaves labels that have room where they are', () => {
    expect(spreadLabels([label(100, 90), label(300, 90)], 0, 1000)).toEqual([{ line: 100, width: 90 }, { line: 300, width: 90 }])
  })
  it('moves crowded labels apart evenly, keeping their order whatever order they are given in', () => {
    const [b, a] = spans([label(150, 100), label(100, 100)])
    expect(b[0] - a[1]).toBe(LABEL_GAP)
    expect((a[0] + b[0]) / 2).toBe(125)
  })
  it('keeps a crowd inside the tile at either end', () => {
    for (const at of [0, 990]) {
      const out = spans([label(at, 100), label(at + 5, 100), label(at + 10, 100)])
      expect(Math.min(...out.map((s) => s[0]))).toBeGreaterThanOrEqual(0)
      expect(Math.max(...out.map((s) => s[1]))).toBeLessThanOrEqual(1000)
      expect(out[1][0]).toBeGreaterThanOrEqual(out[0][1] + LABEL_GAP)
      expect(out[2][0]).toBeGreaterThanOrEqual(out[1][1] + LABEL_GAP)
    }
  })
  it('sets words on opposite sides of close lines apart', () => {
    const [left, right] = spans([label(200, 100, 'left'), label(200, 100)])
    expect(right[0] - left[1]).toBe(LABEL_GAP)
  })
  it('narrows labels that cannot all fit, never overlapping them', () => {
    const out = spans(Array.from({ length: 5 }, (_, i) => label(100 + i, 300)), 0, 600)
    out.slice(1).forEach((s, i) => expect(s[0]).toBeGreaterThanOrEqual(out[i][1] + LABEL_GAP - 0.001))
    expect(out[0][0]).toBeGreaterThanOrEqual(-0.001)
    expect(out[4][1]).toBeLessThanOrEqual(600.001)
  })
})

describe('the height left for the picture', () => {
  it('gives the picture everything when no label stands outside it', () => {
    expect(fitPicture({ w: 1000, h: 600 }, 2, [], [])).toEqual({ height: 500, above: 0, below: 0 })
  })
  it('keeps a label just outside the picture clear of its edge, and inside the area', () => {
    const { height, above, below } = fitPicture({ w: 1000, h: 500 }, 2, [{ off: 0.01, height: 50 }], [])
    expect(above).toBeCloseTo(50 + LABEL_CLEAR)
    expect(below).toBe(0)
    expect(height + above).toBeCloseTo(500)
  })
  it('makes room for a label set further out', () => {
    const { height, above } = fitPicture({ w: 5000, h: 1100 }, 2, [{ off: 0.15, height: 50 }], [])
    expect(above).toBeCloseTo(0.15 * height + 25)
    expect(height + above).toBeCloseTo(1100)
  })
})

describe('a tile too short for a picture and its labels', () => {
  it('goes to the list, which scrolls', () => {
    expect(floorplanLayout(1400, 300)).toBe('beside')
    expect(floorplanLayout(1400, 299)).toBe('list')
    expect(floorplanLayout(1100, 420)).toBe('below')
    expect(floorplanLayout(1100, 419)).toBe('list')
  })
})

describe('too many labels for a row', () => {
  it('goes to the list when either row would be too narrow to read', () => {
    expect(floorplanLayout(1400, 600, 8)).toBe('beside')
    expect(floorplanLayout(1400, 600, 9)).toBe('below')
    expect(floorplanLayout(1400, 600, 11)).toBe('list')
    expect(floorplanLayout(1100, 600, 9)).toBe('list')
  })
})
