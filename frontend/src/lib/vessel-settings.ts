/**
 * Types for the roles block (Settings -> SignalK -> Roles) and the discovery
 * endpoint it sits beside. Mirrors backend/vessel_roles.go and
 * backend/vessel_handlers.go field-for-field, snake_case as the API sends it.
 *
 * An equipment item owns one SignalK source (`propulsion.port`,
 * `electrical.batteries.1`, ...); a role is the choice of which item plays a
 * single part, such as the house bank. Roles hold item ids, never paths.
 */

/**
 * The stored answer "this boat has none". Distinct from '' (not answered yet):
 * it completes setup, and everything that reads a role treats it like unset
 * for data. Only the optional roles accept it (see OPTIONAL_ROLE_FIELDS).
 * Mirrors roleNone in backend/vessel_roles.go.
 */
import { zoneKnown } from '@/lib/vessel-time'

export const ROLE_NONE = 'none'

/** The roles a boat can lack. The house bank and the voltage readout battery are not on the list. */
export const OPTIONAL_ROLE_FIELDS: readonly (keyof VesselRoles)[] = [
  'port_alternator',
  'starboard_alternator',
  'shore_charger',
  'inverter',
  'generator',
]

/**
 * Every role is an equipment item id except the solar chargers to watch (a list of
 * solar charger item ids). '' is not set; ROLE_NONE is "this boat has none", and
 * only the optional item roles take it. The generator's AC meter is no role: it is
 * the ac source of the generator item.
 */
export interface VesselRoles {
  house_bank: string
  port_alternator: string
  starboard_alternator: string
  voltage_readout_battery: string
  shore_charger: string
  inverter: string
  generator: string
  /** The switch item that powers the hot water heater; '' is not set. Stored here but chosen in the hot water setup, not on the Roles page; a settings save ignores what it sends. */
  hot_water_heater: string
  /** The id of each solar charger item whose spare charge the heater watches; none by default. Chosen in the hot water setup, like the heater. */
  solar_items_to_watch: string[]
}

/** The roles that hold an equipment item id, which the Roles page's item dropdowns fill. The heater's switch is chosen in the hot water setup instead. */
export type ItemRoleField = Exclude<keyof VesselRoles, 'hot_water_heater' | 'solar_items_to_watch'>

export const emptyVesselRoles: VesselRoles = {
  house_bank: '',
  port_alternator: '',
  starboard_alternator: '',
  voltage_readout_battery: '',
  shore_charger: '',
  inverter: '',
  generator: '',
  hot_water_heater: '',
  solar_items_to_watch: [],
}

/** The kinds of source an item can own; also the group an item's `sources` are keyed by. */
export type SourceKind = 'engine' | 'battery' | 'alternator' | 'solar' | 'tank' | 'generator' | 'charger' | 'inverter' | 'ac' | 'temperature' | 'switch'

export const SOURCE_KINDS: readonly SourceKind[] = ['engine', 'battery', 'alternator', 'solar', 'tank', 'generator', 'charger', 'inverter', 'ac', 'temperature', 'switch']

/** The kinds Discovery lists: every kind but the switch, which the boat has dozens of and which is offered only where the hot water heater asks for one. */
export const DISCOVERY_KINDS: readonly SourceKind[] = SOURCE_KINDS.filter((kind) => kind !== 'switch')

export const SOURCE_KIND_LABELS: Record<SourceKind, string> = {
  engine: 'Engines',
  battery: 'Batteries',
  alternator: 'Alternators',
  solar: 'Solar controllers',
  tank: 'Tanks',
  generator: 'Generators',
  charger: 'Chargers',
  inverter: 'Inverters',
  ac: 'AC meters',
  temperature: 'Temperature sensors',
  switch: 'Switches',
}

/** The singular, for a button or a sentence: "Create engine item". */
export const SOURCE_KIND_NOUNS: Record<SourceKind, string> = {
  engine: 'engine',
  battery: 'battery',
  alternator: 'alternator',
  solar: 'solar controller',
  tank: 'tank',
  generator: 'generator',
  charger: 'charger',
  inverter: 'inverter',
  ac: 'AC meter',
  temperature: 'temperature sensor',
  switch: 'switch',
}

/** The inventory system a new item for a kind starts in; mirrors sourceSystem in the backend. */
export function systemForKind(kind: SourceKind): 'propulsion' | 'fuel' | 'electrical' {
  if (kind === 'engine') return 'propulsion'
  if (kind === 'tank') return 'fuel'
  return 'electrical'
}

/** The live hour meter a source carries, or '' (mirrors sourceHourMeterPath in the backend). */
export function hourMeterSourceFor(source: string): string {
  if (/^propulsion\.[A-Za-z0-9_-]+$/.test(source)) return `${source}.runTime`
  if (/^electrical\.generator\.[A-Za-z0-9_-]+$/.test(source)) return `${source}.runtime`
  return ''
}

/** One live figure beside a source, already formatted for the operator. */
export interface DiscoveryMetric {
  label: string
  text: string
}

export interface DiscoveryItemRef {
  id: string
  name: string
  /** Figures the item holds that only make sense with a source; a move clears them. */
  figures?: 'bank' | 'tank'
}

/** A source the boat reports now, or one an item still owns that has gone quiet. */
export interface DiscoveryRow {
  source: string
  /** The <id> segment: "port", "1", "fuel.2". */
  instance: string
  /** What the bus itself calls a battery; '' when it says nothing. */
  bus_name: string
  /** A charger's own input (a solar array's voltage), not a battery. */
  charger_input: boolean
  /**
   * The operator's mark, judged when read. 'applies' makes it a charger input;
   * 'item' (an item owns the number), 'not_chargers' (a known non-charger also
   * reports it) and 'no_publishers' (nothing has reported it since
   * start-up) are marked but not in effect. Any marked row can be unmarked.
   */
  charger_input_mark: 'none' | 'applies' | 'automatic' | 'item' | 'not_chargers' | 'no_publishers'
  /** The operator may mark this number now (the server's one rule). */
  can_mark: boolean
  /** False for a source an item owns that the boat has stopped reporting. */
  reporting: boolean
  metrics: DiscoveryMetric[]
  item: DiscoveryItemRef | null
  /** When Helmcentral last saw this source's signature reading reported (an ISO time); null when it never has. */
  last_seen: string | null
  /**
   * Whether the source carries what its kind needs (RPM for an engine).
   * 'missing': it reports other readings but never this one, and Helmcentral
   * has watched long enough to say so. 'unknown': not judged yet. An unowned
   * source is only listed when it carries it.
   */
  signature: 'carried' | 'missing' | 'unknown'
}

export interface DiscoveryGroup {
  /** A SourceKind. */
  kind: string
  mappable: boolean
  /** What a source of this kind must report, in the operator's words ("RPM"). */
  signature_label: string
  rows: DiscoveryRow[]
}

export interface VesselDetectorStatus {
  ready: boolean
  missing?: string
}

/** What Helmcentral's own record of the boat covers. */
export interface DiscoveryTracking {
  /** When Helmcentral began watching this boat; null before it has. */
  since: string | null
  /** `since` as a day ("18 Oct") in the vessel's time zone, worded by the server; '' before it has. */
  since_day: string
  /** The sentence to show about the record while it is young or unreadable, worded by the server; '' when there is nothing to say. */
  note: string
  /** The record was started from InfluxDB history. */
  seeded: boolean
  /** The record spans enough time to call a source that never reports its signature missing. */
  covers: boolean
  /** Why Helmcentral's record could not be read; '' when it could. While set, only sources reporting now are listed. */
  error: string
}

export const noTracking: DiscoveryTracking = { since: null, since_day: '', note: '', seeded: false, covers: false, error: '' }

export interface VesselDiscoveryResponse {
  /** False while Helmcentral has no vessel data from SignalK. */
  connected: boolean
  groups: DiscoveryGroup[]
  detectors: Record<string, VesselDetectorStatus>
  /** How long Helmcentral has been watching this boat, which decides what it can say about sources it has not seen report. */
  tracking: DiscoveryTracking
}

export const emptyVesselDiscovery: VesselDiscoveryResponse = { connected: false, groups: [], detectors: {}, tracking: noTracking }

/** "16 Oct": the day a source's signature reading was last seen, in the vessel's own time zone (the browser's until it is known). */
export function loggedDay(iso: string, timeZone?: string): string {
  if (timeZone && !zoneKnown(timeZone)) return '--'
  return new Intl.DateTimeFormat('en-GB', { timeZone, day: 'numeric', month: 'short' }).format(new Date(iso))
}

/** The row for an exact source, or undefined. */
export function discoveryRowFor(discovery: VesselDiscoveryResponse, source: string): { row: DiscoveryRow; label: string } | undefined {
  for (const g of discovery.groups) {
    const row = g.rows.find((r) => r.source === source)
    if (row) return { row, label: g.signature_label }
  }
  return undefined
}

/**
 * The warning for a source an item owns that has never reported what its kind
 * needs, or '' when there is nothing to say. It is the operator's cue to pick a
 * different source for the item.
 */
export function signatureWarning(found: { row: DiscoveryRow; label: string } | undefined): string {
  if (!found || found.row.item === null || found.row.signature !== 'missing') return ''
  return `${found.row.source} reports other readings but has never reported ${found.label}, so nothing reads it. Choose the source that does.`
}

/** "not reporting now · last seen 16 Oct", or "not reporting now" when never seen. */
export function notReportingText(row: DiscoveryRow, timeZone?: string): string {
  return row.last_seen ? `not reporting now · last seen ${loggedDay(row.last_seen, timeZone)}` : 'not reporting now'
}

/** The rows of one kind, or none. */
export function discoveryRows(discovery: VesselDiscoveryResponse, kind: string): DiscoveryRow[] {
  return discovery.groups.find((g) => g.kind === kind)?.rows ?? []
}

const SOURCE_SHAPES: { kind: SourceKind; re: RegExp }[] = [
  { kind: 'engine', re: /^propulsion\.[A-Za-z0-9_-]+$/ },
  { kind: 'battery', re: /^electrical\.batteries\.[A-Za-z0-9_-]+$/ },
  { kind: 'alternator', re: /^electrical\.alternator\.[A-Za-z0-9_-]+$/ },
  { kind: 'solar', re: /^electrical\.solar\.[A-Za-z0-9_-]+$/ },
  { kind: 'tank', re: /^tanks\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$/ },
  { kind: 'generator', re: /^electrical\.generator\.[A-Za-z0-9_-]+$/ },
  { kind: 'charger', re: /^electrical\.chargers\.[A-Za-z0-9_-]+$/ },
  { kind: 'inverter', re: /^electrical\.inverters\.[A-Za-z0-9_-]+$/ },
  { kind: 'ac', re: /^electrical\.ac\.[A-Za-z0-9_-]+$/ },
  // A GX input. Its own leaf (environment.venus.24.temperature) is not a source.
  { kind: 'temperature', re: /^environment\.venus\.[A-Za-z0-9_-]+$/ },
  // A switch's id may hold dots: gx.gxInternalRelay2, bank.1.3.
  { kind: 'switch', re: /^electrical\.switches\.[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*$/ },
]

/** The kind of item a source belongs to, or null for '' or anything that is not one of the eleven shapes. */
export function sourceKindOf(source: string): SourceKind | null {
  const kind = SOURCE_SHAPES.find((shape) => shape.re.test(source))?.kind ?? null
  // A switch id ending in state or name is a leaf of another switch (backend switchIDEndsInALeaf).
  if (kind === 'switch' && /\.(state|name)$/.test(source)) return null
  return kind
}

/**
 * What to say about the record: since when Helmcentral has been watching while
 * it is too young to list a switched-off engine or call a source wrong, or why
 * it could not be read. The server words it (day and time zone included), so
 * the pages and the Setup list cannot disagree; '' when there is nothing to say.
 */
export function trackingNote(tracking: DiscoveryTracking): string {
  return tracking.note
}
