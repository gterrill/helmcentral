import { Flame } from 'lucide-react'
import { memo } from 'react'

import { Button } from '@/components/ui/button'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Tile, tilePillButtonClass } from '@/components/ui/tile'
import type { DistanceUnits } from '@/config/app-config'
import { useHotWater, type HotWaterPress } from '@/hooks/use-hot-water'
import { useVesselStateSelector } from '@/hooks/use-vessel-state'
import { eventSource, eventText, reasonText, type HotWaterEvent, type HotWaterStatus } from '@/lib/hot-water'
import { formatQuantity, unitOption } from '@/lib/quantities'
import { NO_TIME, formatTimeOfDay, formatTimeOrDayTime, selectTimeZone } from '@/lib/vessel-time'

interface HotWaterTileProps {
  /** Null until the first answer from the server. */
  status: HotWaterStatus | null
  loadError?: string | null
  /** The press the server has not answered yet. */
  pending?: HotWaterPress | null
  pressError?: string | null
  onPress?: (press: HotWaterPress) => void
  /** Opens the heater's setup dialog; absent on the wall display, where nobody can act on it and the tile says where the setting is. */
  onOpenSetup?: () => void
  timeZone?: string
  /** The operator's units: metric shows the tank in °C, imperial in °F. */
  distanceUnits?: DistanceUnits
  /** Cosmetic only: the server refuses a press from a session that may not write. */
  readOnly?: boolean
}

const BUTTONS: { press: HotWaterPress; label: string }[] = [
  { press: '1h', label: '1 h' },
  { press: '2h', label: '2 h' },
  { press: 'off', label: 'Off' },
  { press: 'auto', label: 'Auto' },
]

function isPressed(press: HotWaterPress, status: HotWaterStatus): boolean {
  switch (press) {
    case 'auto':
      return status.mode === 'auto'
    case 'off':
      return status.mode === 'off'
    default:
      // The server keeps the length asked for, so a reload still shows the button.
      return status.mode === 'on' && status.override_minutes === (press === '1h' ? 60 : 120)
  }
}

/** The line under the buttons: what the heater is doing and why, in the boat's own time. */
function describe(status: HotWaterStatus, timeZone: string | undefined): string {
  const outside = status.mode_source === 'outside'
  if (status.mode === 'on') {
    const until = status.override_until ? formatTimeOfDay(status.override_until, timeZone) : NO_TIME
    const tail = until === NO_TIME ? '' : ` until ${until}`
    return `${outside ? 'Switched on outside Helmcentral' : 'On by hand'}${tail}`
  }
  if (status.mode === 'off') {
    const lead = outside ? 'Switched off outside Helmcentral' : 'Off by hand'
    return status.on_shore ? `${lead} – press Auto to resume` : lead
  }
  return reasonText(status.text) || 'Starting…'
}

/** The tank line: only when a sensor is fitted, and a dash while it has no reading. */
function tankText(status: HotWaterStatus, units: DistanceUnits): string | null {
  if (!status.has_temperature_sensor) return null
  const unit = units === 'imperial' ? 'F' : 'C'
  const value = formatQuantity(status.water_temperature, 'temperature', unit, 0)
  return value === null ? 'Tank --' : `Tank ${value} ${unitOption('temperature', unit).label}`
}

function EventLog({ events, timeZone }: { events: HotWaterEvent[]; timeZone: string | undefined }) {
  if (events.length === 0) return <p className="p-1 text-xs text-muted-foreground">Nothing has been logged yet.</p>
  return (
    <ul className="max-h-64 space-y-1.5 overflow-y-auto">
      {events.map((event) => (
        <li key={event.id} className="grid grid-cols-[auto_1fr] gap-x-2 text-xs">
          <span className="tabular-nums text-muted-foreground">{formatTimeOrDayTime(event.at, timeZone)}</span>
          <span className="min-w-0">
            <span className="mr-1.5 rounded-xs border px-1 py-0.5 text-[10px] uppercase leading-none tracking-[0.12em] text-muted-foreground">{eventSource(event)}</span>
            {eventText(event.text)}
          </span>
        </li>
      ))}
    </ul>
  )
}

export const HotWaterTile = memo(function HotWaterTile({
  status,
  loadError = null,
  pending = null,
  pressError = null,
  onPress,
  onOpenSetup,
  timeZone,
  distanceUnits = 'metric',
  readOnly = false,
}: HotWaterTileProps) {
  const tank = status ? tankText(status, distanceUnits) : null
  const notSetUp = status?.state === 'not_set_up'
  const unavailable = status?.state === 'unavailable'
  // Nothing to press until the heater's switch is chosen and the server has read it.
  const locked = status === null || notSetUp || unavailable || status.state === 'starting'
  // An unavailable heater can still have a readable relay, so say what it is doing.
  const stateWord = status?.state === 'on' ? 'On'
    : status?.state === 'off' ? 'Off'
      : unavailable && typeof status?.relay_on === 'boolean' ? (status.relay_on ? 'On' : 'Off')
        : '--'
  // Amber is for a heater that can't be read or switched; waiting or not set up is neutral.
  const dot = status?.state === 'on'
    ? 'bg-gauge-secondary'
    : status?.state === 'unknown' || status?.state === 'unavailable' ? 'bg-amber-500/70' : 'bg-muted-foreground/40'

  const titleExtra = status && status.events.length > 0 ? (
    <Popover>
      <PopoverTrigger className={tilePillButtonClass} aria-label="Recent hot water changes">Log</PopoverTrigger>
      <PopoverContent align="end" className="w-auto max-w-[min(92vw,26rem)] p-2">
        <EventLog events={status.events} timeZone={timeZone} />
      </PopoverContent>
    </Popover>
  ) : undefined

  return (
    <Tile title="Hot Water" className="@container" icon={<Flame className="h-3.5 w-3.5 text-gauge-secondary" />} titleExtra={titleExtra}>
      <div className="rounded-md border bg-background/60 px-3 py-2 @max-2xs:px-2">
        <div className="flex items-center justify-between gap-2 text-sm uppercase tracking-[0.16em] text-muted-foreground">
          <div className="inline-flex min-w-0 items-center gap-2">
            <span className={`h-2.5 w-2.5 shrink-0 rounded-full ${dot}`} data-testid="hot-water-dot" />
            <span className="truncate">Hot Water</span>
          </div>
          <span className="shrink-0 font-semibold">{stateWord}</span>
        </div>
        {/* Four buttons in a row need 18rem; below that they sit two by two. */}
        <div className="mt-2 grid grid-cols-4 gap-2 @max-2xs:grid-cols-2">
          {BUTTONS.map(({ press, label }) => {
            const active = status !== null && isPressed(press, status)
            const waiting = pending === press
            return (
              <Button
                key={press}
                variant={active ? 'default' : 'outline'}
                size="sm"
                className={`h-9 text-xs ${waiting ? 'animate-pulse' : ''}`}
                aria-pressed={active}
                aria-busy={waiting || undefined}
                disabled={readOnly || locked || pending !== null}
                onClick={() => onPress?.(press)}
              >
                {label}
              </Button>
            )
          })}
        </div>
      </div>

      <div className="mt-2 space-y-1 text-xs text-muted-foreground">
        {status === null && !loadError && <p>--</p>}
        {status === null && loadError && <p role="alert" className="text-destructive">{loadError}</p>}
        {notSetUp && (onOpenSetup
          ? (
            <div className="flex items-center justify-between gap-2">
              <p>Not set up.</p>
              <Button variant="outline" size="sm" className="h-8 text-xs" onClick={onOpenSetup}>Set up</Button>
            </div>
          )
          : <p>Not set up. Choose the heater&apos;s switch under Settings &gt; Hot water.</p>
        )}
        {status && !notSetUp && (
          <p data-testid="hot-water-reason">{status.pending ? 'Waiting for the switch…' : status.state === 'starting' ? 'Starting…' : describe(status, timeZone)}</p>
        )}
        {tank !== null && <p data-testid="hot-water-tank" className="tabular-nums">{tank}</p>}
        {status?.problems.map((problem) => (
          <p key={problem.id} role="status" className="text-amber-600 dark:text-amber-400">{problem.body}</p>
        ))}
        {pressError && <p role="alert" className="text-destructive">{pressError}</p>}
        {readOnly && status !== null && !notSetUp && <p>View only: this sign-in can't switch the heater.</p>}
      </div>
    </Tile>
  )
})

/** The Hot Water tile with its status and controls from the server. */
export const LiveHotWaterTile = memo(function LiveHotWaterTile({ onOpenSetup, readOnly, distanceUnits }: { onOpenSetup?: () => void; readOnly: boolean; distanceUnits?: DistanceUnits }) {
  const hotWater = useHotWater()
  const timeZone = useVesselStateSelector(selectTimeZone)
  return (
    <HotWaterTile
      status={hotWater.status}
      loadError={hotWater.loadError}
      pending={hotWater.pending}
      pressError={hotWater.pressError}
      onPress={(p) => void hotWater.press(p)}
      onOpenSetup={onOpenSetup}
      timeZone={timeZone}
      distanceUnits={distanceUnits}
      readOnly={readOnly}
    />
  )
})
