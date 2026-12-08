import { describe, expect, it } from 'vitest'

import { itemSource, sourcesOf, tileSource } from '@/lib/equipment-sources'

describe('itemSource', () => {
  it('reads the source in a group, and says nothing when the item has none there', () => {
    const item = { sources: { battery: 'electrical.batteries.512' } }
    expect(itemSource(item, 'battery')).toBe('electrical.batteries.512')
    expect(itemSource(item, 'tank')).toBe('')
    expect(itemSource({ sources: {} }, 'battery')).toBe('')
  })
})

describe('tileSource', () => {
  it('is the one source and its group', () => {
    expect(tileSource({ sources: { engine: 'propulsion.port' } })).toEqual({ group: 'engine', source: 'propulsion.port' })
  })

  it('is null for an item with no source', () => {
    expect(tileSource({ sources: {} })).toBeNull()
  })
})

describe('sourcesOf', () => {
  it('keys a source by its group, and gives {} for none', () => {
    expect(sourcesOf('tanks.fuel.2')).toEqual({ tank: 'tanks.fuel.2' })
    expect(sourcesOf('electrical.switches.gx.relay2')).toEqual({ switch: 'electrical.switches.gx.relay2' })
    expect(sourcesOf('')).toEqual({})
  })

  it('refuses a source no item can own rather than guessing a group', () => {
    expect(() => sourcesOf('navigation.speedOverGround')).toThrow('is not a source an item can own')
  })
})
