import type { EquipmentKindId } from '@/lib/engine-profiles'
import type { SourceKind } from '@/lib/vessel-settings'

/** One row of GET /api/equipment-kinds: the kinds in the order the editor offers them. */
export interface EquipmentKind {
  kind: EquipmentKindId
  label: string
  generic_profile_id: string
  /** Held back for the Vessel: no ordinary item can be given it. */
  reserved: boolean
}

/** The built-in profiles have ids of the form generic.<kind>. */
export function isGenericProfileId(id: string): boolean {
  return id.startsWith('generic.')
}

/**
 * The kind an item reporting from a source group is, or null when the group
 * says nothing (a switch, an AC meter or a temperature sensor). Mirrors nothing on the server, which never fills a
 * kind in from the source: the editor offers it as a hint, and Create item
 * sends the matching generic profile.
 */
export function kindForSourceGroup(group: SourceKind | '' | undefined): EquipmentKindId | null {
  switch (group) {
    case 'engine':
    case 'battery':
    case 'alternator':
    case 'generator':
    case 'tank':
    case 'charger':
    case 'inverter':
      return group
    case 'solar':
      return 'solar_charger'
    default:
      return null
  }
}

/** The generic profile id for a source group, or '' when the group maps to no kind. */
export function genericProfileForSourceGroup(group: SourceKind | '' | undefined): string {
  const kind = kindForSourceGroup(group)
  return kind === null ? '' : `generic.${kind}`
}
