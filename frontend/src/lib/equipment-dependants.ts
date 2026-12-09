/**
 * What depends on an equipment item, as the server reports it
 * (GET /api/inventory/equipment/:id/dependants), and the one sentence that
 * says so before the operator unmaps or deletes the item.
 */

export interface DependantTile {
  page_id: string
  page_name: string
  tile_id: string
  title: string
}

export interface DependantRole {
  role: string
  label: string
}

export type DependantRuleKind = 'state_of_charge' | 'zone' | 'rule'

export interface DependantAlarmRule {
  id: string
  label: string
  kind: DependantRuleKind
}

export interface EquipmentDependants {
  item_id: string
  tiles: DependantTile[]
  roles: DependantRole[]
  alarm_rules: DependantAlarmRule[]
  features: string[]
  /** The items that are part of this one; only the whole-item answer lists them. */
  parts: DependantPart[]
}

export interface DependantPart {
  id: string
  name: string
}

export function hasDependants(d: EquipmentDependants): boolean {
  return d.tiles.length + d.roles.length + d.alarm_rules.length + d.features.length + d.parts.length > 0
}

/**
 * What a delete does to the item's parts: "Its part, Port starter battery,
 * becomes an item of its own." Empty when it has none.
 */
export function describeParts(d: EquipmentDependants): string {
  if (d.parts.length === 0) return ''
  if (d.parts.length === 1) return `Its part, ${d.parts[0].name}, becomes an item of its own.`
  return `Its ${d.parts.length} parts (${d.parts.map((p) => p.name).join(', ')}) become items of their own.`
}

function plural(n: number, one: string, many: string): string {
  return `${n} ${n === 1 ? one : many}`
}

/** A feature's name in running text: lower case, unless it opens with a name. */
function inSentence(label: string): string {
  if (/^(Mate|GNSS)\b/.test(label)) return label
  return label.charAt(0).toLowerCase() + label.slice(1)
}

function tileName(tile: DependantTile): string {
  // The ribbon is not on a page: its "page" is the ribbon itself.
  if (tile.tile_id === 'ribbon') return tile.page_name
  return `${tile.page_name}: ${tile.title}`
}

/**
 * "Used by 2 tiles (Underway: Port, Wall: Engines: Port), anchor auto-raise,
 * the engine checks, the House bank role, 3 state-of-charge alarm rules."
 * Empty when nothing depends on the item.
 */
export function describeDependants(d: EquipmentDependants): string {
  const parts: string[] = []
  if (d.tiles.length > 0) {
    parts.push(`${plural(d.tiles.length, 'tile', 'tiles')} (${d.tiles.map(tileName).join(', ')})`)
  }
  for (const feature of d.features) parts.push(inSentence(feature))
  for (const role of d.roles) parts.push(`the ${role.label} role`)
  const count = (kind: DependantRuleKind) => d.alarm_rules.filter((r) => r.kind === kind).length
  const soc = count('state_of_charge')
  if (soc > 0) parts.push(plural(soc, 'state-of-charge alarm rule', 'state-of-charge alarm rules'))
  const zones = count('zone')
  if (zones > 0) parts.push(plural(zones, 'gauge limit alarm', 'gauge limit alarms'))
  const rules = count('rule')
  if (rules > 0) parts.push(plural(rules, 'alarm rule', 'alarm rules'))
  return parts.length === 0 ? '' : `Used by ${parts.join(', ')}.`
}
