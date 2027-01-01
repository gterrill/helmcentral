// The rain scope: the boat in the middle, range rings, and the finished radar
// pictures the backend serves, on Canvas 2D (the wall browser has no WebGL2).
// Nothing here reads a pixel.
//
// Positions are in the radar picture's own pixels (x right, y down), whatever
// the resolution of the image drawn over that square.
import type { Point, RainLevel, RainRadar } from '@/hooks/use-rain'

/** The range steps in nm, each with its rings. */
const RINGS: Record<number, number[]> = { 10: [5, 10], 20: [5, 10, 20], 40: [10, 20, 40], 60: [20, 40, 60] }
export const ZOOM_STEPS = Object.keys(RINGS).map(Number)

/** The steps the held pictures reach; 10 nm always. */
export function zoomsFor(setReachNm: number): number[] {
  return ZOOM_STEPS.filter((nm) => nm === ZOOM_STEPS[0] || setReachNm >= nm)
}

// ── the time line ────────────────────────────────────────────────────────────

export interface ScopeStep {
  time: string
  /** Null where no radar reaches the boat. */
  level: RainLevel | null
  frameId: string
  boat: Point
  shift: Point
  /** Carried forward from the newest picture, not observed. */
  ahead: boolean
}

/** Past pictures, the newest as it stands now, then the look-ahead. `now` is the newest picture's place in the list. */
export function timeline(radar: RainRadar): { steps: ScopeStep[]; now: number } {
  const here = radar.now
  const newest = radar.frames[radar.frames.length - 1]
  if (!here || !newest) return { steps: [], now: 0 }
  const now = radar.frames.length - 1
  const past = radar.frames.map((f, i): ScopeStep => ({
    time: f.time,
    level: i === now ? here.level_here : f.level_here,
    frameId: f.id,
    boat: here.boat_px,
    shift: i === now ? here.rain_shift_px : [0, 0],
    ahead: false,
  }))
  const ahead = radar.ahead.map((a): ScopeStep => ({
    time: a.time, level: a.level_here, frameId: newest.id, boat: a.boat_px, shift: a.rain_shift_px, ahead: true,
  }))
  return { steps: [...past, ...ahead], now }
}

// ── labels ───────────────────────────────────────────────────────────────────

/** x0, y0, x1, y1 in canvas pixels. */
export type Box = [number, number, number, number]

export interface NamedPoint {
  name: string
  x: number
  y: number
}

const MAX_PLACES = 6

function textBox(x: number, y: number, width: number): Box {
  return [x - width / 2 - 6, y - 11, x + width / 2 + 6, y + 11]
}

const touches = (a: Box, b: Box) => a[0] < b[2] && a[2] > b[0] && a[1] < b[3] && a[3] > b[1]

/**
 * The town names to draw, in the order given (biggest first): each one wholly on
 * the canvas and clear of what is already there and of the names before it.
 */
export function placeLabels(
  places: NamedPoint[], taken: Box[], view: { w: number; h: number }, widthOf: (name: string) => number,
): NamedPoint[] {
  const used = [...taken]
  const out: NamedPoint[] = []
  for (const p of places) {
    if (out.length >= MAX_PLACES) break
    const box = textBox(p.x, p.y, widthOf(p.name))
    if (box[0] < 0 || box[1] < 0 || box[2] > view.w || box[3] > view.h) continue
    if (used.some((u) => touches(box, u))) continue
    used.push(box)
    out.push(p)
  }
  return out
}

// ── drawing ──────────────────────────────────────────────────────────────────

interface Tinted {
  colour: string
  canvas: HTMLCanvasElement
}

const tints = new WeakMap<CanvasImageSource & object, Tinted>()

/**
 * An alpha mask painted in one colour, or hatched with it. Made once for each
 * image and colour, so once per theme, not once per frame.
 */
function tinted(mask: HTMLImageElement, colour: string, hatch: boolean): HTMLCanvasElement | null {
  const hit = tints.get(mask)
  if (hit?.colour === colour) return hit.canvas
  const canvas = document.createElement('canvas')
  canvas.width = mask.width
  canvas.height = mask.height
  const g = canvas.getContext('2d')
  if (!g) return null
  g.fillStyle = hatch ? hatching(g, colour) ?? colour : colour
  g.fillRect(0, 0, canvas.width, canvas.height)
  g.globalCompositeOperation = 'destination-in'
  g.drawImage(mask, 0, 0)
  tints.set(mask, { colour, canvas })
  return canvas
}

function hatching(g: CanvasRenderingContext2D, colour: string): CanvasPattern | null {
  const tile = document.createElement('canvas')
  tile.width = tile.height = 8
  const t = tile.getContext('2d')
  if (!t) return null
  t.strokeStyle = colour
  t.lineWidth = 1.5
  t.beginPath()
  // The corners too, or the lines break at each repeat.
  t.moveTo(0, 8); t.lineTo(8, 0)
  t.moveTo(-2, 2); t.lineTo(2, -2)
  t.moveTo(6, 10); t.lineTo(10, 6)
  t.stroke()
  return g.createPattern(tile, 'repeat')
}

const shores = new WeakMap<number[][], Path2D>()

function shorePath(lines: number[][]): Path2D {
  let path = shores.get(lines)
  if (!path) {
    path = new Path2D()
    for (const line of lines) {
      for (let i = 0; i + 1 < line.length; i += 2) {
        if (i === 0) path.moveTo(line[i], line[i + 1])
        else path.lineTo(line[i], line[i + 1])
      }
    }
    shores.set(lines, path)
  }
  return path
}

export interface ScopeTokens {
  ink: string
  halo: string
  sea: string
  land: string
  coast: string
  ringOuter: string
  ring: string
  mutedInk: string
  noRadar: string
}

export interface Scope {
  w: number
  h: number
  reach: number
  nmPerPx: number
  picturePx: number
  step: ScopeStep
  frame: HTMLImageElement
  cover: HTMLImageElement
  land: HTMLImageElement | null
  shoreline: number[][]
  /** x, y, w, h of the squares whose coastline is not held: neither land nor sea. */
  unmapped: number[][]
  places: NamedPoint[]
  headingDeg: number | null
  /** Set only for the live picture; drawn from the boat out to the coming rain. */
  approach: { from_deg: number; kts: number; minutes: number } | null
  /** Corners holding controls and the key, which names must keep clear of. */
  taken: Box[]
  tokens: ScopeTokens
}

function label(g: CanvasRenderingContext2D, text: string, x: number, y: number, ink: string, halo: string): Box {
  g.lineWidth = 3.5
  g.lineJoin = 'round'
  g.strokeStyle = halo
  g.strokeText(text, x, y)
  g.fillStyle = ink
  g.fillText(text, x, y)
  return textBox(x, y, g.measureText(text).width)
}

function boatMark(g: CanvasRenderingContext2D, x: number, y: number, headingDeg: number | null, ink: string, halo: string) {
  g.save()
  g.translate(x, y)
  // Without a heading the mark is a dot: a bow pointing north would be a claim.
  g.beginPath()
  if (headingDeg === null) {
    g.arc(0, 0, 6, 0, Math.PI * 2)
  } else {
    g.rotate((headingDeg * Math.PI) / 180)
    g.moveTo(0, -10); g.quadraticCurveTo(6, -2, 5, 8); g.lineTo(-5, 8); g.quadraticCurveTo(-6, -2, 0, -10)
  }
  g.lineWidth = 4
  g.strokeStyle = halo
  g.stroke()
  g.fillStyle = ink
  g.fill()
  g.restore()
}

export function drawScope(g: CanvasRenderingContext2D, scope: Scope): void {
  const { w, h, reach, step, tokens, picturePx, approach } = scope
  const cx = w / 2
  const cy = h / 2
  const R = Math.min(w, h) / 2 - 2
  if (R <= 0) return
  const s = R / (reach / scope.nmPerPx)
  const [bx, by] = step.boat
  const x = (px: number) => cx + (px - bx) * s
  const y = (py: number) => cy + (py - by) * s
  const side = picturePx * s

  g.clearRect(0, 0, w, h)
  g.save()
  g.beginPath()
  g.arc(cx, cy, R, 0, Math.PI * 2)
  g.clip()
  g.fillStyle = tokens.sea
  g.fillRect(0, 0, w, h)

  g.fillStyle = tokens.halo
  for (const [ux, uy, uw, uh] of scope.unmapped) g.fillRect(x(ux), y(uy), uw * s, uh * s)

  const land = scope.land && tinted(scope.land, tokens.land, false)
  if (land) g.drawImage(land, x(0), y(0), side, side)
  if (scope.shoreline.length > 0) {
    g.save()
    g.translate(x(0), y(0))
    g.scale(s, s)
    g.strokeStyle = tokens.coast
    g.lineWidth = 1 / s
    g.stroke(shorePath(scope.shoreline))
    g.restore()
  }

  g.globalAlpha = step.ahead ? 0.5 : 0.9
  g.drawImage(scope.frame, x(step.shift[0]), y(step.shift[1]), side, side)
  g.globalAlpha = 1

  // Hatched where there is no radar: holes in the cover, and beyond the picture.
  const cover = tinted(scope.cover, tokens.noRadar, true)
  if (cover) g.drawImage(cover, x(0), y(0), side, side)
  const beyond = hatching(g, tokens.noRadar)
  if (beyond) {
    g.fillStyle = beyond
    g.beginPath()
    g.rect(0, 0, w, h)
    g.rect(x(0), y(0), side, side)
    g.fill('evenodd')
  }
  g.restore()

  g.textAlign = 'center'
  g.textBaseline = 'middle'
  const rings = RINGS[reach]
  for (const nm of rings) {
    g.beginPath()
    g.arc(cx, cy, (nm / reach) * R, 0, Math.PI * 2)
    g.strokeStyle = nm === reach ? tokens.ringOuter : tokens.ring
    g.lineWidth = 1
    g.stroke()
  }

  const taken: Box[] = [...scope.taken, [cx - 14, cy - 14, cx + 14, cy + 14]]
  const from = ((approach?.from_deg ?? 270) * Math.PI) / 180
  // Ring labels sit on the side away from the approach line.
  const away = from + Math.PI * 0.75
  let clear = Infinity
  for (const nm of [...rings].reverse()) {
    const r = nm === reach ? R - 16 : (nm / reach) * R
    if (clear - r < 26 || r < 24) continue
    clear = r
    taken.push(label(g, nm === reach ? `${nm} nm` : `${nm}`, cx + Math.sin(away) * r, cy - Math.cos(away) * r, tokens.mutedInk, tokens.halo))
  }
  taken.push(label(g, 'N', cx, cy - R + 11, tokens.ink, tokens.halo))

  if (approach) {
    const ux = Math.sin(from)
    const uy = -Math.cos(from)
    const perMin = (approach.kts / 60 / reach) * R
    const end = Math.min(approach.minutes * perMin, R - 4)
    // Any shorter and the line and its end mark read as a cross.
    if (end > 28) {
      for (const [style, width] of [[tokens.halo, 5], [tokens.ink, 2]] as const) {
        g.strokeStyle = style
        g.lineWidth = width
        g.lineCap = 'round'
        g.beginPath()
        g.moveTo(cx + ux * 12, cy + uy * 12)
        g.lineTo(cx + ux * end, cy + uy * end)
        g.stroke()
        for (let m = 10; m <= approach.minutes; m += 10) {
          const d = m * perMin
          if (d > end + 0.5) break
          if (d < 24) continue
          g.beginPath()
          g.moveTo(cx + ux * d - uy * 5, cy + uy * d + ux * 5)
          g.lineTo(cx + ux * d + uy * 5, cy + uy * d - ux * 5)
          g.stroke()
        }
      }
      // Label the furthest mark that fits.
      let mark = 0
      for (let m = 10; m <= approach.minutes && m * perMin <= end + 0.5; m += 10) mark = m
      if (mark * perMin > 26) {
        taken.push(label(g, `${mark} min`, cx + ux * mark * perMin - uy * 26, cy + uy * mark * perMin + ux * 14, tokens.ink, tokens.halo))
      }
    }
  }

  // Only towns the map circle shows.
  const named = scope.places
    .map((p) => ({ name: p.name, x: x(p.x), y: y(p.y) }))
    .filter((p) => Math.hypot(p.x - cx, p.y - cy) < R - 8)
  for (const p of placeLabels(named, taken, { w, h }, (name) => g.measureText(name).width)) {
    label(g, p.name, p.x, p.y, tokens.ink, tokens.halo)
  }

  boatMark(g, cx, cy, scope.headingDeg, tokens.ink, tokens.halo)
}
