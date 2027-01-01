import { memo, useCallback, useLayoutEffect, useMemo, useRef, useState } from 'react'
import GridLayout, { WidthProvider, type LayoutItem } from 'react-grid-layout/legacy'
import 'react-grid-layout/css/styles.css'
import 'react-resizable/css/styles.css'
import '@/styles/dashboard-bento-grid.css'
import { Copy, GripVertical, X } from 'lucide-react'
import { cn } from '@/lib/utils'
import { BREAKPOINTS, useMinWidth } from '@/lib/breakpoints'
import { CLUSTER_H } from '@/lib/engine-cluster-layout'
import { GRID_COLUMNS, GRID_MARGIN, GRID_ROW_HEIGHT, TILE_INSET_H, WALL_ROW_MARGIN, gridPixelHeight, rowsForHeight } from '@/lib/grid-metrics'
import { isClusterWidgetId, isGaugeGroupWidgetId, isGaugeWidgetId, isEmbedWidgetId, isFloorplanWidgetId, isLampStripWidgetId, isMultiInstanceWidgetId, isPoiMapWidgetId, mergeLayoutGeometry, widgetDisplayName, type BuiltinWidgetId, type DashboardLayoutItem, type DashboardWidgetId, type GaugeDisplay } from '@/lib/dashboard-widgets'
import { TileErrorBoundary } from '@/components/tile-error-boundary'
import { effectiveRowsById } from '@/lib/list-tile-height'
import { TileHeightScope } from '@/lib/tile-content-height'

const ReactGridLayout = WidthProvider(GridLayout)

// RGL's row geometry lives in lib/grid-metrics (shared with the list-tile
// shrink maths there); the narrow CSS grid below derives each tile's minimum
// height from the same numbers so a tile keeps roughly its authored proportions.
export { GRID_ROW_HEIGHT, GRID_MARGIN, WALL_ROW_MARGIN, gridPixelHeight }

// At half the 12-column grid or wider, a tile was authored as a "big" one and stays
// full-bleed in the two-column narrow layout instead of being squeezed into a half.
const NARROW_FULL_SPAN_MIN_W = GRID_COLUMNS / 2

// A standalone gauge has no inner frame, so a numeric or lamp reading is one
// 36px line under the tile chrome (8px inset, 24px title room, 8px padding):
// two rows hold it. A bar adds its 8px track and margin (92px), which is three.
// Radial and trend draw a dial or a chart and need four. An absent display is
// drawn as numeric.
export function gaugeWidgetConstraints(display?: GaugeDisplay): { minW: number; minH: number } {
  const minH = display === 'radial' || display === 'trend' ? 4 : display === 'bar' ? 3 : 2
  return { minW: 2, minH }
}

// Changing a gauge's display in its dialog must not leave it shorter than the
// new display needs. Only ever raises: a taller tile was sized on purpose.
export function raiseGaugeHeight(h: number, display?: GaugeDisplay): number {
  return Math.max(h, gaugeWidgetConstraints(display).minH)
}

// Embeds share one constraint rather than having per-id entries, since their ids
// carry a per-instance token (see ADR 0031).
const EMBED_WIDGET_CONSTRAINTS = { minW: 3, minH: 6 }

// Gauge groups can host compact telemetry sets (e.g. a single alternator),
// so they keep the same width floor as the built-in alternator tile.
const GAUGE_GROUP_WIDGET_CONSTRAINTS = { minW: 2, minH: 6 }

// A ribbon is wide and short by nature.
const LAMP_STRIP_WIDGET_CONSTRAINTS = { minW: 3, minH: 2 }

// The Nearby widget (ADR 0091 phase 3b). "map" layout is happy at a modest
// width; "split" adds a ranked list beside the map, which needs the wider
// floor below or the list column collapses to nothing useful.
export const POI_MAP_WIDGET_CONSTRAINTS = { minW: 4, minH: 6 }
export const POI_MAP_SPLIT_MIN_W = 8

// The Floorplan tile: narrower or shorter than this the picture is a thumbnail.
const FLOORPLAN_WIDGET_CONSTRAINTS = { minW: 4, minH: 6 }

// Everything the cluster canvas sits inside, in the grid cell: the 8px inset
// above the card (TILE_INSET_H), then the card's own padding. The title sits on
// the card's border and takes no height. Measured rather than derived, since
// the padding comes out of Card utility classes rather than a number this file
// could import. 8px inset + 24px card padding-top + 8px card padding-bottom.
const TILE_CHROME_H = TILE_INSET_H + 24 + 8

/**
 * The smallest scale the cluster card is drawn at: what five columns draw it
 * at. The operator chose a narrower, shorter tile over the card's smallest
 * labels staying at full legibility (they fall to about 6-7px here). The
 * height floor holds the card at this scale, not at full size, or a narrow
 * tile carries a band of empty space above and below the card that cannot be
 * resized away.
 */
export const CLUSTER_MIN_SCALE = 0.6

/**
 * Derived from the canvas rather than written down beside it. The number here
 * used to be nine rows against a comment claiming a 460x300 canvas, and it
 * outlived two rebuilds of the cluster: by the time the canvas settled at 228px
 * tall the floor was 120px above what the tile needed, and the tile could not be
 * resized down at all.
 *
 * The canvas is drawn at CLUSTER_MIN_SCALE at this floor and grows with the
 * tile beyond it (see FitCanvas), so a wider column costs no extra rows.
 */
const CLUSTER_WIDGET_CONSTRAINTS = {
  // The card is 800 wide and every label on it is drawn for that width: at
  // five columns it scales to about CLUSTER_MIN_SCALE.
  minW: 5,
  minH: rowsForHeight(TILE_CHROME_H + Math.ceil(CLUSTER_H * CLUSTER_MIN_SCALE)),
}

/**
 * Where a new cluster tile is placed: half the board, tall enough for the card
 * at full size. The resize floor goes lower, but only by the operator's hand:
 * a new tile does not start with its labels below the legibility floor.
 */
export const CLUSTER_DEFAULT_SIZE = { w: 6, h: rowsForHeight(TILE_CHROME_H + CLUSTER_H) } as const

/**
 * A cluster saved before the v2 card is narrower than the card needs, and drawn
 * at that width it scales to half. It is lifted to the minimum width when drawn
 * (and committed with the next layout change), pulled back inside the board if
 * the extra width would push it off the right edge. Height is left as saved: it
 * is a floor for resizing only, and a wall page lays a cluster out short on
 * purpose.
 */
export function liftClusterBox(box: { x: number; w: number }): { x: number; w: number } {
  const w = Math.max(box.w, CLUSTER_WIDGET_CONSTRAINTS.minW)
  return { x: Math.min(box.x, Math.max(0, GRID_COLUMNS - w)), w }
}

export { CLUSTER_WIDGET_CONSTRAINTS, WIDGET_CONSTRAINTS }

/**
 * The minimum height for Today & Now rose when the barometer row was added,
 * and the power tiles' floors rose to their measured content, but
 * react-grid-layout applies minH only while an operator resizes, so a page
 * saved at an old height would clip. These tiles are lifted to their minimum
 * when drawn (and saved with the next layout change). A taller tile is left as
 * saved, and other tiles deliberately keep their saved heights. The phone and
 * tablet cell uses minHeight and grows with its content, so it needs no lift.
 */
const LIFTED_TO_FLOOR: ReadonlySet<string> = new Set(['today-now', 'depth-tide', 'battery-power', 'solar', 'alternator', 'generator', 'hot-water', 'security-alarm'])

/**
 * The width in px of a cell `w` columns wide on a board `boardWidth` px wide,
 * worked out the way react-grid-layout does it (no container padding).
 */
export function cellWidthPx(boardWidth: number, w: number, cols: number = GRID_COLUMNS, marginX: number = GRID_MARGIN): number {
  const colWidth = (boardWidth - marginX * (cols - 1)) / cols
  return colWidth * w + marginX * (w - 1)
}

/**
 * The fewest rows that hold a tile whose cell is `cellPx` wide, on a board whose
 * rows are `rowMargin` apart (a wall page's are closer, so it needs more rows
 * for the same height). Most tiles have one floor. Depth & Tide and Generator
 * reflow as they widen, so theirs falls with the width they are drawn at. With
 * no width (the board not measured yet) they, like every other tile, keep the
 * static WIDGET_CONSTRAINTS minH.
 */
export function minRowsForPx(id: string, cellPx?: number, rowMargin: number = GRID_MARGIN): number | undefined {
  const steps = widthFloorSteps(id)
  if (steps && cellPx !== undefined && cellPx > 0) {
    // Round down: a cell a fraction short of a threshold is drawn in the taller layout.
    const x = Math.floor(cellPx)
    const step = [...steps].reverse().find((s) => x >= s.fromPx) ?? steps[0]
    return rowsForHeight(step.px, rowMargin)
  }
  return WIDGET_CONSTRAINTS[id as BuiltinWidgetId]?.minH
}

export function liftToFloor(id: string, h: number, cellPx?: number, rowMargin: number = GRID_MARGIN): number {
  if (!LIFTED_TO_FLOOR.has(id)) return h
  const floor = minRowsForPx(id, cellPx, rowMargin)
  return floor === undefined ? h : Math.max(h, floor)
}

/**
 * react-grid-layout's onResize handler for a tile whose floor follows its
 * width. It mutates the item (a clone RGL has already put in its layout, before
 * it compacts) and the placeholder: the floor for the width the drag has now
 * reached becomes the item's minH, which RGL clamps the next move to, so one
 * drag can both widen and shorten, and h is raised at once when the tile
 * narrows. Because the layout RGL hands to onResizeStop already carries this
 * height and has been compacted, nothing needs lifting again at commit.
 * This holds for the south-east handle, the only one the grid enables.
 */
export function liftResizedItem(
  item: { i: string; w: number; h: number; minH?: number } | null,
  placeholder: { h: number; minH?: number } | null | undefined,
  cellPx: (w: number) => number | undefined,
  rowMargin: number = GRID_MARGIN,
): void {
  if (!item || !widthFloorSteps(item.i)) return
  const floor = minRowsForPx(item.i, cellPx(item.w), rowMargin)
  if (floor === undefined) return
  item.minH = floor
  item.h = Math.max(item.h, floor)
  if (placeholder) {
    placeholder.minH = floor
    placeholder.h = item.h
  }
}

/**
 * The Solar tile's height with its top inset, measured in Chromium at 380px
 * wide: two rows of figures, the array bar and one status line. On a wall page
 * (8px between rows) five rows are 192px and do not hold it.
 */
export const SOLAR_TILE_H = 212

/*
 * The power tiles' tallest content at their narrowest allowed width, measured
 * in Chromium with the top inset, large figures and every optional line shown:
 * Battery & Power with the dawn line (tallest wide), two alternators at 112px, a
 * running generator with its timer at 112px, Hot Water at 176px.
 */
export const BATTERY_POWER_TILE_H = 464
export const ALTERNATOR_TILE_H = 310
export const GENERATOR_TILE_H = 321
export const HOT_WATER_TILE_H = 176
/**
 * Security Alarm at four columns: the three buttons (min-h-11) in a row, the
 * status sentence, one warning line and the wall's "turn it off elsewhere" line.
 * Estimated from the classes, not yet measured in a browser.
 */
export const SECURITY_ALARM_TILE_H = 200
/**
 * Depth & Tide at 325px (four columns on a 1280px board) in feet: the 3h trend
 * beside the depth, High over Low, and the Calibration line. The line is one
 * truncated text-xs row (16px) under a 4px gap, 20px in all, and shows from the
 * 290px step up, so this is the 333px measured without it plus 20.
 */
export const DEPTH_TIDE_TILE_H = 353

/*
 * Depth & Tide and Generator reflow on container queries, so a tile that is
 * wider needs less height. Each step is the content height from that cell
 * width up, measured in Chromium (cell width, with the 8px top inset) by
 * sweeping the cell from 100px to 720px. The queries change at 290px (18rem of
 * tile), 327px and 386px (24rem). Depth & Tide, in feet with the 3h trend,
 * estimate line, datum line, High and Low: 362px at 100px, falling to 258px at
 * 202px, then 353px from 290px, 337px from 327px and 317px from 386px. The
 * 290px steps and up carry the Calibration line (the tile hides it below
 * 18rem), measured as 333px, 317px and 297px without it, so they are 20px
 * taller.
 * Generator, the taller of running (timer, run reason, projected charge) and
 * stopped with the timed run open: 319px at 100px, 321px from 162px, 309px from
 * 243px, 305px from 252px, 275px from 290px and 265px from 387px.
 */
const WIDTH_FLOORS: Readonly<Record<string, ReadonlyArray<{ fromPx: number; px: number }>>> = {
  'depth-tide': [
    { fromPx: 0, px: 362 }, { fromPx: 118, px: 342 }, { fromPx: 143, px: 326 }, { fromPx: 146, px: 310 },
    { fromPx: 183, px: 290 }, { fromPx: 193, px: 274 }, { fromPx: 202, px: 258 },
    { fromPx: 290, px: DEPTH_TIDE_TILE_H }, { fromPx: 327, px: 337 }, { fromPx: 386, px: 317 },
  ],
  'generator': [
    { fromPx: 0, px: 319 }, { fromPx: 162, px: GENERATOR_TILE_H }, { fromPx: 243, px: 309 },
    { fromPx: 252, px: 305 }, { fromPx: 290, px: 275 }, { fromPx: 387, px: 265 },
  ],
}

/** The steps for a tile id, or undefined: an id such as "constructor" is not a tile with steps. */
function widthFloorSteps(id: string) {
  return Object.prototype.hasOwnProperty.call(WIDTH_FLOORS, id) ? WIDTH_FLOORS[id] : undefined
}

const WIDGET_CONSTRAINTS: Partial<Record<BuiltinWidgetId, { minW?: number; minH?: number }>> = {
  'vessel': { minW: 4, minH: 2 },
  'wind': { minW: 3, minH: 6 },
  'anchor-watch': { minW: 3, minH: 6 },
  'battery-power': { minW: 3, minH: rowsForHeight(BATTERY_POWER_TILE_H) },
  'solar': { minW: 3, minH: rowsForHeight(SOLAR_TILE_H) },
  // Three columns: at two the trend, the units and the tide times all have to
  // wrap, and the tile needs nine rows.
  'depth-tide': { minW: 3, minH: rowsForHeight(DEPTH_TIDE_TILE_H) },
  'position': { minW: 2, minH: 3 },
  // Five rows: the barometer row sits below the weather row, and four rows
  // (136px of content) cannot hold both.
  'today-now': { minW: 2, minH: 5 },
  'tanks': { minW: 2, minH: 3 },
  'route': { minW: 2, minH: 3 },
  'nearby-vessels': { minW: 2, minH: 3 },
  'alternator': { minW: 2, minH: rowsForHeight(ALTERNATOR_TILE_H) },
  'generator': { minW: 2, minH: rowsForHeight(GENERATOR_TILE_H) },
  // Three columns: at two (112-155px) the four buttons need a row each.
  'hot-water': { minW: 3, minH: rowsForHeight(HOT_WATER_TILE_H) },
  // Four columns: the three buttons are min-w-20 each and need a row between them.
  'security-alarm': { minW: 4, minH: rowsForHeight(SECURITY_ALARM_TILE_H) },
  // The control pad needs finger-sized hold-to-confirm targets (ADR 0041).
  'autopilot': { minW: 4, minH: 6 },
  // Wall-display tiles (ADR 0092, ADR 0125). Sizes come from what each
  // tile's content actually needs at the 1920x360 kiosk strip's 7-row
  // budget, not from the general density scale the rest of this table
  // follows. forecast-conditions merges the old forecast-days/sea-state
  // pair into one tile: a 5-column card row above a wind/wave chart both
  // need a wider floor than either half did alone.
  'clock': { minW: 2, minH: 6 },
  'current-conditions': { minW: 3, minH: 6 },
  // Seven rows (320px) hold the answer, a scope and the time bar; three
  // columns hold the headline.
  'rain-radar': { minW: 3, minH: 7 },
  'forecast-conditions': { minW: 4, minH: 6 },
  // Three stacked readings at a gauge's 2.25rem (36px) floor, two columns wide
  // like a gauge. Five rows are 5*32 + 4*16 = 224px; the card sits 8px lower in
  // its cell (216px), less 32px of chrome (24 above, 8 below) leaves 184px, and
  // two 4px gaps leave 176px, so 58.7px a row. A 10px label leaves 48.7px for
  // the 36px reading. Four rows would leave 32.7px, which clips it.
  'water-current': { minW: 2, minH: 5 },
}

// The hero's uniform enlargement (ADR 0072). Applied as a CSS transform rather
// than a bigger Tailwind text class because a widget's own readout size is
// baked into that widget's file as viewport-breakpoint classes
// (`lg:text-7xl`), not a prop this grid can reach — scaling the rendered
// subtree is the one lever available from here that touches every widget kind
// alike. 1.15 was picked as "unmistakably bigger" without reading as a
// distorted blow-up.
export const HERO_SCALE = 1.15

export interface DashboardBentoGridProps {
  widgets: DashboardLayoutItem[]
  editing: boolean
  // Takes the whole layout item, not just the id: embed widgets carry their
  // per-instance config alongside their position.
  renderWidget: (widget: DashboardLayoutItem) => React.ReactNode
  onRemoveWidget: (id: DashboardWidgetId) => void
  // Only the token-id kinds can be duplicated; builtins are one per page.
  onDuplicateWidget: (id: DashboardWidgetId) => void
  /**
   * Saves a drag, resize or keyboard move. Returns the write, if there is one,
   * so the grid can go back to the stored layout once its answer has landed.
   */
  onLayoutSettle: (next: DashboardLayoutItem[]) => void | Promise<unknown>
  /**
   * The id of this page's hero widget (`DashboardPage.hero`), or undefined/empty
   * for none. The hero renders in its own full-width row above the grid; its
   * authored x/y/w/h is left completely untouched underneath (see rglLayout's
   * `static: true` below), so demoting it puts it back exactly where it was
   * (ADR 0072).
   */
  heroId?: string
  /**
   * Vertical margin between rows, for a page whose height budget is fixed by
   * hardware rather than by a scrolling viewport. Defaults to GRID_MARGIN, so
   * every ordinary board keeps the geometry it was authored against; wall
   * pages pass WALL_ROW_MARGIN. Horizontal margin is never narrowed: width is
   * the one axis the 1920px strip has to spare.
   */
  rowMargin?: number
}

/**
 * Memoized (ADR 0215 phase 7): the shell hands it the widget list, which the
 * page list keeps while it is unchanged, flags, and stable handlers, so a
 * shell render that changes none of them does not reach the grid. When the
 * grid does render, each tile's WidgetHost is memoized in turn.
 */
export const DashboardBentoGrid = memo(function DashboardBentoGrid({ widgets, editing, renderWidget, onRemoveWidget, onDuplicateWidget, onLayoutSettle, heroId, rowMargin = GRID_MARGIN }: DashboardBentoGridProps) {
  // Below `lg`, render a plain reflowed stack instead of the RGL grid — never both at once.
  // Toggling between them via CSS (rather than this JS media query) would mount both layouts
  // simultaneously, leaving duplicate DOM nodes per widget: wasted render cost for real users,
  // and it breaks any `getByText`-style single-match query in tests.
  const isDesktopGrid = useMinWidth(BREAKPOINTS.lg)

  const heroWidget = useMemo(
    () => (heroId ? widgets.find((w) => w.id === heroId) : undefined),
    [widgets, heroId],
  )

  // What list tiles say their content needs (px), by widget id. Runtime only:
  // nothing here is saved, and `widgets` keeps the operator's own heights.
  const [neededPx, setNeededPx] = useState<Record<string, number>>({})
  const reportNeededHeight = useCallback((id: string, px: number | null) => {
    setNeededPx((prev) => {
      if (px === null) {
        if (!(id in prev)) return prev
        const rest = { ...prev }
        delete rest[id]
        return rest
      }
      // The tile reports its card's height; the cell is TILE_INSET_H taller.
      const cell = px + TILE_INSET_H
      return prev[id] === cell ? prev : { ...prev, [id]: cell }
    })
  }, [])

  // The rows each tile is drawn at: the saved height, except that a list tile
  // at the bottom of its column may shrink to its content. Editing always
  // gets the saved height, so a drag or resize commits the operator's own h.
  const rows = useMemo(
    () => effectiveRowsById({ widgets, needed: neededPx, editing, desktop: isDesktopGrid, rowMargin, heroId }),
    [widgets, neededPx, editing, isDesktopGrid, rowMargin, heroId],
  )

  // The geometry a drag or resize left, held from the moment it is dropped
  // until the write's answer lands. react-grid-layout keeps the dropped
  // geometry itself and goes back to its `layout` prop only when that prop
  // changes by value. Showing the drop here first, and the stored layout once
  // the answer is in, means the prop always changes when the two differ: a
  // tile the server put somewhere else (or left where it was) moves there,
  // even when the page list hands back the very same widgets.
  const [dropped, setDropped] = useState<{ revision: number; boxes: ReadonlyMap<string, LayoutItem> } | null>(null)
  const revisionRef = useRef(0)

  // The board's width, measured the way WidthProvider measures it, so a tile's
  // floor can follow the pixel width it is drawn at (cellWidthPx). Zero until
  // measured, when the floors stay at their narrowest layout.
  const boardRef = useRef<HTMLDivElement>(null)
  const [boardWidth, setBoardWidth] = useState(0)
  useLayoutEffect(() => {
    const el = boardRef.current
    if (!el) return
    const measure = () => setBoardWidth(el.offsetWidth)
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(el)
    return () => observer.disconnect()
  }, [isDesktopGrid])
  const cellPx = useCallback((w: number) => (boardWidth > 0 ? cellWidthPx(boardWidth, w) : undefined), [boardWidth])

  const rglLayout = useMemo<LayoutItem[]>(
    () => widgets.map((w) => {
      const box = isClusterWidgetId(w.id) ? liftClusterBox({ x: w.x, w: w.w }) : { x: w.x, w: w.w }
      const drop = dropped?.boxes.get(w.id)
      return {
        i: w.id,
        x: box.x,
        y: w.y,
        w: box.w,
        h: liftToFloor(w.id, rows[w.id] ?? w.h, cellPx(box.w), rowMargin),
        ...(drop ? { x: drop.x, y: drop.y, w: drop.w, h: drop.h } : {}),
        // The hero's grid slot is frozen (ADR 0072): react-grid-layout's own
        // compaction skips `static` items entirely (they neither move nor get
        // moved), so every other tile keeps exactly the position it was
        // authored at whether or not a hero is currently promoted. The hero's
        // real content renders separately in the row above; this entry exists
        // purely so the rectangle still reads as occupied.
        ...(w.id === heroId ? { static: true } : {}),
        ...(isClusterWidgetId(w.id)
          ? CLUSTER_WIDGET_CONSTRAINTS
          : isFloorplanWidgetId(w.id)
          ? FLOORPLAN_WIDGET_CONSTRAINTS
          : isLampStripWidgetId(w.id)
          ? LAMP_STRIP_WIDGET_CONSTRAINTS
          : isEmbedWidgetId(w.id)
          ? EMBED_WIDGET_CONSTRAINTS
          : isGaugeGroupWidgetId(w.id)
            ? GAUGE_GROUP_WIDGET_CONSTRAINTS
            : isGaugeWidgetId(w.id)
              ? gaugeWidgetConstraints(w.gauge?.display)
              : isPoiMapWidgetId(w.id)
                ? { ...POI_MAP_WIDGET_CONSTRAINTS, ...(w.poiMap?.layout === 'split' ? { minW: POI_MAP_SPLIT_MIN_W } : {}) }
                : WIDGET_CONSTRAINTS[w.id as BuiltinWidgetId]),
        // react-grid-layout reads minH once per resize, so a tile whose floor
        // follows its width gets the floor for the width it has now.
        ...(widthFloorSteps(w.id) ? { minH: minRowsForPx(w.id, cellPx(drop?.w ?? box.w), rowMargin) } : {}),
      }
    }),
    [widgets, heroId, rows, dropped, cellPx, rowMargin],
  )

  const commit = useCallback((layout: readonly LayoutItem[]) => {
    const revision = (revisionRef.current += 1)
    const boxes = new Map(layout.map((item) => [item.i, item]))
    setDropped({ revision, boxes })
    // Whatever the answer, success or refusal, the stored layout is what the
    // grid shows next. Only the latest drop clears itself.
    const clear = () => setDropped((current) => (current?.revision === revision ? null : current))
    void Promise.resolve(onLayoutSettle(mergeLayoutGeometry(widgets, layout))).then(clear, clear)
  }, [widgets, onLayoutSettle])

  const liftWhileResizing = useCallback((_layout: readonly LayoutItem[], _old: LayoutItem | null, item: LayoutItem | null, placeholder?: LayoutItem | null) => {
    liftResizedItem(item, placeholder, cellPx, rowMargin)
  }, [cellPx, rowMargin])

  // Keyboard parity for the drag handle: arrow keys move exactly one grid
  // cell and commit through the same path a mouse drag uses, so persistence
  // and validation behave identically either way. A single-item geometry
  // array is enough — mergeLayoutGeometry leaves any widget whose id it can't
  // find in the array unchanged, so every other tile's position survives.
  const moveWidgetByKeyboard = useCallback((w: DashboardLayoutItem, dx: number, dy: number) => {
    const nextX = Math.min(Math.max(w.x + dx, 0), Math.max(0, GRID_COLUMNS - w.w))
    const nextY = Math.max(w.y + dy, 0)
    if (nextX === w.x && nextY === w.y) return
    commit([{ i: w.id, x: nextX, y: nextY, w: w.w, h: liftToFloor(w.id, w.h, cellPx(w.w), rowMargin) }])
  }, [commit, cellPx, rowMargin])

  const handleHandleKeyDown = useCallback((e: React.KeyboardEvent<HTMLDivElement>, w: DashboardLayoutItem) => {
    switch (e.key) {
      case 'ArrowLeft':
        e.preventDefault()
        moveWidgetByKeyboard(w, -1, 0)
        break
      case 'ArrowRight':
        e.preventDefault()
        moveWidgetByKeyboard(w, 1, 0)
        break
      case 'ArrowUp':
        e.preventDefault()
        moveWidgetByKeyboard(w, 0, -1)
        break
      case 'ArrowDown':
        e.preventDefault()
        moveWidgetByKeyboard(w, 0, 1)
        break
      default:
        break
    }
  }, [moveWidgetByKeyboard])

  // The hero's own row, shared between the desktop (RGL) and narrow (CSS
  // grid) branches below so the two never drift apart. Full width, a 1px
  // token-coloured frame (never a shadow — the Flat Board Rule), and the
  // uniform HERO_SCALE enlargement via the "render smaller, then scale up to
  // fill" trick: .bento-hero-scale is sized to 100/HERO_SCALE % of its frame
  // and transform-scaled back up to exactly fill it, so the widget renders at
  // its normal (full-width) layout and everything in it — including its own
  // text — comes out HERO_SCALE times bigger with no reflow surprises.
  const heroRow = heroWidget && (
    <div
      className={cn(
        'bento-hero-row relative rounded-2xl border border-primary/40 p-1',
        editing && 'select-none outline-dashed outline-2 outline-primary/30',
      )}
      style={{ height: gridPixelHeight(heroWidget.h) * HERO_SCALE, '--hero-scale': HERO_SCALE } as React.CSSProperties}
    >
      {/* pt-4 leaves room for the tile title, which sits across the tile's top
          border and would otherwise be cut off by the frame's overflow clamp. It
          hangs 12px above the card, about 14px once HERO_SCALE enlarges it. The
          frame is contained for the same reason as the grid tiles below. */}
      <div data-widget-cell={heroWidget.id} className="bento-hero-frame h-full w-full overflow-hidden rounded-xl pt-4 contain-size contain-layout">
        <div className="bento-hero-scale *:h-full">
          <TileErrorBoundary key={heroWidget.id} widget={heroWidget}>
            {renderWidget(heroWidget)}
          </TileErrorBoundary>
        </div>
      </div>
      {editing && (
        <>
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation()
              onRemoveWidget(heroWidget.id)
            }}
            className="absolute -right-2 -top-2 z-10 inline-flex h-6 w-6 items-center justify-center rounded-full border bg-background text-muted-foreground shadow-xs hover:text-foreground"
            aria-label={`Remove ${widgetDisplayName(heroWidget)} tile`}
          >
            <X className="h-3.5 w-3.5" />
          </button>
          {isMultiInstanceWidgetId(heroWidget.id) && (
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation()
                onDuplicateWidget(heroWidget.id)
              }}
              className="absolute -right-2 top-6 z-10 inline-flex h-6 w-6 items-center justify-center rounded-full border bg-background text-muted-foreground shadow-xs hover:text-foreground"
              aria-label={`Duplicate ${widgetDisplayName(heroWidget)} tile`}
            >
              <Copy className="h-3 w-3" />
            </button>
          )}
        </>
      )}
    </div>
  )

  if (!isDesktopGrid) {
    // Below `lg`, reflow the *same* persisted 12-column layout into a CSS grid — one
    // column on a phone, two from `sm` up (iPad portrait, where a single 900px-wide
    // column wasted the screen). Nothing extra is persisted, so ADR 0012's one-global-
    // layout constraint holds; see ADR 0032 for why RGL isn't reused at fewer columns.
    //
    // Layout mode stays unavailable regardless of `editing`: a narrow-view drag says
    // "put this third", which has no non-arbitrary mapping back to (x, y, w, h), and
    // the backend validator doesn't enforce X+W <= 12 — a bad write-back would be
    // persisted silently and corrupt the desktop layout.
    return (
      <div className="flex flex-col gap-4">
        {heroRow}
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          {[...widgets].filter((w) => w.id !== heroId).sort((a, b) => a.y - b.y || a.x - b.x).map((w) => (
            <div
              key={w.id}
              data-widget-cell={w.id}
              // min-w-0 so a `1fr` track cannot be widened by its content. A
              // grid column is minmax(auto, 1fr) by default, and auto resolves to
              // min-content: the engine cluster lays out on a fixed 520px canvas
              // that it scales down to fit, so without this the track grew to 520,
              // the whole grid overflowed the viewport and the tile never scaled
              // at all because the width it measured was already 520.
              className={cn('bento-stack-cell min-w-0 pt-2', w.w >= NARROW_FULL_SPAN_MIN_W && 'sm:col-span-2')}
              // The operator's sizing intent as a floor, not a fixed height: text wraps
              // more at phone width, so a height copied straight from the desktop grid
              // would clip. Mirrors RGL's own row maths (rowHeight + margin).
              style={{ minHeight: gridPixelHeight(rows[w.id] ?? w.h, rowMargin) }}
            >
              <TileHeightScope id={w.id} onReport={reportNeededHeight}>
                <TileErrorBoundary key={w.id} widget={w}>
                  {renderWidget(w)}
                </TileErrorBoundary>
              </TileHeightScope>
            </div>
          ))}
        </div>
      </div>
    )
  }

  return (
    <div className="flex flex-col gap-4">
      {heroRow}
      <div ref={boardRef}>
      <ReactGridLayout
        className="layout"
        layout={rglLayout}
        cols={GRID_COLUMNS}
        rowHeight={GRID_ROW_HEIGHT}
        margin={[GRID_MARGIN, rowMargin]}
        containerPadding={[0, 0]}
        isDraggable={editing}
        isResizable={editing}
        draggableHandle=".bento-drag-handle"
        onDragStop={commit}
        onResize={liftWhileResizing}
        onResizeStop={commit}
      >
        {widgets.map((w) => (
          <div
            key={w.id}
            className={cn('relative rounded-xl', editing && w.id !== heroId && 'select-none outline-dashed outline-2 outline-primary/30')}
          >
            {w.id === heroId ? (
              // The hero renders above in its own row (heroRow); this slot
              // stays in the grid only so react-grid-layout keeps treating
              // the rectangle as occupied (see the `static: true` entry in
              // rglLayout above) and nothing else compacts into it.
              <div aria-hidden="true" className="h-full w-full" />
            ) : (
              <>
                {/* Size and layout containment make this wrapper a relayout
                    boundary, so a value change inside one tile re-lays-out that
                    tile and not the whole board, which the wall kiosk's slow
                    WPE WebKit feels. Layout alone is not a boundary in WebKit.
                    Size is safe because the grid item fixes the height. No paint
                    containment: the tile title and its pills hang about 12px
                    above the card, past this wrapper's pt-2, and would be cut. */}
                <div data-widget-cell={w.id} className="h-full pt-2 contain-size contain-layout *:h-full">
                  <TileHeightScope id={w.id} onReport={reportNeededHeight}>
                    <TileErrorBoundary key={w.id} widget={w}>
                      {renderWidget(w)}
                    </TileErrorBoundary>
                  </TileHeightScope>
                </div>
                {/* Remove and duplicate sit low on the right edge, clear of the title and
                    gear pills that straddle the card's top edge: those pills' 8px hit
                    areas reach 28px down the cell, so anything at top-5 steals their
                    touches. Duplicate stacks above remove. */}
                {editing && (
                  <>
                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation()
                        onRemoveWidget(w.id)
                      }}
                      className="absolute -right-2 bottom-5 z-10 inline-flex h-6 w-6 items-center justify-center rounded-full border bg-background text-muted-foreground shadow-xs hover:text-foreground"
                      aria-label={`Remove ${widgetDisplayName(w)} tile`}
                    >
                      <X className="h-3.5 w-3.5" />
                    </button>
                    {isMultiInstanceWidgetId(w.id) && (
                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation()
                          onDuplicateWidget(w.id)
                        }}
                        className="absolute -right-2 bottom-12 z-10 inline-flex h-6 w-6 items-center justify-center rounded-full border bg-background text-muted-foreground shadow-xs hover:text-foreground"
                        aria-label={`Duplicate ${widgetDisplayName(w)} tile`}
                      >
                        <Copy className="h-3 w-3" />
                      </button>
                    )}
                    <div
                      className="bento-drag-handle absolute -left-2 top-5 z-10 inline-flex h-6 w-6 cursor-grab items-center justify-center rounded-full border bg-background text-muted-foreground shadow-xs outline-hidden focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 active:cursor-grabbing"
                      role="button"
                      tabIndex={0}
                      aria-label={`Drag handle for the ${widgetDisplayName(w)} tile. Use arrow keys to reposition, or drag with a pointer.`}
                      onKeyDown={(e) => handleHandleKeyDown(e, w)}
                    >
                      <GripVertical className="h-3.5 w-3.5" />
                    </div>
                  </>
                )}
              </>
            )}
          </div>
        ))}
      </ReactGridLayout>
      </div>
    </div>
  )
})
