import { DISCOVERY_KINDS, SOURCE_KINDS, SOURCE_KIND_NOUNS, sourceKindOf, type SourceKind } from '@/lib/vessel-settings'

/**
 * The groups an item holds beside its own source: an AC meter and a temperature
 * sensor. Mirrors extraSourceGroups in backend/vessel_sources.go. An item's own
 * source is the one in none of them, so nothing here may spell it "not the AC
 * meter".
 */
export const EXTRA_GROUPS: readonly SourceKind[] = ['ac', 'temperature']

/** Whether a source group is held beside an item's own source. */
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
}

/** The item's source in group, or '' when it holds none there. */
export function itemSource(item: HasSources, group: SourceKind): string {
  return item.sources[group] ?? ''
}

/**
 * The item's own source and its group, or null when it holds none: the one
 * outside every extra group. For the readers that have no group to ask for
 * (category, setup, the editor). A tile or lamp asks sourceFor, which takes
 * the group it reads.
 */
export function ownSource(item: HasSources): { group: SourceKind; source: string } | null {
  const entry = Object.entries(item.sources).find(([group]) => !isExtraGroup(group))
  if (entry === undefined) return null
  return { group: entry[0] as SourceKind, source: entry[1] }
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
 * The groups the editor's Add a source can offer an item holding `sources`: what
 * the server would still accept. One source outside the extra groups, and one
 * source in each extra group (mirrors checkSources in backend/equipment_source.go). A switch is
 * left out: Discovery never lists one, so there would be nothing to pick.
 */
export function addableGroups(sources: Record<string, string>): SourceKind[] {
  const own = Object.keys(sources).some((g) => !isExtraGroup(g))
  return DISCOVERY_KINDS.filter((group) => (isExtraGroup(group) ? sources[group] === undefined : !own))
}

/**
 * `sources` with the one in `group` set to `source`, or removed when ''. A
 * source outside the extra groups replaces the item's other own source, since
 * an item holds only one.
 */
export function withGroupSource(sources: Record<string, string>, group: SourceKind, source: string): Record<string, string> {
  const next: Record<string, string> = {}
  for (const [g, value] of Object.entries(sources)) {
    if (g === group || (!isExtraGroup(group) && !isExtraGroup(g))) continue
    next[g] = value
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
