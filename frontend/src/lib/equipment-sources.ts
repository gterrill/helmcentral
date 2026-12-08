import { DISCOVERY_KINDS, sourceKindOf, type SourceKind } from '@/lib/vessel-settings'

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
 * (tiles, lamps, pickers). An item holds one source plus an AC meter and a
 * temperature sensor until PR 8 (ADR 0314), which replaces this: a tile then names the reading it shows, and
 * the reading names its source.
 */
export function tileSource(item: HasSources): { group: SourceKind; source: string } | null {
  const entry = Object.entries(item.sources).find(([group]) => !isExtraGroup(group))
  if (entry === undefined) return null
  return { group: entry[0] as SourceKind, source: entry[1] }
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
