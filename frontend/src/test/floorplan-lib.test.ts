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
import { containedRect, defaultPin, floorplanLayout, nudgePin, tapFraction } from '@/lib/floorplan'

const builtin = (b: 'depth' | 'solar'): FloorplanReading => ({ kind: 'builtin', builtin: b, label: '', pin: null })

describe('floorplan layout by the tile\'s own width', () => {
  it.each([
    [1079, 'list'],
    [1080, 'below'],
    [1339, 'below'],
    [1340, 'beside'],
  ])('%s px is %s', (width, layout) => {
    expect(floorplanLayout(width as number)).toBe(layout)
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
  const pin = { x: 0.5, y: 0.5, label_y: -0.1, side: 'right' as const }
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
    floorplan: { plan_id: 'p1', readings: [{ kind: 'builtin', builtin: 'depth', label: '', pin: { x: 0.1, y: 0.2, label_y: -0.1, side: 'right' } }] },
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
    expect(isValidFloorplanConfig({ plan_id: 'p', readings: [builtin('depth')] })).toBe(true)
    expect(isValidFloorplanConfig({ plan_id: 'p', readings: [builtin('depth'), builtin('depth')] })).toBe(false)
    const many: FloorplanReading[] = Array.from({ length: 25 }, (_, i) => ({ kind: 'equipment', equipment_id: `e${i}`, suffix: 's', label: '', pin: null }))
    expect(isValidFloorplanConfig({ plan_id: 'p', readings: many })).toBe(false)
  })

  it('refuses a label height out of range', () => {
    expect(isValidFloorplanConfig({ plan_id: 'p', readings: [{ ...builtin('depth'), pin: { x: 0, y: 0, label_y: 1.16, side: 'left' } }] })).toBe(false)
  })
})
