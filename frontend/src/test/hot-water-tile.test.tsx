import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { HotWaterTile, LiveHotWaterTile } from '@/components/hot-water-tile'
import { resetQueryStore } from '@/lib/api-query'
import type { HotWaterStatus } from '@/lib/hot-water'

vi.mock('@/hooks/use-vessel-state', () => ({
  useVesselStateSelector: (select: (state: { timeZone: string | null }) => unknown) => select({ timeZone: 'UTC' }),
}))

function status(over: Partial<HotWaterStatus> = {}): HotWaterStatus {
  return {
    state: 'off', want: false, reason: 'idle', text: 'Off: nothing is charging', mode: 'auto', override_until: null, override_minutes: 0,
    on_shore: false, pending: false, problems: [], events: [], ...over,
  }
}

const buttons = () => ['1 h', '2 h', 'Off', 'Auto'].map((name) => screen.getByRole('button', { name }))

describe('Hot Water tile', () => {
  it('keeps the four buttons two by two at the narrowest width', () => {
    const { container } = render(<HotWaterTile status={status()} />)
    expect(container.querySelector('.\\@container')).not.toBeNull()
    const row = screen.getByRole('button', { name: '1 h' }).parentElement!
    expect(row.className).toContain('grid-cols-4')
    expect(row.className).toContain('@max-2xs:grid-cols-2')
    expect(buttons()).toHaveLength(4)
  })

  it('says Not set up and offers Set up when no relay is chosen', () => {
    const onOpenSetup = vi.fn()
    render(<HotWaterTile status={status({ state: 'not_set_up', reason: 'not_set_up', text: 'Not set up' })} onOpenSetup={onOpenSetup} />)
    expect(screen.getByText(/Not set up\./)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Set up' }))
    expect(onOpenSetup).toHaveBeenCalled()
    for (const b of buttons()) expect(b).toBeDisabled()
  })

  it('has no Set up button on the wall display, and says where the setting is', () => {
    render(<HotWaterTile status={status({ state: 'not_set_up', reason: 'not_set_up', text: 'Not set up' })} />)
    expect(screen.queryByRole('button', { name: 'Set up' })).toBeNull()
    expect(screen.getByText("Not set up. Choose the heater's switch under Settings > Hot water.")).toBeInTheDocument()
  })

  it('offers no Set up once the heater is set up', () => {
    render(<HotWaterTile status={status()} onOpenSetup={() => {}} />)
    expect(screen.queryByRole('button', { name: 'Set up' })).toBeNull()
  })

  it('shows Auto pressed, On in the header and the reason', () => {
    render(<HotWaterTile status={status({ state: 'on', want: true, reason: 'shore', text: 'On: shore power' })} />)
    expect(screen.getByText('On', { selector: 'span.font-semibold' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Auto' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('button', { name: 'Off' })).toHaveAttribute('aria-pressed', 'false')
    expect(screen.getByTestId('hot-water-reason')).toHaveTextContent('Shore power')
  })

  it('shows manual On until the boat-time end and presses 2 h', () => {
    render(
      <HotWaterTile
        status={status({ state: 'on', mode: 'on', mode_source: 'operator', override_until: '2026-12-01T03:30:00Z', override_minutes: 120, text: 'On: switched on by hand until 03:30' })}
        timeZone="UTC"
      />,
    )
    expect(screen.getByTestId('hot-water-reason')).toHaveTextContent('On by hand until 3.30 AM')
    expect(screen.getByRole('button', { name: '2 h' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('button', { name: '1 h' })).toHaveAttribute('aria-pressed', 'false')
  })

  it('marks 1 h or 2 h from the length the server reports, so a reload keeps it', () => {
    const { rerender } = render(<HotWaterTile status={status({ state: 'on', mode: 'on', override_until: '2026-12-01T03:30:00Z', override_minutes: 60 })} timeZone="UTC" />)
    expect(screen.getByRole('button', { name: '1 h' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('button', { name: '2 h' })).toHaveAttribute('aria-pressed', 'false')
    rerender(<HotWaterTile status={status({ state: 'on', mode: 'on', override_until: '2026-12-01T03:30:00Z', override_minutes: 45 })} timeZone="UTC" />)
    expect(screen.getByRole('button', { name: '1 h' })).toHaveAttribute('aria-pressed', 'false')
    expect(screen.getByRole('button', { name: '2 h' })).toHaveAttribute('aria-pressed', 'false')
  })

  it('shows the relay reading as On or Off when the heater is unavailable, with the amber dot', () => {
    const { rerender } = render(<HotWaterTile status={status({ state: 'unavailable', relay_on: true })} />)
    expect(screen.getByText('On', { selector: 'span.font-semibold' })).toBeInTheDocument()
    expect(screen.getByTestId('hot-water-dot').className).toContain('bg-amber-500/70')
    rerender(<HotWaterTile status={status({ state: 'unavailable', relay_on: false })} />)
    expect(screen.getByText('Off', { selector: 'span.font-semibold' })).toBeInTheDocument()
    rerender(<HotWaterTile status={status({ state: 'unavailable', relay_on: null })} />)
    expect(screen.getByText('--', { selector: 'span.font-semibold' })).toBeInTheDocument()
  })

  it('says Starting while the server has no reason yet', () => {
    const { rerender } = render(<HotWaterTile status={status({ state: 'starting', text: '' })} />)
    expect(screen.getByTestId('hot-water-reason')).toHaveTextContent('Starting…')
    rerender(<HotWaterTile status={status({ state: 'off', text: '' })} />)
    expect(screen.getByTestId('hot-water-reason')).toHaveTextContent('Starting…')
  })

  it('keeps the dot neutral until the heater is known, and amber only for unknown and unavailable', () => {
    const dot = () => screen.getByTestId('hot-water-dot').className
    const { rerender } = render(<HotWaterTile status={null} />)
    expect(dot()).toContain('bg-muted-foreground/40')
    for (const state of ['starting', 'not_set_up'] as const) {
      rerender(<HotWaterTile status={status({ state })} />)
      expect(dot()).toContain('bg-muted-foreground/40')
    }
    for (const state of ['unknown', 'unavailable'] as const) {
      rerender(<HotWaterTile status={status({ state })} />)
      expect(dot()).toContain('bg-amber-500')
    }
  })

  it('tells the operator to press Auto after a manual Off on shore', () => {
    render(<HotWaterTile status={status({ mode: 'off', mode_source: 'operator', on_shore: true, text: 'Off: switched off by hand' })} />)
    expect(screen.getByTestId('hot-water-reason')).toHaveTextContent('Off by hand – press Auto to resume')
    expect(screen.getByRole('button', { name: 'Off' })).toHaveAttribute('aria-pressed', 'true')
  })

  it('shows the problem text when the heater is unavailable', () => {
    render(
      <HotWaterTile
        status={status({
          state: 'unavailable', text: "Off: the relay doesn't take commands",
          problems: [{ id: 'hot-water-relay', title: 'Hot Water Switch', body: 'SignalK does not accept commands for the hot water switch.' }],
        })}
      />,
    )
    expect(screen.getByTestId('hot-water-reason')).toHaveTextContent("The relay doesn't take commands")
    expect(screen.getByText('SignalK does not accept commands for the hot water switch.')).toBeInTheDocument()
    for (const b of buttons()) expect(b).toBeDisabled()
  })

  it('shows the tank temperature in degrees C for a metric boat, only when a sensor is fitted', () => {
    render(<HotWaterTile status={status({ has_temperature_sensor: true, water_temperature: 331.15 })} distanceUnits="metric" />)
    expect(screen.getByTestId('hot-water-tank')).toHaveTextContent('Tank 58 °C')
  })

  it('shows the tank temperature in degrees F when the operator chose imperial', () => {
    render(<HotWaterTile status={status({ has_temperature_sensor: true, water_temperature: 331.15 })} distanceUnits="imperial" />)
    expect(screen.getByTestId('hot-water-tank')).toHaveTextContent('Tank 136 °F')
  })

  it('shows a dash for a fitted sensor with no reading', () => {
    render(<HotWaterTile status={status({ has_temperature_sensor: true, water_temperature: null })} />)
    expect(screen.getByTestId('hot-water-tank')).toHaveTextContent('Tank --')
  })

  it('shows no tank line at all when no sensor is fitted', () => {
    const { rerender } = render(<HotWaterTile status={status({ has_temperature_sensor: false, water_temperature: null })} />)
    expect(screen.queryByTestId('hot-water-tank')).toBeNull()
    expect(screen.queryByText(/Tank/)).toBeNull()
    // A server that does not say (an older one) is the same as none fitted.
    rerender(<HotWaterTile status={status()} />)
    expect(screen.queryByText(/Tank/)).toBeNull()
  })

  it('shows no tank line while the heater is not set up', () => {
    render(<HotWaterTile status={status({ state: 'not_set_up', has_temperature_sensor: false })} />)
    expect(screen.queryByText(/Tank/)).toBeNull()
  })

  it('shows a heater on a circuit as unavailable, with the reason and no working buttons', () => {
    render(
      <HotWaterTile
        status={status({
          state: 'unavailable', relay_on: false,
          problems: [{ id: 'hot-water-circuit', title: 'Hot Water Heater On A Circuit', body: 'Hot water heater is a circuit, and switching it would switch everything on it. Helmcentral leaves it alone.' }],
        })}
      />,
    )
    expect(screen.getByText(/is a circuit, and switching it would switch everything on it/)).toBeInTheDocument()
    expect(screen.getByTestId('hot-water-dot').className).toContain('bg-amber-500/70')
    for (const b of buttons()) expect(b).toBeDisabled()
  })

  it('shows the pending press on the pressed button and holds the others', () => {
    render(<HotWaterTile status={status()} pending="2h" />)
    expect(screen.getByRole('button', { name: '2 h' })).toHaveAttribute('aria-busy', 'true')
    for (const b of buttons()) expect(b).toBeDisabled()
    // Nothing flips before the server answers.
    expect(screen.getByRole('button', { name: 'Auto' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('button', { name: '2 h' })).toHaveAttribute('aria-pressed', 'false')
  })

  it('shows state but no working buttons to a read-only session', () => {
    const onPress = vi.fn()
    render(<HotWaterTile status={status({ state: 'on', mode: 'auto' })} readOnly onPress={onPress} />)
    for (const b of buttons()) expect(b).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Off' }))
    expect(onPress).not.toHaveBeenCalled()
    expect(screen.getByRole('button', { name: 'Auto' })).toHaveAttribute('aria-pressed', 'true')
  })

  it('lists the recent changes with who made them', async () => {
    render(
      <HotWaterTile
        status={status({
          events: [
            { id: 3, at: '2026-12-01T01:00:00Z', kind: 'outside', text: 'The heater was switched on outside Helmcentral. It stays on for 1 hour.' },
            { id: 2, at: '2026-12-01T00:30:00Z', kind: 'manual_off', text: 'Switched off by hand.' },
            { id: 1, at: '2026-12-01T00:00:00Z', kind: 'on', text: 'Heater switched on. On: shore power' },
          ],
        })}
        timeZone="UTC"
      />,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Recent hot water changes' }))
    const list = await screen.findByRole('list')
    const rows = within(list).getAllByRole('listitem')
    expect(rows).toHaveLength(3)
    expect(rows[0]).toHaveTextContent('Outside')
    expect(rows[1]).toHaveTextContent('Helm')
    expect(rows[2]).toHaveTextContent('Auto')
    expect(rows[2]).toHaveTextContent('Heater switched on – shore power')
  })
})

describe('Live Hot Water tile', () => {
  afterEach(() => vi.useRealTimers())

  const fetchMock = vi.fn()
  beforeEach(() => {
    resetQueryStore()
    fetchMock.mockReset()
    vi.stubGlobal('fetch', fetchMock)
  })

  it('waits for the server to confirm a press before it shows it', async () => {
    let answer: (r: unknown) => void = () => {}
    fetchMock.mockImplementation((_url: string, init?: RequestInit) => {
      if (init?.method === 'PUT') return new Promise((resolve) => { answer = resolve })
      return Promise.resolve({ ok: true, status: 200, json: async () => status() })
    })
    render(<LiveHotWaterTile readOnly={false} />)
    await screen.findByRole('button', { name: 'Auto' })
    await waitFor(() => expect(screen.getByRole('button', { name: 'Auto' })).toHaveAttribute('aria-pressed', 'true'))

    fireEvent.click(screen.getByRole('button', { name: '1 h' }))
    await waitFor(() => expect(screen.getByRole('button', { name: '1 h' })).toHaveAttribute('aria-busy', 'true'))
    const put = fetchMock.mock.calls.find(([, init]) => init?.method === 'PUT')!
    expect(JSON.parse(String(put[1].body))).toEqual({ mode: 'on', minutes: 60 })
    expect(screen.getByRole('button', { name: 'Auto' })).toHaveAttribute('aria-pressed', 'true')

    answer({ ok: true, status: 200, json: async () => status({ state: 'on', mode: 'on', mode_source: 'operator', override_until: '2026-12-01T03:30:00Z', override_minutes: 60 }) })
    await waitFor(() => expect(screen.getByRole('button', { name: '1 h' })).toHaveAttribute('aria-pressed', 'true'))
    expect(screen.getByRole('button', { name: 'Auto' })).toHaveAttribute('aria-pressed', 'false')
  })

  it('leaves the tile as it was and says why when a press fails', async () => {
    fetchMock.mockImplementation((_url: string, init?: RequestInit) => {
      if (init?.method === 'PUT') return Promise.resolve({ ok: false, status: 409, json: async () => ({ error: 'Choose the hot water heater relay first, under Settings > Hot water or with Set up on the Hot Water tile.' }) })
      return Promise.resolve({ ok: true, status: 200, json: async () => status() })
    })
    render(<LiveHotWaterTile readOnly={false} />)
    await waitFor(() => expect(screen.getByRole('button', { name: 'Off' })).not.toBeDisabled())
    fireEvent.click(screen.getByRole('button', { name: 'Off' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Choose the hot water heater relay')
    expect(screen.getByRole('button', { name: 'Auto' })).toHaveAttribute('aria-pressed', 'true')
  })

  it('clears a press error when a later status poll succeeds', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    fetchMock.mockImplementation((_url: string, init?: RequestInit) => {
      if (init?.method === 'PUT') return Promise.resolve({ ok: false, status: 500, json: async () => ({ error: 'The switch is busy.' }) })
      return Promise.resolve({ ok: true, status: 200, json: async () => status() })
    })
    render(<LiveHotWaterTile readOnly={false} />)
    await waitFor(() => expect(screen.getByRole('button', { name: 'Off' })).not.toBeDisabled())
    fireEvent.click(screen.getByRole('button', { name: 'Off' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('The switch is busy.')
    await vi.advanceTimersByTimeAsync(11_000)
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull())
  })

  it('gives up on a press the server never answers after 15 seconds', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    fetchMock.mockImplementation((_url: string, init?: RequestInit) => {
      if (init?.method === 'PUT') return new Promise(() => {})
      return Promise.resolve({ ok: true, status: 200, json: async () => status() })
    })
    render(<LiveHotWaterTile readOnly={false} />)
    await waitFor(() => expect(screen.getByRole('button', { name: 'Off' })).not.toBeDisabled())
    fireEvent.click(screen.getByRole('button', { name: 'Off' }))
    await waitFor(() => expect(screen.getByRole('button', { name: 'Off' })).toHaveAttribute('aria-busy', 'true'))
    await vi.advanceTimersByTimeAsync(14_000)
    expect(screen.getByRole('button', { name: 'Off' })).toHaveAttribute('aria-busy', 'true')
    await vi.advanceTimersByTimeAsync(2_000)
    expect(await screen.findByRole('alert')).toHaveTextContent(/didn't answer/i)
    await waitFor(() => expect(screen.getByRole('button', { name: 'Off' })).not.toHaveAttribute('aria-busy'))
  })
})
