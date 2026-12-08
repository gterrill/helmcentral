/**
 * The hot water heater's wire shapes (backend/hot_water.go) and the words the
 * tile and the settings section use for them. Reasons and event texts are the
 * server's own; this file only trims them for the places they are shown.
 */

export type HotWaterState = 'not_set_up' | 'starting' | 'on' | 'off' | 'unknown' | 'unavailable'

export type HotWaterMode = 'auto' | 'on' | 'off'

export interface HotWaterProblem {
  id: string
  title: string
  body: string
}

export interface HotWaterEvent {
  id: number
  at: string
  kind: string
  text: string
}

export interface HotWaterStatus {
  state: HotWaterState
  want: boolean
  reason: string
  text: string
  mode: HotWaterMode
  mode_source?: 'operator' | 'outside'
  override_until: string | null
  /** How long the manual On was asked to run; 0 when none is running. */
  override_minutes: number
  on_shore: boolean
  pending: boolean
  problems: HotWaterProblem[]
  events: HotWaterEvent[]
  /** The relay's last reading; null when it can't be read. */
  relay_on?: boolean | null
  /** True when the heater item holds a temperature sensor; the tile shows a tank line only then. */
  has_temperature_sensor?: boolean
  /** The sensor's last fresh reading in kelvin; null when it has none. */
  water_temperature?: number | null
}

/** The timings of the heater's rules, in the units the page shows. */
export interface HotWaterSettings {
  on_after_minutes: number
  off_after_minutes: number
  min_off_minutes: number
  morning_time: string
  morning_run_minutes: number
  floor_percent: number
  manual_run_minutes: number
  shore_gone_seconds: number
  stale_after_minutes: number
}

/** The longest a press of On may run. The same number as hotWaterManualMaxMinutes in backend/hot_water.go, which is what the server enforces. */
export const MANUAL_MAX_MINUTES = 480

/** The reason without its "On: " or "Off: " lead, which the tile's header already says. */
export function reasonText(text: string): string {
  const stripped = text.replace(/^(On|Off):\s*/, '')
  return stripped === '' ? '' : stripped.charAt(0).toUpperCase() + stripped.slice(1)
}

/** A log line without the "On: " and "Off: " inside it ("Heater switched on. On: shore power" -> "Heater switched on – shore power"). */
export function eventText(text: string): string {
  return text.replace(/\.\s(On|Off):\s/, ' – ')
}

export type EventSource = 'Auto' | 'Helm' | 'Outside' | 'Fault' | 'Settings'

/** Who made a change: the rules, someone at the helm, someone at the switch outside Helmcentral. */
export function eventSource(event: HotWaterEvent): EventSource {
  switch (event.kind) {
    case 'manual_on':
    case 'manual_off':
      return 'Helm'
    case 'outside':
      return 'Outside'
    case 'write_failed':
      return 'Fault'
    case 'settings':
      return 'Settings'
    case 'mode_auto':
      return event.text.startsWith('Back on Auto') ? 'Helm' : 'Auto'
    case 'on':
    case 'off':
      return /by hand/i.test(event.text) ? 'Helm' : 'Auto'
    default:
      return 'Auto'
  }
}

export interface HotWaterSettingField {
  key: Exclude<keyof HotWaterSettings, 'morning_time'>
  label: string
  unit: string
  min: number
  max: number
  help: string
}

/** The numeric settings in the order they are shown, with the bounds the server enforces. */
export const HOT_WATER_SETTING_FIELDS: HotWaterSettingField[] = [
  { key: 'on_after_minutes', label: 'Charging before it comes on', unit: 'min', min: 1, max: 120, help: 'How long the batteries must be charging, away from shore power, before the heater comes on.' },
  { key: 'off_after_minutes', label: 'Not charging before it goes off', unit: 'min', min: 1, max: 240, help: 'How long nothing may be charging, away from shore power, before the heater goes off.' },
  { key: 'min_off_minutes', label: 'Rest after an automatic off', unit: 'min', min: 0, max: 240, help: 'The heater stays off this long after Auto switches it off. Shore power and a press of On skip it.' },
  { key: 'morning_run_minutes', label: 'Morning run length', unit: 'min', min: 1, max: 480, help: 'How long the morning run lasts.' },
  { key: 'floor_percent', label: 'House bank floor', unit: '%', min: 0, max: 100, help: 'Away from shore power the heater is cut at or below this charge, whatever else wants it on.' },
  { key: 'manual_run_minutes', label: 'Manual On, when no time is given', unit: 'min', min: 1, max: MANUAL_MAX_MINUTES, help: 'How long a heater switched on at its own switch, outside Helmcentral, runs. The 1 h and 2 h buttons set their own.' },
  { key: 'shore_gone_seconds', label: 'Shore power gone after', unit: 's', min: 0, max: 3600, help: 'How long the shore charger must be out of its charging stages before the boat counts as off shore power.' },
  { key: 'stale_after_minutes', label: 'A reading counts as missing after', unit: 'min', min: 1, max: 1440, help: 'How old a reading may be before the heater stops trusting it.' },
]

/**
 * Everything about the heater the operator chooses, as GET and PUT
 * /api/hot-water/setup carry it: the heater's switch item, the solar chargers
 * to watch, and the timings.
 */
export interface HotWaterSetup extends HotWaterSettings {
  /** The id of the switch item that powers the heater; empty until chosen. */
  hot_water_heater: string
  /** In a save only: a switch source no item owns. The save makes the "Hot water heater" item for it and sets it as the heater. */
  hot_water_heater_source?: string
  solar_items_to_watch: string[]
}

/** What the server answers: the setup, with the switch item's name and source beside its id. Read-only; a save never sends them. */
export interface HotWaterSetupView extends HotWaterSetup {
  heater_name: string
  heater_source: string
  /** The heater item's temperature sensor, '' when it has none. Assigned in Discovery, so a save never sends it. */
  heater_temperature_source?: string
}

export type HotWaterSetupField = keyof HotWaterSetup

/** The settings as typed: text, so a half-typed number is not rewritten under the cursor. */
export type HotWaterSettingsDraft = Record<keyof HotWaterSettings, string>

/** The setup as edited: the timings as typed, the heater's switch item and the chargers as chosen. */
export interface HotWaterSetupDraft extends HotWaterSettingsDraft {
  hot_water_heater: string
  /** A switch chosen from the boat that has no item yet; the item is made when the setup is saved. '' when the heater is an item. */
  hot_water_heater_source: string
  solar_items_to_watch: string[]
}

export function toSetupDraft(s: HotWaterSetup): HotWaterSetupDraft {
  return { ...toSettingsDraft(s), hot_water_heater: s.hot_water_heater, hot_water_heater_source: '', solar_items_to_watch: [...s.solar_items_to_watch] }
}

export function fromSetupDraft(d: HotWaterSetupDraft): HotWaterSetup {
  const setup: HotWaterSetup = { ...fromSettingsDraft(d), hot_water_heater: d.hot_water_heater, solar_items_to_watch: [...d.solar_items_to_watch] }
  if (d.hot_water_heater_source !== '') setup.hot_water_heater_source = d.hot_water_heater_source
  return setup
}

export function toSettingsDraft(s: HotWaterSettings): HotWaterSettingsDraft {
  return {
    on_after_minutes: String(s.on_after_minutes),
    off_after_minutes: String(s.off_after_minutes),
    min_off_minutes: String(s.min_off_minutes),
    morning_time: s.morning_time,
    morning_run_minutes: String(s.morning_run_minutes),
    floor_percent: String(s.floor_percent),
    manual_run_minutes: String(s.manual_run_minutes),
    shore_gone_seconds: String(s.shore_gone_seconds),
    stale_after_minutes: String(s.stale_after_minutes),
  }
}

/** The first problem with a draft in the operator's words, by field; empty when it can be saved. */
export function settingsDraftErrors(d: HotWaterSettingsDraft): Partial<Record<keyof HotWaterSettings, string>> {
  const errors: Partial<Record<keyof HotWaterSettings, string>> = {}
  for (const f of HOT_WATER_SETTING_FIELDS) {
    const text = d[f.key].trim()
    const n = Number(text)
    const whole = f.key !== 'floor_percent'
    if (text === '' || !Number.isFinite(n) || (whole && !Number.isInteger(n)) || n < f.min || n > f.max) {
      errors[f.key] = `${f.label} must be ${whole ? 'a whole number, ' : ''}${f.min} to ${f.max} ${f.unit === '%' ? 'percent' : f.unit === 's' ? 'seconds' : 'minutes'}.`
    }
  }
  if (!/^([01][0-9]|2[0-3]):[0-5][0-9]$/.test(d.morning_time)) errors.morning_time = 'The morning run time must be a time of day such as 07:00.'
  return errors
}

export function fromSettingsDraft(d: HotWaterSettingsDraft): HotWaterSettings {
  return {
    on_after_minutes: Number(d.on_after_minutes),
    off_after_minutes: Number(d.off_after_minutes),
    min_off_minutes: Number(d.min_off_minutes),
    morning_time: d.morning_time,
    morning_run_minutes: Number(d.morning_run_minutes),
    floor_percent: Number(d.floor_percent),
    manual_run_minutes: Number(d.manual_run_minutes),
    shore_gone_seconds: Number(d.shore_gone_seconds),
    stale_after_minutes: Number(d.stale_after_minutes),
  }
}

/** A switch's state path the server would accept as the heater's switch: electrical.switches.<id>.state with plain, non-empty segments (backend hotWaterRelayRe and plainPathSegments). */
export function isSavableRelayPath(path: string): boolean {
  return /^electrical\.switches\.[A-Za-z0-9_.-]+\.state$/.test(path) && path.split('.').every((segment) => segment !== '')
}

/** The source an item owns for a switch's state path: electrical.switches.<id>.state gives electrical.switches.<id>. */
export function switchSourceOfStatePath(path: string): string {
  return path.slice(0, -'.state'.length)
}
