import { POI_CATEGORY_IDS } from '@/lib/poi'

export const DASHBOARD_WIDGET_IDS = [
  'vessel',
  'wind',
  'depth-tide',
  'position',
  'today-now',
  'anchor-watch',
  'tanks',
  'route',
  'nearby-vessels',
  'battery-power',
  'solar',
  'alternator',
  'generator',
  'hot-water',
  'security-alarm',
  'autopilot',
  'clock',
  'current-conditions',
  'forecast-conditions',
  'water-current',
  'rain-radar',
] as const

/** A widget baked into the app, with a fixed id and at most one instance per page. */
export type BuiltinWidgetId = typeof DASHBOARD_WIDGET_IDS[number]

/**
 * Embed widgets (ADR 0031) are the only widget that can appear more than once on
 * a page, so each instance carries a token in its id: `embed:<token>`.
 */
export const EMBED_WIDGET_ID_PREFIX = 'embed:'
export const GAUGE_WIDGET_ID_PREFIX = 'gauge:'
/**
 * Gauge groups (ADR 0049) are the third multi-instance widget: a named cluster
 * of gauges in one tile. Note this prefix is not a prefix of `gauge:` and
 * `gauge:` is not a prefix of it, so the two id checks never overlap.
 */
export const GAUGE_GROUP_WIDGET_ID_PREFIX = 'gauge-group:'
/** Lamp strips (ADR 0052) — the indicator ribbon, as a placeable widget. */
export const LAMP_STRIP_WIDGET_ID_PREFIX = 'lamps:'
/** Engine clusters (ADR 0054) — a ticked ring with mask-cut corner cards. */
export const CLUSTER_WIDGET_ID_PREFIX = 'cluster:'
/** The poi-map widget (ADR 0091 phase 3b) — a map of nearby points of interest. */
export const POI_MAP_WIDGET_ID_PREFIX = 'poi-map:'
/** A floorplan (ADR 0322): an uploaded picture of the boat with readings on it. */
export const FLOORPLAN_WIDGET_ID_PREFIX = 'floorplan:'
export type FloorplanWidgetId = `${typeof FLOORPLAN_WIDGET_ID_PREFIX}${string}`
export type EmbedWidgetId = `${typeof EMBED_WIDGET_ID_PREFIX}${string}`
export type GaugeWidgetId = `${typeof GAUGE_WIDGET_ID_PREFIX}${string}`
export type GaugeGroupWidgetId = `${typeof GAUGE_GROUP_WIDGET_ID_PREFIX}${string}`
export type LampStripWidgetId = `${typeof LAMP_STRIP_WIDGET_ID_PREFIX}${string}`
export type ClusterWidgetId = `${typeof CLUSTER_WIDGET_ID_PREFIX}${string}`
export type PoiMapWidgetId = `${typeof POI_MAP_WIDGET_ID_PREFIX}${string}`

export type DashboardWidgetId =
  | BuiltinWidgetId
  | EmbedWidgetId
  | GaugeWidgetId
  | GaugeGroupWidgetId
  | LampStripWidgetId
  | ClusterWidgetId
  | PoiMapWidgetId
  | FloorplanWidgetId

export const DASHBOARD_WIDGET_LABELS: Record<BuiltinWidgetId, string> = {
  'vessel': 'Vessel',
  'wind': 'Wind',
  'depth-tide': 'Depth & Tide',
  'position': 'Position',
  'today-now': 'Today & Now',
  'anchor-watch': 'Anchor Watch',
  'tanks': 'Tanks',
  'route': 'Route',
  'nearby-vessels': 'Nearby Vessels',
  'battery-power': 'Battery & Power',
  'solar': 'Solar',
  'alternator': 'Alternator',
  'generator': 'Generator',
  'hot-water': 'Hot Water',
  'security-alarm': 'Security Alarm',
  'autopilot': 'Autopilot',
  'clock': 'Clock',
  'current-conditions': 'Current Conditions',
  'forecast-conditions': 'Forecast Conditions',
  'water-current': 'Current',
  'rain-radar': 'Rain Radar',
}

export type WidgetCategory =
  | 'navigation'
  | 'weather'
  | 'situational'
  | 'power'
  | 'engine'
  | 'systems'
  | 'at-a-glance'
  | 'custom'

/**
 * Groups the Add Tile picker shows built-in widgets under (ADR 0107). An
 * ordered list, not just the union type, so the picker and this file agree
 * on display order without either one hard-coding it twice.
 *
 * `engine` and `custom` carry no built-in widget at all — Engine Cluster,
 * the equipment-profile importer, gauges, gauge groups, indicators and
 * embeds are all multi-instance widgets (App.tsx's own drafts, not entries
 * in DASHBOARD_WIDGET_IDS), so they reach the picker as
 * `AddTileMultiInstanceEntry` values carrying one of these two categories
 * rather than through DASHBOARD_WIDGET_CATEGORY below.
 */
export const WIDGET_CATEGORIES: { id: WidgetCategory; label: string }[] = [
  { id: 'navigation', label: 'Navigation' },
  { id: 'weather', label: 'Weather' },
  { id: 'situational', label: 'Situational' },
  { id: 'power', label: 'Power' },
  { id: 'engine', label: 'Engine' },
  { id: 'systems', label: 'Systems' },
  { id: 'at-a-glance', label: 'At a glance' },
  { id: 'custom', label: 'Custom' },
]

/**
 * Every built-in widget's group in the Add Tile picker. A `Record`, like
 * DASHBOARD_WIDGET_LABELS above, so a new id added to DASHBOARD_WIDGET_IDS
 * with no category here is a compile error rather than falling through to
 * an uncategorised item nobody notices.
 */
export const DASHBOARD_WIDGET_CATEGORY: Record<BuiltinWidgetId, WidgetCategory> = {
  'vessel': 'navigation',
  'position': 'navigation',
  'depth-tide': 'navigation',
  'route': 'navigation',
  'autopilot': 'navigation',
  'water-current': 'navigation',
  'wind': 'weather',
  'current-conditions': 'weather',
  'forecast-conditions': 'weather',
  'rain-radar': 'weather',
  'anchor-watch': 'situational',
  'nearby-vessels': 'situational',
  'battery-power': 'power',
  'solar': 'power',
  'alternator': 'power',
  'generator': 'power',
  'tanks': 'systems',
  'hot-water': 'systems',
  'security-alarm': 'systems',
  'today-now': 'at-a-glance',
  'clock': 'at-a-glance',
}

/**
 * Every built-in widget's default {w, h} when added from the picker (ADR
 * 0107). `handleAddWidget` (App.tsx) used to place every widget at a
 * hard-coded 4x6 regardless of what it actually holds, which cut Battery &
 * Power's footer off before an operator ever touched a resize handle.
 *
 * Numbers are not a guess at "roughly enough room": fifteen of these
 * (everything except autopilot, which didn't exist when it was
 * written) come straight from `defaultDashboardLayout` in
 * backend/dashboard_pages.go, the hand-tuned arrangement that already ships
 * as a genuinely fresh install's first page — the anchor-watch entry there
 * even carries its own comment explaining why H:10, not 8, is what the
 * always-on map plus the rode readout and Drop/Raise button need. Reusing
 * those rather than inventing new ones keeps the picker and the fresh-install
 * page agreeing about what each widget needs, instead of drifting apart the
 * first time someone tunes one number without the other.
 *
 * clock/current-conditions instead default to their own WIDGET_CONSTRAINTS
 * minimum (dashboard-bento-grid.tsx): that minimum was already set to the
 * wall-display's actual per-widget content need at the kiosk's 7-row fold,
 * not a density-scale floor, so there is no taller "normal desktop" number
 * to prefer over it.
 *
 * forecast-conditions (ADR 0125) is the one exception in this group: its own
 * WIDGET_CONSTRAINTS floor (minW 4, minH 6) is the wall's tightest-column
 * fit for a merged card-row-plus-chart tile, but that floor is cramped
 * anywhere with more room to give it, so its default here (6x7) is taller
 * and wider than its own minimum rather than equal to it, same as every
 * other non-wall widget in this table.
 *
 * autopilot has no backend precedent (it shipped after that layout was
 * written) — sized here from its own tile content (heading/target readout,
 * mode strip, three button grids and the hold-to-confirm engage bar) rather
 * than measured live — still needs a check against a live pilot.
 *
 * Using `Record`, not a lookup function with a default, makes a new widget
 * with no entry here a compile error instead of a silent 0x0.
 */
export const DASHBOARD_WIDGET_DEFAULT_SIZE: Record<BuiltinWidgetId, { w: number; h: number }> = {
  'vessel': { w: 12, h: 3 },
  'wind': { w: 4, h: 8 },
  'depth-tide': { w: 4, h: 8 },
  'position': { w: 4, h: 5 },
  'today-now': { w: 4, h: 5 },
  'anchor-watch': { w: 4, h: 10 },
  'tanks': { w: 4, h: 4 },
  'route': { w: 4, h: 4 },
  'nearby-vessels': { w: 4, h: 5 },
  'battery-power': { w: 4, h: 12 },
  'solar': { w: 4, h: 5 },
  'alternator': { w: 4, h: 7 },
  'generator': { w: 4, h: 8 },
  'hot-water': { w: 4, h: 4 },
  'security-alarm': { w: 4, h: 5 },
  // Uncertain: no backend precedent. Estimated from the heading/target
  // readout, mode strip and three button grids (adjust, dodge, tack/gybe)
  // plus the hold-to-confirm engage bar — check against a live pilot.
  'autopilot': { w: 4, h: 9 },
  // clock/current-conditions are sized for the kiosk's 7-row fold
  // (WIDGET_CONSTRAINTS' own comment, dashboard-bento-grid.tsx) — that
  // minimum already is the content-fit number, so the default is the
  // minimum, not something taller.
  'clock': { w: 2, h: 6 },
  'current-conditions': { w: 3, h: 6 },
  // forecast-conditions (ADR 0125) merges the old forecast-days card row
  // and sea-state chart into one tile - w:6 h:7 is what the actual wall
  // page places it at (clock x0 w3 h7, current-conditions x3 w3 h7,
  // forecast-conditions x6 w6 h7 on the 1920x360 Flybridge display), taller
  // and wider than its own WIDGET_CONSTRAINTS floor (4x6) since that floor
  // is the tightest fit, not the comfortable one.
  'forecast-conditions': { w: 6, h: 7 },
  'water-current': { w: 2, h: 5 },
  'rain-radar': { w: 4, h: 8 },
}

export interface EmbedWidgetConfig {
  title: string
  url: string
  /**
   * Drops the Tile title bar and padding so the embed fills the widget, for
   * wall-display strips where chrome is wasted space. Ignored while the
   * dashboard is in layout-editing mode, since editing still needs the gear
   * icon and title reachable.
   */
  frameless?: boolean
}

export type GaugeDisplay = 'numeric' | 'radial' | 'bar' | 'lamp' | 'trend'

/** Windows the history endpoint allows; mirrors telemetryHistoryWindows in Go. */
export const GAUGE_TREND_WINDOWS = ['1h', '3h', '6h', '24h', '7d'] as const

/** A band of the range coloured by alarm severity (ADR 0038's vocabulary). */
export interface GaugeZone {
  from: number
  to: number
  state: 'normal' | 'alert' | 'warn' | 'alarm' | 'emergency'
}

/**
 * Binds one widget to one SignalK path (ADR 0039).
 *
 * On a tile that shows an equipment item (ADR 0187) the slot names a `suffix`
 * under the item's source instead, `path` is empty in the stored record, and
 * the zones come from the item's profile. The tiles themselves are given the
 * resolved slot, with `path` and `zones` filled in (lib/equipment-tiles.ts).
 */
export interface GaugeWidgetConfig {
  path: string
  /** The reading under the item's source, such as oilPressure or fuel.rate. */
  suffix?: string
  /**
   * Which of the item's sources the suffix is read under, such as `ac` for a
   * generator's AC meter. Unset reads the item's own source. Not `LampConfig.group`.
   */
  sourceGroup?: string
  /**
   * A cluster footer slot that reads another item than the tile's own: the
   * starter battery, the alternator and the exhaust are different equipment from
   * the engine. Empty reads the tile's item.
   */
  equipmentId?: string
  label: string
  display: GaugeDisplay
  quantity: string
  unit: string
  decimals?: number
  min?: number
  max?: number
  zones?: GaugeZone[]
  /**
   * Set by the server: where in the flat list of a cluster's slots the zones this
   * slot still holds were issued their alarm ids. Carry it with the zones.
   */
  zoneIndex?: number
  /** History window; `trend` only (ADR 0051). */
  window?: string
  /** `radial` only: `plain` is the bare arc, `instrument` adds ticks and a scale (ADR 0054). */
  ringStyle?: 'plain' | 'instrument'
  /** `radial` only: where the reading sits relative to the ring. */
  readout?: 'below' | 'inside'
  /** `instrument` rings only: divides the scale numbers, e.g. 100 for RPM. */
  labelDivisor?: number
}

/**
 * A named cluster of gauges rendered as one tile (ADR 0049).
 *
 * Members are `GaugeWidgetConfig` verbatim, so the renderers, the unit
 * conversion and the backend's per-gauge validation are shared rather than
 * forked for the grouped case.
 */
export interface GaugeGroupWidgetConfig {
  /** The source group of the item shown ('engine', 'alternator', ...); unset for a plain group of paths. */
  equipmentKind?: string
  /** The equipment item shown; unset until one is picked. */
  equipmentId?: string
  /** The source the group read before any equipment was picked; see EngineClusterConfig.source. */
  source?: string
  /** Overrides the item's name; blank shows the name. */
  title: string
  /** Columns inside the tile; undefined derives a count from the member count. */
  columns?: number
  /** Index of the member rendered as the larger two-column hero readout. */
  hero?: number
  gauges: GaugeWidgetConfig[]
}

/** One indicator lamp bound to a path. */
export interface LampConfig {
  /** A path read directly, for a single-instance signal. Empty on a lamp for equipment. */
  path: string
  /** A lamp for multi-instance equipment names the item and a reading under its source (ADR 0187). */
  equipmentId?: string
  suffix?: string
  /** Which of the item's sources the suffix is read under, such as `ac`. Unset reads the item's own source. Not `group`, the heading. */
  sourceGroup?: string
  label: string
  /** Lights when the value is zero or absent, for a signal whose healthy state is off. */
  invert?: boolean
  /** A name from LAMP_ICONS; inferred from the path when unset. */
  icon?: string
  /** Short heading; consecutive lamps sharing one render under it. */
  group?: string
}

/**
 * A dense row of indicator lamps plus an optional CHK rollup (ADR 0052) — the
 * N2KView indicator ribbon, placed per page and duplicated onto the others.
 */
export interface LampStripWidgetConfig {
  title: string
  lamps: LampConfig[]
  showCheck?: boolean
}

/** One corner card. Rows let a card stack several readings, as the temps box does. */
export interface ClusterCorner {
  label: string
  /** A name from CLUSTER_ICONS; inferred from the first row when unset. */
  icon?: string
  rows: GaugeWidgetConfig[]
}

/**
 * One tank on the fuel rail, as the tile draws it (ADR 0061): a level slot
 * (quantity `ratio`) and a capacity slot (quantity `volume`) with their paths
 * filled in from the tank item's source. Built by resolveCluster; never stored.
 */
export interface FuelBarConfig {
  /** tanks.fuel.5.currentLevel. Quantity `ratio`, so the bar reads percent. */
  level: GaugeWidgetConfig
  /** tanks.fuel.5.capacity. Quantity `volume`, which is what makes litres. */
  capacity: GaugeWidgetConfig
}

/** One tank as stored: the equipment item that owns its source (ADR 0187). */
export interface FuelBarRef {
  /** Unset until a tank is picked. */
  tankId?: string
  label?: string
  /** The tank's SignalK source while no tank is picked. */
  source?: string
}

/**
 * A fuel rail down one edge of the cluster (ADR 0061): a bar per tank against a
 * shared percentage scale, and the side's total in litres under it.
 *
 * `side` is which edge of the tile it sits on, so a pair of clusters can put
 * their rails outboard and mirror each other.
 */
export interface ClusterFuelRail {
  side: 'left' | 'right'
  bars: FuelBarConfig[]
}

/** The fuel rail as stored. */
export interface ClusterFuelRailRef {
  side: 'left' | 'right'
  bars: FuelBarRef[]
}

/**
 * An engine cluster (ADR 0054): a ticked ring with the primary reading inside
 * it and up to four mask-cut cards in the corners.
 *
 * Every slot is a GaugeWidgetConfig verbatim — the decision that made gauge
 * groups cheap, so zones, units and scales all work per slot unchanged.
 */
export interface EngineClusterConfig {
  /** The engine item shown (ADR 0187); unset until one is picked. */
  equipmentId?: string
  /**
   * The source the tile read before any equipment was picked. Set by the
   * conversion and cleared when equipment is chosen; only the zones the tile
   * still holds use it, so their alarms keep running.
   */
  source?: string
  /** Overrides the item's name; blank shows the name. */
  title: string
  ring: GaugeWidgetConfig
  centre: GaugeWidgetConfig
  /** A name from CLUSTER_ICONS; inferred from the centre slot when unset. */
  centreIcon?: string
  corners: ClusterCorner[]
  /**
   * Which engine this tile is. `port` lays out as drawn (fuel on the left,
   * readout cards on the right); `stbd` mirrors it, so a facing pair put their
   * fuel on the outer edges. Absent is port.
   */
  side?: ClusterSide
  /** The two arcs in the gap at the foot of the dial. */
  arcs?: ClusterArcs
  /** The cards under the dial: starter battery, alternator, transmission, exhaust. */
  footer?: ClusterFooter
  /** The fuel fan on the outer edge (ADR 0061). Its `side` follows the cluster's. */
  fuel?: ClusterFuelRailRef
}

export type ClusterSide = 'port' | 'stbd'

/**
 * The two temperature arcs in the dial's gap, readings of the cluster's engine.
 * A slot that is not set is absent, and the tile draws nothing for it.
 */
export interface ClusterArcs {
  /** Engine coolant. */
  left?: GaugeWidgetConfig
  /** Gearbox (transmission) oil temperature. */
  right?: GaugeWidgetConfig
}

/**
 * The footer slots, in the order the backend indexes them for the ids of zones
 * a slot still holds. Appending is the only legal change.
 */
export const CLUSTER_FOOTER_SLOTS = [
  'battery', 'altAmps', 'altWatts', 'altTemp', 'altStage', 'altLimit',
  'transPressure', 'egt',
] as const

export type ClusterFooterSlot = (typeof CLUSTER_FOOTER_SLOTS)[number]

/** The footer slots that read the footer's one alternator: they hold a reading and nothing else. */
export const CLUSTER_ALTERNATOR_SLOTS = ['altAmps', 'altWatts', 'altTemp', 'altStage', 'altLimit'] as const

export type ClusterAlternatorSlot = (typeof CLUSTER_ALTERNATOR_SLOTS)[number]

export const isClusterAlternatorSlot = (key: string): key is ClusterAlternatorSlot =>
  (CLUSTER_ALTERNATOR_SLOTS as readonly string[]).includes(key)

/**
 * Each footer slot is a gauge slot, bound or absent. Transmission slots read
 * the cluster's engine; the battery and exhaust name their own equipment item
 * (`equipmentId`) and read a suffix of its source. The five alternator slots
 * name no item: they read the footer's `alternatorId`.
 */
export type ClusterFooter = { [K in ClusterFooterSlot]?: GaugeWidgetConfig } & {
  /**
   * The alternator the alternator slots read. Absent means never chosen; an
   * empty string means the operator cleared it. Neither reads anything.
   */
  alternatorId?: string
}

/** What the cluster tile draws: every slot has its path and zones, the rail its tanks' paths. */
export type ResolvedClusterConfig = Omit<EngineClusterConfig, 'fuel'> & { fuel?: ClusterFuelRail }

/**
 * A map of nearby points of interest (ADR 0091 phase 3b): a range, a
 * category subset, a layout, and two rendering toggles. Per-instance and
 * per-page, like every other multi-instance widget config.
 */
export interface PoiMapWidgetConfig {
  title: string
  rangeNm: number
  categories: string[]
  /** "map" fills the tile with just the map; "split" adds the ranked list. */
  layout: 'map' | 'split'
  showAis?: boolean
  showTrail?: boolean
  /**
   * How many seconds the split layout's ranked list highlights one POI
   * (ring on its marker, row expanded, summary shown if it has one) before
   * cycling to the next POI in rank order. "map" layout has no ranked list
   * to cycle, so this is ignored there. Undefined means
   * POI_MAP_SUMMARY_CYCLE_SECONDS_DEFAULT.
   */
  summaryCycleSeconds?: number
}

/** Mirrors poiRadiusNmMin/Max in backend/poi_providers.go — the same bounds GET /api/poi enforces. */
export const POI_MAP_RANGE_NM_MIN = 0.5
export const POI_MAP_RANGE_NM_MAX = 25

/** Mirrors poiMapSummaryCycleSecondsMin/Max in backend/dashboard_pages.go. */
export const POI_MAP_SUMMARY_CYCLE_SECONDS_MIN = 3
export const POI_MAP_SUMMARY_CYCLE_SECONDS_MAX = 120
/** Cycle interval a poi-map widget uses when it doesn't set summaryCycleSeconds. */
export const POI_MAP_SUMMARY_CYCLE_SECONDS_DEFAULT = 10

/** The built-in readings a floorplan offers, each once (mirrors floorplanBuiltins in backend/floorplan_widget.go). */
export const FLOORPLAN_BUILTINS = [
  { id: 'house-bank', label: 'House bank' },
  { id: 'dc-load', label: 'DC load' },
  { id: 'solar', label: 'Solar' },
  { id: 'true-wind', label: 'True wind' },
  { id: 'pressure', label: 'Pressure' },
  { id: 'depth', label: 'Depth' },
  { id: 'anchor', label: 'Anchor' },
] as const

export type FloorplanBuiltin = typeof FLOORPLAN_BUILTINS[number]['id']

/**
 * Caps mirroring floorplanMaxReadings, floorplanMaxPlans, floorplanIDMaxLen and
 * the label height bounds in backend/floorplan_widget.go. The readings cap
 * applies to each level's pins, and to the column.
 */
export const FLOORPLAN_MAX_READINGS = 24
export const FLOORPLAN_MAX_PLANS = 6
const FLOORPLAN_ID_MAX_LENGTH = 64
export const FLOORPLAN_LABEL_Y_MIN = -0.15
export const FLOORPLAN_LABEL_Y_MAX = 1.15
export const FLOORPLAN_LABEL_MAX_LENGTH = 48

/** Where a reading sits on the picture: a point and label height as fractions of it. */
export interface FloorplanPin {
  x: number
  y: number
  label_y: number
  side: 'left' | 'right'
  /** The id of the pin's level, one of the tile's plans. */
  plan: string
}

/** One reading of a floorplan. No pin puts it in the column. */
export interface FloorplanReading {
  kind: 'equipment' | 'builtin'
  equipment_id?: string
  suffix?: string
  builtin?: FloorplanBuiltin
  /** Blank shows the reading's own name. */
  label: string
  pin: FloorplanPin | null
}

export interface FloorplanWidgetConfig {
  /** Plan ids, top level first; empty while none is chosen. */
  plans: string[]
  readings: FloorplanReading[]
  /** The security alarm's Off / Aboard / Away switch on the tile; absent is off. */
  security_switch?: boolean
}

/** Mirrors validateFloorplanWidget in backend/floorplan_widget.go. */
export function isValidFloorplanConfig(config: FloorplanWidgetConfig): boolean {
  if (config.plans.length > FLOORPLAN_MAX_PLANS) return false
  const levels = new Set(config.plans)
  if (levels.size !== config.plans.length) return false
  if (config.plans.some((id) => id === '' || id.length > FLOORPLAN_ID_MAX_LENGTH)) return false
  const builtins = new Set<string>()
  // Readings by level; '' is the column.
  const held = new Map<string, number>()
  return config.readings.every((r) => {
    if (r.kind === 'builtin') {
      if (!r.builtin || builtins.has(r.builtin)) return false
      builtins.add(r.builtin)
    } else if (!r.equipment_id || !r.suffix) {
      return false
    }
    if (r.label.length > FLOORPLAN_LABEL_MAX_LENGTH) return false
    const p = r.pin
    if (p && !levels.has(p.plan)) return false
    const level = p?.plan ?? ''
    const count = (held.get(level) ?? 0) + 1
    held.set(level, count)
    if (count > FLOORPLAN_MAX_READINGS) return false
    if (!p) return true
    return p.x >= 0 && p.x <= 1 && p.y >= 0 && p.y <= 1
      && p.label_y >= FLOORPLAN_LABEL_Y_MIN && p.label_y <= FLOORPLAN_LABEL_Y_MAX
  })
}

export const CLUSTER_MAX_CORNERS = 4
/** Mirrors clusterMaxCornerRows in backend/dashboard_pages.go: one reading per card. */
export const CLUSTER_MAX_CORNER_ROWS = 1
/** Mirrors clusterMaxFuelBars in backend/dashboard_pages.go. */
export const CLUSTER_MAX_FUEL_BARS = 2

export const LAMP_STRIP_MAX_LAMPS = 16
export const LAMP_LABEL_MAX_LENGTH = 12
export const LAMP_GROUP_MAX_LENGTH = 16

/** Caps mirroring gaugeGroupMaxGauges / gaugeGroupTitleMaxLen in backend/dashboard_pages.go. */
export const GAUGE_GROUP_MAX_GAUGES = 12
/**
 * Named for the gauge group, but the backend checks the same cap against the
 * cluster and indicator strip titles too, so all three dialogs share it.
 */
export const GAUGE_GROUP_TITLE_MAX_LENGTH = 48
export const GAUGE_GROUP_MAX_COLUMNS = 4

export interface DashboardLayoutItem {
  id: DashboardWidgetId
  x: number
  y: number
  w: number
  h: number
  /** Present only on `embed:` widgets; the backend rejects it on any other id. */
  embed?: EmbedWidgetConfig
  /** Present only on `gauge:` widgets; the backend rejects it on any other id. */
  gauge?: GaugeWidgetConfig
  /** Present only on `gauge-group:` widgets; the backend rejects it elsewhere. */
  gaugeGroup?: GaugeGroupWidgetConfig
  /** Present only on `lamps:` widgets; the backend rejects it elsewhere. */
  lamps?: LampStripWidgetConfig
  /** Present only on `cluster:` widgets; the backend rejects it elsewhere. */
  cluster?: EngineClusterConfig
  /** Present only on `poi-map:` widgets; the backend rejects it elsewhere. */
  poiMap?: PoiMapWidgetConfig
  /** Present only on `floorplan:` widgets; the backend rejects it elsewhere. */
  floorplan?: FloorplanWidgetConfig
}

/** Length caps mirroring embedURLMaxLen / embedTitleMaxLen in backend/dashboard_pages.go. */
export const EMBED_URL_MAX_LENGTH = 2048
export const EMBED_TITLE_MAX_LENGTH = 64

export function isEmbedWidgetId(id: string): id is EmbedWidgetId {
  return id.startsWith(EMBED_WIDGET_ID_PREFIX)
}

/**
 * Mirrors validateEmbedWidget in backend/dashboard_pages.go, with one
 * exception: the same-origin rejection below has no backend counterpart yet.
 * See that function's own comment for the full account of why (in short: it
 * never receives the request it would need to compute the server's own
 * origin to compare against). Otherwise duplicated rather than shared
 * because the config dialog needs synchronous feedback while the server
 * must not trust the client — keep the two rule sets in step.
 */
export function isValidEmbedUrl(url: string): boolean {
  const trimmed = url.trim()
  if (trimmed === '' || trimmed.length > EMBED_URL_MAX_LENGTH) return false

  // The WHATWG parser silently rewrites an empty authority ("http:///a/b") into
  // a host ("http://a/b"); Go's net/url leaves the host blank and rejects it.
  // Reject here too, so the dialog can't accept a URL the server will 400.
  if (/^https?:\/\/\//i.test(trimmed)) return false

  let parsed: URL
  try {
    parsed = new URL(trimmed)
  } catch {
    return false
  }

  // F-1 (security audit): reject an embed whose origin equals this app's
  // own. embed-tile.tsx's iframe sandbox grants allow-same-origin, which a
  // genuinely third-party embed (Grafana, Node-RED, ...) needs to keep its
  // own session cookie — but for a same-origin frame that same grant instead
  // un-sandboxes it against OUR window: window.top.document, this app's
  // state, and same-origin fetches carrying the SignalK session cookie
  // (autopilot, generator control). See the sandbox comment in
  // embed-tile.tsx for the full picture.
  return (
    (parsed.protocol === 'http:' || parsed.protocol === 'https:')
    && parsed.host !== ''
    && parsed.origin !== window.location.origin
  )
}

/**
 * Mirrors validatePoiMapWidget in backend/dashboard_pages.go: title length via
 * the gauge-group cap, range within GET /api/poi's own bounds, categories a
 * non-empty subset of the known catalog, layout in the closed set, and
 * summaryCycleSeconds (when set) an integer within
 * POI_MAP_SUMMARY_CYCLE_SECONDS_MIN/MAX - the backend field is a Go int, so a
 * fractional value has to be rejected here too, not just out of range.
 * Duplicated rather than shared for the same reason isValidEmbedUrl is: the
 * config dialog needs synchronous feedback while the server must not trust
 * the client.
 */
export function isValidPoiMapConfig(config: PoiMapWidgetConfig): boolean {
  if (config.title.length > GAUGE_GROUP_TITLE_MAX_LENGTH) return false
  if (config.rangeNm < POI_MAP_RANGE_NM_MIN || config.rangeNm > POI_MAP_RANGE_NM_MAX) return false
  if (config.categories.length === 0) return false
  if (!config.categories.every((id) => POI_CATEGORY_IDS.includes(id))) return false
  if (config.layout !== 'map' && config.layout !== 'split') return false
  if (
    config.summaryCycleSeconds !== undefined
    && (!Number.isInteger(config.summaryCycleSeconds)
      || config.summaryCycleSeconds < POI_MAP_SUMMARY_CYCLE_SECONDS_MIN
      || config.summaryCycleSeconds > POI_MAP_SUMMARY_CYCLE_SECONDS_MAX)
  ) return false
  return true
}

/**
 * Mints an `embed:<token>` id unique within the given page.
 *
 * Deliberately not `crypto.randomUUID()`: that API is secure-context-only and is
 * undefined when Helmcentral is served over plain HTTP from a LAN address, which
 * is the normal case on a boat. The token is a layout key needing uniqueness, not
 * a secret, so a timestamp plus randomness is the honest tool — and it avoids a
 * runtime fallback that would mask the missing API.
 */
export function newEmbedWidgetId(existing: readonly DashboardLayoutItem[]): EmbedWidgetId {
  for (;;) {
    // padEnd keeps the token at the backend's 8-character minimum even when
    // Math.random() happens to stringify short (0.5 -> "0.i").
    const token = `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 10).padEnd(8, '0')}`
    const id: EmbedWidgetId = `${EMBED_WIDGET_ID_PREFIX}${token}`
    if (!existing.some((w) => w.id === id)) return id
  }
}

export function isGaugeWidgetId(id: string): id is GaugeWidgetId {
  return id.startsWith(GAUGE_WIDGET_ID_PREFIX)
}

/** Mints a gauge id. Same reasoning as newEmbedWidgetId, including why not crypto.randomUUID. */
export function newGaugeWidgetId(existing: readonly DashboardLayoutItem[]): GaugeWidgetId {
  for (;;) {
    const token = `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 10).padEnd(8, '0')}`
    const id: GaugeWidgetId = `${GAUGE_WIDGET_ID_PREFIX}${token}`
    if (!existing.some((w) => w.id === id)) return id
  }
}

export function isGaugeGroupWidgetId(id: string): id is GaugeGroupWidgetId {
  return id.startsWith(GAUGE_GROUP_WIDGET_ID_PREFIX)
}

/** Mints a gauge group id. Same reasoning as newEmbedWidgetId, including why not crypto.randomUUID. */
export function newGaugeGroupWidgetId(existing: readonly DashboardLayoutItem[]): GaugeGroupWidgetId {
  for (;;) {
    const token = `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 10).padEnd(8, '0')}`
    const id: GaugeGroupWidgetId = `${GAUGE_GROUP_WIDGET_ID_PREFIX}${token}`
    if (!existing.some((w) => w.id === id)) return id
  }
}

export function isClusterWidgetId(id: string): id is ClusterWidgetId {
  return id.startsWith(CLUSTER_WIDGET_ID_PREFIX)
}

/** Mints a cluster id. Same reasoning as newEmbedWidgetId. */
export function newClusterWidgetId(existing: readonly DashboardLayoutItem[]): ClusterWidgetId {
  for (;;) {
    const token = `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 10).padEnd(8, '0')}`
    const id: ClusterWidgetId = `${CLUSTER_WIDGET_ID_PREFIX}${token}`
    if (!existing.some((w) => w.id === id)) return id
  }
}

export function isLampStripWidgetId(id: string): id is LampStripWidgetId {
  return id.startsWith(LAMP_STRIP_WIDGET_ID_PREFIX)
}

/** Mints a lamp strip id. Same reasoning as newEmbedWidgetId. */
export function newLampStripWidgetId(existing: readonly DashboardLayoutItem[]): LampStripWidgetId {
  for (;;) {
    const token = `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 10).padEnd(8, '0')}`
    const id: LampStripWidgetId = `${LAMP_STRIP_WIDGET_ID_PREFIX}${token}`
    if (!existing.some((w) => w.id === id)) return id
  }
}

export function isPoiMapWidgetId(id: string): id is PoiMapWidgetId {
  return id.startsWith(POI_MAP_WIDGET_ID_PREFIX)
}

/** Mints a poi map id. Same reasoning as newEmbedWidgetId, including why not crypto.randomUUID. */
export function newPoiMapWidgetId(existing: readonly DashboardLayoutItem[]): PoiMapWidgetId {
  for (;;) {
    const token = `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 10).padEnd(8, '0')}`
    const id: PoiMapWidgetId = `${POI_MAP_WIDGET_ID_PREFIX}${token}`
    if (!existing.some((w) => w.id === id)) return id
  }
}

export function isFloorplanWidgetId(id: string): id is FloorplanWidgetId {
  return id.startsWith(FLOORPLAN_WIDGET_ID_PREFIX)
}

/** Mints a floorplan id. Same reasoning as newEmbedWidgetId. */
export function newFloorplanWidgetId(existing: readonly DashboardLayoutItem[]): FloorplanWidgetId {
  for (;;) {
    const token = `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 10).padEnd(8, '0')}`
    const id: FloorplanWidgetId = `${FLOORPLAN_WIDGET_ID_PREFIX}${token}`
    if (!existing.some((w) => w.id === id)) return id
  }
}

/** True for the widget kinds whose ids carry a per-instance token. */
export function isMultiInstanceWidgetId(id: string): boolean {
  return isEmbedWidgetId(id) || isGaugeWidgetId(id) || isGaugeGroupWidgetId(id)
    || isLampStripWidgetId(id) || isClusterWidgetId(id) || isPoiMapWidgetId(id)
    || isFloorplanWidgetId(id)
}

/**
 * Copies a multi-instance widget under a fresh id, or returns null for a
 * builtin — builtins are one per page, so there is nothing to duplicate.
 *
 * The copy is deep: a shallow one would leave both tiles sharing the same
 * `gauges` array, and retargeting the copy would silently rewrite the original.
 */
export function duplicateWidget(
  widget: DashboardLayoutItem,
  existing: readonly DashboardLayoutItem[],
): DashboardLayoutItem | null {
  if (isFloorplanWidgetId(widget.id)) {
    return {
      ...widget,
      id: newFloorplanWidgetId(existing),
      floorplan: widget.floorplan ? structuredClone(widget.floorplan) : undefined,
    }
  }
  if (isPoiMapWidgetId(widget.id)) {
    return {
      ...widget,
      id: newPoiMapWidgetId(existing),
      poiMap: widget.poiMap ? { ...widget.poiMap, categories: [...widget.poiMap.categories] } : undefined,
    }
  }
  if (isClusterWidgetId(widget.id)) {
    return {
      ...widget,
      id: newClusterWidgetId(existing),
      cluster: widget.cluster ? structuredClone(widget.cluster) : undefined,
    }
  }
  if (isLampStripWidgetId(widget.id)) {
    return {
      ...widget,
      id: newLampStripWidgetId(existing),
      lamps: widget.lamps
        ? { ...widget.lamps, lamps: widget.lamps.lamps.map((lamp) => ({ ...lamp })) }
        : undefined,
    }
  }
  if (isGaugeGroupWidgetId(widget.id)) {
    return {
      ...widget,
      id: newGaugeGroupWidgetId(existing),
      gaugeGroup: widget.gaugeGroup ? cloneGaugeGroup(widget.gaugeGroup) : undefined,
    }
  }
  if (isGaugeWidgetId(widget.id)) {
    return {
      ...widget,
      id: newGaugeWidgetId(existing),
      gauge: widget.gauge ? cloneGauge(widget.gauge) : undefined,
    }
  }
  if (isEmbedWidgetId(widget.id)) {
    return {
      ...widget,
      id: newEmbedWidgetId(existing),
      embed: widget.embed ? { ...widget.embed } : undefined,
    }
  }
  return null
}

function cloneGauge(gauge: GaugeWidgetConfig): GaugeWidgetConfig {
  return { ...gauge, zones: gauge.zones?.map((zone) => ({ ...zone })) }
}

function cloneGaugeGroup(group: GaugeGroupWidgetConfig): GaugeGroupWidgetConfig {
  return { ...group, gauges: group.gauges.map(cloneGauge) }
}

/**
 * Re-applies the grid's geometry to the persisted widget list.
 *
 * RGL's LayoutItem carries only `{i,x,y,w,h}`, so rebuilding widgets from it
 * alone drops the `embed` config that `embed:` widgets require — the backend
 * then rejects the whole PATCH (validateEmbedWidget in dashboard_pages.go) and
 * no layout change on the page persists at all. Iterating `widgets` rather than
 * the geometry keeps every non-geometry field, including ones added later.
 */
export function mergeLayoutGeometry(
  widgets: readonly DashboardLayoutItem[],
  geometry: readonly { i: string; x: number; y: number; w: number; h: number }[],
): DashboardLayoutItem[] {
  const byId = new Map(geometry.map((g) => [g.i, g]))
  return widgets.map((w) => {
    const g = byId.get(w.id)
    return g ? { ...w, x: g.x, y: g.y, w: g.w, h: g.h } : w
  })
}

/** Human-readable name for a placed widget, for labels and screen-reader text. */
export function widgetDisplayName(widget: DashboardLayoutItem): string {
  if (isEmbedWidgetId(widget.id)) {
    return widget.embed?.title.trim() || 'Embed'
  }
  if (isPoiMapWidgetId(widget.id)) {
    return widget.poiMap?.title.trim() || 'Nearby'
  }
  if (isFloorplanWidgetId(widget.id)) {
    return 'Floorplan'
  }
  if (isClusterWidgetId(widget.id)) {
    return widget.cluster?.title.trim() || 'Engine'
  }
  if (isLampStripWidgetId(widget.id)) {
    return widget.lamps?.title.trim() || 'Indicators'
  }
  if (isGaugeGroupWidgetId(widget.id)) {
    return widget.gaugeGroup?.title.trim() || 'Gauges'
  }
  if (isGaugeWidgetId(widget.id)) {
    return widget.gauge?.label.trim() || widget.gauge?.path || 'Gauge'
  }
  return DASHBOARD_WIDGET_LABELS[widget.id]
}
