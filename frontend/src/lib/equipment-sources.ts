import { DISCOVERY_KINDS, SOURCE_KINDS, SOURCE_KIND_NOUNS, sourceKindOf, type SourceKind } from '@/lib/vessel-settings'

/**
 * The groups that are never an item's own source: an AC meter and a temperature
 * sensor. Mirrors extraSourceGroups in backend/vessel_sources.go. The own source
 * of any other item is the group its kind stands for (KIND_OWN_GROUPS), else the
 * first group it holds in SOURCE_KINDS order, so a MultiPlus (kind inverter)
 * that holds a charger and an inverter has its inverter as its own.
 */
export const EXTRA_GROUPS: readonly SourceKind[] = ['ac', 'temperature']

/**
 * The groups worded by their noun ("AC meter", "inverter") in what a take or a
 * clear tells the operator, because an item may hold them beside another
 * source and so is not left without a source of its own when one goes.
 */
export const BESIDE_GROUPS: readonly SourceKind[] = ['ac', 'temperature', 'charger', 'inverter', 'switch']

/** Whether an item may hold a source of this group beside a source of another. */
export function isBesideGroup(group: string): boolean {
  return (BESIDE_GROUPS as readonly string[]).includes(group)
}

/** Whether a source is only ever assigned to an item that exists: an AC meter, a temperature sensor or a switch has no Create item. */
export function isAssignOnly(group: string): boolean {
  return isExtraGroup(group) || group === 'switch'
}

/** Whether a source group can never be an item's own source. */
export function isExtraGroup(group: string): boolean {
  return (EXTRA_GROUPS as readonly string[]).includes(group)
}

// An equipment item (and the editor's draft of one) holds its SignalK sources
// in `sources`, keyed by source group: { engine: 'propulsion.port' }, or {}
// when it holds none (ADR 0314). These two helpers are the only readers of
// that shape.

/** Anything that carries `sources`: a saved item, a draft, a tile's view of an item. */
export interface HasSources {
  sources: Record<string, string>
  /** The item's kind, from its profile. Left out, or a kind with no group, the group order decides the own source. */
  kind?: string
}

/** The source group each item kind stands for (mirrors kindOwnGroups in backend/vessel_sources.go). */
export const KIND_OWN_GROUPS: Readonly<Record<string, SourceKind>> = {
  engine: 'engine',
  alternator: 'alternator',
  generator: 'generator',
  battery: 'battery',
  tank: 'tank',
  solar_charger: 'solar',
  charger: 'charger',
  inverter: 'inverter',
}

/** The item's source in group, or '' when it holds none there. */
export function itemSource(item: HasSources, group: SourceKind): string {
  return item.sources[group] ?? ''
}

/**
 * The item's own source and its group, or null when it holds none: the group its
 * kind stands for when it holds a source there, else the first group it holds in
 * SOURCE_KINDS order outside the extra groups (mirrors ownGroupOf in
 * backend/vessel_sources.go). For the readers that have no group to ask for
 * (category, a tile with no source group). A reader that means a group asks
 * itemSource for it; a tile or lamp asks sourceFor. Pass `kind` to read the
 * draft's kind before it is saved.
 */
export function ownSource(item: HasSources, kind: string | undefined = item.kind): { group: SourceKind; source: string } | null {
  const own = kind === undefined ? undefined : KIND_OWN_GROUPS[kind]
  if (own !== undefined && (item.sources[own] ?? '') !== '') return { group: own, source: item.sources[own] }
  const group = SOURCE_KINDS.find((g) => !isExtraGroup(g) && (item.sources[g] ?? '') !== '')
  if (group === undefined) return null
  return { group, source: item.sources[group] }
}

/**
 * The source a tile or lamp reads: the item's own source when it names no
 * group, else the item's source in that group. '' when the item holds none
 * there; never the own source in its place (mirrors equipmentRef.sourceFor in
 * backend/dashboard_equipment.go).
 */
export function sourceFor(item: HasSources, group: string | undefined): string {
  if (group === undefined || group === '') return ownSource(item)?.source ?? ''
  return item.sources[group] ?? ''
}

/**
 * Whether a tile or lamp's source group names one of the item's other sources.
 * Unset, or the item's own group, is the own source: one rule for both spellings
 * (mirrors equipmentRef.otherGroup in backend/dashboard_equipment.go).
 */
export function isOtherSource(item: HasSources, group: string | undefined): boolean {
  return group !== undefined && group !== '' && group !== ownSource(item)?.group
}

/** A source an item holds beside its own, as a tile's reading picker offers it. */
export interface OtherSource {
  group: SourceKind
  source: string
  /** The source's noun as the editor's Sources list words it, capitalised: "AC meter". */
  label: string
}

/** The sources the item holds beside its own, in the order of SOURCE_KINDS. A tile's reading can be on any of them. */
export function otherSources(item: HasSources): OtherSource[] {
  const own = ownSource(item)?.group
  return SOURCE_KINDS.filter((group) => group !== own && (item.sources[group] ?? '') !== '').map((group) => {
    const noun = SOURCE_KIND_NOUNS[group]
    return { group, source: item.sources[group], label: noun.charAt(0).toUpperCase() + noun.slice(1) }
  })
}

const READING_KEY_SEPARATOR = '|'

/**
 * A reading picker's option value: the bare suffix for the item's own source,
 * `<group>|<suffix>` for a reading on another of its sources. A suffix never
 * holds a bar, so the two cannot be mistaken.
 */
export function readingKey(sourceGroup: string | undefined, suffix: string): string {
  return sourceGroup ? `${sourceGroup}${READING_KEY_SEPARATOR}${suffix}` : suffix
}

/** The reading a picker value names, the other way round from readingKey. */
export function splitReadingKey(key: string): { sourceGroup?: string; suffix: string } {
  const at = key.indexOf(READING_KEY_SEPARATOR)
  return at < 0 ? { suffix: key } : { sourceGroup: key.slice(0, at), suffix: key.slice(at + 1) }
}

/**
 * The groups the editor's Add a source can offer an item holding `sources`: the
 * ones it holds nothing in, since an item holds one source per group (mirrors
 * checkSources in backend/equipment_source.go). A switch is left out: Discovery
 * never lists one, so there is nothing to pick. The exception is a generator
 * (pass its kind): it takes the switch that is its start relay, which the GX
 * drives and Helmcentral never writes. A pump takes its switch too: the one
 * Helmcentral presses to start and stop it.
 */
export function addableGroups(sources: Record<string, string>, itemKind?: string): SourceKind[] {
  const groups = DISCOVERY_KINDS.filter((group) => sources[group] === undefined)
  return (itemKind === 'generator' || itemKind === 'pump') && sources.switch === undefined ? [...groups, 'switch'] : groups
}

/** What a switch row says beneath it, in the words of the item that holds it. */
export function switchHelp(itemKind?: string): string {
  if (itemKind === 'pump') {
    return 'The switch Helmcentral presses to start and stop this pump. If it reports a current, Helmcentral can tell whether the pump is pumping and switch it off when it draws none.'
  }
  return "The relay the GX drives to start the generator. Helmcentral reads it and never switches it: start and stop the generator from its tile, or at the panel or the generator's own button."
}

/**
 * `sources` with the one in `group` set to `source`, or removed when ''. The
 * other groups are left as they are: an item holds one source per group.
 */
export function withGroupSource(sources: Record<string, string>, group: SourceKind, source: string): Record<string, string> {
  const next: Record<string, string> = {}
  for (const [g, value] of Object.entries(sources)) {
    if (g !== group) next[g] = value
  }
  if (source !== '') next[group] = source
  return next
}

/** The sources map for one source, as the API takes it: {} for '', else keyed by the source's group. */
export function sourcesOf(source: string): Record<string, string> {
  if (source === '') return {}
  const group = sourceKindOf(source)
  if (group === null) throw new Error(`${source} is not a source an item can own`)
  return { [group]: source }
}
