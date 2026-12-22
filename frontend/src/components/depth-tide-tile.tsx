import { ArrowDown, ArrowUp } from 'lucide-react'
import { memo, type ComponentProps } from 'react'
import { useDepthTrend, type DepthTrendData } from '@/hooks/use-depth-trend'
import { useTideToday, type TideToday } from '@/hooks/use-tide-today'
import { DepthSparkline } from '@/components/depth-sparkline'
import { Tile } from '@/components/ui/tile'
import { formatDataAge, isStale } from '@/lib/staleness'
import { isMeanSeaLevel, MEAN_SEA_LEVEL_LABEL } from '@/lib/tide-datum'
import { estimateDepthAtNextTurn, tideExtremesByTime } from '@/lib/tide-estimate'
import { FORECAST_REFRESH_SECONDS } from '@/config/app-config'
import { useAnchorLowWater } from '@/hooks/use-anchor-low-water'
import { useAnchorWatchSelector } from '@/hooks/use-anchor-watch'
import { calibrationLineText } from '@/lib/low-water-clearance'
import { cn } from '@/lib/utils'
import { useVesselFields, useVesselStateSelector } from '@/hooks/use-vessel-state'
import { formatTimeOfDay, selectTimeZone } from '@/lib/vessel-time'

export interface DepthTideTileProps {
  depth: number | null
  isImperialDistance: boolean
  navigationState: string | null
  depthTrend: DepthTrendData
  tide: TideToday
  onOpen?: () => void
  /**
   * Seconds since the depth feed last reported, or null if the upstream
   * source publishes no age for it. Depth is the number you run aground on:
   * a dead transducer must not go on showing a confident reading forever.
   * `null` reads as "unknown," not "stale" (see isStale) — there is no
   * timestamp on environment.depth in the SignalK payload today, so this is
   * always null until a source actually publishes one.
   */
  lastUpdateAgeS: number | null
  /** The boat's IANA zone; times show as -- until the boat has reported one. */
  timeZone: string | undefined
  /**
   * The local tide calibration's line, as the Anchor Watch readings panel words
   * it ("83% of range · 12 min earlier · 5 h of readings"), or empty when the
   * low-water answer carries no calibration. It shows under the tide, on one
   * line, and not on the narrowest tile.
   */
  calibrationText?: string
  /** The calibration line is the last answer, not updated since a failed poll: it is drawn faded. */
  calibrationStale?: boolean
}

export const DepthTideTile = memo(function DepthTideTile({
  depth,
  isImperialDistance,
  navigationState,
  depthTrend,
  tide,
  onOpen,
  lastUpdateAgeS,
  timeZone,
  calibrationText = '',
  calibrationStale = false,
}: DepthTideTileProps) {
  const feedStale = isStale(lastUpdateAgeS)
  const depthValue =
    depth !== null
      ? isImperialDistance
        ? (depth * 3.28084).toFixed(1)
        : depth.toFixed(1)
      : '—'
  const depthUnitLabel = isImperialDistance ? 'feet' : 'm'
  const tideUnit = isImperialDistance ? 'ft' : 'm'
  const tideFtToDisplay = (ft: number) => (isImperialDistance ? ft : ft / 3.28084)
  const tideExtremes = tideExtremesByTime(tide)
  const isRising = tide.tide_direction === 'Rising'
  const estimatedExtremeDepth = estimateDepthAtNextTurn(depth, tide)
  const estimatedExtremeLabel = isRising ? 'Est. high' : 'Est. low'

  // A bare clickable div has no keyboard access and no focus ring — real
  // button semantics when there's something to open, an inert div otherwise,
  // so the non-interactive case (no onOpen) renders exactly as before.
  const Wrapper = onOpen ? 'button' : 'div'

  return (
    <Wrapper
      type={onOpen ? 'button' : undefined}
      onClick={onOpen}
      className={
        onOpen
          ? 'block w-full rounded-xl text-left transition-opacity hover:opacity-80 focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2'
          : undefined
      }
    >
      <Tile title="Depth & Tide" className="@container" stale={feedStale} staleLabel={formatDataAge(lastUpdateAgeS)}>
        <div className="mt-1 rounded-md border bg-background/60 px-3 py-3">
          <p className="text-xs uppercase tracking-[0.16em] text-muted-foreground">Depth</p>
          <div className="mt-1 flex items-center gap-4">
            <div className="shrink-0">
              <p className="whitespace-nowrap font-display text-4xl text-gauge-secondary @max-2xs:text-2xl">
                {depthValue}
                <span className="ml-2 align-baseline text-xl text-muted-foreground @max-2xs:ml-1 @max-2xs:text-xs">{depth !== null ? depthUnitLabel : 'unavailable'}</span>
              </p>
              {estimatedExtremeDepth !== null && (
                <p className="mt-1 text-xs text-foreground">
                  <span className="text-muted-foreground">{estimatedExtremeLabel}</span>{' '}
                  <span className="font-semibold text-gauge-secondary">
                    {(isImperialDistance ? estimatedExtremeDepth * 3.28084 : estimatedExtremeDepth).toFixed(1)} {tideUnit}
                  </span>
                </p>
              )}
            </div>
            {(navigationState === 'anchored' || navigationState === 'moored') && (
              <DepthSparkline
                points={depthTrend.points}
                isImperial={isImperialDistance}
                since={depthTrend.since}
                tideType={depthTrend.tideType}
                tideDepthM={depthTrend.tideDepthM}
                className="min-w-0 flex-1 @max-2xs:hidden"
                timeZone={timeZone}
              />
            )}
          </div>
        </div>
        <div className="mt-2 rounded-md border bg-background/60 px-3 py-2">
          <p className="truncate text-xs uppercase tracking-[0.16em] text-muted-foreground" title={tide.station_name ?? undefined}>
            Tide{tide.station_name ? ` — ${tide.station_name}` : ''}
          </p>
          {isMeanSeaLevel(tide.height_datum) && (
            <p data-testid="tide-datum-label" className="text-xs text-muted-foreground">Heights {MEAN_SEA_LEVEL_LABEL}</p>
          )}
          <div className="mt-1 flex flex-wrap items-baseline gap-x-2 gap-y-1">
            <span className="font-display text-4xl leading-none text-gauge-secondary @max-2xs:text-2xl">
              {tide.current_tide_height_ft !== null ? tideFtToDisplay(tide.current_tide_height_ft).toFixed(isImperialDistance ? 1 : 2) : '—'}
            </span>
            <span className="text-lg text-muted-foreground @max-2xs:text-xs">{tideUnit}</span>
            <span className="ml-1 inline-flex items-center gap-1 text-xs font-semibold text-gauge-secondary">
              {tide.tide_direction === 'Falling' ? <ArrowDown className="h-3 w-3" /> : <ArrowUp className="h-3 w-3" />}
              {tide.tide_direction}
            </span>
          </div>
          {/* High and Low share a line on a tile wider than 24rem; below that
              the second entry ran past the edge, so they stack and both
              readings stay whole rather than clipping a tide time. */}
          <div className="mt-2 flex flex-row items-center justify-between gap-x-2 @max-sm:flex-col @max-sm:items-start @max-sm:gap-y-1">
            {tideExtremes.map((extreme) => (
              <p key={extreme.isHigh ? 'high' : 'low'} className="inline-flex flex-wrap items-center gap-x-1.5 text-xs text-foreground">
                {extreme.isHigh ? (
                  <ArrowUp className="h-3.5 w-3.5 text-gauge-secondary" />
                ) : (
                  <ArrowDown className="h-3.5 w-3.5 text-amber-600" />
                )}
                {extreme.isHigh ? 'High' : 'Low'}
                {/* tideExtremes only ever holds extremes tideExtremesByTime
                    already found usable (the -1-sentinel/no-time case is
                    dropped before this reads it), so heightFt is always real
                    here - including a genuine negative low, which must still
                    show its figure rather than being read as "no data" the
                    way the -1 sentinel once was. */}
                <span className="whitespace-nowrap text-muted-foreground">({tideFtToDisplay(extreme.heightFt).toFixed(isImperialDistance ? 1 : 2)} {tideUnit})</span>
                {' '}<span className="whitespace-nowrap">{formatTimeOfDay(extreme.time, timeZone)}</span>
              </p>
            ))}
          </div>
          {calibrationText !== '' && (
            <p data-testid="tide-calibration" title={`Calibration ${calibrationText}`} className={cn('mt-1 truncate text-xs @max-2xs:hidden', calibrationStale && 'italic opacity-70')}>
              <span className="text-muted-foreground">Calibration</span> {calibrationText}
            </p>
          )}
        </div>
      </Tile>
    </Wrapper>
  )
})

const selectWatchActive = (fields: { active: boolean }): boolean => fields.active

const DEPTH_FIELDS = ['depth', 'depthLastUpdateAgeS', 'navigationState'] as const

/** The Depth & Tide tile: depth and navigation state from vessel state, the tide and the three-hour depth trend from their polls. */
export const LiveDepthTideTile = memo(function LiveDepthTideTile(props: Omit<ComponentProps<typeof DepthTideTile>, 'depth' | 'lastUpdateAgeS' | 'navigationState' | 'tide' | 'depthTrend' | 'timeZone' | 'calibrationText' | 'calibrationStale'>) {
  const { depth, depthLastUpdateAgeS, navigationState } = useVesselFields(DEPTH_FIELDS)
  const timeZone = useVesselStateSelector(selectTimeZone)
  const { tide } = useTideToday(FORECAST_REFRESH_SECONDS)
  const depthTrend = useDepthTrend('3h', 60)
  // The same query the Anchor Watch drawer reads, so the two share one poll.
  // It is asked for only when there is an anchorage to check: the boat is anchored
  // or moored, or a watch is set. That is the server's own gate.
  const watchSet = useAnchorWatchSelector(selectWatchActive)
  const applies = navigationState === 'anchored' || navigationState === 'moored' || watchSet
  const { lowWater, workedOutAt, failed } = useAnchorLowWater(15, applies)
  // After a failed poll the last answer stays, marked as not updated since the
  // time it was worked out, as the Anchor Watch panel marks it.
  const stale = failed && lowWater !== null
  const line = calibrationLineText(lowWater, workedOutAt, timeZone)
  const calibrationText = stale && workedOutAt !== null && line !== '' ? `${line} · not updated since ${formatTimeOfDay(workedOutAt, timeZone)}` : line
  return <DepthTideTile {...props} depth={depth} lastUpdateAgeS={depthLastUpdateAgeS} navigationState={navigationState} tide={tide} depthTrend={depthTrend} timeZone={timeZone} calibrationText={calibrationText} calibrationStale={stale} />
})
