import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from 'react'

import type { DisplayTransform } from '@/components/display-shell'
import { Button } from '@/components/ui/button'
import { PopoverContent } from '@/components/ui/popover'
import type { SentCommand } from '@/hooks/use-floorplan-light'
import { useTelemetryStatus } from '@/hooks/use-telemetry-stream'
import { useApiQuery } from '@/lib/api-query'
import type { FloorplanLight } from '@/lib/floorplan'
import { levelPercent, showLight, type LightCommand, type LightState } from '@/lib/floorplan-lights'
import { WALL_IDLE_CLOSE_MS } from '@/lib/wall-idle'
import { cn } from '@/lib/utils'

/** After the last key, so a held arrow sends one level and not fifty. */
const KEY_SETTLE_MS = 500

interface LightAnswer {
  index: number
  can_switch: boolean
  reason: string
}

function answeredLights(raw: { lights?: LightAnswer[] }): LightAnswer[] {
  if (!Array.isArray(raw.lights)) throw new Error("The server's answer about the lights couldn't be read.")
  return raw.lights
}

function progressText(command: LightCommand): string {
  if ('on' in command) return command.on ? 'Turning on…' : 'Turning off…'
  return `Setting to ${Math.round(command.level * 100)}%…`
}

interface BrightnessProps {
  /** The reading in percent; null when there is none to show, as with the light off. */
  reading: number | null
  /** The level of a command still out. */
  sent: number | null
  disabled: boolean
  onSend: (level: number) => void
}

/**
 * The level slider. It shows the operator's own position from the first
 * movement, sends once (when the pointer lets go, or shortly after the last
 * key), and shows the reading otherwise.
 */
function Brightness({ reading, sent, disabled, onSend }: BrightnessProps) {
  const id = useId()
  const [held, setHeld] = useState<number | null>(null)
  const pointer = useRef(false)
  // A scroll that began on the slider: what the browser moved it to is not wanted.
  const cancelled = useRef(false)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const latest = useRef({ reading, onSend })
  useLayoutEffect(() => { latest.current = { reading, onSend } })

  const drop = useCallback(() => {
    clearTimeout(timer.current)
    pointer.current = false
    setHeld(null)
  }, [])
  // Nothing unsent survives the slider being held still or taken away.
  useEffect(() => { if (disabled) drop() }, [disabled, drop])
  useEffect(() => () => clearTimeout(timer.current), [])

  const commit = (value: number) => {
    drop()
    if (value !== latest.current.reading) latest.current.onSend(value / 100)
  }

  const value = held ?? sent ?? reading
  return (
    <div className="space-y-1">
      <label htmlFor={id} className="text-xs text-muted-foreground">Brightness</label>
      <div className="flex items-center gap-3">
        <input
          id={id}
          type="range"
          min={1}
          max={100}
          step={1}
          // The range starts at 1, so a light dimmed to nothing rests there.
          value={value ?? 1}
          disabled={disabled}
          className="h-11 min-w-0 flex-1 cursor-pointer touch-pan-y accent-primary disabled:cursor-default disabled:opacity-50"
          onPointerDown={() => {
            clearTimeout(timer.current)
            pointer.current = true
            cancelled.current = false
          }}
          onPointerUp={(e) => { if (pointer.current) commit(Number(e.currentTarget.value)) }}
          onPointerCancel={() => {
            cancelled.current = true
            drop()
          }}
          onKeyDown={() => { cancelled.current = false }}
          onChange={(e) => {
            if (cancelled.current) return
            const next = Number(e.target.value)
            setHeld(next)
            // Keys, or an assistive technology's own adjustment: neither lets go.
            if (pointer.current) return
            clearTimeout(timer.current)
            timer.current = setTimeout(() => commit(next), KEY_SETTLE_MS)
          }}
        />
        <span data-testid="brightness-percent" className="w-12 shrink-0 text-right font-display text-xl leading-none tabular-nums">
          {value === null ? '—' : `${value}%`}
        </span>
      </div>
    </div>
  )
}

interface ControlsProps {
  planId: string
  index: number
  /** One number for each time a panel opens, so each asks afresh. */
  seq: number
  light: FloorplanLight
  state: LightState
  open: boolean
  readOnly: boolean
  sent: SentCommand | undefined
  onSend: (command: LightCommand) => void
}

function LightControls({ planId, index, seq, light, state, open, readOnly, sent, onSend }: ControlsProps) {
  const live = useTelemetryStatus() === 'connected'
  const query = useApiQuery<LightAnswer[]>({
    queryKey: ['/api/floorplans', planId, 'lights', seq],
    path: `/api/floorplans/${encodeURIComponent(planId)}/lights`,
    enabled: !readOnly,
    select: answeredLights,
  })
  const answer = query.data?.find((a) => a.index === index)

  const dimmedOut = state.kind === 'off' && state.dimmedOut
  const shown = showLight(light, state)

  // Why there are no controls, where the state line doesn't already say.
  let why: string | null = null
  if (readOnly) why = "View only: this sign-in can't switch the light."
  else if (live && state.kind !== 'silent') {
    if (query.error) why = query.error.message
    else if (query.data && !answer) why = 'This floorplan has changed. Reload the page.'
    else if (answer && !answer.can_switch) why = answer.reason
  }
  const controls = !readOnly && live && state.kind !== 'silent' && why === null
  const checking = controls && !query.data
  const out = sent !== undefined && sent.phase !== 'failed'
  const disabled = checking || out

  const isOff = state.kind === 'off' && !dimmedOut
  const reading = state.kind === 'on' ? levelPercent(state.level) : dimmedOut ? 0 : null
  const sentLevel = sent && out && 'level' in sent.command ? Math.round(sent.command.level * 100) : null

  return (
    <div className="space-y-3">
      <p className="truncate font-display text-base uppercase tracking-[0.08em]">{light.label}</p>

      {live ? (
        <p data-testid="light-state" className="font-display text-xl leading-tight tabular-nums">
          {dimmedOut ? 'On, but dimmed to 0%.' : shown.text}
          {shown.note && (
            <>
              <span className="sr-only">, </span>
              <span className="ml-2 font-sans text-xs text-muted-foreground">{shown.note}</span>
            </>
          )}
        </p>
      ) : (
        <p className="text-sm text-muted-foreground">Helmcentral has lost its live feed, so it can&apos;t tell what this light is doing.</p>
      )}

      {why !== null && <p className="text-sm text-muted-foreground">{why}</p>}
      {checking && <p className="text-xs text-muted-foreground">Checking whether this light can be switched…</p>}

      {controls && (
        <>
          <div className="flex gap-2">
            <Button
              type="button"
              variant={isOff ? 'outline' : 'default'}
              className="h-11 min-w-20 flex-1"
              aria-pressed={!isOff}
              // On does nothing to a light that is on at level 0.
              disabled={disabled || dimmedOut}
              onClick={() => onSend({ on: true })}
            >
              On
            </Button>
            <Button
              type="button"
              variant={isOff ? 'default' : 'outline'}
              className="h-11 min-w-20 flex-1"
              aria-pressed={isOff}
              disabled={disabled}
              onClick={() => onSend({ on: false })}
            >
              Off
            </Button>
          </div>
          {light.dimmable && (
            <div>
              <Brightness
                reading={reading}
                sent={sentLevel}
                disabled={disabled || isOff || !open}
                onSend={(level) => onSend({ level })}
              />
              {isOff && <p className="text-xs text-muted-foreground">Turn the light on first.</p>}
            </div>
          )}
        </>
      )}

      {out && <p role="status" className="text-sm text-muted-foreground">{progressText(sent.command)}</p>}
      {sent?.phase === 'failed' && <p role="alert" className="text-sm text-destructive">{sent.message}</p>}
    </div>
  )
}

interface FloorplanLightPanelProps extends ControlsProps {
  /** The lamp, button or row the panel stands against. */
  anchor: Element
  /** Where the focus goes back to; null when a tap on the picture opened it. */
  opener: HTMLElement | null
  /** The wall display's transform; null off the wall. */
  wall: DisplayTransform | null
  onClose: () => void
}

/**
 * One light's controls, over the Floorplan tile (ADR 0322 §5). On a wall
 * display it turns with the screen, which it is drawn outside of, and closes
 * itself when left alone.
 */
export function FloorplanLightPanel({ anchor, opener, wall, onClose, ...controls }: FloorplanLightPanelProps) {
  const popup = useRef<HTMLDivElement>(null)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const close = useRef(onClose)
  useLayoutEffect(() => { close.current = onClose })

  const idles = wall !== null && controls.open
  const touched = useCallback(() => {
    clearTimeout(timer.current)
    if (idles) timer.current = setTimeout(() => close.current(), WALL_IDLE_CLOSE_MS)
  }, [idles])
  useEffect(() => {
    touched()
    return () => clearTimeout(timer.current)
  }, [touched, controls.seq])

  return (
    <PopoverContent
      ref={popup}
      anchor={anchor}
      aria-label={controls.light.label}
      // The panel itself, so no button is one Enter away from a tap.
      initialFocus={popup}
      finalFocus={() => (opener?.isConnected ? opener : false)}
      className={cn('max-h-(--available-height) w-[min(92vw,18rem)] overflow-y-auto p-3', wall?.rotate === 180 && 'rotate-180')}
      onPointerDown={touched}
      onPointerMove={touched}
      onPointerUp={touched}
      onKeyDown={touched}
    >
      <LightControls key={`${controls.planId}/${controls.index}/${controls.seq}`} {...controls} />
    </PopoverContent>
  )
}
