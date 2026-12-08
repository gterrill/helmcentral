import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { HotWaterSetupDialog } from '@/components/hot-water-setup-dialog'
import { useHotWater } from '@/hooks/use-hot-water'
import { resetQueryStore } from '@/lib/api-query'
import type { HotWaterSetupView } from '@/lib/hot-water'

vi.mock('@/hooks/use-signalk-paths', () => ({
  useSignalKPaths: () => ({
    paths: [
      { path: 'electrical.switches.gx.gxInternalRelay1.state' },
      { path: 'electrical.switches.gx.gxInternalRelay2.state' },
      { path: 'electrical.switches.gx.gxInternalRelay3.state' },
    ],
    loading: false,
    error: null,
  }),
}))
vi.mock('@/hooks/use-vessel-discovery', () => ({
  useVesselDiscovery: () => ({
    loading: false,
    discovery: {
      connected: true,
      detectors: {},
      groups: [{ kind: 'solar', mappable: true, rows: [
        { source: 'electrical.solar.288', instance: '288', bus_name: 'BlueSolar port', charger_input: false, charger_input_mark: 'none', can_mark: false, reporting: true, metrics: [], item: null },
      ] }],
    },
  }),
}))
vi.mock('@/hooks/use-vessel-state', () => ({
  useVesselStateSelector: (select: (state: { timeZone: string | null }) => unknown) => select({ timeZone: 'UTC' }),
}))

const setup: HotWaterSetupView = {
  hot_water_heater: '', heater_name: '', heater_source: '', solar_items_to_watch: [],
  on_after_minutes: 5, off_after_minutes: 10, min_off_minutes: 15, morning_time: '07:00', morning_run_minutes: 60,
  floor_percent: 50, manual_run_minutes: 60, shore_gone_seconds: 60, stale_after_minutes: 10,
}

// The switch items the boat already has: the heater is one of these.
const switchItems = [
  { id: 'solar-roof', name: 'BlueSolar port', sources: { solar: 'electrical.solar.288' } },
  { id: 'item-1', name: 'Hot water heater', sources: { switch: 'electrical.switches.gx.gxInternalRelay1' } },
  { id: 'item-2', name: 'Immersion heater', sources: { switch: 'electrical.switches.gx.gxInternalRelay2' } },
]

const fetchMock = vi.fn()
let putBodies: unknown[]
let putResponse: () => { ok: boolean; status: number; json: () => Promise<unknown> }

beforeEach(() => {
  resetQueryStore()
  putBodies = []
  putResponse = () => ({ ok: true, status: 200, json: async () => ({ ...setup }) })
  fetchMock.mockReset()
  fetchMock.mockImplementation((url: string, init?: RequestInit) => {
    if (String(url).endsWith('/api/hot-water/setup')) {
      if (init?.method === 'PUT') {
        putBodies.push(JSON.parse(String(init.body)))
        return Promise.resolve(putResponse())
      }
      return Promise.resolve({ ok: true, status: 200, json: async () => ({ ...setup }) })
    }
    if (String(url).includes('/api/inventory/equipment')) {
      return Promise.resolve({ ok: true, status: 200, json: async () => ({ items: switchItems }) })
    }
    return Promise.resolve({ ok: false, status: 404, json: async () => ({}) })
  })
  vi.stubGlobal('fetch', fetchMock)
})

const relay = () => screen.findByLabelText('Hot water heater switch')

describe('Hot water setup dialog', () => {
  it('says the settings are shared by every Hot Water tile and by Mate', async () => {
    render(<HotWaterSetupDialog open canAdmin onClose={() => {}} />)
    expect(await screen.findByText('Set up the hot water heater')).toBeInTheDocument()
    expect(screen.getByText(/shared by every Hot Water tile and by Mate/)).toBeInTheDocument()
  })

  it('renders nothing while closed', () => {
    render(<HotWaterSetupDialog open={false} canAdmin onClose={() => {}} />)
    expect(screen.queryByText('Set up the hot water heater')).toBeNull()
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('saves the whole setup with its own Save and closes', async () => {
    const onClose = vi.fn()
    render(<HotWaterSetupDialog open canAdmin onClose={onClose} />)
    await screen.findByRole('option', { name: 'Immersion heater · electrical.switches.gx.gxInternalRelay2' })
    fireEvent.change(await relay(), { target: { value: 'item-2' } })
    fireEvent.click(screen.getByRole('checkbox', { name: 'BlueSolar port' }))
    fireEvent.change(screen.getByLabelText('House bank floor'), { target: { value: '40' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(putBodies).toHaveLength(1)
    expect(putBodies[0]).toMatchObject({
      hot_water_heater: 'item-2',
      solar_items_to_watch: ['solar-roof'],
      floor_percent: 40,
      on_after_minutes: 5,
    })
    // The name and source come back with the setup; a save never sends them.
    expect(putBodies[0]).not.toHaveProperty('heater_name')
    expect(putBodies[0]).not.toHaveProperty('heater_source')
  })

  it('never sends the sensor it was shown', async () => {
    const withSensor: HotWaterSetupView = { ...setup, hot_water_heater: 'item-2', heater_name: 'Immersion heater', heater_source: 'electrical.switches.gx.gxInternalRelay2', heater_temperature_source: 'environment.venus.24' }
    fetchMock.mockImplementation((url: string, init?: RequestInit) => {
      if (String(url).endsWith('/api/hot-water/setup')) {
        if (init?.method === 'PUT') {
          putBodies.push(JSON.parse(String(init.body)))
          return Promise.resolve({ ok: true, status: 200, json: async () => ({ ...withSensor }) })
        }
        return Promise.resolve({ ok: true, status: 200, json: async () => ({ ...withSensor }) })
      }
      if (String(url).includes('/api/inventory/equipment')) {
        return Promise.resolve({ ok: true, status: 200, json: async () => ({ items: switchItems }) })
      }
      return Promise.resolve({ ok: false, status: 404, json: async () => ({}) })
    })
    const onClose = vi.fn()
    render(<HotWaterSetupDialog open canAdmin onClose={onClose} />)
    expect(await screen.findByTestId('hot-water-sensor')).toHaveTextContent('Temperature sensor: environment.venus.24')
    fireEvent.change(screen.getByLabelText('House bank floor'), { target: { value: '40' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(putBodies).toHaveLength(1)
    expect(putBodies[0]).toMatchObject({ hot_water_heater: 'item-2', floor_percent: 40 })
    expect(putBodies[0]).not.toHaveProperty('heater_temperature_source')
    expect(putBodies[0]).not.toHaveProperty('heater_name')
  })

  it('sends a switch chosen from the boat with the save, so the server makes its item, and makes none on cancel', async () => {
    const onClose = vi.fn()
    const { unmount } = render(<HotWaterSetupDialog open canAdmin onClose={onClose} />)
    await screen.findByRole('option', { name: 'electrical.switches.gx.gxInternalRelay3' })
    fireEvent.change(await relay(), { target: { value: 'source:electrical.switches.gx.gxInternalRelay3' } })
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(putBodies).toHaveLength(0)
    expect(fetchMock.mock.calls.some(([, init]) => (init as RequestInit | undefined)?.method === 'POST')).toBe(false)
    unmount()

    render(<HotWaterSetupDialog open canAdmin onClose={onClose} />)
    await screen.findByRole('option', { name: 'electrical.switches.gx.gxInternalRelay3' })
    fireEvent.change(await relay(), { target: { value: 'source:electrical.switches.gx.gxInternalRelay3' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(putBodies).toHaveLength(1))
    expect(putBodies[0]).toMatchObject({ hot_water_heater: '', hot_water_heater_source: 'electrical.switches.gx.gxInternalRelay3' })
  })

  it('refreshes the tile\'s status after a save, so it leaves "Not set up" at once', async () => {
    let state = 'not_set_up'
    fetchMock.mockImplementation((url: string, init?: RequestInit) => {
      if (String(url).endsWith('/api/hot-water/setup')) {
        if (init?.method === 'PUT') {
          state = 'off'
          return Promise.resolve({ ok: true, status: 200, json: async () => ({ ...setup }) })
        }
        return Promise.resolve({ ok: true, status: 200, json: async () => ({ ...setup }) })
      }
      if (String(url).endsWith('/api/hot-water')) {
        return Promise.resolve({ ok: true, status: 200, json: async () => ({ state, events: [], problems: [] }) })
      }
      if (String(url).includes('/api/inventory/equipment')) {
        return Promise.resolve({ ok: true, status: 200, json: async () => ({ items: switchItems }) })
      }
      return Promise.resolve({ ok: false, status: 404, json: async () => ({}) })
    })
    function Status() {
      const { status } = useHotWater()
      return <span data-testid="state">{status?.state ?? 'none'}</span>
    }
    render(<><Status /><HotWaterSetupDialog open canAdmin onClose={() => {}} /></>)
    await waitFor(() => expect(screen.getByTestId('state')).toHaveTextContent('not_set_up'))
    await screen.findByRole('option', { name: 'Immersion heater · electrical.switches.gx.gxInternalRelay2' })
    fireEvent.change(await relay(), { target: { value: 'item-2' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(screen.getByTestId('state')).toHaveTextContent('off'))
  })

  it('has nothing to save until something changes', async () => {
    render(<HotWaterSetupDialog open canAdmin onClose={() => {}} />)
    await relay()
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
  })

  it('cancels without a request', async () => {
    const onClose = vi.fn()
    render(<HotWaterSetupDialog open canAdmin onClose={onClose} />)
    await screen.findByRole('option', { name: 'Immersion heater · electrical.switches.gx.gxInternalRelay2' })
    fireEvent.change(await relay(), { target: { value: 'item-2' } })
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(onClose).toHaveBeenCalled()
    expect(putBodies).toHaveLength(0)
  })

  it('shows a refused field under that field, stays open and writes nothing else', async () => {
    const message = "SignalK doesn't accept commands for that switch, so Helmcentral can't switch the heater with it."
    putResponse = () => ({ ok: false, status: 400, json: async () => ({ field: 'hot_water_heater', error: message }) })
    const onClose = vi.fn()
    render(<HotWaterSetupDialog open canAdmin onClose={onClose} />)
    await screen.findByRole('option', { name: 'Hot water heater · electrical.switches.gx.gxInternalRelay1' })
    fireEvent.change(await relay(), { target: { value: 'item-1' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    // Under the field, and in the line by the buttons.
    await waitFor(() => expect(screen.getAllByText(message).length).toBeGreaterThanOrEqual(2))
    expect(onClose).not.toHaveBeenCalled()
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
  })

  it('names a timing the server refused under that timing', async () => {
    const message = 'The morning run must last 1 to 480 minutes.'
    putResponse = () => ({ ok: false, status: 400, json: async () => ({ field: 'morning_run_minutes', error: message }) })
    render(<HotWaterSetupDialog open canAdmin onClose={() => {}} />)
    fireEvent.change(await screen.findByLabelText('Morning run length'), { target: { value: '30' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(screen.getAllByText(message).length).toBeGreaterThanOrEqual(2))
  })

  it('shows a value the page itself would refuse and does not send it', async () => {
    render(<HotWaterSetupDialog open canAdmin onClose={() => {}} />)
    fireEvent.change(await screen.findByLabelText('Charging before it comes on'), { target: { value: '500' } })
    expect(screen.getByText(/must be a whole number, 1 to 120 minutes/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
    expect(putBodies).toHaveLength(0)
  })

  it('is read only for a sign-in that is not an admin, and says who can change it', async () => {
    const onClose = vi.fn()
    render(<HotWaterSetupDialog open canAdmin={false} onClose={onClose} />)
    expect(await relay()).toBeDisabled()
    expect(screen.getByLabelText('House bank floor')).toBeDisabled()
    expect(await screen.findByRole('checkbox', { name: 'BlueSolar port' })).toHaveAttribute('aria-disabled', 'true')
    expect(screen.getByText('Only an admin can change these settings.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Save' })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Done' }))
    expect(onClose).toHaveBeenCalled()
    expect(putBodies).toHaveLength(0)
  })

  it('reports a failed read instead of an empty form', async () => {
    fetchMock.mockImplementation(() => Promise.resolve({ ok: false, status: 500, json: async () => ({ error: 'The hot water setup can’t be read. See Settings > Logs.' }) }))
    render(<HotWaterSetupDialog open canAdmin onClose={() => {}} />)
    expect(await screen.findByText(/can’t be read/)).toBeInTheDocument()
    expect(screen.queryByLabelText('Hot water heater switch')).toBeNull()
  })
})
