import { memo, type ComponentProps } from 'react'

import { useVesselStateSelector } from '@/hooks/use-vessel-state'
import { hourOfDayIn, selectTimeZone } from '@/lib/vessel-time'
import { Tile } from '@/components/ui/tile'
import { BulletGauge } from '@/components/ui/bullet-gauge'
import { useWeatherToday, type WeatherToday } from '@/hooks/use-weather-today'
import { useWeatherForecast, type WeatherForecastDay } from '@/hooks/use-weather-forecast'
import { useRain, type Rain, type RainBars } from '@/hooks/use-rain'
import { FORECAST_REFRESH_SECONDS, type DistanceUnits } from '@/config/app-config'
import { next24hWindBand, todayTempBand } from '@/lib/forecast-bands'
import { buildNowcastBars, type NowcastBar } from '@/lib/nowcast'
import { fahrenheitToCelsius } from '@/lib/units'
import { formatDataAge, isStale } from '@/lib/staleness'
import { compassPointFor } from '@/lib/format'
import { useVesselFields } from '@/hooks/use-vessel-state'

export interface CurrentConditionsTileProps {
  depth: number | null
  /** Seconds since the depth feed last reported; null reads as unknown, not stale (see isStale). */
  depthLastUpdateAgeS: number | null
  /** True wind speed, water-referenced (ADR 0129) - never a substitute for apparent, and vice versa. */
  windSpeedTrueKts: number | null
  /** True wind direction, normalized 0-360, the direction the wind blows FROM. Null draws no arrow. */
  windDirectionTrueDeg: number | null
  /** The last hour's highest recorded true wind speed, for the bullet gauge's "obs" marker - the true-wind counterpart of the Apparent Wind tile's max_gust_kts, not that same figure. */
  maxTrueWindKts1h: number | null
  weather: WeatherToday
  forecast: WeatherForecastDay[]
  /** The shared rain answer, the same words the Rain Radar tile shows. Null before the first one. */
  rain?: Rain | null
  /** Why the rain answer could not be read; any answer held is then an old one. */
  rainError?: string | null
  distanceUnits: DistanceUnits
}

/**
 * Small inline arrow next to the true-wind readout, rotated to point the
 * way the wind is blowing (downwind, weather-map convention) rather than
 * the direction it's blowing from - degrees + 180. Kept inside the tile
 * file rather than as a shared primitive (AGENTS.md: no new MetricTile-style
 * components) since nothing else needs a bare direction arrow this small.
 */
function WindDirectionArrow({ degrees }: { degrees: number }) {
  const rotation = (degrees + 180) % 360
  return (
    <svg
      viewBox="0 0 20 20"
      className="h-5 w-5 shrink-0 text-gauge-secondary"
      style={{ transform: `rotate(${rotation}deg)` }}
      stroke="currentColor"
      fill="none"
      strokeWidth={1.75}
      strokeLinecap="round"
      strokeLinejoin="round"
      role="img"
      aria-label={`Wind from ${compassPointFor(degrees)}, ${Math.round(degrees)}° true`}
    >
      <line x1="10" y1="16" x2="10" y2="4" />
      <polyline points="5,9 10,4 15,9" />
    </svg>
  )
}

/** Fraction (0-1) of the strip's plot height a bar is drawn at. Height comes
 * from intensity (mm/h) only, never fabricated from chance alone - a
 * chance-only point (no intensity data) still gets a faint fixed-height
 * wash so the strip isn't silently blank, mirroring HelmCast's
 * precipitation-chart.js (bars represent intensity; a chance-only reading
 * is conveyed through the status line and a low-opacity fill, not a
 * invented bar height). */
function nowcastBarHeightFraction(bar: NowcastBar, maxMmPerH: number): number {
  if (maxMmPerH > 0 && bar.level > 0) {
    return Math.max(bar.mmPerH / maxMmPerH, 0.12)
  }
  if (bar.chancePct !== null && bar.chancePct > 0) {
    return 0.15
  }
  return 0
}

/** Fill opacity by the bar's level. A dry bar (drawn only for its chance) gets
 * a faint wash rather than one of the three intensity tones. */
const NOWCAST_BAR_OPACITY = [0.25, 0.45, 0.65, 0.9]

const NOWCAST_STRIP_WIDTH = 300
const NOWCAST_STRIP_PLOT_HEIGHT = 24
const NOWCAST_STRIP_TICKS = [0, 20, 40, 60]

/** The minute-by-minute bars of a real nowcast, placed from the time the answer was made. The server sends them only when there is rain in them. */
function nowcastBars(bars: RainBars | null, asOf: string): NowcastBar[] {
  if (!bars) return []
  const points = bars.points.map((p) => ({ time: new Date(p.time), chancePct: p.chance_pct, mmPerH: p.mm_per_h, level: p.level }))
  return buildNowcastBars(points, new Date(asOf), bars.step_minutes)
}

/**
 * The tile's bottom-half nowcast strip: one bar per nowcast point (ADR 0126),
 * 0/20/40/60-minute ticks, hand-rolled SVG per ADR 0012. Only rendered when
 * there is real rain signal in the window - never for a dry or absent
 * nowcast, which would read as a false "definitely no rain" instead of
 * "nothing to show here".
 *
 * The plot's own SVG uses `preserveAspectRatio="none"` so its bars/gridlines
 * stretch to fill whatever width the tile is given rather than
 * letterboxing - correct for rects and lines, but an SVG `<text>` inside
 * that same non-uniformly-scaled viewport gets its glyphs squashed
 * horizontally whenever the rendered aspect ratio doesn't match the
 * viewBox's. The 0/20/40/60-minute tick labels are therefore drawn as plain
 * HTML below the plot instead, positioned by percentage (the ticks are
 * always evenly spaced, so a percentage-based left offset lands exactly
 * under each gridline at any tile width) rather than inside the SVG.
 */
function NowcastStrip({ bars }: { bars: NowcastBar[] }) {
  const maxMmPerH = Math.max(0, ...bars.map((b) => b.mmPerH))

  return (
    <div>
      <svg
        viewBox={`0 0 ${NOWCAST_STRIP_WIDTH} ${NOWCAST_STRIP_PLOT_HEIGHT}`}
        preserveAspectRatio="none"
        className="h-6 w-full"
        data-testid="nowcast-strip"
        role="img"
        aria-label="Rain expected in the next hour"
      >
      {NOWCAST_STRIP_TICKS.map((minute) => {
        const x = (minute / 60) * NOWCAST_STRIP_WIDTH
        return (
          <line
            key={minute}
            x1={x}
            y1={0}
            x2={x}
            y2={NOWCAST_STRIP_PLOT_HEIGHT}
            stroke="hsl(var(--border))"
            strokeWidth={1}
            strokeDasharray="2,2"
          />
        )
      })}
      {bars.map((bar, i) => {
        const heightFrac = nowcastBarHeightFraction(bar, maxMmPerH)
        if (heightFrac <= 0) return null
        const x = (bar.offsetMinutes / 60) * NOWCAST_STRIP_WIDTH
        const width = (bar.widthMinutes / 60) * NOWCAST_STRIP_WIDTH
        const height = heightFrac * NOWCAST_STRIP_PLOT_HEIGHT
        return (
          <rect
            key={i}
            x={x}
            y={NOWCAST_STRIP_PLOT_HEIGHT - height}
            width={Math.max(0, width - 0.5)}
            height={height}
            fill={`hsl(var(--chart-precip) / ${NOWCAST_BAR_OPACITY[bar.level]})`}
          />
        )
      })}
      <line
        x1={0}
        y1={NOWCAST_STRIP_PLOT_HEIGHT}
        x2={NOWCAST_STRIP_WIDTH}
        y2={NOWCAST_STRIP_PLOT_HEIGHT}
        stroke="hsl(var(--border))"
        strokeWidth={1}
      />
      </svg>
      <div className="relative mt-0.5 h-[10px] text-[10px] text-muted-foreground" aria-hidden="true">
        {NOWCAST_STRIP_TICKS.map((minute) => {
          const leftPct = (minute / 60) * 100
          // Mirrors the SVG text's old textAnchor behaviour (start/middle/end)
          // via translateX, so each label still lines up under its own
          // gridline at any tile width without the SVG's own non-uniform
          // scale ever touching a glyph.
          const translate = minute === 0 ? '0%' : minute === 60 ? '-100%' : '-50%'
          return (
            <span
              key={minute}
              className="absolute top-0 whitespace-nowrap"
              style={{ left: `${leftPct}%`, transform: `translateX(${translate})` }}
            >
              {minute === 0 ? 'Now' : `${minute}m`}
            </span>
          )
        })}
      </div>
    </div>
  )
}

const METRES_TO_FEET = 3.28084

function niceMax(...values: (number | null | undefined)[]): number {
  const usable = values.filter((v): v is number => typeof v === 'number' && Number.isFinite(v))
  const max = usable.length > 0 ? Math.max(...usable) : 10
  return Math.max(10, Math.ceil((max + 5) / 5) * 5)
}

/**
 * Depth, wind and temperature at a glance for the wall display (ADR 0092):
 * three readouts, each with a bullet gauge showing today's forecast range
 * where one applies, plus the shared rain answer.
 * Every field is a structural dash when its source has nothing to say - a
 * missing forecast hour is never read as calm, and a feed with no
 * precipitation data at all never gets coerced into "no rain expected".
 */
export const CurrentConditionsTile = memo(function CurrentConditionsTile({
  depth,
  depthLastUpdateAgeS,
  windSpeedTrueKts,
  windDirectionTrueDeg,
  maxTrueWindKts1h,
  weather,
  forecast,
  rain = null,
  rainError = null,
  distanceUnits,
}: CurrentConditionsTileProps) {
  const isImperial = distanceUnits === 'imperial'
  const depthStale = isStale(depthLastUpdateAgeS)
  const depthDisplay = depth !== null ? (isImperial ? depth * METRES_TO_FEET : depth).toFixed(1) : '—'
  const depthUnit = isImperial ? 'ft' : 'm'

  const timeZone = useVesselStateSelector(selectTimeZone)
  const now = new Date()
  // The hour is the boat's. Until the boat has reported a zone there is no
  // hour to read the forecast from, so the band stays blank.
  const nowHour = hourOfDayIn(now, timeZone)
  const windBand = nowHour === null ? null : next24hWindBand(forecast, nowHour)
  const tempBandF = todayTempBand(forecast[0])
  const answer = rainError ? null : rain?.answer
  const rainLine = rainError ? `Rain can't be read: ${rainError}`
    : answer ? [answer.headline, answer.detail].filter(Boolean).join('. ')
    : '—'
  const bars = !rainError && rain ? nowcastBars(rain.bars, rain.as_of) : []

  const windMax = niceMax(windBand?.max, windBand?.gustMax, maxTrueWindKts1h, windSpeedTrueKts)
  const windMarkers = [
    ...(windBand ? [{ value: windBand.gustMax, label: 'fcst gust' }] : []),
    ...(maxTrueWindKts1h !== null ? [{ value: maxTrueWindKts1h, label: 'obs' }] : []),
  ]

  const displayTemp = (tempF: number) => (isImperial ? tempF : fahrenheitToCelsius(tempF))
  const tempUnit = isImperial ? '°F' : '°C'
  const tempValue = weather.temperature_f >= 0 ? Math.round(displayTemp(weather.temperature_f)) : null
  const tempBand = tempBandF ? { low: displayTemp(tempBandF.low), high: displayTemp(tempBandF.high) } : null
  const tempMin = tempBand ? Math.floor(tempBand.low) - 5 : 0
  const tempMax = tempBand ? Math.ceil(tempBand.high) + 5 : 40

  return (
    <Tile title="Current Conditions" stale={depthStale} staleLabel={formatDataAge(depthLastUpdateAgeS)} fill>
      <div className="mt-2 grid grid-cols-3 gap-3">
        <div className="flex min-w-0 flex-col gap-1">
          <span className="text-[10px] uppercase tracking-[0.1em] text-muted-foreground">Depth</span>
          <span className="font-display text-4xl leading-none tabular-nums text-gauge-secondary">
            {depthDisplay}
            <span className="ml-1 text-xs text-muted-foreground">{depthUnit}</span>
          </span>
        </div>

        <div className="flex min-w-0 flex-col gap-1">
          <span className="truncate text-[10px] uppercase tracking-[0.1em] text-muted-foreground">True Wind</span>
          <div className="flex min-w-0 items-center gap-1">
            <span className="font-display text-4xl leading-none tabular-nums text-gauge-secondary">
              {windSpeedTrueKts !== null ? Math.round(windSpeedTrueKts) : '—'}
              <span className="ml-1 text-xs text-muted-foreground">kts</span>
            </span>
            {windDirectionTrueDeg !== null && (
              <>
                <WindDirectionArrow degrees={windDirectionTrueDeg} />
                {/* Compass point only: degrees truncated to "SE 1…" on the
                    1920x360 wall. The bearing is in the arrow's aria-label. */}
                <span className="truncate text-xs text-muted-foreground">
                  {compassPointFor(windDirectionTrueDeg)}
                </span>
              </>
            )}
          </div>
          <BulletGauge
            value={windSpeedTrueKts}
            min={0}
            max={windMax}
            bandLow={windBand?.min ?? null}
            bandHigh={windBand?.max ?? null}
            markers={windMarkers}
            unit="kt"
          />
        </div>

        <div className="flex min-w-0 flex-col gap-1">
          <span className="text-[10px] uppercase tracking-[0.1em] text-muted-foreground">Temp</span>
          <span className="font-display text-4xl leading-none tabular-nums text-gauge-secondary">
            {tempValue !== null ? tempValue : '—'}
            <span className="ml-1 text-xs text-muted-foreground">{tempUnit}</span>
          </span>
          <BulletGauge
            value={tempValue}
            min={tempMin}
            max={tempMax}
            bandLow={tempBand?.low ?? null}
            bandHigh={tempBand?.high ?? null}
            unit={tempUnit}
          />
        </div>
      </div>

      {/* mt-auto pins the nowcast to the bottom edge when the tile is taller
          than its readings; pt-3 keeps the gap when it is not. */}
      <div data-testid="nowcast" className="mt-auto min-w-0 pt-3">
        {bars.length > 0 && <NowcastStrip bars={bars} />}
        <p className={`line-clamp-2 text-xs text-muted-foreground ${bars.length > 0 ? 'mt-1' : ''}`}>{rainLine}</p>
      </div>
    </Tile>
  )
})

const CONDITIONS_FIELDS = ['depth', 'depthLastUpdateAgeS', 'windSpeedTrueKts', 'windDirectionTrueDeg', 'maxGustTrueKts'] as const

/** Current Conditions: depth and true wind from vessel state; the weather, the forecast and the rain answer from their polls. */
export const LiveCurrentConditionsTile = memo(function LiveCurrentConditionsTile(props: Pick<ComponentProps<typeof CurrentConditionsTile>, 'distanceUnits'>) {
  const { depth, depthLastUpdateAgeS, windSpeedTrueKts, windDirectionTrueDeg, maxGustTrueKts } = useVesselFields(CONDITIONS_FIELDS)
  const { weather } = useWeatherToday(FORECAST_REFRESH_SECONDS)
  const { forecast } = useWeatherForecast(FORECAST_REFRESH_SECONDS)
  const { rain, error: rainError } = useRain()
  return (
    <CurrentConditionsTile
      {...props}
      weather={weather}
      forecast={forecast}
      rain={rain}
      rainError={rainError}
      depth={depth}
      depthLastUpdateAgeS={depthLastUpdateAgeS}
      windSpeedTrueKts={windSpeedTrueKts}
      windDirectionTrueDeg={windDirectionTrueDeg}
      maxTrueWindKts1h={maxGustTrueKts['1h']}
    />
  )
})
