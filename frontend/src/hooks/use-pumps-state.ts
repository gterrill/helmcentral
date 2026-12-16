import { useCallback, useMemo } from 'react'

import { useTelemetryStatus } from '@/hooks/use-telemetry-stream'
import { createTelemetryStore, keepUnchangedItems, type TelemetryUpdate } from '@/lib/telemetry-store'
import { sameJSON } from '@/lib/same-value'

export type PumpPhase = 'off' | 'starting' | 'on' | 'stopping' | 'unknown'

/** The run the server is keeping for a pump: who started it and the server's own clock for it. */
export interface PumpRun {
  started_by: 'helmcentral' | 'switch'
  /** Null when Helmcentral did not see the start. */
  elapsed_s: number | null
  /** Null for a run Helmcentral will not limit. */
  stops_in_s: number | null
}

/** One pump, as GET /api/pumps and the `pumps-state` event send it. */
export interface Pump {
  item_id: string
  name: string
  tank_item_id: string
  tank_name: string
  /** The same id as a tank in `tanks-state`; '' when that tank has no level source id. */
  tank_id: string
  state: PumpPhase
  /** On and drawing current; always false when the switch reports no current. */
  pumping: boolean
  has_current: boolean
  current_a: number | null
  run: PumpRun | null
  can_switch: boolean
  limit_s: number
  /** A finished sentence about the last start or stop; '' when none. */
  message: string
  message_tone: '' | 'info' | 'error'
  /** The "still on" or "may still be on" alarm is standing. */
  still_on: boolean
}

export interface PumpsStateValue {
  pumps: Pump[]
  /** Why the pumps cannot be listed. */
  error: string | null
}

const INITIAL: PumpsStateValue = { pumps: [], error: null }
const PHASES: readonly string[] = ['off', 'starting', 'on', 'stopping', 'unknown']

function isNullableNumber(value: unknown): boolean {
  return value === null || (typeof value === 'number' && Number.isFinite(value))
}

function isRun(run: unknown): boolean {
  if (run === null) return true
  const r = run as Partial<PumpRun> | undefined
  return typeof r === 'object' && (r.started_by === 'helmcentral' || r.started_by === 'switch') && isNullableNumber(r.elapsed_s) && isNullableNumber(r.stops_in_s)
}

/** The server sends every field of every pump, so a record missing one is dropped, not repaired. */
function isPump(p: Partial<Pump>): p is Pump {
  return typeof p.item_id === 'string' && typeof p.name === 'string' && typeof p.tank_item_id === 'string' &&
    typeof p.tank_name === 'string' && typeof p.tank_id === 'string' && typeof p.state === 'string' && PHASES.includes(p.state) &&
    typeof p.pumping === 'boolean' && typeof p.has_current === 'boolean' && isNullableNumber(p.current_a) &&
    isRun(p.run) && typeof p.can_switch === 'boolean' && typeof p.limit_s === 'number' && Number.isFinite(p.limit_s) &&
    typeof p.message === 'string' && (p.message_tone === '' || p.message_tone === 'info' || p.message_tone === 'error') &&
    typeof p.still_on === 'boolean'
}

/*
 * One store for the `pumps-state` event (1 s). A pump that reads the same keeps
 * its object; a run's elapsed and stops-in counters come from the server each
 * second, so a running pump changes every tick and an idle one never does.
 */
function applyPumpsState(previous: PumpsStateValue, payload: unknown): TelemetryUpdate<PumpsStateValue> | null {
  const data = payload as { pumps?: Partial<Pump>[]; error?: unknown }
  const list = Array.isArray(data.pumps) ? data.pumps : []
  const pumps = keepUnchangedItems(previous.pumps, list.filter(isPump), (p) => p.item_id, sameJSON)
  const error = typeof data.error === 'string' && data.error !== '' ? data.error : null
  if (pumps === previous.pumps && error === previous.error) return null
  return { state: { pumps, error } }
}

const store = createTelemetryStore('pumps-state', INITIAL, applyPumpsState)

const selectAll = (state: PumpsStateValue) => state

/**
 * The pumps. `loading` until the first event; `live` while the stream is
 * connected and the server has been heard, so a panel never shows an old
 * state as current.
 */
export function usePumpsState() {
  const heard = store.useHeardSelector(selectAll)
  const status = useTelemetryStatus()
  return useMemo(() => ({
    pumps: (heard ?? INITIAL).pumps,
    error: (heard ?? INITIAL).error,
    loading: heard === null,
    live: heard !== null && status === 'connected',
  }), [heard, status])
}

/** One pump by its equipment item id; null when the server does not list it. */
export function usePump(itemId: string) {
  const select = useCallback((state: PumpsStateValue) => state.pumps.find((p) => p.item_id === itemId) ?? null, [itemId])
  const found = store.useHeardSelector(select)
  const all = usePumpsState()
  return { pump: found, loading: all.loading, live: all.live, error: all.error }
}
