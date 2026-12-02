/**
 * First-run setup status (GET /api/setup/status). The server works out the
 * steps from live state; the Settings checklist and the dashboard line only
 * draw them. Mirrors backend/setup_status.go field-for-field.
 */

export type SetupStepState = 'done' | 'todo' | 'blocked'

export interface SetupStep {
  id: string
  title: string
  state: SetupStepState
  detail: string
  /** Where the step lands: a Settings section id and the DOM id of the control inside it. */
  target: { section: string; control: string }
  /** An optional step is offered but never holds setup open. Absent on older servers. */
  optional?: boolean
  /** The dashboard line shows this step even when setup is complete, while it waits on an answer. */
  announce?: boolean
  /** Present on the "New on the boat" step (id new_gear). */
  new_gear?: NewGearDetail
}

/** One source the boat reports steadily that no item owns. */
export interface NewGearSource {
  /** The source: propulsion.2, electrical.switches.gx.gxInternalRelay2. */
  path: string
  /** The source group: engine, battery, switch... */
  kind: string
  /** The group in the operator's word: engine, solar controller, switch. */
  kind_label: string
}

export interface NewGearDetail {
  sources: NewGearSource[]
  /** Paths the operator said Ignore to, so one can be asked about again. */
  ignored: string[]
  /** The hot water heater already has its switch, so it is not offered as an answer. */
  heater_set_up: boolean
  /** Why the answers can't be given now; absent when they can. */
  answers_blocked?: string
}

export const NEW_GEAR_STEP_ID = 'new_gear'

/** The "New on the boat" step, or null when the server did not send it. */
export function newGearStep(status: SetupStatus): SetupStep | null {
  return status.steps.find((s) => s.id === NEW_GEAR_STEP_ID) ?? null
}

/** The optional steps the dashboard line shows when setup is complete: those waiting on an answer. */
export function announcedSetupSteps(status: SetupStatus): SetupStep[] {
  return status.steps.filter((s) => s.optional && s.announce === true && s.state === 'todo')
}

const KIND_OF_PREFIX: Array<[string, string, string]> = [
  ['propulsion.', 'engine', 'engine'],
  ['electrical.batteries.', 'battery', 'battery'],
  ['electrical.alternator.', 'alternator', 'alternator'],
  ['electrical.solar.', 'solar', 'solar controller'],
  ['tanks.', 'tank', 'tank'],
  ['electrical.generator.', 'generator', 'generator'],
  ['electrical.chargers.', 'charger', 'charger'],
  ['electrical.inverters.', 'inverter', 'inverter'],
  ['electrical.switches.', 'switch', 'switch'],
]

/** A source as a row shows it, worked out from its path alone: an ignored path has no kind sent with it. */
export function newGearSourceOfPath(path: string): NewGearSource {
  const hit = KIND_OF_PREFIX.find(([prefix]) => path.startsWith(prefix))
  return { path, kind: hit?.[1] ?? '', kind_label: hit?.[2] ?? '' }
}

/** A source's short name for a row: its path without the group prefix, "gx.gxInternalRelay2". */
export function newGearSourceName(source: NewGearSource): string {
  return source.path.replace(/^(propulsion|electrical\.(batteries|alternator|solar|generator|chargers|inverters|switches)|tanks)\./, '')
}

export interface SetupStatus {
  steps: SetupStep[]
  complete: boolean
}

export const emptySetupStatus: SetupStatus = { steps: [], complete: false }

/** The steps that hold setup open: everything but the optional ones. */
export function requiredSetupSteps(status: SetupStatus): SetupStep[] {
  return status.steps.filter((s) => !s.optional)
}

/** The first required step still to do, or null when nothing is waiting. */
export function nextSetupStep(status: SetupStatus): SetupStep | null {
  return requiredSetupSteps(status).find((s) => s.state === 'todo') ?? null
}

/** Required steps done; optional steps are neither counted nor part of the total. */
export function doneSetupCount(status: SetupStatus): number {
  return requiredSetupSteps(status).filter((s) => s.state === 'done').length
}

/** A concrete verb for each step's button. */
export const SETUP_ACTION_LABELS: Record<string, string> = {
  connection: 'Check the connection',
  engines: 'Assign engines',
  house_bank: 'Choose the house bank',
  power: 'Choose power sources',
  passage_limits: 'Set limits',
  new_gear: 'Review',
}

// A control to focus once Settings has drawn it. The dashboard line and the
// tiles ask for it, then navigate. The SignalK section acts on it when it
// mounts, and when a request arrives while it is already mounted. A request
// is good for five seconds: an old one must not steal focus later.
const REQUEST_TTL_MS = 5000
let pending: { control: string; at: number } | null = null
const listeners = new Set<() => void>()

export function requestSetupFocus(control: string): void {
  pending = { control, at: Date.now() }
  listeners.forEach((l) => l())
}

/** Calls cb whenever a focus request is made. Returns the unsubscribe. */
export function subscribeSetupFocus(cb: () => void): () => void {
  listeners.add(cb)
  return () => {
    listeners.delete(cb)
  }
}

/** The live request, or null; an expired one is cleared. Does not consume it: a mount effect can run twice (StrictMode). */
export function peekPendingSetupFocus(): string | null {
  if (pending === null) return null
  if (Date.now() - pending.at > REQUEST_TTL_MS) {
    pending = null
    return null
  }
  return pending.control
}

export function clearPendingSetupFocus(): void {
  pending = null
}

/** Scrolls to and focuses the control with this DOM id. False when it is not drawn (yet). */
export function focusSetupControl(control: string): boolean {
  const el = document.getElementById(control)
  if (!el) return false
  el.scrollIntoView?.({ block: 'center' })
  el.focus({ preventScroll: true })
  return true
}
