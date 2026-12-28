import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { PumpWithRuns, TankPumpsPanel } from '@/components/pump-control'
import { pressPump } from '@/hooks/use-pump-controls'
import { resetQueryStore } from '@/lib/api-query'
import { resetTelemetryStoresForTest } from '@/lib/telemetry-store'

import { json, pump } from './fixtures/pumps'

const fetchMock = vi.fn()
let runs: unknown[] = []
let startAnswer: () => Response | Promise<Response> = () => json(pump({ state: 'starting' }), 202)
let stopAnswer: () => Response | Promise<Response> = () => json(pump({ state: 'stopping' }), 202)

const posts = (suffix: string) => fetchMock.mock.calls.filter(([url, init]) => String(url).endsWith(suffix) && init?.method === 'POST')

beforeEach(() => {
  runs = []
  startAnswer = () => json(pump({ state: 'starting' }), 202)
  stopAnswer = () => json(pump({ state: 'stopping' }), 202)
  fetchMock.mockReset()
  fetchMock.mockImplementation((url: string, init?: RequestInit) => {
    if (init?.method === 'POST' && url.endsWith('/start')) return Promise.resolve(startAnswer())
    if (init?.method === 'POST' && url.endsWith('/stop')) return Promise.resolve(stopAnswer())
    if (url.includes('/runs')) return Promise.resolve(json({ runs }))
    return Promise.resolve(json({}, 404))
  })
  vi.stubGlobal('fetch', fetchMock)
})

afterEach(() => {
  resetQueryStore()
  act(() => { resetTelemetryStoresForTest() })
  vi.unstubAllGlobals()
})

const renderControl = (over: Parameters<typeof pump>[0] = {}, props: { live?: boolean; readOnly?: boolean } = {}) =>
  render(<PumpWithRuns pump={pump(over)} live={props.live ?? true} readOnly={props.readOnly ?? false} timeZone="UTC" />)

describe('pump state lines', () => {
  it('says Off for an idle pump', () => {
    renderControl()
    expect(screen.getByText('Off')).toBeInTheDocument()
  })

  it('says Starting… and Stopping… from the server state', () => {
    const { rerender } = renderControl({ state: 'starting' })
    expect(screen.getByText('Starting…')).toBeInTheDocument()
    rerender(<PumpWithRuns pump={pump({ state: 'stopping' })} live readOnly={false} timeZone="UTC" />)
    expect(screen.getByText('Stopping…')).toBeInTheDocument()
  })

  it('counts down from the server numbers', () => {
    renderControl({
      state: 'on', pumping: true, current_a: 7.8,
      run: { started_by: 'helmcentral', elapsed_s: 12, stops_in_s: 72 },
    })
    expect(screen.getByText('Pumping, 7.8 A. Stops in 1 min 12 s.')).toBeInTheDocument()
    expect(screen.getByText('Running for 12 s.')).toBeInTheDocument()
  })

  it('gives the amps with one decimal, with and without a limit, and for a run started at the switch', () => {
    const { unmount } = renderControl({ state: 'on', pumping: true, current_a: 8.24 })
    expect(screen.getByText('Pumping, 8.2 A.')).toBeInTheDocument()
    unmount()
    renderControl({ state: 'on', pumping: true, current_a: 8, run: { started_by: 'switch', elapsed_s: null, stops_in_s: null } })
    expect(screen.getByText("Pumping, 8.0 A. Started at its own switch, so Helmcentral won't stop it for you.")).toBeInTheDocument()
  })

  it('keeps the drawing-no-current sentence', () => {
    renderControl({ state: 'on', pumping: false, current_a: 0 })
    expect(screen.getByText('On, but drawing no current.')).toBeInTheDocument()
  })

  it('names a pump that is on but drawing no current', () => {
    renderControl({ state: 'on', pumping: false, has_current: true, run: { started_by: 'helmcentral', elapsed_s: 3, stops_in_s: 117 } })
    expect(screen.getByText('On, but drawing no current.')).toBeInTheDocument()
  })

  it('says it cannot tell when the switch reports no current', () => {
    renderControl({ state: 'on', pumping: false, has_current: false, run: { started_by: 'helmcentral', elapsed_s: 3, stops_in_s: 117 } })
    expect(screen.getByText("On. This switch doesn't report current, so Helmcentral can't tell whether it's pumping.")).toBeInTheDocument()
    expect(screen.queryByText(/^Pumping/)).toBeNull()
  })

  it('says a run started at its own switch will not be stopped for you', () => {
    renderControl({ state: 'on', pumping: true, run: { started_by: 'switch', elapsed_s: null, stops_in_s: null } })
    expect(screen.getByText("Pumping. Started at its own switch, so Helmcentral won't stop it for you.")).toBeInTheDocument()
    expect(screen.queryByText(/Running for/)).toBeNull()
  })

  it("says it can't read the switch when the state is unknown", () => {
    renderControl({ state: 'unknown' })
    expect(screen.getByText("Can't read this pump's switch.")).toBeInTheDocument()
  })

  it("says SignalK won't take commands when can_switch is false", () => {
    renderControl({ can_switch: false })
    expect(screen.getByText(/SignalK doesn't accept commands for this switch\./)).toBeInTheDocument()
  })

  it('shows the server message, and an error message as an alert', () => {
    renderControl({ message: "The switch isn't connected, so the pump wasn't started.", message_tone: 'error' })
    expect(screen.getByRole('alert')).toHaveTextContent("The switch isn't connected, so the pump wasn't started.")
  })

  it('says still on in words, not colour alone', () => {
    renderControl({ state: 'on', still_on: true, run: null })
    expect(screen.getByText(/Still on/)).toBeInTheDocument()
  })

  it('keeps the changing countdown out of any live region', () => {
    const { container } = renderControl({
      state: 'on', pumping: true, run: { started_by: 'helmcentral', elapsed_s: 12, stops_in_s: 72 },
    })
    expect(container.querySelector('[aria-live]')).toBeNull()
    expect(screen.getByText('Pumping. Stops in 1 min 12 s.').closest('[role="status"]')).toBeNull()
  })

  it('announces only the phase, from one status line with no numbers, and not again on a tick', () => {
    const run = (elapsed: number, stops: number) => ({ started_by: 'helmcentral' as const, elapsed_s: elapsed, stops_in_s: stops })
    const view = renderControl({ state: 'on', pumping: true, run: run(12, 72) })
    const line = () => screen.getAllByRole('status').find((el) => el.classList.contains('sr-only'))!
    const first = line().textContent
    expect(first).toBe('Macerator port: pumping')
    expect(first).not.toMatch(/\d/)
    view.rerender(<PumpWithRuns pump={pump({ state: 'on', pumping: true, run: run(13, 71) })} live readOnly={false} timeZone="UTC" />)
    expect(line().textContent).toBe(first)
    expect(screen.getAllByRole('status').filter((el) => el.classList.contains('sr-only'))).toHaveLength(1)
  })

  it.each([
    [{ state: 'off' as const }, true, 'Macerator port: off'],
    [{ state: 'starting' as const }, true, 'Macerator port: starting'],
    [{ state: 'stopping' as const }, true, 'Macerator port: stopping'],
    [{ state: 'unknown' as const }, true, "Macerator port: can't read the switch"],
    [{ state: 'on' as const, pumping: false }, true, 'Macerator port: on, drawing no current'],
    [{ state: 'on' as const, still_on: true }, true, 'Macerator port: still on'],
    [{ state: 'on' as const, pumping: true }, false, 'Macerator port: live feed lost'],
  ])('announces %j (live %s) as %s', (over, live, text) => {
    renderControl(over, { live })
    expect(screen.getAllByRole('status').some((el) => el.classList.contains('sr-only') && el.textContent === text)).toBe(true)
  })
})

describe('Start and Stop', () => {
  it('shows Start for an off pump that takes commands', () => {
    renderControl()
    expect(screen.getByRole('button', { name: 'Start' })).toBeEnabled()
    expect(screen.queryByRole('button', { name: 'Stop' })).toBeNull()
  })

  it.each([
    ['can_switch is false', { can_switch: false }],
    ['the state is unknown', { state: 'unknown' as const }],
    ['it is already on', { state: 'on' as const, run: { started_by: 'switch' as const, elapsed_s: null, stops_in_s: null } }],
    ['it is starting', { state: 'starting' as const }],
  ])('hides Start when %s', (_name, over) => {
    renderControl(over)
    expect(screen.queryByRole('button', { name: 'Start' })).toBeNull()
  })

  it('shows Stop while starting, on or stopping, or when there is a run', () => {
    for (const over of [{ state: 'starting' as const }, { state: 'on' as const }, { state: 'stopping' as const }, { state: 'off' as const, run: { started_by: 'helmcentral' as const, elapsed_s: 1, stops_in_s: 100 } }]) {
      const { unmount } = renderControl(over)
      expect(screen.getByRole('button', { name: 'Stop' })).toBeInTheDocument()
      unmount()
    }
  })

  it("offers Stop when the feed is live but the switch can't be read and there is no run, and still no Start", async () => {
    renderControl({ state: 'unknown' })
    expect(screen.getByRole('button', { name: 'Stop' })).toBeEnabled()
    expect(screen.queryByRole('button', { name: 'Start' })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Stop' }))
    await waitFor(() => expect(posts('/api/pumps/pump-1/stop')).toHaveLength(1))
  })

  it('shows no button for an unreadable pump to a read-only session', () => {
    renderControl({ state: 'unknown' }, { readOnly: true })
    expect(screen.queryByRole('button', { name: 'Stop' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Start' })).toBeNull()
  })

  it('does nothing new when Stop is pressed while stopping', () => {
    renderControl({ state: 'stopping' })
    expect(screen.getByRole('button', { name: 'Stop' })).toBeDisabled()
  })

  it('starts with one request and no confirmation', async () => {
    renderControl()
    fireEvent.click(screen.getByRole('button', { name: 'Start' }))
    await waitFor(() => expect(posts('/api/pumps/pump-1/start')).toHaveLength(1))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('sends one request for a double click and disables the button while it is out', async () => {
    let release: (r: Response) => void = () => {}
    startAnswer = () => new Promise<Response>((resolve) => { release = resolve })
    renderControl()
    const button = screen.getByRole('button', { name: 'Start' })
    fireEvent.click(button)
    fireEvent.click(button)
    expect(posts('/start')).toHaveLength(1)
    await waitFor(() => expect(button).toBeDisabled())
    // Nothing is claimed before the server says it.
    expect(screen.queryByText('Starting…')).toBeNull()
    await act(async () => { release(json(pump({ state: 'starting' }), 202)) })
    expect(posts('/start')).toHaveLength(1)
  })

  it("shows the server's sentence when a start is refused", async () => {
    startAnswer = () => json({ error: 'The switch is already on. Press Stop first.' }, 409)
    renderControl()
    fireEvent.click(screen.getByRole('button', { name: 'Start' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('The switch is already on. Press Stop first.')
    expect(screen.getByRole('button', { name: 'Start' })).toBeEnabled()
  })

  it('stops with one request', async () => {
    renderControl({ state: 'on', pumping: true, run: { started_by: 'helmcentral', elapsed_s: 5, stops_in_s: 115 } })
    fireEvent.click(screen.getByRole('button', { name: 'Stop' }))
    fireEvent.click(screen.getByRole('button', { name: 'Stop' }))
    await waitFor(() => expect(posts('/api/pumps/pump-1/stop')).toHaveLength(1))
  })

  it('shows the error when a stop fails', async () => {
    stopAnswer = () => json({ error: "Couldn't reach the switch." }, 500)
    renderControl({ state: 'on', run: { started_by: 'helmcentral', elapsed_s: 5, stops_in_s: 115 } })
    fireEvent.click(screen.getByRole('button', { name: 'Stop' }))
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't reach the switch.")
  })

  describe('a press error that nobody clears', () => {
    afterEach(() => { vi.useRealTimers() })
    const MIN = 60_000

    it('drops 10 minutes after it was set, as the server messages do', async () => {
      vi.useFakeTimers({ shouldAdvanceTime: true })
      stopAnswer = () => json({ error: "Couldn't reach the switch." }, 500)
      renderControl({ state: 'on', run: { started_by: 'helmcentral', elapsed_s: 5, stops_in_s: 115 } })
      fireEvent.click(screen.getByRole('button', { name: 'Stop' }))
      expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't reach the switch.")
      await vi.advanceTimersByTimeAsync(10 * MIN - 5_000)
      expect(screen.getByRole('alert')).toBeInTheDocument()
      await vi.advanceTimersByTimeAsync(10_000)
      expect(screen.queryByRole('alert')).toBeNull()
    })

    it('is not dropped early by an older error when a later press has replaced it', async () => {
      vi.useFakeTimers({ shouldAdvanceTime: true })
      stopAnswer = () => json({ error: "Couldn't reach the switch." }, 500)
      renderControl({ state: 'on', run: { started_by: 'helmcentral', elapsed_s: 5, stops_in_s: 115 } })
      fireEvent.click(screen.getByRole('button', { name: 'Stop' }))
      expect(await screen.findByRole('alert')).toBeInTheDocument()
      await vi.advanceTimersByTimeAsync(9 * MIN)
      stopAnswer = () => json({ error: 'Still no answer from the switch.' }, 500)
      fireEvent.click(screen.getByRole('button', { name: 'Stop' }))
      expect(await screen.findByText('Still no answer from the switch.')).toBeInTheDocument()
      await vi.advanceTimersByTimeAsync(2 * MIN) // 11 min after the first error
      expect(screen.getByText('Still no answer from the switch.')).toBeInTheDocument()
      await vi.advanceTimersByTimeAsync(9 * MIN)
      expect(screen.queryByRole('alert')).toBeNull()
    })
  })

  describe('Stop while a Start has not been answered', () => {
    const bothButtons = { state: 'off' as const, run: { started_by: 'helmcentral' as const, elapsed_s: 1, stops_in_s: 100 } }

    it('goes out, and the stop is then the pending request', async () => {
      startAnswer = () => new Promise<Response>(() => {})
      let releaseStop: (r: Response) => void = () => {}
      stopAnswer = () => new Promise<Response>((resolve) => { releaseStop = resolve })
      renderControl(bothButtons)
      fireEvent.click(screen.getByRole('button', { name: 'Start' }))
      await waitFor(() => expect(screen.getByRole('button', { name: 'Start' })).toBeDisabled())
      expect(screen.getByRole('button', { name: 'Stop' })).toBeEnabled()
      fireEvent.click(screen.getByRole('button', { name: 'Stop' }))
      await waitFor(() => expect(posts('/stop')).toHaveLength(1))
      await waitFor(() => expect(screen.getByRole('button', { name: 'Stop' })).toHaveAttribute('aria-busy', 'true'))
      expect(screen.getByRole('button', { name: 'Stop' })).toBeDisabled()
      // A second press of Stop is the same action: dropped.
      fireEvent.click(screen.getByRole('button', { name: 'Stop' }))
      expect(posts('/stop')).toHaveLength(1)
      await act(async () => { releaseStop(json(pump({ state: 'stopping' }), 202)) })
      await waitFor(() => expect(screen.getByRole('button', { name: 'Stop' })).not.toHaveAttribute('aria-busy'))
    })

    it("lets the earlier start's late failure leave the stop's pending state and error alone", async () => {
      let releaseStart: (r: Response) => void = () => {}
      startAnswer = () => new Promise<Response>((resolve) => { releaseStart = resolve })
      let releaseStop: (r: Response) => void = () => {}
      stopAnswer = () => new Promise<Response>((resolve) => { releaseStop = resolve })
      renderControl(bothButtons)
      fireEvent.click(screen.getByRole('button', { name: 'Start' }))
      await waitFor(() => expect(posts('/start')).toHaveLength(1))
      fireEvent.click(screen.getByRole('button', { name: 'Stop' }))
      await waitFor(() => expect(screen.getByRole('button', { name: 'Stop' })).toHaveAttribute('aria-busy', 'true'))
      await act(async () => { releaseStart(json({ error: 'The switch is already on.' }, 409)) })
      expect(screen.queryByRole('alert')).toBeNull()
      expect(screen.getByRole('button', { name: 'Stop' })).toHaveAttribute('aria-busy', 'true')
      await act(async () => { releaseStop(json({ error: "Couldn't reach the switch." }, 500)) })
      expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't reach the switch.")
    })

    it('aborts the unanswered start, so a later Start goes out and the aborted one stays silent', async () => {
      const signals: AbortSignal[] = []
      fetchMock.mockImplementation((url: string, init?: RequestInit) => {
        if (init?.method === 'POST' && url.endsWith('/start')) {
          const signal = init.signal as AbortSignal
          signals.push(signal)
          return new Promise<Response>((_, reject) => {
            signal.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')))
          })
        }
        if (init?.method === 'POST' && url.endsWith('/stop')) return Promise.resolve(json(pump({ state: 'stopping' }), 202))
        return Promise.resolve(json({ runs: [] }))
      })
      renderControl(bothButtons)
      fireEvent.click(screen.getByRole('button', { name: 'Start' }))
      await waitFor(() => expect(posts('/start')).toHaveLength(1))
      fireEvent.click(screen.getByRole('button', { name: 'Stop' }))
      await waitFor(() => expect(posts('/stop')).toHaveLength(1))
      await waitFor(() => expect(screen.getByRole('button', { name: 'Stop' })).not.toHaveAttribute('aria-busy'))
      expect(signals[0].aborted).toBe(true)
      expect(screen.queryByRole('alert')).toBeNull()
      fireEvent.click(screen.getByRole('button', { name: 'Start' }))
      await waitFor(() => expect(posts('/start')).toHaveLength(2))
      expect(screen.queryByRole('alert')).toBeNull()
    })

    it('does not send a Start while a Stop is out', async () => {
      stopAnswer = () => new Promise<Response>(() => {})
      renderControl(bothButtons)
      fireEvent.click(screen.getByRole('button', { name: 'Stop' }))
      await waitFor(() => expect(posts('/stop')).toHaveLength(1))
      await act(async () => { await pressPump('pump-1', 'start') })
      expect(posts('/start')).toHaveLength(0)
    })
  })

  describe('a press the server never answers', () => {
    afterEach(() => { vi.useRealTimers() })

    it('gives up after 15 seconds and says how to stop the pump', async () => {
      vi.useFakeTimers({ shouldAdvanceTime: true })
      startAnswer = () => new Promise<Response>(() => {})
      renderControl()
      fireEvent.click(screen.getByRole('button', { name: 'Start' }))
      await waitFor(() => expect(screen.getByRole('button', { name: 'Start' })).toHaveAttribute('aria-busy', 'true'))
      await vi.advanceTimersByTimeAsync(14_000)
      expect(screen.getByRole('button', { name: 'Start' })).toHaveAttribute('aria-busy', 'true')
      await vi.advanceTimersByTimeAsync(2_000)
      expect(await screen.findByRole('alert')).toHaveTextContent("The server didn't answer. Check the pump, and stop it at its own switch if you need to.")
      await waitFor(() => expect(screen.getByRole('button', { name: 'Start' })).not.toHaveAttribute('aria-busy'))
    })

    it('aborts the request it gave up on', async () => {
      vi.useFakeTimers({ shouldAdvanceTime: true })
      let signal: AbortSignal | null | undefined
      fetchMock.mockImplementation((url: string, init?: RequestInit) => {
        if (init?.method === 'POST' && url.endsWith('/stop')) {
          signal = init.signal
          return new Promise(() => {})
        }
        return Promise.resolve(json({ runs: [] }))
      })
      renderControl({ state: 'on' })
      fireEvent.click(screen.getByRole('button', { name: 'Stop' }))
      await waitFor(() => expect(signal).toBeDefined())
      expect(signal?.aborted).toBe(false)
      await vi.advanceTimersByTimeAsync(16_000)
      expect(signal?.aborted).toBe(true)
    })
  })

  it('shows state and a View only line, but no buttons, to a read-only session', () => {
    renderControl({ state: 'on', pumping: true, run: { started_by: 'helmcentral', elapsed_s: 5, stops_in_s: 115 } }, { readOnly: true })
    expect(screen.getByText(/^Pumping/)).toBeInTheDocument()
    expect(screen.getByText("View only: this sign-in can't switch the pump.")).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Start' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Stop' })).toBeNull()
  })
})

describe('with the stream lost', () => {
  it('does not show an old Off or a countdown as live, and still offers Stop', () => {
    renderControl(
      { state: 'on', pumping: true, run: { started_by: 'helmcentral', elapsed_s: 5, stops_in_s: 115 } },
      { live: false },
    )
    expect(screen.queryByText(/Stops in/)).toBeNull()
    expect(screen.queryByText(/Running for/)).toBeNull()
    expect(screen.getByText(/lost its live feed/i)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Stop' })).toBeEnabled()
    expect(screen.queryByRole('button', { name: 'Start' })).toBeNull()
  })

  it('offers Stop even when the last state read Off', () => {
    renderControl({ state: 'off' }, { live: false })
    expect(screen.queryByText('Off')).toBeNull()
    expect(screen.getByRole('button', { name: 'Stop' })).toBeEnabled()
  })

  it('still sends the stop', async () => {
    renderControl({ state: 'off' }, { live: false })
    fireEvent.click(screen.getByRole('button', { name: 'Stop' }))
    await waitFor(() => expect(posts('/stop')).toHaveLength(1))
  })
})

describe('recent runs', () => {
  const run = (id: number, over: Record<string, unknown> = {}) => ({
    id, started_at: '2026-12-16T01:30:00Z', duration_s: 41, started_by: 'helmcentral', end: 'stopped', level_before: 45, level_after: 12, ...over,
  })

  it('says No runs yet. when there are none', async () => {
    renderControl()
    expect(await screen.findByText('No runs yet.')).toBeInTheDocument()
  })

  it('shows when, how long, levels and how it ended', async () => {
    runs = [run(1), run(2, { id: 2, end: 'time_limit', level_before: null, level_after: null, started_by: 'switch' })]
    renderControl()
    const list = await screen.findByRole('list', { name: 'Recent runs' })
    const items = within(list).getAllByRole('listitem')
    expect(items).toHaveLength(2)
    expect(items[0]).toHaveTextContent('1.30 AM')
    expect(items[0]).toHaveTextContent('41 s')
    expect(items[0]).toHaveTextContent('45% → 12%')
    expect(items[0]).toHaveTextContent('Started in Helmcentral')
    expect(items[0]).toHaveTextContent('Stopped')
    expect(items[1]).toHaveTextContent('— → —')
    expect(items[1]).toHaveTextContent('Started at its own switch')
    expect(items[1]).toHaveTextContent('Time limit')
  })

  it.each([
    ['stopped', 'Stopped'],
    ['time_limit', 'Time limit'],
    ['no_current', 'No current'],
    ['switch', 'Stopped at its own switch'],
    ['unconfirmed', 'Not confirmed'],
  ])('words an end of %s as %s', async (end, text) => {
    runs = [run(1, { end })]
    renderControl()
    const list = await screen.findByRole('list', { name: 'Recent runs' })
    expect(within(list).getByRole('listitem')).toHaveTextContent(text)
  })

  it('shows five, with a way to see the rest', async () => {
    runs = Array.from({ length: 12 }, (_, i) => run(i + 1))
    renderControl()
    const list = await screen.findByRole('list', { name: 'Recent runs' })
    expect(within(list).getAllByRole('listitem')).toHaveLength(5)
    fireEvent.click(screen.getByRole('button', { name: 'Show all 12' }))
    expect(within(list).getAllByRole('listitem')).toHaveLength(12)
  })

  it('reads the runs again when a run ends', async () => {
    const view = renderControl({ state: 'on', run: { started_by: 'helmcentral', elapsed_s: 5, stops_in_s: 115 } })
    await screen.findByText('No runs yet.')
    const before = fetchMock.mock.calls.filter(([url]) => String(url).includes('/runs')).length
    runs = [run(1)]
    view.rerender(<PumpWithRuns pump={pump({ state: 'off', run: null })} live readOnly={false} timeZone="UTC" />)
    await screen.findByRole('list', { name: 'Recent runs' })
    expect(fetchMock.mock.calls.filter(([url]) => String(url).includes('/runs')).length).toBeGreaterThan(before)
  })
})

describe('the newest run level_after, read 20 s after the pump goes off', () => {
  const runsFetches = () => fetchMock.mock.calls.filter(([url]) => String(url).includes('/runs')).length
  const flush = (ms = 0) => act(async () => { await vi.advanceTimersByTimeAsync(ms) })
  const NOW = new Date('2026-12-16T02:00:00Z')
  const running = { started_by: 'helmcentral' as const, elapsed_s: 5, stops_in_s: 115 }
  const view = (over: Parameters<typeof pump>[0]) => <PumpWithRuns pump={pump(over)} live readOnly={false} timeZone="UTC" />

  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'Date'] })
    vi.setSystemTime(NOW)
  })
  afterEach(() => { vi.useRealTimers() })

  it('reads again when the run ends and once more about 25 s later', async () => {
    const r = render(view({ state: 'on', run: running }))
    await flush()
    const base = runsFetches()
    r.rerender(view({ state: 'off', run: null }))
    await flush()
    expect(runsFetches()).toBe(base + 1)
    await flush(24_000)
    expect(runsFetches()).toBe(base + 1)
    await flush(1_000)
    expect(runsFetches()).toBe(base + 2)
    await flush(60_000)
    expect(runsFetches()).toBe(base + 2)
  })

  it('clears the timer when the panel closes', async () => {
    const r = render(view({ state: 'on', run: running }))
    await flush()
    r.rerender(view({ state: 'off', run: null }))
    await flush()
    const after = runsFetches()
    r.unmount()
    await flush(60_000)
    expect(runsFetches()).toBe(after)
  })

  it('clears the timer when a new run starts', async () => {
    const r = render(view({ state: 'on', run: running }))
    await flush()
    r.rerender(view({ state: 'off', run: null }))
    await flush()
    const after = runsFetches()
    await flush(10_000)
    r.rerender(view({ state: 'on', run: running }))
    await flush(60_000)
    expect(runsFetches()).toBe(after)
  })

  it('reads again at 25 s when the panel opens just after a run ended with no level_after', async () => {
    runs = [{ id: 1, started_at: '2026-12-16T01:59:09Z', duration_s: 41, started_by: 'helmcentral', end: 'stopped', level_before: 45, level_after: null }]
    render(view({ state: 'off', run: null }))
    await flush()
    const base = runsFetches()
    await flush(14_000)
    expect(runsFetches()).toBe(base)
    await flush(1_000)
    expect(runsFetches()).toBe(base + 1)
  })

  it('gives a new newest run its own read when the panel opens on a cached list', async () => {
    runs = [{ id: 1, started_at: '2026-12-16T01:30:00Z', duration_s: 41, started_by: 'helmcentral', end: 'stopped', level_before: 45, level_after: 12 }]
    const first = render(view({ state: 'off', run: null }))
    await flush()
    first.unmount()
    // A run ended while the panel was closed: the cached list does not have it yet.
    runs = [
      { id: 2, started_at: '2026-12-16T01:59:39Z', duration_s: 11, started_by: 'helmcentral', end: 'stopped', level_before: 45, level_after: null },
      ...runs,
    ]
    render(view({ state: 'off', run: null }))
    await flush()
    const base = runsFetches()
    await flush(14_000)
    expect(runsFetches()).toBe(base)
    await flush(1_000)
    expect(runsFetches()).toBe(base + 1)
  })

  it('does not read again for an older run, or one that already has its level', async () => {
    runs = [{ id: 1, started_at: '2026-12-16T01:50:00Z', duration_s: 41, started_by: 'helmcentral', end: 'stopped', level_before: 45, level_after: null }]
    const a = render(view({ state: 'off', run: null }))
    await flush()
    const base = runsFetches()
    await flush(60_000)
    expect(runsFetches()).toBe(base)
    a.unmount()

    runs = [{ id: 2, started_at: '2026-12-16T01:59:09Z', duration_s: 41, started_by: 'helmcentral', end: 'stopped', level_before: 45, level_after: 12 }]
    render(view({ state: 'off', run: null }))
    await flush()
    const base2 = runsFetches()
    await flush(60_000)
    expect(runsFetches()).toBe(base2)
  })
})

describe('the panel for a tank', () => {
  it('shows no run history and reads none', () => {
    render(<TankPumpsPanel tankName="Black water" level={45} pumps={[pump()]} live readOnly={false} />)
    expect(screen.queryByText('Recent runs')).toBeNull()
    expect(fetchMock.mock.calls.filter(([url]) => String(url).includes('/runs'))).toHaveLength(0)
  })

  it('names the tank and its level and lists both pumps', () => {
    render(
      <TankPumpsPanel
        tankName="Black water"
        level={45}
        pumps={[pump(), pump({ item_id: 'pump-2', name: 'Macerator starboard' })]}
        live
        readOnly={false}
      />,
    )
    expect(screen.getByText('Black water')).toBeInTheDocument()
    expect(screen.getByText('45%')).toBeInTheDocument()
    expect(screen.getByText('Macerator port')).toBeInTheDocument()
    expect(screen.getByText('Macerator starboard')).toBeInTheDocument()
    expect(screen.getAllByRole('button', { name: /^Start/ })).toHaveLength(2)
  })

  it('works with the tank level missing', () => {
    render(<TankPumpsPanel tankName="Black water" level={null} pumps={[pump()]} live readOnly={false} />)
    expect(screen.getByText('—')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /^Start/ })).toBeEnabled()
  })
})
