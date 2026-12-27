import { Map as MapIcon, Settings2, TriangleAlert } from 'lucide-react'
import { memo, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'

import { DisplayTransformContext } from '@/components/display-shell'
import { FloorplanLightPanel } from '@/components/floorplan-light-panel'
import { PumpsFeed, TankPumpsButton, type PumpedTank, type PumpsFed } from '@/components/floorplan-tank-pumps'
import { LiveSecurityAlarmControl } from '@/components/security-alarm-tile'
import { Button } from '@/components/ui/button'
import { Popover } from '@/components/ui/popover'
import { Tile, tilePillButtonClass } from '@/components/ui/tile'
import { useFloorplanLight } from '@/hooks/use-floorplan-light'
import { useFloorplans } from '@/hooks/use-floorplans'
import { useEngineStatuses, useGaugeSubset, type EngineStatus } from '@/hooks/use-gauge-values'
import type { Pump } from '@/hooks/use-pumps-state'
import { useTankAlarmLevels, type TankLevel } from '@/hooks/use-tanks-state'
import type { FloorplanPin, FloorplanReading, FloorplanWidgetConfig } from '@/lib/dashboard-widgets'
import { propulsionId, type EquipmentTileContext } from '@/lib/equipment-tiles'
import { containedRect, fitPicture, floorplanFileUrl, floorplanLayout, floorplanPictureUrl, LABEL_CLEAR, labelOffset, spreadLabels, type FloorplanLayout, type FloorplanLight, type FloorplanSummary } from '@/lib/floorplan'
import { lampAt, lightPaths, lightState, lightsSummary, showLight, type LightState } from '@/lib/floorplan-lights'
import { bindReading, showReading, type BoundReading, type ShownReading } from '@/lib/floorplan-readings'
import { pumpsOnTank, tankPumpRun } from '@/lib/pumps'
import { severityTextClass } from '@/lib/severity'
import { cn } from '@/lib/utils'
import { useWallPageActive } from '@/lib/wall-page-active'

const PICTURE_RETRY_MS = 60_000
/** A press that moved farther than this was a drag or a scroll, not a tap. */
const TAP_SLOP = 10

/**
 * The size an element is laid out at. Layout sizes, never
 * getBoundingClientRect: the hero row scales its tile with a transform, which
 * must not change the layout the tile picks.
 */
function useLayoutSize() {
  const [element, setElement] = useState<HTMLDivElement | null>(null)
  const [size, setSize] = useState({ w: 0, h: 0 })
  const ref = useCallback((el: HTMLDivElement | null) => setElement(el), [])

  useLayoutEffect(() => {
    if (!element) return
    const set = (w: number, h: number) => setSize((prev) => (prev.w === w && prev.h === h ? prev : { w, h }))
    set(element.clientWidth, element.clientHeight)
    const observer = new ResizeObserver(([entry]) => set(entry.contentRect.width, entry.contentRect.height))
    observer.observe(element)
    return () => observer.disconnect()
  }, [element])

  return [ref, size] as const
}

interface Entry {
  key: number
  pin: FloorplanPin | null
  shown: ShownReading
  /** The tank this reading is the level of, when it has a pump. */
  tank?: PumpedTank
}

type Pinned = Entry & { pin: FloorplanPin }

/** An entry's place as the button that opens its pumps, or null where the place is plain. */
type PumpButton = (entry: Entry, place: React.ButtonHTMLAttributes<HTMLButtonElement> & { 'data-testid'?: string }) => React.ReactNode

const NO_PUMPS: Pump[] = []

function Value({ shown, className }: { shown: ShownReading; className: string }) {
  return (
    <span data-big={shown.big ? '' : undefined} className={cn('font-display tabular-nums leading-none', severityTextClass(shown.severity ?? null, 'text-foreground'), className)}>
      {shown.text}
    </span>
  )
}

/** Read out in order: the name, the value, why there is none, and the warning. */
const Pause = () => <span className="sr-only">, </span>

function Warning({ shown }: { shown: ShownReading }) {
  if (!shown.levelPhrase) return null
  return (
    <span role="img" aria-label={shown.levelPhrase} className={cn('inline-flex shrink-0', severityTextClass(shown.severity ?? null, 'text-foreground'))}>
      <TriangleAlert aria-hidden="true" className="size-4" />
    </span>
  )
}

function Notes({ shown, className }: { shown: ShownReading; className?: string }) {
  return (
    <>
      {shown.note && (
        <>
          <Pause />
          <span className={cn('text-xs text-muted-foreground', className)}>{shown.note}</span>
        </>
      )}
      {shown.caution && (
        <>
          <Pause />
          <span className={cn('text-xs text-amber-600', className)}>{shown.caution}</span>
        </>
      )}
      {shown.pump && (
        <>
          <Pause />
          <span className={cn('text-xs', shown.pump === 'Still on' ? 'font-semibold text-red-600' : 'text-muted-foreground', className)}>{shown.pump}</span>
        </>
      )}
    </>
  )
}

function LevelBar({ bar, severity }: { bar: NonNullable<ShownReading['bar']>; severity: ShownReading['severity'] }) {
  return (
    <span aria-hidden="true" className="relative block h-1 w-full basis-full rounded-full bg-muted">
      <span
        className={cn('block h-full rounded-full', severity === 'alarm' ? 'bg-red-600' : severity ? 'bg-amber-600' : 'bg-muted-foreground/70')}
        style={{ width: `${bar.percent}%` }}
      />
      {bar.warnPercent !== null && (
        <span data-testid="level-mark" className="absolute -inset-y-0.5 w-px bg-foreground" style={{ left: `${bar.warnPercent}%` }} />
      )}
    </span>
  )
}

const LIST_CLASS = {
  column: 'flex flex-col gap-3',
  row: 'flex flex-wrap gap-x-8 gap-y-3',
  // As many columns as fit, so fewer readings start below the fold.
  columns: 'grid grid-cols-[repeat(auto-fill,minmax(12rem,1fr))] content-start gap-x-8 gap-y-3',
}

function ReadingList({ entries, label, flow = 'column', control, pumpButton }: {
  entries: Entry[]
  label: string
  flow?: keyof typeof LIST_CLASS
  /** Makes an entry's row a button. */
  control?: (key: number) => React.ButtonHTMLAttributes<HTMLButtonElement>
  pumpButton?: PumpButton
}) {
  const row = flow === 'row'
  return (
    <ul aria-label={label} className={cn('min-w-0', LIST_CLASS[flow])}>
      {entries.map((entry) => {
        const { key, shown } = entry
        const shape = cn(
          'flex min-w-0 gap-x-2 gap-y-1',
          shown.big ? 'flex-col items-start' : cn('flex-wrap content-start items-baseline', row ? 'min-w-32' : 'justify-between'),
        )
        const content = (
          <>
            <span className="min-w-0 truncate text-xs text-muted-foreground">{shown.name}</span>
            <Pause />
            <span className="flex items-center gap-1.5">
              <Value shown={shown} className={shown.big ? (row ? 'text-5xl' : 'text-6xl') : 'text-[22px]'} />
              <Warning shown={shown} />
            </span>
            <Notes shown={shown} className={shown.big ? undefined : 'basis-full'} />
            {shown.bar && <LevelBar bar={shown.bar} severity={shown.severity} />}
          </>
        )
        const pumps = pumpButton?.(entry, { className: cn(shape, 'min-h-11 w-full content-center text-left'), children: content })
        if (pumps) return <li key={key} className="flex min-w-0">{pumps}</li>
        if (!control) return <li key={key} className={shape}>{content}</li>
        return (
          <li key={key} className="flex min-w-0">
            <button
              type="button"
              {...control(key)}
              className={cn(shape, 'min-h-11 w-full cursor-pointer content-center rounded-md text-left focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring')}
            >
              {content}
            </button>
          </li>
        )
      })}
    </ul>
  )
}

/** How tall a label is drawn, for keeping it inside the tile. */
function labelHeight(shown: ShownReading): number {
  return 42 + (shown.note || shown.caution ? 16 : 0) + (shown.pump ? 16 : 0) + (shown.bar ? 8 : 0)
}

/** About how wide a label is drawn, with its padding: 12 px words, and a 22 px fixed-width value. */
function labelWidth(shown: ShownReading): number {
  const words = Math.max(...[shown.name, shown.note, shown.caution, shown.pump].map((text) => (text?.length ?? 0) * 6.8))
  const value = shown.text.length * 13.3 + (shown.levelPhrase ? 22 : 0)
  return Math.max(words, value, shown.bar ? 64 : 0) + 14
}

const isAbove = (e: Pinned) => e.pin.label_y < 0
const isBelow = (e: Pinned) => e.pin.label_y > 1

export const Dot = ({ left, top, className }: { left: string | number; top: string | number; className?: string }) => (
  <span
    data-testid="pin-dot"
    aria-hidden="true"
    className={cn('absolute size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full border border-background bg-foreground', className)}
    style={{ left, top }}
  />
)

/** The picture that failed to load. A wall display never reloads, so it is asked for again. */
function useFailedPicture() {
  const [failed, setFailed] = useState<string | null>(null)
  useEffect(() => {
    if (failed === null) return
    const timer = setTimeout(() => setFailed(null), PICTURE_RETRY_MS)
    return () => clearTimeout(timer)
  }, [failed])
  return [failed, setFailed] as const
}

/** `none` is a lit lamp whose light's picture shows it. */
const LAMP_CLASS = {
  lit: 'size-1.5 bg-amber-500 ring-1 ring-black/70',
  // Clearly weaker than the other two; the dark ring holds it on a white ground.
  off: 'size-1 bg-neutral-400/70 ring-1 ring-black/70',
  silent: 'size-1.5 border border-white ring-1 ring-black/70',
  none: 'size-1.5',
}

/**
 * One light on the picture. At night a lit one adds its own picture's light; by
 * day, or while that picture isn't loaded, its lamps are amber dots, so a lit
 * circuit never looks dark. A light that is off has small dim dots, and one that
 * can't be read has hollow rings, because dark alone reads as off.
 *
 * The lamps stay mounted whatever the light does: a panel stands against them.
 * Nothing here takes a tap; the picture's box does.
 */
function Light({ plan, index, light, state, night, ringed }: {
  plan: FloorplanSummary
  index: number
  light: FloorplanLight
  state: LightState
  night: boolean
  /** Its button has the focus, or its panel is open. */
  ringed: boolean
}) {
  const [failed, setFailed] = useFailedPicture()
  const [loaded, setLoaded] = useState(false)
  const src = floorplanFileUrl(plan, light.image)
  // Mounted only while it shows: a wall display hasn't the memory to spare.
  const picture = state.kind === 'on' && night && failed !== src
  if (!picture && loaded) setLoaded(false)
  const drawn = state.kind === 'on' ? (picture && loaded ? 'none' : 'lit') : state.kind
  return (
    <>
      {picture && (
        <img
          data-testid="light-picture"
          src={src}
          alt=""
          aria-hidden="true"
          onLoad={() => setLoaded(true)}
          onError={() => setFailed(src)}
          className="pointer-events-none absolute inset-0 size-full object-contain mix-blend-plus-lighter"
          style={{ opacity: state.level }}
        />
      )}
      {light.lamps.map(([x, y], i) => (
        <span
          key={i}
          data-testid="lamp"
          data-lamp={drawn}
          data-lamp-at={`${index}-${i}`}
          aria-hidden="true"
          className={cn('pointer-events-none absolute z-10 -translate-x-1/2 -translate-y-1/2 rounded-full', LAMP_CLASS[drawn])}
          style={{ left: `${x * 100}%`, top: `${y * 100}%` }}
        >
          {ringed && (
            // White inside black, to be seen on either ground.
            <span data-testid="lamp-ring" className="absolute left-1/2 top-1/2 size-5 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-white ring-2 ring-black" />
          )}
        </span>
      ))}
    </>
  )
}

interface LightNow {
  light: FloorplanLight
  state: LightState
}

interface PictureProps {
  plan: FloorplanSummary
  night: boolean
  /** The plan's lights, in its order. */
  lights: LightNow[]
  /** The lights whose lamps carry the ring. */
  ringed: (number | null)[]
  /** The box the picture and its lamps are drawn in. */
  boxRef: React.Ref<HTMLDivElement>
  /** A tap on the picture, on a lamp or not. Absent where nothing is a target. */
  onTap?: (hit: { light: number; lamp: number } | null) => void
  onError: () => void
}

/** The lamp a tap on the screen at this point lands on, if any. */
function lampTapped(box: HTMLElement, at: { x: number; y: number }, upsideDown: boolean, lights: LightNow[]) {
  return lampAt(at, box.getBoundingClientRect(), { w: box.clientWidth, h: box.clientHeight }, upsideDown, lights.map((l) => l.light))
}

/**
 * The picture and its lights, in a box the size of the picture. `isolate` keeps
 * the blending inside it, off the tile behind.
 *
 * The box is the one thing that takes a tap, and finds the nearest lamp: lamps
 * sit closer together than a thumb, so each as its own target would overlap.
 */
function PictureBox({ plan, night, lights, ringed, boxRef, onTap, style, onError }: PictureProps & { style: React.CSSProperties }) {
  const upsideDown = useContext(DisplayTransformContext)?.rotate === 180
  const pressed = useRef<{ x: number; y: number } | null>(null)

  const click = (e: React.MouseEvent<HTMLDivElement>) => {
    const box = e.currentTarget
    const rect = box.getBoundingClientRect()
    const from = pressed.current
    pressed.current = null
    const scale = rect.width > 0 ? box.clientWidth / rect.width : 1
    if (from && Math.hypot(e.clientX - from.x, e.clientY - from.y) * scale > TAP_SLOP) return
    onTap?.(lampTapped(box, { x: e.clientX, y: e.clientY }, upsideDown, lights))
  }

  return (
    // The keyboard has a button for each light in the list.
    <div
      ref={boxRef}
      className={cn('absolute isolate', onTap && 'cursor-pointer')}
      style={style}
      onPointerDown={onTap ? (e) => { pressed.current = { x: e.clientX, y: e.clientY } } : undefined}
      onClick={onTap ? click : undefined}
    >
      <img src={floorplanPictureUrl(plan, night)} alt={plan.name} onError={onError} className="absolute inset-0 size-full object-contain" />
      {lights.map(({ light, state }, i) => (
        <Light key={`${plan.id}/${i}`} plan={plan} index={i} light={light} state={state} night={night} ringed={ringed.includes(i)} />
      ))}
    </div>
  )
}

/**
 * The picture with its pins, fitted into the area it is given. Room is kept
 * above and below only as far as labels that stand off the picture need it.
 */
function Stage({ area, pinned, pumpButton, ...picture }: PictureProps & {
  area: { w: number; h: number }
  pinned: Pinned[]
  pumpButton?: PumpButton
}) {
  const { size } = picture.plan
  const outer = (e: Pinned) => ({ off: isAbove(e) ? -e.pin.label_y : e.pin.label_y - 1, height: labelHeight(e.shown) })
  const { height: ph, above: top, below: bottom } = fitPicture(
    area, size[0] / size[1], pinned.filter(isAbove).map(outer), pinned.filter(isBelow).map(outer),
  )
  const pw = ph * (size[0] / size[1])
  const margin = (area.w - pw) / 2

  // Where each label outside the picture ends its line, after the crowd moves apart.
  const rows = new Map<number, { line: number; width: number }>()
  for (const inRow of [isAbove, isBelow]) {
    const row = pinned.filter(inRow)
    const wanted = row.map((e) => ({ line: e.pin.x * pw, width: labelWidth(e.shown), side: e.pin.side }))
    spreadLabels(wanted, -margin, pw + margin).forEach((place, i) => rows.set(row[i].key, place))
  }

  /** The middle of a label, down from the top of the stage. */
  function labelTop(e: Pinned): number {
    if (isAbove(e)) return top - labelOffset(outer(e), ph)
    if (isBelow(e)) return top + ph + labelOffset(outer(e), ph)
    const half = labelHeight(e.shown) / 2
    return Math.min(Math.max(top + e.pin.label_y * ph, half), top + ph + bottom - half)
  }

  return (
    <div className="absolute left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2" style={{ width: pw, height: top + ph + bottom }}>
      <PictureBox {...picture} style={{ left: 0, top, width: pw, height: ph }} />
      <svg aria-hidden="true" className="pointer-events-none absolute inset-0 size-full overflow-visible fill-none stroke-foreground/60">
        {pinned.map((e) => {
          const { x, y } = e.pin
          const at = labelTop(e)
          const edge = isAbove(e) ? top : top + ph
          const jog = isAbove(e) ? edge - LABEL_CLEAR : edge + LABEL_CLEAR
          const place = rows.get(e.key)
          return (
            <polyline
              key={e.key}
              points={place
                ? `${x * pw},${top + y * ph} ${x * pw},${edge} ${place.line},${jog} ${place.line},${at}`
                : `${x * pw},${top + y * ph} ${x * pw},${at}`}
            />
          )
        })}
      </svg>
      <ul aria-label="Readings on the picture">
        {pinned.map((entry) => {
          const { key, pin, shown } = entry
          const { x, y, side } = pin
          const place = rows.get(key)
          const lineX = place?.line ?? x * pw
          const room = { left: margin + lineX - 8, right: margin + pw - lineX - 8 }
          const other = side === 'left' ? 'right' : 'left'
          // Over the picture, a side with no room for words gives way to the one that has it.
          const drawn = !place && room[side] < 96 && room[other] > room[side] ? other : side
          const label = {
            'data-testid': 'pin-label',
            className: cn(
              'absolute flex -translate-y-1/2 flex-col rounded-md px-1.5 py-0.5',
              drawn === 'left' ? 'items-end text-right' : 'items-start text-left',
              !place && 'bg-card',
            ),
            style: {
              top: labelTop(entry),
              maxWidth: Math.max(0, place ? place.width - 2 : room[drawn]),
              ...(drawn === 'left' ? { right: pw - lineX + 2 } : { left: lineX + 2 }),
            },
            children: (
              <>
                <span className="max-w-full truncate text-xs text-muted-foreground">{shown.name}</span>
                <Pause />
                <span className="flex max-w-full items-center gap-1.5">
                  <Value shown={shown} className="truncate text-[22px]" />
                  <Warning shown={shown} />
                </span>
                <Notes shown={shown} />
                {shown.bar && <span className="mt-1 block w-full min-w-16"><LevelBar bar={shown.bar} severity={shown.severity} /></span>}
              </>
            ),
          }
          return (
            <li key={key}>
              <Dot left={x * pw} top={top + y * ph} className="pointer-events-none" />
              {/* A 44px touch target without a taller label: it reaches 10px past what is drawn. */}
              {pumpButton?.(entry, { ...label, className: cn(label.className, "after:absolute after:-inset-y-2.5 after:inset-x-0 after:content-['']") }) ?? <div {...label} />}
            </li>
          )
        })}
      </ul>
    </div>
  )
}

/**
 * The picture above the list. In a tile of fixed height it takes at most half,
 * or a quarter under the security switch, so a reading in alarm isn't pushed
 * out of sight. On a phone the tile grows
 * with its content, a share of that is no limit, and the picture is full width.
 */
function ListPicture({ pinned, short, ...picture }: PictureProps & {
  pinned: Pinned[]
  short: boolean
}) {
  const { size } = picture.plan
  const [ref, box] = useLayoutSize()
  const drawn = containedRect(box.w, box.h, size)
  return (
    <div ref={ref} className={cn('relative w-full shrink-0', short ? 'max-h-1/4' : 'max-h-1/2')} style={{ aspectRatio: `${size[0]} / ${size[1]}` }}>
      <PictureBox {...picture} style={drawn} />
      {pinned.map(({ key, pin }) => (
        <Dot key={key} left={drawn.left + pin.x * drawn.width} top={drawn.top + pin.y * drawn.height} className="pointer-events-none" />
      ))}
    </div>
  )
}

export interface FloorplanTileProps {
  config: FloorplanWidgetConfig
  /** Null until the list of plans has answered. */
  plans: FloorplanSummary[] | null
  plansError: string | null
  values: Record<string, number | null>
  ages: Record<string, number | null>
  engines: Record<string, EngineStatus | undefined>
  tanks: readonly TankLevel[]
  ctx: EquipmentTileContext
  distanceUnits: string
  /** The tile sits on a dark ground, so it draws the night picture. */
  night: boolean
  editing: boolean
  onConfigure: () => void
  /** The pumps, joined to tank readings by tank id. */
  pumps?: Pump[]
  /** The pumps stream is connected and heard; without it nothing is said of a pump. */
  pumpsLive?: boolean
  /** A tank reading with a pump opens the pump panel. False on a wall display. */
  interactive?: boolean
  timeZone?: string
  /** The session may not write: no security switch, no switching lights and no running pumps. */
  readOnly?: boolean
  /** For the security switch; absent where nobody can follow it. */
  onOpenSecuritySettings?: () => void
}

/** The light whose panel is, or last was, open. */
interface PanelAt {
  light: number
  anchor: Element
  /** The button it was opened from, to give the focus back to. */
  opener: HTMLElement | null
  seq: number
  open: boolean
}

/** One number for each panel opened by any tile. */
let panelsOpened = 0

export const FloorplanTile = memo(function FloorplanTile({
  config, plans, plansError, values, ages, engines, tanks, ctx, distanceUnits, night, editing, onConfigure,
  readOnly, onOpenSecuritySettings, pumps = NO_PUMPS, pumpsLive = false, interactive = false, timeZone,
}: FloorplanTileProps) {
  const [bodyRef, body] = useLayoutSize()
  const [areaRef, area] = useLayoutSize()
  const [failed, setFailed] = useFailedPicture()

  const plan = plans?.find((p) => p.id === config.plan_id)
  const src = plan ? floorplanPictureUrl(plan, night) : null
  const picture = plan && src !== failed ? plan : null
  const title = plan?.name ?? 'Floorplan'

  const entries: Entry[] = config.readings.map((reading: FloorplanReading, key) => {
    const bound = bindReading(reading, ctx)
    const shown = showReading(bound, { values, ages, engines, tanks, imperial: distanceUnits === 'imperial' })
    const entry = { key, pin: reading.pin, shown }
    const id = bound.tankSource?.slice('tanks.'.length) ?? ''
    const onTank = pumpsOnTank(pumps, id)
    if (onTank.length === 0) return entry
    // A level that can't be read has no bar.
    const level = shown.bar?.percent ?? null
    const run = tankPumpRun(onTank, pumpsLive, level !== null)
    const name = tanks.find((t) => t.id === id)?.label ?? shown.name
    return {
      ...entry,
      shown: run ? { ...shown, pump: run === 'still_on' ? 'Still on' as const : 'Pumping' as const } : shown,
      tank: { id, name, level, pumps: onTank },
    }
  })
  const pinned = entries.filter((e): e is Pinned => e.pin !== null)
  const column = entries.filter((e) => !e.pin)
  const busiest = Math.max(pinned.filter(isAbove).length, pinned.filter(isBelow).length)
  const layout: FloorplanLayout = picture ? floorplanLayout(body.w, body.h, busiest) : 'list'

  // Known from the plan, so they are listed whether or not its picture loads.
  const lights: LightNow[] = plan?.lights.map((light) => ({ light, state: lightState(light, { values, ages }) })) ?? []
  const lightEntries: Entry[] = lights.map(({ light, state }, key) => ({ key, pin: null, shown: showLight(light, state) }))
  const states = lights.map((l) => l.state)
  const summary = lightsSummary(states)

  // Switching a light (ADR 0322 §5).
  const pictureBox = useRef<HTMLDivElement>(null)
  const wall = useContext(DisplayTransformContext)
  const pageActive = useWallPageActive()
  const { commands, send, dismiss } = useFloorplanLight(config.plan_id, states)
  const [panel, setPanel] = useState<PanelAt | null>(null)
  const [focused, setFocused] = useState<number | null>(null)
  const openLight = panel?.open ? panel.light : null

  // A tank's pumps (ADR 0322 §6). Only one panel, a light's or a tank's, is open.
  const [openTank, setOpenTank] = useState<{ key: number; id: string } | null>(null)
  const pumpsTappable = interactive && !editing
  // Its button has gone, so its panel must not come back with it.
  if (openTank && !(pumpsTappable && entries.some((e) => e.key === openTank.key && e.tank?.id === openTank.id))) setOpenTank(null)

  const openPanel = (light: number, anchor: Element, opener: HTMLElement | null) => {
    setOpenTank(null)
    const seq = openLight === light && panel ? panel.seq : ++panelsOpened
    setPanel({ light, anchor, opener, seq, open: true })
  }
  const closePanel = useCallback(() => setPanel((now) => (now?.open ? { ...now, open: false } : now)), [])
  // Once a panel has left a light, the failure it showed there is done with.
  useEffect(() => {
    if (openLight === null) return
    return () => dismiss(openLight)
  }, [openLight, dismiss])
  // Where the last press began. A mouse drag on the slider can end anywhere,
  // and Safari then sends its click to the page behind.
  const pressedInPanel = useRef(false)
  useEffect(() => {
    if (openLight === null) return
    const note = (e: PointerEvent) => { pressedInPanel.current = e.target instanceof Element && e.target.closest('[role="dialog"]') !== null }
    window.addEventListener('pointerdown', note, true)
    return () => window.removeEventListener('pointerdown', note, true)
  }, [openLight])
  // What the panel stands on has gone: the page is edited or resting, or the
  // plan, the layout or the picture has changed.
  useEffect(() => {
    closePanel()
  }, [config.plan_id, layout, picture !== null, editing, pageActive, closePanel]) // eslint-disable-line react-hooks/exhaustive-deps

  // A tank's panel stays while its button is there somewhere: the picture may
  // come and go under a pump that somebody is waiting to stop.
  useEffect(() => { setOpenTank(null) }, [config.plan_id])
  // The panel open now, for one that is closing to see whether it was replaced.
  const openNow = useRef<{ light: number | null; tank: number | null }>({ light: null, tank: null })
  useLayoutEffect(() => { openNow.current = { light: openLight, tank: openTank?.key ?? null } })

  const lampElement = (light: number, lamp: number) => pictureBox.current?.querySelector(`[data-lamp-at="${light}-${lamp}"]`) ?? null
  const tap = lights.length > 0 && !editing
    ? (hit: { light: number; lamp: number } | null) => {
      const anchor = hit && lampElement(hit.light, hit.lamp)
      if (hit && anchor) openPanel(hit.light, anchor, null)
      else closePanel()
    }
    : undefined
  const onPicture = { lights, ringed: [openLight, focused], boxRef: pictureBox, onTap: tap }

  const lightButton = (light: number): React.ButtonHTMLAttributes<HTMLButtonElement> => ({
    // Said outright: a name made up from the row's parts gains stray spaces.
    'aria-label': `${[lightEntries[light].shown.name, lightEntries[light].shown.text, lightEntries[light].shown.note].filter(Boolean).join(', ')}. Opens the light's controls.`,
    onClick: (e) => {
      const button = e.currentTarget
      // Beside a wide picture the button is out of sight, so the panel stands at a lamp.
      const lamp = layout !== 'list' ? lampElement(light, 0) : null
      openPanel(light, lamp ?? button, button)
    },
    onFocus: () => setFocused(light),
    onBlur: () => setFocused(null),
  })
  const shownPanel = panel && lights[panel.light] ? panel : null

  const pumpButton: PumpButton | undefined = pumpsTappable
    ? ({ key, shown, tank }, place) => tank && (
      <TankPumpsButton
        {...place}
        aria-label={`${[shown.name, shown.text, shown.levelPhrase, shown.note, shown.caution, shown.pump].filter(Boolean).join(', ')}. Opens the pump controls.`}
        tank={tank}
        live={pumpsLive}
        readOnly={readOnly ?? false}
        timeZone={timeZone}
        open={openTank?.key === key}
        replaced={() => openNow.current.light !== null || (openNow.current.tank !== null && openNow.current.tank !== key)}
        onOpenChange={(open, press) => {
          // The touch area reaches past what is drawn. A press out there that
          // lands on a lamp was meant for the lamp, never for a pump.
          const box = pictureBox.current
          if (press && box && tap) {
            const drawn = press.button.getBoundingClientRect()
            if (press.y < drawn.top || press.y > drawn.bottom) {
              const hit = lampTapped(box, press, wall?.rotate === 180, lights)
              if (hit) {
                tap(hit)
                return false
              }
            }
          }
          if (open) closePanel()
          setOpenTank(open ? { key, id: tank.id } : null)
          return true
        }}
      />
    )
    : undefined

  let problem: string | null = null
  if (config.plan_id !== '' && !plan) {
    if (plans) problem = 'Floorplan not found'
    else if (plansError) problem = `Couldn't load the floorplans: ${plansError}`
    else problem = 'Loading the floorplan…'
  } else if (plan && !picture) {
    problem = "The picture couldn't be loaded."
  }

  // Padded so a button's focus ring isn't cut off by the box that scrolls.
  const security = config.security_switch ? (
    <div className={cn('flex w-full shrink-0 flex-col gap-1 p-[3px]', layout !== 'list' && 'max-w-60')}>
      <h3 className="text-xs text-muted-foreground">Security alarm</h3>
      <LiveSecurityAlarmControl readOnly={readOnly} onOpenSettings={onOpenSecuritySettings} />
    </div>
  ) : null

  return (
    <Tile
      title={title}
      fill
      icon={<MapIcon className="h-3.5 w-3.5 text-gauge-secondary" />}
      titleExtra={
        summary || editing ? (
          <>
            {/* Capped and truncated, so a narrow tile keeps its title and button. */}
            {summary && (
              <span data-testid="lights-summary" className="max-w-40 truncate rounded-sm bg-card px-1.5 text-xs text-muted-foreground">{summary}</span>
            )}
            {editing && (
              <button type="button" className={tilePillButtonClass} onClick={onConfigure} aria-label={`Configure ${title}`}>
                <Settings2 className="size-3.5" />
              </button>
            )}
          </>
        ) : undefined
      }
    >
      <div
        ref={bodyRef}
        data-testid="floorplan-body"
        data-layout={layout}
        className={cn(
          'flex min-h-0 min-w-0 flex-1 gap-4 pt-2',
          layout === 'beside' ? 'flex-row' : 'flex-col',
          layout === 'list' && 'overflow-y-auto',
        )}
      >
        {layout === 'list' && security}
        {config.plan_id === '' && (
          <div className="flex flex-col items-center gap-2 py-4 text-center">
            <p className="text-sm text-muted-foreground">No floorplan chosen.</p>
            <Button type="button" variant="outline" onClick={onConfigure}>Choose a floorplan</Button>
          </div>
        )}
        {problem && <p className="text-sm text-muted-foreground">{problem}</p>}

        {layout === 'beside' && (
          <div className="flex w-60 shrink-0 flex-col gap-3 overflow-y-auto">
            {security}
            {/* Auto margins centre a short list and, unlike justify-center, leave the top of a long one in reach. */}
            <div className="my-auto"><ReadingList entries={column} label="Readings" pumpButton={pumpButton} /></div>
          </div>
        )}
        {picture && layout !== 'list' && (
          <div ref={areaRef} className="relative min-h-0 min-w-0 flex-1">
            <Stage area={area} plan={picture} night={night} {...onPicture} pinned={pinned} pumpButton={pumpButton} onError={() => setFailed(src)} />
          </div>
        )}
        {layout === 'below' && (
          <div className="flex shrink-0 items-start gap-8">
            {security}
            {/* Only the readings are capped and scroll: the switch says last why a press was refused. */}
            <div className="min-w-0 flex-1 overflow-y-auto" style={{ maxHeight: body.h * 0.4 }}><ReadingList entries={column} label="Readings" pumpButton={pumpButton} flow="row" /></div>
          </div>
        )}

        {layout === 'list' && (
          <>
            {picture && (
              <ListPicture plan={picture} night={night} {...onPicture} pinned={pinned} short={security !== null} onError={() => setFailed(src)} />
            )}
            {entries.length > 0 && <ReadingList entries={[...pinned, ...column]} label="Readings" flow="columns" pumpButton={pumpButton} />}
          </>
        )}
        {/* Beside a wide picture the lamps say this to the eye; the list says it to a screen reader. */}
        {lightEntries.length > 0 && (
          <div className={layout === 'list' ? 'flex shrink-0 flex-col gap-2' : 'sr-only'}>
            <h3 className="text-xs text-muted-foreground">Lights</h3>
            <ReadingList entries={lightEntries} label="Lights" flow="columns" control={editing ? undefined : lightButton} />
          </div>
        )}
        {shownPanel && (
          <Popover
            open={shownPanel.open}
            onOpenChange={(open, details) => {
              if (open) return
              // A press on this picture is the picture's to answer: a lamp moves
              // the panel there, and bare picture closes it.
              const at = details.event.target
              const onThePicture = tap !== undefined && at instanceof Node && pictureBox.current?.contains(at)
              if (details.reason === 'outside-press' && (pressedInPanel.current || onThePicture)) {
                details.cancel()
                return
              }
              closePanel()
            }}
          >
            <FloorplanLightPanel
              anchor={shownPanel.anchor}
              opener={openTank ? null : shownPanel.opener}
              wall={wall}
              onClose={closePanel}
              planId={config.plan_id}
              index={shownPanel.light}
              seq={shownPanel.seq}
              light={lights[shownPanel.light].light}
              state={lights[shownPanel.light].state}
              open={shownPanel.open}
              readOnly={readOnly ?? false}
              sent={commands[shownPanel.light]}
              onSend={(command) => send(shownPanel.light, lights[shownPanel.light].light.label, command, lights[shownPanel.light].state)}
            />
          </Popover>
        )}
      </div>
    </Tile>
  )
})

export const LiveFloorplanTile = memo(function LiveFloorplanTile({
  config, ...rest
}: Pick<FloorplanTileProps, 'config' | 'ctx' | 'distanceUnits' | 'night' | 'editing' | 'onConfigure' | 'readOnly' | 'interactive' | 'onOpenSecuritySettings'>) {
  const { plans, error } = useFloorplans()
  const bound: BoundReading[] = useMemo(() => config.readings.map((r) => bindReading(r, rest.ctx)), [config, rest.ctx])
  const plan = plans?.find((p) => p.id === config.plan_id)
  const paths = useMemo(() => [...bound.flatMap((b) => b.paths), ...(plan?.lights.flatMap(lightPaths) ?? [])], [bound, plan])
  const { values, ages } = useGaugeSubset(paths)
  const engines = useEngineStatuses(paths.map(propulsionId).filter((id): id is string => id !== null))
  const tanks = useTankAlarmLevels()
  // The pumps stream, for a tile that shows a tank and no other.
  const tanked = bound.some((b) => b.tankSource !== undefined)
  const [fed, setFed] = useState<PumpsFed | null>(null)
  return (
    <>
      {tanked && <PumpsFeed onFed={setFed} />}
      <FloorplanTile
        config={config}
        plans={plans}
        plansError={error}
        values={values}
        ages={ages}
        engines={engines}
        tanks={tanks}
        pumps={fed?.pumps}
        pumpsLive={fed?.live}
        timeZone={fed?.timeZone}
        {...rest}
      />
    </>
  )
})
