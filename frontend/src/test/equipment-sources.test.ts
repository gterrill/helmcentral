import { describe, expect, it } from 'vitest'

import { EXTRA_GROUPS, addableGroups, isExtraGroup, itemSource, otherSources, sourceFor, sourcesOf, ownSource, withGroupSource } from '@/lib/equipment-sources'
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

describe('ownSource', () => {
  it('is the one source and its group', () => {
    expect(ownSource({ sources: { engine: 'propulsion.port' } })).toEqual({ group: 'engine', source: 'propulsion.port' })
  })

  it('is null for an item with no source', () => {
    expect(ownSource({ sources: {} })).toBeNull()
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

  it('ownSource ignores every extra group', () => {
    const sources = { temperature: 'environment.venus.24', ac: 'electrical.ac.0', switch: 'electrical.switches.gx.relay2' }
    expect(ownSource({ sources })).toEqual({ group: 'switch', source: 'electrical.switches.gx.relay2' })
    expect(ownSource({ sources: { temperature: 'environment.venus.24' } })).toBeNull()
    expect(ownSource({ sources: { temperature: 'environment.venus.24', ac: 'electrical.ac.0' } })).toBeNull()
  })

  it('addableGroups offers every group the item holds nothing in', () => {
    expect(addableGroups({})).toContain('temperature')
    expect(addableGroups({ generator: 'g' })).not.toContain('generator')
    expect(addableGroups({ generator: 'g' })).toEqual(['engine', 'battery', 'alternator', 'solar', 'tank', 'charger', 'inverter', 'ac', 'temperature'])
    expect(addableGroups({ generator: 'g', ac: 'a' })).not.toContain('ac')
    expect(addableGroups({ temperature: 't' })).not.toContain('temperature')
    expect(addableGroups({ temperature: 't' })).toContain('generator')
    // A MultiPlus holds both; its other groups stay open.
    const multi = addableGroups({ charger: 'c', inverter: 'i' })
    expect(multi).not.toContain('charger')
    expect(multi).not.toContain('inverter')
    expect(multi).toContain('battery')
  })

  it('addableGroups offers a generator the start relay it holds none of, and no other kind', () => {
    expect(addableGroups({ generator: 'g' }, 'generator')).toContain('switch')
    expect(addableGroups({ generator: 'g', switch: 's' }, 'generator')).not.toContain('switch')
    expect(addableGroups({ generator: 'g' }, 'inverter')).not.toContain('switch')
    expect(addableGroups({ generator: 'g' })).not.toContain('switch')
  })

  it('withGroupSource sets or removes one group and leaves the rest', () => {
    expect(withGroupSource({ switch: 's', ac: 'a' }, 'temperature', 't')).toEqual({ switch: 's', ac: 'a', temperature: 't' })
    expect(withGroupSource({ switch: 's', temperature: 't' }, 'temperature', 'u')).toEqual({ switch: 's', temperature: 'u' })
    expect(withGroupSource({ switch: 's', temperature: 't' }, 'temperature', '')).toEqual({ switch: 's' })
    // Another group is held beside the first, never in its place.
    expect(withGroupSource({ switch: 's', ac: 'a', temperature: 't' }, 'battery', 'b')).toEqual({ switch: 's', ac: 'a', temperature: 't', battery: 'b' })
    expect(withGroupSource({ charger: 'c' }, 'inverter', 'i')).toEqual({ charger: 'c', inverter: 'i' })
  })

  it('ownSource is the group the item kind stands for, then the kinds order', () => {
    const sources = { inverter: 'electrical.inverters.276', charger: 'electrical.chargers.276' }
    // A MultiPlus is of kind inverter and reads its inverter, a charger on it or not.
    expect(ownSource({ sources, kind: 'inverter' })).toEqual({ group: 'inverter', source: 'electrical.inverters.276' })
    expect(ownSource({ sources, kind: 'charger' })).toEqual({ group: 'charger', source: 'electrical.chargers.276' })
    // An Other item, no kind, or a kind holding none of its group uses the order.
    expect(ownSource({ sources, kind: 'other' })).toEqual({ group: 'charger', source: 'electrical.chargers.276' })
    expect(ownSource({ sources })).toEqual({ group: 'charger', source: 'electrical.chargers.276' })
    expect(ownSource({ sources: { charger: 'c' }, kind: 'inverter' })).toEqual({ group: 'charger', source: 'c' })
    expect(ownSource({ sources: { battery: 'b', tank: 't' }, kind: 'tank' })).toEqual({ group: 'tank', source: 't' })
    expect(ownSource({ sources: { battery: 'b', engine: 'e' } })).toEqual({ group: 'engine', source: 'e' })
    expect(ownSource({ sources: { switch: 's', generator: 'g', ac: 'a' }, kind: 'generator' })).toEqual({ group: 'generator', source: 'g' })
    expect(ownSource({ sources: { ac: 'a' }, kind: 'generator' })).toBeNull()
  })

  it('sourceFor asks a group by name and the own source when it names none', () => {
    const multi = { sources: { inverter: 'electrical.inverters.276', charger: 'electrical.chargers.276' }, kind: 'inverter' }
    expect(sourceFor(multi, undefined)).toBe('electrical.inverters.276')
    expect(sourceFor(multi, 'charger')).toBe('electrical.chargers.276')
    expect(sourceFor(multi, 'battery')).toBe('')
    expect(otherSources(multi).map((o) => o.group)).toEqual(['charger'])
    // Adding a charger to an inverter item leaves the tiles on the inverter.
    expect(sourceFor({ sources: { charger: 'c', inverter: 'i' }, kind: 'inverter' }, undefined)).toBe('i')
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
