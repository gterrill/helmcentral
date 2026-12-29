/**
 * The geometry of a floorplan (ADR 0322 §3, §4): which layout a tile's width
 * gets, where a tap lands on the picture, and how a pin moves. Points are
 * fractions of the picture, never of the box it happens to be drawn in.
 */
import { apiBaseUrl } from '@/config/api'
import { FLOORPLAN_LABEL_Y_MAX, FLOORPLAN_LABEL_Y_MIN, type FloorplanPin } from '@/lib/dashboard-widgets'

/** A lighting circuit a plan names: its switch, its own picture, and where its lamps are. */
export interface FloorplanLight {
  label: string
  image: string
  path: string
  dimmable: boolean
  lamps: [number, number][]
}

/** A plan as GET /api/floorplans lists it. */
export interface FloorplanSummary {
  id: string
  name: string
  size: [number, number]
  night: string
  day: string
  lights: FloorplanLight[]
  uploaded_at: string
  /** Metres from the stern to the picture's left and right edges, when the package says. */
  span?: [number, number]
  /** Its pictures have small copies. A plan uploaded before they were made has none. */
  small: boolean
}

export type FloorplanLayout = 'beside' | 'below' | 'list'

/** The column beside the picture, with the gap between them. */
const COLUMN = 256
/** The narrowest a label's share of a row may be and still be read. */
const MIN_SHARE = 130

/**
 * `busiest` is how many labels share the fuller of the two rows, above and
 * below the picture. It counts labels, not their widths, so a value gaining a
 * digit can't change the layout. A tile too short for a picture between two
 * rows of labels gets the list, which scrolls.
 */
export function floorplanLayout(width: number, height: number, busiest = 0): FloorplanLayout {
  if (width >= 1340 && height >= 300 && busiest * MIN_SHARE <= width - COLUMN) return 'beside'
  if (width >= 1080 && height >= 420 && busiest * MIN_SHARE <= width) return 'below'
  return 'list'
}

/** Pixels between two labels in a row. */
export const LABEL_GAP = 10
/** Pixels between the picture's edge and a label outside it, where a line may jog. */
export const LABEL_CLEAR = 14

interface RowLabel { line: number; width: number; side: 'left' | 'right' }

/**
 * Moves the labels of one row apart, each as little as it can, between `lo`
 * and `hi`. They keep the order of their pins, so their lines never cross. The
 * answer is in the order given: where each label's line ends, and its width.
 */
export function spreadLabels(labels: readonly RowLabel[], lo: number, hi: number): { line: number; width: number }[] {
  const gaps = LABEL_GAP * (labels.length - 1)
  const total = labels.reduce((sum, l) => sum + l.width, 0)
  const scale = Math.min(1, Math.max(0, hi - lo - gaps) / total)

  // A block is labels standing shoulder to shoulder. Blocks that meet merge,
  // and the merged block sits at the average of what its labels asked for.
  interface Block { members: number[]; asked: number; size: number; left: number }
  const blocks: Block[] = []
  const block = (members: number[], asked: number, size: number): Block =>
    ({ members, asked, size, left: Math.max(lo, Math.min(asked / members.length, hi - size)) })
  const order = labels.map((_, i) => i).sort((a, b) =>
    labels[a].line - labels[b].line || Number(labels[a].side === 'right') - Number(labels[b].side === 'right'))
  for (const i of order) {
    const { line, side } = labels[i]
    const width = labels[i].width * scale
    let next = block([i], side === 'left' ? line - width : line, width)
    for (let prev = blocks.at(-1); prev && prev.left + prev.size + LABEL_GAP > next.left; prev = blocks.at(-1)) {
      blocks.pop()
      const offset = prev.size + LABEL_GAP
      next = block([...prev.members, ...next.members], prev.asked + next.asked - offset * next.members.length, offset + next.size)
    }
    blocks.push(next)
  }

  const out: { line: number; width: number }[] = new Array(labels.length)
  for (const { members, left: start } of blocks) {
    let left = start
    for (const i of members) {
      const width = labels[i].width * scale
      out[i] = { line: labels[i].side === 'left' ? left + width : left, width }
      left += width + LABEL_GAP
    }
  }
  return out
}

/** A label outside the picture: how far off its edge, as a fraction of the picture's height, and how tall. */
interface OuterLabel { off: number; height: number }

/** How far the middle of a label stands off a picture this tall. */
export const labelOffset = ({ off, height }: OuterLabel, pictureHeight: number) =>
  Math.max(off * pictureHeight, LABEL_CLEAR + height / 2)

/** The tallest picture that fits the area with room for its labels above and below. */
export function fitPicture(area: { w: number; h: number }, aspect: number, above: readonly OuterLabel[], below: readonly OuterLabel[]) {
  const room = (labels: readonly OuterLabel[], height: number) =>
    Math.max(0, ...labels.map((l) => labelOffset(l, height) + l.height / 2))
  // Every label asks for its fixed height or a share of the picture's, so the
  // room needed only grows with the picture, and halving finds the limit.
  let height = Math.max(0, Math.min(area.w / aspect, area.h))
  if (height + room(above, height) + room(below, height) > area.h) {
    let fits = 0
    for (let i = 0; i < 24; i++) {
      const mid = (fits + height) / 2
      if (mid + room(above, mid) + room(below, mid) > area.h) height = mid
      else fits = mid
    }
    height = fits
  }
  return { height, above: room(above, height), below: room(below, height) }
}

/** `small` asks for the 1100 px copy the overview is drawn from. */
export function floorplanFileUrl(plan: FloorplanSummary, file: string, small = false): string {
  return `${apiBaseUrl}/api/floorplans/${encodeURIComponent(plan.id)}/${encodeURIComponent(file)}${small ? '?size=small' : ''}`
}

export function floorplanPictureUrl(plan: FloorplanSummary, night: boolean, small = false): string {
  return floorplanFileUrl(plan, night ? plan.night : plan.day, small)
}

interface Box { left: number; top: number; width: number; height: number }

/** Where a picture of `size` sits when fitted, centred, into a box. */
export function containedRect(boxWidth: number, boxHeight: number, size: [number, number]): Box {
  const scale = Math.min(boxWidth / size[0], boxHeight / size[1])
  const width = size[0] * scale
  const height = size[1] * scale
  return { left: (boxWidth - width) / 2, top: (boxHeight - height) / 2, width, height }
}

/**
 * The point of the picture under a tap, or null on the letterbox. `box` is the
 * element's client rect, so a scaled dialog scales the tap and the box alike.
 */
export function tapFraction(clientX: number, clientY: number, box: Box, size: [number, number]): { x: number; y: number } | null {
  const at = pictureFraction(clientX, clientY, box, size)
  if (!at || at.x < 0 || at.x > 1 || at.y < 0 || at.y > 1) return null
  return { x: round(at.x), y: round(at.y) }
}

/** A client point as fractions of the picture, which run past 0 and 1 off it. Null for a box with no size. */
export function pictureFraction(clientX: number, clientY: number, box: Box, size: [number, number]): { x: number; y: number } | null {
  const picture = containedRect(box.width, box.height, size)
  if (picture.width <= 0 || picture.height <= 0) return null
  return { x: (clientX - box.left - picture.left) / picture.width, y: (clientY - box.top - picture.top) / picture.height }
}

// Three decimals is under half a tenth of a percent: finer than a finger.
const round = (v: number) => Math.round(v * 1000) / 1000
const onPicture = (v: number) => Math.min(1, Math.max(0, round(v)))

/** Pixels from a dot, or a lamp, within which a tap selects it. */
const DOT_REACH = 22

/** The index of the pin whose dot is nearest a tap, the first of two as near, or null if none is close. */
export function nearestPin(
  points: readonly { x: number; y: number }[], clientX: number, clientY: number, box: Box, size: [number, number],
): number | null {
  const picture = containedRect(box.width, box.height, size)
  let nearest: number | null = null
  let best = Infinity
  points.forEach((p, i) => {
    const far = Math.hypot(box.left + picture.left + p.x * picture.width - clientX, box.top + picture.top + p.y * picture.height - clientY)
    if (far <= DOT_REACH && far < best) {
      nearest = i
      best = far
    }
  })
  return nearest
}

/** The pin with its point dragged to here. */
export function dragPin(pin: FloorplanPin, x: number, y: number): FloorplanPin {
  return { ...pin, x: onPicture(x), y: onPicture(y) }
}

/** The pin with its label dragged to this height, in the whole percent the dialog's field shows. */
export function dragLabel(pin: FloorplanPin, height: number): FloorplanPin {
  const label_y = Math.min(FLOORPLAN_LABEL_Y_MAX, Math.max(FLOORPLAN_LABEL_Y_MIN, Math.round(height * 100) / 100))
  return { ...pin, label_y }
}

/** Pixels past its line a dragged label goes before it changes side, so a shaky finger doesn't flap it. */
const SIDE_SLACK = 12

/** The side a dragged label is on, given the pointer and the line it has to cross, both in client pixels. */
export function labelSide(side: FloorplanPin['side'], pointerX: number, lineX: number): FloorplanPin['side'] {
  if (side === 'right') return pointerX < lineX - SIDE_SLACK ? 'left' : 'right'
  return pointerX > lineX + SIDE_SLACK ? 'right' : 'left'
}

const NUDGE = 0.005
const NUDGES: Record<string, [number, number]> = {
  ArrowLeft: [-NUDGE, 0], ArrowRight: [NUDGE, 0], ArrowUp: [0, -NUDGE], ArrowDown: [0, NUDGE],
}

/** The pin an arrow key moves to, or null for any other key. */
export function nudgePin(pin: FloorplanPin, key: string): FloorplanPin | null {
  const step = NUDGES[key]
  if (!step) return null
  return dragPin(pin, pin.x + step[0], pin.y + step[1])
}

/** A new pin's label stands clear of the picture on the nearer edge. */
export function defaultPin(x: number, y: number): Omit<FloorplanPin, 'plan'> {
  return { x, y, label_y: y < 0.5 ? -0.1 : 1.1, side: x > 0.85 ? 'left' : 'right' }
}
