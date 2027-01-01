import { describe, expect, test } from 'vitest'

import { placeLabels, zoomsFor, type Box } from '@/lib/rain-scope'

const view = { w: 400, h: 300 }
const widthOf = (name: string) => name.length * 6

describe('zoomsFor', () => {
  test('offers a step only as far as the pictures reach, and always 10', () => {
    expect(zoomsFor(69)).toEqual([10, 20, 40, 60])
    expect(zoomsFor(59.9)).toEqual([10, 20, 40])
    expect(zoomsFor(0)).toEqual([10])
  })
})

describe('placeLabels', () => {
  test('keeps names in the order given and drops one that would touch another', () => {
    const placed = placeLabels(
      [{ name: 'Newcastle', x: 100, y: 100 }, { name: 'Merewether', x: 104, y: 106 }, { name: 'Gosford', x: 100, y: 200 }],
      [], view, widthOf,
    )
    expect(placed.map((p) => p.name)).toEqual(['Newcastle', 'Gosford'])
  })

  test('drops a name that would touch the boat or a ring label', () => {
    const taken: Box[] = [[186, 136, 214, 164], [240, 40, 270, 56]]
    const placed = placeLabels(
      [{ name: 'Under the boat', x: 200, y: 150 }, { name: 'Ring', x: 255, y: 48 }, { name: 'Clear', x: 80, y: 250 }],
      taken, view, widthOf,
    )
    expect(placed.map((p) => p.name)).toEqual(['Clear'])
  })

  test('drops a name that runs off the canvas and draws at most six', () => {
    const many = Array.from({ length: 10 }, (_, i) => ({ name: `T${i}`, x: 40, y: 20 + i * 27 }))
    const placed = placeLabels([{ name: 'Off the edge', x: 398, y: 100 }, ...many], [], view, widthOf)
    expect(placed.map((p) => p.name)).toEqual(['T0', 'T1', 'T2', 'T3', 'T4', 'T5'])
  })
})
