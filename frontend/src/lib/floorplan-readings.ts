/**
 * What a floorplan reading says (ADR 0322 §3, §7). Each reading is judged on
 * its own value and age: one older than 120 s, or with no age at all, never
 * shows its number, so nothing frozen can look live.
 */
import type { EngineStatus } from '@/hooks/use-gauge-values'
import type { TankLevel } from '@/hooks/use-tanks-state'
import {
  FLOORPLAN_BUILTINS,
  type FloorplanReading,
  type GaugeZone,
} from '@/lib/dashboard-widgets'
import type { EngineProfileZone } from '@/lib/engine-profiles'
import { itemSource } from '@/lib/equipment-sources'
import {
  findItem,
  profileGaugeFor,
  profileOf,
  propulsionId,
  resolveSlot,
  type EquipmentTileContext,
} from '@/lib/equipment-tiles'
import { convertFromSI, formatQuantity, unitOption } from '@/lib/quantities'
import { worstZoneState } from '@/lib/severity'
import { formatDataAge, isStale } from '@/lib/staleness'
import { isLowBadKind, tankTone } from '@/lib/tank-levels'
import { depthValueText, toDisplayDistance } from '@/lib/units'
import { BAROMETER_UNIT } from '@/components/barometer-sparkline'

const DASH = '—'

type FloorplanSeverity = Exclude<GaugeZone['state'], 'normal'>

export interface ShownReading {
  name: string
  text: string
  /** Why there is no figure. */
  note?: string
  /** A warning that goes with a figure that is good. */
  caution?: string
  /** What a tank's pump is doing, while there is something to say. */
  pump?: 'Pumping' | 'Still on'
  severity?: FloorplanSeverity
  /** "below warning level": the icon's name, so colour is never the only sign. */
  levelPhrase?: string
  /** A tank's level bar, in percent of full. */
  bar?: { percent: number; warnPercent: number | null }
  /** The house bank's charge is the column's one large figure. */
  big: boolean
}

interface SlotFacts {
  quantity: string
  unit: string
  decimals?: number
}

export interface BoundReading {
  reading: FloorplanReading
  name: string
  /** The gauge-values keys this reading reads. */
  paths: string[]
  /** Why it cannot be read at all, whatever the boat says. */
  problem?: { note?: string }
  /** An equipment reading's units. */
  slot?: SlotFacts
  /**
   * The profile's own thresholds, not the bands a gauge draws from them: bands
   * overlap and stop at the end of the scale, and the alarm does neither.
   */
  zones?: EngineProfileZone[]
  /** `tanks.fuel.0`, when the reading is a tank's level. */
  tankSource?: string
}

const builtinPaths: Record<string, string[]> = {
  'house-bank': ['house-bank.soc'],
  'dc-load': ['dc-load.power'],
  'solar': ['solar.power', 'solar.silent'],
  'true-wind': ['true-wind.speed', 'true-wind.direction'],
  'pressure': ['pressure'],
  'depth': ['depth'],
  'anchor': ['anchor.set', 'anchor.radius', 'anchor.distance'],
}

export function bindReading(reading: FloorplanReading, ctx: EquipmentTileContext): BoundReading {
  const label = reading.label.trim()
  if (reading.kind === 'builtin') {
    const builtin = FLOORPLAN_BUILTINS.find((b) => b.id === reading.builtin)
    const paths = (builtinPaths[reading.builtin ?? ''] ?? []).map((p) => `builtin:${p}`)
    return { reading, name: label || (builtin?.label ?? 'Reading'), paths }
  }

  const suffix = reading.suffix ?? ''
  const item = findItem(ctx, reading.equipment_id)
  if (!item) {
    const note = ctx.itemsFailed ? "The equipment list couldn't be read" : ctx.loaded === false ? undefined : 'Equipment removed'
    return { reading, name: label || 'Equipment', paths: [], problem: { note } }
  }

  // A tank's level comes from the item's tank source, whatever its own source is.
  const tank = suffix === 'currentLevel' ? itemSource(item, 'tank') : ''
  if (tank !== '') {
    return {
      reading, name: label || item.name, paths: [`${tank}.${suffix}`], tankSource: tank,
      slot: { quantity: 'ratio', unit: 'percent', decimals: 1 },
    }
  }

  const profile = profileOf(ctx, item)
  const gauge = profileGaugeFor(profile, suffix)
  const name = label || `${item.name} ${gauge?.label ?? suffix}`
  if (!gauge) {
    // Without the profile's gauge nothing says what unit the figure is in.
    const note = ctx.profilesFailed ? "The equipment profiles couldn't be read" : ctx.profilesLoading ? undefined : "Not in the equipment's profile"
    return { reading, name, paths: [], problem: { note } }
  }
  const slot = resolveSlot(item, profile, {
    path: '', suffix, label: '', display: 'numeric', quantity: 'raw', unit: 'raw', decimals: gauge.decimals,
  })
  if (slot.path === '') return { reading, name, paths: [], problem: { note: 'Not mapped' } }
  return { reading, name, paths: [slot.path], slot, zones: gauge.zones }
}

export interface FloorplanLive {
  values: Record<string, number | null>
  ages: Record<string, number | null>
  engines: Record<string, EngineStatus | undefined>
  tanks: readonly TankLevel[]
  imperial: boolean
}

type Read = { value: number } | { note: string }

/** One value, or why it can't be shown. */
export function read(live: Pick<FloorplanLive, 'values' | 'ages'>, path: string): Read {
  const age = live.ages[path] ?? null
  if (isStale(age)) return { note: `No reading for ${formatDataAge(age)}` }
  const value = live.values[path]
  if (value === null || value === undefined || !Number.isFinite(value)) return { note: 'No reading' }
  if (age === null) return { note: 'No reading time' }
  return { value }
}

/** "44.5%", "95.0 °C": a percent sign sits against its number. */
function withUnit(text: string, unit: string): string {
  if (unit === '') return text
  return unit === '%' ? `${text}%` : `${text} ${unit}`
}

export function showReading(bound: BoundReading, live: FloorplanLive): ShownReading {
  const base = { name: bound.name, big: bound.reading.builtin === 'house-bank' }
  const missing = (note?: string): ShownReading => ({ ...base, text: DASH, ...(note ? { note } : {}) })
  if (bound.problem) return missing(bound.problem.note)
  if (bound.reading.kind === 'builtin') return showBuiltin(bound.reading.builtin, live, base, missing)

  const path = bound.paths[0]
  const engine = propulsionId(path)
  // An engine's computer powers down with the key: off, not silent.
  if (engine !== null && live.engines[engine]?.state === 'off') return { ...base, text: 'Off' }

  const got = read(live, path)
  if ('note' in got) return missing(got.note)
  // As tankLevelPercent in the backend: a sender on the wrong scale is no level,
  // on the Tanks tile and here alike.
  if (bound.tankSource && (got.value < 0 || got.value > 1 + 1e-6)) return missing('No reading')
  const slot = bound.slot!
  const figure = withUnit(formatQuantity(got.value, slot.quantity, slot.unit, slot.decimals)!, unitOption(slot.quantity, slot.unit).label)
  const shown: ShownReading = { ...base, text: figure }

  if (bound.tankSource) {
    const percent = Math.min(100, got.value * 100)
    const levels = live.tanks.find((t) => `tanks.${t.id}` === bound.tankSource)
    shown.bar = { percent, warnPercent: levels?.warn_percent ?? null }
    if (levels) {
      const tone = tankTone(levels.kind, percent, levels)
      if (tone !== 'normal') {
        shown.severity = tone === 'critical' ? 'alarm' : 'warn'
        shown.levelPhrase = `${isLowBadKind(levels.kind) ? 'below' : 'above'} ${tone === 'critical' ? 'alarm' : 'warning'} level`
      }
    }
    return shown
  }

  const converted = convertFromSI(got.value, slot.quantity, slot.unit)
  const crossed = (bound.zones ?? []).filter((z) =>
    typeof z.threshold === 'number' && z.state !== 'normal'
    && (z.direction === 'below' ? converted < z.threshold : converted > z.threshold))
  const worst = worstZoneState(crossed.map((z) => z.state))
  const zone = crossed.find((z) => z.state === worst)
  if (zone) {
    shown.severity = zone.state as FloorplanSeverity
    shown.levelPhrase = `${zone.direction} ${zone.state === 'warn' ? 'warning' : zone.state} level`
  }
  return shown
}

function showBuiltin(
  builtin: FloorplanReading['builtin'],
  live: FloorplanLive,
  base: Pick<ShownReading, 'name' | 'big'>,
  missing: (note?: string) => ShownReading,
): ShownReading {
  const figure = (key: string, format: (value: number) => string): ShownReading => {
    const got = read(live, `builtin:${key}`)
    return 'note' in got ? missing(got.note) : { ...base, text: format(got.value) }
  }
  const power = (v: number) => withUnit(formatQuantity(v, 'power', 'W')!, 'W')

  switch (builtin) {
    case 'house-bank':
      return figure('house-bank.soc', (v) => withUnit(formatQuantity(v, 'ratio', 'percent')!, '%'))
    case 'dc-load':
      return figure('dc-load.power', power)
    case 'solar': {
      const shown = figure('solar.power', power)
      const silent = live.values['builtin:solar.silent'] ?? 0
      if (silent > 0) shown.caution = `${silent} solar charger${silent === 1 ? '' : 's'} silent`
      return shown
    }
    case 'true-wind': {
      const direction = read(live, 'builtin:true-wind.direction')
      const degrees = 'value' in direction ? Math.round(direction.value * 180 / Math.PI) % 360 : DASH
      return figure('true-wind.speed', (v) => `${formatQuantity(v, 'speed', 'kn', 0)} kts ${degrees}°T`)
    }
    case 'pressure':
      return figure('pressure', (v) => `${formatQuantity(v, 'pressure', BAROMETER_UNIT)} ${BAROMETER_UNIT}`)
    case 'depth':
      return figure('depth', (v) => `${depthValueText(v, live.imperial)} ${live.imperial ? 'ft' : 'm'}`)
    case 'anchor': {
      // "Not anchored" is a fact about the watch, however old the position is.
      if (live.values['builtin:anchor.set'] === 0) return { ...base, text: 'Not anchored' }
      const set = read(live, 'builtin:anchor.set')
      if ('note' in set) return missing(set.note)
      const distance = read(live, 'builtin:anchor.distance')
      const radius = read(live, 'builtin:anchor.radius')
      if ('note' in distance) return missing(distance.note === 'No reading' ? undefined : distance.note)
      if ('note' in radius) return missing(radius.note)
      const length = (m: number) => Math.round(toDisplayDistance(m, live.imperial))
      return { ...base, text: `${length(distance.value)} of ${length(radius.value)} ${live.imperial ? 'ft' : 'm'}` }
    }
    default:
      return missing()
  }
}
