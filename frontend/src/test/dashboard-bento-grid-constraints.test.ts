import { describe, expect, test } from 'vitest'

import {
  CLUSTER_MIN_SCALE,
  CLUSTER_WIDGET_CONSTRAINTS,
  GRID_MARGIN,
  GRID_ROW_HEIGHT,
  POI_MAP_SPLIT_MIN_W,
  POI_MAP_WIDGET_CONSTRAINTS,
  SOLAR_TILE_H,
  DEPTH_TIDE_TILE_H,
  BATTERY_POWER_TILE_H,
  ALTERNATOR_TILE_H,
  GENERATOR_TILE_H,
  HOT_WATER_TILE_H,
  WIDGET_CONSTRAINTS,
  gaugeWidgetConstraints,
  CLUSTER_DEFAULT_SIZE,
  liftClusterBox,
  liftToFloor,
  minRowsForPx,
  liftResizedItem,
  cellWidthPx,
  raiseGaugeHeight,
  gridPixelHeight,
} from '@/components/dashboard-bento-grid'
import { CLUSTER_H } from '@/lib/engine-cluster-layout'
import { NARROW_STRIP_FOLD_PX } from '@/lib/displays'
import { TILE_INSET_H, WALL_ROW_MARGIN, rowsForHeight } from '@/lib/grid-metrics'
import { DASHBOARD_WIDGET_DEFAULT_SIZE } from '@/lib/dashboard-widgets'

/**
 * A widget's minimum row count is the only thing standing between an operator
 * and a tile they cannot shrink, and it is a number written by hand next to a
 * comment describing a canvas size. The engine cluster's said "460x300" and
 * outlived two rebuilds of the cluster: the canvas came out at 228px tall and
 * the floor stayed at nine rows, so the tile could not be resized down at all.
 */
describe('grid row maths', () => {
  test('counts the margins between rows, not just the rows', () => {
    expect(gridPixelHeight(1)).toBe(GRID_ROW_HEIGHT)
    expect(gridPixelHeight(2)).toBe(2 * GRID_ROW_HEIGHT + GRID_MARGIN)
    expect(gridPixelHeight(9)).toBe(9 * GRID_ROW_HEIGHT + 8 * GRID_MARGIN)
  })
})

describe('the engine cluster resize floor', () => {
  /**
   * The floor holds the card at CLUSTER_MIN_SCALE, what a five-column tile
   * draws it at, chosen by the operator over the labels' full-size legibility. Holding
   * it at full size left a half-width tile with a band of empty space above
   * and below the card that could not be resized away. 32px of tile header and
   * top padding, the canvas, 8px of bottom padding.
   */
  const MEASURED_TILE_HEIGHT = 32 + Math.ceil(CLUSTER_H * CLUSTER_MIN_SCALE) + 8

  test('holds the whole tile', () => {
    expect(gridPixelHeight(CLUSTER_WIDGET_CONSTRAINTS.minH))
      .toBeGreaterThanOrEqual(MEASURED_TILE_HEIGHT)
  })

  test('holds it with no more than a row to spare', () => {
    const slack = gridPixelHeight(CLUSTER_WIDGET_CONSTRAINTS.minH) - MEASURED_TILE_HEIGHT
    expect(slack).toBeLessThan(GRID_ROW_HEIGHT + GRID_MARGIN)
  })

  // The fuel fan is part of the 800-wide card, so a railed cluster needs no
  // wider column than a bare one.
  test('asks for five columns across', () => {
    expect(CLUSTER_WIDGET_CONSTRAINTS.minW).toBe(5)
  })
})

/**
 * The three wall-display tiles (ADR 0092, ADR 0125 - forecast-days and
 * sea-state merged into forecast-conditions). Each minH is small enough to
 * fit inside the narrow strip's seven-row, 344px fold budget on its own - a
 * tile sized past that could never appear on the wall at all, only ever on
 * the ordinary dashboard, which would defeat the point of building it for
 * the wall.
 */
describe('the wall-display tiles', () => {
  test.each([
    ['clock', { minW: 2, minH: 6 }],
    ['current-conditions', { minW: 3, minH: 6 }],
    ['forecast-conditions', { minW: 4, minH: 6 }],
  ] as const)('%s has the constraint the wall-display layout was authored against', (id, expected) => {
    expect(WIDGET_CONSTRAINTS[id]).toEqual(expected)
  })

  test.each(['clock', 'current-conditions', 'forecast-conditions'] as const)(
    '%s fits inside the narrow-strip fold on its own',
    (id) => {
      const minH = WIDGET_CONSTRAINTS[id]!.minH!
      expect(gridPixelHeight(minH)).toBeLessThanOrEqual(NARROW_STRIP_FOLD_PX)
    },
  )
})

/**
 * The Nearby widget (ADR 0091 phase 3b). Split layout adds a ranked list
 * beside the map, so it needs a wider floor than the bare map-only layout —
 * the same reasoning the cluster fuel rail's own wider floor follows.
 */
describe('the poi-map widget', () => {
  test('has a floor small enough for map-only, small AIS/POI markers still readable', () => {
    expect(POI_MAP_WIDGET_CONSTRAINTS).toEqual({ minW: 4, minH: 6 })
  })

  test('the split-layout floor is wider than the bare map floor', () => {
    expect(POI_MAP_SPLIT_MIN_W).toBeGreaterThan(POI_MAP_WIDGET_CONSTRAINTS.minW)
  })
})

/**
 * A standalone gauge tile used to be held at four rows whatever it showed. The
 * short displays are one readout tall: 8px tile inset, 24px card padding-top
 * and 8px card padding-bottom, plus the readout. A standalone gauge has no
 * inner frame, so nothing else adds to that. Radial and trend gauges draw a
 * dial or a chart and do need the four rows.
 */
describe('the standalone gauge resize floor', () => {
  const CHROME_H = TILE_INSET_H + 24 + 8
  const NUMERIC_H = CHROME_H + 36 // the 2.25rem floor of the readout, leading-none
  const BAR_H = NUMERIC_H + 8 + 8 // mt-2 and the 8px bar

  test.each([
    ['numeric', NUMERIC_H, 2],
    ['lamp', NUMERIC_H, 2],
    ['bar', BAR_H, 3],
  ] as const)('a %s gauge gets %i rows and they hold it', (display, measured, rows) => {
    const { minW, minH } = gaugeWidgetConstraints(display)
    expect(minW).toBe(2)
    expect(minH).toBe(rows)
    expect(gridPixelHeight(minH)).toBeGreaterThanOrEqual(measured)
    expect(rowsForHeight(measured)).toBe(rows)
    expect(gridPixelHeight(minH) - measured).toBeLessThan(GRID_ROW_HEIGHT + GRID_MARGIN)
  })

  test('a gauge with no display is drawn as numeric, so it gets two rows', () => {
    expect(gaugeWidgetConstraints(undefined)).toEqual({ minW: 2, minH: 2 })
    expect(gaugeWidgetConstraints('mystery' as never)).toEqual({ minW: 2, minH: 2 })
  })

  test.each(['radial', 'trend'] as const)('a %s gauge keeps four rows', (display) => {
    expect(gaugeWidgetConstraints(display)).toEqual({ minW: 2, minH: 4 })
  })
})

describe('raiseGaugeHeight', () => {
  test.each([
    ['radial', 2, 4], ['trend', 3, 4], ['bar', 2, 3], ['numeric', 2, 2], ['lamp', 1, 2],
  ] as const)('a %s gauge at h=%i is raised to %i', (display, h, expected) => {
    expect(raiseGaugeHeight(h, display)).toBe(expected)
  })

  test('never lowers a taller tile', () => {
    expect(raiseGaugeHeight(6, 'numeric')).toBe(6)
    expect(raiseGaugeHeight(5, 'radial')).toBe(5)
  })
})


/**
 * A cluster saved before the v2 card is narrower than the card needs, and drawn
 * at that width it scales to half. It is lifted to the new minimum width when
 * drawn and stays inside the board.
 */
describe('liftClusterBox', () => {
  const min = CLUSTER_WIDGET_CONSTRAINTS

  test('widens a saved cluster to the minimum', () => {
    expect(liftClusterBox({ x: 0, w: 4 })).toEqual({ x: 0, w: min.minW })
    expect(liftClusterBox({ x: 0, w: 5 }).w).toBe(min.minW)
  })

  test('keeps a tile that is wide enough exactly as saved', () => {
    expect(liftClusterBox({ x: 2, w: 8 })).toEqual({ x: 2, w: 8 })
  })

  test('pulls a widened tile back inside the twelve columns', () => {
    const lifted = liftClusterBox({ x: 9, w: 3 })
    expect(lifted.x + lifted.w).toBeLessThanOrEqual(12)
    expect(lifted.w).toBe(min.minW)
  })
})

/**
 * A new cluster tile must hold the card. At the old 6 x 7 the 592-tall card
 * overflowed its tile and spilled its footer onto whatever sat below, found
 * placing one through the real UI.
 */
describe('a new engine cluster tile', () => {
  // The resize floor lets the operator take the card down to 0.6 scale, below
  // the label legibility floor; a new tile does not start there. It is placed
  // at half the board, tall enough for the card at full size.
  test('is placed at half the board, tall enough for the card at full size', () => {
    expect(CLUSTER_DEFAULT_SIZE.w).toBe(6)
    expect(CLUSTER_DEFAULT_SIZE.h).toBe(rowsForHeight(32 + CLUSTER_H + 8))
    expect(CLUSTER_DEFAULT_SIZE.w).toBeGreaterThanOrEqual(CLUSTER_WIDGET_CONSTRAINTS.minW)
    expect(CLUSTER_DEFAULT_SIZE.h).toBeGreaterThanOrEqual(CLUSTER_WIDGET_CONSTRAINTS.minH)
  })
})

/**
 * react-grid-layout applies minH only while resizing, so a saved Today & Now
 * tile four rows tall would be drawn four rows tall and clip the barometer row.
 * Its height is lifted to the minimum when drawn.
 */
describe('liftToFloor', () => {
  const min = WIDGET_CONSTRAINTS['today-now']!.minH!

  test('raises a saved Today & Now tile that is too short', () => {
    expect(liftToFloor('today-now', 4)).toBe(min)
  })

  test('keeps a taller one, and leaves other tiles alone', () => {
    expect(liftToFloor('today-now', min + 2)).toBe(min + 2)
    expect(liftToFloor('position', 2)).toBe(2)
  })

  test('raises a saved power tile to the floor that now holds it', () => {
    expect(liftToFloor('generator', 5)).toBe(WIDGET_CONSTRAINTS.generator!.minH)
    expect(liftToFloor('alternator', 6)).toBe(WIDGET_CONSTRAINTS.alternator!.minH)
    expect(liftToFloor('battery-power', 9)).toBe(WIDGET_CONSTRAINTS['battery-power']!.minH)
    expect(liftToFloor('hot-water', 2)).toBe(WIDGET_CONSTRAINTS['hot-water']!.minH)
    expect(liftToFloor('solar', 4)).toBe(WIDGET_CONSTRAINTS.solar!.minH)
  })
})

/**
 * The Solar tile was held at six rows while it stacked a card per array. Its
 * floor now comes from the measured height of the bar layout.
 */
describe('the Solar tile floor', () => {
  test('five rows hold its measured height on the board', () => {
    expect(rowsForHeight(SOLAR_TILE_H)).toBe(5)
    expect(WIDGET_CONSTRAINTS.solar!.minH).toBe(5)
  })

  test('new Solar tiles start at the floor', () => {
    expect(DASHBOARD_WIDGET_DEFAULT_SIZE.solar.h).toBe(WIDGET_CONSTRAINTS.solar!.minH)
  })
})

/**
 * The power tiles' floors come from their tallest measured content at their
 * narrowest allowed width (Chromium, large figures, every optional line shown).
 */
describe('the power tile floors', () => {
  test.each([
    ['battery-power', BATTERY_POWER_TILE_H, 10, 3],
    ['alternator', ALTERNATOR_TILE_H, 7, 2],
    ['generator', GENERATOR_TILE_H, 8, 2],
    ['hot-water', HOT_WATER_TILE_H, 4, 3],
  ] as const)('%s: %ipx needs %i rows, at least %i columns wide', (id, measured, rows, cols) => {
    expect(rowsForHeight(measured)).toBe(rows)
    expect(WIDGET_CONSTRAINTS[id]).toEqual({ minW: cols, minH: rows })
    expect(DASHBOARD_WIDGET_DEFAULT_SIZE[id].h).toBeGreaterThanOrEqual(rows)
  })
})

/**
 * Depth & Tide and Generator reflow on container queries, so a wider tile
 * needs less height. Their floor follows the cell's width in pixels, worked
 * out from the board's measured width the way react-grid-layout does.
 * Content heights were measured in Chromium (Depth & Tide in feet with every
 * optional line; Generator running with timer, run reason and projected charge,
 * or stopped with the timed run open) at these cell widths.
 */
describe('the width-dependent floors', () => {
  const rowsAt = (id: string, px: number) => minRowsForPx(id, px)!

  test('cellWidthPx matches react-grid-layout: columns plus the margins between them', () => {
    // A 1007px board: 12 columns and 11 margins of 16px.
    const col = (1007 - 11 * 16) / 12
    expect(cellWidthPx(1007, 1)).toBeCloseTo(col)
    expect(cellWidthPx(1007, 5)).toBeCloseTo(5 * col + 4 * 16)
    expect(cellWidthPx(1007, 12)).toBeCloseTo(1007)
  })

  test.each([
    ['depth-tide', 289, 258], ['depth-tide', 290, 333], ['depth-tide', 326, 333], ['depth-tide', 327, 317],
    ['depth-tide', 385, 317], ['depth-tide', 386, 297], ['depth-tide', 700, 297], ['depth-tide', 202, 258],
    ['generator', 100, 319], ['generator', 162, 321], ['generator', 242, 321], ['generator', 243, 309],
    ['generator', 252, 305], ['generator', 289, 305], ['generator', 290, 275], ['generator', 386, 275],
    ['generator', 387, 265], ['generator', 700, 265],
  ] as const)('%s at %ipx wide holds %ipx of content and no more than its row', (id, px, content) => {
    expect(gridPixelHeight(rowsAt(id, px))).toBeGreaterThanOrEqual(content)
    expect(rowsAt(id, px)).toBe(rowsForHeight(content))
  })

  test('a fraction short of a threshold is drawn in the taller layout', () => {
    expect(rowsAt('depth-tide', 385.6)).toBe(rowsForHeight(317))
    expect(rowsAt('depth-tide', 386.2)).toBe(rowsForHeight(297))
  })

  test('a five-column Depth & Tide on a 1280px board lands in the 297px band', () => {
    // The operator's board: 1007px wide, five columns about 403-410px.
    const px = cellWidthPx(1007, 5)
    expect(px).toBeGreaterThan(386)
    expect(rowsAt('depth-tide', px)).toBe(rowsForHeight(297))
    expect(rowsAt('depth-tide', px)).toBeLessThan(WIDGET_CONSTRAINTS['depth-tide']!.minH!)
  })

  test('the same tile is lifted on a narrower board', () => {
    expect(rowsAt('depth-tide', cellWidthPx(751, 5))).toBe(rowsForHeight(333))
  })

  test('with no measured width a tile keeps its narrowest-layout floor', () => {
    expect(minRowsForPx('depth-tide')).toBe(WIDGET_CONSTRAINTS['depth-tide']!.minH)
    expect(minRowsForPx('generator')).toBe(WIDGET_CONSTRAINTS.generator!.minH)
  })

  test('the default four-column Generator on the 1024px board needs its eight rows', () => {
    expect(rowsAt('generator', cellWidthPx(751, 4))).toBe(DASHBOARD_WIDGET_DEFAULT_SIZE.generator.h)
  })

  test.each([
    ['depth-tide', 400, 297], ['depth-tide', 300, 333], ['depth-tide', 330, 317],
    ['generator', 300, 275], ['generator', 400, 265], ['generator', 200, 321],
  ] as const)('on a wall page (8px rows) %s at %ipx holds its %ipx of content', (id, px, content) => {
    const rows = minRowsForPx(id, px, WALL_ROW_MARGIN)!
    expect(gridPixelHeight(rows, WALL_ROW_MARGIN)).toBeGreaterThanOrEqual(content)
    expect(rows).toBe(rowsForHeight(content, WALL_ROW_MARGIN))
    expect(liftToFloor(id, 2, px, WALL_ROW_MARGIN)).toBe(rows)
  })

  test('other tiles keep their one floor', () => {
    expect(minRowsForPx('solar', 200)).toBe(WIDGET_CONSTRAINTS.solar!.minH)
    expect(minRowsForPx('solar', 900)).toBe(WIDGET_CONSTRAINTS.solar!.minH)
  })

  test('a saved tile is lifted to the floor for its own pixel width, and a taller one stays', () => {
    expect(liftToFloor('depth-tide', 4, 500)).toBe(rowsForHeight(297))
    expect(liftToFloor('depth-tide', 4, 300)).toBe(rowsForHeight(333))
    expect(liftToFloor('generator', 5, 500)).toBe(rowsForHeight(265))
    expect(liftToFloor('generator', 30, 500)).toBe(30)
    expect(liftToFloor('generator', 5)).toBe(WIDGET_CONSTRAINTS.generator!.minH)
  })
})

/**
 * The resize handler. react-grid-layout clamps each move to the item's minH
 * and compacts the layout after calling it, so the handler sets minH to the
 * floor for the width the drag has reached and raises h to it.
 */
describe('liftResizedItem', () => {
  // A 1007px board, 12 columns.
  const cellPx = (w: number) => cellWidthPx(1007, w)

  test('narrowing Depth & Tide into a taller layout raises its height and the placeholder', () => {
    const item = { i: 'depth-tide', w: 4, h: 6, minH: 6 }
    const placeholder = { h: 6 }
    liftResizedItem(item, placeholder, cellPx)
    expect(item.minH).toBe(minRowsForPx('depth-tide', cellPx(4)))
    expect(item.h).toBe(item.minH)
    expect(item.h).toBeGreaterThan(6)
    expect(placeholder).toEqual({ h: item.h, minH: item.minH })
  })

  test('widening lowers minH so the same drag can shorten the tile, and keeps a taller h', () => {
    const item = { i: 'depth-tide', w: 6, h: 12, minH: 8 }
    liftResizedItem(item, null, cellPx)
    expect(item.minH).toBe(rowsForHeight(297))
    expect(item.h).toBe(12)
  })

  test('uses the board\'s row margin', () => {
    const item = { i: 'generator', w: 6, h: 2, minH: 2 }
    liftResizedItem(item, null, cellPx, WALL_ROW_MARGIN)
    expect(gridPixelHeight(item.h, WALL_ROW_MARGIN)).toBeGreaterThanOrEqual(265)
  })

  test('leaves other tiles and a missing item alone', () => {
    const item = { i: 'solar', w: 3, h: 5, minH: 5 }
    liftResizedItem(item, null, cellPx)
    expect(item).toEqual({ i: 'solar', w: 3, h: 5, minH: 5 })
    expect(() => liftResizedItem(null, null, cellPx)).not.toThrow()
  })
})

describe('the Depth & Tide floor', () => {
  test('holds its tallest measured content and saved tiles are lifted to it', () => {
    expect(WIDGET_CONSTRAINTS['depth-tide']).toEqual({ minW: 3, minH: rowsForHeight(DEPTH_TIDE_TILE_H) })
    expect(DASHBOARD_WIDGET_DEFAULT_SIZE['depth-tide'].h).toBeGreaterThanOrEqual(WIDGET_CONSTRAINTS['depth-tide']!.minH!)
    expect(liftToFloor('depth-tide', 4)).toBe(WIDGET_CONSTRAINTS['depth-tide']!.minH)
  })
})
