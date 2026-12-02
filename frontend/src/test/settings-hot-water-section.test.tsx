import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { HotWaterSettingsProvider, useHotWaterSettingsFormContext } from '@/components/settings/hot-water-settings-context'
import { HotWaterSection } from '@/components/settings/sections/hot-water-section'
import { ApiError } from '@/lib/api-query'

const saveMock = vi.hoisted(() => vi.fn().mockResolvedValue(undefined))

vi.mock('@/hooks/use-hot-water', () => {
  const setup = {
    hot_water_heater: 'item-2', heater_name: 'Immersion heater', heater_source: 'electrical.switches.gx.gxInternalRelay2', solar_chargers_to_watch: ['288'],
    on_after_minutes: 5, off_after_minutes: 10, min_off_minutes: 15, morning_time: '07:00', morning_run_minutes: 60,
    floor_percent: 50, manual_run_minutes: 60, shore_gone_seconds: 60, stale_after_minutes: 10,
  }
  return {
    useHotWaterSetup: () => ({ setup, error: null }),
    saveHotWaterSetup: saveMock,
  }
})
vi.mock('@/hooks/use-inventory', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/use-inventory')>()),
  useEquipment: () => ({
    items: [
      { id: 'item-1', name: 'Hot water heater', signalk_source: 'electrical.switches.gx.gxInternalRelay1', source_kind: 'switch' },
      { id: 'item-2', name: 'Immersion heater', signalk_source: 'electrical.switches.gx.gxInternalRelay2', source_kind: 'switch' },
    ],
  }),
}))
vi.mock('@/hooks/use-signalk-paths', () => ({
  useSignalKPaths: () => ({
    paths: [{ path: 'electrical.switches.gx.gxInternalRelay1.state' }, { path: 'electrical.switches.gx.gxInternalRelay2.state' }],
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
        { source: 'electrical.solar.289', instance: '289', bus_name: '', charger_input: false, charger_input_mark: 'none', can_mark: false, reporting: true, metrics: [], item: null },
      ] }],
    },
  }),
}))
vi.mock('@/hooks/use-vessel-state', () => ({
  useVesselStateSelector: (select: (state: { timeZone: string | null }) => unknown) => select({ timeZone: 'UTC' }),
}))

function Probe() {
  const { dirty, save, reset, update } = useHotWaterSettingsFormContext()
  return (
    <div>
      <span data-testid="dirty">{String(dirty)}</span>
      <button onClick={() => update({ solar_chargers_to_watch: ['288', '289'] })}>chargers 288 289</button>
      <button onClick={() => update({ solar_chargers_to_watch: ['289', '288'] })}>chargers 289 288</button>
      <button onClick={() => void save().catch(() => undefined)}>save</button>
      <button onClick={reset}>reset</button>
    </div>
  )
}

function renderSection() {
  return render(
    <HotWaterSettingsProvider>
      <HotWaterSection />
      <Probe />
    </HotWaterSettingsProvider>,
  )
}

const input = (id: string) => document.querySelector(`#hot-water-${id}`) as HTMLInputElement

describe('Settings -> Hot water', () => {
  beforeEach(() => saveMock.mockClear())

  it('shows every timing and threshold the server holds', () => {
    renderSection()
    expect(input('morning_time')).toHaveValue('07:00')
    expect(input('on_after_minutes')).toHaveValue(5)
    expect(input('off_after_minutes')).toHaveValue(10)
    expect(input('min_off_minutes')).toHaveValue(15)
    expect(input('morning_run_minutes')).toHaveValue(60)
    expect(input('floor_percent')).toHaveValue(50)
    expect(input('manual_run_minutes')).toHaveValue(60)
    expect(input('shore_gone_seconds')).toHaveValue(60)
    expect(input('stale_after_minutes')).toHaveValue(10)
  })

  it('holds the heater switch and the solar chargers beside the timings', () => {
    renderSection()
    expect(screen.getByLabelText('Hot water heater switch')).toHaveValue('item-2')
    expect(screen.getByRole('checkbox', { name: 'BlueSolar port' })).toBeChecked()
    expect(screen.getByRole('checkbox', { name: 'Solar charger 289' })).not.toBeChecked()
  })

  it('has no Save button of its own: an edit makes the page dirty and saving writes it once', async () => {
    renderSection()
    expect(screen.getByTestId('dirty')).toHaveTextContent('false')
    fireEvent.change(input('floor_percent'), { target: { value: '40' } })
    fireEvent.change(input('morning_time'), { target: { value: '06:30' } })
    fireEvent.change(screen.getByLabelText('Hot water heater switch'), { target: { value: 'item-1' } })
    fireEvent.click(screen.getByRole('checkbox', { name: 'Solar charger 289' }))
    expect(screen.getByTestId('dirty')).toHaveTextContent('true')
    fireEvent.click(screen.getByText('save'))
    await waitFor(() => expect(saveMock).toHaveBeenCalledTimes(1))
    expect(saveMock.mock.calls[0][0]).toMatchObject({
      floor_percent: 40,
      morning_time: '06:30',
      on_after_minutes: 5,
      hot_water_heater: 'item-1',
      solar_chargers_to_watch: ['288', '289'],
    })
    await waitFor(() => expect(screen.getByTestId('dirty')).toHaveTextContent('false'))
  })

  it('treats the solar chargers as a set: the same ones in another order are no change', async () => {
    renderSection()
    fireEvent.click(screen.getByText('chargers 288 289'))
    expect(screen.getByTestId('dirty')).toHaveTextContent('true')
    fireEvent.click(screen.getByText('save'))
    await waitFor(() => expect(screen.getByTestId('dirty')).toHaveTextContent('false'))
    fireEvent.click(screen.getByText('chargers 289 288'))
    expect(screen.getByTestId('dirty')).toHaveTextContent('false')
  })

  it('shows a field the server refused under that field, and lets the next save try again', async () => {
    saveMock.mockRejectedValueOnce(new ApiError("SignalK doesn't accept commands for that switch.", 400, undefined, { field: 'hot_water_heater', error: "SignalK doesn't accept commands for that switch." }))
    renderSection()
    fireEvent.change(screen.getByLabelText('Hot water heater switch'), { target: { value: 'item-1' } })
    fireEvent.click(screen.getByText('save'))
    expect(await screen.findByText("SignalK doesn't accept commands for that switch.")).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Hot water heater switch'), { target: { value: 'item-2' } })
    expect(screen.queryByText("SignalK doesn't accept commands for that switch.")).toBeNull()
  })

  it('names a value the server would refuse and does not save it', async () => {
    renderSection()
    fireEvent.change(input('on_after_minutes'), { target: { value: '500' } })
    expect(screen.getByText(/must be a whole number, 1 to 120 minutes/)).toBeInTheDocument()
    fireEvent.click(screen.getByText('save'))
    await Promise.resolve()
    expect(saveMock).not.toHaveBeenCalled()
  })

  it('puts the draft back on reset', () => {
    renderSection()
    fireEvent.change(input('min_off_minutes'), { target: { value: '30' } })
    fireEvent.click(screen.getByText('reset'))
    expect(input('min_off_minutes')).toHaveValue(15)
    expect(screen.getByTestId('dirty')).toHaveTextContent('false')
  })
})
