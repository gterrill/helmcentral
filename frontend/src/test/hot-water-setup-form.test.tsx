import { fireEvent, render, screen, within } from '@testing-library/react'
import { useState } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { HotWaterSetupForm } from '@/components/hot-water-setup-form'
import { toSetupDraft, type HotWaterSetup, type HotWaterSetupDraft, type HotWaterSetupView } from '@/lib/hot-water'

const kindItem = (kind: string) => (id: string, name: string, source: string) => ({ id, name, sources: source === '' ? {} : { [kind]: source } })
const switchItem = kindItem('switch')
const solarItem = kindItem('solar')

let equipment: ReturnType<typeof switchItem>[]
let equipmentLoading = false
let savedView: HotWaterSetupView | null
const createEquipmentMock = vi.fn()

vi.mock('@/hooks/use-inventory', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/use-inventory')>()),
  useEquipment: () => ({ items: equipment, loading: equipmentLoading }),
  createEquipment: (input: unknown) => createEquipmentMock(input),
}))
// The form reads no setup of its own: a second read per mount would hand the
// provider a new object and reset the draft. Any call here fails the test.
vi.mock('@/hooks/use-hot-water', () => ({
  useHotWaterSetup: () => { throw new Error('the form must take the saved setup from its caller') },
}))

const row = (source: string, instance: string, metrics: { label: string; text: string }[], extra: Record<string, unknown> = {}) => ({
  source, instance, bus_name: '', charger_input: false, charger_input_mark: 'none', can_mark: false, reporting: true, metrics, item: null, ...extra,
})

let paths: { path: string }[]
let pathsError: Error | null
let pathsLoading: boolean

vi.mock('@/hooks/use-signalk-paths', () => ({
  useSignalKPaths: () => ({ paths, loading: pathsLoading, error: pathsError }),
}))
vi.mock('@/hooks/use-vessel-discovery', () => ({
  useVesselDiscovery: () => ({
    loading: false,
    discovery: {
      connected: true,
      detectors: {},
      groups: [{ kind: 'solar', mappable: true, rows: [
        row('electrical.solar.288', '288', [{ label: 'Power', text: '412 W' }], { bus_name: 'BlueSolar 100/50 port', item: { id: 'item-roof', name: 'Roof MPPT' } }),
        row('electrical.solar.289', '289', []),
      ] }],
    },
  }),
}))
vi.mock('@/hooks/use-vessel-state', () => ({
  useVesselStateSelector: (select: (state: { timeZone: string | null }) => unknown) => select({ timeZone: 'UTC' }),
}))

const base: HotWaterSetup = {
  hot_water_heater: '', solar_items_to_watch: [],
  on_after_minutes: 5, off_after_minutes: 10, min_off_minutes: 15, morning_time: '07:00', morning_run_minutes: 60,
  floor_percent: 50, manual_run_minutes: 60, shore_gone_seconds: 60, stale_after_minutes: 10,
}

let latest: HotWaterSetupDraft

function Harness({ setup = base, readOnly = false }: { setup?: HotWaterSetup; readOnly?: boolean }) {
  const [draft, setDraft] = useState(() => toSetupDraft(setup))
  latest = draft
  return <HotWaterSetupForm draft={draft} onChange={(patch) => setDraft((d) => ({ ...d, ...patch }))} errors={{}} readOnly={readOnly} savedSetup={savedView} />
}

function HarnessWithError({ field, message }: { field: 'hot_water_heater_source'; message: string }) {
  const [draft, setDraft] = useState(() => toSetupDraft(base))
  return <HotWaterSetupForm draft={draft} onChange={(patch) => setDraft((d) => ({ ...d, ...patch }))} errors={{}} serverErrors={{ [field]: message }} />
}

beforeEach(() => {
  paths = [
    { path: 'electrical.switches.gx.gxInternalRelay1.state' },
    { path: 'electrical.switches.gx.gxInternalRelay2.state' },
    { path: 'electrical.batteries.0.voltage' },
    { path: 'electrical.switches.bad name.state' },
    { path: 'electrical.switches..state' },
  ]
  pathsError = null
  pathsLoading = false
  equipment = []
  equipmentLoading = false
  savedView = null
  createEquipmentMock.mockReset()
})

describe('Hot water setup form: the heater switch', () => {
  it('offers the switches the boat reports under From the boat, never a path the server would refuse, with no default', () => {
    render(<Harness />)
    const select = screen.getByLabelText('Hot water heater switch')
    expect(select).toHaveValue('')
    expect(within(select).queryByRole('option', { name: /batteries/ })).toBeNull()
    // Not set plus two switches from the boat.
    expect(within(select).getAllByRole('option')).toHaveLength(3)
    const group = within(select).getByRole('group', { name: 'From the boat' })
    expect(within(group).getByRole('option', { name: 'electrical.switches.gx.gxInternalRelay2' })).toBeInTheDocument()
  })

  it('lists the switch items already made, with the switch beside the name, and leaves their switches out of From the boat', () => {
    equipment = [switchItem('item-2', 'Hot water heater', 'electrical.switches.gx.gxInternalRelay2')]
    render(<Harness />)
    const select = screen.getByLabelText('Hot water heater switch')
    expect(within(select).getByRole('option', { name: 'Hot water heater · electrical.switches.gx.gxInternalRelay2' })).toBeInTheDocument()
    const group = within(select).getByRole('group', { name: 'From the boat' })
    expect(within(group).queryByRole('option', { name: 'electrical.switches.gx.gxInternalRelay2' })).toBeNull()
    expect(within(group).getByRole('option', { name: 'electrical.switches.gx.gxInternalRelay1' })).toBeInTheDocument()
  })

  it('carries the chosen item into the draft', () => {
    equipment = [switchItem('item-2', 'Hot water heater', 'electrical.switches.gx.gxInternalRelay2')]
    render(<Harness />)
    fireEvent.change(screen.getByLabelText('Hot water heater switch'), { target: { value: 'item-2' } })
    expect(latest.hot_water_heater).toBe('item-2')
    expect(createEquipmentMock).not.toHaveBeenCalled()
  })

  it('notes a switch chosen from the boat in the draft and makes no item until the setup is saved', () => {
    equipment = [switchItem('item-2', 'Hot water heater', 'electrical.switches.gx.gxInternalRelay2')]
    render(<Harness />)
    fireEvent.change(screen.getByLabelText('Hot water heater switch'), { target: { value: 'source:electrical.switches.gx.gxInternalRelay1' } })
    expect(latest.hot_water_heater).toBe('')
    expect(latest.hot_water_heater_source).toBe('electrical.switches.gx.gxInternalRelay1')
    expect(createEquipmentMock).not.toHaveBeenCalled()
    expect(screen.getByLabelText('Hot water heater switch')).toHaveValue('source:electrical.switches.gx.gxInternalRelay1')
    // Choosing an item afterwards drops the boat switch.
    fireEvent.change(screen.getByLabelText('Hot water heater switch'), { target: { value: 'item-2' } })
    expect(latest.hot_water_heater).toBe('item-2')
    expect(latest.hot_water_heater_source).toBe('')
  })

  it('shows what the server refused about a switch chosen from the boat', () => {
    render(<HarnessWithError field="hot_water_heater_source" message="That switch already belongs to Immersion heater. Choose it from the list." />)
    expect(screen.getByText('That switch already belongs to Immersion heater. Choose it from the list.')).toBeInTheDocument()
  })

  it('keeps a saved heater whose item is not in the list visible, by the name the server gave', () => {
    savedView = { ...base, hot_water_heater: 'item-9', heater_name: 'Immersion heater', heater_source: 'electrical.switches.old' }
    render(<Harness setup={{ ...base, hot_water_heater: 'item-9' }} />)
    const select = screen.getByLabelText('Hot water heater switch')
    expect(within(select).getByRole('option', { name: 'Immersion heater · electrical.switches.old' })).toBeInTheDocument()
    expect(select).toHaveValue('item-9')
  })

  it("doesn't say there are no switches while they are still loading", () => {
    pathsLoading = true
    paths = []
    render(<Harness />)
    expect(screen.queryByText('No switches found on the boat.')).toBeNull()
  })

  it('says every switch belongs to another item when the boat has switches but all are taken', () => {
    equipment = [{ ...switchItem('item-c', 'Galley circuit', 'electrical.switches.gx.gxInternalRelay1'), kind: 'circuit' } as ReturnType<typeof switchItem>]
    paths = [{ path: 'electrical.switches.gx.gxInternalRelay1.state' }]
    render(<Harness />)
    expect(screen.getByText('Every switch on the boat already belongs to another item.')).toBeInTheDocument()
    expect(screen.queryByText('No switches found on the boat.')).toBeNull()
  })

  it('says no switches when the boat reports none', () => {
    paths = []
    render(<Harness />)
    expect(screen.getByText('No switches found on the boat.')).toBeInTheDocument()
    expect(screen.queryByText(/already belongs to another item/)).toBeNull()
  })

  it('says neither under a saved heater that is a circuit or a pump', () => {
    for (const kind of ['circuit', 'pump']) {
      equipment = [{ ...switchItem('item-x', 'Thing', 'electrical.switches.gx.gxInternalRelay1'), kind } as ReturnType<typeof switchItem>]
      paths = [{ path: 'electrical.switches.gx.gxInternalRelay1.state' }]
      savedView = { ...base, hot_water_heater: 'item-x', heater_name: 'Thing', heater_source: 'electrical.switches.gx.gxInternalRelay1' }
      const { unmount } = render(<Harness setup={{ ...base, hot_water_heater: 'item-x' }} />)
      expect(screen.queryByText('No switches found on the boat.')).toBeNull()
      expect(screen.queryByText(/already belongs to another item/)).toBeNull()
      unmount()
    }
  })

  it('shows why the switches could not be listed instead of saying there are none', () => {
    pathsError = new Error('SignalK is not answering.')
    paths = []
    render(<Harness />)
    expect(screen.getByText(/SignalK is not answering/)).toBeInTheDocument()
    expect(screen.queryByText('No switches found on the boat.')).toBeNull()
  })
})

describe('Hot water setup form: circuits and the sensor', () => {
  it('leaves circuit items out of the switch list', () => {
    equipment = [
      switchItem('item-2', 'Hot water heater', 'electrical.switches.gx.gxInternalRelay2'),
      { ...switchItem('item-c', 'Galley circuit', 'electrical.switches.gx.gxInternalRelay1'), kind: 'circuit' } as ReturnType<typeof switchItem>,
    ]
    render(<Harness />)
    const select = screen.getByLabelText('Hot water heater switch')
    expect(within(select).getByRole('option', { name: 'Hot water heater · electrical.switches.gx.gxInternalRelay2' })).toBeInTheDocument()
    expect(within(select).queryByRole('option', { name: /Galley circuit/ })).toBeNull()
  })

  it('does not offer a circuit\'s or a pump\'s switch under From the boat', () => {
    equipment = [
      switchItem('item-2', 'Hot water heater', 'electrical.switches.gx.gxInternalRelay2'),
      { ...switchItem('item-c', 'Galley circuit', 'electrical.switches.gx.gxInternalRelay1'), kind: 'circuit' } as ReturnType<typeof switchItem>,
      { ...switchItem('item-p', 'Macerator', 'electrical.switches.gx.gxInternalRelay3'), kind: 'pump' } as ReturnType<typeof switchItem>,
    ]
    paths = [
      { path: 'electrical.switches.gx.gxInternalRelay1.state' },
      { path: 'electrical.switches.gx.gxInternalRelay2.state' },
      { path: 'electrical.switches.gx.gxInternalRelay3.state' },
    ]
    render(<Harness />)
    const select = screen.getByLabelText('Hot water heater switch')
    expect(within(select).queryByRole('option', { name: /gxInternalRelay1/ })).toBeNull()
    expect(within(select).queryByRole('option', { name: /gxInternalRelay3/ })).toBeNull()
    expect(within(select).queryByRole('option', { name: /Macerator/ })).toBeNull()
  })

  it('says so when the saved heater\'s item has become a pump, and does not call it missing', () => {
    equipment = [{ ...switchItem('item-p', 'Macerator', 'electrical.switches.gx.gxInternalRelay1'), kind: 'pump' } as ReturnType<typeof switchItem>]
    savedView = { ...base, hot_water_heater: 'item-p', heater_name: 'Macerator', heater_source: 'electrical.switches.gx.gxInternalRelay1' }
    render(<Harness setup={{ ...base, hot_water_heater: 'item-p' }} />)
    expect(screen.getByTestId('hot-water-pump')).toHaveTextContent('Macerator is a pump. The heater needs a switch of its own.')
    expect(screen.queryByRole('option', { name: 'Item no longer assigned' })).toBeNull()
  })

  it('never offers a switch a generator item holds, as an item or as a switch from the boat', () => {
    equipment = [
      switchItem('item-2', 'Hot water heater', 'electrical.switches.gx.gxInternalRelay2'),
      { id: 'gen', name: 'Generator', kind: 'generator', sources: { generator: 'electrical.generator.0', switch: 'electrical.switches.gx.gxInternalRelay1' } } as unknown as ReturnType<typeof switchItem>,
    ]
    render(<Harness />)
    const select = screen.getByLabelText('Hot water heater switch')
    expect(within(select).getByRole('option', { name: 'Hot water heater · electrical.switches.gx.gxInternalRelay2' })).toBeInTheDocument()
    expect(within(select).queryByRole('option', { name: /Generator/ })).toBeNull()
    expect(within(select).queryByRole('option', { name: /gxInternalRelay1/ })).toBeNull()
  })

  it('leaves out a generator-profile item that holds only a switch', () => {
    equipment = [
      switchItem('item-2', 'Hot water heater', 'electrical.switches.gx.gxInternalRelay2'),
      { id: 'gen', name: 'Genset', kind: 'generator', sources: { switch: 'electrical.switches.gx.gxInternalRelay1' } } as unknown as ReturnType<typeof switchItem>,
    ]
    render(<Harness />)
    const select = screen.getByLabelText('Hot water heater switch')
    expect(within(select).queryByRole('option', { name: /Genset/ })).toBeNull()
    expect(within(select).queryByRole('option', { name: /gxInternalRelay1/ })).toBeNull()
  })

  it('says so when the saved heater\'s item has become a circuit, and does not call it missing', () => {
    equipment = [{ ...switchItem('item-c', 'Galley circuit', 'electrical.switches.gx.gxInternalRelay1'), kind: 'circuit' } as ReturnType<typeof switchItem>]
    savedView = { ...base, hot_water_heater: 'item-c', heater_name: 'Galley circuit', heater_source: 'electrical.switches.gx.gxInternalRelay1' }
    render(<Harness setup={{ ...base, hot_water_heater: 'item-c' }} />)
    expect(screen.getByTestId('hot-water-circuit')).toHaveTextContent('Galley circuit is a circuit; switching it switches everything on it. The heater needs a switch of its own.')
    expect(screen.queryByRole('option', { name: 'Item no longer assigned' })).toBeNull()
  })

  it('shows the heater\'s temperature sensor as a read-only line', () => {
    equipment = [switchItem('item-2', 'Hot water heater', 'electrical.switches.gx.gxInternalRelay2')]
    savedView = { ...base, hot_water_heater: 'item-2', heater_name: 'Hot water heater', heater_source: 'electrical.switches.gx.gxInternalRelay2', heater_temperature_source: 'environment.venus.24' }
    render(<Harness setup={{ ...base, hot_water_heater: 'item-2' }} />)
    expect(screen.getByTestId('hot-water-sensor')).toHaveTextContent('Temperature sensor: environment.venus.24')
    expect(screen.queryByLabelText(/Temperature sensor/)).toBeNull()
  })

  it('says None, and where to assign one, when the heater has no sensor', () => {
    equipment = [switchItem('item-2', 'Hot water heater', 'electrical.switches.gx.gxInternalRelay2')]
    savedView = { ...base, hot_water_heater: 'item-2', heater_name: 'Hot water heater', heater_source: 'electrical.switches.gx.gxInternalRelay2', heater_temperature_source: '' }
    render(<Harness setup={{ ...base, hot_water_heater: 'item-2' }} />)
    expect(screen.getByTestId('hot-water-sensor')).toHaveTextContent('Temperature sensor: None. Assign one under Settings > SignalK > Discovery.')
  })

  it('shows no sensor line until a heater is saved', () => {
    equipment = [switchItem('item-2', 'Hot water heater', 'electrical.switches.gx.gxInternalRelay2')]
    render(<Harness />)
    expect(screen.queryByTestId('hot-water-sensor')).toBeNull()
  })

  it('drops the sensor line while another heater is picked, since the sensor belongs to the saved one', () => {
    equipment = [
      switchItem('item-2', 'Hot water heater', 'electrical.switches.gx.gxInternalRelay2'),
      switchItem('item-3', 'Immersion heater', 'electrical.switches.gx.gxInternalRelay1'),
    ]
    savedView = { ...base, hot_water_heater: 'item-2', heater_name: 'Hot water heater', heater_source: 'electrical.switches.gx.gxInternalRelay2', heater_temperature_source: 'environment.venus.24' }
    render(<Harness setup={{ ...base, hot_water_heater: 'item-2' }} />)
    expect(screen.getByTestId('hot-water-sensor')).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Hot water heater switch'), { target: { value: 'item-3' } })
    expect(screen.queryByTestId('hot-water-sensor')).toBeNull()
  })
})

describe('Hot water setup form: the solar chargers', () => {
  const roof = solarItem('item-roof', 'Roof MPPT', 'electrical.solar.288')
  const arch = solarItem('item-arch', 'Arch MPPT', 'electrical.solar.289')

  it('lists the solar charger items by name, none ticked by default, with the source and reading beside the name', () => {
    equipment = [roof, arch, switchItem('item-2', 'Hot water heater', 'electrical.switches.gx.gxInternalRelay2')]
    render(<Harness />)
    expect(screen.getByRole('checkbox', { name: 'Arch MPPT' })).not.toBeChecked()
    expect(screen.getByRole('checkbox', { name: 'Roof MPPT' })).not.toBeChecked()
    expect(screen.queryByRole('checkbox', { name: /Hot water heater/ })).toBeNull()
    expect(screen.getByText('electrical.solar.288 · 412 W')).toBeInTheDocument()
  })

  it('stores the item id of each ticked charger', () => {
    equipment = [roof, arch]
    render(<Harness />)
    fireEvent.click(screen.getByRole('checkbox', { name: 'Roof MPPT' }))
    expect(latest.solar_items_to_watch).toEqual(['item-roof'])
    fireEvent.click(screen.getByRole('checkbox', { name: 'Arch MPPT' }))
    expect(latest.solar_items_to_watch).toEqual(['item-arch', 'item-roof'])
    fireEvent.click(screen.getByRole('checkbox', { name: 'Roof MPPT' }))
    expect(latest.solar_items_to_watch).toEqual(['item-arch'])
  })

  it('keeps a saved id that names no item listed as not an equipment item, so it can be unticked', () => {
    equipment = [roof]
    render(<Harness setup={{ ...base, solar_items_to_watch: ['item-gone'] }} />)
    const gone = screen.getByRole('checkbox', { name: 'item-gone · not an equipment item' })
    expect(gone).toBeChecked()
    fireEvent.click(gone)
    expect(latest.solar_items_to_watch).toEqual([])
  })

  it('keeps a saved item that has no solar source listed by its name, so it can be unticked', () => {
    equipment = [roof, { id: 'item-bare', name: 'Spare MPPT', sources: {} }]
    render(<Harness setup={{ ...base, solar_items_to_watch: ['item-bare'] }} />)
    const bare = screen.getByRole('checkbox', { name: 'Spare MPPT · no solar charger source' })
    expect(bare).toBeChecked()
    fireEvent.click(bare)
    expect(latest.solar_items_to_watch).toEqual([])
  })

  it('says nothing about a saved id or an empty list while the items are still loading', () => {
    equipment = []
    equipmentLoading = true
    render(<Harness setup={{ ...base, solar_items_to_watch: ['item-roof'] }} />)
    expect(screen.queryByText(/not an equipment item/)).toBeNull()
    expect(screen.queryByText(/No solar charger items yet/)).toBeNull()
  })

  it('points to Discovery when there are no solar charger items, and counts the controllers with no item yet', () => {
    equipment = []
    render(<Harness />)
    expect(screen.getByText(/No solar charger items yet\. Make the boat's solar controllers into items under Settings > SignalK > Discovery/)).toBeInTheDocument()
    // Discovery shows one solar controller with no item (289).
    expect(screen.getByText(/1 of the boat's solar controllers has no item yet/)).toBeInTheDocument()
  })
})

describe('Hot water setup form: read only', () => {
  it('shows the values and lets nothing change', () => {
    equipment = [switchItem('item-2', 'Hot water heater', 'electrical.switches.gx.gxInternalRelay2'), solarItem('item-roof', 'Roof MPPT', 'electrical.solar.288')]
    render(<Harness setup={{ ...base, hot_water_heater: 'item-2', solar_items_to_watch: ['item-roof'] }} readOnly />)
    expect(screen.getByLabelText('Hot water heater switch')).toBeDisabled()
    expect(screen.getByLabelText('Hot water heater switch')).toHaveValue('item-2')
    expect(screen.getByRole('option', { name: 'Hot water heater · electrical.switches.gx.gxInternalRelay2' })).toBeInTheDocument()
    expect(screen.getByRole('checkbox', { name: 'Roof MPPT' })).toHaveAttribute('aria-disabled', 'true')
    expect(screen.getByLabelText('Morning run starts')).toBeDisabled()
    expect(screen.getByLabelText('House bank floor')).toBeDisabled()
  })
})
