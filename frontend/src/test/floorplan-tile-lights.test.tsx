import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { DisplayTransformContext } from '@/components/display-shell'
import { FloorplanTile, LiveFloorplanTile, type FloorplanTileProps } from '@/components/floorplan-tile'
import type { FloorplanReading } from '@/lib/dashboard-widgets'
import type { FloorplanLight, FloorplanSummary } from '@/lib/floorplan'
import { stubFloorplanSize } from '@/test/helpers/floorplan-size'
import { stubApi } from '@/test/helpers/stub-api'

const asked = vi.fn()
let livePlans: FloorplanSummary[] = []
vi.mock('@/hooks/use-floorplans', () => ({ useFloorplans: () => ({ plans: livePlans, error: null }) }))
vi.mock('@/hooks/use-gauge-values', () => ({
  useGaugeSubset: (paths: string[]) => { asked(paths); return { values: {}, ages: {} } },
  useEngineStatuses: () => ({}),
}))
vi.mock('@/hooks/use-tanks-state', () => ({ useTankAlarmLevels: () => [] }))
vi.mock('@/hooks/use-telemetry-stream', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/use-telemetry-stream')>()),
  useTelemetryStatus: () => 'connected',
}))

const size = stubFloorplanSize()
beforeEach(() => {
  stubApi({ 'GET /api/floorplans/plan-1/lights': { lights: [{ index: 0, can_switch: true, reason: '' }, { index: 1, can_switch: true, reason: '' }] } })
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

const at = (name: string) => `electrical.switches.czone.${name}`
const GALLEY: FloorplanLight = { label: 'Galley', image: 'galley.webp', path: at('galley'), dimmable: true, lamps: [[0.25, 0.5], [0.75, 0.5]] }
const DECK: FloorplanLight = { label: 'Deck', image: 'deck.webp', path: at('deck'), dimmable: false, lamps: [[0.5, 1]] }

const PLAN: FloorplanSummary = {
  id: 'plan-1', name: 'Main deck', size: [2000, 1000], night: 'night.webp', day: 'day.webp',
  lights: [GALLEY, DECK], uploaded_at: '2026-01-01T00:00:00Z', small: true,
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
    config: { plans: ['plan-1'], readings: [DEPTH] }, plans: [PLAN], plansError: null, ...boat(galley, deck),
    engines: {}, tanks: [], ctx: { items: [], profiles: [], reporting: null, loaded: true },
    distanceUnits: 'metric', night: false, editing: false, onConfigure: vi.fn(), ...over,
  }
}

const pictures = () => screen.queryAllByTestId('light-picture') as HTMLImageElement[]
const lamps = (kind: 'lit' | 'silent' | 'off') => screen.queryAllByTestId('lamp').filter((l) => l.dataset.lamp === kind)
const HINT = ". Opens the light's controls."
const summary = () => screen.queryByTestId('lights-summary')?.textContent ?? null
const rows = () => within(screen.getByRole('list', { name: 'Lights' })).getAllByRole('listitem').map((li) => li.textContent)
const base = () => screen.getByRole('img', { name: 'Main deck' })
const ringed = () => screen.queryAllByTestId('lamp-ring').map((r) => r.parentElement!.dataset.lampAt)

/** Presses and clicks the picture at a point of a 400 x 200 box in the screen's corner. */
function tapPicture(x: number, y: number, { from = [x, y] }: { from?: number[] } = {}) {
  const box = base().parentElement!
  box.getBoundingClientRect = () => ({ left: 0, top: 0, width: 400, height: 200, right: 400, bottom: 200, x: 0, y: 0, toJSON: () => ({}) })
  Object.defineProperty(box, 'clientWidth', { configurable: true, value: 400 })
  Object.defineProperty(box, 'clientHeight', { configurable: true, value: 200 })
  fireEvent.pointerDown(box, { clientX: from[0], clientY: from[1] })
  fireEvent.click(box, { clientX: x, clientY: y })
}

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
    expect(lamps('lit')).toHaveLength(0)
  })

  it('keeps the same lamp elements when a light changes state', () => {
    const view = render(<FloorplanTile {...props('off', 'off', { night: true })} />)
    const before = screen.getAllByTestId('lamp')
    for (const now of ['on', 'silent', 'off'] as const) {
      view.rerender(<FloorplanTile {...props(now, 'off', { night: true })} />)
      expect(screen.getAllByTestId('lamp')).toHaveLength(before.length)
      screen.getAllByTestId('lamp').forEach((lamp, i) => expect(lamp).toBe(before[i]))
    }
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

  it.each([false, true])('draws a small dim dot at each lamp of a light that is off, night %s', (night) => {
    render(<FloorplanTile {...props('off', 'off', { night })} />)
    expect(pictures()).toEqual([])
    expect(lamps('off')).toHaveLength(3)
    for (const lamp of lamps('off')) {
      expect(lamp).toHaveClass('size-1', 'bg-neutral-400/70', 'ring-1', 'ring-black/70', 'pointer-events-none')
      expect(lamp).not.toHaveClass('bg-amber-500')
    }
  })

  it('keeps the blending inside a box of its own, with the lamps in it', () => {
    render(<FloorplanTile {...props('on', 'silent', { night: true })} />)
    const box = base().parentElement!
    expect(box).toHaveClass('isolate')
    expect(box).toContainElement(pictures()[0])
    expect(box).toContainElement(lamps('silent')[0])
  })

  it('has nothing to tap while the page is edited', () => {
    const { container } = render(<FloorplanTile {...props('on', 'silent', { editing: true })} />)
    expect(screen.queryAllByRole('button').map((b) => b.getAttribute('aria-label'))).toEqual(['Configure Main deck'])
    expect(base().parentElement).not.toHaveClass('cursor-pointer')
    expect(container.querySelectorAll('[tabindex]')).toHaveLength(0)
    expect(rows()).toEqual(['Galley, 60%', 'Deck, —, No reading for 3m'])
    tapPicture(100, 100)
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('lists the lights in the plan\'s order, one button each', () => {
    render(<FloorplanTile {...props('on', 'on')} />)
    expect(rows()).toEqual(['Galley, 60%', 'Deck, On'])
    const buttons = screen.getAllByRole('button')
    expect(buttons).toHaveLength(2)
    expect(buttons[0]).toHaveAccessibleName(`Galley, 60%${HINT}`)
    expect(buttons[1]).toHaveAccessibleName(`Deck, On${HINT}`)
    for (const b of buttons) expect(b).toHaveClass('min-h-11')
  })

  it('says why a silent light has no figure', () => {
    render(<FloorplanTile {...props('silent', 'off')} />)
    expect(rows()).toEqual(['Galley, —, No reading for 3m', 'Deck, Off'])
    expect(screen.getAllByRole('button')[0]).toHaveAccessibleName(`Galley, —, No reading for 3m${HINT}`)
  })

  it('opens the panel of the lamp tapped on the picture, and moves to another', async () => {
    render(<FloorplanTile {...props('on', 'off')} />)
    expect(base().parentElement).toHaveClass('cursor-pointer')
    await act(async () => { tapPicture(110, 105) })
    expect(screen.getByRole('dialog', { name: 'Galley' })).toBeInTheDocument()
    expect(ringed()).toEqual(['0-0', '0-1'])
    await act(async () => { tapPicture(200, 200) })
    expect(screen.getByRole('dialog', { name: 'Deck' })).toBeInTheDocument()
    expect(screen.getAllByRole('dialog')).toHaveLength(1)
    expect(ringed()).toEqual(['1-0'])
  })

  it('opens nothing on a miss, and closes what is open', async () => {
    render(<FloorplanTile {...props('on', 'off')} />)
    await act(async () => { tapPicture(200, 30) })
    expect(screen.queryByRole('dialog')).toBeNull()
    await act(async () => { tapPicture(100, 100) })
    await act(async () => { tapPicture(200, 30) })
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(ringed()).toEqual([])
  })

  it('opens nothing for a press that moved more than 10 px', async () => {
    render(<FloorplanTile {...props('on', 'off')} />)
    await act(async () => { tapPicture(100, 100, { from: [100, 111] }) })
    expect(screen.queryByRole('dialog')).toBeNull()
    await act(async () => { tapPicture(100, 100, { from: [100, 110] }) })
    expect(screen.getByRole('dialog', { name: 'Galley' })).toBeInTheDocument()
  })

  it('mirrors the tap on an upside-down display', async () => {
    render(
      <DisplayTransformContext.Provider value={{ rotate: 180, scale: 1, dx: 0, dy: 0, clipElement: null }}>
        <FloorplanTile {...props('on', 'off')} />
      </DisplayTransformContext.Provider>,
    )
    // Deck's lamp is at the bottom middle of the plan, so it is at the top of the screen.
    await act(async () => { tapPicture(200, 0) })
    expect(screen.getByRole('dialog', { name: 'Deck' })).toBeInTheDocument()
  })

  it('returns focus to the row it was opened from', async () => {
    render(<FloorplanTile {...props('on', 'off')} />)
    const galley = screen.getByRole('button', { name: /^Galley/ })
    act(() => { galley.focus() })
    await act(async () => { fireEvent.click(galley) })
    await vi.waitFor(() => expect(screen.getByRole('dialog')).toContainElement(document.activeElement as HTMLElement))
    fireEvent.keyDown(document.activeElement!, { key: 'Escape' })
    await vi.waitFor(() => expect(document.activeElement).toBe(galley))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('rings the lamps of the light whose button has the focus', () => {
    render(<FloorplanTile {...props('off', 'on')} />)
    const galley = screen.getByRole('button', { name: /^Galley/ })
    expect(ringed()).toEqual([])
    act(() => { galley.focus() })
    expect(ringed()).toEqual(['0-0', '0-1'])
    act(() => { galley.blur() })
    expect(ringed()).toEqual([])
  })

  it('leaves the readings alone when every light is silent', () => {
    render(<FloorplanTile {...props('silent', 'silent')} />)
    expect(summary()).toBe('Lights not reporting')
    expect(screen.getByRole('list', { name: 'Readings' }).textContent).toBe('Depth, 4.0 m')
  })
})

describe('the wide layout\'s buttons', () => {
  it("ignores a rotation tag in every picture, as the server's small copies do", () => {
    render(<FloorplanTile {...props('on', 'on', { night: true })} />)
    expect(pictures()).toHaveLength(2)
    for (const img of [base(), ...pictures()]) expect(img).toHaveClass('[image-orientation:none]')
  })

  it('are in the screen reader list, one for each light', () => {
    render(<FloorplanTile {...props('on', 'off')} />)
    const buttons = screen.getAllByRole('button')
    expect(buttons).toHaveLength(2)
    for (const b of buttons) expect(b.closest('.sr-only')).not.toBeNull()
  })
})

describe('what lies over the picture', () => {
  const pinned: FloorplanReading = { kind: 'builtin', builtin: 'depth', label: '', pin: { x: 0.25, y: 0.5, label_y: 0.3, side: 'right', plan: 'plan-1' } }

  it('lets a tap through at the lines and the dots, and not at a label', async () => {
    const { container } = render(<FloorplanTile {...props('on', 'off', { config: { plans: ['plan-1'], readings: [pinned] } })} />)
    expect(container.querySelector('svg.absolute')).toHaveClass('pointer-events-none')
    expect(screen.getByTestId('pin-dot')).toHaveClass('pointer-events-none')
    expect(screen.getByTestId('pin-label')).not.toHaveClass('pointer-events-none')
    await act(async () => { fireEvent.click(screen.getByTestId('pin-label')) })
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('lets a tap through at the dots of the list picture', () => {
    size.bodyWidth = 500
    render(<FloorplanTile {...props('on', 'off', { config: { plans: ['plan-1'], readings: [pinned] } })} />)
    expect(screen.getByTestId('pin-dot')).toHaveClass('pointer-events-none')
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
    expect(screen.getAllByTestId('lamp').map((l) => l.dataset.lamp)).toEqual(['none', 'none', 'none'])
  })
})

describe('the live tile', () => {
  it('asks for the state and level of each light in its plan', () => {
    livePlans = [PLAN]
    render(<LiveFloorplanTile config={{ plans: ['plan-1'], readings: [DEPTH] }} ctx={{ items: [], profiles: [], reporting: null, loaded: true }}
      distanceUnits="metric" night={false} editing={false} onConfigure={() => {}} />)
    expect(asked).toHaveBeenLastCalledWith([
      'builtin:depth',
      `${GALLEY.path}.state`, `${GALLEY.path}.dimmingLevel`,
      `${DECK.path}.state`, `${DECK.path}.dimmingLevel`,
    ])
  })
})
