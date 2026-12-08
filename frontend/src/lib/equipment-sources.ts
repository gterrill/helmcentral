import { sourceKindOf, type SourceKind } from '@/lib/vessel-settings'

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
 * The item's one source and its group, or null when it holds none. For the
 * readers that have no group to ask for (tiles, lamps, pickers). An item holds
 * one source until AC meters arrive (PR 4c), and PR 8 replaces this: a tile
 * then names the reading it shows, and the reading names its source.
 */
export function tileSource(item: HasSources): { group: SourceKind; source: string } | null {
  const entries = Object.entries(item.sources)
  if (entries.length === 0) return null
  const [group, source] = entries[0]
  return { group: group as SourceKind, source }
}

/** The sources map for one source, as the API takes it: {} for '', else keyed by the source's group. */
export function sourcesOf(source: string): Record<string, string> {
  if (source === '') return {}
  const group = sourceKindOf(source)
  if (group === null) throw new Error(`${source} is not a source an item can own`)
  return { [group]: source }
}
