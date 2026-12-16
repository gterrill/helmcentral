import type { Pump } from '@/hooks/use-pumps-state'
import type { PumpRunEnd } from '@/hooks/use-pump-controls'

/** "45 s", "2 min", "1 min 12 s". The server's whole seconds, never rounded here. */
export function pumpDuration(seconds: number): string {
  const whole = Math.max(0, Math.round(seconds))
  if (whole < 60) return `${whole} s`
  const minutes = Math.floor(whole / 60)
  const rest = whole % 60
  return rest === 0 ? `${minutes} min` : `${minutes} min ${rest} s`
}

export const STARTED_AT_SWITCH_LINE = "Started at its own switch, so Helmcentral won't stop it for you."

/**
 * The state line of a pump the server has just read. The server's phase and
 * its counters, worded; nothing here is a clock of its own.
 */
export function pumpStateLine(pump: Pump): string {
  switch (pump.state) {
    case 'starting':
      return 'Starting…'
    case 'stopping':
      return 'Stopping…'
    case 'unknown':
      return "Can't read this pump's switch."
    case 'off':
      return pump.can_switch ? 'Off' : "Off. SignalK doesn't accept commands for this switch."
    case 'on': {
      if (!pump.has_current) return "On. This switch doesn't report current, so Helmcentral can't tell whether it's pumping."
      if (!pump.pumping) return 'On, but drawing no current.'
      if (sayingStartedAtSwitch(pump)) return `Pumping. ${STARTED_AT_SWITCH_LINE}`
      const run = pump.run
      return run?.stops_in_s != null ? `Pumping. Stops in ${pumpDuration(run.stops_in_s)}.` : 'Pumping.'
    }
  }
}

/**
 * What a screen reader is told about a pump: its phase and nothing that
 * counts. The countdown changes every second and is never announced.
 */
export function pumpAnnouncement(pump: Pump, live: boolean): string {
  const phase = (() => {
    if (!live) return 'live feed lost'
    if (pump.still_on) return 'still on'
    switch (pump.state) {
      case 'off': return 'off'
      case 'starting': return 'starting'
      case 'stopping': return 'stopping'
      case 'unknown': return "can't read the switch"
      case 'on':
        if (!pump.has_current) return 'on, current not reported'
        return pump.pumping ? 'pumping' : 'on, drawing no current'
    }
  })()
  return `${pump.name}: ${phase}`
}

/** True when the line above already says the run started at its own switch. */
export function sayingStartedAtSwitch(pump: Pump): boolean {
  return pump.state === 'on' && pump.has_current && pump.pumping && pump.run?.started_by === 'switch' && pump.run.stops_in_s === null
}

export const RUN_END_TEXT: Record<PumpRunEnd, string> = {
  stopped: 'Stopped',
  time_limit: 'Time limit',
  no_current: 'No current',
  switch: 'Stopped at its own switch',
  unconfirmed: 'Not confirmed',
}

export function runStartedText(startedBy: 'helmcentral' | 'switch'): string {
  return startedBy === 'switch' ? 'Started at its own switch' : 'Started in Helmcentral'
}

/** The Stop after field takes whole seconds from 10 to 600; empty is the default of 120 (saved as 0). */
export const PUMP_LIMIT_MIN_S = 10
export const PUMP_LIMIT_MAX_S = 600
export const PUMP_LIMIT_DEFAULT_S = 120
