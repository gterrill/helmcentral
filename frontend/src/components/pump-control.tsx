import { memo, useEffect, useId, useRef, useState } from 'react'

import { Button } from '@/components/ui/button'
import { PopoverContent } from '@/components/ui/popover'
import { usePump, type Pump } from '@/hooks/use-pumps-state'
import { usePumpControls, usePumpRuns, type PumpRunRecord } from '@/hooks/use-pump-controls'
import { useVesselStateSelector } from '@/hooks/use-vessel-state'
import { RUN_END_TEXT, STARTED_AT_SWITCH_LINE, pumpAnnouncement, pumpDuration, pumpStateLine, runStartedText, sayingStartedAtSwitch } from '@/lib/pumps'
import { formatTimeOrDayTime, selectTimeZone } from '@/lib/vessel-time'
import { cn } from '@/lib/utils'

const NO_VALUE = '—'
const RUNS_SHOWN = 5
/** The server reads a run's level_after 20 s after the pump goes off; 25 s leaves it time to be stored. */
const LEVEL_AFTER_WINDOW_MS = 25_000

function level(value: number | null): string {
  return value === null ? NO_VALUE : `${Math.round(value)}%`
}

function RunRow({ run, timeZone }: { run: PumpRunRecord; timeZone: string | undefined }) {
  return (
    <li className="grid grid-cols-[1fr_auto] gap-x-3 text-xs">
      <span className="tabular-nums">{formatTimeOrDayTime(run.started_at, timeZone)}</span>
      <span className="text-right tabular-nums text-muted-foreground">{pumpDuration(run.duration_s)}</span>
      <span className="text-muted-foreground">{runStartedText(run.started_by)} · {RUN_END_TEXT[run.end]}</span>
      <span className="text-right tabular-nums text-muted-foreground">{level(run.level_before)} → {level(run.level_after)}</span>
    </li>
  )
}

/** The latest runs of one pump: five, with the rest a press away. Reads again when a run ends. */
function PumpRuns({ pumpId, running, timeZone }: { pumpId: string; running: boolean; timeZone: string | undefined }) {
  const { runs, loading, error, refetch } = usePumpRuns(pumpId)
  const [all, setAll] = useState(false)
  const wasRunning = useRef(running)
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const checkedRun = useRef<number | null>(null)
  const clearTimer = () => {
    if (timer.current !== null) clearTimeout(timer.current)
    timer.current = null
  }
  // The server reads the level 20 s after the pump goes off, so the read when a
  // run ends has no level_after for it yet: read once more after it should.
  const readAgainIn = (ms: number) => {
    clearTimer()
    timer.current = setTimeout(() => { timer.current = null; void refetch() }, ms)
  }
  useEffect(() => {
    if (running) clearTimer()
    if (wasRunning.current && !running) {
      void refetch()
      readAgainIn(LEVEL_AFTER_WINDOW_MS)
    }
    wasRunning.current = running
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [running, refetch])
  useEffect(() => clearTimer, [])
  // Opened just after a run ended: its level_after is still null, so read again when it should be there.
  useEffect(() => {
    // Once per newest run: the cached list shown first may not have the run that ended while the panel was closed.
    const newest = runs?.[0]
    if (!newest || checkedRun.current === newest.id) return
    checkedRun.current = newest.id
    if (running || newest.level_after !== null) return
    const left = LEVEL_AFTER_WINDOW_MS - (Date.now() - (Date.parse(newest.started_at) + newest.duration_s * 1000))
    if (left > 0 && left <= LEVEL_AFTER_WINDOW_MS) readAgainIn(left)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [runs, running])

  const shown = runs === null ? [] : all ? runs : runs.slice(0, RUNS_SHOWN)
  return (
    <div className="space-y-1.5" data-testid="pump-runs">
      <p className="text-[10px] font-semibold uppercase tracking-[0.12em] text-muted-foreground">Recent runs</p>
      {runs === null && loading && <p className="text-xs text-muted-foreground">Loading runs…</p>}
      {runs === null && !loading && error && <p role="alert" className="text-xs text-destructive">Couldn&apos;t load the runs: {error}</p>}
      {runs !== null && runs.length === 0 && <p className="text-xs text-muted-foreground">No runs yet.</p>}
      {shown.length > 0 && (
        <ul aria-label="Recent runs" className="space-y-1.5">
          {shown.map((run) => <RunRow key={run.id} run={run} timeZone={timeZone} />)}
        </ul>
      )}
      {runs !== null && runs.length > RUNS_SHOWN && (
        <Button type="button" variant="ghost" size="sm" className="h-8 px-2 text-xs" aria-expanded={all} onClick={() => setAll((v) => !v)}>
          {all ? 'Show fewer' : `Show all ${runs.length}`}
        </Button>
      )}
    </div>
  )
}

interface PumpControlProps {
  pump: Pump
  /** The pumps stream is connected and the server has been heard. Not live: no state is shown as current. */
  live: boolean
  /** The session may not write: state only, no buttons. The server refuses a press from one anyway. */
  readOnly: boolean
  timeZone: string | undefined
}

/**
 * One pump: its state line from the server's numbers, Start or Stop, the
 * server's message and the recent runs. The tile's panel and the pump's own
 * equipment page both draw this.
 */
export const PumpControl = memo(function PumpControl({ pump, live, readOnly, timeZone }: PumpControlProps) {
  const controls = usePumpControls(pump.item_id)
  const nameId = useId()
  const busy = controls.pending !== null
  const active = pump.state === 'starting' || pump.state === 'on' || pump.state === 'stopping'
  // Start needs a state we can vouch for: off, read just now, on a switch that takes commands.
  const showStart = !readOnly && live && pump.can_switch && pump.state === 'off'
  // Stop is never gated on what we think we know: with the feed lost, or the switch unreadable, it is the one thing worth offering.
  const showStop = !readOnly && (!live || active || pump.run !== null || pump.state === 'unknown')
  const stopping = live && pump.state === 'stopping'
  const stillOn = live && pump.still_on

  return (
    <div className="space-y-2">
      <p id={nameId} className="font-display text-sm uppercase tracking-[0.08em]">{pump.name}</p>

      {/* The one announcement: the phase, with no numbers. The lines below tick every second and are not live. */}
      <p role="status" className="sr-only">{pumpAnnouncement(pump, live)}</p>

      <div className="space-y-1 text-sm">
        {live ? (
          <>
            <p>{pumpStateLine(pump)}</p>
            {pump.run?.elapsed_s != null && <p className="text-xs tabular-nums text-muted-foreground">Running for {pumpDuration(pump.run.elapsed_s)}.</p>}
            {pump.run?.started_by === 'switch' && !sayingStartedAtSwitch(pump) && (
              <p className="text-xs text-muted-foreground">{STARTED_AT_SWITCH_LINE}</p>
            )}
            {stillOn && (
              <p className="text-sm font-semibold text-red-600">Still on, or not confirmed off. Stop it at its own switch.</p>
            )}
          </>
        ) : (
          <p className="text-muted-foreground">Helmcentral has lost its live feed, so it can&apos;t tell what this pump is doing.</p>
        )}
      </div>

      {live && pump.message !== '' && (
        <p role={pump.message_tone === 'error' ? 'alert' : 'status'} className={cn('text-sm', pump.message_tone === 'error' ? 'text-destructive' : 'text-muted-foreground')}>
          {pump.message}
        </p>
      )}
      {controls.error && <p role="alert" className="text-sm text-destructive">{controls.error}</p>}

      {(showStart || showStop) && (
        <div className="flex gap-2">
          {showStart && (
            <Button type="button" className="h-11 min-w-24 flex-1" aria-describedby={nameId} aria-busy={controls.pending === 'start' || undefined} disabled={busy} onClick={() => void controls.start()}>
              Start
            </Button>
          )}
          {showStop && (
            <Button type="button" className="h-11 min-w-24 flex-1" aria-describedby={nameId} aria-busy={controls.pending === 'stop' || undefined} disabled={controls.pending === 'stop' || stopping} onClick={() => void controls.stop()}>
              Stop
            </Button>
          )}
        </div>
      )}
      {readOnly && <p className="text-xs text-muted-foreground">View only: this sign-in can&apos;t switch the pump.</p>}

      <PumpRuns pumpId={pump.item_id} running={pump.run !== null} timeZone={timeZone} />
    </div>
  )
})

interface TankPumpsPanelProps {
  tankName: string
  /** The tank's level in percent; null while the tank has no reading, and the pumps still work. */
  level: number | null
  pumps: Pump[]
  live: boolean
  readOnly: boolean
  timeZone: string | undefined
}

/** What the tank row opens: the tank, its level, and each of its pumps. */
export function TankPumpsPanel({ tankName, level: tankLevel, pumps, live, readOnly, timeZone }: TankPumpsPanelProps) {
  return (
    <div className="space-y-3">
      <div className="flex items-baseline justify-between gap-3">
        <p className="font-display text-base uppercase tracking-[0.08em]">{tankName}</p>
        <p className="font-display text-xl tabular-nums leading-none">{tankLevel === null ? NO_VALUE : `${Math.round(tankLevel)}%`}</p>
      </div>
      <div className="divide-y divide-border/60">
        {pumps.map((pump) => (
          <div key={pump.item_id} className="py-3 first:pt-0 last:pb-0">
            <PumpControl pump={pump} live={live} readOnly={readOnly} timeZone={timeZone} />
          </div>
        ))}
      </div>
    </div>
  )
}

/** The panel as a tile's popover. Goes inside the Popover whose trigger is the tank. */
export function TankPumpsPopover({ finalFocus, ...panel }: TankPumpsPanelProps & Pick<React.ComponentProps<typeof PopoverContent>, 'finalFocus'>) {
  const popup = useRef<HTMLDivElement>(null)
  return (
    <PopoverContent
      ref={popup}
      align="center"
      aria-label={panel.tankName}
      // The panel itself, not Start: Enter held on the tank must not start a pump.
      initialFocus={popup}
      finalFocus={finalFocus}
      className="max-h-(--available-height) w-[min(92vw,24rem)] overflow-y-auto p-3 outline-hidden"
    >
      <TankPumpsPanel {...panel} />
    </PopoverContent>
  )
}

/** The pump on its own equipment page: the same control, so it can be stopped when its tank has left the tile. */
export const LivePumpControl = memo(function LivePumpControl({ itemId, readOnly }: LivePumpControlProps) {
  const { pump, loading, live, error } = usePump(itemId)
  const timeZone = useVesselStateSelector(selectTimeZone)
  if (pump !== null) return <PumpControl pump={pump} live={live} readOnly={readOnly} timeZone={timeZone} />
  if (loading) return <p className="text-sm text-muted-foreground">Waiting for the pump state…</p>
  if (error) return <p className="text-sm text-muted-foreground">{error}</p>
  // The server does not list this pump: it is not saved with a switch and a tank yet.
  return <p className="text-sm text-muted-foreground">This pump can&apos;t be controlled yet. Once it&apos;s saved with its switch and as part of its tank, Start appears here.</p>
})

interface LivePumpControlProps {
  itemId: string
  readOnly: boolean
}
