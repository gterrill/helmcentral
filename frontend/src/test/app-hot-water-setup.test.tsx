/**
 * App-level coverage for the Hot Water tile's setup dialog (ADR 0309): adding
 * the tile to a boat whose heater isn't set up opens the dialog at once, and
 * adding it to a boat that is set up does not. The harness is the one
 * app-gauge-group-duplicate.test.tsx uses: the real App and useDashboardPages
 * over a fetch that is a tiny in-memory backend.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { landAnchorWatch } from './helpers/anchor-watch-poll'
import { installFakeTelemetryStream } from './helpers/fake-telemetry-stream'

import { App } from '../App'
import type { DashboardPage } from '@/hooks/use-dashboard-pages'
import { setViewportWidth } from './viewport'

vi.mock('@/hooks/use-place-name', () => ({ usePlaceName: () => null }))

vi.mock('@/hooks/use-tide-today', () => ({
  useTideToday: () => ({
    tide: {
      current_tide_height_ft: -1, tide_direction: '—',
      high_tide_time: new Date(0).toISOString(), high_tide_height_ft: -1,
      low_tide_time: new Date(0).toISOString(), low_tide_height_ft: -1,
    },
  }),
}))

vi.mock('@/hooks/use-weather-today', () => ({
  useWeatherToday: () => ({
    weather: {
      temperature_f: -1, condition: '—',
      wind_speed_kts: -1, wind_direction: '—', wind_gust_kts: -1, precipitation_pct: -1,
      provider: '', cached: false, updated_at: '', ttl_seconds: 0,
    },
  }),
}))

vi.mock('@/hooks/use-weather-forecast', () => ({
  useForecastSunTimes: () => ({ sunriseTime: null, sunsetTime: null }),
  useForecastSun: () => ({ sunriseTime: null, sunsetTime: null, moonPhase: null }),
  useWeatherForecast: () => ({ forecast: [], loading: false, error: null, provider: null, refetch: vi.fn() }),
}))

vi.mock('@/hooks/use-wave-forecast', () => ({
  useWaveForecast: () => ({
    days: [], seaTemperatureF: null, provider: null, loading: false, error: null, refetch: vi.fn(),
  }),
}))

vi.mock('@/hooks/use-czone-switches', () => ({
  useCZoneSwitches: () => ({ switches: [], loading: false, pending: {}, toggleSwitch: vi.fn() }),
}))

vi.mock('@/hooks/use-depth-trend', () => ({ useDepthTrend: () => ({ points: [], since: 'window' }) }))

vi.mock('@/hooks/use-app-config', () => ({
  useAppConfig: () => ({
    ui: { distanceUnits: 'metric', autoCloseAnchorWatchOnEngine: true },
    anchor: {
      bowRollerHeightM: 0, chainSizeMm: 10, chainOnboardM: 50,
      hullType: 'power_cat', scopeMethod: 'ratio', windageAreaM2: 10,
      gpsFromBowM: 0, loaM: 0,
    },
    loaded: true,
  }),
  publishAppConfigSettings: vi.fn(),
}))

vi.mock('@/hooks/use-route-activation', () => {
  const result = { status: { state: 'inactive', destination: null } }
  return { useRouteActivation: () => result }
})

vi.mock('@/hooks/use-forecast-warnings', () => ({
  useHasActiveWindBulletin: () => false,
  useForecastWarnings: () => ({ activeWarning: null }),
  findActiveWindBulletin: () => null,
}))

vi.mock('@/hooks/use-server-trails', async () => (await import('./trail-mocks')).trailHooksMock)

vi.mock('@/hooks/use-dark-mode', () => ({
  useDarkMode: () => [false, vi.fn()],
}))

let serverPage: DashboardPage
let heaterState: string
/** When set, a read of /api/hot-water waits for it. */
let statusGate: Promise<void> | null

const setupBody = {
  hot_water_heater: '', heater_name: '', heater_source: '', solar_chargers_to_watch: [],
  on_after_minutes: 5, off_after_minutes: 10, min_off_minutes: 15, morning_time: '07:00', morning_run_minutes: 60,
  floor_percent: 50, manual_run_minutes: 60, shore_gone_seconds: 60, stale_after_minutes: 10,
}

beforeEach(() => {
  setViewportWidth(1440)
  localStorage.clear()
  heaterState = 'not_set_up'
  statusGate = null
  serverPage = { id: 'page-1', name: 'Test Page', widgets: [], created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z' }

  vi.stubGlobal('fetch', vi.fn((url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    if (url === '/api/dashboard-pages' && method === 'GET') return Promise.resolve({ ok: true, json: async () => ({ pages: [serverPage] }) })
    if (url === '/api/auth/mode') return Promise.resolve({ ok: true, json: async () => ({ mode: 'none' }) })
    if (url === '/api/auth/me') return Promise.resolve({ ok: true, json: async () => ({ authenticated: false }) })
    const patchMatch = /^\/api\/dashboard-pages\/([^/]+)$/.exec(url)
    if (patchMatch && method === 'PATCH') {
      serverPage = { ...serverPage, ...JSON.parse(String(init?.body ?? '{}')), updated_at: new Date().toISOString() } as DashboardPage
      return Promise.resolve({ ok: true, json: async () => serverPage })
    }
    if (url === '/api/hot-water') {
      return (statusGate ?? Promise.resolve()).then(() => ({
        ok: true,
        json: async () => ({ state: heaterState, want: false, reason: 'idle', text: 'Off', mode: 'auto', override_until: null, override_minutes: 0, on_shore: false, pending: false, problems: [], events: [] }),
      }))
    }
    if (url === '/api/hot-water/setup') return Promise.resolve({ ok: true, json: async () => setupBody })
    return Promise.resolve({ ok: false, json: async () => ({}) })
  }))
  vi.spyOn(console, 'error').mockImplementation(() => {})
})

installFakeTelemetryStream({ seeds: { 'vessel-state': {} } })
beforeEach(() => { landAnchorWatch() })

async function addHotWaterTile(): Promise<void> {
  await screen.findAllByText('Test Page')
  fireEvent.click(screen.getByRole('button', { name: /enter edit mode/i }))
  fireEvent.click(screen.getByRole('button', { name: /add tile/i }))
  fireEvent.click(await screen.findByRole('menuitem', { name: /^hot water/i }))
}

describe('adding a Hot Water tile', () => {
  it('opens the setup dialog straight away when the heater is not set up', async () => {
    render(<App />)
    await addHotWaterTile()
    expect(await screen.findByText('Set up the hot water heater')).toBeInTheDocument()
    expect(await screen.findByLabelText('Hot water heater switch')).toBeEnabled()
  })

  it('opens nothing when the heater is already set up', async () => {
    heaterState = 'off'
    render(<App />)
    await addHotWaterTile()
    await waitFor(() => expect(serverPage.widgets.some((w) => w.id === 'hot-water')).toBe(true))
    // Give the status read time to land before concluding nothing opened.
    await new Promise((resolve) => setTimeout(resolve, 50))
    expect(screen.queryByText('Set up the hot water heater')).toBeNull()
  })

  it('opens nothing from a late status reply when the tile has been removed meanwhile', async () => {
    let release: () => void = () => {}
    statusGate = new Promise<void>((resolve) => { release = resolve })
    render(<App />)
    await addHotWaterTile()
    fireEvent.click(await screen.findByRole('button', { name: 'Remove Hot Water tile' }))
    await waitFor(() => expect(serverPage.widgets.some((w) => w.id === 'hot-water')).toBe(false))
    release()
    await new Promise((resolve) => setTimeout(resolve, 50))
    expect(screen.queryByText('Set up the hot water heater')).toBeNull()
  })

  it('opens from the tile\'s Set up button too', async () => {
    render(<App />)
    await addHotWaterTile()
    fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByText('Set up the hot water heater')).toBeNull())
    fireEvent.click(await screen.findByRole('button', { name: 'Set up' }))
    expect(await screen.findByText('Set up the hot water heater')).toBeInTheDocument()
  })
})
