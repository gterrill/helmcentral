/**
 * The wiring of the tile-to-Forecast transition through the real App: the
 * tiles open the page with and without startViewTransition, and with it the
 * tapped card is the one named.
 */
import { act, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from '../App'
import { installFakeTelemetryStream } from './helpers/fake-telemetry-stream'
import * as polls from './fixtures/live-poll-payloads'

vi.mock('@/components/forecast-page', () => ({ ForecastPage: () => <p>forecast page</p> }))
vi.mock('@/components/mate-sheet', () => ({ MateSheet: () => null }))

const PAGES = {
  pages: [{
    id: 'p1',
    name: 'Page 1',
    widgets: [
      { id: 'depth-tide', x: 0, y: 0, w: 4, h: 4 },
      { id: 'today-now', x: 4, y: 0, w: 4, h: 4 },
    ],
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
  }],
}

const ANSWERS: Record<string, unknown> = {
  '/api/auth/mode': { mode: 'none' },
  '/api/auth/me': { authenticated: false },
  '/api/weather-today': polls.WEATHER_TODAY,
  '/api/tide-today': polls.TIDE_TODAY,
  '/api/dashboard-pages': PAGES,
  '/api/displays': polls.DISPLAYS,
  '/api/settings': polls.SETTINGS,
  '/api/anchor-watch': { active: false },
}

installFakeTelemetryStream()

beforeEach(() => {
  window.history.replaceState(null, '', '/')
  localStorage.clear()
  vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL) => {
    const url = new URL(typeof input === 'string' ? input : input.toString(), 'http://stub.invalid')
    if (url.pathname in ANSWERS) return { ok: true, status: 200, json: async () => structuredClone(ANSWERS[url.pathname]) }
    return { ok: false, status: 404, json: async () => ({}) }
  }))
})

afterEach(() => {
  delete (document as { startViewTransition?: unknown }).startViewTransition
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

const tick = () => act(async () => { await new Promise((r) => setTimeout(r, 0)) })

async function mountApp() {
  render(<App />)
  for (let i = 0; i < 5; i += 1) await tick()
}

// Each tile's click handler wraps its card, so a click on the card reaches it.
const tileCard = (widgetId: string) =>
  document.querySelector<HTMLElement>(`[data-widget-cell="${widgetId}"] [data-slot="card"]`)!

describe('tapping a tile that opens the forecast', () => {
  it.each(['today-now', 'depth-tide'])('%s opens the page at once without startViewTransition', async (widgetId) => {
    await mountApp()
    fireEvent.click(tileCard(widgetId))
    expect(await screen.findByText('forecast page')).toBeInTheDocument()
    expect(window.location.pathname).toBe('/forecast')
  })

  it.each(['today-now', 'depth-tide'])('%s grows into the page, and Back shrinks the page into it', async (widgetId) => {
    /** What held the name before and after each update: a tile's id, or "page". */
    const named: string[] = []
    const holder = () => {
      const el = document.querySelector('[style*="view-transition-name"]')
      if (el?.hasAttribute('data-panel-surface')) return 'page'
      return el?.closest('[data-widget-cell]')?.getAttribute('data-widget-cell') ?? 'nothing'
    }
    Object.defineProperty(document, 'startViewTransition', {
      configurable: true,
      writable: true,
      value: (update: () => void) => {
        named.push(holder())
        const done = Promise.resolve().then(() => { update(); named.push(holder()) })
        return { ready: done, finished: done, updateCallbackDone: done, skipTransition: () => {} }
      },
    })
    vi.spyOn(Element.prototype, 'getBoundingClientRect').mockReturnValue(
      { x: 0, y: 0, top: 0, left: 0, right: 200, bottom: 100, width: 200, height: 100, toJSON: () => ({}) } as DOMRect,
    )
    await mountApp()
    fireEvent.click(tileCard(widgetId))
    await tick()
    expect(screen.getByText('forecast page')).toBeInTheDocument()

    await act(async () => {
      window.history.back()
      await new Promise((r) => setTimeout(r, 50))
    })
    expect(window.location.pathname).toBe('/')
    expect(named).toEqual([widgetId, 'page', 'page', widgetId])
    expect(document.querySelector('[style*="view-transition-name"]')).toBeNull()
  })
})
