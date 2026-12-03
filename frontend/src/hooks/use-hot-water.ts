import { useEffect, useRef } from 'react'

import { equipmentChanged } from '@/hooks/use-inventory'
import { apiRequest, invalidateQueries, setQueryData, useApiQuery } from '@/lib/api-query'
import type { HotWaterSetup, HotWaterSetupView, HotWaterStatus } from '@/lib/hot-water'
import { useSelection } from '@/lib/selection'
import { onTelemetryTestReset } from '@/lib/test-reset'

const STATUS_PATH = '/api/hot-water'
const SETUP_PATH = '/api/hot-water/setup'
const POLL_MS = 5_000

/** A press of the tile: the key is also what the pressed button shows as pending. */
export type HotWaterPress = '1h' | '2h' | 'off' | 'auto'

const PRESS_BODY: Record<HotWaterPress, { mode: 'on' | 'off' | 'auto'; minutes?: number }> = {
  '1h': { mode: 'on', minutes: 60 },
  '2h': { mode: 'on', minutes: 120 },
  off: { mode: 'off' },
  auto: { mode: 'auto' },
}

// ── the controls ─────────────────────────────────────────────────────────────
//
// As the autopilot's (hooks/use-autopilot.ts): the press in flight and the last
// error belong to the heater, not to one tile, so a tile on the dashboard and
// one on the wall agree about them. The tile shows what the server last said,
// never what a press asked for: the PUT answers with the new status, which is
// the confirmation, and a failed press changes nothing on screen.

interface Controls {
  pending: HotWaterPress | null
  error: string | null
  /** When the error was set, so only a poll that began after it can clear it. */
  errorAt: number
}

const NO_CONTROLS: Controls = { pending: null, error: null, errorAt: 0 }
let controls = NO_CONTROLS
const listeners = new Set<() => void>()

function setControls(patch: Partial<Controls>): void {
  controls = { ...controls, ...patch }
  for (const listener of listeners) listener()
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener)
  return () => { listeners.delete(listener) }
}

const getControls = () => controls

onTelemetryTestReset(() => {
  controls = NO_CONTROLS
})

/** How long a press may wait for the server before the tile gives up on it. */
export const PRESS_TIMEOUT_MS = 15_000

async function press(which: HotWaterPress): Promise<void> {
  if (controls.pending !== null) return
  setControls({ pending: which, error: null })
  const abort = new AbortController()
  let timer: ReturnType<typeof setTimeout> | undefined
  const timedOut = new Promise<never>((_, reject) => {
    timer = setTimeout(() => {
      abort.abort()
      reject(new Error("The hot water heater didn't answer. Check the heater, then press again."))
    }, PRESS_TIMEOUT_MS)
  })
  try {
    const status = await Promise.race([
      apiRequest<HotWaterStatus>('/api/hot-water/mode', { method: 'PUT', json: PRESS_BODY[which], signal: abort.signal }),
      timedOut,
    ])
    setQueryData<HotWaterStatus>([STATUS_PATH], status)
    setControls({ pending: null })
  } catch (err) {
    setControls({ pending: null, error: err instanceof Error ? err.message : 'The hot water heater did not answer.', errorAt: Date.now() })
  } finally {
    clearTimeout(timer)
  }
}

/**
 * The heater's status and its controls. The status is polled; nothing here
 * flips before the server has answered.
 */
export function useHotWater(enabled = true) {
  const { data, error, isLoading, isFetching } = useApiQuery<HotWaterStatus>({
    queryKey: [STATUS_PATH],
    path: STATUS_PATH,
    enabled,
    refetchInterval: POLL_MS,
    pauseWhenHidden: true,
    trackFetching: true,
  })
  const state = useSelection({ subscribe, getSnapshot: getControls })

  // A press error stays until a status poll that began after it succeeds: the
  // tile has then heard from the server again.
  const fetchStarted = useRef(0)
  const wasFetching = useRef(false)
  useEffect(() => {
    if (isFetching && !wasFetching.current) fetchStarted.current = Date.now()
    if (!isFetching && wasFetching.current && !error && data !== undefined
      && controls.error !== null && fetchStarted.current >= controls.errorAt) {
      setControls({ error: null })
    }
    wasFetching.current = isFetching
  }, [isFetching, error, data])

  return {
    status: data ?? null,
    loading: isLoading,
    loadError: error?.message ?? null,
    pending: state.pending,
    pressError: state.error,
    press,
  }
}

// ── settings ─────────────────────────────────────────────────────────────────

/**
 * One write of the setup, wherever it comes from. It may have made the heater's
 * equipment item, so the readers of equipment, the setup steps and discovery
 * read again, as after any equipment write.
 */
async function putSetup(body: Partial<HotWaterSetup>): Promise<HotWaterSetupView> {
  const saved = await apiRequest<HotWaterSetupView>(SETUP_PATH, { method: 'PUT', json: body })
  setQueryData<HotWaterSetupView>([SETUP_PATH], saved)
  // The tile's status follows the setup: read it now, so a tile that said
  // "Not set up" leaves that state without waiting for the next poll.
  void invalidateQueries([STATUS_PATH])
  equipmentChanged()
  return saved
}

/** Saves the whole setup or none of it; the server checks everything before it writes. */
export function saveHotWaterSetup(setup: HotWaterSetup): Promise<HotWaterSetupView> {
  return putSetup(setup)
}

/**
 * Makes the "Hot water heater" item for a switch no item owns and sets it as the
 * heater, through the same save the setup dialog uses, so the admin check and
 * the "accepts commands" check are the same. Everything else in the setup is
 * kept as saved.
 */
export function makeHeaterFromSwitch(source: string): Promise<HotWaterSetupView> {
  return putSetup({ hot_water_heater_source: source })
}

/** The setup the server holds; read tier, so a sign-in that can't change it still sees it. */
export function useHotWaterSetup(enabled = true) {
  const { data, error } = useApiQuery<HotWaterSetupView>({ queryKey: [SETUP_PATH], path: SETUP_PATH, enabled })
  return { setup: data ?? null, error: error?.message ?? null }
}
