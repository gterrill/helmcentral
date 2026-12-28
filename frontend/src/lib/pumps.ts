import type { Pump } from '@/hooks/use-pumps-state'
import type { PumpAction, PumpRunEnd } from '@/hooks/use-pump-controls'

/** "45 s", "2 min", "1 min 12 s". The server's whole seconds, never rounded here. */
export function pumpDuration(seconds: number): string {
  const whole = Math.max(0, Math.round(seconds))
  if (whole < 60) return `${whole} s`
  const minutes = Math.floor(whole / 60)
  const rest = whole % 60
  return rest === 0 ? `${minutes} min` : `${minutes} min ${rest} s`
}

/** "8.2 A": always one decimal, and a tiny draw stays what it is. */
export function pumpAmps(amps: number): string {
  return `${amps.toFixed(1)} A`
}

/** "1:12", the time left as the tank row has room for it. */
export function pumpClock(seconds: number): string {
  const whole = Math.max(0, Math.round(seconds))
  return `${Math.floor(whole / 60)}:${String(whole % 60).padStart(2, '0')}`
}

/** "8.2 amps, 1 minute 12 seconds left", for a screen reader; "on" where the switch reports no current. */
export function pumpFiguresSpoken(amps: number | null, secondsLeft: number | null): string {
  const drawing = amps === null ? 'on' : `${amps.toFixed(1)} amps`
  if (secondsLeft === null) return drawing
  const whole = Math.max(0, Math.round(secondsLeft))
  const unit = (n: number, word: string) => (n === 0 ? '' : `${n} ${word}${n === 1 ? '' : 's'}`)
  const time = [unit(Math.floor(whole / 60), 'minute'), unit(whole % 60, 'second')].filter(Boolean).join(' ')
  return `${drawing}, ${time || '0 seconds'} left`
}

export const STARTED_AT_SWITCH_LINE = "Started at its own switch, so Helmcentral won't stop it for you."
export const STILL_ON_LINE = 'Still on, or not confirmed off. Stop it at its own switch.'
export const VIEW_ONLY_LINE = "View only: this sign-in can't switch the pump."
export const UNREADABLE_LINE = "Can't read this pump's switch."
export const NO_COMMANDS_LINE = "SignalK doesn't accept commands for this switch."

/**
 * What a pump offers. Start needs a state we can vouch for: off, read just now,
 * on a switch that takes commands. Stop is never gated on what we think we
 * know: with the feed lost, or the switch unreadable, it is the one thing worth
 * offering. Both can be true (off with a run still open).
 */
export function pumpActions(pump: Pump, live: boolean, readOnly: boolean): { start: boolean; stop: boolean } {
  return {
    start: !readOnly && live && pump.can_switch && pump.state === 'off',
    stop: !readOnly && (!live || pump.state !== 'off' || pump.run !== null),
  }
}

/** Stop is held back only while a stop is already under way. A pending start never holds it. */
export function pumpStopBusy(pump: Pump, live: boolean, pending: PumpAction | null): boolean {
  return pending === 'stop' || (live && pump.state === 'stopping')
}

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
      return UNREADABLE_LINE
    case 'off':
      return pump.can_switch ? 'Off' : `Off. ${NO_COMMANDS_LINE}`
    case 'on': {
      if (!pump.has_current) return "On. This switch doesn't report current, so Helmcentral can't tell whether it's pumping."
      if (!pump.pumping) return 'On, but drawing no current.'
      const pumping = pump.current_a === null ? 'Pumping.' : `Pumping, ${pumpAmps(pump.current_a)}.`
      if (sayingStartedAtSwitch(pump)) return `${pumping} ${STARTED_AT_SWITCH_LINE}`
      const run = pump.run
      return run?.stops_in_s != null ? `${pumping} Stops in ${pumpDuration(run.stops_in_s)}.` : pumping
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

/** A run Helmcentral didn't start and won't stop. */
export function runsUntilSwitchedOff(pump: Pump): boolean {
  return pump.run?.started_by === 'switch' && pump.run.stops_in_s === null
}

/** True when the line above already says the run started at its own switch. */
export function sayingStartedAtSwitch(pump: Pump): boolean {
  return pump.state === 'on' && pump.has_current && pump.pumping && runsUntilSwitchedOff(pump)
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

/** The pumps on a tank. The server joins them by the tank's id; an empty id joins nothing. */
export function pumpsOnTank(pumps: readonly Pump[], tankId: string): Pump[] {
  return tankId === '' ? [] : pumps.filter((pump) => pump.tank_id === tankId)
}

/**
 * What a tank says of its pumps, or nothing. A lost pumps stream or a level
 * that can't be read shows no pumping: neither can vouch for it. Still on is
 * the pump's own alarm and does not wait for the level.
 */
export function tankPumpRun(tankPumps: readonly Pump[], live: boolean, levelKnown: boolean): 'still_on' | 'pumping' | null {
  if (!live) return null
  if (tankPumps.some((pump) => pump.still_on)) return 'still_on'
  return levelKnown && tankPumps.some((pump) => pump.pumping) ? 'pumping' : null
}
