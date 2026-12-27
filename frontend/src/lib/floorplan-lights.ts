/**
 * What a floorplan's lights are doing (ADR 0322 §4, §7). A light is judged on
 * its own state and level, and one that can't be judged is never "on".
 */
import type { FloorplanLight } from '@/lib/floorplan'
import { read, type FloorplanLive, type ShownReading } from '@/lib/floorplan-readings'

export type LightState =
  | { kind: 'on'; level: number }
  /** `dimmedOut`: the switch is on and the level is 0, so it is dark all the same. */
  | { kind: 'off'; dimmedOut: boolean }
  /** It can't be judged; `note` says why. */
  | { kind: 'silent'; note: string }

const MISMATCH: LightState = { kind: 'silent', note: "The plan doesn't match this circuit" }

/** The gauge-values keys a light reads: its state, then its level. */
export function lightPaths(light: FloorplanLight): [string, string] {
  return [`${light.path}.state`, `${light.path}.dimmingLevel`]
}

/**
 * `floorplanLightState` in backend/floorplan_switch.go repeats this, to check a
 * command before it goes: change them together.
 */
export function lightState(light: FloorplanLight, live: Pick<FloorplanLive, 'values' | 'ages'>): LightState {
  const [statePath, levelPath] = lightPaths(light)
  const state = read(live, statePath)
  if ('note' in state) return { kind: 'silent', note: state.note }
  if (state.value !== 0 && state.value !== 1) return { kind: 'silent', note: 'No reading' }

  const level = read(live, levelPath)
  let at = 1
  if (light.dimmable) {
    // A level that was sent but can't be read now is a reading gone quiet; one
    // never sent, or out of range, says the circuit isn't what the plan says.
    const sent = (live.values[levelPath] ?? null) !== null || (live.ages[levelPath] ?? null) !== null
    if ('note' in level) return sent ? { kind: 'silent', note: level.note } : MISMATCH
    if (level.value < 0 || level.value > 1) return MISMATCH
    at = level.value
  } else if ('value' in level) {
    // Only a level that can be read counts: an old one is ignored.
    return MISMATCH
  }
  if (state.value === 0) return { kind: 'off', dimmedOut: false }
  return at === 0 ? { kind: 'off', dimmedOut: true } : { kind: 'on', level: at }
}

/** What one press asks for. A level is 0.01 to 1. */
export type LightCommand = { on: boolean } | { level: number }

/** How far a reading may be from the level asked for, in percentage points. */
const LEVEL_TOLERANCE = 1.5

/** Whether the reading is what the command asked for. A light that can't be read never is. */
export function agreesWith(command: LightCommand, state: LightState): boolean {
  if ('level' in command) {
    // The allowance for the arithmetic: 0.615 - 0.6 is a hair over 0.015.
    return state.kind === 'on' && Math.abs(state.level - command.level) * 100 <= LEVEL_TOLERANCE + 1e-9
  }
  if (command.on) return state.kind === 'on'
  return state.kind === 'off' && !state.dimmedOut
}

/** A lit level as it is shown: never 0% for a light that is on. */
export function levelPercent(level: number): number {
  return Math.max(1, Math.round(level * 100))
}

/** How near a lamp a tap must land, in CSS px of the picture as laid out. */
export const TAP_RADIUS = 22

/**
 * The nearest lamp to a tap, or null. `tap` and `rect` are on the screen; the
 * distance is measured in the box's layout size, because a wall display and the
 * hero row scale what they draw. A wall display hung upside down turns it too.
 */
export function lampAt(
  tap: { x: number; y: number },
  rect: { left: number; top: number; width: number; height: number },
  layout: { w: number; h: number },
  upsideDown: boolean,
  lights: readonly { lamps: readonly (readonly [number, number])[] }[],
): { light: number; lamp: number } | null {
  if (rect.width <= 0 || rect.height <= 0) return null
  let x = (tap.x - rect.left) / rect.width
  let y = (tap.y - rect.top) / rect.height
  if (upsideDown) [x, y] = [1 - x, 1 - y]
  let best: { light: number; lamp: number } | null = null
  let nearest = TAP_RADIUS
  lights.forEach(({ lamps }, light) => lamps.forEach(([lx, ly], lamp) => {
    const away = Math.hypot((x - lx) * layout.w, (y - ly) * layout.h)
    if (away <= nearest) {
      best = { light, lamp }
      nearest = away
    }
  }))
  return best
}

/** What the tile's header says of its lights, or null for a plan with none. */
export function lightsSummary(states: readonly LightState[]): string | null {
  if (states.length === 0) return null
  const silent = states.filter((s) => s.kind === 'silent').length
  if (silent === states.length) return 'Lights not reporting'
  const on = states.filter((s) => s.kind === 'on').length
  const count = `${on} light${on === 1 ? '' : 's'} on`
  if (silent > 0) return `${on === 0 ? 'No lights on' : count}, ${silent} silent`
  return on === 0 ? 'All lights off' : count
}

/** A light's row in the list, in the shape a reading's row is drawn from. */
export function showLight(light: FloorplanLight, state: LightState): ShownReading {
  const row = { name: light.label, big: false }
  switch (state.kind) {
    case 'on':
      return { ...row, text: light.dimmable ? `${levelPercent(state.level)}%` : 'On' }
    case 'off':
      return { ...row, text: 'Off' }
    case 'silent':
      return { ...row, text: '—', note: state.note }
  }
}
