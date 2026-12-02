import { describe, expect, it } from 'vitest'

import { switchSourceOfStatePath } from '@/lib/hot-water'
import {
  DISCOVERY_KINDS,
  SOURCE_KINDS,
  SOURCE_KIND_LABELS,
  SOURCE_KIND_NOUNS,
  sourceKindOf,
  systemForKind,
} from '@/lib/vessel-settings'

// A switch is the ninth kind of source an item can own; its id may hold dots,
// and Discovery never lists it.

describe('the switch source kind', () => {
  it('has a label and a noun like every other kind', () => {
    for (const kind of SOURCE_KINDS) {
      expect(SOURCE_KIND_LABELS[kind]).not.toBe('')
      expect(SOURCE_KIND_NOUNS[kind]).not.toBe('')
    }
    expect(SOURCE_KINDS).toContain('switch')
    expect(systemForKind('switch')).toBe('electrical')
  })

  it('is left out of the kinds Discovery lists', () => {
    expect(DISCOVERY_KINDS).not.toContain('switch')
    expect(DISCOVERY_KINDS).toHaveLength(SOURCE_KINDS.length - 1)
  })

  it('reads a source whose id has dots in it', () => {
    expect(sourceKindOf('electrical.switches.venus-0')).toBe('switch')
    expect(sourceKindOf('electrical.switches.gx.gxInternalRelay2')).toBe('switch')
    expect(sourceKindOf('electrical.switches.bank.1.3')).toBe('switch')
    expect(sourceKindOf('electrical.switches.bank.1.3.state')).toBeNull()
    expect(sourceKindOf('electrical.switches.venus-0.name')).toBeNull()
    expect(sourceKindOf('electrical.switches')).toBeNull()
    expect(sourceKindOf('electrical.switches.bank..3')).toBeNull()
    expect(sourceKindOf('electrical.switches.a/b')).toBeNull()
    expect(sourceKindOf('electrical.batteries.1')).toBe('battery')
  })

  it("turns a switch's state path into the source an item owns", () => {
    expect(switchSourceOfStatePath('electrical.switches.bank.1.3.state')).toBe('electrical.switches.bank.1.3')
  })
})
