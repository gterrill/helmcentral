import { render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, test, vi } from 'vitest'

import { CurrentConditionsTile, LiveCurrentConditionsTile } from '@/components/current-conditions-tile'
import { LiveRainRadarTile } from '@/components/rain-radar-tile'
import type { Rain } from '@/hooks/use-rain'
import type { WeatherToday } from '@/hooks/use-weather-today'
import type { WeatherForecastDay } from '@/hooks/use-weather-forecast'
import * as rain from './fixtures/rain'
import { installFakeTelemetryStream } from './helpers/fake-telemetry-stream'

// ADR 0230: times are the boat's. The runner is on UTC.
installFakeTelemetryStream({ seeds: { 'vessel-state': { timezone: 'UTC', timezone_source: 'fix' } } })


function weather(overrides: Partial<WeatherToday> = {}): WeatherToday {
  return {
    datetime: '2026-06-14T14:00:00Z',
    temperature_f: 77,
    condition: 'Clear',
    wind_speed_kts: 12,
    wind_gust_kts: 16,
    wind_direction: 'ENE',
    precipitation_pct: 10,
    provider: 'weatherkit',
    cached: false,
    updated_at: '2026-06-14T14:00:00Z',
    ttl_seconds: 900,
    ...overrides,
  }
}

function day(overrides: Partial<WeatherForecastDay> = {}): WeatherForecastDay {
  return {
    dayKey: '2026-06-14',
    date: 'Jun 14',
    dayName: 'Sunday',
    condition: 'Clear',
    high: 82,
    low: 68,
    windSpeed: 12,
    windGust: 18,
    windDirection: 'ENE',
    windSummary: null,
    precipitationSummary: null,
    precipitation: null,
    humidityPct: null,
    visibilityNm: null,
    sunriseTime: null,
    sunsetTime: null,
    moonPhase: null,
    hourlyWind: [],
    hourlyPrecip: [],
    hourlyUV: [],
    hourlyCloud: [],
    windChanges: [],
    ...overrides,
  }
}

const PROPS = {
  depth: 5,
  depthLastUpdateAgeS: 0,
  windSpeedTrueKts: 10,
  windDirectionTrueDeg: null,
  maxTrueWindKts1h: null,
  weather: weather(),
  forecast: [day()],
  distanceUnits: 'metric' as const,
}

const show = (answer: Rain | null, error: string | null = null) =>
  render(<CurrentConditionsTile {...PROPS} rain={answer} rainError={error} />)

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('CurrentConditionsTile', () => {
  test('renders depth, wind and temperature readouts', () => {
    render(<CurrentConditionsTile {...PROPS} depth={12.3} windSpeedTrueKts={14} maxTrueWindKts1h={19} />)

    expect(screen.getByText('12.3')).toBeInTheDocument()
    expect(screen.getByText('14')).toBeInTheDocument()
    expect(screen.getByText('25')).toBeInTheDocument() // 77F -> 25C
  })

  test('pins the rain line to the bottom of the tile', () => {
    render(<CurrentConditionsTile {...PROPS} />)

    // jsdom has no layout, so check the structure that does the pinning: the
    // rain block is the last child of a flex column and takes the spare height
    // above itself.
    const nowcast = screen.getByTestId('nowcast')
    expect(nowcast).toHaveClass('mt-auto')
    expect(nowcast.parentElement).toHaveClass('flex', 'flex-col')
    expect(nowcast.parentElement?.lastElementChild).toBe(nowcast)
  })

  test('converts depth and shows feet units when imperial', () => {
    render(<CurrentConditionsTile {...PROPS} depth={10} distanceUnits="imperial" />)

    // 10m -> 32.8ft
    expect(screen.getByText('32.8')).toBeInTheDocument()
  })

  test('shows structural dashes when depth and wind are null', () => {
    render(
      <CurrentConditionsTile
        {...PROPS} depth={null} depthLastUpdateAgeS={null} windSpeedTrueKts={null}
        weather={weather({ temperature_f: -1 })} forecast={[]}
      />,
    )

    expect(screen.getAllByText('—').length).toBeGreaterThanOrEqual(3)
  })

  test('marks the tile stale when the depth feed has gone quiet', () => {
    render(<CurrentConditionsTile {...PROPS} depth={12} depthLastUpdateAgeS={999} />)

    expect(screen.getByTestId('tile-stale-badge')).toBeInTheDocument()
  })

  test('passes the forecast gust max and the observed 1h true wind max as bullet-gauge markers', () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-06-14T14:00:00Z'))
    render(
      <CurrentConditionsTile
        {...PROPS}
        windSpeedTrueKts={14}
        maxTrueWindKts1h={19}
        forecast={[day({ hourlyWind: [{ label: '2PM', hourOfDay: 14, windSpeed: 12, windGust: 18, windDirection: 'ENE', windDirectionDeg: 70 }] })]}
      />,
    )

    expect(screen.getByLabelText(/fcst gust: 18/i)).toBeInTheDocument()
    expect(screen.getByLabelText(/obs: 19/i)).toBeInTheDocument()
    vi.useRealTimers()
  })

  // The words are the server's, the same as the Rain Radar tile's.
  test('shows the rain answer as one line, headline then detail', () => {
    show(rain.dryShowerNearby)
    // Two lines at most: a narrow tile would cut the chance of rain off the end.
    expect(screen.getByText('Rain 19 nm SE. Clear until 3.40 AM, 60% chance from 4 AM')).toHaveClass('line-clamp-2')
  })

  test('draws no bars without a real nowcast', () => {
    show(rain.raining)
    expect(screen.queryByTestId('nowcast-strip')).not.toBeInTheDocument()
  })

  test('draws bars from the answer\'s bars, with plain tick labels outside the stretched SVG', () => {
    show(rain.nowcastBars)

    const strip = screen.getByTestId('nowcast-strip')
    expect(strip.querySelectorAll('rect')).toHaveLength(2)
    expect(strip.querySelector('text')).toBeNull()
    for (const tick of ['Now', '20m', '40m', '60m']) expect(screen.getByText(tick)).toBeInTheDocument()
    expect(screen.getByText('Rain from 3.25 AM. Light')).toBeInTheDocument()
  })

  test('shades a bar by the level the server gave it, and a dry one faintly', () => {
    const point = (time: string, level: 0 | 1 | 2 | 3) => ({ time, level, chance_pct: 60, mm_per_h: 1 })
    show({
      ...rain.nowcastBars,
      bars: {
        step_minutes: 15,
        points: [
          point('2027-01-02T03:12:00Z', 0), point('2027-01-02T03:27:00Z', 1),
          point('2027-01-02T03:42:00Z', 2), point('2027-01-02T03:57:00Z', 3),
        ],
      },
    })

    const bars = [...screen.getByTestId('nowcast-strip').querySelectorAll('rect')]
    expect(bars.map((bar) => bar.getAttribute('fill'))).toEqual(
      [0.25, 0.45, 0.65, 0.9].map((alpha) => `hsl(var(--chart-precip) / ${alpha})`),
    )
    expect(Number(bars[0].getAttribute('height'))).toBeCloseTo(0.15 * 24)
  })

  test('shows a dash before the first answer, never a fabricated no-rain', () => {
    show(null)
    expect(screen.getByText('—', { selector: 'p' })).toBeInTheDocument()
  })

  test('says why when the rain answer cannot be read, and shows neither the held words nor bars', () => {
    show(rain.nowcastBars, 'HTTP 502')
    expect(screen.getByText('Rain can\'t be read: HTTP 502')).toBeInTheDocument()
    expect(screen.queryByText(/Rain from/)).not.toBeInTheDocument()
    expect(screen.queryByTestId('nowcast-strip')).not.toBeInTheDocument()
  })

  test('says the same words as the Rain Radar tile, from one request', async () => {
    const fetch = vi.fn(async (input: RequestInfo | URL) => ({
      ok: true, status: 200,
      json: async () => String(input).endsWith('/api/rain') ? structuredClone(rain.noCover) : { days: [] },
    }))
    vi.stubGlobal('fetch', fetch)
    render(
      <>
        <LiveRainRadarTile forceDark={false} />
        <LiveCurrentConditionsTile distanceUnits="metric" />
      </>,
    )

    const { headline, detail } = rain.noCover.answer
    await waitFor(() => expect(screen.getByText(`${headline}. ${detail}`)).toBeInTheDocument())
    expect(screen.getByText(headline)).toBeInTheDocument()
    expect(screen.getByText(detail)).toBeInTheDocument()
    expect(fetch.mock.calls.filter(([url]) => String(url).endsWith('/api/rain'))).toHaveLength(1)
  })

  // ADR 0129: the true-wind direction arrow, rendered inline next to the
  // speed readout rather than as a second row (the tile is sized for the
  // wall display's fixed fold and must not grow).
  test('shows a wind direction arrow rotated for the true wind direction, with an accessible label', () => {
    render(<CurrentConditionsTile {...PROPS} windSpeedTrueKts={15} windDirectionTrueDeg={126} />)

    const arrow = screen.getByRole('img', { name: /wind from se, 126° true/i })
    expect(arrow).toBeInTheDocument()
    // Points downwind (weather-map convention): rotated direction + 180.
    expect(arrow).toHaveStyle({ transform: 'rotate(306deg)' })
    expect(screen.getByText('SE')).toBeInTheDocument()
    expect(screen.queryByText(/126°/)).not.toBeInTheDocument()
  })

  test('renders no arrow when the true wind direction is unknown, never a fake 0°', () => {
    render(<CurrentConditionsTile {...PROPS} windSpeedTrueKts={15} />)

    expect(screen.queryByRole('img', { name: /wind from/i })).not.toBeInTheDocument()
  })
})
