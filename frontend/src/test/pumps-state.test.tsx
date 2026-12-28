import { act, fireEvent, render, renderHook, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { LivePumpControl } from '@/components/pump-control'
import { LiveTanksTile } from '@/components/tanks-tile'
import { usePump, usePumpsState } from '@/hooks/use-pumps-state'
import { resetQueryStore } from '@/lib/api-query'

import { json, pump } from './fixtures/pumps'
import { installFakeTelemetryStream } from './helpers/fake-telemetry-stream'

const stream = installFakeTelemetryStream()

const TANKS = {
  tanks: [{
    id: 'tank-1', label: 'Black water PORT', category: 'blackWater', kind: 'waste', level_percent: 45,
    warn_percent: 80, alarm_percent: 90, alarms_off: false,
  }],
}

beforeEach(() => {
  vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(json({ runs: [] }))))
})

afterEach(() => {
  resetQueryStore()
  vi.unstubAllGlobals()
})

describe('pumps store', () => {
  it('is loading, with no pumps, before the first event', () => {
    const { result } = renderHook(() => usePumpsState())
    expect(result.current.loading).toBe(true)
    expect(result.current.pumps).toEqual([])
    expect(result.current.live).toBe(false)
  })

  it('holds the pumps the event lists, and reads live once the stream is connected', () => {
    const { result } = renderHook(() => usePumpsState())
    stream.emit('pumps-state', { pumps: [pump()], error: '' })
    expect(result.current.loading).toBe(false)
    expect(result.current.pumps.map((p) => p.item_id)).toEqual(['pump-1'])
    expect(result.current.live).toBe(true)
    expect(result.current.error).toBeNull()
  })

  it('carries the reason the pumps cannot be listed', () => {
    const { result } = renderHook(() => usePumpsState())
    stream.emit('pumps-state', { pumps: [], error: "Can't read the switches." })
    expect(result.current.error).toBe("Can't read the switches.")
  })

  it('stops reading live when the stream is lost', () => {
    const { result } = renderHook(() => usePumpsState())
    stream.emit('pumps-state', { pumps: [pump()], error: '' })
    stream.error({ closed: true })
    expect(result.current.live).toBe(false)
  })

  it('keeps a pump that reads the same', () => {
    const { result } = renderHook(() => usePump('pump-1'))
    stream.emit('pumps-state', { pumps: [pump()], error: '' })
    const first = result.current.pump
    stream.emit('pumps-state', { pumps: [pump()], error: '' })
    expect(result.current.pump).toBe(first)
  })

  it('finds one pump by item id, and null for another', () => {
    const { result } = renderHook(() => [usePump('pump-1').pump, usePump('nope').pump] as const)
    stream.emit('pumps-state', { pumps: [pump()], error: '' })
    expect(result.current[0]?.name).toBe('Macerator port')
    expect(result.current[1]).toBeNull()
  })

  it('ignores a pump record that is malformed', () => {
    const { result } = renderHook(() => usePumpsState())
    stream.emit('pumps-state', { pumps: [{ item_id: 'x' }, pump()], error: '' })
    expect(result.current.pumps.map((p) => p.item_id)).toEqual(['pump-1'])
  })
})

describe('the pump on its own equipment page', () => {
  it('shows the same panel, with no tank on the tile at all', async () => {
    render(<LivePumpControl itemId="pump-1" readOnly={false} />)
    stream.emit('pumps-state', { pumps: [pump({ state: 'on', pumping: true, run: { started_by: 'helmcentral', elapsed_s: 4, stops_in_s: 116 } })], error: '' })
    expect(screen.getByText('Pumping. Stops in 1 min 56 s.')).toBeInTheDocument()
    expect(screen.getByText('Recent runs')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Stop' }))
    expect(vi.mocked(fetch).mock.calls.some(([url, init]) => String(url).endsWith('/api/pumps/pump-1/stop') && init?.method === 'POST')).toBe(true)
  })

  it('says nothing is known before the first event', () => {
    render(<LivePumpControl itemId="pump-1" readOnly={false} />)
    expect(screen.getByText('Waiting for the pump state…')).toBeInTheDocument()
  })

  it('points to the Pump section when the server does not list the pump', () => {
    render(<LivePumpControl itemId="pump-1" readOnly={false} />)
    stream.emit('pumps-state', { pumps: [], error: '' })
    expect(screen.getByText("This pump can't be controlled yet. Once it's saved with its switch and as part of its tank, Start appears here.")).toBeInTheDocument()
    expect(screen.queryByText(/isn't part of a tank/)).toBeNull()
    expect(screen.queryByText(/has no switch/)).toBeNull()
  })

  it('gives the reason the pumps cannot be listed', () => {
    render(<LivePumpControl itemId="pump-1" readOnly={false} />)
    stream.emit('pumps-state', { pumps: [], error: "Can't read the switches." })
    expect(screen.getByText("Can't read the switches.")).toBeInTheDocument()
  })
})

describe('the live Tanks tile', () => {
  const on = pump({ state: 'on', pumping: true, current_a: 8.2 })

  it('joins pumps to tanks by tank id and shows the amps and a power button', () => {
    render(<LiveTanksTile interactive readOnly={false} />)
    stream.emit('tanks-state', TANKS)
    stream.emit('pumps-state', { pumps: [on], error: '' })
    expect(screen.getByText('8.2 A')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Stop Macerator port' })).toBeInTheDocument()
  })

  it('shows the amps but no button when not interactive', () => {
    render(<LiveTanksTile interactive={false} readOnly={false} />)
    stream.emit('tanks-state', TANKS)
    stream.emit('pumps-state', { pumps: [on], error: '' })
    expect(screen.getByText('8.2 A')).toBeInTheDocument()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('does not join a pump whose tank id is empty to every tank', () => {
    render(<LiveTanksTile interactive readOnly={false} />)
    stream.emit('tanks-state', TANKS)
    stream.emit('pumps-state', { pumps: [{ ...on, tank_id: '' }], error: '' })
    expect(screen.queryByText('8.2 A')).toBeNull()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('stops showing the amps when the stream is lost', () => {
    render(<LiveTanksTile interactive readOnly={false} />)
    stream.emit('tanks-state', TANKS)
    stream.emit('pumps-state', { pumps: [on], error: '' })
    act(() => { stream.error({ closed: true }) })
    expect(screen.queryByText('8.2 A')).toBeNull()
  })

  it('sends a stop from the row, and reads no run history', () => {
    render(<LiveTanksTile interactive readOnly={false} />)
    stream.emit('tanks-state', TANKS)
    stream.emit('pumps-state', { pumps: [on], error: '' })
    const button = screen.getByRole('button', { name: 'Stop Macerator port' })
    fireEvent.pointerDown(button, { pointerId: 1, isPrimary: true, button: 0 })
    fireEvent.pointerUp(button, { pointerId: 1, isPrimary: true, button: 0 })
    expect(vi.mocked(fetch).mock.calls.some(([url, init]) => String(url).endsWith('/api/pumps/pump-1/stop') && init?.method === 'POST')).toBe(true)
    expect(vi.mocked(fetch).mock.calls.some(([url]) => String(url).includes('/runs'))).toBe(false)
  })
})
