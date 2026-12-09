/**
 * Part of (ADR 0314): an equipment item may sit physically inside one larger
 * item, such as a starter battery inside its engine. The server refuses a loop;
 * these helpers keep the editor from offering one.
 */

import type { EquipmentItem } from '@/hooks/use-inventory'

/** The fields these helpers read, so a caller may hold less than a whole item. */
export type PartOfItem = Pick<EquipmentItem, 'id' | 'name' | 'part_of'>

const byName = (a: PartOfItem, b: PartOfItem) => a.name.localeCompare(b.name) || a.id.localeCompare(b.id)

/** The items directly part of id, by name. */
export function partsOf<T extends PartOfItem>(items: readonly T[], id: string): T[] {
  return items.filter((i) => i.part_of === id).sort(byName)
}

/**
 * The items id may be made part of, by name: every item but id itself and the
 * items inside it, which would make a loop. The Vessel is a choice.
 */
export function partOfChoices<T extends PartOfItem>(items: readonly T[], id: string): T[] {
  const inside = new Set<string>([id])
  // Grow the set until no item is part of something already in it. The set stops
  // a loop that is already stored from running forever.
  for (let grew = true; grew;) {
    grew = false
    for (const i of items) {
      if (i.part_of !== null && inside.has(i.part_of) && !inside.has(i.id)) {
        inside.add(i.id)
        grew = true
      }
    }
  }
  return items.filter((i) => !inside.has(i.id)).sort(byName)
}
