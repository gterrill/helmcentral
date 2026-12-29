/** How the Floorplan settings tell uploaded plans apart: a corrected package usually keeps its name. */
import type { FloorplanSummary } from '@/lib/floorplan'
import { formatDayMonthIn, formatDayTimeIn } from '@/lib/vessel-time'

/** Whether another plan of `among` has this one's name. */
const sharesName = (plan: FloorplanSummary, among: readonly FloorplanSummary[]) =>
  among.some((p) => p.id !== plan.id && p.name === plan.name)

/**
 * When the plan was uploaded: the day, and the time too if another of `among`
 * has the same name and day. Those still alike, uploaded in one minute or before
 * the boat has a time zone, are counted from the oldest.
 */
export function uploadedStamp(plan: FloorplanSummary, among: readonly FloorplanSummary[], timeZone: string | undefined): string {
  // By id: a list fetched again holds other objects for the same plans.
  const named = [plan, ...among.filter((p) => p.id !== plan.id && p.name === plan.name)]
  const alike = (stamp: (p: FloorplanSummary) => string) => named.filter((p) => stamp(p) === stamp(plan))
  const day = (p: FloorplanSummary) => formatDayMonthIn(p.uploaded_at, timeZone, { year: true })
  if (alike(day).length < 2) return day(plan)
  const time = (p: FloorplanSummary) => formatDayTimeIn(p.uploaded_at, timeZone)
  const same = alike(time)
  if (same.length < 2) return time(plan)
  same.sort((a, b) => Date.parse(a.uploaded_at) - Date.parse(b.uploaded_at) || a.id.localeCompare(b.id))
  return `${time(plan)} (${same.indexOf(plan) + 1} of ${same.length})`
}

/** "Main deck, uploaded 30 Dec 2026". */
export const datedName = (plan: FloorplanSummary, among: readonly FloorplanSummary[], timeZone: string | undefined) =>
  `${plan.name}, uploaded ${uploadedStamp(plan, among, timeZone)}`

/** The plan's name, with its upload date only when another of `among` has the same one. */
export const distinctName = (plan: FloorplanSummary, among: readonly FloorplanSummary[], timeZone: string | undefined) =>
  sharesName(plan, among) ? datedName(plan, among, timeZone) : plan.name
