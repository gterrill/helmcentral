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
  it('joins pumps to tanks by tank id and shows PUMPING', () => {
    render(<LiveTanksTile interactive readOnly={false} />)
    stream.emit('tanks-state', TANKS)
    stream.emit('pumps-state', { pumps: [pump({ state: 'on', pumping: true })], error: '' })
    expect(screen.getByText('PUMPING')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Black water PORT.*pump controls/i })).toBeInTheDocument()
  })

  it('shows PUMPING but no button when not interactive', () => {
    render(<LiveTanksTile interactive={false} readOnly={false} />)
    stream.emit('tanks-state', TANKS)
    stream.emit('pumps-state', { pumps: [pump({ state: 'on', pumping: true })], error: '' })
    expect(screen.getByText('PUMPING')).toBeInTheDocument()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('does not join a pump whose tank id is empty to every tank', () => {
    render(<LiveTanksTile interactive readOnly={false} />)
    stream.emit('tanks-state', TANKS)
    stream.emit('pumps-state', { pumps: [pump({ tank_id: '', state: 'on', pumping: true })], error: '' })
    expect(screen.queryByText('PUMPING')).toBeNull()
  })

  it('stops showing PUMPING when the stream is lost', () => {
    render(<LiveTanksTile interactive readOnly={false} />)
    stream.emit('tanks-state', TANKS)
    stream.emit('pumps-state', { pumps: [pump({ state: 'on', pumping: true })], error: '' })
    act(() => { stream.error({ closed: true }) })
    expect(screen.queryByText('PUMPING')).toBeNull()
  })

  it('opens the panel and sends a stop from it', async () => {
    render(<LiveTanksTile interactive readOnly={false} />)
    stream.emit('tanks-state', TANKS)
    stream.emit('pumps-state', { pumps: [pump({ state: 'on', pumping: true, run: { started_by: 'helmcentral', elapsed_s: 4, stops_in_s: 116 } })], error: '' })
    fireEvent.click(screen.getByRole('button', { name: /pump controls/i }))
    expect(await screen.findByText('Pumping. Stops in 1 min 56 s.')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Stop' }))
    expect(vi.mocked(fetch).mock.calls.some(([url, init]) => String(url).endsWith('/api/pumps/pump-1/stop') && init?.method === 'POST')).toBe(true)
  })
})
