import { Map as MapIcon, Settings2, TriangleAlert } from 'lucide-react'
import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useState } from 'react'

import { LiveSecurityAlarmControl } from '@/components/security-alarm-tile'
import { Button } from '@/components/ui/button'
import { Tile, tilePillButtonClass } from '@/components/ui/tile'
import { useFloorplans } from '@/hooks/use-floorplans'
import { useEngineStatuses, useGaugeSubset, type EngineStatus } from '@/hooks/use-gauge-values'
import { useTankAlarmLevels, type TankLevel } from '@/hooks/use-tanks-state'
import type { FloorplanPin, FloorplanReading, FloorplanWidgetConfig } from '@/lib/dashboard-widgets'
import { propulsionId, type EquipmentTileContext } from '@/lib/equipment-tiles'
import { containedRect, fitPicture, floorplanLayout, floorplanPictureUrl, LABEL_CLEAR, labelOffset, spreadLabels, type FloorplanLayout, type FloorplanSummary } from '@/lib/floorplan'
import { bindReading, showReading, type BoundReading, type ShownReading } from '@/lib/floorplan-readings'
import { severityTextClass } from '@/lib/severity'
import { cn } from '@/lib/utils'

const PICTURE_RETRY_MS = 60_000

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
}

type Pinned = Entry & { pin: FloorplanPin }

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

function ReadingList({ entries, label, flow = 'column' }: { entries: Entry[]; label: string; flow?: keyof typeof LIST_CLASS }) {
  const row = flow === 'row'
  return (
    <ul aria-label={label} className={cn('min-w-0', LIST_CLASS[flow])}>
      {entries.map(({ key, shown }) => (
        <li
          key={key}
          className={cn(
            'flex min-w-0 gap-x-2 gap-y-1',
            shown.big ? 'flex-col items-start' : cn('flex-wrap content-start items-baseline', row ? 'min-w-32' : 'justify-between'),
          )}
        >
          <span className="min-w-0 truncate text-xs text-muted-foreground">{shown.name}</span>
          <Pause />
          <span className="flex items-center gap-1.5">
            <Value shown={shown} className={shown.big ? (row ? 'text-5xl' : 'text-6xl') : 'text-[22px]'} />
            <Warning shown={shown} />
          </span>
          <Notes shown={shown} className={shown.big ? undefined : 'basis-full'} />
          {shown.bar && <LevelBar bar={shown.bar} severity={shown.severity} />}
        </li>
      ))}
    </ul>
  )
}

/** How tall a label is drawn, for keeping it inside the tile. */
function labelHeight(shown: ShownReading): number {
  return 42 + (shown.note || shown.caution ? 16 : 0) + (shown.bar ? 8 : 0)
}

/** About how wide a label is drawn, with its padding: 12 px words, and a 22 px fixed-width value. */
function labelWidth(shown: ShownReading): number {
  const words = Math.max(...[shown.name, shown.note, shown.caution].map((text) => (text?.length ?? 0) * 6.8))
  const value = shown.text.length * 13.3 + (shown.levelPhrase ? 22 : 0)
  return Math.max(words, value, shown.bar ? 64 : 0) + 14
}

const isAbove = (e: Pinned) => e.pin.label_y < 0
const isBelow = (e: Pinned) => e.pin.label_y > 1

export const Dot = ({ left, top, className }: { left: string | number; top: string | number; className?: string }) => (
  <span
    data-testid="pin-dot"
    aria-hidden="true"
    className={cn('absolute size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full border border-background bg-gauge-primary', className)}
    style={{ left, top }}
  />
)

/**
 * The picture with its pins, fitted into the area it is given. Room is kept
 * above and below only as far as labels that stand off the picture need it.
 */
function Stage({ area, size, src, alt, pinned, onError }: {
  area: { w: number; h: number }
  size: [number, number]
  src: string
  alt: string
  pinned: Pinned[]
  onError: () => void
}) {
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
      <img src={src} alt={alt} onError={onError} className="absolute left-0 block max-w-none" style={{ top, width: pw, height: ph }} />
      <svg aria-hidden="true" className="absolute inset-0 size-full overflow-visible fill-none stroke-foreground/60">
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
          return (
            <li key={key}>
              <Dot left={x * pw} top={top + y * ph} />
              <div
                data-testid="pin-label"
                className={cn(
                  'absolute flex -translate-y-1/2 flex-col rounded-md px-1.5 py-0.5',
                  drawn === 'left' ? 'items-end text-right' : 'items-start',
                  !place && 'bg-card',
                )}
                style={{
                  top: labelTop(entry),
                  maxWidth: Math.max(0, place ? place.width - 2 : room[drawn]),
                  ...(drawn === 'left' ? { right: pw - lineX + 2 } : { left: lineX + 2 }),
                }}
              >
                <span className="max-w-full truncate text-xs text-muted-foreground">{shown.name}</span>
                <Pause />
                <span className="flex max-w-full items-center gap-1.5">
                  <Value shown={shown} className="truncate text-[22px]" />
                  <Warning shown={shown} />
                </span>
                <Notes shown={shown} />
                {shown.bar && <span className="mt-1 block w-full min-w-16"><LevelBar bar={shown.bar} severity={shown.severity} /></span>}
              </div>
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
function ListPicture({ size, src, alt, pinned, short, onError }: {
  size: [number, number]
  src: string
  alt: string
  pinned: Pinned[]
  short: boolean
  onError: () => void
}) {
  const [ref, box] = useLayoutSize()
  const drawn = containedRect(box.w, box.h, size)
  return (
    <div ref={ref} className={cn('relative w-full shrink-0', short ? 'max-h-1/4' : 'max-h-1/2')} style={{ aspectRatio: `${size[0]} / ${size[1]}` }}>
      <img src={src} alt={alt} onError={onError} className="absolute inset-0 size-full object-contain" />
      {pinned.map(({ key, pin }) => (
        <Dot key={key} left={drawn.left + pin.x * drawn.width} top={drawn.top + pin.y * drawn.height} />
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
  /** For the security switch: the session may not write. */
  readOnly?: boolean
  /** For the security switch; absent where nobody can follow it. */
  onOpenSecuritySettings?: () => void
}

export const FloorplanTile = memo(function FloorplanTile({
  config, plans, plansError, values, ages, engines, tanks, ctx, distanceUnits, night, editing, onConfigure,
  readOnly, onOpenSecuritySettings,
}: FloorplanTileProps) {
  const [bodyRef, body] = useLayoutSize()
  const [areaRef, area] = useLayoutSize()
  const [failed, setFailed] = useState<string | null>(null)

  // A wall display never reloads, so a picture that failed is asked for again.
  useEffect(() => {
    if (failed === null) return
    const timer = setTimeout(() => setFailed(null), PICTURE_RETRY_MS)
    return () => clearTimeout(timer)
  }, [failed])

  const plan = plans?.find((p) => p.id === config.plan_id)
  const src = plan ? floorplanPictureUrl(plan, night) : null
  const picture = plan && src !== failed ? plan : null
  const title = plan?.name ?? 'Floorplan'

  const entries: Entry[] = config.readings.map((reading: FloorplanReading, key) => ({
    key,
    pin: reading.pin,
    shown: showReading(bindReading(reading, ctx), { values, ages, engines, tanks, imperial: distanceUnits === 'imperial' }),
  }))
  const pinned = entries.filter((e): e is Pinned => e.pin !== null)
  const column = entries.filter((e) => !e.pin)
  const busiest = Math.max(pinned.filter(isAbove).length, pinned.filter(isBelow).length)
  const layout: FloorplanLayout = picture ? floorplanLayout(body.w, body.h, busiest) : 'list'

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
        editing ? (
          <button type="button" className={tilePillButtonClass} onClick={onConfigure} aria-label={`Configure ${title}`}>
            <Settings2 className="size-3.5" />
          </button>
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
            <div className="my-auto"><ReadingList entries={column} label="Readings" /></div>
          </div>
        )}
        {picture && layout !== 'list' && (
          <div ref={areaRef} className="relative min-h-0 min-w-0 flex-1">
            <Stage area={area} size={picture.size} src={src!} alt={picture.name} pinned={pinned} onError={() => setFailed(src)} />
          </div>
        )}
        {layout === 'below' && (
          <div className="flex shrink-0 items-start gap-8">
            {security}
            {/* Only the readings are capped and scroll: the switch says last why a press was refused. */}
            <div className="min-w-0 flex-1 overflow-y-auto" style={{ maxHeight: body.h * 0.4 }}><ReadingList entries={column} label="Readings" flow="row" /></div>
          </div>
        )}

        {layout === 'list' && (
          <>
            {picture && (
              <ListPicture size={picture.size} src={src!} alt={picture.name} pinned={pinned} short={security !== null} onError={() => setFailed(src)} />
            )}
            {entries.length > 0 && <ReadingList entries={[...pinned, ...column]} label="Readings" flow="columns" />}
          </>
        )}
      </div>
    </Tile>
  )
})

export const LiveFloorplanTile = memo(function LiveFloorplanTile({
  config, ...rest
}: Pick<FloorplanTileProps, 'config' | 'ctx' | 'distanceUnits' | 'night' | 'editing' | 'onConfigure' | 'readOnly' | 'onOpenSecuritySettings'>) {
  const { plans, error } = useFloorplans()
  const bound: BoundReading[] = useMemo(() => config.readings.map((r) => bindReading(r, rest.ctx)), [config, rest.ctx])
  const paths = useMemo(() => bound.flatMap((b) => b.paths), [bound])
  const { values, ages } = useGaugeSubset(paths)
  const engines = useEngineStatuses(paths.map(propulsionId).filter((id): id is string => id !== null))
  const tanks = useTankAlarmLevels()
  return (
    <FloorplanTile
      config={config}
      plans={plans}
      plansError={error}
      values={values}
      ages={ages}
      engines={engines}
      tanks={tanks}
      {...rest}
    />
  )
})
