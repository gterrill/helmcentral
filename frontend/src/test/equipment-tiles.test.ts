import { describe, expect, it } from 'vitest'

import type { EngineClusterConfig, GaugeGroupWidgetConfig, LampStripWidgetConfig } from '@/lib/dashboard-widgets'
import type { EngineProfile } from '@/lib/engine-profiles'
import {
  bandsToProfileZones,
  effectiveScale,
  planTileZones,
  resolveCluster,
  resolveGaugeGroup,
  resolveLamps,
  withGaugeZones,
  type EquipmentTileContext,
  type TileItem,
} from '@/lib/equipment-tiles'
import { convertBetweenUnits } from '@/lib/quantities'

const yanmar: EngineProfile = {
  id: 'yanmar-4jh', name: 'Yanmar 4JH', kind: 'engine',
  gauges: [
    {
      path_suffix: 'oilPressure', label: 'Oil Press', display: 'radial', quantity: 'pressure', unit: 'psi', min: 0, max: 100,
      zones: [
        { direction: 'below', threshold: 15, state: 'alarm' },
        { direction: 'above', threshold: 40, state: 'normal' },
        { direction: 'above', threshold: null, state: 'warn' },
      ],
    },
  ],
}

const item = (over: Partial<TileItem> = {}): TileItem => ({
  id: 'eng-port', name: 'Port engine', sources: { engine: 'propulsion.port' }, profile_id: 'yanmar-4jh', ...over,
})

const ctx = (items: TileItem[], over: Partial<EquipmentTileContext> = {}): EquipmentTileContext => ({
  items, profiles: [yanmar], reporting: null, ...over,
})

const slot = (suffix: string, extra = {}) => ({ path: '', suffix, label: suffix, display: 'numeric' as const, quantity: 'raw', unit: 'raw', ...extra })

const cluster: EngineClusterConfig = {
  equipmentId: 'eng-port',
  title: '',
  ring: slot('revolutions'),
  centre: slot('runTime'),
  corners: [{ label: 'Oil', rows: [slot('oilPressure', { min: 0, max: 100 })] }],
  fuel: { side: 'left', bars: [{ tankId: 'tank-5', label: 'Fwd' }, { label: 'Aft' }] },
}

describe('resolveCluster', () => {
  const tank = item({ id: 'tank-5', name: 'Port forward fuel', sources: { tank: 'tanks.fuel.5' }, profile_id: '' })

  it('builds every path from the item source and the slot suffix', () => {
    const r = resolveCluster(cluster, ctx([item(), tank]))
    if (!r.ok) throw new Error('expected a resolved cluster')
    expect(r.config.ring.path).toBe('propulsion.port.revolutions')
    expect(r.config.corners[0].rows[0].path).toBe('propulsion.port.oilPressure')
    expect(r.config.title).toBe('Port engine')
  })

  it('takes zones from the profile and drops slot thresholds that are not set', () => {
    const r = resolveCluster(cluster, ctx([item(), tank]))
    if (!r.ok) throw new Error('expected a resolved cluster')
    expect(r.config.corners[0].rows[0].zones).toEqual([
      { from: 0, to: 15, state: 'alarm' },
      { from: 40, to: 100, state: 'normal' },
    ])
    expect(r.config.ring.zones).toBeUndefined()
  })

  it('follows the profile live: a different profile gives different zones', () => {
    const edited: EngineProfile = { ...yanmar, gauges: [{ ...yanmar.gauges![0], zones: [{ direction: 'below', threshold: 25, state: 'warn' }] }] }
    const r = resolveCluster(cluster, ctx([item(), tank], { profiles: [edited] }))
    if (!r.ok) throw new Error('expected a resolved cluster')
    expect(r.config.corners[0].rows[0].zones).toEqual([{ from: 0, to: 25, state: 'warn' }])
  })

  it('moves to another source when the item is mapped elsewhere', () => {
    const r = resolveCluster(cluster, ctx([item({ sources: { engine: 'propulsion.0' } }), tank]))
    if (!r.ok) throw new Error('expected a resolved cluster')
    expect(r.config.ring.path).toBe('propulsion.0.revolutions')
  })

  it('keeps an explicit title over the item name', () => {
    const r = resolveCluster({ ...cluster, title: 'Starboard' }, ctx([item(), tank]))
    expect(r.ok && r.config.title).toBe('Starboard')
  })

  it('resolves fuel bars to the tank item source, and leaves an unpicked bar without a path', () => {
    const r = resolveCluster(cluster, ctx([item(), tank]))
    if (!r.ok || !r.config.fuel) throw new Error('expected a rail')
    expect(r.config.fuel.bars[0].level).toMatchObject({ path: 'tanks.fuel.5.currentLevel', quantity: 'ratio', unit: 'percent', label: 'Fwd' })
    expect(r.config.fuel.bars[0].capacity).toMatchObject({ path: 'tanks.fuel.5.capacity', quantity: 'volume', unit: 'L' })
    expect(r.config.fuel.bars[1].level.path).toBe('')
  })

  it('asks for equipment when none is picked', () => {
    expect(resolveCluster({ ...cluster, equipmentId: undefined }, ctx([item()]))).toEqual({ ok: false, problem: { kind: 'pick' } })
  })

  it('says so when the item has been deleted', () => {
    expect(resolveCluster(cluster, ctx([]))).toEqual({ ok: false, problem: { kind: 'missing' } })
  })

  it('says Not mapped for an item with no source, with the item to link to', () => {
    const r = resolveCluster(cluster, ctx([item({ sources: {} })]))
    expect(r.ok).toBe(false)
    expect(!r.ok && r.problem.kind).toBe('not-mapped')
    expect(!r.ok && 'item' in r.problem && r.problem.item.id).toBe('eng-port')
  })

  it('says Not reporting when discovery does not list the source', () => {
    const r = resolveCluster(cluster, ctx([item()], { reporting: new Set(['propulsion.starboard']) }))
    expect(!r.ok && r.problem.kind).toBe('not-reporting')
  })

  it('shows an engine that is off rather than calling it silent', () => {
    const r = resolveCluster(cluster, ctx([item(), tank], { reporting: new Set() }), [], { id: 'port', state: 'off' })
    expect(r.ok).toBe(true)
  })

  it('still says Not reporting when the status is another engine\'s', () => {
    const r = resolveCluster(cluster, ctx([item(), tank], { reporting: new Set() }), [], { id: 'starboard', state: 'off' })
    expect(!r.ok && r.problem.kind).toBe('not-reporting')
  })

  it('still says Not reporting with no status at all', () => {
    const r = resolveCluster(cluster, ctx([item(), tank], { reporting: new Set() }), [], undefined)
    expect(!r.ok && r.problem.kind).toBe('not-reporting')
  })

  it('a status does not rescue a non-engine item (it has no engine id)', () => {
    const sensor = item({ sources: { alternator: 'propulsion.port' } })
    const r = resolveCluster(cluster, ctx([sensor, tank], { reporting: new Set() }), [], { id: 'port', state: 'off' })
    expect(!r.ok && r.problem.kind).toBe('not-reporting')
  })

  it('does not claim silence before discovery has answered', () => {
    expect(resolveCluster(cluster, ctx([item(), tank], { reporting: null })).ok).toBe(true)
  })
})

describe('resolveGaugeGroup', () => {
  const group: GaugeGroupWidgetConfig = {
    equipmentKind: 'engine', equipmentId: 'eng-port', title: '',
    gauges: [slot('oilPressure', { min: 0, max: 100 })],
  }
  it('resolves paths and zones like a cluster', () => {
    const r = resolveGaugeGroup(group, ctx([item()]))
    if (!r.ok) throw new Error('expected resolved')
    expect(r.config.gauges[0].path).toBe('propulsion.port.oilPressure')
    expect(r.config.gauges[0].zones).toHaveLength(2)
    expect(r.config.title).toBe('Port engine')
  })
  it('asks for equipment when none is picked', () => {
    expect(resolveGaugeGroup({ ...group, equipmentId: undefined }, ctx([item()])).ok).toBe(false)
  })
})

describe('resolveLamps', () => {
  const strip: LampStripWidgetConfig = {
    title: 'Indicators',
    lamps: [
      { path: '', equipmentId: 'eng-port', suffix: 'revolutions', label: 'Port' },
      { path: '', equipmentId: 'gone', suffix: 'revolutions', label: 'Gone' },
      { path: 'electrical.switches.bilge', label: 'Bilge' },
    ],
  }
  it('fills equipment lamps and leaves path lamps alone', () => {
    const r = resolveLamps(strip, ctx([item()]))
    expect(r.lamps.map((l) => l.path)).toEqual(['propulsion.port.revolutions', '', 'electrical.switches.bilge'])
  })
})

describe('a slot or lamp that names a source group', () => {
  const gen = item({ id: 'gen', name: 'Genset', sources: { generator: 'electrical.generator.0', ac: 'electrical.ac.0' }, profile_id: 'yanmar-4jh' })
  const oilOnAc = slot('oilPressure', { sourceGroup: 'ac', min: 0, max: 100 })

  it('reads that source, and the own source without one', () => {
    const r = resolveGaugeGroup({ equipmentKind: 'generator', equipmentId: 'gen', title: '', gauges: [oilOnAc, slot('oilPressure')] }, ctx([gen]))
    if (!r.ok) throw new Error('expected resolved')
    expect(r.config.gauges.map((g) => g.path)).toEqual(['electrical.ac.0.oilPressure', 'electrical.generator.0.oilPressure'])
  })
  it('takes no profile zones on another source, and keeps the slot\'s own', () => {
    const held = [{ from: 0, to: 10, state: 'alarm' as const }]
    const r = resolveGaugeGroup({ equipmentKind: 'generator', equipmentId: 'gen', title: '', gauges: [{ ...oilOnAc, zones: held }, slot('oilPressure')] }, ctx([gen]))
    if (!r.ok) throw new Error('expected resolved')
    expect(r.config.gauges[0].zones).toEqual(held)
    expect(r.config.gauges[1].zones).toHaveLength(2)
  })
  it('gives a group the item does not hold no path, never the own source', () => {
    const r = resolveGaugeGroup({ equipmentKind: 'generator', equipmentId: 'gen', title: '', gauges: [slot('state', { sourceGroup: 'temperature' })] }, ctx([gen]))
    if (!r.ok) throw new Error('expected resolved')
    expect(r.config.gauges[0].path).toBe('')
  })
  it('does the same for a lamp, and leaves its heading alone', () => {
    const strip: LampStripWidgetConfig = { title: 'Gen', lamps: [
      { path: '', equipmentId: 'gen', suffix: 'phase.A.realPower', sourceGroup: 'ac', label: 'AC', group: 'Generator' },
      { path: '', equipmentId: 'gen', suffix: 'state', sourceGroup: 'temperature', label: 'T' },
    ] }
    const r = resolveLamps(strip, ctx([gen]))
    expect(r.lamps.map((l) => l.path)).toEqual(['electrical.ac.0.phase.A.realPower', ''])
    expect(r.lamps[0].group).toBe('Generator')
  })
  it('treats a group naming the item\'s own group as no group', () => {
    const r = resolveGaugeGroup({ equipmentKind: 'generator', equipmentId: 'gen', title: '', gauges: [slot('oilPressure', { sourceGroup: 'generator', min: 0, max: 100 })] }, ctx([gen]))
    if (!r.ok) throw new Error('expected resolved')
    expect(r.config.gauges[0].path).toBe('electrical.generator.0.oilPressure')
    expect(r.config.gauges[0].zones).toHaveLength(2)
    const l = resolveLamps({ title: 'G', lamps: [{ path: '', equipmentId: 'gen', suffix: 'state', sourceGroup: 'generator', label: 'G' }] }, ctx([gen]))
    expect(l.lamps[0].path).toBe('electrical.generator.0.state')
  })
  it('keeps a slot on another source out of the profile zone plan', () => {
    const held = [{ from: 0, to: 10, state: 'alarm' as const }]
    const plan = planTileZones(yanmar, [{ ...oilOnAc, quantity: 'pressure', unit: 'psi', zones: held }])
    expect(plan.moves).toEqual([])
    expect(plan.conflicts).toEqual([])
    expect(plan.stays).toHaveLength(1)
  })
})

describe('profile zone editing', () => {
  it('stores a band the way a profile holds it, and refuses a mid-scale band', () => {
    expect(bandsToProfileZones([
      { from: 0, to: 15, state: 'alarm' },
      { from: 90, to: 100, state: 'warn' },
      { from: 40, to: 60, state: 'warn' },
    ], 0, 100)).toEqual([
      { direction: 'below', threshold: 15, state: 'alarm' },
      { direction: 'above', threshold: 90, state: 'warn' },
    ])
  })

  it('replaces the edited gauge zones and keeps manufacturer slots', () => {
    const next = withGaugeZones(yanmar, 'oilPressure', [{ from: 0, to: 20, state: 'warn' }], 0, 100)
    expect(next.gauges![0].zones).toEqual([
      { direction: 'above', threshold: null, state: 'warn' },
      { direction: 'below', threshold: 20, state: 'warn' },
    ])
  })
})

describe('the scale and unit of an equipment slot', () => {
  const bar: EngineProfile = {
    id: 'bar-engine', name: 'Bar engine', kind: 'engine',
    gauges: [{
      path_suffix: 'oilPressure', label: 'Oil Press', display: 'radial', quantity: 'pressure', unit: 'bar', min: 0, max: 10,
      zones: [{ direction: 'above', threshold: 8, state: 'alarm' }],
    }],
  }
  const tile: EngineClusterConfig = {
    equipmentId: 'eng-port', title: '',
    ring: slot('oilPressure', { quantity: 'pressure', unit: 'psi' }),
    centre: slot('runTime'),
    corners: [],
  }

  it('carries the profile scale its zones were anchored to when the slot sets none', () => {
    const r = resolveCluster(tile, ctx([item({ profile_id: 'bar-engine' })], { profiles: [bar] }))
    if (!r.ok) throw new Error('expected resolved')
    expect(r.config.ring).toMatchObject({ min: 0, max: 10 })
    expect(r.config.ring.zones).toEqual([{ from: 8, to: 10, state: 'alarm' }])
  })

  it('takes the quantity and unit from the profile gauge, because its thresholds are in that unit', () => {
    const r = resolveCluster(tile, ctx([item({ profile_id: 'bar-engine' })], { profiles: [bar] }))
    if (!r.ok) throw new Error('expected resolved')
    expect(r.config.ring).toMatchObject({ quantity: 'pressure', unit: 'bar' })
  })

  it('keeps the slot own quantity and unit for a reading the profile does not have', () => {
    const r = resolveCluster(tile, ctx([item({ profile_id: 'bar-engine' })], { profiles: [bar] }))
    if (!r.ok) throw new Error('expected resolved')
    expect(r.config.centre).toMatchObject({ quantity: 'raw', unit: 'raw' })
  })

  it('has one rule for the scale: the slot, else the gauge, else 0 to 100', () => {
    expect(effectiveScale(2, 4, { min: 0, max: 10 })).toEqual({ min: 2, max: 4 })
    expect(effectiveScale(undefined, undefined, { min: 1, max: 10 })).toEqual({ min: 1, max: 10 })
    expect(effectiveScale(undefined, undefined, undefined)).toEqual({ min: 0, max: 100 })
  })
})

describe('fuel bar zones', () => {
  const tank = item({ id: 'tank-5', name: 'Port forward fuel', sources: { tank: 'tanks.fuel.5' }, profile_id: '' })
  const config = { ...cluster, fuel: { side: 'left' as const, bars: [{ tankId: 'tank-5', label: 'Fwd' }] } }
  const levels = [{
    id: 'fuel.5', label: 'Port forward fuel', category: 'fuel', kind: 'fuel' as const, level_percent: 50,
    warn_percent: 25, alarm_percent: 12, alarms_off: false,
    filling: false, seconds_to_full: null,
  }]

  it("come from the tank's resolved levels, one set for the colours and the alarms", () => {
    const r = resolveCluster(config, ctx([item(), tank]), levels)
    if (!r.ok || !r.config.fuel) throw new Error('expected a rail')
    expect(r.config.fuel.bars[0].level.zones).toEqual([
      { from: 0, to: 12, state: 'alarm' },
      { from: 12, to: 25, state: 'warn' },
    ])
  })

  it('are absent until the tank has reported its levels', () => {
    const r = resolveCluster(config, ctx([item(), tank]), [])
    if (!r.ok || !r.config.fuel) throw new Error('expected a rail')
    expect(r.config.fuel.bars[0].level.zones).toBeUndefined()
  })
})

describe('zones a converted tile still holds', () => {
  const heldOil = slot('oilPressure', {
    label: 'Oil', quantity: 'pressure', unit: 'psi', min: 0, max: 100, zones: [{ from: 0, to: 14.5038, state: 'alarm' }],
  })
  const bare: EngineProfile = {
    id: 'bare', name: 'Bare', kind: 'engine',
    gauges: [{ path_suffix: 'oilPressure', label: 'Oil', display: 'radial', quantity: 'pressure', unit: 'bar', min: 0, max: 10 }],
  }
  const withOwn: EngineProfile = {
    id: 'own', name: 'Own', kind: 'engine',
    gauges: [{ path_suffix: 'oilPressure', label: 'Oil', display: 'radial', quantity: 'pressure', unit: 'bar', min: 0, max: 10,
      zones: [{ direction: 'below', threshold: 2, state: 'warn' }] }],
  }

  it('applies in force, in the tile unit, while the profile has no zones for the reading', () => {
    const r = resolveCluster({ ...cluster, corners: [{ label: 'Oil', rows: [heldOil] }] }, ctx([item({ profile_id: 'bare' })], { profiles: [bare] }))
    if (!r.ok) throw new Error('expected resolved')
    const row = r.config.corners[0].rows[0]
    expect(row.zones).toEqual([{ from: 0, to: 14.5038, state: 'alarm' }])
    expect(row.unit).toBe('psi')
  })

  it('gives way to the profile zones when it has its own', () => {
    const r = resolveCluster({ ...cluster, corners: [{ label: 'Oil', rows: [heldOil] }] }, ctx([item({ profile_id: 'own' })], { profiles: [withOwn] }))
    if (!r.ok) throw new Error('expected resolved')
    expect(r.config.corners[0].rows[0]).toMatchObject({ unit: 'bar', zones: [{ from: 0, to: 2, state: 'warn' }] })
  })

  it('moves onto a profile gauge that has none, converted to the profile unit', () => {
    const plan = planTileZones(bare, [heldOil])
    expect(plan.moves).toHaveLength(1)
    expect(plan.moves[0].bands[0].to).toBeCloseTo(1, 2)
    expect(plan.moves[0]).toMatchObject({ suffix: 'oilPressure', min: 0 })
    expect(plan.moves[0].max).toBeCloseTo(6.89, 1)
    expect(plan.conflicts).toEqual([])
  })

  it('is a conflict, to be chosen, where the profile has its own', () => {
    const plan = planTileZones(withOwn, [heldOil])
    expect(plan.moves).toEqual([])
    expect(plan.conflicts).toHaveLength(1)
    expect(plan.conflicts[0].profileText).toBe('below 2 bar, warn')
    expect(plan.conflicts[0].tileText).toMatch(/^below 1\.0\d* bar, alarm$/)
  })

  it('stays on the tile when a unit is not one the quantity knows, never converted by guess', () => {
    expect(convertBetweenUnits(1, 'pressure', 'furlongs', 'bar')).toBeNull()
    expect(convertBetweenUnits(1, 'pressure', 'psi', 'furlongs')).toBeNull()
    expect(convertBetweenUnits(1, 'nonsense', 'psi', 'bar')).toBeNull()
    expect(convertBetweenUnits(14.5038, 'pressure', 'psi', 'bar')).toBeCloseTo(1, 2)
    const plan = planTileZones(bare, [{ ...heldOil, unit: 'furlongs' }])
    expect(plan.moves).toEqual([])
    expect(plan.conflicts).toEqual([])
    expect(plan.stays).toEqual([{ index: 0, label: 'Oil' }])
  })

  it('stays on the tile when there is no profile, or no gauge for the reading', () => {
    expect(planTileZones(undefined, [heldOil]).stays).toEqual([{ index: 0, label: 'Oil' }])
    expect(planTileZones(bare, [{ ...heldOil, suffix: 'exhaust' }]).stays).toEqual([{ index: 0, label: 'Oil' }])
  })
})

describe('resolveCluster: the arcs and footer of Engine Cluster v2', () => {
  const alternatorProfile: EngineProfile = {
    id: 'alt-prof', name: 'Alternator', kind: 'alternator',
    gauges: [{
      path_suffix: 'current', label: 'Amps', display: 'numeric', quantity: 'current', unit: 'A', min: 0, max: 200,
      zones: [{ direction: 'above', threshold: 150, state: 'warn' }],
    }],
  }
  const alt = item({ id: 'alt-2', name: 'Port alternator', sources: { alternator: 'electrical.alternator.2' }, profile_id: 'alt-prof' })
  const batt = item({ id: 'batt', name: 'Port start battery', sources: { battery: 'electrical.batteries.292' }, profile_id: '' })
  const withFooter: EngineClusterConfig = {
    ...cluster,
    fuel: undefined,
    arcs: { left: slot('temperature') },
    footer: {
      alternatorId: 'alt-2',
      transPressure: slot('transmission.oilPressure'),
      altAmps: slot('current'),
      battery: slot('voltage', { equipmentId: 'batt', quantity: 'potential', unit: 'V' }),
      egt: slot('exhaustTemperature', { equipmentId: 'gone' }),
    },
  }
  const c = ctx([item(), alt, batt], { profiles: [yanmar, alternatorProfile] })

  it('reads the arcs and the transmission from the cluster\'s engine', () => {
    const r = resolveCluster(withFooter, c)
    if (!r.ok) throw new Error('expected a resolved cluster')
    expect(r.config.arcs?.left?.path).toBe('propulsion.port.temperature')
    expect(r.config.arcs?.right).toBeUndefined()
    expect(r.config.footer?.transPressure?.path).toBe('propulsion.port.transmission.oilPressure')
  })

  it('reads a footer slot that names its own item from that item\'s source', () => {
    const r = resolveCluster(withFooter, c)
    if (!r.ok) throw new Error('expected a resolved cluster')
    expect(r.config.footer?.battery?.path).toBe('electrical.batteries.292.voltage')
    expect(r.config.footer?.altAmps?.path).toBe('electrical.alternator.2.current')
  })

  it('takes the zones and unit from that item\'s profile, not the engine\'s', () => {
    const r = resolveCluster(withFooter, c)
    if (!r.ok) throw new Error('expected a resolved cluster')
    expect(r.config.footer?.altAmps?.zones).toEqual([{ from: 150, to: 200, state: 'warn' }])
    expect(r.config.footer?.altAmps?.unit).toBe('A')
  })

  it('a footer slot\'s zones sit on its own item\'s profile scale, whatever scale the slot once carried', () => {
    const twelveVolt: EngineProfile = {
      id: 'batt-12', name: '12 V battery', kind: 'battery',
      gauges: [{
        path_suffix: 'voltage', label: 'Voltage', display: 'numeric', quantity: 'potential', unit: 'V', min: 10, max: 15,
        zones: [{ direction: 'below', threshold: 12, state: 'warn' }],
      }],
    }
    const start = item({ id: 'batt', name: 'Start battery', sources: { battery: 'electrical.batteries.292' }, profile_id: 'batt-12' })
    const seeded: EngineClusterConfig = {
      ...cluster, fuel: undefined,
      footer: { battery: slot('voltage', { equipmentId: 'batt', min: 20, max: 30 }) },
    }
    const r = resolveCluster(seeded, ctx([item(), start], { profiles: [yanmar, twelveVolt] }))
    if (!r.ok) throw new Error('expected a resolved cluster')
    expect(r.config.footer?.battery?.zones).toEqual([{ from: 10, to: 12, state: 'warn' }])
    expect(r.config.footer?.battery?.min).toBe(10)
    expect(r.config.footer?.battery?.max).toBe(15)
  })

  it('a slot whose own item is gone reads as no data and never falls back to the engine', () => {
    const r = resolveCluster(withFooter, c)
    if (!r.ok) throw new Error('expected a resolved cluster')
    expect(r.config.footer?.egt?.path).toBe('')
  })

  it('a slot whose own item is not mapped reads as no data too', () => {
    const r = resolveCluster(withFooter, ctx([item(), { ...batt, sources: {} }, alt], { profiles: [yanmar, alternatorProfile] }))
    if (!r.ok) throw new Error('expected a resolved cluster')
    expect(r.config.footer?.battery?.path).toBe('')
  })

  describe('the alternator rows read the footer\'s alternator', () => {
    const rows = { altAmps: slot('current'), altWatts: slot('power') }
    const resolveWith = (footer: EngineClusterConfig['footer'], items = [item(), alt, batt]) => {
      const r = resolveCluster({ ...cluster, fuel: undefined, footer }, ctx(items, { profiles: [yanmar, alternatorProfile] }))
      if (!r.ok) throw new Error('expected a resolved cluster')
      return r.config.footer
    }

    it('ignores an equipment id an old card kept on the row', () => {
      const footer = resolveWith({ alternatorId: 'alt-2', altAmps: slot('current', { equipmentId: 'batt' }) })
      expect(footer?.altAmps?.path).toBe('electrical.alternator.2.current')
    })

    it('reads no data when the alternator was never chosen, and never falls back to the engine', () => {
      const footer = resolveWith({ ...rows })
      expect(footer?.altAmps?.path).toBe('')
      expect(footer?.altWatts?.path).toBe('')
    })

    it('reads no data when the alternator was cleared', () => {
      const footer = resolveWith({ alternatorId: '', ...rows })
      expect(footer?.altAmps?.path).toBe('')
      expect(footer?.altAmps?.zones).toBeUndefined()
    })

    it('reads no data when the alternator item is gone or not mapped', () => {
      expect(resolveWith({ alternatorId: 'deleted', ...rows })?.altAmps?.path).toBe('')
      expect(resolveWith({ alternatorId: 'alt-2', ...rows }, [item(), { ...alt, sources: {} }])?.altAmps?.path).toBe('')
    })

    it('takes zones from the alternator\'s profile', () => {
      const footer = resolveWith({ alternatorId: 'alt-2', ...rows })
      expect(footer?.altAmps?.zones).toEqual([{ from: 150, to: 200, state: 'warn' }])
    })
  })
})

describe('a MultiPlus of kind inverter holding a charger and an inverter', () => {
  const multiProfile: EngineProfile = {
    id: 'multi', name: 'MultiPlus', kind: 'inverter',
    gauges: [{ path_suffix: 'current', label: 'Current', display: 'radial', quantity: 'current', unit: 'A', min: 0, max: 100, zones: [{ direction: 'above', threshold: 80, state: 'warn' }] }],
  }
  const multi = item({ id: 'multi', name: 'MultiPlus', kind: 'inverter', sources: { charger: 'electrical.chargers.276', inverter: 'electrical.inverters.276' }, profile_id: 'multi' })

  it('reads the inverter for a slot with no group, with the profile zones on its path', () => {
    const r = resolveGaugeGroup({ equipmentKind: 'inverter', equipmentId: 'multi', title: '', gauges: [slot('current', { min: 0, max: 100 })] }, ctx([multi], { profiles: [multiProfile] }))
    if (!r.ok) throw new Error('expected resolved')
    expect(r.config.gauges[0].path).toBe('electrical.inverters.276.current')
    expect(r.config.gauges[0].zones).toBeDefined()
  })

  it('reads the charger when the slot names that group, and adding a charger leaves the inverter own', () => {
    const r = resolveGaugeGroup({ equipmentKind: 'inverter', equipmentId: 'multi', title: '', gauges: [slot('current', { sourceGroup: 'charger' })] }, ctx([multi], { profiles: [multiProfile] }))
    if (!r.ok) throw new Error('expected resolved')
    expect(r.config.gauges[0].path).toBe('electrical.chargers.276.current')
  })
})
