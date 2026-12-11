import { isBesideGroup } from '@/lib/equipment-sources'
import { SOURCE_KIND_NOUNS, sourceKindOf, type DiscoveryItemRef, type SourceKind, type VesselDiscoveryResponse } from '@/lib/vessel-settings'

/** "AC meters", "temperature sensors": the plural of an extra group's noun. */
function extraPlural(group: SourceKind): string {
  return `${SOURCE_KIND_NOUNS[group]}s`
}

/** "AC meter", "Temperature sensor": the noun of an extra group at the start of a sentence. */
function capitalised(text: string): string {
  return text.startsWith('AC ') ? text : text.charAt(0).toUpperCase() + text.slice(1)
}

/** The item that owns source in what the boat reports, if any. */
export function sourceOwner(discovery: VesselDiscoveryResponse, source: string): DiscoveryItemRef | null {
  return discovery.groups.flatMap((g) => g.rows).find((r) => r.source === source)?.item ?? null
}

/**
 * What saving an item will do to the item that owns the source it picked.
 * The taken source's group decides the slot: a take into a group the taker
 * already holds is a swap, which hands the owner this item's old source in that
 * group, and a take into an empty slot is a move, which leaves the owner with
 * none there. The server applies the same rule, one take per save.
 */
export interface SourceTakePlan {
  mode: 'swap' | 'move'
  /** The group of the taken source: the owner's slot that changes. */
  group: SourceKind
  ownerId: string
  ownerName: string
  /** What a move would clear from the owner: bank or tank figures. */
  ownerFigures: 'bank' | 'tank' | null
  newSource: string
  oldSource: string
}

/**
 * The take the draft stages, or null when it stages none. `newSources` is what
 * the draft would hold, `oldSources` what the item holds now; the one source in
 * `newSources` that `takeFrom` owns is the one taken.
 */
export function sourceTakePlan(
  takeFrom: string | undefined,
  newSources: Record<string, string>,
  oldSources: Record<string, string>,
  discovery: VesselDiscoveryResponse,
): SourceTakePlan | null {
  if (!takeFrom) return null
  for (const [key, newSource] of Object.entries(newSources)) {
    if (newSource === '') continue
    const owner = sourceOwner(discovery, newSource)
    if (!owner || owner.id !== takeFrom) continue
    const group = sourceKindOf(newSource)
    if (group === null || group !== key) continue
    const oldSource = oldSources[group] ?? ''
    return {
      mode: oldSource !== '' ? 'swap' : 'move',
      group,
      ownerId: owner.id,
      ownerName: owner.name,
      ownerFigures: owner.figures ?? null,
      newSource,
      oldSource,
    }
  }
  return null
}

/** What the owner is left without after a move: "no AC meter" for a group an item holds beside another source, else "no source of its own", since the owner may still hold one of those. */
function withoutWords(group: SourceKind): string {
  return isBesideGroup(group) ? `no ${SOURCE_KIND_NOUNS[group]}` : 'no source of its own'
}

/** The sentence the Save bar shows while the swap or move is staged. */
export function sourceTakeMessage(plan: SourceTakePlan, itemName: string): string {
  const name = itemName.trim() === '' ? 'This item' : itemName.trim()
  if (plan.mode === 'swap') {
    const what = isBesideGroup(plan.group) ? extraPlural(plan.group) : 'sources'
    return `Swap ${what} with ${plan.ownerName}. ${name} gets ${plan.newSource}, ${plan.ownerName} gets ${plan.oldSource}.`
  }
  const loses = plan.ownerFigures ? ` and loses its ${plan.ownerFigures} figures` : ''
  return `Move ${plan.newSource} from ${plan.ownerName}. ${plan.ownerName} will have ${withoutWords(plan.group)}${loses}.`
}

export function sourceTakeLabel(plan: SourceTakePlan): string {
  if (isBesideGroup(plan.group)) return plan.mode === 'swap' ? `Swap ${extraPlural(plan.group)}` : `Move ${SOURCE_KIND_NOUNS[plan.group]}`
  return plan.mode === 'swap' ? 'Swap sources' : 'Move source'
}

export function sourceTakeToast(plan: SourceTakePlan): string {
  if (isBesideGroup(plan.group)) return plan.mode === 'swap' ? `${capitalised(extraPlural(plan.group))} swapped` : `${capitalised(SOURCE_KIND_NOUNS[plan.group])} moved`
  return plan.mode === 'swap' ? 'Sources swapped' : 'Source moved'
}
