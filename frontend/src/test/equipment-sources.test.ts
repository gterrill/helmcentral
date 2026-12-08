import { describe, expect, it } from 'vitest'

import { EXTRA_GROUPS, addableGroups, isExtraGroup, itemSource, sourcesOf, tileSource, withGroupSource } from '@/lib/equipment-sources'
import { kindForSourceGroup } from '@/lib/equipment-kinds'
import { sourceKindOf } from '@/lib/vessel-settings'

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

describe('the extra groups', () => {
  it('are the AC meter and the temperature sensor, as in extraSourceGroups on the server', () => {
    expect(EXTRA_GROUPS).toEqual(['ac', 'temperature'])
    expect(isExtraGroup('ac')).toBe(true)
    expect(isExtraGroup('temperature')).toBe(true)
    for (const own of ['engine', 'battery', 'alternator', 'solar', 'tank', 'generator', 'charger', 'inverter', 'switch'] as const) {
      expect(isExtraGroup(own)).toBe(false)
    }
  })

  it('tileSource ignores every extra group', () => {
    const sources = { temperature: 'environment.venus.24', ac: 'electrical.ac.0', switch: 'electrical.switches.gx.relay2' }
    expect(tileSource({ sources })).toEqual({ group: 'switch', source: 'electrical.switches.gx.relay2' })
    expect(tileSource({ sources: { temperature: 'environment.venus.24' } })).toBeNull()
    expect(tileSource({ sources: { temperature: 'environment.venus.24', ac: 'electrical.ac.0' } })).toBeNull()
  })

  it('addableGroups offers what the server would accept: one own source, a meter, a sensor', () => {
    expect(addableGroups({})).toContain('temperature')
    expect(addableGroups({ generator: 'g' })).toEqual(['ac', 'temperature'])
    expect(addableGroups({ generator: 'g', ac: 'a' })).toEqual(['temperature'])
    expect(addableGroups({ generator: 'g', temperature: 't' })).toEqual(['ac'])
    expect(addableGroups({ generator: 'g', ac: 'a', temperature: 't' })).toEqual([])
    expect(addableGroups({ temperature: 't' })).not.toContain('temperature')
    expect(addableGroups({ temperature: 't' })).toContain('generator')
  })

  it('withGroupSource sets or removes one extra group and leaves the rest', () => {
    expect(withGroupSource({ switch: 's', ac: 'a' }, 'temperature', 't')).toEqual({ switch: 's', ac: 'a', temperature: 't' })
    expect(withGroupSource({ switch: 's', temperature: 't' }, 'temperature', 'u')).toEqual({ switch: 's', temperature: 'u' })
    expect(withGroupSource({ switch: 's', temperature: 't' }, 'temperature', '')).toEqual({ switch: 's' })
    // An own source replaces the other own source and keeps both extras.
    expect(withGroupSource({ switch: 's', ac: 'a', temperature: 't' }, 'battery', 'b')).toEqual({ ac: 'a', temperature: 't', battery: 'b' })
  })

  it('a sensor gives no kind hint, since it says nothing about what it is fitted to', () => {
    expect(kindForSourceGroup('temperature')).toBeNull()
  })

  it('a GX temperature input is a source; its leaf and the outside sensors are not', () => {
    expect(sourceKindOf('environment.venus.24')).toBe('temperature')
    expect(sourcesOf('environment.venus.24')).toEqual({ temperature: 'environment.venus.24' })
    for (const not of ['environment.venus', 'environment.venus.24.temperature', 'environment.outside', 'environment.water']) {
      expect(sourceKindOf(not)).toBeNull()
    }
  })
})
