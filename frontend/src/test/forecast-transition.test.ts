/**
 * The presenter that grows a dashboard tile into the Forecast page and shrinks
 * it back. jsdom has no View Transitions and no layout, so both are faked: a
 * startViewTransition whose callback and promises the test drives, and element
 * rects set by hand. `show` swaps the DOM the way React would.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { AppLocation } from '@/lib/app-location'
import type { LocationMove } from '@/lib/app-router'
import { createForecastPresenter } from '@/lib/forecast-transition'

const dashboard = (pageId = 'p1'): AppLocation => ({ panel: null, pageId })
const forecast: AppLocation = { panel: 'forecast' }
const alarms: AppLocation = { panel: 'alarms' }

const move = (from: AppLocation, to: AppLocation, origin: string | null = null, animatedByBrowser = false): LocationMove =>
  ({ from, to, origin, animatedByBrowser })
const open = move(dashboard(), forecast, 'today-now')
const close = move(forecast, dashboard())

interface FakeTransition {
  run: () => void
  finish: () => Promise<void>
  fail: (error: unknown) => Promise<void>
  skipReady: (name: string) => Promise<void>
  skipTransition: ReturnType<typeof vi.fn>
}

let transitions: FakeTransition[] = []
let reportError: ReturnType<typeof vi.fn>
let reduceMotion = false

function fakeStartViewTransition(update: () => void) {
  let finish!: () => void
  let fail!: (error: unknown) => void
  let rejectReady!: (error: unknown) => void
  const finished = new Promise<void>((resolve, reject) => { finish = resolve; fail = reject })
  const ready = new Promise<void>((_resolve, reject) => { rejectReady = reject })
  const flush = () => new Promise<void>((resolve) => setTimeout(resolve, 0))
  const fake: FakeTransition = {
    run: () => update(),
    finish: () => { finish(); return flush() },
    fail: (error) => { fail(error); return flush() },
    skipReady: (name) => { rejectReady(new DOMException('skipped', name)); return flush() },
    skipTransition: vi.fn(),
  }
  transitions.push(fake)
  return { ready, finished, updateCallbackDone: Promise.resolve(), skipTransition: fake.skipTransition }
}

const RECT = { x: 10, y: 10, top: 10, left: 10, right: 210, bottom: 110, width: 200, height: 100 }

function place(el: Element, rect: Partial<typeof RECT> = {}) {
  el.getBoundingClientRect = () => ({ ...RECT, ...rect, toJSON: () => ({}) }) as DOMRect
}

function showDashboard(rect: Partial<typeof RECT> = {}) {
  document.body.innerHTML = '<div data-widget-cell="today-now"><div data-slot="card"></div></div>'
  place(card(), rect)
}

function showForecast() {
  document.body.innerHTML = '<div data-panel-surface></div>'
  place(panel())
}

const card = () => document.querySelector<HTMLElement>('[data-slot="card"]')!
const panel = () => document.querySelector<HTMLElement>('[data-panel-surface]')!
const nameOf = (el: HTMLElement) => el.style.getPropertyValue('view-transition-name')
const running = () => document.documentElement.hasAttribute('data-forecast-transition')

let loaded = true
const presenter = () => createForecastPresenter({ isForecastLoaded: () => loaded })

beforeEach(() => {
  transitions = []
  loaded = true
  reduceMotion = false
  reportError = vi.fn()
  vi.stubGlobal('reportError', reportError)
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: reduceMotion && query === '(prefers-reduced-motion: reduce)' }))
  Object.defineProperty(document, 'startViewTransition', { configurable: true, writable: true, value: vi.fn(fakeStartViewTransition) })
  showDashboard()
})

afterEach(() => {
  delete (document as { startViewTransition?: unknown }).startViewTransition
  document.documentElement.removeAttribute('data-forecast-transition')
  document.body.innerHTML = ''
  vi.unstubAllGlobals()
})

/** Opens the forecast and lets that transition end. */
async function opened(present: ReturnType<typeof presenter>) {
  present(open, showForecast)
  transitions[0].run()
  await transitions[0].finish()
  transitions = []
}

describe('opening from a tile', () => {
  it('names the card, then the page, and takes the names down when finished', async () => {
    const present = presenter()
    const source = card()
    const show = vi.fn(showForecast)

    present(open, show)
    expect(nameOf(source)).toBe('forecast-surface')
    expect(running()).toBe(true)
    expect(show).not.toHaveBeenCalled()

    transitions[0].run()
    expect(show).toHaveBeenCalledTimes(1)
    expect(nameOf(source)).toBe('')
    expect(nameOf(panel())).toBe('forecast-surface')

    await transitions[0].finish()
    expect(nameOf(panel())).toBe('')
    expect(running()).toBe(false)
  })

  it('does not name a page that is out of view', () => {
    presenter()(open, () => { showForecast(); place(panel(), { top: 5000, bottom: 6000 }) })
    transitions[0].run()
    expect(nameOf(panel())).toBe('')
  })
})

describe('closing back to the tile', () => {
  it('shrinks the page into the card it came from', async () => {
    const present = presenter()
    await opened(present)
    const source = panel()

    present(close, showDashboard)
    expect(nameOf(source)).toBe('forecast-surface')
    transitions[0].run()
    expect(nameOf(card())).toBe('forecast-surface')
    await transitions[0].finish()
    expect(nameOf(card())).toBe('')
    expect(running()).toBe(false)
  })

  it('leaves a card that is out of view unnamed', async () => {
    const present = presenter()
    await opened(present)
    present(close, () => showDashboard({ top: -500, bottom: -400 }))
    transitions[0].run()
    expect(nameOf(card())).toBe('')
  })

  it('survives a forecast move within the page, such as dropping a plan link', async () => {
    const present = presenter()
    await opened(present)
    present(move(forecast, forecast), () => {})
    present(close, showDashboard)
    expect(transitions).toHaveLength(1)
  })

  it('animates only once', async () => {
    const present = presenter()
    await opened(present)
    present(close, showDashboard)
    transitions[0].run()
    await transitions[0].finish()
    showForecast()
    const show = vi.fn()
    present(close, show)
    expect(show).toHaveBeenCalled()
    expect(transitions).toHaveLength(1)
  })
})

describe('scroll position', () => {
  let scrollTo: ReturnType<typeof vi.fn>
  const scrolledTo = (y: number) => vi.stubGlobal('scrollY', y)
  beforeEach(() => {
    scrollTo = vi.fn((_x: number, y: number) => scrolledTo(y))
    vi.stubGlobal('scrollTo', scrollTo)
    scrolledTo(1400)
  })

  /** Holds animation frames until the test runs them; a cancelled one is gone. */
  function holdFrames() {
    const frames = new Map<number, FrameRequestCallback>()
    vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback) => { frames.set(frames.size + 1, cb); return frames.size })
    vi.stubGlobal('cancelAnimationFrame', (id: number) => frames.delete(id))
    return frames
  }

  it('opens the page at its top, after the tile has been pictured where it was', () => {
    presenter()(open, showForecast)
    expect(scrollTo).not.toHaveBeenCalled()
    transitions[0].run()
    expect(window.scrollY).toBe(0)
  })

  it('opens at the top on an instant move too', () => {
    presenter()(move(dashboard(), forecast), showForecast)
    expect(window.scrollY).toBe(0)
  })

  it('leaves the scroll to the browser when it animated the move itself', () => {
    presenter()(move(alarms, forecast, null, true), showForecast)
    expect(scrollTo).not.toHaveBeenCalled()
  })

  it('does not scroll a move within the forecast', () => {
    presenter()(move(forecast, forecast), () => {})
    expect(scrollTo).not.toHaveBeenCalled()
  })

  it('returns to where the tile was tapped', async () => {
    const present = presenter()
    await opened(present)
    scrolledTo(300)
    present(close, showDashboard)
    expect(window.scrollY).toBe(300)
    transitions[0].run()
    expect(window.scrollY).toBe(1400)
  })

  it('does not scroll a page the operator has moved on to before a late opening runs', () => {
    const present = presenter()
    present(open, showDashboard)
    present(close, showDashboard)
    transitions[0].run()
    expect(window.scrollY).toBe(1400)
  })

  it('pictures the page where it was read, though Back moves the window first', async () => {
    const frames = holdFrames()
    const present = presenter()
    await opened(present)
    scrolledTo(300)
    present(close, showDashboard)
    scrolledTo(1400) // the browser restores the dashboard's scroll after popstate
    frames.forEach((frame) => frame(0))
    expect(window.scrollY).toBe(300)
    transitions[0].run()
    expect(window.scrollY).toBe(1400)
  })

  it('leaves the window alone when that frame comes after the dashboard is shown', async () => {
    const frames = holdFrames()
    const present = presenter()
    await opened(present)
    scrolledTo(300)
    present(close, showDashboard)
    transitions[0].run()
    frames.forEach((frame) => frame(0))
    expect(window.scrollY).toBe(1400)
  })
})

describe('moves that stay instant', () => {
  function expectInstant(present: ReturnType<typeof presenter>, m: LocationMove) {
    const show = vi.fn()
    present(m, show)
    expect(show).toHaveBeenCalledTimes(1)
    expect(transitions).toHaveLength(0)
    expect(running()).toBe(false)
  }

  it('into the forecast with no origin', () => {
    expectInstant(presenter(), move(dashboard(), forecast))
  })

  it('into the forecast from another panel', () => {
    expectInstant(presenter(), move(alarms, forecast, 'today-now'))
  })

  it('back to a different dashboard page, which also forgets the tile', async () => {
    const present = presenter()
    await opened(present)
    expectInstant(present, move(forecast, dashboard('p2')))
    showForecast()
    expectInstant(present, close)
  })

  it('back to the dashboard after the forecast was re-entered without a tile', async () => {
    const present = presenter()
    await opened(present)
    present(move(forecast, alarms), () => {})
    present(move(alarms, forecast), () => {})
    showForecast()
    expectInstant(present, close)
  })

  it('without startViewTransition', () => {
    delete (document as { startViewTransition?: unknown }).startViewTransition
    expectInstant(presenter(), open)
  })

  it('with reduced motion, read at the move', () => {
    const present = presenter()
    reduceMotion = true
    expectInstant(present, open)
  })

  it('when the browser already animated it (swipe back)', async () => {
    const present = presenter()
    await opened(present)
    expectInstant(present, move(forecast, dashboard(), null, true))
  })

  it('when the forecast code is not loaded yet, though the tile is still remembered', () => {
    const present = presenter()
    loaded = false
    expectInstant(present, open)
    showForecast()
    loaded = true
    present(close, showDashboard)
    expect(transitions).toHaveLength(1)
  })

  it.each(['dialog', 'alertdialog'])('with a %s on screen', (role) => {
    document.body.insertAdjacentHTML('beforeend', `<div role="${role}"></div>`)
    expectInstant(presenter(), open)
  })

  it('when the card is not there', () => {
    document.body.innerHTML = ''
    expectInstant(presenter(), open)
  })

  it.each([
    ['above', { top: -200, bottom: -100 }],
    ['below', { top: 5000, bottom: 5100 }],
    ['left of', { left: -400, right: -200 }],
    ['right of', { left: 5000, right: 5200 }],
    ['not drawn in', { width: 0, height: 0 }],
  ])('when the card is %s the viewport', (_where, rect) => {
    showDashboard(rect)
    expectInstant(presenter(), open)
  })

  it('closing when the forecast page is not on screen', async () => {
    const present = presenter()
    await opened(present)
    document.body.innerHTML = ''
    expectInstant(present, close)
  })
})

describe('overlapping moves and failures', () => {
  it('a newer transition keeps its names when the old one finishes late', async () => {
    const present = presenter()
    present(open, showForecast)
    transitions[0].run()
    present(close, showDashboard)
    const source = panel()
    await transitions[0].finish()
    expect(running()).toBe(true)
    expect(nameOf(source)).toBe('forecast-surface')

    transitions[1].run()
    expect(nameOf(card())).toBe('forecast-surface')
    await transitions[1].finish()
    expect(running()).toBe(false)
  })

  it('takes the old name down before naming anything for the new transition', async () => {
    const present = presenter()
    await opened(present)
    present(close, showDashboard)
    transitions[0].run()
    const source = card()
    // Tapped again while still shrinking: only one element may hold the name.
    present(open, showForecast)
    expect(nameOf(source)).toBe('forecast-surface')
    expect(document.querySelectorAll('[style*="view-transition-name"]')).toHaveLength(1)
  })

  it('an instant move ends a running transition, and its late callback still shows but names nothing', () => {
    const present = presenter()
    const lateShow = vi.fn(showForecast)
    present(open, lateShow)
    const source = card()
    present(move(forecast, alarms), () => {})
    expect(transitions[0].skipTransition).toHaveBeenCalled()
    expect(running()).toBe(false)
    expect(nameOf(source)).toBe('')

    transitions[0].run()
    expect(lateShow).toHaveBeenCalled()
    expect(nameOf(panel())).toBe('')
  })

  it.each(['AbortError', 'InvalidStateError', 'TimeoutError'])('swallows a %s skip and still shows', async (name) => {
    const show = vi.fn(showForecast)
    presenter()(open, show)
    await transitions[0].skipReady(name)
    transitions[0].run()
    await transitions[0].finish()
    expect(show).toHaveBeenCalled()
    expect(reportError).not.toHaveBeenCalled()
    expect(running()).toBe(false)
  })

  it('reports any other ready failure', async () => {
    presenter()(open, showForecast)
    await transitions[0].skipReady('DataError')
    expect(reportError).toHaveBeenCalled()
  })

  it('cleans up and reports when the update throws', async () => {
    presenter()(open, showForecast)
    const source = card()
    const error = new Error('render failed')
    await transitions[0].fail(error)
    expect(reportError).toHaveBeenCalledWith(error)
    expect(nameOf(source)).toBe('')
    expect(running()).toBe(false)
  })
})
