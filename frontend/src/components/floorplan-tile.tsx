import { Map as MapIcon, Settings2, TriangleAlert } from 'lucide-react'
import { memo, useCallback, useLayoutEffect, useMemo, useState } from 'react'

import { Button } from '@/components/ui/button'
import { Tile, tilePillButtonClass } from '@/components/ui/tile'
import { useFloorplans } from '@/hooks/use-floorplans'
import { useEngineStatuses, useGaugeSubset, type EngineStatus } from '@/hooks/use-gauge-values'
import { useTankAlarmLevels, type TankLevel } from '@/hooks/use-tanks-state'
import type { FloorplanPin, FloorplanReading, FloorplanWidgetConfig } from '@/lib/dashboard-widgets'
import { propulsionId, type EquipmentTileContext } from '@/lib/equipment-tiles'
import { floorplanLayout, floorplanPictureUrl, type FloorplanLayout, type FloorplanSummary } from '@/lib/floorplan'
import { bindReading, showReading, type BoundReading, type ShownReading } from '@/lib/floorplan-readings'
import { severityTextClass } from '@/lib/severity'
import { cn } from '@/lib/utils'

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

function ReadingList({ entries, label, row }: { entries: Entry[]; label: string; row?: boolean }) {
  return (
    <ul aria-label={label} className={cn('flex min-w-0', row ? 'flex-wrap gap-x-8 gap-y-3' : 'flex-col gap-3')}>
      {entries.map(({ key, shown }) => (
        <li
          key={key}
          className={cn(
            'flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-1',
            shown.big ? 'flex-col items-start' : row ? 'min-w-32' : 'justify-between',
          )}
        >
          <span className="min-w-0 truncate text-xs text-muted-foreground">{shown.name}</span>
          <Pause />
          <span className="flex items-center gap-1.5">
            <Value shown={shown} className={shown.big ? (row ? 'text-5xl' : 'text-6xl') : 'text-[22px]'} />
            <Warning shown={shown} />
          </span>
          <Notes shown={shown} className="basis-full" />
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

const Dot = ({ left, top }: { left: string | number; top: string | number }) => (
  <span
    data-testid="pin-dot"
    aria-hidden="true"
    className="absolute size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full border border-background bg-gauge-primary"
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
  pinned: Entry[]
  onError: () => void
}) {
  const above = pinned.filter((e) => e.pin!.label_y < 0)
  const below = pinned.filter((e) => e.pin!.label_y > 1)
  const t = Math.max(0, ...above.map((e) => -e.pin!.label_y))
  const b = Math.max(0, ...below.map((e) => e.pin!.label_y - 1))
  const topPad = Math.max(0, ...above.map((e) => labelHeight(e.shown) / 2))
  const bottomPad = Math.max(0, ...below.map((e) => labelHeight(e.shown) / 2))
  const aspect = size[0] / size[1]
  const ph = Math.max(0, Math.min(area.w / aspect, (area.h - topPad - bottomPad) / (1 + t + b)))
  const pw = ph * aspect
  const top = t * ph + topPad
  const bottom = b * ph + bottomPad
  const margin = (area.w - pw) / 2

  return (
    <div className="absolute left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2" style={{ width: pw, height: top + ph + bottom }}>
      <img src={src} alt={alt} onError={onError} className="absolute left-0 block max-w-none" style={{ top, width: pw, height: ph }} />
      <ul aria-label="Readings on the picture">
        {pinned.map(({ key, pin, shown }) => {
          const { x, y, label_y: labelY, side } = pin!
          const lineX = x * pw
          const dotY = top + y * ph
          const half = labelHeight(shown) / 2
          const labelAt = Math.min(Math.max(top + labelY * ph, half), top + ph + bottom - half)
          const room = { left: margin + lineX - 8, right: margin + pw - lineX - 8 }
          const other = side === 'left' ? 'right' : 'left'
          // A side with no room for words gives way to the one that has it.
          const drawn = room[side] < 96 && room[other] > room[side] ? other : side
          return (
            <li key={key}>
              <Dot left={lineX} top={dotY} />
              <span
                aria-hidden="true"
                className="absolute w-px bg-foreground/60"
                style={{ left: lineX, top: Math.min(dotY, labelAt), height: Math.abs(dotY - labelAt) }}
              />
              <div
                data-testid="pin-label"
                className={cn(
                  'absolute flex -translate-y-1/2 flex-col rounded-md px-1.5 py-0.5',
                  drawn === 'left' ? 'items-end text-right' : 'items-start',
                  labelY >= 0 && labelY <= 1 && 'bg-card',
                )}
                style={{
                  top: labelAt,
                  maxWidth: Math.max(0, room[drawn]),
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
}

export const FloorplanTile = memo(function FloorplanTile({
  config, plans, plansError, values, ages, engines, tanks, ctx, distanceUnits, night, editing, onConfigure,
}: FloorplanTileProps) {
  const [bodyRef, body] = useLayoutSize()
  const [areaRef, area] = useLayoutSize()
  const [failed, setFailed] = useState<string | null>(null)

  const plan = plans?.find((p) => p.id === config.plan_id)
  const src = plan ? floorplanPictureUrl(plan, night) : null
  const picture = plan && src !== failed ? plan : null
  const layout: FloorplanLayout = picture ? floorplanLayout(body.w) : 'list'
  const title = plan?.name ?? 'Floorplan'

  const entries: Entry[] = config.readings.map((reading: FloorplanReading, key) => ({
    key,
    pin: reading.pin,
    shown: showReading(bindReading(reading, ctx), { values, ages, engines, tanks, imperial: distanceUnits === 'imperial' }),
  }))
  const pinned = entries.filter((e) => e.pin)
  const column = entries.filter((e) => !e.pin)

  let problem: string | null = null
  if (config.plan_id !== '' && !plan) {
    if (plans) problem = 'Floorplan not found'
    else if (plansError) problem = `Couldn't load the floorplans: ${plansError}`
    else problem = 'Loading the floorplan…'
  } else if (plan && !picture) {
    problem = "The picture couldn't be loaded."
  }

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
        {config.plan_id === '' && (
          <div className="flex flex-col items-center gap-2 py-4 text-center">
            <p className="text-sm text-muted-foreground">No floorplan chosen.</p>
            <Button type="button" variant="outline" onClick={onConfigure}>Choose a floorplan</Button>
          </div>
        )}
        {problem && <p className="text-sm text-muted-foreground">{problem}</p>}

        {layout === 'beside' && (
          <div className="flex w-60 shrink-0 flex-col justify-center overflow-y-auto">
            <ReadingList entries={column} label="Readings" />
          </div>
        )}
        {picture && layout !== 'list' && (
          <div ref={areaRef} className="relative min-h-0 min-w-0 flex-1">
            <Stage area={area} size={picture.size} src={src!} alt={picture.name} pinned={pinned} onError={() => setFailed(src)} />
          </div>
        )}
        {layout === 'below' && <ReadingList entries={column} label="Readings" row />}

        {layout === 'list' && (
          <>
            {picture && (
              <div className="relative w-full shrink-0" style={{ aspectRatio: `${picture.size[0]} / ${picture.size[1]}` }}>
                <img src={src!} alt={picture.name} onError={() => setFailed(src)} className="absolute inset-0 size-full" />
                {pinned.map(({ key, pin }) => <Dot key={key} left={`${pin!.x * 100}%`} top={`${pin!.y * 100}%`} />)}
              </div>
            )}
            {entries.length > 0 && <ReadingList entries={[...pinned, ...column]} label="Readings" />}
          </>
        )}
      </div>
    </Tile>
  )
})

export const LiveFloorplanTile = memo(function LiveFloorplanTile({
  config, ...rest
}: Pick<FloorplanTileProps, 'config' | 'ctx' | 'distanceUnits' | 'night' | 'editing' | 'onConfigure'>) {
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
