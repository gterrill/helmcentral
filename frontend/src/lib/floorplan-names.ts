/** How the Floorplan settings tell uploaded plans apart: a corrected package usually keeps its name. */
import type { FloorplanSummary } from '@/lib/floorplan'
import { formatDayMonthIn, formatDayTimeIn } from '@/lib/vessel-time'

/** Whether another plan of `among` has this one's name. */
const sharesName = (plan: FloorplanSummary, among: readonly FloorplanSummary[]) =>
  among.some((p) => p.id !== plan.id && p.name === plan.name)

/** When the plan was uploaded: the day, and the time too if another of `among` has the same name and day. */
export function uploadedStamp(plan: FloorplanSummary, among: readonly FloorplanSummary[], timeZone: string | undefined): string {
  const day = (p: FloorplanSummary) => formatDayMonthIn(p.uploaded_at, timeZone, { year: true })
  const twin = among.some((p) => p.id !== plan.id && p.name === plan.name && day(p) === day(plan))
  return twin ? formatDayTimeIn(plan.uploaded_at, timeZone) : day(plan)
}

/** "Main deck, uploaded 30 Dec 2026". */
export const datedName = (plan: FloorplanSummary, among: readonly FloorplanSummary[], timeZone: string | undefined) =>
  `${plan.name}, uploaded ${uploadedStamp(plan, among, timeZone)}`

/** The plan's name, with its upload date only when another of `among` has the same one. */
export const distinctName = (plan: FloorplanSummary, among: readonly FloorplanSummary[], timeZone: string | undefined) =>
  sharesName(plan, among) ? datedName(plan, among, timeZone) : plan.name
