import { fireEvent, render, screen, within } from '@testing-library/react'
import { useState } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { HotWaterSetupForm } from '@/components/hot-water-setup-form'
import { toSetupDraft, type HotWaterSetup, type HotWaterSetupDraft } from '@/lib/hot-water'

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
        row('electrical.solar.288', '288', [{ label: 'Power', text: '412 W' }], { bus_name: 'BlueSolar 100/50 port' }),
        row('electrical.solar.289', '289', []),
      ] }],
    },
  }),
}))
vi.mock('@/hooks/use-vessel-state', () => ({
  useVesselStateSelector: (select: (state: { timeZone: string | null }) => unknown) => select({ timeZone: 'UTC' }),
}))

const base: HotWaterSetup = {
  hot_water_relay: '', solar_chargers_to_watch: [],
  on_after_minutes: 5, off_after_minutes: 10, min_off_minutes: 15, morning_time: '07:00', morning_run_minutes: 60,
  floor_percent: 50, manual_run_minutes: 60, shore_gone_seconds: 60, stale_after_minutes: 10,
}

let latest: HotWaterSetupDraft

function Harness({ setup = base, readOnly = false }: { setup?: HotWaterSetup; readOnly?: boolean }) {
  const [draft, setDraft] = useState(() => toSetupDraft(setup))
  latest = draft
  return <HotWaterSetupForm draft={draft} onChange={(patch) => setDraft((d) => ({ ...d, ...patch }))} errors={{}} readOnly={readOnly} />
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
})

describe('Hot water setup form: the relay', () => {
  it('offers only switch state paths for the relay, with no default', () => {
    render(<Harness />)
    const select = screen.getByLabelText('Hot water heater relay')
    expect(select).toHaveValue('')
    expect(within(select).queryByRole('option', { name: /batteries/ })).toBeNull()
    // Not set plus two relays: a path the server would refuse to save is not offered.
    expect(within(select).getAllByRole('option')).toHaveLength(3)
  })

  it('carries the chosen relay into the draft', () => {
    render(<Harness />)
    fireEvent.change(screen.getByLabelText('Hot water heater relay'), { target: { value: 'electrical.switches.gx.gxInternalRelay2.state' } })
    expect(latest.hot_water_relay).toBe('electrical.switches.gx.gxInternalRelay2.state')
  })

  it('keeps a saved relay the boat no longer reports visible', () => {
    render(<Harness setup={{ ...base, hot_water_relay: 'electrical.switches.old.state' }} />)
    const select = screen.getByLabelText('Hot water heater relay')
    expect(within(select).getByRole('option', { name: 'electrical.switches.old.state · not reporting' })).toBeInTheDocument()
    expect(select).toHaveValue('electrical.switches.old.state')
  })

  it("doesn't call a saved relay not reporting while the switches are still loading", () => {
    pathsLoading = true
    paths = []
    render(<Harness setup={{ ...base, hot_water_relay: 'electrical.switches.gx.gxInternalRelay2.state' }} />)
    const select = screen.getByLabelText('Hot water heater relay')
    expect(within(select).queryByText(/not reporting/)).toBeNull()
    expect(select).toHaveValue('electrical.switches.gx.gxInternalRelay2.state')
  })

  it('shows why the switches could not be listed instead of saying there are none', () => {
    pathsError = new Error('SignalK is not answering.')
    paths = []
    render(<Harness />)
    expect(screen.getByText(/SignalK is not answering/)).toBeInTheDocument()
    expect(screen.queryByText('No switches found on the boat.')).toBeNull()
  })
})

describe('Hot water setup form: the solar chargers', () => {
  it('lists the GX solar chargers by their device names, none ticked by default', () => {
    render(<Harness />)
    expect(screen.getByRole('checkbox', { name: 'BlueSolar 100/50 port' })).not.toBeChecked()
    expect(screen.getByRole('checkbox', { name: 'Solar charger 289' })).not.toBeChecked()
  })

  it('carries the ticked chargers into the draft', () => {
    render(<Harness />)
    fireEvent.click(screen.getByRole('checkbox', { name: 'BlueSolar 100/50 port' }))
    expect(latest.solar_chargers_to_watch).toEqual(['288'])
    fireEvent.click(screen.getByRole('checkbox', { name: 'Solar charger 289' }))
    expect(latest.solar_chargers_to_watch).toEqual(['288', '289'])
    fireEvent.click(screen.getByRole('checkbox', { name: 'BlueSolar 100/50 port' }))
    expect(latest.solar_chargers_to_watch).toEqual(['289'])
  })

  it('keeps a chosen charger the boat has stopped reporting, so it can be unticked', () => {
    render(<Harness setup={{ ...base, solar_chargers_to_watch: ['300'] }} />)
    const gone = screen.getByRole('checkbox', { name: 'Solar charger 300' })
    expect(gone).toBeChecked()
    fireEvent.click(gone)
    expect(latest.solar_chargers_to_watch).toEqual([])
  })
})

describe('Hot water setup form: read only', () => {
  it('shows the values and lets nothing change', () => {
    render(<Harness setup={{ ...base, hot_water_relay: 'electrical.switches.gx.gxInternalRelay2.state', solar_chargers_to_watch: ['288'] }} readOnly />)
    expect(screen.getByLabelText('Hot water heater relay')).toBeDisabled()
    expect(screen.getByLabelText('Hot water heater relay')).toHaveValue('electrical.switches.gx.gxInternalRelay2.state')
    expect(screen.getByRole('checkbox', { name: 'BlueSolar 100/50 port' })).toHaveAttribute('aria-disabled', 'true')
    expect(screen.getByLabelText('Morning run starts')).toBeDisabled()
    expect(screen.getByLabelText('House bank floor')).toBeDisabled()
  })
})
