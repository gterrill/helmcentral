import { describe, expect, it } from 'vitest'

import { BLANK_DRAFT, toEquipmentInput, type EquipmentItem } from '@/hooks/use-inventory'

const item = (part_of: string | null): EquipmentItem => ({
  id: 'bat', name: 'Port starter battery', category: 'general', system: 'electrical', manufacturer: '', model: '', serial: '',
  quantity: 1, part_number: '', required_quantity: null, status: 'deployed', zone_id: null, bin_id: null, zone_name: '', bin_code: '',
  location_detail: '', install_date: '', sources: {}, capacity_ah: 0, cells: 0, warn_voltage: 0, high_voltage: 0,
  tank_warn_percent: 0, tank_alarm_percent: 0, tank_alarms_off: false, hour_meter_source: '', profile_id: '', kind: 'other', part_of,
  aliases: [], verified_aboard: false, notes: '', link_count: 0, created_at: '', updated_at: '', photo_ids: [], exclusive_photo_ids: [],
})

describe('toEquipmentInput', () => {
  it('sends the larger item the item is part of, so no PUT built from it unlinks the part', () => {
    expect(toEquipmentInput(item('eng')).part_of).toBe('eng')
  })

  it('sends null, not a missing key, for an item that is part of nothing', () => {
    expect(toEquipmentInput(item(null))).toHaveProperty('part_of', null)
  })

  it('starts a new item part of nothing', () => {
    expect(BLANK_DRAFT.part_of).toBeNull()
  })
})
