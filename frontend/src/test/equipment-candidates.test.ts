import { describe, expect, it } from 'vitest'

import { candidateItems, candidateLabels } from '@/lib/equipment-candidates'
import type { TileItem } from '@/lib/equipment-tiles'
import type { EngineProfile } from '@/lib/engine-profiles'

const item = (over: Partial<TileItem> & { id: string; name: string }): TileItem => ({
  sources: {}, profile_id: '', system: 'other', status: 'deployed', quantity: 1,
  required_quantity: null, part_number: '', ...over,
})

const profiles: EngineProfile[] = [{ id: 'cummins', name: 'Cummins QSB 6.7', kind: 'engine', gauges: [] }]

describe('candidateItems', () => {
  const inventory: TileItem[] = [
    item({ id: 'e1', name: 'Cummins QSB 6.7', system: 'propulsion' }),
    item({ id: 'e2', name: 'Cummins QSB 6.7', system: 'propulsion' }),
    item({ id: 'e3', name: 'Odd engine', system: 'other', profile_id: 'cummins' }),
    item({ id: 'saw', name: 'Hacksaw', system: 'other', quantity: 1 }),
    item({ id: 'rags', name: 'Rags', system: 'propulsion', quantity: 12 }),
    item({ id: 'filters', name: 'Fuel filter spares', system: 'propulsion', required_quantity: 4, quantity: 2 }),
    item({ id: 'part', name: 'Impeller', system: 'propulsion', part_number: 'J-209' }),
    item({ id: 'locker', name: 'Spare alternator', system: 'electrical', status: 'stored' }),
    item({ id: 'bank', name: 'House bank', system: 'electrical' }),
    item({ id: 'tank', name: 'Day tank', system: 'fuel' }),
    item({ id: 'h2o', name: 'Header tank', system: 'water' }),
    item({ id: 'mapped', name: 'Mapped engine', system: 'propulsion', sources: { engine: 'propulsion.port' } }),
  ]
  const ids = (kind: Parameters<typeof candidateItems>[0]) => candidateItems(kind, inventory, profiles).map((i) => i.id)

  it('offers an engine only things that could be one: propulsion, or a profile of kind engine', () => {
    expect(ids('engine')).toEqual(['e1', 'e2', 'e3'])
  })

  it('leaves out tools, consumables, spares and anything stored', () => {
    const all = ['engine', 'battery', 'tank', 'alternator', 'generator'] as const
    for (const kind of all) {
      for (const excluded of ['saw', 'rags', 'filters', 'part', 'locker']) expect(ids(kind)).not.toContain(excluded)
    }
  })

  it('offers electrical items for the electrical kinds', () => {
    for (const kind of ['battery', 'alternator', 'solar', 'charger', 'inverter', 'generator'] as const) {
      expect(ids(kind)).toEqual(['bank'])
    }
  })

  it('offers fuel and water items for tanks', () => {
    expect(ids('tank')).toEqual(['tank', 'h2o'])
  })

  it('never offers an item that already owns a source', () => {
    expect(ids('engine')).not.toContain('mapped')
  })
})

describe('candidateItems by kind', () => {
  const inventory: TileItem[] = [
    item({ id: 'bank', name: 'House bank', system: 'other', kind: 'battery' }),
    item({ id: 'tank', name: 'Day tank', system: 'propulsion', kind: 'tank' }),
    item({ id: 'odd', name: 'Odd engine', system: 'propulsion', kind: 'other' }),
    item({ id: 'vessel', name: 'Vessel', system: 'propulsion', kind: 'vessel' }),
    item({ id: 'pv', name: 'Roof panels', system: 'other', kind: 'solar_charger' }),
  ]
  const ids = (kind: Parameters<typeof candidateItems>[0]) => candidateItems(kind, inventory, profiles).map((i) => i.id)

  it('offers a battery item to a battery row whatever its system', () => {
    expect(ids('battery')).toEqual(['bank'])
  })

  it('does not offer a tank item to an engine row, even in Propulsion', () => {
    expect(ids('engine')).toEqual(['odd'])
  })

  it('keeps the system rule for an item of kind Other', () => {
    expect(ids('engine')).toContain('odd')
    expect(ids('tank')).toEqual(['tank'])
  })

  it('maps a solar row to the solar charger kind', () => {
    expect(ids('solar')).toEqual(['pv'])
  })

  it('never offers the Vessel', () => {
    for (const kind of ['engine', 'battery', 'alternator', 'solar', 'tank', 'generator', 'charger', 'inverter'] as const) {
      expect(ids(kind)).not.toContain('vessel')
    }
  })
})

describe('candidateItems for an AC meter', () => {
  const inventory: TileItem[] = [
    item({ id: 'gen', name: 'Genset', system: 'electrical', kind: 'generator', sources: { generator: 'electrical.generator.0' } }),
    item({ id: 'gen-metered', name: 'Old genset', system: 'electrical', kind: 'generator', sources: { generator: 'electrical.generator.1', ac: 'electrical.ac.9' } }),
    item({ id: 'meter', name: 'Shore meter', system: 'electrical', kind: 'other' }),
    item({ id: 'unkinded', name: 'Plain item', system: 'other' }),
    item({ id: 'bank', name: 'House bank', system: 'electrical', kind: 'battery', sources: { battery: 'electrical.batteries.1' } }),
    item({ id: 'engine', name: 'Engine', system: 'propulsion', kind: 'engine' }),
    item({ id: 'vessel', name: 'Vessel', system: 'other', kind: 'vessel' }),
    item({ id: 'saw', name: 'Hacksaw', system: 'other', kind: 'other', quantity: 3 }),
  ]

  it('lists generator and Other items that have no AC meter, whether or not they hold a source of their own', () => {
    const ids = candidateItems('ac', inventory, []).map((i) => i.id)
    expect(ids).toEqual(['gen', 'meter', 'unkinded'])
  })

  it('never offers an item that has an AC meter, another kind, the Vessel or a consumable', () => {
    const ids = candidateItems('ac', inventory, []).map((i) => i.id)
    for (const excluded of ['gen-metered', 'bank', 'engine', 'vessel', 'saw']) expect(ids).not.toContain(excluded)
  })
})

describe('candidateItems for a temperature sensor', () => {
  const inventory: TileItem[] = [
    item({ id: 'heater', name: 'Hot water heater', system: 'electrical', kind: 'heater', sources: { switch: 'electrical.switches.gx.relay2' } }),
    item({ id: 'heater-sensed', name: 'Old heater', system: 'electrical', kind: 'heater', sources: { temperature: 'environment.venus.9' } }),
    item({ id: 'other', name: 'Cabin', system: 'other', kind: 'other' }),
    item({ id: 'unkinded', name: 'Plain item', system: 'other' }),
    item({ id: 'bank', name: 'House bank', system: 'electrical', kind: 'battery', sources: { battery: 'electrical.batteries.1' } }),
    item({ id: 'gen', name: 'Genset', system: 'electrical', kind: 'generator' }),
    item({ id: 'vessel', name: 'Vessel', system: 'other', kind: 'vessel' }),
    item({ id: 'saw', name: 'Hacksaw', system: 'other', kind: 'other', quantity: 3 }),
  ]

  it('lists heater and Other items that hold no sensor yet, whatever source they hold', () => {
    expect(candidateItems('temperature', inventory, []).map((i) => i.id)).toEqual(['heater', 'other', 'unkinded'])
  })

  it('never offers another kind, the Vessel, a consumable or an item with a sensor', () => {
    const ids = candidateItems('temperature', inventory, []).map((i) => i.id)
    for (const excluded of ['heater-sensed', 'bank', 'gen', 'vessel', 'saw']) expect(ids).not.toContain(excluded)
  })
})

describe('candidateItems for a source beside an item\'s own', () => {
  const inventory: TileItem[] = [
    item({ id: 'multi', name: 'MultiPlus', system: 'electrical', kind: 'inverter', sources: { charger: 'electrical.chargers.276' } }),
    item({ id: 'multi-both', name: 'Old Multi', system: 'electrical', kind: 'inverter', sources: { charger: 'electrical.chargers.1', inverter: 'electrical.inverters.1' } }),
    item({ id: 'inverter-only', name: 'Inverter', system: 'electrical', kind: 'inverter' }),
    item({ id: 'charger', name: 'Shore charger', system: 'electrical', kind: 'charger', sources: { charger: 'electrical.chargers.9' } }),
    item({ id: 'bank', name: 'House bank', system: 'electrical', kind: 'battery', sources: { battery: 'electrical.batteries.1' } }),
    item({ id: 'other-held', name: 'Spare gear', system: 'other', kind: 'other', sources: { switch: 'electrical.switches.bilge' } }),
    item({ id: 'gen', name: 'Genset', system: 'electrical', kind: 'generator', sources: { generator: 'electrical.generator.0' } }),
    item({ id: 'gen-relay', name: 'Genset with relay', system: 'electrical', kind: 'generator', sources: { generator: 'electrical.generator.1', switch: 'electrical.switches.venus-0' } }),
    item({ id: 'heater', name: 'Hot water heater', system: 'electrical', kind: 'heater' }),
    item({ id: 'vessel', name: 'Vessel', system: 'other', kind: 'vessel' }),
  ]
  const ids = (kind: Parameters<typeof candidateItems>[0]) => candidateItems(kind, inventory, []).map((i) => i.id)

  it('offers the Multi on the inverter row because it holds a charger, and not once it holds an inverter', () => {
    expect(ids('inverter')).toContain('multi')
    expect(ids('inverter')).toContain('inverter-only')
    expect(ids('inverter')).not.toContain('multi-both')
  })

  it('offers an inverter-kind item that holds nothing yet to a charger row, and a charger item the inverter', () => {
    expect(ids('charger')).toContain('inverter-only')
    expect(ids('inverter')).toContain('charger')
  })

  it('keeps the kind gates for an item that holds a source of its own', () => {
    for (const row of ['engine', 'battery', 'alternator', 'solar', 'tank', 'generator'] as const) {
      expect(ids(row)).not.toContain('multi')
      expect(ids(row)).not.toContain('other-held')
    }
    expect(ids('inverter')).not.toContain('bank')
    expect(ids('inverter')).not.toContain('other-held')
  })

  it('offers a switch row a generator item without the relay, and only a generator item', () => {
    const switchIds = ids('switch')
    expect(switchIds).toContain('gen')
    expect(switchIds).not.toContain('gen-relay')
    for (const excluded of ['multi', 'bank', 'charger', 'heater', 'vessel']) expect(switchIds).not.toContain(excluded)
  })
})

describe('candidateLabels', () => {
  it('tells two items with one name apart by location, then serial', () => {
    const a = item({ id: 'a', name: 'Cummins QSB 6.7', serial: '1001', zone_name: 'Engine room' })
    const b = item({ id: 'b', name: 'Cummins QSB 6.7', serial: '1002', zone_name: 'Engine room' })
    const labels = candidateLabels([a, b])
    expect(labels.get('a')).toBe('Cummins QSB 6.7 · Engine room · serial 1001')
    expect(labels.get('b')).toBe('Cummins QSB 6.7 · Engine room · serial 1002')
  })

  it('numbers items that have nothing to tell them apart', () => {
    const labels = candidateLabels([item({ id: 'a', name: 'Cummins' }), item({ id: 'b', name: 'Cummins' })])
    expect(labels.get('a')).toBe('Cummins (1 of 2)')
    expect(labels.get('b')).toBe('Cummins (2 of 2)')
  })

  it('leaves a name that is alone as it is', () => {
    expect(candidateLabels([item({ id: 'a', name: 'Port engine' })]).get('a')).toBe('Port engine')
  })
})
