import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { FloorplanTile, type FloorplanTileProps } from '@/components/floorplan-tile'
import { SecurityAlarmTile } from '@/components/security-alarm-tile'
import { SecurityPinDialog } from '@/components/security-pin-dialog'
import type { SecurityStatus } from '@/hooks/use-alarms'
import type { TankLevel } from '@/hooks/use-tanks-state'
import type { FloorplanReading, FloorplanWidgetConfig } from '@/lib/dashboard-widgets'
import type { EquipmentTileContext } from '@/lib/equipment-tiles'
import type { FloorplanSummary } from '@/lib/floorplan'

let heard: SecurityStatus | null = null
vi.mock('@/hooks/use-alarms', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/use-alarms')>()),
  useSecurityStatus: () => heard,
}))

// The tile measures itself; a test says how big it is.
let bodyWidth = 1400
const originalObserver = globalThis.ResizeObserver
beforeEach(() => {
  bodyWidth = 1400
  globalThis.ResizeObserver = class {
    constructor(private callback: ResizeObserverCallback) {}
    observe(el: Element) {
      const width = el.getAttribute('data-testid') === 'floorplan-body' ? bodyWidth : 1000
      this.callback([{ target: el, contentRect: { width, height: 600 } } as ResizeObserverEntry], this as unknown as ResizeObserver)
    }
    unobserve() {}
    disconnect() {}
  } as unknown as typeof ResizeObserver
})
afterEach(() => { globalThis.ResizeObserver = originalObserver })

const PLAN: FloorplanSummary = {
  id: 'plan-1', name: 'Main deck', size: [2000, 1000], night: 'night.webp', day: 'day.webp',
  light_count: 0, uploaded_at: '2026-01-01T00:00:00Z',
}

const ctx: EquipmentTileContext = {
  items: [
    { id: 'tank-1', name: 'Fuel port aft', sources: { tank: 'tanks.fuel.0' }, profile_id: '' },
    { id: 'eng-1', name: 'Port engine', sources: { engine: 'propulsion.port' }, profile_id: 'eng' },
  ],
  profiles: [{
    id: 'eng', name: 'Engine', gauges: [{
      path_suffix: 'temperature', label: 'Coolant', display: 'numeric', quantity: 'temperature', unit: 'C',
      min: 0, max: 120, zones: [{ direction: 'above', threshold: 90, state: 'warn' }],
    }],
  }],
  reporting: null,
  loaded: true,
}

const tanks = [{ id: 'fuel.0', kind: 'fuel', warn_percent: 50, alarm_percent: 20 } as TankLevel]

const TANK: FloorplanReading = { kind: 'equipment', equipment_id: 'tank-1', suffix: 'currentLevel', label: '', pin: null }
const COOLANT: FloorplanReading = { kind: 'equipment', equipment_id: 'eng-1', suffix: 'temperature', label: 'Coolant', pin: null }
const built = (builtin: string, pin: FloorplanReading['pin'] = null): FloorplanReading => ({ kind: 'builtin', builtin: builtin as never, label: '', pin })
const TANK_PATH = 'tanks.fuel.0.currentLevel'
const COOLANT_PATH = 'propulsion.port.temperature'

function props(readings: FloorplanReading[], over: Partial<FloorplanTileProps> = {}): FloorplanTileProps {
  const config: FloorplanWidgetConfig = { plan_id: 'plan-1', readings }
  return {
    config, plans: [PLAN], plansError: null, values: {}, ages: {}, engines: {}, tanks, ctx,
    distanceUnits: 'metric', night: false, editing: false, onConfigure: vi.fn(), ...over,
  }
}

/** Each list item as a screen reader has it: its text plus the warning icon's name. */
function items(): string[] {
  return screen.queryAllByRole('listitem').map((li) => {
    const icon = within(li).queryByRole('img')
    return `${li.textContent ?? ''}${icon ? icon.getAttribute('aria-label') : ''}`
  })
}

describe('readings that can\'t be read', () => {
  const depth = (value: number | null | undefined, age: number | null) =>
    props([built('depth')], { values: value === undefined ? {} : { 'builtin:depth': value }, ages: { 'builtin:depth': age } })

  it('shows a value 120 s old', () => {
    render(<FloorplanTile {...depth(4, 120)} />)
    expect(items()).toEqual(['Depth, 4.0 m'])
  })

  it('blanks a value 121 s old and says for how long', () => {
    render(<FloorplanTile {...depth(4, 121)} />)
    expect(items()).toEqual(['Depth, —, No reading for 2m'])
  })

  it('does not look live with a value of unknown age', () => {
    render(<FloorplanTile {...depth(4, null)} />)
    expect(items()).toEqual(['Depth, —, No reading time'])
  })

  it('says no reading for a null value', () => {
    render(<FloorplanTile {...depth(null, null)} />)
    expect(items()).toEqual(['Depth, —, No reading'])
  })

  it('judges each reading alone', () => {
    render(<FloorplanTile {...props([built('depth'), built('pressure')], {
      values: { 'builtin:depth': 4, 'builtin:pressure': 101320 }, ages: { 'builtin:depth': 500, 'builtin:pressure': 1 },
    })} />)
    expect(items()).toEqual(['Depth, —, No reading for 8m', 'Pressure, 1013.2 mb'])
  })

  it('says Off, not silent, for an engine that is switched off', () => {
    render(<FloorplanTile {...props([COOLANT], {
      values: { [COOLANT_PATH]: null }, ages: { [COOLANT_PATH]: null }, engines: { port: { id: 'port', state: 'off' } },
    })} />)
    expect(items()).toEqual(['Coolant, Off'])
  })

  it('says so for deleted equipment', () => {
    render(<FloorplanTile {...props([{ ...COOLANT, equipment_id: 'gone' }])} />)
    expect(items()).toEqual(['Coolant, —, Equipment removed'])
  })
})

describe('values', () => {
  it.each([
    [{ 'builtin:anchor.set': 0 }, { 'builtin:anchor.set': null }, 'Anchor, Not anchored'],
    [{ 'builtin:anchor.set': 1, 'builtin:anchor.radius': 40, 'builtin:anchor.distance': 12 }, { 'builtin:anchor.set': 1, 'builtin:anchor.radius': 1, 'builtin:anchor.distance': 1 }, 'Anchor, 12 of 40 m'],
    [{ 'builtin:anchor.set': 1, 'builtin:anchor.radius': 40, 'builtin:anchor.distance': null }, { 'builtin:anchor.set': 1 }, 'Anchor, —'],
    [{ 'builtin:anchor.set': 1, 'builtin:anchor.radius': 40, 'builtin:anchor.distance': 12 }, { 'builtin:anchor.set': 200 }, 'Anchor, —, No reading for 3m'],
  ])('anchor %#', (values, ages, expected) => {
    render(<FloorplanTile {...props([built('anchor')], { values, ages })} />)
    expect(items()).toEqual([expected])
  })

  it.each([
    [0, 'Solar, 240 W'],
    [1, 'Solar, 240 W, 1 solar charger silent'],
    [2, 'Solar, 240 W, 2 solar chargers silent'],
  ])('solar with %s silent', (silent, expected) => {
    render(<FloorplanTile {...props([built('solar')], {
      values: { 'builtin:solar.power': 240, 'builtin:solar.silent': silent }, ages: { 'builtin:solar.power': 1, 'builtin:solar.silent': 0 },
    })} />)
    expect(items()).toEqual([expected])
  })

  it('shows true wind in knots with degrees true', () => {
    render(<FloorplanTile {...props([built('true-wind')], {
      values: { 'builtin:true-wind.speed': 7.2, 'builtin:true-wind.direction': Math.PI * 0.75 },
      ages: { 'builtin:true-wind.speed': 1, 'builtin:true-wind.direction': 1 },
    })} />)
    expect(items()).toEqual(['True wind, 14 kts 135°T'])
  })

  it('shows depth in feet for an imperial boat', () => {
    render(<FloorplanTile {...props([built('depth')], { values: { 'builtin:depth': 4 }, ages: { 'builtin:depth': 1 }, distanceUnits: 'imperial' })} />)
    expect(items()).toEqual(['Depth, 13.1 ft'])
  })

  it('draws the house bank charge large', () => {
    render(<FloorplanTile {...props([built('house-bank')], { values: { 'builtin:house-bank.soc': 0.82 }, ages: { 'builtin:house-bank.soc': 1 } })} />)
    expect(items()).toEqual(['House bank, 82%'])
    expect(screen.getByText('82%', { selector: '[data-big]' })).toBeInTheDocument()
  })
})

describe('warning levels', () => {
  it('colours a tank from its own levels and marks the warning level', () => {
    render(<FloorplanTile {...props([TANK], { values: { [TANK_PATH]: 0.445 }, ages: { [TANK_PATH]: 1 } })} />)
    expect(items()).toEqual(['Fuel port aft, 44.5%below warning level'])
    expect(screen.getByRole('img', { name: 'below warning level' })).toBeInTheDocument()
    expect(screen.getByTestId('level-mark')).toHaveStyle({ left: '50%' })
  })

  it('has no icon on a healthy tank', () => {
    render(<FloorplanTile {...props([TANK], { values: { [TANK_PATH]: 0.8 }, ages: { [TANK_PATH]: 1 } })} />)
    expect(screen.queryByRole('img', { name: /level/ })).toBeNull()
  })

  it('colours an equipment reading from its profile\'s zones', () => {
    render(<FloorplanTile {...props([COOLANT], { values: { [COOLANT_PATH]: 368.15 }, ages: { [COOLANT_PATH]: 1 } })} />)
    expect(items()).toEqual(['Coolant, 95.0 °Cabove warning level'])
  })
})

describe('a reading judged as its alarm judges it', () => {
  const zones = [
    { direction: 'above', threshold: 95, state: 'warn' }, { direction: 'above', threshold: 105, state: 'alarm' },
    { direction: 'below', threshold: 40, state: 'warn' }, { direction: 'above', threshold: null, state: 'emergency' },
  ]
  const hot = { ...ctx, profiles: [{ ...ctx.profiles[0], gauges: [{ ...ctx.profiles[0].gauges![0], zones }] }] } as EquipmentTileContext
  it.each([
    [94, null], [95, null], [100, 'above warning level'], [110, 'above alarm level'], [125, 'above alarm level'], [30, 'below warning level'], [-5, 'below warning level'],
  ])('%s °C on a 0 to 120 scale: %s', (celsius, phrase) => {
    render(<FloorplanTile {...props([COOLANT], { ctx: hot, values: { [COOLANT_PATH]: celsius! + 273.15 }, ages: { [COOLANT_PATH]: 1 } })} />)
    if (phrase) expect(screen.getByRole('img', { name: phrase })).toBeInTheDocument()
    else expect(screen.queryByRole('img', { name: /level/ })).toBeNull()
  })
})

describe('what can be read', () => {
  it.each([62, 1.01, -0.05])('shows no level for a tank sender on the wrong scale: %s', (level) => {
    render(<FloorplanTile {...props([TANK], { values: { [TANK_PATH]: level }, ages: { [TANK_PATH]: 1 } })} />)
    expect(items()).toEqual(['Fuel port aft, —, No reading'])
  })
  it('says the profiles could not be read, not that the measure is missing', () => {
    render(<FloorplanTile {...props([COOLANT], { ctx: { ...ctx, profiles: [], profilesFailed: true } })} />)
    expect(items()).toEqual(["Coolant, —, The equipment profiles couldn't be read"])
  })
  it('tries a picture that failed again after a minute, since a wall display never reloads', () => {
    vi.useFakeTimers()
    try {
      render(<FloorplanTile {...props([])} />)
      fireEvent.error(screen.getByRole('img', { name: 'Main deck' }))
      expect(screen.queryByRole('img', { name: 'Main deck' })).toBeNull()
      act(() => { vi.advanceTimersByTime(60_000) })
      expect(screen.getByRole('img', { name: 'Main deck' })).toBeInTheDocument()
    } finally {
      vi.useRealTimers()
    }
  })
})

describe('layouts', () => {
  const pinned = built('depth', { x: 0.5, y: 0.5, label_y: -0.1, side: 'right' })
  it.each([
    [1079, 'list'],
    [1080, 'below'],
    [1339, 'below'],
    [1340, 'beside'],
  ])('%s px is %s', (width, layout) => {
    bodyWidth = width as number
    render(<FloorplanTile {...props([built('pressure'), pinned])} />)
    expect(screen.getByTestId('floorplan-body')).toHaveAttribute('data-layout', layout)
    const lists = screen.getAllByRole('list')
    if (layout === 'list') {
      // Dots only on the picture, every reading in one list, pinned first.
      expect(lists).toHaveLength(1)
      expect(items()[0]).toContain('Depth')
      expect(screen.queryByTestId('pin-label')).toBeNull()
    } else {
      expect(lists).toHaveLength(2)
      expect(screen.getByTestId('pin-label')).toBeInTheDocument()
    }
    expect(screen.getAllByTestId('pin-dot')).toHaveLength(1)
  })

  it('puts a label over the picture on a plate, and one outside it not', () => {
    render(<FloorplanTile {...props([
      built('depth', { x: 0.2, y: 0.5, label_y: 0.3, side: 'right' }),
      built('pressure', { x: 0.6, y: 0.5, label_y: 1.1, side: 'left' }),
    ])} />)
    const [inside, outside] = screen.getAllByTestId('pin-label')
    expect(inside.className).toContain('bg-card')
    expect(outside.className).not.toContain('bg-card')
  })

  it('keeps a pin on its spot when the list picture is letterboxed', () => {
    bodyWidth = 700
    render(<FloorplanTile {...props([built('depth', { x: 0.25, y: 0, label_y: -0.1, side: 'right' })])} />)
    // A 2:1 picture in the 1000 x 600 box the observer reports: 50 px down.
    const dot = screen.getByTestId('pin-dot')
    expect([dot.style.left, dot.style.top]).toEqual(['250px', '50px'])
  })

  it('moves crowded labels apart in the row, and leaves the pins where they are', () => {
    const at = (x: number) => ({ x, y: 0.5, label_y: 1.1, side: 'right' as const })
    render(<FloorplanTile {...props([built('depth', at(0.5)), built('pressure', at(0.51))])} />)
    const [first, second] = screen.getAllByTestId('pin-label').map((el) => parseFloat(el.style.left))
    expect(second - first).toBeGreaterThan(60)
    const [a, b] = screen.getAllByTestId('pin-dot').map((el) => parseFloat(el.style.left))
    expect(b - a).toBeLessThan(11)
  })

  it('lists the readings when a row has more labels than it can hold', () => {
    const many = Array.from({ length: 11 }, (_, i) => built('depth', { x: i / 11, y: 0.5, label_y: 1.1, side: 'right' }))
    render(<FloorplanTile {...props(many)} />)
    expect(screen.getByTestId('floorplan-body')).toHaveAttribute('data-layout', 'list')
  })
})

describe('the picture', () => {
  it('is the day picture on a light ground, with the plan\'s name as its text', () => {
    render(<FloorplanTile {...props([])} />)
    expect(screen.getByRole('img', { name: 'Main deck' }).getAttribute('src')).toContain('/api/floorplans/plan-1/day.webp')
  })

  it('is the night picture on a dark ground', () => {
    render(<FloorplanTile {...props([], { night: true })} />)
    expect(screen.getByRole('img', { name: 'Main deck' }).getAttribute('src')).toContain('night.webp')
  })

  it('says when it cannot load and keeps the readings', () => {
    render(<FloorplanTile {...props([built('depth')])} />)
    fireEvent.error(screen.getByRole('img', { name: 'Main deck' }))
    expect(screen.getByText('The picture couldn\'t be loaded.')).toBeInTheDocument()
    expect(items()).toHaveLength(1)
  })

  it('says Floorplan not found and lists every reading', () => {
    render(<FloorplanTile {...props([built('depth', { x: 0, y: 0, label_y: 0, side: 'right' })], { plans: [] })} />)
    expect(screen.getByText('Floorplan not found')).toBeInTheDocument()
    expect(items()).toHaveLength(1)
  })

  it('says when the list of plans failed to load', () => {
    render(<FloorplanTile {...props([built('depth')], { plans: null, plansError: 'HTTP 500' })} />)
    expect(screen.getByText(/Couldn't load the floorplans: HTTP 500/)).toBeInTheDocument()
    expect(items()).toHaveLength(1)
  })

  it('asks for a plan when none is chosen', () => {
    const onConfigure = vi.fn()
    render(<FloorplanTile {...props([], { config: { plan_id: '', readings: [] }, onConfigure })} />)
    fireEvent.click(screen.getByRole('button', { name: 'Choose a floorplan' }))
    expect(onConfigure).toHaveBeenCalled()
  })
})

const alarm = (over: Partial<SecurityStatus> = {}): SecurityStatus => ({
  set_up: true, mode: 'off', effective: 'off', away_in_seconds: 0, recorder: 'ok', ntfy_on: true, ...over,
})
const switched = (readings: FloorplanReading[], over: Partial<FloorplanTileProps> = {}, planId = 'plan-1') =>
  props(readings, { config: { plan_id: planId, readings, security_switch: true }, ...over })

const securityGroup = () => screen.getByRole('group', { name: 'Security alarm' })
const precedes = (a: Node, b: Node) => (a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING) !== 0
const readingList = () => screen.getByRole('list', { name: 'Readings' })

describe('the security alarm switch', () => {
  beforeEach(() => { heard = alarm() })

  it.each([
    ['beside', 1400],
    ['below', 1100],
  ])('sits before the readings in the %s layout', (layout, width) => {
    bodyWidth = width
    render(<FloorplanTile {...switched([built('depth')])} />)
    expect(screen.getByTestId('floorplan-body')).toHaveAttribute('data-layout', layout)
    expect(screen.getByRole('heading', { name: 'Security alarm' })).toBeInTheDocument()
    expect(precedes(securityGroup(), readingList())).toBe(true)
    // beside: the column comes before the picture; below: the band after it.
    expect(precedes(securityGroup(), screen.getByRole('img', { name: 'Main deck' }))).toBe(layout === 'beside')
    // beside: it scrolls with the readings. below: only the readings are capped
    // and scroll, so the reason a press was refused is never cut off.
    const box = securityGroup().closest('.overflow-y-auto')
    if (layout === 'beside') expect(box).toContainElement(readingList())
    else expect(box).toBeNull()
  })

  it('sits above the picture in the list layout', () => {
    bodyWidth = 500
    render(<FloorplanTile {...switched([built('depth')])} />)
    expect(screen.getByTestId('floorplan-body')).toHaveAttribute('data-layout', 'list')
    expect(precedes(securityGroup(), screen.getByRole('img', { name: 'Main deck' }))).toBe(true)
  })

  it('takes its room from the picture in the list, so a reading in alarm stays in sight', () => {
    bodyWidth = 500
    const { rerender } = render(<FloorplanTile {...switched([built('depth')])} />)
    const box = () => screen.getByRole('img', { name: 'Main deck' }).parentElement
    expect(box()).toHaveClass('max-h-1/4')
    rerender(<FloorplanTile {...props([built('depth')])} />)
    expect(box()).toHaveClass('max-h-1/2')
  })

  it('sits above the message with no plan chosen', () => {
    render(<FloorplanTile {...switched([built('depth')], {}, '')} />)
    expect(precedes(securityGroup(), screen.getByText('No floorplan chosen.'))).toBe(true)
  })

  it('sits above the message when the plan is missing', () => {
    render(<FloorplanTile {...switched([built('depth')], { plans: [] })} />)
    expect(precedes(securityGroup(), screen.getByText('Floorplan not found'))).toBe(true)
  })

  it('sits above the message when the picture fails', () => {
    render(<FloorplanTile {...switched([built('depth')])} />)
    fireEvent.error(screen.getByRole('img', { name: 'Main deck' }))
    expect(precedes(securityGroup(), screen.getByText("The picture couldn't be loaded."))).toBe(true)
  })

  it.each([1400, 1100, 500])('shows alone with no readings at width %s', (width) => {
    bodyWidth = width
    render(<FloorplanTile {...switched([])} />)
    expect(securityGroup()).toBeInTheDocument()
    expect(screen.queryAllByRole('listitem')).toHaveLength(0)
  })

  it.each([
    ['off', { security_switch: false }],
    ['absent', {}],
  ])('is not there when the option is %s', (_name, option) => {
    render(<FloorplanTile {...props([built('depth')], { config: { plan_id: 'plan-1', readings: [built('depth')], ...option } })} />)
    expect(screen.queryByRole('group', { name: 'Security alarm' })).toBeNull()
    expect(screen.queryByRole('heading', { name: 'Security alarm' })).toBeNull()
  })

  it('shows a placeholder until the status arrives', () => {
    heard = null
    render(<FloorplanTile {...switched([])} />)
    expect(screen.getByRole('heading', { name: 'Security alarm' })).toBeInTheDocument()
    expect(screen.getByText('--')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Away' })).toBeNull()
  })

  it('says it is not set up, and links to Settings', () => {
    heard = alarm({ set_up: false })
    const onOpen = vi.fn()
    render(<FloorplanTile {...switched([], { onOpenSecuritySettings: onOpen })} />)
    expect(screen.getByText("The security alarm isn't set up.")).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Open Settings, Security alarm' }))
    expect(onOpen).toHaveBeenCalled()
  })

  it('has no settings link where nobody can follow it', () => {
    heard = alarm({ set_up: false })
    render(<FloorplanTile {...switched([])} />)
    expect(screen.getByText("The security alarm isn't set up.")).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Settings/ })).toBeNull()
  })

  it('is disabled for a session that cannot write', () => {
    render(<FloorplanTile {...switched([], { readOnly: true })} />)
    for (const name of ['Off', 'Aboard', 'Away']) expect(screen.getByRole('button', { name })).toBeDisabled()
    expect(screen.getByText("View only: this sign-in can't switch the alarm.")).toBeInTheDocument()
  })

  it('sends the same PIN requests as the Security Alarm tile', async () => {
    const calls: { url: string; method: string; body: unknown }[] = []
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const body = JSON.parse(String(init?.body)) as { pin?: string }
      calls.push({ url: String(url), method: init?.method ?? 'GET', body })
      return body.pin === '246810'
        ? new Response(JSON.stringify(alarm()), { status: 200 })
        : new Response(JSON.stringify({ error: 'Enter the security PIN.', needs_pin: true }), { status: 403 })
    }))
    heard = alarm({ mode: 'away', effective: 'away' })
    async function turnOff(control: React.ReactNode) {
      calls.length = 0
      const view = render(<>{control}<SecurityPinDialog /></>)
      fireEvent.click(screen.getByRole('button', { name: 'Off' }))
      fireEvent.change(await screen.findByLabelText('Security PIN'), { target: { value: '246810' } })
      fireEvent.click(screen.getByRole('button', { name: 'OK' }))
      await waitFor(() => expect(screen.getByRole('button', { name: 'Off' })).toHaveAttribute('aria-pressed', 'true'))
      view.unmount()
      return [...calls]
    }
    try {
      const fromTile = await turnOff(<SecurityAlarmTile status={heard} />)
      const fromFloorplan = await turnOff(<FloorplanTile {...switched([])} />)
      expect(fromFloorplan.map((c) => c.body)).toEqual([{ mode: 'off' }, { mode: 'off', pin: '246810' }])
      expect(fromFloorplan).toEqual(fromTile)
    } finally {
      vi.unstubAllGlobals()
    }
  })
})
