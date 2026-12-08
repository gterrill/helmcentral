import { memo, useCallback, useState, type ComponentProps } from 'react'

import { Button } from '@/components/ui/button'
import { FigureBox } from '@/components/ui/figure-box'
import { Tile } from '@/components/ui/tile'
import { apiRequest } from '@/lib/api-query'
import { useElectricalFields, useElectricalSelector, type ElectricalStateValue } from '@/hooks/use-electrical-state'
import { useVesselFields } from '@/hooks/use-vessel-state'

interface GeneratorTileProps {
  /** Opens Settings, SignalK, Roles; absent on the wall display, where it is plain text. */
  onOpenRoles?: () => void
  /** A generator instance is chosen in the roles; null while that is not known. */
  generatorConfigured: boolean | null
  /** The operator answered "This boat has none": a statement, not a gap to fix. */
  generatorNone?: boolean
  /** The generator item's name when it holds no AC meter; '' when it has one. Power is then not shown, and the tile says why. */
  generatorACMissing?: string
  generatorState: string | null
  generatorManualStart: boolean
  generatorManualStartTimer: number
  generatorRunningByCondition: string | null
  generatorRuntime: number | null
  generatorRealPowerW: number | null
  batterySocPercent: number | null
  batteryRatePercentPerHour: number | null
  /**
   * Cosmetic-only role gate (ADR 0040 §frontend, backend `write` tier): the
   * server is the actual enforcement point for /api/generator/start|stop,
   * this just avoids offering a control below readwrite that would only 403.
   */
  readOnly?: boolean
}

function formatRuntime(seconds: number | null): string {
  if (seconds === null || seconds < 0) return '—'
  const h = Math.floor(seconds / 3600)
  const m = Math.floor((seconds % 3600) / 60)
  const s = Math.floor(seconds % 60)
  return `${h}:${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`
}

function formatRunReason(condition: string | null): string | null {
  if (!condition || condition === 'manual' || condition === 'stopped') return null
  const labels: Record<string, string> = {
    'test run': 'Test Run',
    'loss of communication': 'Loss of Comms',
    soc: 'Auto: SoC',
    acload: 'Auto: AC Load',
    'battery current': 'Auto: Batt Current',
    'battery voltage': 'Auto: Batt Voltage',
    'inverter high temp': 'Auto: Inverter Temp',
    'inverter overload': 'Auto: Overload',
  }
  return labels[condition] ?? condition
}

/**
 * Where the battery's state of charge lands when the manual-start timer runs
 * out, at the current net charge rate. Null unless the bank is charging: a
 * negative, zero or unknown rate would make "at finish" a misleading thing to
 * project. The tile shows it rounded to a whole percent.
 */
export function projectSocAtFinish(socPercent: number | null, ratePercentPerHour: number | null, timerSeconds: number): number | null {
  if (socPercent === null || ratePercentPerHour === null || ratePercentPerHour <= 0) return null
  return Math.max(0, Math.min(100, socPercent + ratePercentPerHour * (timerSeconds / 3600)))
}

export const GeneratorTile = memo(function GeneratorTile({
  generatorConfigured,
  generatorNone = false,
  generatorACMissing = '',
  onOpenRoles,
  generatorState,
  generatorManualStart,
  generatorManualStartTimer,
  generatorRunningByCondition,
  generatorRuntime,
  generatorRealPowerW,
  batterySocPercent,
  batteryRatePercentPerHour,
  readOnly = false,
}: GeneratorTileProps) {
  const [timedRunEnabled, setTimedRunEnabled] = useState(false)
  const [timerHours, setTimerHours] = useState(1)
  const [timerMinutes, setTimerMinutes] = useState(0)
  const [pending, setPending] = useState(false)

  // generatorState reflects the auto-generator-start controller's own state
  // machine, which doesn't necessarily know the generator is running if it
  // was started manually at the panel rather than through that controller.
  // Real measured power output is a direct electrical reading, so it's
  // trusted as evidence of "running" regardless of how it was started.
  const isRunning =
    generatorState === 'running' ||
    generatorState === 'warm up' ||
    generatorState === 'warm uo' ||
    generatorState === 'cool down' ||
    (generatorRealPowerW !== null && generatorRealPowerW > 0)

  // No reading from the generator's AC meter is "--", never a made-up 0 W.
  const powerLabel =
    generatorRealPowerW === null ? '--' : generatorRealPowerW > 0 ? Math.round(generatorRealPowerW).toString() : '0'

  const runReason = formatRunReason(generatorRunningByCondition)

  // Projects where the battery's state of charge will land by the time the
  // manual-start timer finishes, using the same net charge-rate the battery
  // tile already computes (covers generator + solar + alternator + loads
  // combined, which is what actually determines the battery's trajectory).
  // Only shown while genuinely charging - a negative/zero/unknown rate would
  // make "at finish" a misleading thing to project.
  const projectedSocPercent = projectSocAtFinish(batterySocPercent, batteryRatePercentPerHour, generatorManualStartTimer)

  const handleStart = useCallback(async () => {
    setPending(true)
    try {
      const timerSeconds = timedRunEnabled ? timerHours * 3600 + timerMinutes * 60 : 0
      await apiRequest<unknown>('/api/generator/start', { method: 'POST', json: { timer_seconds: timerSeconds } })
    } catch (err) {
      console.error('Generator start failed:', err)
    } finally {
      setPending(false)
    }
  }, [timedRunEnabled, timerHours, timerMinutes])

  const handleStop = useCallback(async () => {
    setPending(true)
    try {
      await apiRequest<unknown>('/api/generator/stop', { method: 'POST' })
    } catch (err) {
      console.error('Generator stop failed:', err)
    } finally {
      setPending(false)
    }
  }, [])

  if (generatorConfigured === null) {
    return (
      <Tile title="Generator">
        <p className="mt-2 text-sm text-muted-foreground">--</p>
      </Tile>
    )
  }

  if (!generatorConfigured && generatorNone) {
    return (
      <Tile title="Generator">
        <p className="mt-2 text-sm text-muted-foreground">This boat has no generator.</p>
      </Tile>
    )
  }

  if (!generatorConfigured) {
    return (
      <Tile title="Generator">
        <p className="mt-2 text-sm text-muted-foreground">
          The generator is not set up. Choose it under{' '}
          {onOpenRoles
            ? <button type="button" className="underline" onClick={onOpenRoles}>Settings, SignalK, Roles</button>
            : 'Settings, SignalK, Roles'}.
        </p>
      </Tile>
    )
  }

  return (
    <Tile title="Generator" className="@container">
      {/* Side by side from the md breakpoint only while the tile is 18rem wide or
          more; a two-column tile (112-155px) holds one figure per row at text-lg. */}
      <div className="mt-2 grid grid-cols-1 gap-2 text-center md:@2xs:grid-cols-2">
        {generatorACMissing !== '' ? (
          // Not a gap to fix, so no real power is shown and the tile says why.
          <div className="flex min-w-0 flex-col justify-center rounded-md border bg-background/60 px-2 py-2">
            <p className="text-xs uppercase tracking-[0.16em] text-muted-foreground">Power</p>
            <p className="mt-0.5 text-sm text-muted-foreground">{generatorACMissing} has no AC meter</p>
          </div>
        ) : (
          <FigureBox
            label="Power"
            value={powerLabel}
            unit={powerLabel !== '--' ? 'W' : undefined}
            narrow="stack"
            className={`px-2 ${isRunning ? 'border-gauge-secondary/30' : ''}`}
            valueClassName={`text-2xl leading-8 ${isRunning ? 'text-gauge-secondary' : 'text-muted-foreground'}`}
          />
        )}

        <FigureBox
          label="Runtime"
          value={formatRuntime(generatorRuntime)}
          narrow="stack"
          className={`px-2 ${isRunning ? 'border-muted/40' : ''}`}
          valueClassName="text-2xl leading-8 text-gauge-secondary @max-[10rem]:text-base"
        />
      </div>

      {runReason && (
        <div className="mt-2 flex flex-wrap items-center gap-2">
          <span className="text-xs text-muted-foreground">{runReason}</span>
        </div>
      )}

      {/* Start / Stop button */}
      <div className="mt-3 flex justify-end">
        <Button
          size="default"
          variant={isRunning ? 'outline' : 'default'}
          className={`h-10 min-w-[64px] shrink-0 antialiased transition-colors${isRunning ? ' border-red-300 text-red-500 hover:bg-red-50 dark:border-red-700 dark:text-red-400 dark:hover:bg-red-950' : ''}`}
          disabled={pending || readOnly}
          onClick={isRunning ? handleStop : handleStart}
        >
          {pending ? '…' : isRunning ? 'Stop' : 'Start'}
        </Button>
      </div>

      {/* Remaining timer while running, plus a battery forecast for the end of it */}
      {isRunning && generatorManualStart && generatorManualStartTimer > 0 && (
        <div className={`mt-3 grid gap-2 ${projectedSocPercent !== null ? 'grid-cols-2' : 'grid-cols-1'}`}>
          <div className="rounded-md border bg-background/60 px-3 py-2">
            <p className="text-xs uppercase tracking-[0.16em] text-muted-foreground">Timer Remaining</p>
            <p className="mt-0.5 font-mono text-sm tabular-nums text-gauge-secondary">
              {formatRuntime(generatorManualStartTimer)}
            </p>
          </div>
          {projectedSocPercent !== null && (
            <div className="rounded-md border bg-background/60 px-3 py-2">
              <p className="text-xs uppercase tracking-[0.16em] text-muted-foreground">Battery at Finish</p>
              <p className="mt-0.5 font-mono text-sm tabular-nums text-gauge-secondary">
                {Math.round(projectedSocPercent)}%
              </p>
            </div>
          )}
        </div>
      )}

      {/* Timed run toggle — only when stopped */}
      {!isRunning && (
        <div className="mt-3 rounded-md border bg-background/60 px-3 py-2.5">
          <div className="flex items-center justify-between">
            <p className="text-xs uppercase tracking-[0.16em] text-muted-foreground">Timed Run</p>
            <button
              role="switch"
              aria-checked={timedRunEnabled}
              className="relative inline-flex h-5 w-9 cursor-pointer items-center rounded-full transition-colors focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-1"
              style={{ background: timedRunEnabled ? 'hsl(var(--primary))' : 'hsl(var(--muted))' }}
              onClick={() => setTimedRunEnabled((v) => !v)}
            >
              <span
                className="inline-block h-4 w-4 rounded-full bg-white shadow-xs transition-transform"
                style={{ transform: timedRunEnabled ? 'translateX(18px)' : 'translateX(2px)' }}
              />
            </button>
          </div>
          {timedRunEnabled && (
            <div className="mt-2.5 flex items-center gap-3">
              <div className="flex items-center gap-1.5">
                <input
                  type="number"
                  min={0}
                  max={23}
                  value={timerHours}
                  onChange={(e) =>
                    setTimerHours(Math.max(0, Math.min(23, parseInt(e.target.value, 10) || 0)))
                  }
                  className="w-14 rounded-md border bg-background px-2 py-1.5 text-center font-mono text-sm tabular-nums focus:outline-hidden focus:ring-2 focus:ring-ring"
                />
                <span className="text-sm text-muted-foreground">h</span>
              </div>
              <div className="flex items-center gap-1.5">
                <input
                  type="number"
                  min={0}
                  max={59}
                  step={15}
                  value={timerMinutes}
                  onChange={(e) =>
                    setTimerMinutes(Math.max(0, Math.min(59, parseInt(e.target.value, 10) || 0)))
                  }
                  className="w-14 rounded-md border bg-background px-2 py-1.5 text-center font-mono text-sm tabular-nums focus:outline-hidden focus:ring-2 focus:ring-ring"
                />
                <span className="text-sm text-muted-foreground">m</span>
              </div>
              <span className="text-xs text-muted-foreground">
                = {timerHours}h {String(timerMinutes).padStart(2, '0')}m
              </span>
            </div>
          )}
        </div>
      )}
    </Tile>
  )
})

const GENERATOR_FIELDS = ['generatorState', 'generatorManualStart', 'generatorManualStartTimer', 'generatorRunningByCondition', 'generatorRuntime'] as const

const GENERATOR_ELECTRICAL_FIELDS = ['generatorRealPowerW', 'generatorConfigured', 'generatorNone', 'generatorACMissing'] as const

interface BatteryAtFinish {
  batterySocPercent: number | null
  batteryRatePercentPerHour: number | null
}

const NO_BATTERY_AT_FINISH: BatteryAtFinish = { batterySocPercent: null, batteryRatePercentPerHour: null }

/**
 * The Generator tile: its own state from vessel state, its power and its role
 * from the electrical stream.
 *
 * The tile uses the battery for one figure only, "Battery at Finish" during a
 * timed manual run, rounded to a whole percent (projectSocAtFinish). So it
 * reads the state of charge and the rate only while a timed run is set, and
 * keeps the pair it has while the rounded figure holds. The bank's figures
 * move on nearly every electrical tick, and outside a timed run the tile shows
 * none of them.
 */
export const LiveGeneratorTile = memo(function LiveGeneratorTile(props: Omit<ComponentProps<typeof GeneratorTile>,
  (typeof GENERATOR_FIELDS)[number] | (typeof GENERATOR_ELECTRICAL_FIELDS)[number] | keyof BatteryAtFinish>) {
  const generator = useVesselFields(GENERATOR_FIELDS)
  const electrical = useElectricalFields(GENERATOR_ELECTRICAL_FIELDS)
  const timer = generator.generatorManualStart ? generator.generatorManualStartTimer : 0
  const selectBattery = useCallback((state: ElectricalStateValue): BatteryAtFinish => (
    timer > 0 ? { batterySocPercent: state.batterySocPercent, batteryRatePercentPerHour: state.batteryRatePercentPerHour } : NO_BATTERY_AT_FINISH
  ), [timer])
  const sameAtFinish = useCallback((a: BatteryAtFinish, b: BatteryAtFinish) => {
    const at = (x: BatteryAtFinish) => {
      const projected = projectSocAtFinish(x.batterySocPercent, x.batteryRatePercentPerHour, timer)
      return projected === null ? null : Math.round(projected)
    }
    return at(a) === at(b)
  }, [timer])
  const battery = useElectricalSelector(selectBattery, sameAtFinish)
  return <GeneratorTile {...props} {...generator} {...electrical} {...battery} />
})
