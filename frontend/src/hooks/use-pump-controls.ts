import { PRESS_TIMEOUT_MS } from '@/hooks/use-hot-water'
import { apiRequest, useApiQuery } from '@/lib/api-query'
import { useSelection } from '@/lib/selection'
import { onTelemetryTestReset } from '@/lib/test-reset'

// ── start and stop ───────────────────────────────────────────────────────────
//
// As the hot water tile's press (hooks/use-hot-water.ts): the request in flight
// and the last error belong to the pump, so a panel on the dashboard and the
// pump's own page agree about them. Nothing here claims a state: the server's
// answer arrives on the pumps-state stream, and a failed request changes
// nothing on screen except its error.

export type PumpAction = 'start' | 'stop'

interface Controls {
  /** The request the server has not answered yet, per pump. */
  pending: Record<string, PumpAction>
  error: Record<string, string>
}

const NO_CONTROLS: Controls = { pending: {}, error: {} }
let controls = NO_CONTROLS
// The requests out per pump: checked here, synchronously, so a second click in
// the same tick finds the first one still out before React has re-rendered.
// Each holds the controller that can abort it.
const inFlight = new Map<string, Map<PumpAction, AbortController>>()
// The latest press per pump. Only it may clear the pending state or write an
// error: an earlier press that is answered late must not overwrite it.
const latest = new Map<string, number>()
// A press error is dropped this long after it was set, as the server's own
// messages are, unless a later press has replaced it.
const ERROR_LIFE_MS = 10 * 60 * 1000
const errorTimers = new Map<string, ReturnType<typeof setTimeout>>()
let pressCount = 0
const listeners = new Set<() => void>()

function setControls(next: Controls): void {
  controls = next
  for (const listener of listeners) listener()
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener)
  return () => { listeners.delete(listener) }
}

const getControls = () => controls

onTelemetryTestReset(() => {
  controls = NO_CONTROLS
  inFlight.clear()
  latest.clear()
  for (const timer of errorTimers.values()) clearTimeout(timer)
  errorTimers.clear()
})

function forgetErrorTimer(id: string): void {
  clearTimeout(errorTimers.get(id))
  errorTimers.delete(id)
}

/** Drops the pump's error after its life, if no later press has replaced it. */
function expireErrorLater(id: string, mine: number): void {
  forgetErrorTimer(id)
  errorTimers.set(id, setTimeout(() => {
    errorTimers.delete(id)
    if (latest.get(id) === mine && id in controls.error) setControls({ pending: controls.pending, error: without(controls.error, id) })
  }, ERROR_LIFE_MS))
}

function without<T>(record: Record<string, T>, id: string): Record<string, T> {
  const rest = { ...record }
  delete rest[id]
  return rest
}

const NO_ANSWER = "The server didn't answer. Check the pump, and stop it at its own switch if you need to."

/**
 * Sends one press. The same action already out is dropped, and so is a Start
 * while a Stop is out; a Stop is never held back by a Start nobody has heard
 * back from, and from then on the pending action is the stop. The Start still
 * out is given up on when Stop is pressed, so a later Start goes out.
 */
export async function pressPump(id: string, action: PumpAction): Promise<void> {
  const out = inFlight.get(id) ?? new Map<PumpAction, AbortController>()
  if (out.has(action) || (action === 'start' && out.has('stop'))) return
  if (action === 'stop') {
    out.get('start')?.abort()
    out.delete('start')
  }
  const abort = new AbortController()
  out.set(action, abort)
  inFlight.set(id, out)
  const mine = ++pressCount
  latest.set(id, mine)
  forgetErrorTimer(id)
  setControls({ pending: { ...controls.pending, [id]: action }, error: without(controls.error, id) })
  let timer: ReturnType<typeof setTimeout> | undefined
  const timedOut = new Promise<never>((_, reject) => {
    timer = setTimeout(() => {
      abort.abort()
      reject(new Error(NO_ANSWER))
    }, PRESS_TIMEOUT_MS)
  })
  try {
    await Promise.race([
      apiRequest(`/api/pumps/${encodeURIComponent(id)}/${action}`, { method: 'POST', signal: abort.signal }),
      timedOut,
    ])
    if (latest.get(id) === mine) setControls({ pending: without(controls.pending, id), error: controls.error })
  } catch (err) {
    const message = err instanceof Error && err.message !== '' ? err.message : 'The pump did not answer. Check it at its own switch.'
    if (latest.get(id) === mine) {
      setControls({ pending: without(controls.pending, id), error: { ...controls.error, [id]: message } })
      expireErrorLater(id, mine)
    }
  } finally {
    clearTimeout(timer)
    // A start given up on is no longer in the map; a newer one must stay.
    if (out.get(action) === abort) out.delete(action)
    if (out.size === 0 && inFlight.get(id) === out) inFlight.delete(id)
  }
}

export function usePumpControls(id: string) {
  const state = useSelection({ subscribe, getSnapshot: getControls })
  return {
    pending: state.pending[id] ?? null,
    error: state.error[id] ?? null,
    start: () => pressPump(id, 'start'),
    stop: () => pressPump(id, 'stop'),
  }
}

// ── history ──────────────────────────────────────────────────────────────────

export type PumpRunEnd = 'stopped' | 'time_limit' | 'no_current' | 'switch' | 'unconfirmed'

export interface PumpRunRecord {
  id: number
  started_at: string
  duration_s: number
  started_by: 'helmcentral' | 'switch'
  end: PumpRunEnd
  level_before: number | null
  level_after: number | null
}

/** The latest runs of one pump, newest first. Read when its panel opens and again when a run ends. */
export function usePumpRuns(id: string) {
  const path = `/api/pumps/${encodeURIComponent(id)}/runs`
  const { data, error, isLoading, refetch } = useApiQuery<PumpRunRecord[]>({
    queryKey: ['/api/pumps', id, 'runs'],
    path,
    select: (raw: { runs?: PumpRunRecord[] }) => (Array.isArray(raw.runs) ? raw.runs : []),
  })
  return { runs: data ?? null, loading: isLoading, error: error?.message ?? null, refetch }
}
