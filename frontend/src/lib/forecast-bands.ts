import type { WeatherForecastDay } from '@/hooks/use-weather-forecast'

/**
 * The band covers the next 24 hours starting at `nowHour` on
 * `forecastDays[0]`: hours [nowHour, 23] of day 0, then hours [0, nowHour-1]
 * of day 1 (if present) to make up the remaining hours. `forecastDays[1]`
 * missing just means the window is whatever day 0 has.
 */
export function next24hWindBand(
  forecastDays: WeatherForecastDay[],
  nowHour: number,
): { min: number; max: number; gustMax: number } | null {
  const points = [
    ...(forecastDays[0]?.hourlyWind.filter((p) => p.hourOfDay >= nowHour) ?? []),
    ...(forecastDays[1]?.hourlyWind.filter((p) => p.hourOfDay < nowHour) ?? []),
  ]

  const speeds = points.filter((p) => p.windSpeed >= 0).map((p) => p.windSpeed)
  const gusts = points.filter((p) => p.windGust >= 0).map((p) => p.windGust)

  // A dead feed must not read as calm: no usable points at all means null,
  // never a fabricated zero band.
  if (speeds.length === 0) return null

  const max = Math.max(...speeds)
  return {
    min: Math.min(...speeds),
    max,
    // If every hour in the window is missing gust data specifically (speed
    // present, gust absent), fall back to the sustained-speed max rather
    // than 0 - gust can never read below sustained speed, so 0 here would
    // read as a fabricated dead calm rather than "gust unknown".
    gustMax: gusts.length > 0 ? Math.max(...gusts) : max,
  }
}

export function todayTempBand(day: WeatherForecastDay | undefined): { low: number; high: number } | null {
  if (!day) return null
  if (day.low === -1 || day.high === -1) return null
  return { low: day.low, high: day.high }
}
