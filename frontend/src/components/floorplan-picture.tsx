import { useCallback, useContext, useEffect, useLayoutEffect, useRef, useState } from 'react'

import { DisplayTransformContext } from '@/components/display-shell'
import { LevelBar, Notes, Pause, Value, Warning, type Pinned, type PumpButton } from '@/components/floorplan-reading-list'
import { containedRect, fitPicture, floorplanFileUrl, floorplanPictureUrl, LABEL_CLEAR, labelOffset, spreadLabels, type FloorplanLight, type FloorplanSummary } from '@/lib/floorplan'
import { lampAt, type LightState } from '@/lib/floorplan-lights'
import type { ShownReading } from '@/lib/floorplan-readings'
import { cn } from '@/lib/utils'

const PICTURE_RETRY_MS = 60_000
/** A press that moved farther than this was a drag or a scroll, not a tap. */
const TAP_SLOP = 10

/**
 * The size an element is laid out at. Layout sizes, never
 * getBoundingClientRect: the hero row scales its tile with a transform, which
 * must not change the layout the tile picks.
 */
export function useLayoutSize() {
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

export const isAbove = (e: Pinned) => e.pin.label_y < 0
export const isBelow = (e: Pinned) => e.pin.label_y > 1

export const Dot = ({ left, top, className }: { left: string | number; top: string | number; className?: string }) => (
  <span
    data-testid="pin-dot"
    aria-hidden="true"
    className={cn('absolute size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full border border-background bg-foreground', className)}
    style={{ left, top }}
  />
)

/** The picture that failed to load. A wall display never reloads, so it is asked for again. */
export function useFailedPicture() {
  const [failed, setFailed] = useState<string | null>(null)
  useEffect(() => {
    if (failed === null) return
    const timer = setTimeout(() => setFailed(null), PICTURE_RETRY_MS)
    return () => clearTimeout(timer)
  }, [failed])
  return [failed, setFailed] as const
}

/** As `useFailedPicture`, for pictures that fail one by one: which have, and a call to add one. */
export function useFailedPictures() {
  const [failed, setFailed] = useState<ReadonlySet<string>>(new Set())
  useEffect(() => {
    if (failed.size === 0) return
    const timer = setTimeout(() => setFailed(new Set()), PICTURE_RETRY_MS)
    return () => clearTimeout(timer)
  }, [failed])
  const add = useCallback((name: string) => setFailed((now) => new Set(now).add(name)), [])
  return [failed, add] as const
}

/**
 * A level's picture, in two sizes: the small copy at once, enlarged, and the
 * full-size one loaded beside it, out of sight, until it has decoded. Then they
 * change places in one render, so the two are never drawn together, which would
 * double a light. If the full-size one fails the small one stays, and the full
 * one is asked for again. A null `full` asks for neither.
 */
export function useTwoSizes(full: string | null, small: string | null) {
  const [fullFailed, setFullFailed] = useFailedPicture()
  const [smallFailed, setSmallFailed] = useFailedPicture()
  const [decoded, setDecoded] = useState<string | null>(null)
  const [drawn, setDrawn] = useState<string | null>(null)
  // What has been let go of has to load again.
  if (decoded !== null && decoded !== full) setDecoded(null)
  if (drawn !== null && drawn !== small) setDrawn(null)
  // A picture let go of while it decodes must not undo the one that came after.
  const wanted = useRef(full)
  useLayoutEffect(() => { wanted.current = full })
  const ready = full !== null && decoded === full
  const fullSrc = full !== null && fullFailed !== full ? full : null
  const smallSrc = !ready && smallFailed !== small ? small : null
  return {
    full: fullSrc,
    small: smallSrc,
    ready,
    /** Something of it is drawn. */
    shown: ready || (smallSrc !== null && drawn === smallSrc),
    /** There is nothing to draw and nothing on its way. */
    failed: !ready && fullSrc === null && smallSrc === null,
    onFullLoad: (e: React.SyntheticEvent<HTMLImageElement>) => {
      const src = full!
      const ifWanted = (then: (src: string) => void) => () => { if (wanted.current === src) then(src) }
      e.currentTarget.decode().then(ifWanted(setDecoded), ifWanted(setFullFailed))
    },
    onFullError: () => setFullFailed(full),
    onSmallLoad: () => setDrawn(small),
    onSmallError: () => setSmallFailed(small),
  }
}

type TwoSizes = ReturnType<typeof useTwoSizes>

function TwoSizeImage({ two, alt, ...img }: React.ImgHTMLAttributes<HTMLImageElement> & { two: TwoSizes; alt: string }) {
  return (
    <>
      {two.small && <img key="small" {...img} src={two.small} alt={alt} onLoad={two.onSmallLoad} onError={two.onSmallError} />}
      {two.full && (
        <img
          key={two.full}
          {...img}
          src={two.full}
          alt={two.ready ? alt : ''}
          className={cn(img.className, !two.ready && 'invisible')}
          onLoad={two.onFullLoad}
          onError={two.onFullError}
        />
      )}
    </>
  )
}

/** `none` is a lit lamp whose light's picture shows it. */
export const LAMP_CLASS = {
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
function Light({ plan, index, light, state, night, ringed, twoSizes }: {
  plan: FloorplanSummary
  index: number
  light: FloorplanLight
  state: LightState
  night: boolean
  /** Its button has the focus, or its panel is open. */
  ringed: boolean
  /** The picture is a level of several, shown small until the full one decodes. */
  twoSizes: boolean
}) {
  const [failed, setFailed] = useFailedPicture()
  const [loaded, setLoaded] = useState(false)
  const src = floorplanFileUrl(plan, light.image)
  // Mounted only while it shows: a wall display hasn't the memory to spare.
  const wanted = state.kind === 'on' && night
  const sizes = useTwoSizes(
    wanted && twoSizes ? src : null,
    wanted && twoSizes && plan.small ? floorplanFileUrl(plan, light.image, true) : null,
  )
  const picture = wanted && !twoSizes && failed !== src
  if (!picture && loaded) setLoaded(false)
  const drawn = state.kind === 'on' ? ((twoSizes ? sizes.shown : picture && loaded) ? 'none' : 'lit') : state.kind
  const img = {
    'data-testid': 'light-picture',
    'aria-hidden': true,
    className: 'pointer-events-none absolute inset-0 size-full object-contain [image-orientation:none] mix-blend-plus-lighter',
    style: state.kind === 'on' ? { opacity: state.level } : undefined,
  }
  return (
    <>
      {picture && <img {...img} src={src} alt="" onLoad={() => setLoaded(true)} onError={() => setFailed(src)} />}
      {twoSizes && <TwoSizeImage {...img} two={sizes} alt="" />}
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

export interface LightNow {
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
  /** A one-plan tile's picture failed. */
  onError?: () => void
  /** The base picture of one level of several; absent for a one-plan tile. */
  sizes?: TwoSizes
  /** Where the box grows from, as a transform; absent where it doesn't. */
  from?: string
}

/** A box animated from `--from` to its own place (ADR 0323). */
export const GROW_CLASS = 'origin-top-left motion-safe:animate-[floorplan-level_550ms_cubic-bezier(0.22,0.8,0.3,1)]'

/** The lamp a tap on the screen at this point lands on, if any. */
export function lampTapped(box: HTMLElement, at: { x: number; y: number }, upsideDown: boolean, lights: LightNow[]) {
  return lampAt(at, box.getBoundingClientRect(), { w: box.clientWidth, h: box.clientHeight }, upsideDown, lights.map((l) => l.light))
}

const BASE_CLASS = 'absolute inset-0 size-full object-contain [image-orientation:none]'

/**
 * Where the picture and the room for its labels go in an area: the picture's
 * box is at `left`, `y`, and the stage around it is centred.
 */
export function stagePlace(area: { w: number; h: number }, size: [number, number], pinned: Pinned[]) {
  const outer = (e: Pinned) => ({ off: isAbove(e) ? -e.pin.label_y : e.pin.label_y - 1, height: labelHeight(e.shown) })
  const { height, above, below } = fitPicture(
    area, size[0] / size[1], pinned.filter(isAbove).map(outer), pinned.filter(isBelow).map(outer),
  )
  const width = height * (size[0] / size[1])
  return { outer, width, height, above, below, left: (area.w - width) / 2, y: (area.h - (above + height + below)) / 2 + above }
}

/**
 * The picture and its lights, in a box the size of the picture. `isolate` keeps
 * the blending inside it, off the tile behind.
 *
 * The box is the one thing that takes a tap, and finds the nearest lamp: lamps
 * sit closer together than a thumb, so each as its own target would overlap.
 */
function PictureBox({ plan, night, lights, ringed, boxRef, onTap, style, onError, sizes, from }: PictureProps & { style: React.CSSProperties }) {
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
      className={cn('absolute isolate', onTap && 'cursor-pointer', from && GROW_CLASS)}
      style={from ? { ...style, '--from': from } as React.CSSProperties : style}
      onPointerDown={onTap ? (e) => { pressed.current = { x: e.clientX, y: e.clientY } } : undefined}
      onClick={onTap ? click : undefined}
    >
      {sizes
        ? <TwoSizeImage two={sizes} alt={plan.name} className={BASE_CLASS} />
        : <img src={floorplanPictureUrl(plan, night)} alt={plan.name} onError={onError} className={BASE_CLASS} />}
      {lights.map(({ light, state }, i) => (
        <Light key={`${plan.id}/${i}`} plan={plan} index={i} light={light} state={state} night={night} ringed={ringed.includes(i)} twoSizes={sizes !== undefined} />
      ))}
    </div>
  )
}

/**
 * The picture with its pins, fitted into the area it is given. Room is kept
 * above and below only as far as labels that stand off the picture need it.
 */
export function Stage({ area, pinned, pumpButton, ...picture }: PictureProps & {
  area: { w: number; h: number }
  pinned: Pinned[]
  pumpButton?: PumpButton
}) {
  const { outer, width: pw, height: ph, above: top, below: bottom, left: margin } = stagePlace(area, picture.plan.size, pinned)
  // Labels come in once the picture has arrived. Nothing that holds a light's
  // picture ever fades.
  const fade = picture.from ? 'motion-safe:animate-[floorplan-fade_350ms_550ms_backwards]' : undefined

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
      <svg aria-hidden="true" className={cn('pointer-events-none absolute inset-0 size-full overflow-visible fill-none stroke-foreground/60', fade)}>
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
      <ul aria-label="Readings on the picture" className={fade}>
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
export function ListPicture({ pinned, short, ...picture }: PictureProps & {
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
