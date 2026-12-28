import { useCallback, useEffect, useRef, useState } from 'react'

import { PumpPowerButton, PumpPowerIcon } from '@/components/pump-power-button'
import { usePumpControls } from '@/hooks/use-pump-controls'
import type { Pump } from '@/hooks/use-pumps-state'
import {
  NO_COMMANDS_LINE,
  STARTED_AT_SWITCH_LINE,
  STILL_ON_LINE,
  UNREADABLE_LINE,
  VIEW_ONLY_LINE,
  pumpActions,
  pumpAmps,
  pumpAnnouncement,
  pumpClock,
  pumpFiguresSpoken,
  pumpStopBusy,
  runsUntilSwitchedOff,
} from '@/lib/pumps'

/** How long a tap's explanation stays under the row. */
const HINT_MS = 4000

function useHint(): [string | null, (line: string | null) => void] {
  const [hint, setHint] = useState<string | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const show = useCallback((line: string | null) => {
    clearTimeout(timer.current)
    setHint(line)
    if (line !== null) timer.current = setTimeout(() => setHint(null), HINT_MS)
  }, [])
  useEffect(() => () => clearTimeout(timer.current), [])
  return [hint, show]
}

const WORD_CLASS = 'text-[10px] tracking-[0.06em] text-muted-foreground'
const FIGURE_CLASS = 'text-xs tabular-nums text-foreground'

/** What the slot under the percent says of a pump, or null to leave it to the tank. */
function pumpStatus(pump: Pump, live: boolean): React.ReactNode {
  if (!live) return null
  if (pump.still_on) return <span className="text-[10px] font-semibold tracking-[0.12em] text-red-600">STILL ON</span>
  switch (pump.state) {
    case 'off':
    // The tank's level is still good, and its CRIT must stay in sight. The line under the row says what is wrong.
    case 'unknown':
      return null
    case 'starting':
      return <span className={WORD_CLASS}>STARTING</span>
    case 'stopping':
      return <span className={WORD_CLASS}>STOPPING</span>
    case 'on': {
      const amps = pump.current_a
      const left = pump.run?.stops_in_s ?? null
      return (
        <>
          <span aria-hidden="true" className={amps === null ? WORD_CLASS : FIGURE_CLASS}>
            {amps === null ? 'ON' : pumpAmps(amps)}
          </span>
          {left !== null && <span aria-hidden="true" className={FIGURE_CLASS}>{pumpClock(left)}</span>}
          <span className="sr-only">{pumpFiguresSpoken(amps, left)}</span>
        </>
      )
    }
  }
}

interface PumpParts {
  /** For the status slot; null when the pump has nothing to say there. */
  status: React.ReactNode
  /** The power button, or its mark where nothing can be pressed. */
  button: React.ReactNode
}

interface TankPumpSlotProps {
  pump: Pump
  live: boolean
  readOnly: boolean
  /** False on a wall display and while the layout is edited. */
  interactive: boolean
  /** Draws the pump's line: the tank's own row, or a line under it. */
  children: (parts: PumpParts) => React.ReactNode
}

/**
 * One pump on the Tanks tile: its line, and under it whatever needs saying
 * about a fault, a lost feed or the last tap.
 */
export function TankPumpSlot({ pump, live, readOnly, interactive, children }: TankPumpSlotProps) {
  const controls = usePumpControls(pump.item_id)
  const [hint, showHint] = useHint()
  const offer = pumpActions(pump, live, readOnly)
  const startPending = controls.pending === 'start'
  // While a start is out the button is already Stop, so it can be taken back.
  const action = offer.stop || (startPending && !readOnly) ? 'stop' : offer.start ? 'start' : null
  const stillOn = live && pump.still_on
  const lit = startPending || (live && pump.state !== 'off' && pump.state !== 'unknown')

  const button = interactive ? (
    <PumpPowerButton
      pumpName={pump.name}
      action={action}
      busy={pumpStopBusy(pump, live, controls.pending)}
      reason={readOnly ? VIEW_ONLY_LINE : NO_COMMANDS_LINE}
      lit={lit}
      stillOn={stillOn}
      onStart={() => void controls.start()}
      onStop={() => void controls.stop()}
      onHint={showHint}
    />
  ) : (
    <PumpPowerIcon lit={lit} stillOn={stillOn} />
  )

  const canPress = interactive && !readOnly
  const lastSeenOff = pump.state === 'off' && pump.run === null
  const serverError = live && pump.message_tone === 'error' ? pump.message : ''
  const notes = [
    stillOn && <p key="still-on" className="font-semibold text-red-600">{STILL_ON_LINE}</p>,
    serverError !== '' && <p key="server" role="alert" className="text-destructive">{serverError}</p>,
    controls.error !== null && <p key="press" role="alert" className="text-destructive">{controls.error}</p>,
    live && runsUntilSwitchedOff(pump) && <p key="switch">{STARTED_AT_SWITCH_LINE}</p>,
    live && pump.state === 'unknown' && !stillOn && <p key="unreadable">{UNREADABLE_LINE}</p>,
    !live && !lastSeenOff && (
      <p key="lost">Helmcentral has lost its live feed, so this pump may still be on.{canPress && ' Tap to stop it.'}</p>
    ),
    !live && lastSeenOff && canPress && (
      <p key="lost">Helmcentral has lost its live feed, so you can&apos;t start this pump from here.</p>
    ),
    hint !== null && <p key="hint">{hint}</p>,
  ].filter(Boolean)

  return (
    <div>
      {children({ status: pumpStatus(pump, live), button })}
      {/* The one announcement: the phase, with no numbers. The figures change every second and are not live. */}
      <p role="status" className="sr-only">{pumpAnnouncement(pump, live)}</p>
      {notes.length > 0 && <div data-testid="pump-notes" className="mt-1.5 space-y-1 text-xs text-muted-foreground">{notes}</div>}
    </div>
  )
}
