/**
 * What a floorplan's lights are doing (ADR 0322 §4, §7). A light is judged on
 * its own state and level, and one that can't be judged is never "on".
 */
import type { FloorplanLight } from '@/lib/floorplan'
import { read, type FloorplanLive, type ShownReading } from '@/lib/floorplan-readings'

export type LightState =
  | { kind: 'on'; level: number }
  | { kind: 'off' }
  /** It can't be judged; `note` says why. */
  | { kind: 'silent'; note: string }

const MISMATCH: LightState = { kind: 'silent', note: "The plan doesn't match this circuit" }

/** The gauge-values keys a light reads: its state, then its level. */
export function lightPaths(light: FloorplanLight): [string, string] {
  return [`${light.path}.state`, `${light.path}.dimmingLevel`]
}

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
  return state.value === 0 || at === 0 ? { kind: 'off' } : { kind: 'on', level: at }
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
      // Never "0%" for a light that is on.
      return { ...row, text: light.dimmable ? `${Math.max(1, Math.round(state.level * 100))}%` : 'On' }
    case 'off':
      return { ...row, text: 'Off' }
    case 'silent':
      return { ...row, text: '—', note: state.note }
  }
}
