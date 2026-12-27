import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { FloorplanTile, LiveFloorplanTile, type FloorplanTileProps } from '@/components/floorplan-tile'
import type { FloorplanReading } from '@/lib/dashboard-widgets'
import type { FloorplanLight, FloorplanSummary } from '@/lib/floorplan'
import { stubFloorplanSize } from '@/test/helpers/floorplan-size'

const asked = vi.fn()
let livePlans: FloorplanSummary[] = []
vi.mock('@/hooks/use-floorplans', () => ({ useFloorplans: () => ({ plans: livePlans, error: null }) }))
vi.mock('@/hooks/use-gauge-values', () => ({
  useGaugeSubset: (paths: string[]) => { asked(paths); return { values: {}, ages: {} } },
  useEngineStatuses: () => ({}),
}))
vi.mock('@/hooks/use-tanks-state', () => ({ useTankAlarmLevels: () => [] }))

const size = stubFloorplanSize()
afterEach(() => { vi.useRealTimers() })

const at = (name: string) => `electrical.switches.czone.${name}`
const GALLEY: FloorplanLight = { label: 'Galley', image: 'galley.webp', path: at('galley'), dimmable: true, lamps: [[0.25, 0.5], [0.75, 0.5]] }
const DECK: FloorplanLight = { label: 'Deck', image: 'deck.webp', path: at('deck'), dimmable: false, lamps: [[0.5, 1]] }

const PLAN: FloorplanSummary = {
  id: 'plan-1', name: 'Main deck', size: [2000, 1000], night: 'night.webp', day: 'day.webp',
  lights: [GALLEY, DECK], uploaded_at: '2026-01-01T00:00:00Z',
}

const DEPTH: FloorplanReading = { kind: 'builtin', builtin: 'depth', label: '', pin: null }

type Now = 'on' | 'off' | 'silent'
/** The live values for the galley (dimmed to 60%) and the deck. */
function boat(galley: Now, deck: Now) {
  const values: Record<string, number | null> = { 'builtin:depth': 4 }
  const ages: Record<string, number | null> = { 'builtin:depth': 1 }
  const set = (path: string, value: number, age: number) => { values[path] = value; ages[path] = age }
  const age = (now: Now) => (now === 'silent' ? 200 : 1)
  set(`${GALLEY.path}.state`, galley === 'off' ? 0 : 1, age(galley))
  set(`${GALLEY.path}.dimmingLevel`, 0.6, age(galley))
  set(`${DECK.path}.state`, deck === 'off' ? 0 : 1, age(deck))
  return { values, ages }
}

function props(galley: Now, deck: Now, over: Partial<FloorplanTileProps> = {}): FloorplanTileProps {
  return {
    config: { plan_id: 'plan-1', readings: [DEPTH] }, plans: [PLAN], plansError: null, ...boat(galley, deck),
    engines: {}, tanks: [], ctx: { items: [], profiles: [], reporting: null, loaded: true },
    distanceUnits: 'metric', night: false, editing: false, onConfigure: vi.fn(), ...over,
  }
}

const pictures = () => screen.queryAllByTestId('light-picture') as HTMLImageElement[]
const lamps = (kind: 'lit' | 'silent') => screen.queryAllByTestId('lamp').filter((l) => l.dataset.lamp === kind)
const summary = () => screen.queryByTestId('lights-summary')?.textContent ?? null
const rows = () => within(screen.getByRole('list', { name: 'Lights' })).getAllByRole('listitem').map((li) => li.textContent)
const base = () => screen.getByRole('img', { name: 'Main deck' })

describe.each([['wide', 1400], ['list', 500]])('lights in the %s layout', (_layout, width) => {
  beforeEach(() => { size.bodyWidth = width as number })

  it('adds a lit light\'s picture at night, at its level, with dots only until it arrives', () => {
    render(<FloorplanTile {...props('on', 'off', { night: true })} />)
    const [picture, ...rest] = pictures()
    expect(rest).toEqual([])
    expect(picture.getAttribute('src')).toContain('/api/floorplans/plan-1/galley.webp')
    expect(picture).toHaveAttribute('alt', '')
    expect(picture).toHaveAttribute('aria-hidden', 'true')
    expect(picture).toHaveClass('mix-blend-plus-lighter')
    expect(picture.style.opacity).toBe('0.6')
    expect(lamps('lit')).toHaveLength(2)
    fireEvent.load(picture)
    expect(screen.queryAllByTestId('lamp')).toHaveLength(0)
  })

  it('draws a light that doesn\'t dim at full', () => {
    render(<FloorplanTile {...props('off', 'on', { night: true })} />)
    expect(pictures().map((p) => p.style.opacity)).toEqual(['1'])
  })

  it('draws an amber dot at each lamp by day, and loads no light picture', () => {
    render(<FloorplanTile {...props('on', 'off')} />)
    expect(pictures()).toEqual([])
    const lit = lamps('lit')
    expect(lit.map((l) => [l.style.left, l.style.top])).toEqual([['25%', '50%'], ['75%', '50%']])
    for (const lamp of lit) {
      expect(lamp).toHaveClass('bg-amber-500', 'size-1.5', 'pointer-events-none')
      expect(lamp).toHaveAttribute('aria-hidden', 'true')
    }
  })

  it.each([false, true])('rings the lamps of a silent light, night %s', (night) => {
    render(<FloorplanTile {...props('silent', 'off', { night })} />)
    expect(pictures()).toEqual([])
    expect(lamps('silent')).toHaveLength(2)
    expect(lamps('silent')[0]).not.toHaveClass('bg-amber-500')
    expect(lamps('lit')).toHaveLength(0)
  })

  it.each([false, true])('draws nothing for a light that is off, night %s', (night) => {
    render(<FloorplanTile {...props('off', 'off', { night })} />)
    expect(pictures()).toEqual([])
    expect(screen.queryAllByTestId('lamp')).toHaveLength(0)
  })

  it('keeps the blending inside a box of its own, with the lamps in it', () => {
    render(<FloorplanTile {...props('on', 'silent', { night: true })} />)
    const box = base().parentElement!
    expect(box).toHaveClass('isolate')
    expect(box).toContainElement(pictures()[0])
    expect(box).toContainElement(lamps('silent')[0])
  })

  it('has nothing to tap', () => {
    const { container } = render(<FloorplanTile {...props('on', 'silent')} />)
    expect(screen.queryAllByRole('button')).toEqual([])
    expect(screen.queryAllByRole('slider')).toEqual([])
    expect(container.querySelectorAll('[tabindex]')).toHaveLength(0)
    expect(container.querySelector('.cursor-pointer')).toBeNull()
  })

  it('lists the lights in the plan\'s order', () => {
    render(<FloorplanTile {...props('on', 'on')} />)
    expect(rows()).toEqual(['Galley, 60%', 'Deck, On'])
  })

  it('says why a silent light has no figure', () => {
    render(<FloorplanTile {...props('silent', 'off')} />)
    expect(rows()).toEqual(['Galley, —, No reading for 3m', 'Deck, Off'])
  })

  it('leaves the readings alone when every light is silent', () => {
    render(<FloorplanTile {...props('silent', 'silent')} />)
    expect(summary()).toBe('Lights not reporting')
    expect(screen.getByRole('list', { name: 'Readings' }).textContent).toBe('Depth, 4.0 m')
  })
})

describe('the lights list', () => {
  it('has a heading in sight under the readings in the list layout', () => {
    size.bodyWidth = 500
    render(<FloorplanTile {...props('on', 'off')} />)
    const heading = screen.getByRole('heading', { name: 'Lights' })
    expect(heading.closest('.sr-only')).toBeNull()
    const readings = screen.getByRole('list', { name: 'Readings' })
    expect(readings.compareDocumentPosition(heading) & Node.DOCUMENT_POSITION_FOLLOWING).not.toBe(0)
  })

  it('is for screen readers only beside a wide picture', () => {
    render(<FloorplanTile {...props('on', 'off')} />)
    expect(screen.getByRole('list', { name: 'Lights' }).closest('.sr-only')).not.toBeNull()
  })

  it('is still there when the picture fails to load', () => {
    render(<FloorplanTile {...props('on', 'off')} />)
    fireEvent.error(base())
    expect(rows()).toEqual(['Galley, 60%', 'Deck, Off'])
    expect(screen.getByRole('list', { name: 'Lights' }).closest('.sr-only')).toBeNull()
    expect(summary()).toBe('1 light on')
  })

  it('is not there for a plan with no lights, or no plan', () => {
    const { rerender } = render(<FloorplanTile {...props('on', 'on', { plans: [{ ...PLAN, lights: [] }] })} />)
    expect(screen.queryByRole('list', { name: 'Lights' })).toBeNull()
    expect(summary()).toBeNull()
    rerender(<FloorplanTile {...props('on', 'on', { plans: [] })} />)
    expect(screen.queryByRole('list', { name: 'Lights' })).toBeNull()
    expect(summary()).toBeNull()
  })
})

describe('the header', () => {
  it('counts the lights beside the Configure button when editing', () => {
    render(<FloorplanTile {...props('on', 'silent', { editing: true })} />)
    expect(summary()).toBe('1 light on, 1 silent')
    const button = screen.getByRole('button', { name: 'Configure Main deck' })
    expect(button.parentElement).toContainElement(screen.getByTestId('lights-summary'))
  })

  it('gives way before the title or the button does', () => {
    render(<FloorplanTile {...props('on', 'on')} />)
    expect(screen.getByTestId('lights-summary')).toHaveClass('truncate', 'max-w-40', 'text-muted-foreground')
    expect(summary()).toBe('2 lights on')
  })
})

describe('a light picture that fails to load', () => {
  it('keeps that light\'s dots, and asks again after a minute', () => {
    vi.useFakeTimers()
    render(<FloorplanTile {...props('on', 'on', { night: true })} />)
    fireEvent.load(pictures()[1])
    fireEvent.error(pictures()[0])
    expect(pictures().map((p) => p.getAttribute('src')!.split('/').pop())).toEqual(['deck.webp'])
    expect(lamps('lit')).toHaveLength(2)
    expect(base()).toBeInTheDocument()
    act(() => { vi.advanceTimersByTime(59_000) })
    expect(pictures()).toHaveLength(1)
    act(() => { vi.advanceTimersByTime(1000) })
    expect(pictures()).toHaveLength(2)
    expect(lamps('lit')).toHaveLength(2)
    fireEvent.load(pictures()[0])
    expect(lamps('lit')).toHaveLength(0)
  })
})

describe('the live tile', () => {
  it('asks for the state and level of each light in its plan', () => {
    livePlans = [PLAN]
    render(<LiveFloorplanTile config={{ plan_id: 'plan-1', readings: [DEPTH] }} ctx={{ items: [], profiles: [], reporting: null, loaded: true }}
      distanceUnits="metric" night={false} editing={false} onConfigure={() => {}} />)
    expect(asked).toHaveBeenLastCalledWith([
      'builtin:depth',
      `${GALLEY.path}.state`, `${GALLEY.path}.dimmingLevel`,
      `${DECK.path}.state`, `${DECK.path}.dimmingLevel`,
    ])
  })
})
