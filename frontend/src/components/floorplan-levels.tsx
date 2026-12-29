/**
 * The parts of a Floorplan tile with several levels (ADR 0323): the overview's
 * pictures, the level names beside them, and the list and row of buttons a
 * narrow or short tile gets instead.
 */
import { TriangleAlert } from 'lucide-react'
import { useEffect, useState } from 'react'

import { GROW_CLASS, useFailedPicture, useLayoutSize, type LightNow } from '@/components/floorplan-picture'
import { Pause, Warning } from '@/components/floorplan-reading-list'
import { floorplanFileUrl, floorplanPictureUrl, type FloorplanSummary } from '@/lib/floorplan'
import { levelSummary, levelWorst, plateSize, TILT, type Plate, type PlateRow, type SummaryLine } from '@/lib/floorplan-levels'
import type { ShownReading } from '@/lib/floorplan-readings'
import { severityTextClass } from '@/lib/severity'
import { cn } from '@/lib/utils'

export interface Level {
  id: string
  /** Undefined when the plan is missing. */
  plan: FloorplanSummary | undefined
  lights: LightNow[]
  /** The readings pinned on it, in the tile's order. */
  readings: ShownReading[]
}

const PICTURE_RETRY_MS = 60_000
/** The tallest a level's picture is in the list. */
const LIST_PICTURE_MAX = 120

const levelName = (level: Level) => level.plan?.name ?? 'Floorplan not found'

const FOCUS_CLASS = 'focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring'

/**
 * One level's small picture, tilted flat by drawing it shorter than it is, with
 * the lit lights' small pictures over it by night. Its box is its drawn size:
 * no transform holds the blended pictures, and nothing is laid out full size.
 * Only small ones are ever asked for: full-size ones for every level are what
 * would exhaust a wall display.
 *
 * Lit lamps get a dot by day, or when their light's picture has failed. The dots
 * lie outside the tilted box, so they stay round.
 */
function LevelPicture({ plan, lights, night, plate, row, from, onOpen }: {
  plan: FloorplanSummary
  lights: LightNow[]
  night: boolean
  plate: Plate
  /** Its row, for the words that stand in for a picture that isn't loaded. */
  row: PlateRow
  from?: string
  onOpen?: () => void
}) {
  const [failed, setFailed] = useFailedPicture()
  const [failedLights, setFailedLights] = useState<ReadonlySet<string>>(new Set())
  useEffect(() => {
    if (failedLights.size === 0) return
    const timer = setTimeout(() => setFailedLights(new Set()), PICTURE_RETRY_MS)
    return () => clearTimeout(timer)
  }, [failedLights])

  const src = floorplanPictureUrl(plan, night, true)
  if (!plan.small || failed === src) {
    return (
      <span
        className={cn('absolute inset-x-0 flex items-center justify-center text-sm text-muted-foreground', onOpen && 'cursor-pointer')}
        style={{ top: row.top, height: row.height }}
        onClick={onOpen}
      >
        Picture not loaded
      </span>
    )
  }
  const { width, height } = plateSize(plan, plate)
  const lit = lights.flatMap(({ light, state }) => (state.kind === 'on' ? [{ light, level: state.level }] : []))
  // Filled, not fitted: the box is the tilted shape. Decoded before painting,
  // so a level that comes back into view is never blank for a moment.
  const img = 'absolute inset-0 size-full object-fill [image-orientation:none]'
  return (
    <>
      <span
        data-testid="level-plate"
        aria-hidden="true"
        className={cn('absolute isolate block', onOpen && 'cursor-pointer', from && GROW_CLASS)}
        style={{ left: plate.x, top: plate.y, width, height, ...(from ? { '--from': from } : {}) } as React.CSSProperties}
        onClick={onOpen}
      >
        <img src={src} alt="" decoding="sync" onError={() => setFailed(src)} className={img} />
        {night && lit.filter(({ light }) => !failedLights.has(light.image)).map(({ light, level }) => (
          <img
            key={light.image}
            src={floorplanFileUrl(plan, light.image, true)}
            alt=""
            decoding="sync"
            onError={() => setFailedLights((now) => new Set(now).add(light.image))}
            className={cn(img, 'mix-blend-plus-lighter')}
            style={{ opacity: level }}
          />
        ))}
      </span>
      {lit.filter(({ light }) => !night || failedLights.has(light.image)).flatMap(({ light }) => light.lamps.map(([x, y], i) => (
        <span
          key={`${light.image}-${i}`}
          data-testid="lamp"
          data-lamp="lit"
          aria-hidden="true"
          className="pointer-events-none absolute z-10 block size-1.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-amber-500 ring-1 ring-black/70"
          style={{ left: plate.x + x * width, top: plate.y + y * height }}
        />
      )))}
    </>
  )
}

/** The overview's pictures, placed by `levelPlates`. A later one lies over an earlier one and takes its taps. */
export function LevelPlates({ levels, rows, plates, night, back, onOpen }: {
  levels: Level[]
  rows: PlateRow[]
  plates: (Plate | null)[]
  night: boolean
  /** The level just left, and where its picture shrinks back from. */
  back: { id: string; from: string } | null
  onOpen?: (id: string) => void
}) {
  return (
    <>
      {levels.map((level, i) => level.plan && plates[i] && (
        <LevelPicture
          key={level.id}
          plan={level.plan}
          lights={level.lights}
          night={night}
          plate={plates[i]}
          row={rows[i]}
          from={back?.id === level.id ? back.from : undefined}
          onOpen={onOpen && (() => onOpen(level.id))}
        />
      ))}
    </>
  )
}

/** One of the two lines under a level's name. */
function Line({ line }: { line: SummaryLine }) {
  if ('text' in line) return <span className={cn('block text-sm', severityTextClass(line.severity, 'text-foreground'))}>{line.text}</span>
  const { shown } = line
  const stillOn = shown.pump === 'Still on'
  return (
    <span className="flex w-full min-w-0 items-center gap-1.5 text-sm">
      {/* A caution names its own source, so it stands where the name would. */}
      {shown.caution ? (
        <>
          <span className="sr-only">{shown.name}, </span>
          <span className="min-w-0 flex-1 truncate text-amber-600">{shown.caution}</span>
        </>
      ) : <span className="min-w-0 flex-1 truncate text-muted-foreground">{shown.name}</span>}
      <Pause />
      {stillOn && <span className="shrink-0 font-semibold text-red-600">Still on</span>}
      <span className={cn('shrink-0 font-display text-base tabular-nums', severityTextClass(shown.severity ?? null, 'text-foreground'))}>{shown.text}</span>
      <Warning shown={shown} />
      {stillOn && !shown.levelPhrase && <TriangleAlert aria-hidden="true" className="size-4 shrink-0 text-red-600" />}
      {shown.note && <span className="sr-only">, {shown.note}</span>}
    </span>
  )
}

function summaryOf(level: Level) {
  return levelSummary(level.readings, level.lights.map((l) => l.state))
}

function Lines({ lines }: { lines: SummaryLine[] }) {
  return lines.map((line, i) => (
    <span key={i} className="block w-full min-w-0">
      <Pause />
      <Line line={line} />
    </span>
  ))
}

/**
 * The level names beside the picture. On the overview they take equal shares of
 * its height, so each is level with its picture; with a level open they are
 * cards, with All levels under them. `onOpen` is absent while the page is
 * edited, and then nothing here is a button.
 */
export function LevelNames({ levels, open, onOpen, onAll }: {
  levels: Level[]
  open: string | null
  onOpen?: (id: string) => void
  onAll: () => void
}) {
  return (
    <nav aria-label="Levels" className={cn('flex w-[244px] shrink-0 flex-col overflow-y-auto', open !== null && 'gap-1')}>
      {levels.map((level) => {
        const { lights, lines } = summaryOf(level)
        const current = level.id === open
        const shape = cn(
          'flex min-w-0 flex-1 basis-0 flex-col justify-center gap-0.5 text-left',
          open !== null && cn('rounded-lg border px-3', current ? 'border-foreground bg-muted' : 'border-border'),
        )
        const content = (
          <>
            <span className="block max-w-full truncate text-xl font-medium">{levelName(level)}</span>
            {lights && (
              <span className="block text-sm text-muted-foreground">
                <Pause />
                {lights}
              </span>
            )}
            <Lines lines={lines} />
          </>
        )
        return onOpen ? (
          <button
            key={level.id}
            type="button"
            data-level-name={level.id}
            aria-current={current ? 'true' : undefined}
            className={cn(shape, 'cursor-pointer rounded-lg', FOCUS_CLASS)}
            onClick={() => onOpen(level.id)}
          >
            {content}
          </button>
        ) : <div key={level.id} className={shape}>{content}</div>
      })}
      {open !== null && (
        <button
          type="button"
          data-level-view=""
          onClick={onAll}
          className={cn('h-11 shrink-0 cursor-pointer rounded-lg border bg-muted text-base font-medium', FOCUS_CLASS)}
        >
          All levels
        </button>
      )}
    </nav>
  )
}

/** A level's picture in the list: at the row's width, and no taller than 120 px. */
function ListLevelPicture({ plan, lights, night }: { plan: FloorplanSummary; lights: LightNow[]; night: boolean }) {
  const [ref, box] = useLayoutSize()
  const [width, height] = plan.size
  const k = Math.max(0, Math.min(box.w / width, LIST_PICTURE_MAX / (height * TILT)))
  const tall = height * k * TILT
  return (
    <span
      ref={ref}
      className="relative block w-full"
      style={{ aspectRatio: `${width} / ${height * TILT}`, maxHeight: LIST_PICTURE_MAX }}
    >
      <LevelPicture
        plan={plan}
        lights={lights}
        night={night}
        plate={{ x: (box.w - width * k) / 2, y: (box.h - tall) / 2, kx: k, ky: k * TILT }}
        row={{ top: 0, height: box.h }}
      />
    </span>
  )
}

/** The overview as a list: each level a button, from the top of the boat down. */
export function LevelList({ levels, night, onOpen }: {
  levels: Level[]
  night: boolean
  onOpen?: (id: string) => void
}) {
  return (
    <div className="flex shrink-0 flex-col gap-3">
      {levels.map((level) => {
        const { lights, lines } = summaryOf(level)
        const shape = 'flex w-full min-w-0 flex-col gap-1 text-left'
        const content = (
          <>
            {level.plan && <ListLevelPicture plan={level.plan} lights={level.lights} night={night} />}
            <span className="flex w-full items-baseline justify-between gap-2">
              <span className="min-w-0 truncate text-lg font-medium">{levelName(level)}</span>
              {lights && (
                <span className="shrink-0 text-sm text-muted-foreground">
                  <Pause />
                  {lights}
                </span>
              )}
            </span>
            <Lines lines={lines} />
          </>
        )
        return (
          // The line is the wrapper's: a rounded button would bend its ends.
          <div key={level.id} className="border-b pb-3">
            {onOpen ? (
              <button type="button" data-level-name={level.id} className={cn(shape, 'cursor-pointer rounded-md', FOCUS_CLASS)} onClick={() => onOpen(level.id)}>
                {content}
              </button>
            ) : <div className={shape}>{content}</div>}
          </div>
        )
      })}
    </div>
  )
}

/**
 * The row of buttons over an open level in the list. A level with a reading
 * that has crossed a level says so, so it isn't hidden by the one that is open.
 */
export function LevelTabs({ levels, open, onOpen, onAll }: {
  levels: Level[]
  open: string
  onOpen: (id: string) => void
  onAll: () => void
}) {
  const shape = cn('inline-flex min-h-11 min-w-0 cursor-pointer items-center justify-center gap-1.5 rounded-lg border px-3 text-sm', FOCUS_CLASS)
  return (
    <div role="group" aria-label="Levels" data-level-view="" className="grid shrink-0 grid-cols-[repeat(auto-fit,minmax(9rem,1fr))] gap-2 p-[3px]">
      <button type="button" className={shape} onClick={onAll}>All levels</button>
      {levels.map((level) => {
        const current = level.id === open
        const worst = current ? null : levelWorst(level.readings)
        return (
          <button
            key={level.id}
            type="button"
            data-level-tab={level.id}
            aria-current={current ? 'true' : undefined}
            className={cn(shape, current && 'border-foreground bg-muted')}
            onClick={() => onOpen(level.id)}
          >
            {levelName(level)}
            {worst && (
              <>
                <span className="sr-only"> </span>
                <span role="img" aria-label={worst === 'alarm' ? 'has an alarm' : 'has a warning'} className={cn('inline-flex shrink-0', worst === 'alarm' ? 'text-red-600' : 'text-amber-600')}>
                  <TriangleAlert aria-hidden="true" className="size-4" />
                </span>
              </>
            )}
          </button>
        )
      })}
    </div>
  )
}
