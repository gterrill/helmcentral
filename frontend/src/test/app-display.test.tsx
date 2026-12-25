/**
 * Mounts <App> at /display/<slug> and at / to cover wall displays end to end
 * (ADR 0110, superseding ADR 0089). Preamble copied from
 * app-deep-link.test.tsx (same App tree, same reasons for each hook mock),
 * plus the hoisted-state mocks this suite needs that the deep-link tests
 * don't: use-telemetry-stream (to force "reconnecting" for the signal pill),
 * use-alarms (to force an active alarm for the alarm pill), and use-displays
 * (to control which wall displays exist without a real /api/displays fetch).
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { landAnchorWatch } from './helpers/anchor-watch-poll'
import { act, render, screen, fireEvent, waitFor, within } from '@testing-library/react'
import { App } from '../App'
import { installFakeTelemetryStream } from './helpers/fake-telemetry-stream'
import type { DashboardPage } from '@/hooks/use-dashboard-pages'
import type { DashboardLayoutItem } from '@/lib/dashboard-widgets'
import type { ActiveAlarm } from '@/hooks/use-alarms'
import { DEFAULT_DWELL_SECONDS } from '@/lib/displays'
import type { LampStripWidgetConfig } from '@/lib/dashboard-widgets'
import type { Display } from '@/lib/displays'
import { registerMateWatch, removeMateWatch } from '@/lib/mate-watch-store'
import { PIN_NOT_ENTERED, withSecurityPin } from '@/lib/security-pin'
import { ApiError } from '@/lib/api-query'
import type { SecurityStatus } from '@/hooks/use-alarms'

// A configured ribbon (ADR 0082), so "does it render" tests below are
// actually exercising something: the ribbon is normally null in this test
// file's default fetch stub, which would make its absence at /display/<slug>
// trivially true rather than a real assertion.
const RIBBON: LampStripWidgetConfig = {
  title: 'Status',
  lamps: [{ path: 'electrical.generator.state', label: 'GEN' }],
  showCheck: false,
}

// What App tells the update watcher, and the build it reports having loaded.
const versionWatch = vi.hoisted(() => ({
  latest: null as null | { unattended?: () => boolean },
  current: null as null | { version: string; revision: string },
}))
vi.mock('@/hooks/use-version-reload', () => ({
  useVersionReload: (options: { unattended?: () => boolean }) => {
    versionWatch.latest = options
    return { current: versionWatch.current, available: null, chunkFailure: null, readError: null, reportChunkFailure: () => {}, clearChunkFailure: () => {}, retryHeldReload: () => {} }
  },
}))

vi.mock('@/hooks/use-dashboard-ribbon', () => ({
  useDashboardRibbon: () => ({ ribbon: RIBBON, loading: false, error: null, saveRibbon: vi.fn() }),
}))

vi.mock('@/hooks/use-auth', () => ({
  refreshAuthState: vi.fn().mockResolvedValue({ mode: 'none', user: null }),
  useAuth: () => ({
    mode: 'none' as const,
    user: null,
    role: null,
    loading: false,
    error: null,
    login: vi.fn(),
    logout: vi.fn(),
  }),
}))

beforeEach(() => {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => (
    typeof url === 'string' && url.endsWith('/api/health')
      ? { ok: true, json: async () => ({ status: 'ok', version: 'v0.17.0', revision: 'deadbeef' }) }
      : { ok: false, json: async () => ({}) }
  )))
})

// The stream carries the boat's state. Its navigation state picks the wall's
// pages and is set per test; a reader mounting opens the connection, which the
// seed makes live.
const stream = installFakeTelemetryStream()
beforeEach(() => { stream.seed('vessel-state', {}) })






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
      temperature_f: -1, condition: '—', high_temp_f: -1, low_temp_f: -1,
      wind_speed_kts: -1, wind_direction: '—', wind_gust_kts: -1, precipitation_pct: -1,
    },
  }),
}))

vi.mock('@/hooks/use-weather-forecast', () => ({
  useForecastSunTimes: () => ({ sunriseTime: null, sunsetTime: null }),
  useForecastSun: () => ({ sunriseTime: null, sunsetTime: null, moonPhase: null }),
  useWeatherForecast: () => ({
    forecast: [{
      date: 'Jul 9',
      dayName: 'Thursday',
      condition: 'Clear',
      high: 76,
      low: 62,
      windSpeed: 10,
      windGust: 14,
      windDirection: 'NE',
      windSummary: null,
      waveSummary: null,
      precipitationSummary: null,
      precipitation: 5,
      humidityPct: 58,
      visibilityNm: 9.5,
      sunriseTime: null,
      sunsetTime: null,
      moonPhase: null,
      hourlyWind: [],
      hourlyWave: [],
      hourlyPrecip: [],
      hourlyUV: [],
      hourlyCloud: [],
    }],
    loading: false,
    error: null,
    refetch: vi.fn(),
  }),
}))

vi.mock('@/hooks/use-tide-settings', () => ({
  useTideSettings: () => ({
    tideProvider: 'bom',
    tideStationId: 'station-1',
    tideStationName: 'Test Harbor',
    loading: false,
    saving: false,
    error: null,
    refetch: vi.fn(),
    saveStation: vi.fn(),
  }),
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

// Mutable so each test can set the page list it needs before rendering.
const { mockPagesState, mockCreatePage, mockUpdatePage } = vi.hoisted(() => ({
  mockPagesState: {
    pages: [] as DashboardPage[],
    loading: false,
    error: null as string | null,
  },
  mockCreatePage: vi.fn(),
  mockUpdatePage: vi.fn(async (id: string, patch: Partial<DashboardPage>) => ({ id, ...patch }) as DashboardPage),
}))

vi.mock('@/hooks/use-dashboard-pages', () => ({
  useDashboardPages: () => ({
    pages: mockPagesState.pages,
    loading: mockPagesState.loading,
    error: mockPagesState.error,
    refetch: vi.fn(),
    createPage: mockCreatePage,
    updatePage: mockUpdatePage,
    deletePage: vi.fn(),
    reorderPages: vi.fn(),
    reordering: false,
  }),
}))

// Mutable the same way mockPagesState is - ADR 0110's own wall-display
// record, fetched by App.tsx via useDisplays() rather than pages.
const { mockDisplaysState, mockUpdateDisplay } = vi.hoisted(() => ({
  mockDisplaysState: {
    displays: [] as Display[],
    loading: false,
  },
  mockUpdateDisplay: vi.fn(),
}))

vi.mock('@/hooks/use-displays', () => ({
  useDisplays: () => ({
    displays: mockDisplaysState.displays,
    loading: mockDisplaysState.loading,
    error: null,
    refetch: vi.fn(),
    createDisplay: vi.fn(),
    updateDisplay: mockUpdateDisplay,
    deleteDisplay: vi.fn(),
  }),
}))

// This suite's own addition too: an active alarm forced per test, rather
// than the real hook's permanently-empty result under the EventSource stub.
const { mockAlarmsState } = vi.hoisted(() => ({
  mockAlarmsState: { alarms: [] as ActiveAlarm[] },
}))
const { mockSecurityState } = vi.hoisted(() => ({
  mockSecurityState: { status: null as SecurityStatus | null },
}))

vi.mock('@/hooks/use-alarms', () => ({
  isSecurityAlarm: () => false,
  useSecurityStatus: () => mockSecurityState.status,
  // The shell holds the store; the surfaces read it through these (ADR 0215).
  useAlarmListComparedOn: () => mockAlarmsState.alarms,
  sameShownAlarm: () => true,
  sameLampAlarm: () => true,
  samePillAlarm: () => true,
  useKnownAlarmList: () => mockAlarmsState.alarms,
  useWorstAlarmState: () => 'normal',
  useAisCollisionAlarms: () => new Map(),
  useAnchorDragAlarm: () => null,
  acknowledgeAlarm: vi.fn(),
  silenceAlarm: vi.fn(),
  collisionAlarmStatesByVessel: () => new Map(),
  findAnchorDragAlarm: () => null,
  // display-status-badge.tsx now ranks its pill's alarms through
  // severity.ts's worstZoneState (ADR 0116), which reads this constant
  // straight off the real module rather than through the mocked hook above.
  ALARM_STATES: ['normal', 'alert', 'warn', 'alarm', 'emergency'],
}))

vi.mock('@/hooks/use-route-activation', () => {
  // One object, so a re-render does not look like a new route status.
  const result = { status: { state: 'inactive', destination: null } }
  return { useRouteActivation: () => result }
})

vi.mock('@/hooks/use-forecast-warnings', () => ({
  useHasActiveWindBulletin: () => false,
  useForecastWarnings: () => ({ activeWarning: null }),
  findActiveWindBulletin: () => null,
}))

vi.mock('@/hooks/use-server-trails', async () => (await import('./trail-mocks')).trailHooksMock)

// Stored preference is always light in this suite. Hoisted so the dark-theme
// override tests below can assert the real underlying preference is never
// touched by the wall override — a plain inline vi.fn() couldn't be
// inspected after the fact.
const { mockToggleDarkMode } = vi.hoisted(() => ({ mockToggleDarkMode: vi.fn() }))

// Pretend every wall display was opened from a Home Screen icon over HTTPS,
// so the dashboard's own Home Screen wake lock would fire if it were not
// gated off for displays. The hook itself stays real.
vi.mock('@/hooks/use-screen-wake-lock', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/use-screen-wake-lock')>()),
  runningFromHomeScreen: () => true,
  servedOverHttps: () => true,
}))

vi.mock('@/hooks/use-dark-mode', () => ({
  useDarkMode: () => [false, mockToggleDarkMode],
}))

// A minimal stand-in for the map-bearing tile the dark-theme override has to
// reach (ADR 0089 phase 2): the real LiveAnchorWatchTile pulls in the map's own
// STYLE_DARK/STYLE_LIGHT switch, which is exactly the consumer a light
// basemap bug would show up in. Mocked down to just the one prop this suite
// cares about, the same pattern anchor-imagery-toggle.test.tsx uses for
// AnchorWatchMap. Doubles as a marker for "did the wall show the OTHER
// display's page" in the cross-display leakage test below.
vi.mock('@/components/poi-map-tile', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/components/poi-map-tile')>()),
  LivePoiMapTile: (props: { forceDark?: boolean; config: { title: string } }) => (
    <div data-testid={`poi-force-dark-${props.config.title}`}>{String(props.forceDark)}</div>
  ),
}))

const { anchorTileMounts } = vi.hoisted(() => ({ anchorTileMounts: { count: 0 } }))
vi.mock('@/components/anchor-watch-tile', async (importOriginal) => {
  const { useEffect } = await import('react')
  return {
    ...(await importOriginal<typeof import('@/components/anchor-watch-tile')>()),
    LiveAnchorWatchTile: (props: { isDarkTheme?: boolean }) => {
      // Counts real mounts, so a test can tell a tile that stayed up from one rebuilt each lap.
      useEffect(() => { anchorTileMounts.count += 1 }, [])
      return <div data-testid="display-anchor-watch-isdark">{String(props.isDarkTheme)}</div>
    },
  }
})

beforeEach(() => {
  mockCreatePage.mockReset()
  mockCreatePage.mockResolvedValue(null)
  mockUpdatePage.mockClear()
})

// ── fixtures ──────────────────────────────────────────────────────────────────

const DEPTH_TIDE_WIDGET: DashboardLayoutItem = { id: 'depth-tide', x: 0, y: 0, w: 4, h: 7 }
const WIND_WIDGET: DashboardLayoutItem = { id: 'wind', x: 0, y: 0, w: 4, h: 8 }
const ANCHOR_WATCH_WIDGET: DashboardLayoutItem = { id: 'anchor-watch', x: 0, y: 0, w: 4, h: 7 }

const FLYBRIDGE: Display = {
  id: 'd1', name: 'Flybridge', slug: 'flybridge',
  width: 1920, height: 360, scale: 1, rotate: 0,
  pixel_shift: false, wake_lock: false, created_at: '', updated_at: '',
}
const SALOON: Display = {
  id: 'd2', name: 'Saloon TV', slug: 'saloon-tv',
  width: 1280, height: 720, scale: 1.5, rotate: 0,
  pixel_shift: true, wake_lock: true, created_at: '', updated_at: '',
}

function page(id: string, name: string, widgets: DashboardLayoutItem[], overrides: Partial<DashboardPage> = {}): DashboardPage {
  return { id, name, widgets, created_at: '', updated_at: '', ...overrides }
}

function alarm(overrides: Partial<ActiveAlarm> = {}): ActiveAlarm {
  return {
    rule_id: 'r1', label: 'depth', path: 'environment.depth.belowTransducer', phase: 'active', state: 'alarm',
    value: 1, message: 'shallow', silenced: false, can_silence: true, can_acknowledge: true,
    ...overrides,
  }
}

// ── tests ─────────────────────────────────────────────────────────────────────

// The first GET /api/anchor-watch has answered: no watch is set.
beforeEach(() => { landAnchorWatch() })

describe('App at /display/<slug>', () => {
  beforeEach(() => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    globalThis.localStorage?.clear()
    mockAlarmsState.alarms = []
    mockDisplaysState.displays = [FLYBRIDGE]
    mockDisplaysState.loading = false
    mockPagesState.pages = [
      page('p1', 'Cluster preview', [DEPTH_TIDE_WIDGET], { display_id: 'd1', dwell_seconds: 30 }),
      page('p2', 'Other page', [WIND_WIDGET]),
    ]
    mockPagesState.loading = false
    mockPagesState.error = null
  })

  it('keeps showing the loaded pages, with a refresh line, when the page list fails to refresh', () => {
    mockPagesState.error = 'HTTP 502'
    window.history.replaceState({}, '', '/display/flybridge')
    render(<App />)

    expect(screen.getByText('Depth & Tide')).toBeInTheDocument()
    const note = screen.getByTestId('refresh-failed-overlay')
    expect(note).toHaveTextContent("Couldn't refresh: HTTP 502")
    // An overlay, not part of the grid's flow: the wall's fit is computed for
    // the grid alone and a blip must not shift or clip it.
    expect(note).toHaveClass('fixed', 'pointer-events-none')
    expect(screen.getByTestId('display-shell-outer').contains(note)).toBe(true)
    expect(screen.queryByText(/Could not load dashboard pages/)).not.toBeInTheDocument()
  })

  it('shows the full failure only when the wall has no pages to show', () => {
    mockPagesState.error = 'HTTP 502'
    mockPagesState.pages = []
    window.history.replaceState({}, '', '/display/flybridge')
    render(<App />)

    expect(screen.getByText(/Could not load dashboard pages/)).toBeInTheDocument()
  })

  it('renders the fullscreen wall root with no sidebar or banners, showing the first assigned page', () => {
    window.history.replaceState({}, '', '/display/flybridge')
    render(<App />)

    expect(screen.getByTestId('display-shell-outer')).toBeInTheDocument()
    expect(screen.getByText('Depth & Tide')).toBeInTheDocument()
    expect(screen.queryByText('Dashboard')).not.toBeInTheDocument() // sidebar nav item
    expect(screen.queryByText(/Server connection unavailable/)).not.toBeInTheDocument()
  })

  it('is unattended: it reloads by itself when an update is found', () => {
    window.history.replaceState({}, '', '/display/flybridge')
    render(<App />)

    expect(versionWatch.latest?.unattended?.()).toBe(true)
  })

  it('shows a brief non-interactive notice inside the display when the version changed since it last loaded', () => {
    globalThis.localStorage?.setItem('helmcentral.lastSeenVersion', 'v0.44.0')
    versionWatch.current = { version: 'v0.45.0', revision: 'abc' }
    try {
      window.history.replaceState({}, '', '/display/flybridge')
      render(<App />)

      const notice = screen.getByTestId('display-updated-notice')
      expect(notice).toHaveTextContent('Updated to v0.45.0')
      expect(notice).toHaveClass('pointer-events-none')
      expect(screen.getByTestId('display-shell-overlay').contains(notice)).toBe(true)
    } finally {
      versionWatch.current = null
      globalThis.localStorage?.clear()
    }
  })

  it("leaves the screen to sleep when the display's own wake lock is off, even from a Home Screen icon", () => {
    const request = vi.fn().mockResolvedValue({ release: vi.fn().mockResolvedValue(undefined) })
    Object.defineProperty(navigator, 'wakeLock', { value: { request }, configurable: true })
    try {
      window.history.replaceState({}, '', '/display/flybridge')
      render(<App />)

      expect(screen.getByTestId('display-shell-outer')).toBeInTheDocument()
      expect(request).not.toHaveBeenCalled()
    } finally {
      // @ts-expect-error - test-only cleanup of a property we defined ourselves
      delete navigator.wakeLock
    }
  })

  it("rotates the outer box under the display's own rotate field", () => {
    mockDisplaysState.displays = [{ ...FLYBRIDGE, rotate: 180 }]
    window.history.replaceState({}, '', '/display/flybridge')
    render(<App />)

    const outer = screen.getByTestId('display-shell-outer')
    expect(outer).toHaveAttribute('data-rotate', '180')
    expect(outer.style.transform).toBe('rotate(180deg)')
  })

  it('pins the named page via ?page=, even one not assigned to any display', () => {
    window.history.replaceState({}, '', '/display/flybridge?page=p2')
    render(<App />)

    expect(screen.getByTestId('display-shell-outer')).toBeInTheDocument()
    expect(screen.getByText('Wind')).toBeInTheDocument()
  })

  it('shows the signal pill while telemetry is reconnecting', () => {
    window.history.replaceState({}, '', '/display/flybridge')
    render(<App />)
    stream.error()

    expect(screen.getByTestId('display-signal-pill')).toHaveTextContent('Reconnecting')
  })

  it('shows the alarm pill while an alarm is active', () => {
    mockAlarmsState.alarms = [alarm()]
    window.history.replaceState({}, '', '/display/flybridge')
    render(<App />)

    expect(screen.getByTestId('display-alarm-pill')).toHaveTextContent('1 alarm')
  })

  it('does not render the pinned indicator ribbon, even when one is configured', () => {
    window.history.replaceState({}, '', '/display/flybridge')
    render(<App />)

    expect(screen.queryByTestId('dashboard-ribbon')).not.toBeInTheDocument()
  })

  it('forces the dark theme regardless of the stored (light) preference, without persisting it', () => {
    mockPagesState.pages = [
      page('p1', 'Cluster preview', [DEPTH_TIDE_WIDGET, ANCHOR_WATCH_WIDGET], { display_id: 'd1', dwell_seconds: 30 }),
    ]
    window.history.replaceState({}, '', '/display/flybridge')
    render(<App />)

    expect(document.documentElement.classList.contains('dark')).toBe(true)
    expect(screen.getByTestId('display-anchor-watch-isdark')).toHaveTextContent('true')
    expect(mockToggleDarkMode).not.toHaveBeenCalled()
    expect(globalThis.localStorage?.getItem('ui.darkMode')).toBeNull()
  })

  // mate-answer-toast plan: the wall display never opens a background
  // GET .../run stream for a watched conversation, even one already
  // registered in the (per-tab, in-memory) watch store - the answer watcher
  // is App.tsx's `enabled: !isDisplay` gate on useMateAnswerWatcher. In real
  // use, a wall tab could never have registered anything itself (no Mate UI
  // is reachable from /display/<slug> at all), but this pins the gate down
  // directly rather than relying on that indirect guarantee.
  it('never opens a background answer-watch stream for the wall display', async () => {
    registerMateWatch('c1', Date.now())
    try {
      const fetchMock = vi.fn(async (url: string) => (
        typeof url === 'string' && url.endsWith('/api/health')
          ? { ok: true, json: async () => ({ status: 'ok', version: 'v0.17.0', revision: 'deadbeef' }) }
          : { ok: false, json: async () => ({}) }
      ))
      vi.stubGlobal('fetch', fetchMock)

      window.history.replaceState({}, '', '/display/flybridge')
      render(<App />)

      await waitFor(() => expect(screen.getByTestId('display-shell-outer')).toBeInTheDocument())
      expect(fetchMock.mock.calls.some(([url]) => String(url).includes('/run'))).toBe(false)
    } finally {
      removeMateWatch('c1')
    }
  })

  // The shell reads the navigation state from the vessel-state store for this
  // and nothing else (ADR 0215).
  it('shows only the pages whose condition matches the navigation state', () => {
    stream.seed('vessel-state', { status: 'motoring' })
    mockPagesState.pages = [
      page('p1', 'At anchor', [DEPTH_TIDE_WIDGET], { display_id: 'd1', dwell_seconds: 30, show_when: 'anchored' }),
      page('p2', 'Under way', [WIND_WIDGET], { display_id: 'd1', dwell_seconds: 30, show_when: 'motoring' }),
    ]
    window.history.replaceState({}, '', '/display/flybridge')
    render(<App />)

    expect(screen.getByText('Wind')).toBeInTheDocument()
    expect(screen.queryByText('Depth & Tide')).not.toBeInTheDocument()
  })

  it('cycles only the resolved display\'s own pages: a page assigned to another display never shows', async () => {
    mockDisplaysState.displays = [FLYBRIDGE, SALOON]
    mockPagesState.pages = [
      page('p1', 'Engines', [DEPTH_TIDE_WIDGET], { display_id: 'd1', dwell_seconds: 30 }),
      page('p2', 'Anchor', [WIND_WIDGET], { display_id: 'd1', dwell_seconds: 30 }),
      page('p3', 'Saloon Page', [ANCHOR_WATCH_WIDGET], { display_id: 'd2', dwell_seconds: 30 }),
    ]
    window.history.replaceState({}, '', '/display/flybridge')
    render(<App />)

    expect(screen.getByTestId('display-shell-outer')).toBeInTheDocument()
    expect(screen.getByText('Depth & Tide')).toBeInTheDocument()
    expect(screen.queryByTestId('display-anchor-watch-isdark')).not.toBeInTheDocument()

    fireEvent.keyDown(window, { key: 'ArrowRight' })
    expect(screen.getByText('Wind')).toBeInTheDocument()
    expect(screen.queryByTestId('display-anchor-watch-isdark')).not.toBeInTheDocument()

    // Wraps back to the first page (a step landing on index 0 refetches
    // first - use-display-rotation.ts's stepWrap - so this settles async).
    // Still never the other display's page.
    fireEvent.keyDown(window, { key: 'ArrowRight' })
    await waitFor(() => expect(screen.getByText('Depth & Tide')).toBeInTheDocument())
    expect(screen.queryByTestId('display-anchor-watch-isdark')).not.toBeInTheDocument()
  })
})

describe('App at /display/<slug> keeps every page of the feed mounted', () => {
  beforeEach(() => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    globalThis.localStorage?.clear()
    mockAlarmsState.alarms = []
    mockDisplaysState.displays = [FLYBRIDGE]
    mockDisplaysState.loading = false
    mockPagesState.pages = [
      page('p1', 'Engines', [DEPTH_TIDE_WIDGET], { display_id: 'd1', dwell_seconds: 30 }),
      page('p2', 'Nearby', [ANCHOR_WATCH_WIDGET], { display_id: 'd1', dwell_seconds: 30 }),
    ]
    mockPagesState.loading = false
    mockPagesState.error = null
    anchorTileMounts.count = 0
  })

  const pageOf = (el: HTMLElement) => el.closest('[data-wall-page]') as HTMLElement

  it('mounts a tile once and keeps the same node across laps', async () => {
    window.history.replaceState({}, '', '/display/flybridge')
    render(<App />)

    const tile = screen.getByTestId('display-anchor-watch-isdark')
    expect(anchorTileMounts.count).toBe(1)

    fireEvent.keyDown(window, { key: 'ArrowRight' })
    fireEvent.keyDown(window, { key: 'ArrowRight' })
    await waitFor(() => expect(pageOf(screen.getByText('Depth & Tide')).hasAttribute('inert')).toBe(false))

    expect(anchorTileMounts.count).toBe(1)
    expect(screen.getByTestId('display-anchor-watch-isdark')).toBe(tile)
  })

  it("gives a resting page's tile its own page's skin, not the showing page's", () => {
    const poi = (title: string): DashboardLayoutItem => ({
      id: `poi-map:${title}`, x: 0, y: 0, w: 6, h: 8,
      poiMap: { title, categories: [], layout: 'map' },
    } as unknown as DashboardLayoutItem)
    mockPagesState.pages = [
      page('p1', 'Plain', [poi('plain')], { display_id: 'd1', dwell_seconds: 30 }),
      page('p2', 'Dark', [poi('dark')], { display_id: 'd1', dwell_seconds: 30, skin: 'instrument' }),
    ]
    window.history.replaceState({}, '', '/display/flybridge')
    render(<App />)

    expect(screen.getByTestId('poi-force-dark-plain')).toHaveTextContent('false')
    expect(screen.getByTestId('poi-force-dark-dark')).toHaveTextContent('true')
    fireEvent.keyDown(window, { key: 'ArrowRight' })
    expect(screen.getByTestId('poi-force-dark-plain')).toHaveTextContent('false')
    expect(screen.getByTestId('poi-force-dark-dark')).toHaveTextContent('true')
  })

  it('hides and inerts the pages that are not showing, and none other', () => {
    window.history.replaceState({}, '', '/display/flybridge')
    render(<App />)

    const showing = pageOf(screen.getByText('Depth & Tide'))
    const resting = pageOf(screen.getByTestId('display-anchor-watch-isdark'))
    expect(showing).not.toHaveAttribute('inert')
    expect(showing).not.toHaveAttribute('aria-hidden')
    expect(resting).toHaveAttribute('inert')
    expect(resting).toHaveAttribute('aria-hidden', 'true')
    expect(resting).toHaveClass('invisible', 'absolute')

    fireEvent.keyDown(window, { key: 'ArrowRight' })
    expect(resting).not.toHaveAttribute('inert')
    expect(showing).toHaveAttribute('inert')
  })

  it('drops a page from the DOM when it leaves the feed', () => {
    stream.seed('vessel-state', { status: 'anchored' })
    mockPagesState.pages = [
      page('p1', 'Engines', [DEPTH_TIDE_WIDGET], { display_id: 'd1', dwell_seconds: 30 }),
      page('p2', 'Nearby', [ANCHOR_WATCH_WIDGET], { display_id: 'd1', dwell_seconds: 30, show_when: 'anchored' }),
    ]
    window.history.replaceState({}, '', '/display/flybridge')
    render(<App />)
    expect(screen.getByTestId('display-anchor-watch-isdark')).toBeInTheDocument()

    // The store drives the shell on its own: no re-render of the App, no key press.
    stream.emit('vessel-state', { status: 'motoring' })
    expect(screen.queryByTestId('display-anchor-watch-isdark')).not.toBeInTheDocument()
  })

  it('still draws the board, empty, when ?page= names a page and the wall has none', () => {
    mockPagesState.pages = []
    window.history.replaceState({}, '', '/display/flybridge?page=gone')
    render(<App />)
    const inner = screen.getByTestId('display-shell-inner')
    expect(inner.querySelector('[data-wall-page]')).toBeNull()
    expect(inner.querySelector('.flex.flex-col.gap-4.bg-background')).not.toBeNull()
  })

  it('shows a page, not a black screen, when ?page= names a page that does not exist', () => {
    window.history.replaceState({}, '', '/display/flybridge?page=gone')
    render(<App />)
    const pagesInDom = Array.from(document.querySelectorAll('[data-wall-page]'))
    expect(pagesInDom.some((el) => !el.hasAttribute('inert'))).toBe(true)
  })

  it('says so when the display has no pages in its feed', () => {
    mockPagesState.pages = []
    window.history.replaceState({}, '', '/display/flybridge')
    render(<App />)
    expect(screen.getByText(/No pages are assigned to Flybridge/)).toBeInTheDocument()
  })

  it('pins one page with ?page= and mounts only that one', () => {
    window.history.replaceState({}, '', '/display/flybridge?page=p1')
    render(<App />)
    expect(screen.getByText('Depth & Tide')).toBeInTheDocument()
    expect(screen.queryByTestId('display-anchor-watch-isdark')).not.toBeInTheDocument()
  })
})

describe('App at /display (diagnostic states)', () => {
  beforeEach(() => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    globalThis.localStorage?.clear()
    mockAlarmsState.alarms = []
    mockPagesState.pages = []
    mockPagesState.loading = false
    mockDisplaysState.displays = [FLYBRIDGE, SALOON]
    mockDisplaysState.loading = false
  })

  it('shows a quiet loading state while the displays list is still loading, not a feed', () => {
    mockDisplaysState.loading = true
    window.history.replaceState({}, '', '/display/flybridge')
    render(<App />)

    expect(screen.queryByTestId('display-shell-outer')).not.toBeInTheDocument()
    expect(screen.getByText(/loading/i)).toBeInTheDocument()
  })

  it('shows a diagnostic naming every configured display and its URL for a bare /display, never falling back to one of them', () => {
    window.history.replaceState({}, '', '/display')
    render(<App />)

    expect(screen.queryByTestId('display-shell-outer')).not.toBeInTheDocument()
    expect(screen.getByText(/flybridge/i)).toBeInTheDocument()
    expect(screen.getByText(/\/display\/flybridge/)).toBeInTheDocument()
    expect(screen.getByText(/saloon tv/i)).toBeInTheDocument()
    expect(screen.getByText(/\/display\/saloon-tv/)).toBeInTheDocument()
  })

  it('shows the same diagnostic, not a feed, for an unknown slug', () => {
    window.history.replaceState({}, '', '/display/nope')
    render(<App />)

    expect(screen.queryByTestId('display-shell-outer')).not.toBeInTheDocument()
    expect(screen.getByText(/no display is configured at "nope"/i)).toBeInTheDocument()
    expect(screen.getByText(/flybridge/i)).toBeInTheDocument()
  })
})

describe('App at / (dashboard authoring)', () => {
  beforeEach(() => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    globalThis.localStorage?.clear()
    mockAlarmsState.alarms = []
    mockDisplaysState.displays = [FLYBRIDGE]
    mockDisplaysState.loading = false
    mockPagesState.pages = [
      page('p1', 'Wall Engines', [DEPTH_TIDE_WIDGET], { display_id: 'd1', dwell_seconds: 30 }),
      page('p2', 'Other page', [WIND_WIDGET]),
    ]
    mockPagesState.loading = false
  })

  it('keeps the page list and the dashboard, with a refresh line, when the page list fails to refresh', () => {
    mockPagesState.error = 'HTTP 502'
    window.history.replaceState({}, '', '/')
    render(<App />)

    expect(screen.getByRole('button', { name: 'Other page' })).toBeInTheDocument()
    expect(screen.getByLabelText('Switch dashboard page')).toBeInTheDocument()
    const note = screen.getByTestId('refresh-failed-overlay')
    expect(note).toHaveTextContent("Couldn't refresh: HTTP 502")
    // A corner pill outside the grid's flow, so a blip never shifts the tiles.
    expect(note).toHaveClass('fixed')
    expect(within(note).getByRole('button', { name: 'Retry' })).toBeInTheDocument()
    mockPagesState.error = null
  })

  it('shows the full error with Retry on the dashboard when the page list failed and there are no pages', () => {
    mockPagesState.error = 'HTTP 502'
    mockPagesState.pages = []
    window.history.replaceState({}, '', '/')
    render(<App />)

    expect(screen.getByRole('alert')).toHaveTextContent('HTTP 502')
    expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument()
    mockPagesState.error = null
  })

  it('reaches the wall displays index from one sidebar item, listing every display and its address', () => {
    window.history.replaceState({}, '', '/')
    render(<App />)

    fireEvent.click(screen.getByRole('button', { name: 'Wall displays' }))

    expect(screen.getByRole('button', { name: 'Flybridge' })).toBeInTheDocument()
    expect(screen.getByText('/display/flybridge')).toBeInTheDocument()
    // The preview opens the wall itself, which is a separate unattended
    // screen rather than somewhere this session navigates to and back from.
    const preview = screen.getByRole('link', { name: /preview flybridge/i })
    expect(preview).toHaveAttribute('href', '/display/flybridge?preview=1')
    expect(preview).toHaveAttribute('target', '_blank')
  })

  it('keeps a page assigned to a display out of the Dashboard sub-list, and lists it in that display\'s editor', () => {
    window.history.replaceState({}, '', '/')
    render(<App />)

    expect(screen.getByRole('button', { name: 'Other page' })).toBeInTheDocument()
    // Absent from the sidebar entirely: it belongs to a screen now.
    expect(screen.queryByText(/wall engines/i)).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Wall displays' }))
    fireEvent.click(screen.getByRole('button', { name: 'Flybridge' }))
    expect(screen.getByText(/wall engines/i)).toBeInTheDocument()
  })

  // App.tsx:674/716 used to compute `pages[0]?.id` directly - a wall page at
  // position 0 (server order) opened directly on '/', the opposite of
  // moving wall pages out of the Dashboard list. firstDashboardPageId must
  // skip it.
  it("skips a page assigned to a display when resolving the first page for '/'", () => {
    window.history.replaceState({}, '', '/')
    render(<App />)

    expect(screen.getByText('Wind')).toBeInTheDocument()
    expect(screen.queryByText('Depth & Tide')).not.toBeInTheDocument()
  })

  it('shows the fold guide in edit mode on a page assigned to a display with a measured canvas, not on an unassigned one', () => {
    // A wall page has left the sidebar but is still an ordinary dashboard
    // page at its own URL, which is how the editor's page name reaches it.
    window.history.replaceState({}, '', '/dashboard/p1')
    render(<App />)

    fireEvent.click(screen.getByLabelText('Enter edit mode'))
    expect(screen.getByTestId('display-fold')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Other page' }))
    expect(screen.queryByTestId('display-fold')).not.toBeInTheDocument()
  })

  it('stays on the stored (light) preference outside the display route', () => {
    mockPagesState.pages = [
      page('p1', 'Cluster preview', [DEPTH_TIDE_WIDGET, ANCHOR_WATCH_WIDGET]),
    ]
    window.history.replaceState({}, '', '/')
    render(<App />)

    expect(document.documentElement.classList.contains('dark')).toBe(false)
    expect(screen.getByTestId('display-anchor-watch-isdark')).toHaveTextContent('false')
  })

  it('renders the pinned indicator ribbon outside the display route', () => {
    window.history.replaceState({}, '', '/')
    render(<App />)

    expect(screen.getByTestId('dashboard-ribbon')).toBeInTheDocument()
  })

  it('duplicating a page onto a display copies its widgets/skin/dwell/condition, sets display_id, and drops the hero', async () => {
    mockPagesState.pages = [
      page('p1', 'Wall Engines', [DEPTH_TIDE_WIDGET], { display_id: 'd1', dwell_seconds: 30, hero: 'depth-tide', skin: 'instrument' }),
      page('p2', 'Other page', [WIND_WIDGET]),
    ]
    mockCreatePage.mockResolvedValueOnce(page('p3', 'Untitled page', [DEPTH_TIDE_WIDGET], { display_id: 'd1' }))
    window.history.replaceState({}, '', '/dashboard/p1')
    render(<App />)

    fireEvent.click(screen.getByLabelText('Enter edit mode'))
    fireEvent.click(screen.getByRole('button', { name: /duplicate to/i }))
    fireEvent.click(screen.getByRole('button', { name: 'Flybridge' }))

    await waitFor(() => expect(mockCreatePage).toHaveBeenCalledTimes(1))
    const [name, init] = mockCreatePage.mock.calls[0]
    expect(name).toBe('Untitled page')
    expect(init).toMatchObject({ display_id: 'd1', skin: 'instrument', dwell_seconds: 30 })
    expect(init.hero).toBeUndefined()
    expect(init.widgets).toEqual([DEPTH_TIDE_WIDGET])
    expect(init.widgets).not.toBe(mockPagesState.pages[0].widgets) // deep-cloned, not the same array
  })

  it('duplicating an ordinary page onto a display gives it a dwell, since the server requires one', async () => {
    // The source is a plain Dashboard page, so it has no dwell to copy.
    // Sending display_id with an undefined dwell_seconds is rejected
    // outright by the backend ("a page on a display requires
    // dwell_seconds"), which made Duplicate-to-display fail for exactly the
    // case it exists to serve: starting a wall version of a normal page.
    mockPagesState.pages = [
      page('p1', 'Engines', [WIND_WIDGET]),
    ]
    mockCreatePage.mockResolvedValueOnce(page('p3', 'Untitled page', [WIND_WIDGET], { display_id: 'd1', dwell_seconds: 30 }))
    window.history.replaceState({}, '', '/')
    render(<App />)

    fireEvent.click(screen.getByLabelText('Enter edit mode'))
    fireEvent.click(screen.getByRole('button', { name: /duplicate to/i }))
    fireEvent.click(screen.getByRole('button', { name: 'Flybridge' }))

    await waitFor(() => expect(mockCreatePage).toHaveBeenCalledTimes(1))
    const [, init] = mockCreatePage.mock.calls[0]
    expect(init.display_id).toBe('d1')
    expect(init.dwell_seconds).toBe(DEFAULT_DWELL_SECONDS)
  })

  it('duplicating a page onto the Dashboard (no display) keeps its hero', async () => {
    mockPagesState.pages = [
      page('p1', 'Source', [WIND_WIDGET], { hero: 'wind' }),
    ]
    mockCreatePage.mockResolvedValueOnce(page('p3', 'Untitled page', [WIND_WIDGET], { hero: 'wind' }))
    window.history.replaceState({}, '', '/')
    render(<App />)

    fireEvent.click(screen.getByRole('button', { name: 'Source' }))
    fireEvent.click(screen.getByLabelText('Enter edit mode'))
    fireEvent.click(screen.getByRole('button', { name: /duplicate to/i }))
    fireEvent.click(screen.getByRole('button', { name: 'Dashboard (no display)' }))

    await waitFor(() => expect(mockCreatePage).toHaveBeenCalledTimes(1))
    const [, init] = mockCreatePage.mock.calls[0]
    expect(init.display_id).toBeUndefined()
    expect(init.hero).toBe('wind')
  })

  it('toasts that the hero was cleared when assigning a page with a hero to a display', async () => {
    mockPagesState.pages = [
      page('p1', 'Engines', [DEPTH_TIDE_WIDGET], { hero: 'depth-tide' }),
    ]
    window.history.replaceState({}, '', '/')
    render(<App />)

    fireEvent.click(screen.getByLabelText('Enter edit mode'))
    fireEvent.change(screen.getByLabelText('Wall display for Engines'), { target: { value: 'd1' } })

    await waitFor(() => expect(mockUpdatePage).toHaveBeenCalled())
    expect(await screen.findByText('Engines is now on Flybridge. Its hero tile was cleared.')).toBeInTheDocument()
  })

  it('does not toast when the page assigned to a display has no hero to clear', async () => {
    mockPagesState.pages = [
      page('p1', 'Engines', [DEPTH_TIDE_WIDGET]),
    ]
    window.history.replaceState({}, '', '/')
    render(<App />)

    fireEvent.click(screen.getByLabelText('Enter edit mode'))
    fireEvent.change(screen.getByLabelText('Wall display for Engines'), { target: { value: 'd1' } })

    await waitFor(() => expect(mockUpdatePage).toHaveBeenCalled())
    expect(screen.queryByText(/hero tile was cleared/)).not.toBeInTheDocument()
  })

  it('does not toast when clearing a display assignment, even on a page that (still) carries a hero', async () => {
    mockPagesState.pages = [
      page('p1', 'Engines', [DEPTH_TIDE_WIDGET], { display_id: 'd1', dwell_seconds: 30, hero: 'depth-tide' }),
    ]
    window.history.replaceState({}, '', '/')
    render(<App />)

    fireEvent.click(screen.getByLabelText('Enter edit mode'))
    fireEvent.change(screen.getByLabelText('Wall display for Engines'), { target: { value: '' } })

    await waitFor(() => expect(mockUpdatePage).toHaveBeenCalled())
    expect(screen.queryByText(/hero tile was cleared/)).not.toBeInTheDocument()
  })

  it('follows a renamed slug instead of stranding the editor on a stale one', async () => {
    // The route names the display by slug and the editor edits the slug, so
    // without following it a rename resolves to nothing and the panel says
    // the display could not be found.
    // The real useDisplays updates its own list on a successful patch;
    // without that here the rename would "fail" for a mock artifact rather
    // than for the bug under test.
    mockUpdateDisplay.mockImplementationOnce(async (id: string, patch: Record<string, unknown>) => {
      const updated = { ...mockDisplaysState.displays.find((d) => d.id === id)!, ...patch }
      mockDisplaysState.displays = mockDisplaysState.displays.map((d) => (d.id === id ? updated : d))
      return updated
    })
    window.history.replaceState({}, '', '/wall-displays/flybridge')
    render(<App />)

    const slug = screen.getByLabelText('Address')
    fireEvent.change(slug, { target: { value: 'flybridge-2' } })
    fireEvent.blur(slug)

    await waitFor(() => expect(mockUpdateDisplay).toHaveBeenCalled())
    expect(screen.queryByText(/could not be found/i)).not.toBeInTheDocument()
  })

  it('replaces the old slug in history on a rename, so Back does not land on a dead address', async () => {
    mockUpdateDisplay.mockImplementationOnce(async (id: string, patch: Record<string, unknown>) => {
      const updated = { ...mockDisplaysState.displays.find((d) => d.id === id)!, ...patch }
      mockDisplaysState.displays = mockDisplaysState.displays.map((d) => (d.id === id ? updated : d))
      return updated
    })
    window.history.replaceState({}, '', '/wall-displays/flybridge')
    render(<App />)
    const entries = window.history.length

    const slug = screen.getByLabelText('Address')
    fireEvent.change(slug, { target: { value: 'flybridge-2' } })
    fireEvent.blur(slug)

    await waitFor(() => expect(window.location.pathname).toBe('/wall-displays/flybridge-2'))
    expect(window.history.length).toBe(entries)
  })

  it('moves the editor, not just the URL, on Back and Forward', () => {
    window.history.replaceState({}, '', '/wall-displays/flybridge')
    render(<App />)
    expect(screen.queryByText(/could not be found/i)).not.toBeInTheDocument()

    window.history.replaceState({}, '', '/wall-displays')
    fireEvent.popState(window)

    // The index, not the editor still showing the previous display.
    expect(screen.getByRole('button', { name: 'Flybridge' })).toBeInTheDocument()
  })
})


describe('the security PIN prompt', () => {
  const needsPin = () => new ApiError('Enter the security PIN.', 403, undefined, { needs_pin: true })
  const guarded = async (pin?: string) => {
    if (pin === undefined) throw needsPin()
    return 'done'
  }

  beforeEach(() => {
    mockDisplaysState.displays = [FLYBRIDGE]
    mockDisplaysState.loading = false
    mockPagesState.pages = [page('p1', 'Security', [{ id: 'security-alarm', x: 0, y: 0, w: 4, h: 5 }], { display_id: 'd1', dwell_seconds: 30 })]
    mockPagesState.loading = false
    mockPagesState.error = null
    mockSecurityState.status = {
      set_up: true, mode: 'away', effective: 'away', away_in_seconds: 0, recorder: 'ok', ntfy_on: true,
    }
    return () => { mockSecurityState.status = null; vi.useRealTimers() }
  })

  it('lets the wall turn the alarm off, with the PIN from the keypad', async () => {
    const sent: unknown[] = []
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (!url.endsWith('/api/security/mode')) return { ok: false, json: async () => ({}) }
      const body = JSON.parse(String(init?.body))
      sent.push(body)
      return body.pin === undefined
        ? new Response(JSON.stringify({ error: 'Enter the security PIN.', needs_pin: true }), { status: 403 })
        : new Response(JSON.stringify({ ...mockSecurityState.status, mode: 'off', effective: 'off' }), { status: 200 })
    }))
    window.history.pushState({}, '', '/display/flybridge')
    render(<App />)

    const off = await screen.findByRole('button', { name: 'Off' })
    expect(off).toBeEnabled()
    fireEvent.click(off)
    expect(await screen.findAllByRole('dialog')).toHaveLength(1)
    for (const name of '246810') fireEvent.click(screen.getByRole('button', { name }))
    fireEvent.click(screen.getByRole('button', { name: 'OK' }))

    await waitFor(() => expect(screen.getByRole('button', { name: 'Off' })).toHaveAttribute('aria-pressed', 'true'))
    expect(sent).toEqual([{ mode: 'off' }, { mode: 'off', pin: '246810' }])
  })

  it("keeps the prompt's keys away from the wall remote", async () => {
    window.history.pushState({}, '', '/display/flybridge')
    render(<App />)
    await screen.findByRole('button', { name: 'Off' })
    const toast = screen.getByTestId('display-remote-toast')

    let ended: Promise<void> = Promise.resolve()
    act(() => { ended = expect(withSecurityPin(guarded)).rejects.toThrow(PIN_NOT_ENTERED) })
    const box = await screen.findByLabelText('Security PIN')
    await waitFor(() => expect(screen.getByRole('dialog')).toHaveFocus())
    // fireEvent answers false when a handler called preventDefault, which
    // would stop the key pressing the focused button.
    const seven = screen.getByRole('button', { name: '7' })
    expect(fireEvent.keyDown(box, { key: 'Enter' })).toBe(true)
    expect(fireEvent.keyDown(seven, { key: 'Enter' })).toBe(true)
    expect(fireEvent.keyDown(seven, { key: ' ', code: 'Space' })).toBe(true)
    expect(fireEvent.keyDown(box, { key: 'ArrowRight' })).toBe(true)
    expect(toast).toHaveClass('opacity-0')

    fireEvent.keyDown(box, { key: 'Escape' })
    await ended
    expect(toast).toHaveClass('opacity-0')

    // With the prompt gone the remote has the keys again.
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(fireEvent.keyDown(document.body, { key: 'Enter' })).toBe(false)
    await waitFor(() => expect(toast).toHaveClass('opacity-100'))
  })

  it.each([
    ['upright', 0, false],
    ['upside down', 180, true],
  ] as const)('on an %s wall turns with the screen and cancels after 30 seconds', async (_, rotate, turned) => {
    mockDisplaysState.displays = [{ ...FLYBRIDGE, rotate }]
    window.history.pushState({}, '', '/display/flybridge')
    render(<App />)
    await screen.findByRole('button', { name: 'Off' })

    vi.useFakeTimers()
    const ended = vi.fn()
    withSecurityPin(guarded).then(ended, (err: Error) => ended(err.message))
    await act(() => vi.advanceTimersByTimeAsync(0))
    expect(screen.getByRole('dialog').classList.contains('rotate-180')).toBe(turned)
    await act(() => vi.advanceTimersByTimeAsync(30_000))
    expect(ended).toHaveBeenCalledWith(PIN_NOT_ENTERED)
  })

  it('is there once on the dashboard, with no idle cancel', async () => {
    window.history.pushState({}, '', '/')
    render(<App />)
    await screen.findAllByText('Security')

    vi.useFakeTimers()
    const ended = vi.fn()
    withSecurityPin(guarded).then(ended, (err: Error) => ended(err.message))
    await act(() => vi.advanceTimersByTimeAsync(3_600_000))
    expect(screen.getAllByRole('dialog')).toHaveLength(1)
    expect(ended).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    await act(() => vi.advanceTimersByTimeAsync(0))
  })
})
