import { describe, expect, it } from 'vitest'

import type { FloorplanSummary } from '@/lib/floorplan'
import { datedName, distinctName } from '@/lib/floorplan-names'

const ZONE = 'Australia/Brisbane'
const plan = (id: string, uploaded_at: string, name = 'Main deck') => ({ id, name, uploaded_at }) as FloorplanSummary
const OLD = plan('b', '2026-12-29T02:00:00Z')
const NEW = plan('a', '2026-12-30T02:00:00Z')

describe('telling floorplans of one name apart', () => {
  it('gives the date only where the name is shared', () => {
    expect(distinctName(OLD, [OLD, plan('c', NEW.uploaded_at, 'Flybridge')], ZONE)).toBe('Main deck')
    expect(distinctName(OLD, [OLD, NEW], ZONE)).toBe('Main deck, uploaded 29 Dec 2026')
  })

  it('counts them, oldest first, while the boat has no time zone', () => {
    const all = [NEW, OLD]
    expect(all.map((p) => datedName(p, all, undefined))).toEqual(['Main deck, uploaded -- (2 of 2)', 'Main deck, uploaded -- (1 of 2)'])
    expect(datedName(OLD, [OLD], undefined)).toBe('Main deck, uploaded --')
    // The same plan, from a list fetched before.
    expect(datedName({ ...NEW }, all, undefined)).toBe('Main deck, uploaded -- (2 of 2)')
  })

  it('counts those uploaded in the same minute, and no others', () => {
    const quick = plan('c', '2026-12-30T02:00:20Z')
    const all = [OLD, NEW, quick]
    expect(all.map((p) => datedName(p, all, ZONE))).toEqual([
      'Main deck, uploaded 29 Dec 2026', 'Main deck, uploaded 30 Dec 2026 12.00 PM (1 of 2)', 'Main deck, uploaded 30 Dec 2026 12.00 PM (2 of 2)',
    ])
  })
})
