import { render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { SignalKRolesSection } from '@/components/settings/sections/signalk-roles-section'
import { SettingsFormProvider } from '@/components/settings/settings-form-context'
import { buildRegularSettingsPatch, hydrateDraftFromSettings } from '@/components/settings/settings-draft'
import { invalidateQueries, resetQueryStore } from '@/lib/api-query'
import { emptyVesselRoles } from '@/lib/vessel-settings'

beforeEach(() => {
  resetQueryStore()
  vi.stubGlobal('fetch', vi.fn((url: string) => {
    const u = String(url)
    if (u.endsWith('/api/vessel/discovery')) return Promise.resolve({ ok: true, json: async () => ({ connected: true, detectors: {}, groups: [] }) })
    if (u.includes('/api/inventory/equipment')) return Promise.resolve({ ok: true, json: async () => ({ items: [] }) })
    return Promise.resolve({ ok: true, json: async () => ({ roles: { ...emptyVesselRoles } }) })
  }))
  void invalidateQueries(['/api/vessel/discovery'])
})

describe('Settings -> SignalK -> Roles: the hot water heater', () => {
  it('no longer holds the heater: its switch item and solar chargers are set up under Settings > Hot water', async () => {
    const draft = hydrateDraftFromSettings({ roles: { ...emptyVesselRoles, hot_water_heater: 'item-1', solar_items_to_watch: ['item-solar'] } as never })
    render(
      <SettingsFormProvider>
        <SignalKRolesSection draft={draft} onChange={() => {}} />
      </SettingsFormProvider>,
    )
    expect(await screen.findByLabelText('House bank')).toBeInTheDocument()
    expect(screen.queryByLabelText('Hot water heater switch')).toBeNull()
    expect(screen.queryByLabelText('Hot water heater')).toBeNull()
    expect(screen.queryByText('Solar chargers to watch')).toBeNull()
    expect(screen.getByText(/set up under Settings > Hot water/)).toBeInTheDocument()
    // What the page held for the heater still travels, unchanged: the server drops it.
    expect(buildRegularSettingsPatch(draft).roles?.hot_water_heater).toBe('item-1')
  })
})
