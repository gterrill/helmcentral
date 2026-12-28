import { Power } from 'lucide-react'
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'

import { HOLD_TO_CONFIRM_MS } from '@/lib/hold'
import { cn } from '@/lib/utils'

const HOLD_TO_START_LINE = 'Hold to start.'

/**
 * The button's place at the end of a tank row, and the space rows without one
 * keep for it, so their bars and percents line up.
 */
export const PUMP_COLUMN_CLASS = '-ml-1 -mr-1.5 w-11 shrink-0'

const CIRCLE_CLASS = 'relative grid h-8 w-8 place-items-center overflow-hidden rounded-full border'

interface Look {
  /** Running, starting or stopping. */
  lit: boolean
  stillOn: boolean
}

function circleClass({ lit, stillOn }: Look, greyed: boolean, stop: boolean): string {
  if (greyed) return 'border-border/60 bg-muted/40 text-muted-foreground/50'
  if (stillOn) return 'border-red-600 bg-red-600 text-white'
  if (lit) return 'border-primary bg-primary text-primary-foreground'
  return cn('bg-card text-foreground', stop ? 'border-primary' : 'border-muted-foreground/60')
}

/** The same mark where nothing can be pressed: a wall display, or the layout being edited. */
export function PumpPowerIcon({ lit, stillOn }: Look) {
  return (
    <span aria-hidden="true" className={cn(PUMP_COLUMN_CLASS, 'grid place-items-center')}>
      <span data-testid="pump-power-icon" className={cn(CIRCLE_CLASS, circleClass({ lit, stillOn }, !lit && !stillOn, false))}>
        <Power className="h-4 w-4" />
      </span>
    </span>
  )
}

interface PumpPowerButtonProps extends Look {
  pumpName: string
  /** What a press does now; null when the pump can't be switched. */
  action: 'start' | 'stop' | null
  /** A stop is already under way. */
  busy: boolean
  /** Why there is no action. */
  reason: string
  onStart: () => void
  onStop: () => void
  /** A line to show for a moment, or null to clear it. */
  onHint: (line: string | null) => void
}

type Intent = 'start' | 'stop' | 'greyed' | 'none'

/** One press, from the first contact to the release. */
interface Press {
  /** Fixed when the press begins: a press that began as Start never stops, and the other way round. */
  intent: Intent
  /** The pointer's id, or the key held. */
  source: number | string
}

/**
 * Hold to start, one tap to stop. Pointer and keyboard presses are read from
 * their own events; the click event is only for a screen reader's activation,
 * which arrives with no pointer or key press and no click count.
 */
export function PumpPowerButton({ pumpName, action, busy, reason, lit, stillOn, onStart, onStop, onHint }: PumpPowerButtonProps) {
  const [holding, setHolding] = useState(false)
  const press = useRef<Press | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null)

  /** Ends the hold's clock. True if it was still running, so nothing had fired. */
  const stopClock = useCallback(() => {
    const running = timer.current !== null
    if (timer.current !== null) clearTimeout(timer.current)
    timer.current = null
    setHolding(false)
    return running
  }, [])

  const cancel = useCallback(() => {
    press.current = null
    stopClock()
  }, [stopClock])

  // Start withdrawn mid-hold: the clock stops, and does not resume if Start comes back.
  useLayoutEffect(() => {
    if (action !== 'start') stopClock()
  }, [action, stopClock])

  useEffect(() => {
    const onHidden = () => { if (document.visibilityState === 'hidden') cancel() }
    window.addEventListener('blur', cancel)
    document.addEventListener('visibilitychange', onHidden)
    return () => {
      window.removeEventListener('blur', cancel)
      document.removeEventListener('visibilitychange', onHidden)
      cancel()
    }
  }, [cancel])

  const begin = (source: number | string): Intent | null => {
    if (press.current !== null) return null
    const intent: Intent = busy ? 'none' : action ?? 'greyed'
    press.current = { intent, source }
    onHint(null)
    if (intent === 'start') {
      setHolding(true)
      timer.current = setTimeout(() => {
        timer.current = null
        setHolding(false)
        onStart()
      }, HOLD_TO_CONFIRM_MS)
    }
    return intent
  }

  const greyed = action === null

  return (
    <button
      type="button"
      aria-label={greyed ? `Power for ${pumpName}. ${reason}` : action === 'start' ? `Hold to start ${pumpName}` : `Stop ${pumpName}`}
      // Not `disabled`: a greyed button still takes the tap that asks why.
      aria-disabled={greyed || busy || undefined}
      aria-busy={busy || undefined}
      // A finger drifting off during a hold must not also turn the page.
      data-no-swipe
      className={cn(
        PUMP_COLUMN_CLASS,
        'group -my-[5px] grid h-[42px] touch-manipulation select-none place-items-center focus-visible:outline-hidden [-webkit-touch-callout:none]',
        greyed || busy ? 'cursor-default' : 'cursor-pointer',
      )}
      onContextMenu={(e) => e.preventDefault()}
      onPointerDown={(e) => {
        if (!e.isPrimary || e.button !== 0) return
        // A touch is captured by default, which would hide the finger leaving the button.
        if (e.currentTarget.hasPointerCapture?.(e.pointerId)) e.currentTarget.releasePointerCapture(e.pointerId)
        begin(e.pointerId)
      }}
      onPointerUp={(e) => {
        const was = press.current
        if (was === null || was.source !== e.pointerId) return
        press.current = null
        const early = stopClock()
        if (was.intent === 'stop') onStop()
        else if (was.intent === 'greyed') onHint(reason)
        else if (was.intent === 'start' && early) onHint(HOLD_TO_START_LINE)
      }}
      onPointerLeave={(e) => { if (press.current?.source === e.pointerId) cancel() }}
      onPointerCancel={(e) => { if (press.current?.source === e.pointerId) cancel() }}
      onKeyDown={(e) => {
        // With Cmd held a Mac never reports the other key's release, so a chord can't be a hold.
        if (e.metaKey || e.ctrlKey || e.altKey || ['Meta', 'Control', 'Alt'].includes(e.key)) {
          if (typeof press.current?.source === 'string') cancel()
          return
        }
        if (e.key !== 'Enter' && e.key !== ' ') return
        // No click from the keyboard: the press is handled here.
        e.preventDefault()
        if (e.repeat) return
        const intent = begin(e.key)
        if (intent === 'stop') onStop()
        else if (intent === 'greyed') onHint(reason)
      }}
      onKeyUp={(e) => {
        if (e.key !== 'Enter' && e.key !== ' ') return
        e.preventDefault()
        const was = press.current
        if (was === null || was.source !== e.key) return
        press.current = null
        if (stopClock() && was.intent === 'start') onHint(HOLD_TO_START_LINE)
      }}
      onBlur={() => { if (typeof press.current?.source === 'string') cancel() }}
      onClick={(e) => {
        if (e.detail !== 0 || press.current !== null || busy) return
        if (action === 'stop') onStop()
        else onHint(action === 'start' ? HOLD_TO_START_LINE : reason)
      }}
    >
      <span
        className={cn(
          CIRCLE_CLASS,
          'group-focus-visible:ring-2 group-focus-visible:ring-ring group-focus-visible:ring-offset-2 group-focus-visible:ring-offset-background',
          circleClass({ lit, stillOn }, greyed, action === 'stop'),
        )}
      >
        <span
          aria-hidden="true"
          data-testid="pump-hold-fill"
          className={cn(
            'pointer-events-none absolute inset-0 bg-primary/30 transition-transform ease-linear motion-reduce:transition-none',
            holding ? 'translate-y-0' : 'translate-y-full',
          )}
          style={{ transitionDuration: holding ? `${HOLD_TO_CONFIRM_MS}ms` : '0ms' }}
        />
        <Power aria-hidden="true" className="relative h-4 w-4" />
      </span>
    </button>
  )
}
