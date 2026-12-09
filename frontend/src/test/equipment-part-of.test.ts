import { describe, expect, it } from 'vitest'

import { partOfChoices, partsOf } from '@/lib/equipment-part-of'

const item = (id: string, name: string, part_of: string | null = null) => ({ id, name, part_of })

const boat = [
  item('vessel', 'Vessel'),
  item('eng', 'Port engine'),
  item('bat', 'Port starter battery', 'eng'),
  item('sens', 'Battery sensor', 'bat'),
  item('alt', 'Port alternator', 'eng'),
  item('pump', 'Bilge pump'),
]

describe('partsOf', () => {
  it('lists the items directly part of the one asked about, by name', () => {
    expect(partsOf(boat, 'eng').map((i) => i.id)).toEqual(['alt', 'bat'])
  })

  it('does not reach the parts of parts, and is empty for an item with none', () => {
    expect(partsOf(boat, 'bat').map((i) => i.id)).toEqual(['sens'])
    expect(partsOf(boat, 'pump')).toEqual([])
  })
})

describe('partOfChoices', () => {
  it('leaves out the item itself and everything inside it', () => {
    const ids = partOfChoices(boat, 'eng').map((i) => i.id)
    expect(ids).not.toContain('eng')
    expect(ids).not.toContain('bat')
    expect(ids).not.toContain('sens')
    expect(ids).not.toContain('alt')
    expect(ids).toEqual(['pump', 'vessel'])
  })

  it('offers the Vessel, and an item that is part of another stays a choice for its sibling', () => {
    expect(partOfChoices(boat, 'pump').map((i) => i.id)).toEqual(['sens', 'alt', 'eng', 'bat', 'vessel'])
  })

  it('does not run forever on a loop that is already stored', () => {
    const looped = [item('a', 'A', 'b'), item('b', 'B', 'a'), item('c', 'C')]
    expect(partOfChoices(looped, 'a').map((i) => i.id)).toEqual(['c'])
  })
})
