import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { useState } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { SignalKRolesSection } from '@/components/settings/sections/signalk-roles-section'
import { SettingsFormProvider } from '@/components/settings/settings-form-context'
import { buildRegularSettingsPatch, hydrateDraftFromSettings, type RegularSettingsDraft } from '@/components/settings/settings-draft'
import { invalidateQueries, resetQueryStore } from '@/lib/api-query'
import { emptyVesselRoles } from '@/lib/vessel-settings'

const row = (source: string, instance: string, metrics: { label: string; text: string }[], extra: Record<string, unknown> = {}) => ({
  source, instance, bus_name: '', charger_input: false, charger_input_mark: 'none', can_mark: false, reporting: true, metrics, item: null, ...extra,
})

const fetchMock = vi.fn()
let latestDraft: RegularSettingsDraft
let paths: { path: string }[]
let pathsStatus = 200

beforeEach(() => {
  resetQueryStore()
  paths = [
    { path: 'electrical.switches.gx.gxInternalRelay1.state' },
    { path: 'electrical.switches.gx.gxInternalRelay2.state' },
    { path: 'electrical.batteries.0.voltage' },
    { path: 'electrical.switches.bad name.state' },
    { path: 'electrical.switches..state' },
  ]
  pathsStatus = 200
  fetchMock.mockReset()
  fetchMock.mockImplementation((url: string) => {
    const u = String(url)
    if (u.endsWith('/api/vessel/discovery')) {
      return Promise.resolve({
        ok: true,
        json: async () => ({
          connected: true,
          detectors: {},
          groups: [{ kind: 'solar', mappable: true, rows: [
            row('electrical.solar.288', '288', [{ label: 'Power', text: '412 W' }], { bus_name: 'BlueSolar 100/50 port' }),
            row('electrical.solar.289', '289', []),
          ] }],
        }),
      })
    }
    if (u.endsWith('/api/signalk/paths')) return Promise.resolve({ ok: pathsStatus === 200, status: pathsStatus, json: async () => (pathsStatus === 200 ? { paths } : { error: 'SignalK is not answering.' }) })
    if (u.includes('/api/inventory/equipment')) return Promise.resolve({ ok: true, json: async () => ({ items: [] }) })
    return Promise.resolve({ ok: true, json: async () => ({ roles: { ...emptyVesselRoles } }) })
  })
  vi.stubGlobal('fetch', fetchMock)
  void invalidateQueries(['/api/vessel/discovery'])
})

function Harness({ roles }: { roles: unknown }) {
  const [draft, setDraft] = useState<RegularSettingsDraft>(() => hydrateDraftFromSettings({ roles: roles as never }))
  latestDraft = draft
  return <SignalKRolesSection draft={draft} onChange={(patch) => setDraft((previous) => ({ ...previous, ...patch }))} />
}

function renderRoles(roles: unknown = { ...emptyVesselRoles }) {
  return render(
    <SettingsFormProvider>
      <Harness roles={roles} />
    </SettingsFormProvider>,
  )
}

const pendingRoles = () => buildRegularSettingsPatch(latestDraft).roles

describe('Settings -> SignalK -> Roles: the hot water heater', () => {
  it('offers only switch state paths for the relay, with no default', async () => {
    renderRoles()
    const select = await screen.findByLabelText('Hot water heater relay')
    await waitFor(() => expect(within(select).getByRole('option', { name: 'electrical.switches.gx.gxInternalRelay2.state' })).toBeInTheDocument())
    expect(select).toHaveValue('')
    expect(within(select).queryByRole('option', { name: /batteries/ })).toBeNull()
    // Not set plus two relays: a path the server would refuse to save is not offered.
    expect(within(select).getAllByRole('option')).toHaveLength(3)
  })

  it('carries the chosen relay into what a save sends', async () => {
    renderRoles()
    const select = await screen.findByLabelText('Hot water heater relay')
    await waitFor(() => expect(within(select).getAllByRole('option').length).toBeGreaterThan(1))
    fireEvent.change(select, { target: { value: 'electrical.switches.gx.gxInternalRelay2.state' } })
    expect(pendingRoles()?.hot_water_relay).toBe('electrical.switches.gx.gxInternalRelay2.state')
  })

  it('keeps a saved relay the boat no longer reports visible', async () => {
    renderRoles({ ...emptyVesselRoles, hot_water_relay: 'electrical.switches.old.state' })
    const select = await screen.findByLabelText('Hot water heater relay')
    await waitFor(() => expect(within(select).getByRole('option', { name: 'electrical.switches.old.state · not reporting' })).toBeInTheDocument())
    expect(select).toHaveValue('electrical.switches.old.state')
  })

  it('lists the GX solar chargers by their device names, none ticked by default', async () => {
    renderRoles({ ...emptyVesselRoles, solar_chargers_to_watch: null })
    const named = await screen.findByRole('checkbox', { name: 'BlueSolar 100/50 port' })
    expect(named).not.toBeChecked()
    expect(screen.getByRole('checkbox', { name: 'Solar charger 289' })).not.toBeChecked()
    expect(pendingRoles()?.solar_chargers_to_watch).toEqual([])
  })

  it('carries the ticked chargers into what a save sends', async () => {
    renderRoles()
    fireEvent.click(await screen.findByRole('checkbox', { name: 'BlueSolar 100/50 port' }))
    expect(pendingRoles()?.solar_chargers_to_watch).toEqual(['288'])
    fireEvent.click(screen.getByRole('checkbox', { name: 'Solar charger 289' }))
    expect(pendingRoles()?.solar_chargers_to_watch).toEqual(['288', '289'])
    fireEvent.click(screen.getByRole('checkbox', { name: 'BlueSolar 100/50 port' }))
    expect(pendingRoles()?.solar_chargers_to_watch).toEqual(['289'])
  })

  it('keeps a chosen charger the boat has stopped reporting, so it can be unticked', async () => {
    renderRoles({ ...emptyVesselRoles, solar_chargers_to_watch: ['300'] })
    const gone = await screen.findByRole('checkbox', { name: 'Solar charger 300' })
    expect(gone).toBeChecked()
    fireEvent.click(gone)
    expect(pendingRoles()?.solar_chargers_to_watch).toEqual([])
  })

  it('shows why the switches could not be listed instead of saying there are none', async () => {
    pathsStatus = 502
    renderRoles()
    expect(await screen.findByText(/SignalK is not answering/)).toBeInTheDocument()
    expect(screen.queryByText('No switches found on the boat.')).toBeNull()
  })

  it("doesn't call a saved relay not reporting while the switches are still loading", async () => {
    fetchMock.mockImplementation((u: string) => String(u).endsWith('/api/signalk/paths')
      ? new Promise(() => {})
      : Promise.resolve({ ok: true, json: async () => ({ connected: true, detectors: {}, groups: [], items: [] }) }))
    renderRoles({ ...emptyVesselRoles, hot_water_relay: 'electrical.switches.gx.gxInternalRelay2.state' })
    const select = await screen.findByLabelText('Hot water heater relay')
    expect(within(select).queryByText(/not reporting/)).toBeNull()
    expect(select).toHaveValue('electrical.switches.gx.gxInternalRelay2.state')
  })
})
