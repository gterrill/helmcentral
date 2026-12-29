import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { FloorplanTile, LiveFloorplanTile, type FloorplanTileProps } from '@/components/floorplan-tile'
import type { Pump } from '@/hooks/use-pumps-state'
import { resetQueryStore } from '@/lib/api-query'
import { json, pump } from './fixtures/pumps'
import { SecurityAlarmTile } from '@/components/security-alarm-tile'
import { SecurityPinDialog } from '@/components/security-pin-dialog'
import type { SecurityStatus } from '@/hooks/use-alarms'
import type { TankLevel } from '@/hooks/use-tanks-state'
import type { FloorplanReading, FloorplanWidgetConfig } from '@/lib/dashboard-widgets'
import type { EquipmentTileContext } from '@/lib/equipment-tiles'
import type { FloorplanSummary } from '@/lib/floorplan'
import { stubFloorplanSize } from '@/test/helpers/floorplan-size'

let heard: SecurityStatus | null = null
vi.mock('@/hooks/use-alarms', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/use-alarms')>()),
  useSecurityStatus: () => heard,
}))

const pumpsRead = vi.hoisted(() => vi.fn())
vi.mock('@/hooks/use-pumps-state', async (importOriginal) => {
  const real = await importOriginal<typeof import('@/hooks/use-pumps-state')>()
  return { ...real, usePumpsState: () => { pumpsRead(); return real.usePumpsState() } }
})

// The tile measures itself; a test says how big it is.
const size = stubFloorplanSize()

const PLAN: FloorplanSummary = {
  id: 'plan-1', name: 'Main deck', size: [2000, 1000], night: 'night.webp', day: 'day.webp',
  lights: [], uploaded_at: '2026-01-01T00:00:00Z', small: true,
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
type Spot = Omit<NonNullable<FloorplanReading['pin']>, 'plan'>
const built = (builtin: string, pin: Spot | null = null, plan = 'plan-1'): FloorplanReading => ({ kind: 'builtin', builtin: builtin as never, label: '', pin: pin && { ...pin, plan } })
const TANK_PATH = 'tanks.fuel.0.currentLevel'
const COOLANT_PATH = 'propulsion.port.temperature'

function props(readings: FloorplanReading[], over: Partial<FloorplanTileProps> = {}): FloorplanTileProps {
  const config: FloorplanWidgetConfig = { plans: ['plan-1'], readings }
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
    size.bodyWidth = width as number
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

  it.each([1400, 500])('draws reading pins in the text colour, apart from amber lamps, at %s px', (width) => {
    size.bodyWidth = width
    render(<FloorplanTile {...props([pinned])} />)
    expect(screen.getByTestId('pin-dot')).toHaveClass('bg-foreground', 'border-background')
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
    size.bodyWidth = 700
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
    render(<FloorplanTile {...props([], { config: { plans: [], readings: [] }, onConfigure })} />)
    fireEvent.click(screen.getByRole('button', { name: 'Choose a floorplan' }))
    expect(onConfigure).toHaveBeenCalled()
  })
})

describe('a tile with one level on show', () => {
  const SPOT = { x: 0.5, y: 0.5, label_y: 1.1, side: 'right' as const }
  const UNDER: FloorplanSummary = { ...PLAN, id: 'plan-2', name: 'Accommodations' }

  it.each([
    ['a plan the tile does not list', ['plan-1'], 'gone'],
    ['a second plan', ['plan-1', 'plan-2'], 'plan-2'],
  ])('keeps a pin on %s in the column', (_name, plans, pinPlan) => {
    const readings = [built('depth', SPOT), built('pressure', SPOT, pinPlan)]
    render(<FloorplanTile {...props(readings, { config: { plans, readings }, plans: [PLAN, UNDER] })} />)
    expect(screen.getByRole('img', { name: 'Main deck' })).toBeInTheDocument()
    expect(screen.queryByRole('img', { name: 'Accommodations' })).toBeNull()
    expect(screen.getAllByTestId('pin-dot')).toHaveLength(1)
    expect(within(screen.getByRole('list', { name: 'Readings on the picture' })).getAllByRole('listitem')).toHaveLength(1)
    expect(within(screen.getByRole('list', { name: 'Readings' })).getByRole('listitem')).toHaveTextContent('Pressure')
  })
})

const alarm = (over: Partial<SecurityStatus> = {}): SecurityStatus => ({
  set_up: true, mode: 'off', effective: 'off', away_in_seconds: 0, recorder: 'ok', ntfy_on: true, ...over,
})
const switched = (readings: FloorplanReading[], over: Partial<FloorplanTileProps> = {}, planId = 'plan-1') =>
  props(readings, { config: { plans: planId ? [planId] : [], readings, security_switch: true }, ...over })

const securityGroup = () => screen.getByRole('group', { name: 'Security alarm' })
const precedes = (a: Node, b: Node) => (a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING) !== 0
const readingList = () => screen.getByRole('list', { name: 'Readings' })

describe('the security alarm switch', () => {
  beforeEach(() => { heard = alarm() })

  it.each([
    ['beside', 1400],
    ['below', 1100],
  ])('sits before the readings in the %s layout', (layout, width) => {
    size.bodyWidth = width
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
    size.bodyWidth = 500
    render(<FloorplanTile {...switched([built('depth')])} />)
    expect(screen.getByTestId('floorplan-body')).toHaveAttribute('data-layout', 'list')
    expect(precedes(securityGroup(), screen.getByRole('img', { name: 'Main deck' }))).toBe(true)
  })

  it('takes its room from the picture in the list, so a reading in alarm stays in sight', () => {
    size.bodyWidth = 500
    const { rerender } = render(<FloorplanTile {...switched([built('depth')])} />)
    // The picture's own box sits inside the one whose height is capped.
    const box = () => screen.getByRole('img', { name: 'Main deck' }).parentElement!.parentElement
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
    size.bodyWidth = width
    render(<FloorplanTile {...switched([])} />)
    expect(securityGroup()).toBeInTheDocument()
    expect(screen.queryAllByRole('listitem')).toHaveLength(0)
  })

  it.each([
    ['off', { security_switch: false }],
    ['absent', {}],
  ])('is not there when the option is %s', (_name, option) => {
    render(<FloorplanTile {...props([built('depth')], { config: { plans: ['plan-1'], readings: [built('depth')], ...option } })} />)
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

const BLACK_PATH = 'tanks.blackWater.1.currentLevel'
const BLACK: FloorplanReading = { kind: 'equipment', equipment_id: 'black-1', suffix: 'currentLevel', label: '', pin: null }
const pinnedBlack = (label_y = 1.1): FloorplanReading => ({ ...BLACK, pin: { x: 0.5, y: 0.5, label_y, side: 'right', plan: 'plan-1' } })
const blackCtx: EquipmentTileContext = { ...ctx, items: [...ctx.items, { id: 'black-1', name: 'Black tank', sources: { tank: 'tanks.blackWater.1' }, profile_id: '' }] }
const blackTanks = [{ id: 'blackWater.1', label: 'Black water PORT', kind: 'waste', warn_percent: 80, alarm_percent: 90 } as TankLevel]
const macerator = (over: Partial<Pump> = {}) => pump({ tank_id: 'blackWater.1', ...over })
const running = macerator({ state: 'on', pumping: true })

function pumped(readings: FloorplanReading[] = [BLACK], over: Partial<FloorplanTileProps> = {}): FloorplanTileProps {
  return props(readings, {
    ctx: blackCtx, tanks: blackTanks, values: { [BLACK_PATH]: 0.45 }, ages: { [BLACK_PATH]: 1 },
    pumps: [macerator()], pumpsLive: true, interactive: true, ...over,
  })
}

const pumpButtons = () => screen.queryAllByRole('button', { name: /Opens the pump controls\.$/ })
const pumpPanel = () => screen.queryByRole('button', { name: /^(Start|Stop)$/ })
const openPumps = async () => {
  fireEvent.click(pumpButtons()[0])
  await screen.findByText('Macerator port')
}

describe('a tank reading with a pump', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(json({ runs: [] }))))
  })
  afterEach(() => {
    resetQueryStore()
    vi.unstubAllGlobals()
  })

  it.each([
    ['a row beside the picture', 1400, [BLACK]],
    ['a label on the picture', 1400, [pinnedBlack()]],
    ['a row under the picture', 1100, [BLACK]],
    ['a row in the list', 500, [BLACK]],
    ['a pinned reading in the list', 500, [pinnedBlack()]],
  ])('is one button as %s', async (_name, width, readings) => {
    size.bodyWidth = width
    render(<FloorplanTile {...pumped(readings)} />)
    expect(pumpButtons()).toHaveLength(1)
    const button = pumpButtons()[0]
    expect(button).toHaveAccessibleName('Black tank, 45.0%. Opens the pump controls.')
    expect(button).toHaveClass('focus-visible:ring-2')
    // 44 px either way: a row really is, and a label only reaches that far.
    const label = button.dataset.testid === 'pin-label'
    expect(button.classList.contains('min-h-11')).toBe(!label)
    expect(button.classList.contains('after:-inset-y-2.5')).toBe(label)
    await openPumps()
    expect(screen.getByText('Black water PORT')).toBeInTheDocument()
    expect(screen.getByText('45%')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Start' })).toBeEnabled()
  })

  it('gives the amps in the panel and reads no run history', async () => {
    render(<FloorplanTile {...pumped([BLACK], { pumps: [{ ...running, current_a: 8.2 }] })} />)
    await openPumps()
    expect(screen.getByText('Pumping, 8.2 A.')).toBeInTheDocument()
    expect(screen.queryByText('Recent runs')).toBeNull()
    expect(vi.mocked(fetch).mock.calls.some(([url]) => String(url).includes('/runs'))).toBe(false)
  })

  it('names the warning and the pump in the button', () => {
    render(<FloorplanTile {...pumped([BLACK], { values: { [BLACK_PATH]: 0.85 }, pumps: [running] })} />)
    expect(pumpButtons()[0]).toHaveAccessibleName('Black tank, 85.0%, above warning level, Pumping. Opens the pump controls.')
  })

  it('keeps the pumps working with no reading, and gives the panel no level', async () => {
    render(<FloorplanTile {...pumped([BLACK], { ages: { [BLACK_PATH]: 500 } })} />)
    expect(pumpButtons()[0]).toHaveAccessibleName('Black tank, —, No reading for 8m. Opens the pump controls.')
    await openPumps()
    expect(screen.queryByText('45%')).toBeNull()
    expect(screen.getByRole('button', { name: 'Start' })).toBeEnabled()
  })

  it('shows state and no buttons to a session that cannot write', async () => {
    render(<FloorplanTile {...pumped([BLACK], { readOnly: true })} />)
    await openPumps()
    expect(screen.getByText("View only: this sign-in can't switch the pump.")).toBeInTheDocument()
    expect(pumpPanel()).toBeNull()
  })

  it.each([
    ['no pump is on the tank', { pumps: [macerator({ tank_id: 'blackWater.2' })] }],
    ['the pump has no tank id', { pumps: [macerator({ tank_id: '' })] }],
    ['the tile is on a wall display', { interactive: false }],
    ['the layout is being edited', { editing: true }],
  ])('is plain when %s', (_name, over) => {
    render(<FloorplanTile {...pumped([BLACK, pinnedBlack()], over)} />)
    expect(pumpButtons()).toHaveLength(0)
  })

  it.each([1400, 500])('says Pumping on a wall display too, at %s px', (width) => {
    size.bodyWidth = width
    render(<FloorplanTile {...pumped([BLACK], { interactive: false, pumps: [running] })} />)
    expect(screen.getByText('Pumping')).toHaveClass('text-muted-foreground')
    expect(items()).toEqual(['Black tank, 45.0%, Pumping'])
  })

  it('says Still on in red, even with no level', () => {
    render(<FloorplanTile {...pumped([pinnedBlack()], { pumps: [macerator({ state: 'on', still_on: true, pumping: true })], values: {}, ages: {} })} />)
    expect(screen.getByText('Still on')).toHaveClass('text-red-600')
    expect(screen.queryByText('Pumping')).toBeNull()
  })

  it.each([
    ['the pumps stream is lost', { pumpsLive: false, pumps: [running] }],
    ['the pumps stream is lost, with a pump left on', { pumpsLive: false, pumps: [macerator({ state: 'on', still_on: true })] }],
    ['the level is old', { pumps: [running], ages: { [BLACK_PATH]: 500 } }],
    ['the pump is idle', { pumps: [macerator()] }],
  ])('says nothing of the pump when %s', (_name, over) => {
    render(<FloorplanTile {...pumped([BLACK], over)} />)
    expect(screen.queryByText('Pumping')).toBeNull()
    expect(screen.queryByText('Still on')).toBeNull()
  })

  it('makes room for the pump line in a label off the picture', () => {
    const lineTop = (pumps: Pump[]) => {
      const view = render(<FloorplanTile {...pumped([pinnedBlack(1.01)], { pumps })} />)
      const top = parseFloat(screen.getByTestId('pin-label').style.top)
      view.unmount()
      return top
    }
    expect(lineTop([running])).not.toBe(lineTop([macerator()]))
  })

  it.each([
    ['the layout is edited', { editing: true }],
    ['the tile stops being interactive', { interactive: false }],
    ['the pump leaves the list', { pumps: [] }],
    ['the plan changes', { config: { plans: ['plan-2'], readings: [BLACK] } }],
  ])('closes its panel when %s, and keeps it closed', async (_name, over) => {
    const view = render(<FloorplanTile {...pumped()} />)
    await openPumps()
    view.rerender(<FloorplanTile {...pumped([BLACK], over)} />)
    await waitFor(() => expect(pumpPanel()).toBeNull())
    view.rerender(<FloorplanTile {...pumped()} />)
    expect(pumpButtons()).toHaveLength(1)
    expect(pumpPanel()).toBeNull()
  })

  it('keeps its panel when the picture fails and the reading moves to the list', async () => {
    render(<FloorplanTile {...pumped()} />)
    await openPumps()
    fireEvent.error(screen.getByRole('img', { name: 'Main deck' }))
    expect(screen.getByTestId('floorplan-body')).toHaveAttribute('data-layout', 'list')
    await waitFor(() => expect(pumpPanel()).not.toBeNull())
  })
})

describe('a tank label beside a lamp', () => {
  const LAMP_PLAN: FloorplanSummary = {
    ...PLAN,
    lights: [{ label: 'Galley', image: 'galley.webp', path: 'electrical.switches.czone.galley', dimmable: false, lamps: [[0.5, 0.5]] }],
  }
  const lit = (over: Partial<FloorplanTileProps> = {}) => pumped([pinnedBlack(0.5)], {
    plans: [LAMP_PLAN],
    values: { [BLACK_PATH]: 0.45, 'electrical.switches.czone.galley.state': 0 },
    ages: { [BLACK_PATH]: 1, 'electrical.switches.czone.galley.state': 1 },
    ...over,
  })
  const lightPanel = () => screen.queryByRole('dialog', { name: 'Galley' })
  const rect = (el: Element, top: number, height: number, left = 0, width = 1000) => {
    el.getBoundingClientRect = () => ({ left, top, width, height, right: left + width, bottom: top + height, x: left, y: top, toJSON: () => ({}) })
  }
  /** The lamp is at 500, 250 on the screen; the label is drawn from `labelTop`, 42 px tall. */
  const stand = (labelTop: number) => {
    const box = screen.getByRole('img', { name: 'Main deck' }).parentElement!
    rect(box, 0, 500)
    Object.defineProperty(box, 'clientWidth', { value: 1000, configurable: true })
    Object.defineProperty(box, 'clientHeight', { value: 500, configurable: true })
    rect(screen.getByTestId('pin-label'), labelTop, 42, 480, 100)
  }
  const tap = (el: Element, y: number) => fireEvent.click(el, { clientX: 500, clientY: y, detail: 1 })

  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(json({ runs: [], lights: [] }))))
  })
  afterEach(() => {
    resetQueryStore()
    vi.unstubAllGlobals()
  })

  it('gives a tap on the lamp, in the label\'s larger touch area, to the lamp', async () => {
    render(<FloorplanTile {...lit()} />)
    stand(258)
    tap(pumpButtons()[0], 250)
    expect(await screen.findByRole('dialog', { name: 'Galley' })).toBeInTheDocument()
    expect(screen.queryByText('Macerator port')).toBeNull()
  })

  it('opens the pumps from a tap on the label itself, and the tap does not reach the picture', async () => {
    render(<FloorplanTile {...lit()} />)
    stand(240)
    tap(pumpButtons()[0], 250)
    expect(await screen.findByText('Macerator port')).toBeInTheDocument()
    expect(lightPanel()).toBeNull()
  })

  it('keeps one panel open: each closes the other', async () => {
    size.bodyWidth = 500
    render(<FloorplanTile {...lit()} />)
    const lightButton = screen.getByRole('button', { name: /Opens the light's controls/ })
    fireEvent.click(lightButton)
    expect(await screen.findByRole('dialog', { name: 'Galley' })).toBeInTheDocument()
    fireEvent.click(pumpButtons()[0])
    expect(await screen.findByText('Macerator port')).toBeInTheDocument()
    await waitFor(() => expect(lightPanel()).toBeNull())
    fireEvent.click(lightButton)
    expect(await screen.findByRole('dialog', { name: 'Galley' })).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByText('Macerator port')).toBeNull())
  })
})

describe('a pump panel that is open', () => {
  it('has the focus itself, so Enter held on the reading never starts the pump', async () => {
    render(<FloorplanTile {...pumped()} />)
    pumpButtons()[0].focus()
    fireEvent.click(pumpButtons()[0], { detail: 0 })
    await waitFor(() => expect(screen.getByRole('dialog')).toHaveFocus())
  })

  it('stays open while a picture that failed is asked for again', async () => {
    vi.useFakeTimers()
    size.bodyWidth = 500
    render(<FloorplanTile {...pumped()} />)
    fireEvent.error(screen.getByRole('img', { name: 'Main deck' }))
    fireEvent.click(pumpButtons()[0])
    await act(() => vi.advanceTimersByTimeAsync(100))
    expect(pumpPanel()).not.toBeNull()
    await act(() => vi.advanceTimersByTimeAsync(60_000))
    fireEvent.error(screen.getByRole('img', { name: 'Main deck' }))
    await act(() => vi.advanceTimersByTimeAsync(100))
    expect(pumpPanel()).not.toBeNull()
    vi.useRealTimers()
  })

  it('gives a row in the list a real height, not a touch area a scroller would clip', () => {
    render(<FloorplanTile {...pumped()} />)
    expect(pumpButtons()[0]).toHaveClass('min-h-11')
    expect(pumpButtons()[0].className).not.toContain('after:')
  })
})

describe('the pumps stream', () => {
  beforeEach(() => {
    pumpsRead.mockClear()
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(json([]))))
  })
  afterEach(() => {
    resetQueryStore()
    vi.unstubAllGlobals()
  })

  const live = (readings: FloorplanReading[]) => (
    <LiveFloorplanTile config={{ plans: [], readings }} ctx={blackCtx} distanceUnits="metric" night={false} editing={false} interactive onConfigure={() => {}} />
  )

  it('is read only when some reading is a tank', () => {
    render(live([built('depth'), COOLANT]))
    expect(pumpsRead).not.toHaveBeenCalled()
  })

  it('is read for a tank', () => {
    render(live([BLACK]))
    expect(pumpsRead).toHaveBeenCalled()
  })
})
