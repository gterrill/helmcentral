import { act, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'

import { RainRadarTile } from '@/components/rain-radar-tile'
import type { Rain } from '@/hooks/use-rain'
import { WallPageActiveContext } from '@/lib/wall-page-active'
import * as fixtures from './fixtures/rain'

// Pictures: jsdom loads none, so a stand-in answers each request.
let pictureFails: (url: string) => boolean = () => false
const requested: string[] = []

class FakeImage {
  onload: (() => void) | null = null
  onerror: (() => void) | null = null
  set src(url: string) {
    requested.push(url)
    queueMicrotask(() => (pictureFails(url) ? this.onerror?.() : this.onload?.()))
  }
}

beforeEach(() => {
  pictureFails = () => false
  requested.length = 0
  localStorage.clear()
  vi.useFakeTimers()
  vi.stubGlobal('Image', FakeImage)
  vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, status: 200, json: async () => ({ shoreline: [], places: [], unmapped: [] }) })))
})

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

const settle = () => act(async () => { await vi.advanceTimersByTimeAsync(0) })
const wait = (ms: number) => act(async () => { await vi.advanceTimersByTimeAsync(ms) })

function tile(rain: Rain | null, error: string | null = null, active = true) {
  return (
    <WallPageActiveContext.Provider value={active}>
      <RainRadarTile rain={rain} error={error} timeZone="UTC" heading={null} dark={false} />
    </WallPageActiveContext.Provider>
  )
}

async function show(rain: Rain | null, error: string | null = null) {
  const view = render(tile(rain, error))
  await settle()
  return view
}

const time = () => screen.getByRole('slider', { name: 'Picture time' })

describe('RainRadarTile', () => {
  test('says it is loading before the first answer, not that it is dry', async () => {
    await show(null)
    expect(screen.getByText('Loading rain')).toBeInTheDocument()
    expect(screen.queryByRole('slider')).not.toBeInTheDocument()
  })

  test('shows the answer in the server words, teal and not bold', async () => {
    await show(fixtures.raining)
    const headline = screen.getByText('Rain until 3.40 AM')
    expect(headline).toHaveClass('text-gauge-secondary', 'text-2xl')
    expect(headline).not.toHaveClass('font-bold')
    expect(screen.getByText('Light, from the SW at 18 kt')).toBeInTheDocument()
  })

  test('shows the picture time, the credit, the time bar and what is at the boat', async () => {
    await show(fixtures.raining)
    expect(screen.getByText(/3\.10 AM picture from/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'RainViewer' })).toHaveAttribute('href', 'https://www.rainviewer.com/')
    expect(time()).toHaveAttribute('aria-valuetext', 'Now')
    expect(screen.getByText('Light at the boat')).toBeInTheDocument()
    expect(screen.getByRole('img', { name: 'Rain within 40 nm of the boat at 3.12 AM' })).toBeInTheDocument()
    expect(screen.queryByText('No radar')).not.toBeInTheDocument()
    expect(requested).toContain('/api/rain-radar/a1b2c3d4/frame/f3/light')
    expect(requested).toContain('/api/rain-radar/a1b2c3d4/cover')
    expect(requested).toContain('/api/rain-map/m1/land')
    expect(vi.mocked(fetch).mock.calls.map(([url]) => String(url))).toEqual(['/api/rain-map/m1/lines'])
  })

  test('draws the rain with no map, and no note, while the map is being built', async () => {
    await show({ ...fixtures.raining, radar: { ...fixtures.raining.radar, base: null } })
    expect(time()).toBeInTheDocument()
    expect(screen.queryByText('Map couldn\'t be loaded')).not.toBeInTheDocument()
    expect(requested.filter((url) => url.includes('/rain-map/'))).toEqual([])
    expect(fetch).not.toHaveBeenCalled()
  })

  const nextPicture = (): Rain => ({
    ...fixtures.raining,
    as_of: '2027-01-02T03:22:00Z',
    radar: {
      ...fixtures.raining.radar,
      frames: [...fixtures.raining.radar.frames.slice(1), { id: 'f4', time: '2027-01-02T03:20:00Z', level_here: 1 }],
    },
  })

  test('asks only for the new picture when one arrives in the same set', async () => {
    const view = await show(fixtures.raining)
    requested.length = 0
    view.rerender(tile(nextPicture()))
    await settle()
    expect(requested).toEqual(['/api/rain-radar/a1b2c3d4/frame/f4/light'])
  })

  test('lets go of pictures a failed load no longer uses', async () => {
    const view = await show(fixtures.raining)
    pictureFails = (url) => url.includes('/f4/')
    view.rerender(tile(nextPicture()))
    await settle()
    requested.length = 0
    view.rerender(tile({ ...fixtures.raining }))
    await settle()
    expect(requested).toContain('/api/rain-radar/a1b2c3d4/frame/f1/light')
  })

  test('redraws the scope only when what it shows changes', async () => {
    let draws = 0
    const context = new Proxy({} as Record<string | symbol, unknown>, {
      get: (held, key) => {
        if (key === 'clearRect') return () => { draws += 1 }
        if (key === 'measureText') return () => ({ width: 10 })
        return key in held ? held[key] : () => null
      },
    })
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(context as unknown as CanvasRenderingContext2D)
    vi.spyOn(Element.prototype, 'getBoundingClientRect').mockReturnValue({ width: 400, height: 300 } as DOMRect)
    const view = await show(fixtures.raining)
    const drawn = draws
    expect(drawn).toBeGreaterThan(0)
    view.rerender(tile(fixtures.raining))
    await settle()
    expect(draws).toBe(drawn)
    fireEvent.click(screen.getByRole('button', { name: 'Zoom in' }))
    expect(draws).toBe(drawn + 1)
    vi.restoreAllMocks()
  })

  test('names the hatching only when water without radar is on the scope', async () => {
    await show({ ...fixtures.raining, radar: { ...fixtures.raining.radar, uncovered_within_nm: 15 } })
    expect(screen.getByText('No radar')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Zoom in' }))
    expect(screen.getByText('No radar')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Zoom in' }))
    expect(screen.queryByText('No radar')).not.toBeInTheDocument()
  })

  test('never says dry at the boat where no radar reaches', async () => {
    await show(fixtures.noCover)
    expect(screen.getByText('No weather radar reaches here')).toBeInTheDocument()
    expect(screen.getByText('Rain likely from 4 AM')).toBeInTheDocument()
    expect(screen.getByText('No radar at the boat')).toBeInTheDocument()
    expect(screen.queryByText('Dry at the boat')).not.toBeInTheDocument()
  })

  test('says why there is no picture when none could be fetched', async () => {
    await show(fixtures.unreachable)
    expect(screen.getByText('Radar pictures can\'t be reached')).toBeInTheDocument()
    expect(screen.queryByRole('slider')).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'RainViewer' })).not.toBeInTheDocument()
  })

  test('gives a long answer a second line', async () => {
    await show(fixtures.dryShowerNearby)
    expect(screen.getByText(/60% chance from 4 AM/)).toHaveClass('line-clamp-2')
  })

  test('says pictures are on the way while the first ones are fetched', async () => {
    await show(fixtures.loadingRadar)
    expect(screen.getByText('Getting radar pictures')).toBeInTheDocument()
  })

  test('keeps an old picture up with its age and its own time, not "Now"', async () => {
    await show(fixtures.oldPicture)
    expect(screen.getByText('Picture is 40 min old')).toBeInTheDocument()
    expect(screen.getByText(/3\.10 AM picture from/)).toBeInTheDocument()
    expect(time()).toHaveAttribute('aria-valuetext', '3.10 AM')
    expect(screen.queryByText('Now')).not.toBeInTheDocument()
  })

  test('shows an error in place of the answer, never the held words', async () => {
    await show(fixtures.dryShowerNearby, 'HTTP 502')
    expect(screen.getByText('Rain can\'t be read')).toBeInTheDocument()
    expect(screen.getByText('HTTP 502')).toBeInTheDocument()
    expect(screen.queryByText('Rain 19 nm SE')).not.toBeInTheDocument()
    expect(screen.queryByText(/Clear until/)).not.toBeInTheDocument()
  })

  test('says when a radar picture cannot be loaded', async () => {
    pictureFails = (url) => url.includes('/frame/')
    await show(fixtures.raining)
    expect(screen.getByText('Radar picture couldn\'t be loaded')).toBeInTheDocument()
    expect(screen.queryByRole('slider')).not.toBeInTheDocument()
  })

  test('still draws the rain when the land picture is missing, and says so', async () => {
    pictureFails = (url) => url.startsWith('/api/rain-map/')
    await show(fixtures.raining)
    expect(time()).toBeInTheDocument()
    expect(screen.getByText('Map couldn\'t be loaded')).toBeInTheDocument()
  })

  test('shows coastline and town name problems', async () => {
    await show({
      ...fixtures.raining,
      radar: { ...fixtures.raining.radar, coastline_problem: 'Offline coastline is off', places_problem: 'Town names can\'t be read' },
    })
    expect(screen.getByText(/Offline coastline is off/)).toBeInTheDocument()
    expect(screen.getByText(/Town names can't be read/)).toBeInTheDocument()
  })

  test('steps to a later time and returns to now after 30 seconds', async () => {
    await show(fixtures.raining)
    fireEvent.change(time(), { target: { value: '4' } })
    expect(time()).toHaveAttribute('aria-valuetext', '3.30 AM')
    expect(screen.getByText('If it keeps moving this way')).toBeInTheDocument()
    await wait(29_000)
    expect(time()).toHaveAttribute('aria-valuetext', '3.30 AM')
    await wait(1_000)
    expect(time()).toHaveAttribute('aria-valuetext', 'Now')
  })

  test('plays from the oldest picture, holds the last, and rests at now after a pause', async () => {
    await show(fixtures.raining)
    fireEvent.click(screen.getByRole('button', { name: 'Play' }))
    await wait(400)
    expect(time()).toHaveAttribute('aria-valuetext', '2.50 AM')
    await wait(400)
    expect(time()).toHaveAttribute('aria-valuetext', '3.00 AM')
    // Past the three look-ahead steps to the last, which is held.
    for (let i = 0; i < 4; i += 1) await wait(400)
    expect(time()).toHaveAttribute('aria-valuetext', '3.40 AM')
    await wait(1_000)
    expect(time()).toHaveAttribute('aria-valuetext', '3.40 AM')
    await wait(400)
    expect(time()).toHaveAttribute('aria-valuetext', '2.50 AM')
    fireEvent.click(screen.getByRole('button', { name: 'Pause' }))
    await wait(30_000)
    expect(time()).toHaveAttribute('aria-valuetext', 'Now')
  })

  test('runs no timer on a resting wall page', async () => {
    const view = await show(fixtures.raining)
    fireEvent.click(screen.getByRole('button', { name: 'Play' }))
    await wait(400)
    view.rerender(tile(fixtures.raining, null, false))
    await wait(5_000)
    expect(time()).toHaveAttribute('aria-valuetext', '2.50 AM')
  })

  test('zooms in steps of 10, 20, 40 and 60 nm, starting at 40, and remembers', async () => {
    await show(fixtures.raining)
    const canvas = () => screen.getByRole('img', { name: /Rain within/ }).getAttribute('aria-label')
    expect(canvas()).toContain('within 40 nm')
    fireEvent.click(screen.getByRole('button', { name: 'Zoom out' }))
    expect(canvas()).toContain('within 60 nm')
    expect(screen.getByRole('button', { name: 'Zoom out' })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Zoom in' }))
    fireEvent.click(screen.getByRole('button', { name: 'Zoom in' }))
    expect(canvas()).toContain('within 20 nm')
    expect(localStorage.getItem('rain-radar.zoom')).toBe('20')
  })

  test.each([['banana', 40], ['37', 40], ['10', 10]])('opens with the saved zoom %s as %i nm', async (saved, reach) => {
    localStorage.setItem('rain-radar.zoom', saved)
    await show(fixtures.raining)
    expect(screen.getByRole('img', { name: new RegExp(`within ${reach} nm`) })).toBeInTheDocument()
  })

  test('offers no zoom step beyond what the pictures reach, and keeps the saved choice', async () => {
    localStorage.setItem('rain-radar.zoom', '60')
    await show({ ...fixtures.raining, radar: { ...fixtures.raining.radar, set_reach_nm: 45 } })
    expect(screen.getByRole('img', { name: /within 40 nm/ })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Zoom out' })).toBeDisabled()
    expect(localStorage.getItem('rain-radar.zoom')).toBe('60')
  })
})
