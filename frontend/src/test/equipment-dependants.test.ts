import { describe, expect, it } from 'vitest'

import { describeDependants, describeParts, hasDependants, type EquipmentDependants } from '@/lib/equipment-dependants'

const none: EquipmentDependants = { item_id: 'a', tiles: [], roles: [], alarm_rules: [], features: [], parts: [] }

describe('describeDependants', () => {
  it('says nothing for an item nothing uses', () => {
    expect(hasDependants(none)).toBe(false)
    expect(describeDependants(none)).toBe('')
  })

  it('names tiles by page and title, features in plain words, roles and rule counts', () => {
    const used: EquipmentDependants = {
      item_id: 'a',
      tiles: [
        { page_id: 'p1', page_name: 'Underway', tile_id: 'cluster:1', title: 'Port' },
        { page_id: 'p2', page_name: 'Wall', tile_id: 'gauge-group:2', title: 'Engines: Port' },
      ],
      roles: [{ role: 'house_bank', label: 'House bank' }],
      alarm_rules: [
        { id: '1', label: 'a', kind: 'state_of_charge' },
        { id: '2', label: 'b', kind: 'state_of_charge' },
        { id: '3', label: 'c', kind: 'state_of_charge' },
        { id: '4', label: 'd', kind: 'zone' },
      ],
      features: ['Anchor auto-raise', 'GNSS position jump check', "Mate's passage fuel estimate"],
      parts: [],
    }
    expect(describeDependants(used)).toBe(
      "Used by 2 tiles (Underway: Port, Wall: Engines: Port), anchor auto-raise, GNSS position jump check, Mate's passage fuel estimate, the House bank role, 3 state-of-charge alarm rules, 1 gauge limit alarm.",
    )
  })

  it('names the ribbon as itself and uses the singular for one tile', () => {
    const ribbon: EquipmentDependants = {
      ...none,
      tiles: [{ page_id: '', page_name: 'Indicator ribbon', tile_id: 'ribbon', title: 'Lamps' }],
    }
    expect(describeDependants(ribbon)).toBe('Used by 1 tile (Indicator ribbon).')
  })
})

describe('parts', () => {
  const engine: EquipmentDependants = { ...none, parts: [{ id: 'b', name: 'Port starter battery' }] }

  it('counts parts as something that depends on the item', () => {
    expect(hasDependants(engine)).toBe(true)
  })

  it('says nothing about parts when there are none', () => {
    expect(describeParts(none)).toBe('')
  })

  it('names one part and says it becomes an item of its own', () => {
    expect(describeParts(engine)).toBe('Its part, Port starter battery, becomes an item of its own.')
  })

  it('names several parts', () => {
    const many: EquipmentDependants = { ...none, parts: [{ id: 'b', name: 'Port starter battery' }, { id: 'a', name: 'Port alternator' }] }
    expect(describeParts(many)).toBe('Its 2 parts (Port starter battery, Port alternator) become items of their own.')
  })

  it('keeps parts out of the "Used by" sentence', () => {
    expect(describeDependants(engine)).toBe('')
  })
})
