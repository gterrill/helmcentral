import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { HotWaterSettingsProvider, useHotWaterSettingsFormContext } from '@/components/settings/hot-water-settings-context'
import { HotWaterSection } from '@/components/settings/sections/hot-water-section'
import { ApiError } from '@/lib/api-query'

const initialSetup = {
  hot_water_heater: 'item-2', heater_name: 'Immersion heater', heater_source: 'electrical.switches.gx.gxInternalRelay2', solar_items_to_watch: ['solar-roof'],
  on_after_minutes: 5, off_after_minutes: 10, min_off_minutes: 15, morning_time: '07:00', morning_run_minutes: 60,
  floor_percent: 50, manual_run_minutes: 60, shore_gone_seconds: 60, stale_after_minutes: 10,
}
// What the server holds now; a test swaps it to stand for a refetch.
const served = vi.hoisted(() => ({ setup: null as unknown as typeof initialSetup }))
// A save answers with the setup it was given, as the server does.
const saveMock = vi.hoisted(() => vi.fn((setup: Record<string, unknown>) => Promise.resolve({ ...setup, heater_name: '', heater_source: '' })))
// Holds the next save open; the returned function answers it.
function holdNextSave(): (view: unknown) => void {
  let finish: (view: unknown) => void = () => undefined
  saveMock.mockImplementationOnce(() => new Promise<{ heater_name: string; heater_source: string }>((resolve) => { finish = resolve as (view: unknown) => void }))
  return (view) => finish(view)
}

vi.mock('@/hooks/use-hot-water', () => ({
  useHotWaterSetup: () => ({ setup: served.setup, error: null }),
  saveHotWaterSetup: saveMock,
}))
vi.mock('@/hooks/use-inventory', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/use-inventory')>()),
  useEquipment: () => ({
    items: [
      { id: 'item-1', name: 'Hot water heater', signalk_source: 'electrical.switches.gx.gxInternalRelay1', source_kind: 'switch' },
      { id: 'item-2', name: 'Immersion heater', signalk_source: 'electrical.switches.gx.gxInternalRelay2', source_kind: 'switch' },
      { id: 'solar-roof', name: 'BlueSolar port', signalk_source: 'electrical.solar.288', source_kind: 'solar' },
      { id: 'solar-arch', name: 'Arch MPPT', signalk_source: 'electrical.solar.289', source_kind: 'solar' },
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
  const { dirty, save, reset, update, saving } = useHotWaterSettingsFormContext()
  return (
    <div>
      <span data-testid="dirty">{String(dirty)}</span>
      <span data-testid="saving">{String(saving)}</span>
      <button onClick={() => update({ solar_items_to_watch: ['solar-roof', 'solar-arch'] })}>chargers 288 289</button>
      <button onClick={() => update({ solar_items_to_watch: ['solar-arch', 'solar-roof'] })}>chargers 289 288</button>
      <button onClick={() => void save().catch(() => undefined)}>save</button>
      <button onClick={reset}>reset</button>
    </div>
  )
}

function Page() {
  return (
    <HotWaterSettingsProvider>
      <HotWaterSection />
      <Probe />
    </HotWaterSettingsProvider>
  )
}

function renderSection() {
  return render(<Page />)
}

const input = (id: string) => document.querySelector(`#hot-water-${id}`) as HTMLInputElement

describe('Settings -> Hot water', () => {
  beforeEach(() => {
    saveMock.mockClear()
    served.setup = { ...initialSetup }
  })

  it('keeps an edited field when the setup is read again, and takes the new value of the fields left alone', () => {
    const view = renderSection()
    fireEvent.change(input('floor_percent'), { target: { value: '40' } })
    // A refetch (a remount, a focus) hands the provider a new object.
    served.setup = { ...initialSetup, morning_time: '08:00' }
    view.rerender(<Page />)
    expect(input('floor_percent')).toHaveValue(40)
    expect(input('morning_time')).toHaveValue('08:00')
    expect(screen.getByTestId('dirty')).toHaveTextContent('true')
    // Reset goes to what the server now holds.
    fireEvent.click(screen.getByText('reset'))
    expect(input('floor_percent')).toHaveValue(50)
    expect(input('morning_time')).toHaveValue('08:00')
    // A clean draft follows a change made elsewhere.
    served.setup = { ...initialSetup, hot_water_heater: 'item-1' }
    view.rerender(<Page />)
    expect(screen.getByLabelText('Hot water heater switch')).toHaveValue('item-1')
    expect(screen.getByTestId('dirty')).toHaveTextContent('false')
  })

  it('is clean after saving a switch chosen from the boat, once the server names the item it made', async () => {
    const finish = holdNextSave()
    const view = renderSection()
    fireEvent.change(screen.getByLabelText('Hot water heater switch'), { target: { value: 'source:electrical.switches.gx.gxInternalRelay1' } })
    expect(screen.getByTestId('dirty')).toHaveTextContent('true')
    fireEvent.click(screen.getByText('save'))
    const answer = { ...initialSetup, hot_water_heater: 'item-1', heater_name: 'Hot water heater', heater_source: 'electrical.switches.gx.gxInternalRelay1' }
    // As in the app, the cache takes the answer (and the provider sees it) before the save call returns.
    served.setup = answer
    view.rerender(<Page />)
    finish(answer)
    await waitFor(() => expect(screen.getByLabelText('Hot water heater switch')).toHaveValue('item-1'))
    await waitFor(() => expect(screen.getByTestId('dirty')).toHaveTextContent('false'))
    expect(screen.getByLabelText('Hot water heater switch')).toHaveValue('item-1')
  })

  it('locks the fields while a save runs: an edit or a reset changes nothing, and the answer becomes the draft', async () => {
    const finish = holdNextSave()
    renderSection()
    fireEvent.change(input('floor_percent'), { target: { value: '40' } })
    fireEvent.click(screen.getByText('save'))
    expect(screen.getByTestId('saving')).toHaveTextContent('true')
    expect(input('floor_percent')).toBeDisabled()
    fireEvent.click(screen.getByText('chargers 288 289'))
    fireEvent.click(screen.getByText('reset'))
    expect(input('floor_percent')).toHaveValue(40)
    await act(async () => { finish({ ...initialSetup, floor_percent: 40 }) })
    await waitFor(() => expect(screen.getByTestId('saving')).toHaveTextContent('false'))
    expect(input('floor_percent')).toHaveValue(40)
    expect(input('floor_percent')).not.toBeDisabled()
    expect(screen.getByRole('checkbox', { name: 'Arch MPPT' })).not.toBeChecked()
    expect(screen.getByTestId('dirty')).toHaveTextContent('false')
  })

  it('takes the server answer as the draft after a boat switch is saved, even if the cache moved first', async () => {
    const finish = holdNextSave()
    const view = renderSection()
    const choice = () => screen.getByLabelText('Hot water heater switch')
    fireEvent.change(choice(), { target: { value: 'source:electrical.switches.gx.gxInternalRelay1' } })
    fireEvent.click(screen.getByText('save'))
    const answer = { ...initialSetup, hot_water_heater: 'item-1', heater_name: 'Hot water heater', heater_source: 'electrical.switches.gx.gxInternalRelay1' }
    served.setup = answer
    view.rerender(<Page />)
    await act(async () => { finish(answer) })
    await waitFor(() => expect(choice()).toHaveValue('item-1'))
    expect(screen.getByTestId('dirty')).toHaveTextContent('false')
  })

  it('leaves the draft as it was and unlocks when a save fails', async () => {
    saveMock.mockRejectedValueOnce(new Error('nope'))
    renderSection()
    fireEvent.change(input('floor_percent'), { target: { value: '40' } })
    fireEvent.click(screen.getByText('save'))
    await waitFor(() => expect(screen.getByTestId('saving')).toHaveTextContent('false'))
    expect(input('floor_percent')).toHaveValue(40)
    expect(input('floor_percent')).not.toBeDisabled()
    expect(screen.getByTestId('dirty')).toHaveTextContent('true')
    fireEvent.change(input('floor_percent'), { target: { value: '45' } })
    expect(input('floor_percent')).toHaveValue(45)
  })

  it('hands a second save called while one is out the same answer, and the same failure', async () => {
    let context: ReturnType<typeof useHotWaterSettingsFormContext> | null = null
    function Capture() {
      context = useHotWaterSettingsFormContext()
      return null
    }
    let fail: (err: Error) => void = () => undefined
    saveMock.mockImplementationOnce(() => new Promise((_resolve, reject) => { fail = reject }))
    render(
      <HotWaterSettingsProvider>
        <HotWaterSection />
        <Capture />
      </HotWaterSettingsProvider>,
    )
    fireEvent.change(input('floor_percent'), { target: { value: '40' } })
    let first: Promise<void> = Promise.resolve()
    let second: Promise<void> = Promise.resolve()
    act(() => {
      first = context!.save()
      second = context!.save()
    })
    const outcomes = Promise.allSettled([first, second])
    await act(async () => { fail(new Error('nope')) })
    const settled = await outcomes
    expect(saveMock).toHaveBeenCalledTimes(1)
    expect(settled.map((s) => s.status)).toEqual(['rejected', 'rejected'])
    // Once it has failed, a new save is a new request.
    saveMock.mockResolvedValueOnce({ ...initialSetup, floor_percent: 40 } as never)
    await act(async () => { await context!.save() })
    expect(saveMock).toHaveBeenCalledTimes(2)
  })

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
    expect(screen.getByRole('checkbox', { name: 'Arch MPPT' })).not.toBeChecked()
  })

  it('has no Save button of its own: an edit makes the page dirty and saving writes it once', async () => {
    renderSection()
    expect(screen.getByTestId('dirty')).toHaveTextContent('false')
    fireEvent.change(input('floor_percent'), { target: { value: '40' } })
    fireEvent.change(input('morning_time'), { target: { value: '06:30' } })
    fireEvent.change(screen.getByLabelText('Hot water heater switch'), { target: { value: 'item-1' } })
    fireEvent.click(screen.getByRole('checkbox', { name: 'Arch MPPT' }))
    expect(screen.getByTestId('dirty')).toHaveTextContent('true')
    fireEvent.click(screen.getByText('save'))
    await waitFor(() => expect(saveMock).toHaveBeenCalledTimes(1))
    expect(saveMock.mock.calls[0][0]).toMatchObject({
      floor_percent: 40,
      morning_time: '06:30',
      on_after_minutes: 5,
      hot_water_heater: 'item-1',
      solar_items_to_watch: ['solar-arch', 'solar-roof'],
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
