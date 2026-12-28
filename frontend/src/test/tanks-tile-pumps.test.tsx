import { act, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { TanksTile } from '@/components/tanks-tile'
import type { PumpRun } from '@/hooks/use-pumps-state'
import type { TankLevel } from '@/hooks/use-tanks-state'
import { resetQueryStore } from '@/lib/api-query'
import { resetTelemetryStoresForTest } from '@/lib/telemetry-store'

import { json, pump } from './fixtures/pumps'

function tank(overrides: Partial<TankLevel> = {}): TankLevel {
  return {
    id: 'tank-1', label: 'Black water PORT', category: 'blackWater', kind: 'waste', level_percent: 45,
    warn_percent: 80, alarm_percent: 90, alarms_off: false, filling: false, seconds_to_full: null, ...overrides,
  }
}

const fetchMock = vi.fn()
let startAnswer: () => Response | Promise<Response>
let stopAnswer: () => Response | Promise<Response>
const never = () => new Promise<Response>(() => {})
const posts = (suffix: string) => fetchMock.mock.calls.filter(([url, init]) => String(url).endsWith(suffix) && init?.method === 'POST')
const sent = () => fetchMock.mock.calls.filter(([, init]) => init?.method === 'POST').length

beforeEach(() => {
  startAnswer = never
  stopAnswer = never
  fetchMock.mockReset()
  fetchMock.mockImplementation((url: string, init?: RequestInit) => {
    if (init?.method === 'POST' && url.endsWith('/start')) return Promise.resolve(startAnswer())
    if (init?.method === 'POST' && url.endsWith('/stop')) return Promise.resolve(stopAnswer())
    return Promise.resolve(json({ runs: [] }))
  })
  vi.stubGlobal('fetch', fetchMock)
  vi.useFakeTimers()
})

afterEach(() => {
  vi.useRealTimers()
  resetQueryStore()
  act(() => { resetTelemetryStoresForTest() })
  vi.unstubAllGlobals()
})

type Props = Partial<React.ComponentProps<typeof TanksTile>>
const tile = (props: Props = {}) => (
  <TanksTile tanks={[tank()]} loading={false} lastUpdateAgeS={null} pumps={[pump()]} pumpsLive interactive {...props} />
)
const show = (props: Props = {}) => render(tile(props))

const run = (over: Partial<PumpRun> = {}): PumpRun => ({ started_by: 'helmcentral', elapsed_s: 5, stops_in_s: 72, ...over })
const running = (over: Parameters<typeof pump>[0] = {}) => pump({ state: 'on', pumping: true, current_a: 8.2, run: run(), ...over })

const startButton = () => screen.getByRole('button', { name: 'Hold to start Macerator port' })
const stopButton = () => screen.getByRole('button', { name: 'Stop Macerator port' })
const advance = (ms: number) => act(() => { vi.advanceTimersByTime(ms) })

const finger = { pointerId: 1, isPrimary: true, button: 0 }
const down = (el: Element, over: object = {}) => fireEvent.pointerDown(el, { ...finger, ...over })
const up = (el: Element, over: object = {}) => {
  fireEvent.pointerUp(el, { ...finger, ...over })
  // What a browser sends after a pointer's release on the same element.
  fireEvent.click(el, { detail: 1 })
}
const tap = (el: Element) => { down(el); up(el) }

describe('Tanks tile with pumps: what the row shows', () => {
  it('has a power button on the row of a tank with a pump and no popup', () => {
    show()
    const button = startButton()
    expect(button).toHaveClass('h-[42px]', 'w-11')
    expect(button).toHaveAttribute('data-no-swipe')
    expect(button).toHaveClass('select-none')
    tap(button)
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('reserves the button column on the other rows, and none when there are no pumps', () => {
    const tanks = [tank(), tank({ id: 'tank-2', label: 'Fresh' })]
    const { unmount } = show({ tanks })
    expect(screen.getAllByTestId('pump-column-spacer')).toHaveLength(1)
    unmount()
    show({ tanks, pumps: [] })
    expect(screen.queryByTestId('pump-column-spacer')).toBeNull()
    expect(screen.queryByRole('button')).toBeNull()
    expect(screen.queryByRole('status')).toBeNull()
  })

  it('shows amps and the time left while running, with a spoken form', () => {
    show({ pumps: [running()] })
    expect(screen.getByText('8.2 A')).toHaveClass('text-xs', 'tabular-nums')
    expect(screen.getByText('1:12')).toHaveClass('text-xs', 'tabular-nums')
    expect(screen.getByText('8.2 amps, 1 minute 12 seconds left')).toHaveClass('sr-only')
    expect(screen.queryByText('OK')).toBeNull()
  })

  it.each([
    ['a tiny current as it is', running({ current_a: 0.04, pumping: false }), '0.0 A'],
    ['amps without a time when there is no limit', running({ run: run({ stops_in_s: null }) }), '8.2 A'],
  ])('shows %s', (_name, p, text) => {
    show({ pumps: [p] })
    expect(screen.getByText(text)).toBeInTheDocument()
  })

  it('omits the time when stops_in_s is null', () => {
    show({ pumps: [running({ run: run({ stops_in_s: null }) })] })
    expect(screen.queryByText(/^\d+:\d\d$/)).toBeNull()
  })

  it('says ON with the time left when there is no current reading', () => {
    show({ pumps: [running({ current_a: null, has_current: false, pumping: false })] })
    expect(screen.getByText('ON')).toBeInTheDocument()
    expect(screen.getByText('1:12')).toBeInTheDocument()
  })

  it.each([
    ['starting', 'STARTING'],
    ['stopping', 'STOPPING'],
  ] as const)('says %s in the status slot', (state, word) => {
    show({ pumps: [pump({ state })] })
    expect(screen.getByText(word)).toBeInTheDocument()
  })

  it('keeps the tank\'s own word while the switch cannot be read, and says so under the row', () => {
    show({ tanks: [tank({ level_percent: 95 })], pumps: [pump({ state: 'unknown' })] })
    expect(screen.getByText('CRIT')).toBeInTheDocument()
    expect(screen.getByText("Can't read this pump's switch.")).toBeInTheDocument()
  })

  it('shows STILL ON in the alarm colour, on the word and on the button, ahead of the figures', () => {
    show({ pumps: [running({ still_on: true })] })
    expect(screen.getByText('STILL ON')).toHaveClass('text-red-600')
    expect(screen.queryByText('8.2 A')).toBeNull()
    expect(screen.getByText('45%')).toHaveClass('text-foreground')
    expect(stopButton().firstElementChild).toHaveClass('bg-red-600')
  })

  it('shows the figures over FILLING, and keeps the level tone', () => {
    show({ tanks: [tank({ level_percent: 85, filling: true, seconds_to_full: 600 })], pumps: [running()] })
    expect(screen.getByText('8.2 A')).toBeInTheDocument()
    expect(screen.queryByText(/MIN/)).toBeNull()
    expect(screen.getByText('85%')).toHaveClass('text-amber-600')
  })

  it('keeps a running pump in sight when the tank level is blank', () => {
    show({ lastUpdateAgeS: 600, pumps: [running()] })
    expect(screen.queryByText('45%')).toBeNull()
    expect(screen.getByText('8.2 A')).toBeInTheDocument()
  })

  it('shows the tank word for an idle pump', () => {
    show()
    expect(screen.getByText('OK')).toBeInTheDocument()
  })

  it('shows no figures when the stream is lost', () => {
    show({ pumpsLive: false, pumps: [running()] })
    expect(screen.queryByText('8.2 A')).toBeNull()
    expect(screen.getByText('OK')).toBeInTheDocument()
  })

  it('lights the button while the pump runs, in the chrome colour', () => {
    show({ pumps: [running()] })
    expect(stopButton().firstElementChild).toHaveClass('bg-primary')
  })

  it('draws an icon and no button on a wall display or while the layout is edited, lit while running', () => {
    const { unmount } = show({ interactive: false })
    expect(screen.queryByRole('button')).toBeNull()
    expect(screen.getByTestId('pump-power-icon')).not.toHaveClass('bg-primary')
    unmount()
    show({ interactive: false, pumps: [running()] })
    expect(screen.queryByRole('button')).toBeNull()
    expect(screen.getByTestId('pump-power-icon')).toHaveClass('bg-primary')
    expect(screen.getByText('8.2 A')).toBeInTheDocument()
  })

  it('gives two pumps on a tank a line each, with name, figures and button', () => {
    show({ pumps: [running(), pump({ item_id: 'pump-2', name: 'Macerator starboard' })] })
    expect(screen.getByText('Macerator port')).toBeInTheDocument()
    expect(screen.getByText('Macerator starboard')).toBeInTheDocument()
    expect(screen.getAllByRole('button').map((b) => b.getAttribute('aria-label'))).toEqual([
      'Stop Macerator port', 'Hold to start Macerator starboard',
    ])
    expect(screen.getByText('8.2 A')).toBeInTheDocument()
    expect(screen.getByText('OK')).toBeInTheDocument()
    expect(screen.getAllByRole('status')).toHaveLength(2)
  })

  it('does not name the one pump of a tank in sight', () => {
    show()
    expect(screen.queryByText('Macerator port')).toBeNull()
  })

  it('announces one polite status per pump, with no numbers', () => {
    const { rerender } = show({ pumps: [running()] })
    const status = screen.getByRole('status')
    expect(status).toHaveTextContent('Macerator port: pumping')
    expect(status.textContent).not.toMatch(/\d/)
    rerender(tile({ pumps: [running({ current_a: 7.9, run: run({ stops_in_s: 71 }) })] }))
    expect(screen.getAllByRole('status')).toHaveLength(1)
    expect(screen.getByRole('status').textContent).toBe(status.textContent)
  })
})

describe('the line under the row', () => {
  it('is absent for an idle pump, and for an info message', () => {
    show({ pumps: [pump({ message: 'Stopped after 2 minutes.', message_tone: 'info' })] })
    expect(screen.queryByText('Stopped after 2 minutes.')).toBeNull()
    expect(screen.queryByTestId('pump-notes')).toBeNull()
  })

  it('says still on in words', () => {
    show({ pumps: [running({ still_on: true })] })
    expect(screen.getByText('Still on, or not confirmed off. Stop it at its own switch.')).toHaveClass('text-red-600')
    expect(screen.getByTestId('pump-notes')).toHaveClass('text-xs')
  })

  it('shows an error message from the server as an alert', () => {
    show({ pumps: [pump({ message: "The switch isn't connected.", message_tone: 'error' })] })
    expect(screen.getByRole('alert')).toHaveTextContent("The switch isn't connected.")
  })

  it('shows the press error', async () => {
    stopAnswer = () => json({ error: "Couldn't reach the switch." }, 500)
    show({ pumps: [running()] })
    tap(stopButton())
    await act(async () => { await vi.advanceTimersByTimeAsync(10) })
    expect(screen.getByRole('alert')).toHaveTextContent("Couldn't reach the switch.")
  })

  it('says a run started at its own switch, with no limit, will not be stopped for you', () => {
    show({ pumps: [running({ run: run({ started_by: 'switch', stops_in_s: null }) })] })
    expect(screen.getByText("Started at its own switch, so Helmcentral won't stop it for you.")).toBeInTheDocument()
  })

  const lost = 'Helmcentral has lost its live feed, so this pump may still be on.'

  it('says the pump may still be on when the feed is lost, with how to stop it', () => {
    show({ pumpsLive: false, pumps: [running()] })
    expect(screen.getByText(`${lost} Tap to stop it.`)).toBeInTheDocument()
  })

  it.each([
    ['on a wall display', { interactive: false }],
    ['to a view-only sign-in', { readOnly: true }],
  ])('offers no tap %s', (_name, props) => {
    show({ ...props, pumpsLive: false, pumps: [running()] })
    expect(screen.getByText(lost)).toBeInTheDocument()
  })

  const lostOff = "Helmcentral has lost its live feed, so you can't start this pump from here."

  it('says a pump last seen off cannot be started while the feed is lost', () => {
    show({ pumpsLive: false })
    expect(screen.getByText(lostOff)).toBeInTheDocument()
    expect(screen.queryByText(/may still be on/)).toBeNull()
  })

  it.each([
    ['on a wall display', { interactive: false }],
    ['to a view-only sign-in', { readOnly: true }],
  ])('does not say so %s, where it could not be started anyway', (_name, props) => {
    show({ ...props, pumpsLive: false })
    expect(screen.queryByTestId('pump-notes')).toBeNull()
  })
})

describe('hold to start', () => {
  it('starts after 800 ms and not before, once', () => {
    show()
    down(startButton())
    advance(799)
    expect(sent()).toBe(0)
    advance(1)
    expect(posts('/api/pumps/pump-1/start')).toHaveLength(1)
    advance(5000)
    expect(sent()).toBe(1)
  })

  it('shows fill progress during the hold that reduced motion does not animate', () => {
    show()
    down(startButton())
    const fill = screen.getByTestId('pump-hold-fill')
    expect(fill).toHaveClass('translate-y-0', 'motion-reduce:transition-none')
    expect(fill.style.transitionDuration).toBe('800ms')
  })

  it('never sends a stop from the press that started, once the button says Stop', () => {
    show()
    const button = startButton()
    down(button)
    advance(800)
    expect(stopButton()).toBe(button)
    up(button)
    fireEvent.click(button, { detail: 1 })
    expect(posts('/stop')).toHaveLength(0)
    expect(sent()).toBe(1)
    // Lifting and pressing again stops.
    tap(stopButton())
    expect(posts('/stop')).toHaveLength(1)
  })

  it('never starts from a press that began as Stop, even if the pump goes off under the finger', () => {
    const { rerender } = show({ pumps: [running()] })
    const button = stopButton()
    down(button)
    rerender(tile({ pumps: [pump()] }))
    advance(2000)
    up(button)
    expect(posts('/start')).toHaveLength(0)
  })

  it.each([
    ['released early', (b: Element) => up(b)],
    ['left by the pointer', (b: Element) => fireEvent.pointerLeave(b, finger)],
    ['cancelled', (b: Element) => fireEvent.pointerCancel(b, finger)],
    ['lost to the window', () => fireEvent.blur(window)],
    ['hidden with the page', () => {
      Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'hidden' })
      fireEvent(document, new Event('visibilitychange'))
      Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' })
    }],
  ])('sends nothing when the hold is %s', (_name, end) => {
    show()
    const button = startButton()
    down(button)
    advance(400)
    act(() => { end(button) })
    advance(2000)
    up(button)
    expect(sent()).toBe(0)
  })

  it('sends nothing when the button unmounts mid-hold', () => {
    const { unmount } = show()
    down(startButton())
    advance(400)
    unmount()
    advance(2000)
    expect(sent()).toBe(0)
  })

  it.each([
    ['the switch stops taking commands', { pumps: [pump({ can_switch: false })] }],
    ['the feed is lost', { pumpsLive: false }],
    ['the layout is edited', { interactive: false }],
  ])('cancels when %s mid-hold, and stays cancelled when Start comes back', (_name, props) => {
    const { rerender } = show()
    down(startButton())
    advance(400)
    rerender(tile(props))
    advance(100)
    rerender(tile())
    advance(2000)
    expect(sent()).toBe(0)
  })

  it('counts the primary pointer and button only', () => {
    show()
    const button = startButton()
    down(button, { button: 2 })
    down(button, { isPrimary: false, pointerId: 2 })
    advance(2000)
    expect(sent()).toBe(0)
  })

  it('ignores a second finger while the first holds', () => {
    show()
    const button = startButton()
    down(button)
    advance(400)
    down(button, { isPrimary: false, pointerId: 2 })
    up(button, { isPrimary: false, pointerId: 2 })
    advance(400)
    expect(posts('/start')).toHaveLength(1)
    expect(sent()).toBe(1)
  })

  it('does not let a second finger stop a running pump', () => {
    show({ pumps: [running()] })
    down(stopButton(), { isPrimary: false, pointerId: 2 })
    up(stopButton(), { isPrimary: false, pointerId: 2 })
    expect(sent()).toBe(0)
  })

  it('suppresses the context menu', () => {
    show()
    expect(fireEvent.contextMenu(startButton())).toBe(false)
  })

  it('sends nothing for a short tap, and says to hold for about 4 seconds', () => {
    show()
    tap(startButton())
    expect(screen.getByText('Hold to start.')).toBeInTheDocument()
    advance(3900)
    expect(screen.getByText('Hold to start.')).toBeInTheDocument()
    advance(200)
    expect(screen.queryByText('Hold to start.')).toBeNull()
    expect(sent()).toBe(0)
  })

  it('clears the hint on a new press', () => {
    show()
    tap(startButton())
    down(startButton())
    expect(screen.queryByText('Hold to start.')).toBeNull()
  })
})

describe('tap to stop', () => {
  it('stops with one request on one tap', () => {
    show({ pumps: [running()] })
    tap(stopButton())
    expect(posts('/api/pumps/pump-1/stop')).toHaveLength(1)
    expect(sent()).toBe(1)
  })

  it('sends nothing when the finger slides off', () => {
    show({ pumps: [running()] })
    const button = stopButton()
    down(button)
    fireEvent.pointerLeave(button, finger)
    up(button)
    expect(sent()).toBe(0)
  })

  it('stops on one tap with the feed lost, even from a last state of off', () => {
    show({ pumpsLive: false })
    tap(stopButton())
    expect(posts('/stop')).toHaveLength(1)
  })

  it('offers Stop while a start has not been answered', () => {
    show()
    down(startButton())
    advance(800)
    up(stopButton())
    expect(stopButton()).not.toHaveAttribute('aria-disabled')
    tap(stopButton())
    expect(posts('/stop')).toHaveLength(1)
  })

  it('is busy, not tappable, while the pump is stopping', () => {
    show({ pumps: [pump({ state: 'stopping' })] })
    expect(stopButton()).toHaveAttribute('aria-disabled', 'true')
    tap(stopButton())
    fireEvent.click(stopButton(), { detail: 0 })
    expect(sent()).toBe(0)
  })
})

describe('by keyboard', () => {
  const press = (el: Element, key: string, repeat = false) => fireEvent.keyDown(el, { key, repeat })
  const release = (el: Element, key: string) => fireEvent.keyUp(el, { key })

  it.each(['Enter', ' '])('starts after %j is held 800 ms, and its repeats then stop nothing', (key) => {
    show()
    const button = startButton()
    expect(press(button, key)).toBe(false)
    advance(400)
    press(button, key, true)
    advance(400)
    expect(posts('/start')).toHaveLength(1)
    expect(press(stopButton(), key, true)).toBe(false)
    expect(release(stopButton(), key)).toBe(false)
    expect(sent()).toBe(1)
  })

  it.each(['Enter', ' '])('sends nothing when %j is let go early', (key) => {
    show()
    press(startButton(), key)
    advance(400)
    release(startButton(), key)
    advance(2000)
    expect(sent()).toBe(0)
    expect(screen.getByText('Hold to start.')).toBeInTheDocument()
  })

  it.each(['metaKey', 'ctrlKey', 'altKey'])('ignores Enter pressed with %s, whose release may never be reported', (modifier) => {
    const { rerender } = show()
    fireEvent.keyDown(startButton(), { key: 'Enter', [modifier]: true })
    advance(2000)
    expect(sent()).toBe(0)
    rerender(tile({ pumps: [running()] }))
    tap(stopButton())
    expect(posts('/stop')).toHaveLength(1)
  })

  it.each(['Meta', 'Control', 'Alt'])('cancels the hold when %s goes down during it', (key) => {
    const { rerender } = show()
    press(startButton(), 'Enter')
    advance(400)
    press(startButton(), key)
    advance(2000)
    expect(sent()).toBe(0)
    rerender(tile({ pumps: [running()] }))
    tap(stopButton())
    expect(posts('/stop')).toHaveLength(1)
  })

  it('cancels when the focus leaves mid-hold', () => {
    show()
    press(startButton(), 'Enter')
    fireEvent.blur(startButton())
    advance(2000)
    expect(sent()).toBe(0)
  })

  it.each(['Enter', ' '])('stops once on %j, however long it is held', (key) => {
    show({ pumps: [running()] })
    press(stopButton(), key)
    press(stopButton(), key, true)
    press(stopButton(), key, true)
    release(stopButton(), key)
    expect(posts('/stop')).toHaveLength(1)
    expect(sent()).toBe(1)
  })
})

describe('an assistive-technology click', () => {
  it('stops', () => {
    show({ pumps: [running()] })
    fireEvent.click(stopButton(), { detail: 0 })
    expect(posts('/stop')).toHaveLength(1)
  })

  it('does not start: it says to hold', () => {
    show()
    fireEvent.click(startButton(), { detail: 0 })
    expect(screen.getByText('Hold to start.')).toBeInTheDocument()
    expect(sent()).toBe(0)
  })
})

describe('a pump that cannot be switched', () => {
  const reason = "SignalK doesn't accept commands for this switch."
  const greyed = () => screen.getByRole('button', { name: `Power for Macerator port. ${reason}` })

  it('is greyed, focusable, and sends nothing when held', () => {
    show({ pumps: [pump({ can_switch: false })] })
    expect(greyed()).toHaveAttribute('aria-disabled', 'true')
    expect(greyed()).not.toBeDisabled()
    down(greyed())
    advance(2000)
    up(greyed())
    fireEvent.keyDown(greyed(), { key: 'Enter' })
    advance(2000)
    expect(sent()).toBe(0)
  })

  it('says why on a tap, for about 4 seconds', () => {
    show({ pumps: [pump({ can_switch: false })] })
    expect(screen.queryByText(reason)).toBeNull()
    tap(greyed())
    expect(screen.getByText(reason)).toBeInTheDocument()
    advance(4100)
    expect(screen.queryByText(reason)).toBeNull()
  })

  it('is greyed for a view-only session, running or not', () => {
    const view = "View only: this sign-in can't switch the pump."
    show({ readOnly: true, pumps: [running()] })
    const button = screen.getByRole('button', { name: `Power for Macerator port. ${view}` })
    expect(button).toHaveAttribute('aria-disabled', 'true')
    tap(button)
    expect(screen.getByText(view)).toBeInTheDocument()
    expect(sent()).toBe(0)
  })
})
