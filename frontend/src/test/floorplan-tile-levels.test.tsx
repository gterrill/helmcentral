import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { DisplayTransformContext, type DisplayTransform } from '@/components/display-shell'
import { FloorplanTile, type FloorplanTileProps } from '@/components/floorplan-tile'
import { resetQueryStore } from '@/lib/api-query'
import type { FloorplanReading } from '@/lib/dashboard-widgets'
import type { EquipmentTileContext } from '@/lib/equipment-tiles'
import type { FloorplanLight, FloorplanSummary } from '@/lib/floorplan'
import { WallPageActiveContext } from '@/lib/wall-page-active'
import type { TankLevel } from '@/hooks/use-tanks-state'
import { stubFloorplanSize, stubPictureBox } from '@/test/helpers/floorplan-size'
import { jsonResponse } from '@/test/helpers/stub-api'
import { pump } from './fixtures/pumps'

vi.mock('@/hooks/use-telemetry-stream', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/use-telemetry-stream')>()),
  useTelemetryStatus: () => 'connected',
}))

vi.mock('@/hooks/use-alarms', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/use-alarms')>()),
  useSecurityStatus: () => ({ set_up: false }),
}))

const size = stubFloorplanSize()

const at = (name: string) => `electrical.switches.czone.${name}`
const light = (label: string, lamps: [number, number][]): FloorplanLight =>
  ({ label, image: `${label.toLowerCase()}.webp`, path: at(label.toLowerCase()), dimmable: false, lamps })
const HELM = light('Helm', [[0.5, 0.5]])
const GALLEY = light('Galley', [[0.25, 0.5]])
const SALOON = light('Saloon', [[0.75, 0.5]])

const plan = (id: string, name: string, lights: FloorplanLight[]): FloorplanSummary =>
  ({ id, name, size: [2000, 1000], night: 'night.webp', day: 'day.webp', lights, uploaded_at: '2026-01-01T00:00:00Z', small: true })
const FLY = plan('fly', 'Flybridge', [HELM])
const MAIN = plan('main', 'Main deck', [GALLEY, SALOON])
const HULLS = plan('hulls', 'Accommodations', [])
const PLANS = [FLY, MAIN, HULLS]

const ctx: EquipmentTileContext = {
  items: [{ id: 'black', name: 'Black tank', sources: { tank: 'tanks.blackWater.1' }, profile_id: '' }],
  profiles: [], reporting: null, loaded: true,
}
const tanks = [{ id: 'blackWater.1', label: 'Black water', kind: 'waste', warn_percent: 80, alarm_percent: 90 } as TankLevel]
const TANK_PATH = 'tanks.blackWater.1.currentLevel'

const spot = (plan: string) => ({ x: 0.5, y: 0.5, label_y: 1.1, side: 'right' as const, plan })
const DEPTH: FloorplanReading = { kind: 'builtin', builtin: 'depth', label: '', pin: null }
const PRESSURE: FloorplanReading = { kind: 'builtin', builtin: 'pressure', label: '', pin: spot('main') }
const BLACK: FloorplanReading = { kind: 'equipment', equipment_id: 'black', suffix: 'currentLevel', label: '', pin: spot('hulls') }

type Over = Partial<FloorplanTileProps> & { tank?: number; on?: string[] }

function props({ tank = 0.4, on = ['helm', 'galley'], ...over }: Over = {}): FloorplanTileProps {
  const values: Record<string, number | null> = { 'builtin:depth': 4, 'builtin:pressure': 101320, [TANK_PATH]: tank }
  const ages: Record<string, number | null> = { 'builtin:depth': 1, 'builtin:pressure': 1, [TANK_PATH]: 1 }
  for (const name of ['helm', 'galley', 'saloon']) {
    values[`${at(name)}.state`] = on.includes(name) ? 1 : 0
    ages[`${at(name)}.state`] = 1
  }
  return {
    config: { plans: ['fly', 'main', 'hulls'], readings: [DEPTH, PRESSURE, BLACK] }, plans: PLANS, plansError: null,
    values, ages, engines: {}, tanks, ctx, distanceUnits: 'metric', night: true, editing: false, onConfigure: vi.fn(), ...over,
  }
}

let decodes: (() => void)[] = []
const realDecode = HTMLImageElement.prototype.decode
beforeEach(() => {
  vi.useFakeTimers()
  size.bodyWidth = 1700
  decodes = []
  HTMLImageElement.prototype.decode = function () { return new Promise<void>((resolve) => { decodes.push(resolve) }) }
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
  HTMLImageElement.prototype.decode = realDecode
  resetQueryStore()
})

const after = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))

interface Around { wall?: DisplayTransform | null; active?: boolean }
function Boat({ tile, wall = null, active = true }: Around & { tile: FloorplanTileProps }) {
  return (
    <DisplayTransformContext.Provider value={wall}>
      <WallPageActiveContext.Provider value={active}>
        <FloorplanTile {...tile} />
      </WallPageActiveContext.Provider>
    </DisplayTransformContext.Provider>
  )
}
function boat(over: Over = {}, around: Around = {}) {
  const view = render(<Boat tile={props(over)} {...around} />)
  return { ...view, set: (next: Over = over, then: Around = around) => view.rerender(<Boat tile={props(next)} {...then} />) }
}

const nav = () => screen.getByRole('navigation', { name: 'Levels' })
const nameButton = (name: string) => within(nav()).getByRole('button', { name: new RegExp(`^${name}`) })
const openLevel = (name: string) => fireEvent.click(nameButton(name))
const allLevels = () => screen.queryByRole('button', { name: 'All levels' })
const title = () => screen.getByRole('heading', { level: 2 }).textContent
const layout = () => screen.getByTestId('floorplan-body').dataset.layout
const summary = () => screen.queryByTestId('lights-summary')?.textContent ?? null
const plates = () => screen.queryAllByTestId('level-plate')
const images = (root: ParentNode = document.body) => [...root.querySelectorAll('img')]
const file = (img: Element) => img.getAttribute('src')!.replace(/^.*\/api\/floorplans\//, '')
const files = () => images().map(file)
const visible = () => images().filter((i) => !i.classList.contains('invisible')).map(file)
const lit = () => screen.queryAllByTestId('lamp').filter((l) => l.dataset.lamp === 'lit')
/** The box of the open level's picture. */
const box = () => screen.getAllByTestId('lamp')[0].parentElement!
const image = (name: string) => images().find((i) => file(i) === name)!
async function decoded(...names: string[]) {
  for (const name of names) fireEvent.load(image(name))
  await act(async () => { decodes.splice(0).forEach((resolve) => resolve()) })
}

/** A tap on the open level's lamp at `x` of the picture, on a box drawn 400 px wide at 0.5 scale of its layout. */
function tapLamp(x: number, { scale = 1, upsideDown = false } = {}) {
  const el = screen.getAllByTestId('lamp')[0].parentElement!
  stubPictureBox(el, scale)
  const point = upsideDown
    ? { clientX: (1 - x) * 400 * scale, clientY: 100 * scale }
    : { clientX: x * 400 * scale, clientY: 100 * scale }
  fireEvent.pointerDown(el, point)
  fireEvent.click(el, { ...point, detail: 1 })
}
/** A press by a finger or a mouse; a plain fireEvent.click is a keyboard's. */
const press = (el: Element) => fireEvent.click(el, { detail: 1 })

describe('the overview', () => {
  it('is titled Floorplan, counts every level\'s lights and names each level', () => {
    boat()
    expect(title()).toBe('Floorplan')
    expect(summary()).toBe('2 lights on')
    const names = within(nav()).getAllByRole('button')
    expect(names.map((b) => b.textContent)).toEqual([
      'Flybridge, 1 light on',
      'Main deck, 1 light on, Pressure, 1013.2 mb',
      'Accommodations, Black tank, 40.0%',
    ])
    expect(allLevels()).toBeNull()
    expect(within(screen.getByRole('list', { name: 'Readings' })).getByRole('listitem')).toHaveTextContent('Depth')
  })

  it('counts a circuit on two levels once', () => {
    boat({ plans: [FLY, { ...MAIN, lights: [HELM, GALLEY] }, HULLS] })
    expect(summary()).toBe('2 lights on')
  })

  it('draws only small pictures, the lit lights\' over their level by night', () => {
    boat()
    expect(plates()).toHaveLength(3)
    expect(files()).toEqual([
      'fly/night.webp?size=small', 'fly/helm.webp?size=small',
      'main/night.webp?size=small', 'main/galley.webp?size=small',
      'hulls/night.webp?size=small',
    ])
    expect(images(plates()[0])[1]).toHaveClass('mix-blend-plus-lighter')
    expect(lit()).toHaveLength(0)
  })

  it('gives each plate its drawn size, with no transform, and fills it with its pictures', () => {
    boat()
    // Three 2000 x 1000 pictures in an area of 1000 x 600: 192 px tall in rows of 200.
    const style = plates()[1].style
    expect(parseFloat(style.height)).toBeCloseTo(192, 6)
    expect(parseFloat(style.width)).toBeCloseTo(192 / 0.574 * 2, 6)
    expect(parseFloat(style.top)).toBeCloseTo(204, 6)
    expect(parseFloat(style.left)).toBeCloseTo((1000 - 192 / 0.574 * 2) / 2, 6)
    expect(style.transform).toBe('')
    expect(plates()[1]).toHaveClass('isolate')
    for (const img of images(plates()[1])) {
      expect(img).toHaveClass('object-fill')
      expect(img).not.toHaveClass('object-contain')
    }
  })

  it.each([true, false])('puts out every light of two circuits that share a picture (night %s)', (night) => {
    const plans = [{ ...MAIN, lights: [HELM, GALLEY, { ...SALOON, image: GALLEY.image }] }, FLY]
    const config = { plans: ['main', 'fly'], readings: [] }
    const view = boat({ night, plans, config, on: ['helm', 'galley', 'saloon'] })
    view.set({ night, plans, config, on: ['galley', 'saloon'] })
    view.set({ night, plans, config, on: [] })
    expect(files()).toEqual(['main', 'fly'].map((id) => `${id}/${night ? 'night' : 'day'}.webp?size=small`))
    expect(lit()).toHaveLength(0)
  })

  it('decodes its pictures before they are painted, so going back shows no blank level', () => {
    boat()
    for (const img of images()) expect(img).toHaveAttribute('decoding', 'sync')
  })

  it('leaves the names 244 px beside the 16 px gap', () => {
    boat()
    expect(nav()).toHaveClass('w-[244px]')
    expect(nav().parentElement).toHaveClass('gap-4')
  })

  it('asks for no full-size picture when a small one fails', () => {
    boat()
    fireEvent.error(image('main/galley.webp?size=small'))
    expect(lit()).toHaveLength(1)
    fireEvent.error(image('main/night.webp?size=small'))
    expect(screen.getByText('Picture not loaded')).toBeInTheDocument()
    expect(files().every((f) => f.endsWith('?size=small'))).toBe(true)
    expect(files().some((f) => f.startsWith('main/'))).toBe(false)
    expect(layout()).toBe('beside')
    expect(plates()).toHaveLength(2)
    openLevel('Main deck')
    expect(title()).toBe('Main deck')
  })

  it('asks for nothing of a plan with no small copies', () => {
    boat({ plans: [{ ...FLY, small: false }, MAIN, HULLS] })
    expect(files().some((f) => f.startsWith('fly/'))).toBe(false)
    expect(screen.getByText('Picture not loaded')).toBeInTheDocument()
  })

  it('draws day pictures, and a dot only at each lit lamp, not scaled with the picture', () => {
    boat({ night: false })
    expect(files()).toEqual(['fly/day.webp?size=small', 'main/day.webp?size=small', 'hulls/day.webp?size=small'])
    expect(lit()).toHaveLength(2)
    expect(screen.getAllByTestId('lamp')).toHaveLength(2)
    for (const dot of lit()) expect(dot.closest('[data-testid="level-plate"]')).toBeNull()
    expect(screen.queryByTestId('lamp-ring')).toBeNull()
  })

  it('says a missing plan is not found, and still opens it', () => {
    boat({ plans: [FLY, HULLS] })
    expect(plates()).toHaveLength(2)
    openLevel('Floorplan not found')
    expect(screen.getByText('Floorplan not found', { selector: 'p' })).toBeInTheDocument()
    expect(within(screen.getByRole('list', { name: 'Readings on this level' })).getByRole('listitem')).toHaveTextContent('Pressure')
    expect(allLevels()).toBeInTheDocument()
  })

  it('opens a level from a tap on its picture, which the keyboard and a screen reader pass by', () => {
    boat()
    const plate = plates()[1]
    expect(plate).toHaveAttribute('aria-hidden', 'true')
    expect(plate).not.toHaveAttribute('tabindex')
    fireEvent.click(plate)
    expect(title()).toBe('Main deck')
  })

  it('has nothing to open while the page is edited', () => {
    boat({ editing: true })
    expect(within(nav()).queryAllByRole('button')).toHaveLength(0)
    expect(nav()).toHaveTextContent('Main deck')
    fireEvent.click(plates()[1])
    expect(title()).toBe('Floorplan')
  })

  it('stays where it is when a warning arrives', () => {
    const view = boat()
    view.set({ tank: 0.95 })
    expect(title()).toBe('Floorplan')
    openLevel('Flybridge')
    view.set({ tank: 0.85 })
    expect(title()).toBe('Flybridge')
  })

  it('lists every reading while the plans are still loading', () => {
    boat({ plans: null })
    expect(screen.getByText('Loading the floorplan…')).toBeInTheDocument()
    const readings = within(screen.getByRole('list', { name: 'Readings' })).getAllByRole('listitem')
    expect(readings.map((li) => li.textContent)).toEqual(['Depth, 4.0 m', 'Pressure, 1013.2 mb', 'Black tank, 40.0%'])
    expect(screen.queryByRole('navigation', { name: 'Levels' })).toBeNull()
  })

  it('is not there for a tile with one plan', () => {
    boat({ config: { plans: ['main'], readings: [] } })
    expect(screen.queryByRole('navigation', { name: 'Levels' })).toBeNull()
    expect(title()).toBe('Main deck')
    expect(files()).toEqual(['main/night.webp', 'main/galley.webp'])
    expect(image('main/night.webp')).not.toHaveClass('invisible')
  })
})

describe('a level open', () => {
  it('has its own pins and lights, the column, and the names as cards', () => {
    boat()
    openLevel('Main deck')
    expect(title()).toBe('Main deck')
    expect(summary()).toBe('2 lights on')
    expect(screen.getByRole('list', { name: 'Readings on the picture' })).toHaveTextContent('Pressure')
    expect(screen.getByRole('list', { name: 'Readings' })).toHaveTextContent('Depth')
    expect(screen.getByRole('list', { name: 'Readings' })).not.toHaveTextContent('Black')
    expect(nameButton('Main deck')).toHaveAttribute('aria-current', 'true')
    expect(nameButton('Flybridge')).not.toHaveAttribute('aria-current')
    expect(allLevels()).toBeInTheDocument()
    expect(plates()).toHaveLength(0)
  })

  it('shows the small pictures until the full ones have decoded, never both', async () => {
    boat()
    openLevel('Main deck')
    expect(visible()).toEqual(['main/night.webp?size=small', 'main/galley.webp?size=small'])
    expect(files()).toEqual(['main/night.webp?size=small', 'main/night.webp', 'main/galley.webp?size=small', 'main/galley.webp'])
    const full = image('main/night.webp')
    fireEvent.load(full)
    expect(visible()).toContain('main/night.webp?size=small')
    expect(visible()).not.toContain('main/night.webp')
    await act(async () => { decodes.splice(0).forEach((resolve) => resolve()) })
    expect(visible()).toEqual(['main/night.webp', 'main/galley.webp?size=small'])
    expect(image('main/night.webp')).toBe(full)
    await decoded('main/galley.webp')
    expect(files()).toEqual(['main/night.webp', 'main/galley.webp'])
  })

  it('unmounts the full-size pictures on going back', async () => {
    boat()
    openLevel('Main deck')
    await decoded('main/night.webp', 'main/galley.webp')
    fireEvent.click(allLevels()!)
    expect(files().every((f) => f.endsWith('?size=small'))).toBe(true)
    // And asks again for the small ones first the next time.
    openLevel('Main deck')
    expect(visible()).toEqual(['main/night.webp?size=small', 'main/galley.webp?size=small'])
  })

  it('keeps a level sharp when the picture of the one before it decodes late', async () => {
    boat({ on: [] })
    openLevel('Main deck')
    fireEvent.load(image('main/night.webp'))
    const late = decodes.splice(0)
    openLevel('Flybridge')
    await decoded('fly/night.webp')
    expect(visible()).toEqual(['fly/night.webp'])
    await act(async () => { late.forEach((resolve) => resolve()) })
    expect(visible()).toEqual(['fly/night.webp'])
  })

  it('stays on the small picture when the full one fails, and asks again after a minute', async () => {
    boat()
    openLevel('Main deck')
    fireEvent.error(image('main/night.webp'))
    fireEvent.error(image('main/galley.webp'))
    expect(files()).toEqual(['main/night.webp?size=small', 'main/galley.webp?size=small'])
    await after(60_000)
    expect(files()).toContain('main/night.webp')
    expect(files()).toContain('main/galley.webp')
  })

  it('keeps a light\'s dots until one of its pictures has loaded', async () => {
    boat()
    openLevel('Main deck')
    expect(lit()).toHaveLength(1)
    fireEvent.load(image('main/galley.webp?size=small'))
    expect(lit()).toHaveLength(0)
    await decoded('main/galley.webp')
    expect(lit()).toHaveLength(0)
  })

  it('says so when neither picture loads, with its readings and lights, and the layout unchanged', () => {
    boat()
    openLevel('Main deck')
    fireEvent.error(image('main/night.webp'))
    fireEvent.error(image('main/night.webp?size=small'))
    expect(screen.getByText("The picture couldn't be loaded.")).toBeInTheDocument()
    expect(layout()).toBe('beside')
    expect(screen.getByRole('list', { name: 'Readings on this level' })).toHaveTextContent('Pressure')
    expect(screen.getByRole('list', { name: 'Lights' }).closest('.sr-only')).toBeNull()
    openLevel('Flybridge')
    expect(visible()).toContain('fly/night.webp?size=small')
  })

  it('grows from its plate and shrinks back, only where motion is wanted', () => {
    boat()
    const moveOf = (el: HTMLElement) => el.style.getPropertyValue('--from')
      .match(/^translate\((.+)px, (.+)px\) scale\((.+), (.+)\)$/)!.slice(1).map(Number)
    openLevel('Main deck')
    const [gx, gy, gsx, gsy] = moveOf(box())
    expect(box().className).toContain('motion-safe:animate-')
    const stage = { width: parseFloat(box().style.width), height: parseFloat(box().style.height) }
    fireEvent.click(allLevels()!)
    const plate = plates()[1]
    const [x, y, sx, sy] = moveOf(plate)
    expect(plate.className).toContain('motion-safe:animate-')
    expect(plates()[0].className).not.toContain('animate-')
    // Each starts where the other stands.
    expect(x).toBeCloseTo(-gx, 6)
    expect(y).toBeCloseTo(-gy, 6)
    expect(sx).toBeCloseTo(stage.width / parseFloat(plate.style.width), 6)
    expect(sy).toBeCloseTo(stage.height / parseFloat(plate.style.height), 6)
    expect(sx * gsx).toBeCloseTo(1, 6)
    expect(sy * gsy).toBeCloseTo(1, 6)
  })

  it('opens no light panel on a double tap, and does on a tap after 600 ms', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => jsonResponse({ lights: [] })))
    boat()
    fireEvent.click(plates()[1])
    tapLamp(0.25)
    await after(599)
    tapLamp(0.25)
    expect(screen.queryByRole('dialog')).toBeNull()
    await after(1)
    tapLamp(0.25)
    await after(50)
    expect(screen.getByRole('dialog', { name: 'Galley' })).toBeInTheDocument()
  })

  it.each([
    ['upside down', { rotate: 180 as const, upsideDown: true, scale: 1 }],
    ['scaled', { rotate: 0 as const, upsideDown: false, scale: 0.5 }],
  ])('finds the lamp tapped on a display %s', async (_name, how) => {
    vi.stubGlobal('fetch', vi.fn(async () => jsonResponse({ lights: [] })))
    boat({}, { wall: { rotate: how.rotate, scale: how.scale, dx: 0, dy: 0, clipElement: null } })
    openLevel('Main deck')
    await after(600)
    tapLamp(0.75, how)
    await after(50)
    expect(screen.getByRole('dialog', { name: 'Saloon' })).toBeInTheDocument()
  })
})

describe('the second tap of a double tap', () => {
  const pumps = { pumps: [pump({ tank_id: 'blackWater.1' })], pumpsLive: true, interactive: true }
  const pumpButton = () => screen.getByRole('button', { name: /Opens the pump controls\.$/ })
  beforeEach(() => { vi.stubGlobal('fetch', vi.fn(async () => jsonResponse([]))) })

  it('opens no pump panel until 600 ms after the level, except from the keyboard', async () => {
    const { unmount } = boat(pumps)
    press(plates()[2])
    await after(599)
    press(pumpButton())
    expect(screen.queryByRole('dialog')).toBeNull()
    await after(1)
    press(pumpButton())
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    unmount()

    boat(pumps)
    press(plates()[2])
    fireEvent.click(pumpButton())
    expect(screen.getByRole('dialog')).toBeInTheDocument()
  })

  it('opens no light from the list', async () => {
    size.bodyWidth = 500
    boat()
    press(screen.getByRole('button', { name: /^Main deck/ }))
    press(screen.getByRole('button', { name: /^Galley/ }))
    expect(screen.queryByRole('dialog')).toBeNull()
    await after(600)
    press(screen.getByRole('button', { name: /^Galley/ }))
    await after(50)
    expect(screen.getByRole('dialog', { name: 'Galley' })).toBeInTheDocument()
  })

  it.each([['wide', 1700], ['list', 500]])('opens no level after All levels (%s)', async (_name, width) => {
    size.bodyWidth = width
    boat()
    const hulls = () => screen.getByRole('button', { name: /^Accommodations/ })
    press(hulls())
    await after(600)
    press(allLevels()!)
    press(hulls())
    expect(title()).toBe('Floorplan')
    await after(600)
    press(hulls())
    expect(title()).toBe('Accommodations')
  })

  it('still goes straight from one open level to the next', async () => {
    boat()
    press(nameButton('Flybridge'))
    await after(600)
    press(nameButton('Main deck'))
    await after(100)
    press(nameButton('Accommodations'))
    expect(title()).toBe('Accommodations')
  })

  it('reaches no security switch in the list, which scrolls', async () => {
    size.bodyWidth = 500
    const onOpenSecuritySettings = vi.fn()
    boat({ config: { plans: ['fly', 'main', 'hulls'], readings: [], security_switch: true }, onOpenSecuritySettings })
    const security = () => screen.getByRole('button', { name: 'Open Settings, Security alarm' })
    press(screen.getByRole('button', { name: /^Accommodations/ }))
    press(security())
    expect(onOpenSecuritySettings).not.toHaveBeenCalled()
    await after(600)
    press(security())
    expect(onOpenSecuritySettings).toHaveBeenCalled()
  })

  it('leaves the security switch of a wide tile alone', () => {
    const onOpenSecuritySettings = vi.fn()
    boat({ config: { plans: ['fly', 'main', 'hulls'], readings: [], security_switch: true }, onOpenSecuritySettings })
    press(plates()[1])
    press(screen.getByRole('button', { name: 'Open Settings, Security alarm' }))
    expect(onOpenSecuritySettings).toHaveBeenCalled()
  })
})

describe('going back by itself', () => {
  it('goes back after 120 s, not 119', async () => {
    boat()
    openLevel('Main deck')
    await after(119_000)
    expect(title()).toBe('Main deck')
    await after(1000)
    expect(title()).toBe('Floorplan')
  })

  it.each([
    ['a press', () => fireEvent.pointerDown(screen.getByRole('list', { name: 'Readings' }))],
    ['a key', () => fireEvent.keyDown(nav(), { key: 'Tab' })],
    ['a scroll', () => fireEvent.scroll(screen.getByTestId('floorplan-body'))],
    ['the header', () => fireEvent.pointerDown(screen.getByRole('heading', { level: 2 }))],
  ])('starts the time again on %s', async (_name, touch) => {
    boat()
    openLevel('Main deck')
    await after(100_000)
    touch()
    await after(119_000)
    expect(title()).toBe('Main deck')
    await after(1000)
    expect(title()).toBe('Floorplan')
  })

  it('waits for a light panel, and starts again when it closes', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => jsonResponse({ lights: [] })))
    boat()
    openLevel('Main deck')
    fireEvent.click(within(screen.getByRole('list', { name: 'Lights' })).getByRole('button', { name: /^Galley/ }))
    await after(600_000)
    expect(title()).toBe('Main deck')
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    await after(119_000)
    expect(title()).toBe('Main deck')
    await after(1000)
    expect(title()).toBe('Floorplan')
  })

  it('waits for a pump panel, and starts again when it closes', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => jsonResponse([])))
    boat({ pumps: [pump({ tank_id: 'blackWater.1' })], pumpsLive: true, interactive: true })
    openLevel('Accommodations')
    fireEvent.click(screen.getByRole('button', { name: /Opens the pump controls\.$/ }))
    await after(600_000)
    expect(title()).toBe('Accommodations')
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    await after(119_000)
    expect(title()).toBe('Accommodations')
    await after(1000)
    expect(title()).toBe('Floorplan')
  })

  it('goes back when its wall page turns, and when the page is edited', () => {
    const view = boat()
    openLevel('Main deck')
    view.set({}, { active: false })
    view.set({}, { active: true })
    expect(title()).toBe('Floorplan')
    openLevel('Main deck')
    view.set({ editing: true })
    view.set({})
    expect(title()).toBe('Floorplan')
  })

  it('leaves another tile where it is', async () => {
    render(<><section aria-label="one"><FloorplanTile {...props()} /></section><section aria-label="two"><FloorplanTile {...props()} /></section></>)
    const tile = (name: string) => within(screen.getByRole('region', { name }))
    fireEvent.click(tile('one').getByRole('button', { name: /^Flybridge/ }))
    await after(60_000)
    fireEvent.click(tile('two').getByRole('button', { name: /^Main deck/ }))
    await after(60_000)
    expect(tile('one').getByRole('heading', { level: 2 }).textContent).toBe('Floorplan')
    expect(tile('two').getByRole('heading', { level: 2 }).textContent).toBe('Main deck')
  })
})

describe('focus on going back', () => {
  it.each([
    ['All levels', async () => { act(() => { allLevels()!.focus() }); fireEvent.click(allLevels()!) }],
    ['the time running out', async () => {
      act(() => { within(screen.getByRole('list', { name: 'Lights' })).getByRole('button', { name: /^Galley/ }).focus() })
      await after(120_000)
    }],
  ])('moves to the level\'s name after %s', async (_name, back) => {
    boat()
    openLevel('Main deck')
    await back()
    expect(title()).toBe('Floorplan')
    expect(nameButton('Main deck')).toHaveFocus()
  })

  it('scrolls to the name after All levels, but not when the tile goes back by itself', async () => {
    size.bodyWidth = 500
    const focus = vi.spyOn(HTMLElement.prototype, 'focus')
    boat()
    const main = () => screen.getByRole('button', { name: /^Main deck/ })
    fireEvent.click(main())
    focus.mockClear()
    await after(120_000)
    expect(main()).toHaveFocus()
    expect(focus.mock.calls).toEqual([[{ preventScroll: true }]])

    fireEvent.click(main())
    act(() => { allLevels()!.focus() })
    focus.mockClear()
    fireEvent.click(allLevels()!)
    expect(main()).toHaveFocus()
    expect(focus.mock.calls).toEqual([[{ preventScroll: false }]])
    focus.mockRestore()
  })

  it('leaves no ring on the lamps of the next level opened', async () => {
    boat()
    openLevel('Main deck')
    act(() => { within(screen.getByRole('list', { name: 'Lights' })).getByRole('button', { name: /^Galley/ }).focus() })
    expect(screen.getAllByTestId('lamp-ring')).not.toHaveLength(0)
    await after(120_000)
    openLevel('Flybridge')
    expect(screen.queryByTestId('lamp-ring')).toBeNull()
  })

  it('moves no focus on opening by a pointer in the wide layout', () => {
    boat()
    fireEvent.click(plates()[1])
    expect(document.body).toHaveFocus()
  })

  it('leaves focus that is elsewhere alone', async () => {
    boat()
    openLevel('Main deck')
    act(() => { nameButton('Flybridge').focus() })
    await after(120_000)
    expect(nameButton('Flybridge')).toHaveFocus()
    openLevel('Main deck')
    act(() => { (document.activeElement as HTMLElement).blur() })
    await after(120_000)
    expect(document.body).toHaveFocus()
  })
})

describe('commands across levels', () => {
  let puts: { ok: () => void; fail: () => void }[] = []
  beforeEach(() => {
    puts = []
    vi.stubGlobal('fetch', vi.fn((_url: RequestInfo | URL, init?: RequestInit) => {
      if ((init?.method ?? 'GET') === 'GET') return Promise.resolve(jsonResponse({ lights: [{ index: 0, can_switch: true, reason: '' }, { index: 1, can_switch: true, reason: '' }] }))
      return new Promise<Response>((resolve) => {
        puts.push({ ok: () => resolve(jsonResponse({})), fail: () => resolve(jsonResponse({ error: 'Refused.' }, 409)) })
      })
    }))
  })
  const galley = () => within(screen.getByRole('list', { name: 'Lights' })).getByRole('button', { name: /^Galley/ })
  async function turnOffGalleyAndLeave() {
    openLevel('Main deck')
    fireEvent.click(galley())
    await after(50)
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Off' }))
    await after(0)
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    await after(50)
    openLevel('Flybridge')
  }
  async function reopen() {
    openLevel('Main deck')
    fireEvent.click(galley())
    await after(50)
    return within(screen.getByRole('dialog'))
  }

  it('shows a refusal that came while another level was open', async () => {
    boat()
    await turnOffGalleyAndLeave()
    await act(async () => { puts[0].fail() })
    await after(0)
    expect((await reopen()).getByRole('alert')).toHaveTextContent('Refused.')
  })

  it('has forgotten a command confirmed while the overview was showing', async () => {
    const view = boat()
    await turnOffGalleyAndLeave()
    fireEvent.click(allLevels()!)
    await act(async () => { puts[0].ok() })
    await after(0)
    view.set({ on: ['helm'] })
    await after(10_000)
    const panel = await reopen()
    expect(panel.queryByRole('alert')).toBeNull()
    expect(panel.queryByRole('status')).toBeNull()
  })
})

describe('the readings under the picture', () => {
  beforeEach(() => { size.bodyWidth = 1400 })
  /** The box the column's readings are in, under the picture. */
  const band = () => screen.queryByRole('list', { name: 'Readings' })?.parentElement ?? null

  it.each([
    [478, 'below', '80px'],
    [600, 'below', '202px'],
    [1000, 'below', '400px'],
    [477, 'list', null],
  ])('%s px of body: %s', (height, expected, cap) => {
    size.bodyHeight = height as number
    boat()
    expect(layout()).toBe(expected)
    if (cap) {
      expect(band()!.style.maxHeight).toBe(cap)
      expect(band()).toHaveClass('overflow-y-auto')
    }
  })

  it('reserves nothing, and draws no band, with no column reading and no switch', () => {
    size.bodyHeight = 420
    boat({ config: { plans: ['fly', 'main', 'hulls'], readings: [PRESSURE, BLACK] } })
    expect(layout()).toBe('below')
    expect(screen.queryByRole('list', { name: 'Readings' })).toBeNull()
  })

  it('gives the security switch its own room, and never scrolls it away', () => {
    vi.stubGlobal('fetch', vi.fn(async () => jsonResponse({})))
    const config = { plans: ['fly', 'main', 'hulls'], readings: [DEPTH], security_switch: true }
    size.bodyHeight = 537
    const { unmount } = boat({ config })
    expect(layout()).toBe('list')
    unmount()
    size.bodyHeight = 538
    boat({ config })
    expect(layout()).toBe('below')
    const heading = screen.getByRole('heading', { name: 'Security alarm' })
    expect(band()).not.toContainElement(heading)
    expect(heading.closest('.overflow-y-auto')).toBeNull()
  })

  it('is as it was for a one-plan tile', () => {
    size.bodyHeight = 420
    size.bodyWidth = 1200
    boat({ config: { plans: ['main'], readings: [DEPTH] } })
    expect(layout()).toBe('below')
    const box = screen.getByRole('list', { name: 'Readings' }).parentElement!
    expect(box.style.maxHeight).toBe('168px')
    expect(box.parentElement!.style.maxHeight).toBe('')
  })
})

describe('the list', () => {
  beforeEach(() => { size.bodyWidth = 500 })
  const precedes = (a: Node, b: Node) => (a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING) !== 0
  const level = (name: string) => screen.getByRole('button', { name: new RegExp(`^${name}`) })

  it('is what a short tile gets too', () => {
    size.bodyWidth = 1700
    size.bodyHeight = 381
    boat()
    expect(layout()).toBe('list')
  })

  it('is each level as a button, with the column\'s readings after them', () => {
    boat()
    expect(layout()).toBe('list')
    expect(level('Main deck')).toHaveTextContent('Main deck, 1 light on')
    expect(level('Main deck')).toContainElement(plates()[1])
    expect(files().every((f) => f.endsWith('?size=small'))).toBe(true)
    expect(precedes(level('Flybridge'), level('Accommodations'))).toBe(true)
    expect(precedes(level('Accommodations'), screen.getByRole('list', { name: 'Readings' }))).toBe(true)
    expect(screen.queryByRole('list', { name: 'Lights' })).toBeNull()
  })

  it('opens a level under a row of buttons: picture, readings, lights', () => {
    boat({ tank: 0.95 })
    fireEvent.click(level('Main deck'))
    const row = screen.getByRole('group', { name: 'Levels' })
    const buttons = within(row).getAllByRole('button')
    expect(buttons.map((b) => b.textContent!.trim())).toEqual(['All levels', 'Flybridge', 'Main deck', 'Accommodations'])
    for (const b of buttons) expect(b).toHaveClass('min-h-11')
    expect(buttons[2]).toHaveAttribute('aria-current', 'true')
    expect(buttons[3]).toHaveAccessibleName('Accommodations has an alarm')
    expect(buttons[1]).toHaveAccessibleName('Flybridge')
    const picture = screen.getByRole('img', { name: 'Main deck' })
    const readings = screen.getByRole('list', { name: 'Readings' })
    expect(precedes(row, picture)).toBe(true)
    expect(precedes(picture, readings)).toBe(true)
    expect(precedes(readings, screen.getByRole('list', { name: 'Lights' }))).toBe(true)
    expect(within(readings).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['Pressure, 1013.2 mb', 'Depth, 4.0 m'])
  })

  it.each([
    ['a warning', 0.85, 'has a warning', 'text-amber-600'],
    ['an alarm', 0.95, 'has an alarm', 'text-red-600'],
  ])('marks another level with %s in its colour', (_name, tank, words, colour) => {
    boat({ tank })
    fireEvent.click(level('Main deck'))
    const other = screen.getByRole('button', { name: `Accommodations ${words}` })
    expect(within(other).getByRole('img')).toHaveClass(colour)
  })

  it('counts a pump still on as an alarm', () => {
    vi.stubGlobal('fetch', vi.fn(async () => jsonResponse([])))
    boat({ pumps: [pump({ tank_id: 'blackWater.1', state: 'on', still_on: true })], pumpsLive: true })
    fireEvent.click(level('Main deck'))
    const other = screen.getByRole('button', { name: 'Accommodations has an alarm' })
    expect(within(other).getByRole('img')).toHaveClass('text-red-600')
  })

  it('sets the row of buttons out in equal columns, two by two on a phone', () => {
    boat()
    fireEvent.click(level('Main deck'))
    expect(screen.getByRole('group', { name: 'Levels' })).toHaveClass('grid', 'grid-cols-[repeat(auto-fit,minmax(9rem,1fr))]')
  })

  it('moves focus to the open level\'s button when the one pressed goes away', () => {
    boat()
    act(() => { level('Main deck').focus() })
    fireEvent.click(level('Main deck'))
    expect(within(screen.getByRole('group', { name: 'Levels' })).getByRole('button', { name: 'Main deck' })).toHaveFocus()
  })

  it('draws each level\'s line under a wrapper, so the rounded button doesn\'t bend it', () => {
    boat()
    expect(level('Main deck')).not.toHaveClass('border-b')
    expect(level('Main deck').parentElement).toHaveClass('border-b')
  })

  it('goes back with All levels, to the level\'s button', () => {
    boat()
    fireEvent.click(level('Main deck'))
    act(() => { allLevels()!.focus() })
    fireEvent.click(allLevels()!)
    expect(screen.queryByRole('group', { name: 'Levels' })).toBeNull()
    expect(level('Main deck')).toHaveFocus()
  })

  it('has no buttons to open while the page is edited', () => {
    boat({ editing: true })
    expect(screen.queryByRole('button', { name: /^Main deck/ })).toBeNull()
    expect(screen.getByText('Main deck')).toBeInTheDocument()
  })
})
