import { renderHook } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

import { useSlotZoneEditing } from '@/hooks/use-slot-zone-editing'
import type { EquipmentTileContext, TileItem } from '@/lib/equipment-tiles'

const gen: TileItem = { id: 'gen', name: 'Genset', sources: { generator: 'electrical.generator.0', ac: 'electrical.ac.0' }, profile_id: '' }
const battery: TileItem = { id: 'batt', name: 'Start battery', sources: { battery: 'electrical.batteries.1' }, profile_id: '' }
const ctx: EquipmentTileContext = { items: [gen, battery], profiles: [], reporting: null }
const paths = [{ path: 'electrical.ac.0.phase.A.realPower' }, { path: 'electrical.batteries.1.voltage' }]
const slot = { path: '', suffix: 'voltage', label: 'V', display: 'numeric' as const, quantity: 'raw', unit: 'raw' }

describe('the other sources a slot is offered', () => {
  it('come from the slot\'s own item, so a footer slot on another item never gets the tile item\'s', () => {
    const { result } = renderHook(() => useSlotZoneEditing(ctx, gen, [], paths))
    expect(result.current.modeFor({ ...slot, suffix: 'state' }).otherSources?.map((o) => o.group)).toEqual(['ac'])
    expect(result.current.modeFor({ ...slot, equipmentId: 'batt' }).otherSources).toEqual([])
  })
})
