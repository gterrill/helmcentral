/**
 * The geometry of a floorplan (ADR 0322 §3, §4): which layout a tile's width
 * gets, where a tap lands on the picture, and how a pin moves. Points are
 * fractions of the picture, never of the box it happens to be drawn in.
 */
import { apiBaseUrl } from '@/config/api'
import type { FloorplanPin } from '@/lib/dashboard-widgets'

/** A plan as GET /api/floorplans lists it. */
export interface FloorplanSummary {
  id: string
  name: string
  size: [number, number]
  night: string
  day: string
  light_count: number
  uploaded_at: string
}

export type FloorplanLayout = 'beside' | 'below' | 'list'

export function floorplanLayout(width: number): FloorplanLayout {
  if (width >= 1340) return 'beside'
  if (width >= 1080) return 'below'
  return 'list'
}

export function floorplanPictureUrl(plan: FloorplanSummary, night: boolean): string {
  return `${apiBaseUrl}/api/floorplans/${encodeURIComponent(plan.id)}/${encodeURIComponent(night ? plan.night : plan.day)}`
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
  const picture = containedRect(box.width, box.height, size)
  if (picture.width <= 0 || picture.height <= 0) return null
  const x = (clientX - box.left - picture.left) / picture.width
  const y = (clientY - box.top - picture.top) / picture.height
  if (x < 0 || x > 1 || y < 0 || y > 1) return null
  return { x: round(x), y: round(y) }
}

// Three decimals is under half a tenth of a percent: finer than a finger.
const round = (v: number) => Math.round(v * 1000) / 1000

const NUDGE = 0.005
const NUDGES: Record<string, [number, number]> = {
  ArrowLeft: [-NUDGE, 0], ArrowRight: [NUDGE, 0], ArrowUp: [0, -NUDGE], ArrowDown: [0, NUDGE],
}

/** The pin an arrow key moves to, or null for any other key. */
export function nudgePin(pin: FloorplanPin, key: string): FloorplanPin | null {
  const step = NUDGES[key]
  if (!step) return null
  const clamp = (v: number) => Math.min(1, Math.max(0, round(v)))
  return { ...pin, x: clamp(pin.x + step[0]), y: clamp(pin.y + step[1]) }
}

/** A new pin's label stands clear of the picture on the nearer edge. */
export function defaultPin(x: number, y: number): FloorplanPin {
  return { x, y, label_y: y < 0.5 ? -0.1 : 1.1, side: x > 0.85 ? 'left' : 'right' }
}
