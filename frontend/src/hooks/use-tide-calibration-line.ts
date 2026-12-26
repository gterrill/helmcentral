import { useAnchorLowWater } from '@/hooks/use-anchor-low-water'
import { useAnchorWatchSelector } from '@/hooks/use-anchor-watch'
import { useVesselFields, useVesselStateSelector } from '@/hooks/use-vessel-state'
import { calibrationLineText } from '@/lib/low-water-clearance'
import { formatTimeOfDay, selectTimeZone } from '@/lib/vessel-time'

const selectWatchActive = (fields: { active: boolean }): boolean => fields.active

const NAVIGATION_FIELDS = ['navigationState'] as const

/**
 * The Calibration line shown with a tide, without its label: the local tide
 * calibration as the Anchor Watch readings panel words it, and whether it is
 * the last answer, not updated since a failed poll. `wanted` is false where the
 * reader has no place for the line, which then asks for nothing.
 */
export function useTideCalibrationLine(wanted = true): { text: string; stale: boolean } {
  const { navigationState } = useVesselFields(NAVIGATION_FIELDS)
  const timeZone = useVesselStateSelector(selectTimeZone)
  // The same query the Anchor Watch drawer reads, so they share one poll.
  // It is asked for only when there is an anchorage to check: the boat is anchored
  // or moored, or a watch is set. That is the server's own gate.
  const watchSet = useAnchorWatchSelector(selectWatchActive)
  const applies = navigationState === 'anchored' || navigationState === 'moored' || watchSet
  const { lowWater, workedOutAt, failed } = useAnchorLowWater(15, wanted && applies)
  // The shared query may still hold an earlier answer, from before the boat left.
  if (!wanted || !applies) return { text: '', stale: false }
  // After a failed poll the last answer stays, marked as not updated since the
  // time it was worked out, as the Anchor Watch panel marks it.
  const stale = failed && lowWater !== null
  const line = calibrationLineText(lowWater, workedOutAt, timeZone)
  const text = stale && workedOutAt !== null && line !== '' ? `${line} · not updated since ${formatTimeOfDay(workedOutAt, timeZone)}` : line
  return { text, stale }
}
