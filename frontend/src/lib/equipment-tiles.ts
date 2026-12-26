import type { EngineStatus } from '@/hooks/use-gauge-values'
import type { EquipmentItem } from '@/hooks/use-inventory'
import type { TankLevel } from '@/hooks/use-tanks-state'
import type { EngineProfile, EngineProfileGauge, EngineProfileZone } from '@/lib/engine-profiles'
import { isOtherSource, itemSource, ownSource, sourceFor } from '@/lib/equipment-sources'
import { convertBetweenUnits } from '@/lib/quantities'
import { fuelBarZones } from '@/lib/tank-levels'
import {
  CLUSTER_FOOTER_SLOTS,
  isClusterAlternatorSlot,
  type EngineClusterConfig,
  type GaugeGroupWidgetConfig,
  type GaugeWidgetConfig,
  type GaugeZone,
  type LampStripWidgetConfig,
  type ResolvedClusterConfig,
} from '@/lib/dashboard-widgets'

/**
 * How a tile that shows a piece of equipment finds its readings (ADR 0187,
 * phase 2). The tile stores the item's id and a suffix per reading. The path is
 * the item's SignalK source plus the suffix, and the zones are the ones on the
 * gauge of the item's profile with the same suffix, so the tile, the alarms
 * raised from its zones and the profile can never disagree.
 *
 * Mirrors backend/dashboard_equipment.go; the backend does the same walk for
 * the alarms and for which paths to stream.
 */

/** The part of an equipment item a tile needs. */
export type TileItem = Pick<EquipmentItem, 'id' | 'name' | 'sources' | 'profile_id'> &
  Partial<Pick<EquipmentItem, 'kind' | 'system' | 'status' | 'quantity' | 'required_quantity' | 'part_number' | 'serial' | 'zone_name' | 'bin_code' | 'location_detail'>>

export interface EquipmentTileContext {
  items: readonly TileItem[]
  profiles: readonly EngineProfile[]
  /**
   * Sources the boat is reporting now (Discovery). Null while that is not known
   * (loading, or the request failed): the tile then shows its readings rather
   * than claiming the item is silent.
   */
  reporting: ReadonlySet<string> | null
  /**
   * Whether the equipment list has answered, with items or none, or failed. Absent,
   * a caller that builds a context by hand is taken to have loaded when it has items.
   */
  loaded?: boolean
  /** The equipment list could not be read, so a missing item is not a removed one. */
  itemsFailed?: boolean
  /** The profiles have not answered yet. */
  profilesLoading?: boolean
  /** The profiles couldn't be read, so none being listed says nothing about an item. */
  profilesFailed?: boolean
}



/** Why a tile cannot show its readings. `item` is set when the item exists. */
export type TileProblem =
  | { kind: 'pick' }
  | { kind: 'missing' }
  | { kind: 'not-mapped'; item: TileItem }
  | { kind: 'not-reporting'; item: TileItem }

export type Resolved<T> = { ok: true; config: T; item: TileItem } | { ok: false; problem: TileProblem }

const EMPTY_PROBLEM: TileProblem = { kind: 'pick' }

export function findItem(ctx: EquipmentTileContext, id: string | undefined): TileItem | undefined {
  return id ? ctx.items.find((item) => item.id === id) : undefined
}

/** `propulsion.port` -> `port`; the instance id of an engine source. */
function engineInstance(source: string): string {
  return source.split('.').slice(1).join('.')
}

/**
 * The engine an item is, by instance id, or null when it is not an engine.
 * An engine whose state the server knows is not silent while it is off.
 */
export function engineIdOf(item: TileItem | undefined): string | null {
  const source = item ? itemSource(item, 'engine') : ''
  return source !== '' ? engineInstance(source) : null
}

/** `propulsion.<id>.*` -> id, or null: the engine a cluster's readings come from. */
export function propulsionId(path: string): string | null {
  const match = /^propulsion\.([^.]+)\./.exec(path)
  return match ? match[1] : null
}

/** The problem with an item, or null when its readings can be shown. */
function itemProblem(ctx: EquipmentTileContext, item: TileItem, itemEngine: EngineStatus | undefined): TileProblem | null {
  const source = ownSource(item)?.source ?? ''
  if (source === '') return { kind: 'not-mapped', item }
  if (ctx.reporting !== null && !ctx.reporting.has(source)) {
    // Known only by a status for this item's own engine.
    const id = engineIdOf(item)
    const known = id !== null && itemEngine?.id === id
    if (!known) return { kind: 'not-reporting', item }
  }
  return null
}

export function profileOf(ctx: EquipmentTileContext, item: TileItem): EngineProfile | undefined {
  return item.profile_id ? ctx.profiles.find((p) => p.id === item.profile_id) : undefined
}

/** Whether a profile gauge holds any zone with a threshold. A zone with none is a blank the manufacturer leaves. */
export function gaugeHasZones(gauge: EngineProfileGauge | undefined): boolean {
  return (gauge?.zones ?? []).some((z) => z.threshold !== null && z.threshold !== undefined)
}

export function profileGaugeFor(profile: EngineProfile | undefined, suffix: string): EngineProfileGauge | undefined {
  return profile?.gauges?.find((g) => g.path_suffix === suffix)
}

/** A profile zone as the from/to band a tile draws, anchored to the scale. A zone with no threshold is a slot, never a band. */
function toBand(zone: EngineProfileZone, min: number, max: number): GaugeZone | null {
  if (zone.threshold === null || zone.threshold === undefined) return null
  return zone.direction === 'below'
    ? { from: min, to: zone.threshold, state: zone.state }
    : { from: zone.threshold, to: max, state: zone.state }
}

/** The bands of a profile gauge on a given scale. */
export function profileBands(gauge: EngineProfileGauge, min: number, max: number): GaugeZone[] {
  return (gauge.zones ?? []).map((z) => toBand(z, min, max)).filter((z): z is GaugeZone => z !== null)
}

/**
 * The scale a slot's zones are anchored to: the slot's own minimum and maximum
 * when it sets them, else the profile gauge's, else 0 to 100. The one place that
 * rule lives (backend: gaugeScale in dashboard_equipment.go).
 */
export function effectiveScale(
  slotMin: number | undefined,
  slotMax: number | undefined,
  gauge: { min?: number; max?: number } | undefined,
): { min: number; max: number } {
  return { min: slotMin ?? gauge?.min ?? 0, max: slotMax ?? gauge?.max ?? 100 }
}

/**
 * One slot with its path and the profile's zones filled in. When the profile has
 * a gauge for the reading, the quantity and unit are the profile's, because its
 * thresholds are in that unit, and the slot carries the scale its zones were
 * anchored to.
 */
export function resolveSlot(item: TileItem, profile: EngineProfile | undefined, slot: GaugeWidgetConfig): GaugeWidgetConfig {
  const suffix = (slot.suffix ?? '').trim()
  const { suffix: _suffix, zones: _zones, ...rest } = slot
  // A slot on another of the item's sources reads that one, or nothing when the
  // item holds none there. Profile gauges are keyed to the own source, so such a
  // slot never takes one.
  const source = sourceFor(item, slot.sourceGroup)
  void _suffix
  void _zones
  if (suffix === '' || source === '') return { ...rest, path: '' }
  const gauge = isOtherSource(item, slot.sourceGroup) ? undefined : profileGaugeFor(profile, suffix)
  // The profile's zones win whenever it has any. A slot that still holds zones
  // of its own, with none on the profile to hold them, keeps them and its own
  // unit and scale.
  if (!gauge || ((slot.zones?.length ?? 0) > 0 && !gaugeHasZones(gauge))) {
    return { ...rest, ...(slot.zones && slot.zones.length > 0 ? { zones: slot.zones } : {}), path: `${source}.${suffix}` }
  }
  const { min, max } = effectiveScale(slot.min, slot.max, gauge)
  const zones = profileBands(gauge, min, max)
  return {
    ...rest,
    path: `${source}.${suffix}`,
    quantity: gauge.quantity,
    unit: gauge.unit,
    min,
    max,
    ...(zones.length > 0 ? { zones } : {}),
  }
}

/**
 * `tanks` are the Tanks feed's readings, which carry each tank's resolved
 * levels; the fuel bars colour from them.
 */
export function resolveCluster(
  config: EngineClusterConfig,
  ctx: EquipmentTileContext,
  tanks: TankLevel[] = [],
  itemEngine?: EngineStatus,
): Resolved<ResolvedClusterConfig> {
  if (!config.equipmentId) return { ok: false, problem: EMPTY_PROBLEM }
  const item = findItem(ctx, config.equipmentId)
  if (!item) return { ok: false, problem: { kind: 'missing' } }
  const problem = itemProblem(ctx, item, itemEngine)
  if (problem) return { ok: false, problem }

  const profile = profileOf(ctx, item)
  const slot = (s: GaugeWidgetConfig) => resolveSlot(item, profile, s)
  // A footer slot may read another item (the starter battery, the alternator,
  // the exhaust). One whose item is gone or unmapped has no path and reads as
  // no data; it does not fall back to the tile's engine.
  const ownedSlot = (s: GaugeWidgetConfig, ownId: string): GaugeWidgetConfig => {
    const own = findItem(ctx, ownId)
    if (!own || sourceFor(own, s.sourceGroup) === '') return { ...s, path: '', zones: undefined }
    // Its scale is its own item's profile gauge's, the one the alarm raised from
    // the same zones uses, so a scale the slot once carried cannot bend a band.
    return resolveSlot(own, profileOf(ctx, own), { ...s, min: undefined, max: undefined })
  }
  const slotOf = (s: GaugeWidgetConfig | undefined): GaugeWidgetConfig | undefined => {
    if (!s) return undefined
    return s.equipmentId ? ownedSlot(s, s.equipmentId) : slot(s)
  }
  // The alternator rows read the footer's one alternator, whatever equipment id
  // an old card kept on the row. With none chosen (never set, or cleared) they
  // read nothing, and never the engine.
  const alternatorId = config.footer?.alternatorId ?? ''
  const footer = config.footer && Object.fromEntries(
    CLUSTER_FOOTER_SLOTS.flatMap((key) => {
      const row = config.footer?.[key]
      const resolved = row && isClusterAlternatorSlot(key) ? ownedSlot(row, alternatorId) : slotOf(row)
      return resolved ? [[key, resolved]] : []
    }),
  )
  const fuel = config.fuel && {
    side: config.fuel.side,
    bars: config.fuel.bars.map((bar) => {
      const tank = findItem(ctx, bar.tankId)
      const source = tank ? itemSource(tank, 'tank') : ''
      const label = bar.label ?? ''
      // The bar's colours are the tank's own levels (ADR 0214), the numbers its
      // alarms use. Until the tank has reported them the bar has no bands.
      const levels = source ? tanks.find((t) => `tanks.${t.id}` === source) : undefined
      return {
        level: {
          path: source ? `${source}.currentLevel` : '', label, display: 'bar' as const, quantity: 'ratio', unit: 'percent', decimals: 0, min: 0, max: 100,
          ...(levels ? { zones: fuelBarZones(levels.kind, levels) } : {}),
        },
        capacity: { path: source ? `${source}.capacity` : '', label: '', display: 'numeric' as const, quantity: 'volume', unit: 'L', decimals: 0 },
      }
    }),
  }
  return {
    ok: true,
    item,
    config: {
      ...config,
      title: config.title.trim() || item.name,
      ring: slot(config.ring),
      centre: slot(config.centre),
      corners: config.corners.map((corner) => ({ ...corner, rows: corner.rows.map(slot) })),
      arcs: config.arcs && { left: slotOf(config.arcs.left), right: slotOf(config.arcs.right) },
      footer,
      fuel,
    },
  }
}

/** Whether a gauge group shows equipment (as opposed to a plain list of paths). */
export function isEquipmentGroup(config: GaugeGroupWidgetConfig): boolean {
  return (config.equipmentKind ?? '') !== ''
}

export function resolveGaugeGroup(config: GaugeGroupWidgetConfig, ctx: EquipmentTileContext, itemEngine?: EngineStatus): Resolved<GaugeGroupWidgetConfig> {
  if (!config.equipmentId) return { ok: false, problem: EMPTY_PROBLEM }
  const item = findItem(ctx, config.equipmentId)
  if (!item) return { ok: false, problem: { kind: 'missing' } }
  const problem = itemProblem(ctx, item, itemEngine)
  if (problem) return { ok: false, problem }
  const profile = profileOf(ctx, item)
  return {
    ok: true,
    item,
    config: { ...config, title: config.title.trim() || item.name, gauges: config.gauges.map((g) => resolveSlot(item, profile, g)) },
  }
}

/**
 * A strip with every equipment lamp's path filled in. A lamp whose item is
 * gone, unmapped or unpicked gets no path and reads as no data, so the strip
 * still draws the lamps that can be read.
 */
export function resolveLamps(config: LampStripWidgetConfig, ctx: EquipmentTileContext): LampStripWidgetConfig {
  return {
    ...config,
    lamps: config.lamps.map((lamp) => {
      if (!lamp.equipmentId) return lamp
      const item = findItem(ctx, lamp.equipmentId)
      const suffix = (lamp.suffix ?? '').trim()
      const source = item ? sourceFor(item, lamp.sourceGroup) : ''
      return { ...lamp, path: source !== '' && suffix !== '' ? `${source}.${suffix}` : '' }
    }),
  }
}

/** The text a tile shows for a problem. */
export function problemMessage(problem: TileProblem): string {
  switch (problem.kind) {
    case 'pick': return 'Pick equipment'
    case 'missing': return 'Equipment removed'
    case 'not-mapped': return 'Not mapped'
    case 'not-reporting': return 'Not reporting'
  }
}

/**
 * The names of the items that follow a profile, for the notice that says what
 * editing a profile's zones touches: "Applies to every tile and alarm using
 * Yanmar 4JH (Port engine, Starboard engine)".
 */
export function itemsUsingProfile(ctx: EquipmentTileContext, profileId: string): string[] {
  return ctx.items.filter((i) => i.profile_id === profileId).map((i) => i.name)
}

/**
 * Bands as a profile holds them: a direction and a threshold. A band touching
 * neither end of the scale has no such form, which the zone editor cannot
 * produce, so it is left out rather than guessed at.
 */
export function bandsToProfileZones(bands: readonly GaugeZone[], min: number, max: number): EngineProfileZone[] {
  const epsilon = (max - min) * 0.001
  const out: EngineProfileZone[] = []
  for (const band of bands) {
    if (band.from <= min + epsilon && band.to < max - epsilon) {
      out.push({ direction: 'below', threshold: band.to, state: band.state })
    } else if (band.to >= max - epsilon && band.from > min + epsilon) {
      out.push({ direction: 'above', threshold: band.from, state: band.state })
    }
  }
  return out
}

/**
 * The profile with the zones of one gauge replaced. Zones the manufacturer
 * defines without a published threshold (slots) are kept; they are not bands
 * the editor shows.
 */
export function withGaugeZones(
  profile: EngineProfile,
  suffix: string,
  bands: readonly GaugeZone[],
  min: number,
  max: number,
): EngineProfile {
  return {
    ...profile,
    gauges: (profile.gauges ?? []).map((gauge) => {
      if (gauge.path_suffix !== suffix) return gauge
      const slots = (gauge.zones ?? []).filter((z) => z.threshold === null || z.threshold === undefined)
      const zones = [...slots, ...bandsToProfileZones(bands, min, max)]
      return { ...gauge, min: gauge.min ?? min, max: gauge.max ?? max, zones }
    }),
  }
}

/** A reading whose zones the tile still holds, and what moving them to the profile would do. */
export interface TileZoneMove {
  /** The slot's position in the flat list passed to planTileZones. */
  index: number
  suffix: string
  label: string
  /** The tile's bands in the profile gauge's unit, on `min`..`max`. */
  bands: GaugeZone[]
  min: number
  max: number
}

/** A reading whose zones the tile holds and the profile also has, differently. */
export interface TileZoneConflict extends TileZoneMove {
  tileText: string
  profileText: string
}

/** A slot whose zones the tile keeps: its position in the flat list passed to planTileZones, and its name. */
export interface TileZoneHeld {
  index: number
  label: string
}

export interface TileZonePlan {
  /** Zones that go onto the profile because it has none for the reading. */
  moves: TileZoneMove[]
  /** Readings where the operator must choose which set to keep. */
  conflicts: TileZoneConflict[]
  /** Readings whose zones stay on the tile (no profile, or no gauge for it), by slot position and label. */
  stays: TileZoneHeld[]
}

function bandText(bands: readonly GaugeZone[], min: number, unit: string): string {
  if (bands.length === 0) return 'no zones'
  return bands
    .map((b) => {
      const label = b.state === 'normal' ? 'healthy' : b.state
      return b.from <= min ? `below ${b.to} ${unit}, ${label}` : `above ${b.from} ${unit}, ${label}`
    })
    .join('; ')
}

/**
 * What to do with the zones slots still hold (ADR 0187). A tile converted
 * before there was equipment, or a profile, keeps its zones on the tile and
 * they keep alarming. Once the item has a profile they belong there: moved when
 * the profile has none for the reading, offered as a choice when it has its
 * own, left in place when there is no profile or it lacks the gauge.
 */
export function planTileZones(profile: EngineProfile | undefined, slots: readonly GaugeWidgetConfig[], item?: TileItem): TileZonePlan {
  const plan: TileZonePlan = { moves: [], conflicts: [], stays: [] }
  slots.forEach((slot, index) => {
    const zones = slot.zones ?? []
    const suffix = (slot.suffix ?? '').trim()
    if (zones.length === 0 || suffix === '') return
    const label = slot.label.trim() || suffix
    // A profile gauge is keyed to the own source: a slot on another source keeps its zones.
    const other = item ? isOtherSource(item, slot.sourceGroup) : Boolean(slot.sourceGroup)
    const gauge = other ? undefined : profileGaugeFor(profile, suffix)
    if (!profile || !gauge || gauge.quantity !== slot.quantity) {
      plan.stays.push({ index, label })
      return
    }
    const tile = effectiveScale(slot.min, slot.max, undefined)
    const convert = (v: number) => convertBetweenUnits(v, slot.quantity, slot.unit, gauge.unit)
    const min = convert(tile.min)
    const max = convert(tile.max)
    const converted = zones.map((z) => ({ from: convert(z.from), to: convert(z.to), state: z.state }))
    // A unit the conversion does not know cannot be carried onto the profile: the
    // zones stay on the tile in their own unit, and nothing is written.
    if (min === null || max === null || converted.some((b) => b.from === null || b.to === null)) {
      plan.stays.push({ index, label })
      return
    }
    const bands = converted as GaugeZone[]
    const move: TileZoneMove = { index, suffix, label, bands, min, max }
    if (!gaugeHasZones(gauge)) {
      plan.moves.push(move)
      return
    }
    const own = effectiveScale(undefined, undefined, gauge)
    plan.conflicts.push({
      ...move,
      tileText: bandText(bands, min, gauge.unit),
      profileText: bandText(profileBands(gauge, own.min, own.max), own.min, gauge.unit),
    })
  })
  return plan
}
