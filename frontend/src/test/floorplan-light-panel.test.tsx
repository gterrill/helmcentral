import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { DisplayTransformContext, type DisplayTransform } from '@/components/display-shell'
import { FloorplanTile, type FloorplanTileProps } from '@/components/floorplan-tile'
import type { FloorplanLight, FloorplanSummary } from '@/lib/floorplan'
import { WallPageActiveContext } from '@/lib/wall-page-active'
import { stubFloorplanSize } from '@/test/helpers/floorplan-size'
import { jsonResponse } from '@/test/helpers/stub-api'

let feed = 'connected'
vi.mock('@/hooks/use-telemetry-stream', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/use-telemetry-stream')>()),
  useTelemetryStatus: () => feed,
}))

const size = stubFloorplanSize()

const at = (name: string) => `electrical.switches.czone.${name}`
const GALLEY: FloorplanLight = { label: 'Galley', image: 'galley.webp', path: at('galley'), dimmable: true, lamps: [[0.25, 0.5]] }
const DECK: FloorplanLight = { label: 'Deck', image: 'deck.webp', path: at('deck'), dimmable: false, lamps: [[0.75, 0.5]] }
const PLAN: FloorplanSummary = {
  id: 'plan-1', name: 'Main deck', size: [2000, 1000], night: 'night.webp', day: 'day.webp',
  lights: [GALLEY, DECK], uploaded_at: '2026-01-01T00:00:00Z', small: true,
}

/** What the galley reads: its state, its level and how old both are. */
type Reading = { state: number; level: number; age?: number }
const ON: Reading = { state: 1, level: 0.6 }
const OFF: Reading = { state: 0, level: 0.6 }
const DIMMED_OUT: Reading = { state: 1, level: 0 }
const SILENT: Reading = { state: 1, level: 0.6, age: 200 }

function props(galley: Reading = ON, over: Partial<FloorplanTileProps> = {}): FloorplanTileProps {
  const age = galley.age ?? 1
  return {
    config: { plans: ['plan-1'], readings: [] }, plans: [PLAN], plansError: null,
    values: { [`${GALLEY.path}.state`]: galley.state, [`${GALLEY.path}.dimmingLevel`]: galley.level, [`${DECK.path}.state`]: 0 },
    ages: { [`${GALLEY.path}.state`]: age, [`${GALLEY.path}.dimmingLevel`]: age, [`${DECK.path}.state`]: 1 },
    engines: {}, tanks: [], ctx: { items: [], profiles: [], reporting: null, loaded: true },
    distanceUnits: 'metric', night: false, editing: false, onConfigure: vi.fn(), ...over,
  }
}

interface Put {
  url: string
  body: unknown
  signal: AbortSignal
  ok: () => void
  fail: (status: number, body: unknown) => void
  drop: () => void
}

const ANSWER = { lights: [{ index: 0, can_switch: true, reason: '' }, { index: 1, can_switch: true, reason: '' }] }
let gets: string[] = []
let puts: Put[] = []
let lightsAnswer: () => Response | Promise<Response> = () => jsonResponse(ANSWER)

beforeEach(() => {
  vi.useFakeTimers()
  feed = 'connected'
  size.bodyWidth = 500
  gets = []
  puts = []
  lightsAnswer = () => jsonResponse(ANSWER)
  vi.stubGlobal('fetch', vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    if ((init?.method ?? 'GET') === 'GET') {
      gets.push(url)
      return Promise.resolve(lightsAnswer())
    }
    return new Promise<Response>((resolve, reject) => {
      const signal = init!.signal!
      signal.addEventListener('abort', () => reject(new DOMException('The operation was aborted.', 'AbortError')))
      puts.push({
        url, signal,
        body: JSON.parse(init!.body as string),
        ok: () => resolve(jsonResponse({ status: 'ok' })),
        fail: (status, body) => resolve(jsonResponse(body, status)),
        drop: () => reject(new TypeError('Failed to fetch')),
      })
    })
  }))
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

const flush = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms))
const answer = async (what: () => void) => { await act(async () => { what() }); await flush() }

interface Around { wall?: DisplayTransform | null; active?: boolean }
const WALL: DisplayTransform = { rotate: 0, scale: 1, dx: 0, dy: 0, clipElement: null }

function Boat({ tile, wall = null, active = true }: Around & { tile: FloorplanTileProps }) {
  return (
    <DisplayTransformContext.Provider value={wall}>
      <WallPageActiveContext.Provider value={active}>
        <FloorplanTile {...tile} />
      </WallPageActiveContext.Provider>
    </DisplayTransformContext.Provider>
  )
}

function boat(tile = props(), around: Around = {}) {
  const view = render(<Boat tile={tile} {...around} />)
  return {
    ...view,
    set: async (next: FloorplanTileProps, then: Around = around) => {
      view.rerender(<Boat tile={next} {...then} />)
      await flush()
    },
  }
}

const row = (name: string) => within(screen.getByRole('list', { name: 'Lights' })).getByRole('button', { name: new RegExp(`^${name}`) })
async function open(name = 'Galley') {
  fireEvent.click(row(name))
  await flush(50)
}
const panel = () => screen.getByRole('dialog')
const noPanel = () => expect(screen.queryByRole('dialog')).toBeNull()
const inPanel = () => within(panel())
const button = (name: 'On' | 'Off') => inPanel().getByRole('button', { name })
const slider = () => inPanel().getByRole('slider', { name: 'Brightness' }) as HTMLInputElement
const progress = () => inPanel().queryByRole('status')?.textContent ?? null
const failure = () => inPanel().queryByRole('alert')?.textContent ?? null
async function press(name: 'On' | 'Off') {
  fireEvent.click(button(name))
  await flush()
}
async function close() {
  fireEvent.keyDown(panel(), { key: 'Escape' })
  await flush(50)
  noPanel()
}
async function drag(to: number) {
  fireEvent.pointerDown(slider())
  fireEvent.change(slider(), { target: { value: String(to) } })
  fireEvent.pointerUp(slider())
  await flush()
}
function key(to: number) {
  fireEvent.keyDown(slider(), { key: 'ArrowRight' })
  fireEvent.change(slider(), { target: { value: String(to) } })
}
const DIDNT = "Galley didn't confirm. Check the light."

describe('what the panel shows', () => {
  it('is named for the light, with its state, its buttons and its brightness', async () => {
    boat()
    await open()
    expect(screen.getByRole('dialog', { name: 'Galley' })).toBeInTheDocument()
    expect(inPanel().getByTestId('light-state').textContent).toBe('60%')
    expect(button('On')).toHaveAttribute('aria-pressed', 'true')
    expect(button('Off')).toHaveAttribute('aria-pressed', 'false')
    expect(button('On')).toHaveClass('h-11')
    expect(button('Off')).toHaveClass('h-11')
    expect(slider()).toHaveAttribute('min', '1')
    expect(slider()).toHaveAttribute('max', '100')
    expect(slider()).toHaveAttribute('step', '1')
    expect(slider()).toHaveClass('h-11')
    expect(slider().value).toBe('60')
    expect(inPanel().getByTestId('brightness-percent').textContent).toBe('60%')
  })

  it('has no slider for a light that doesn\'t dim', async () => {
    boat()
    await open('Deck')
    expect(inPanel().getByTestId('light-state').textContent).toBe('Off')
    expect(button('Off')).toHaveAttribute('aria-pressed', 'true')
    expect(inPanel().queryByRole('slider')).toBeNull()
  })

  it('asks which lights take commands each time it opens, and waits for the answer', async () => {
    boat()
    await open()
    expect(gets).toHaveLength(1)
    expect(gets[0]).toContain('/api/floorplans/plan-1/lights')
    await close()
    let reply: (r: Response) => void = () => {}
    lightsAnswer = () => new Promise((resolve) => { reply = resolve })
    await open()
    expect(gets).toHaveLength(2)
    expect(inPanel().getByText('Checking whether this light can be switched…')).toBeInTheDocument()
    expect(button('On')).toBeDisabled()
    expect(button('Off')).toBeDisabled()
    expect(slider()).toBeDisabled()
    await answer(() => reply(jsonResponse(ANSWER)))
    expect(button('On')).toBeEnabled()
    expect(inPanel().queryByText(/Checking/)).toBeNull()
  })

  it.each([
    ['says why a light can\'t be switched', () => jsonResponse({ lights: [{ index: 0, can_switch: false, reason: 'This light can\'t be switched from here.' }] }), "This light can't be switched from here."],
    ['shows why the question failed', () => jsonResponse({ error: "Couldn't ask SignalK whether this light can be switched." }, 502), "Couldn't ask SignalK whether this light can be switched."],
    ['says the plan changed when the light is missing from the answer', () => jsonResponse({ lights: [{ index: 1, can_switch: true, reason: '' }] }), 'This floorplan has changed. Reload the page.'],
  ])('%s, with no controls', async (_name, reply, text) => {
    lightsAnswer = reply
    boat()
    await open()
    expect(inPanel().getByText(text)).toBeInTheDocument()
    expect(inPanel().queryByRole('button')).toBeNull()
    expect(inPanel().queryByRole('slider')).toBeNull()
  })

  it('is view only for a session that can\'t write, and asks nothing', async () => {
    boat(props(ON, { readOnly: true }))
    await open()
    expect(inPanel().getByText("View only: this sign-in can't switch the light.")).toBeInTheDocument()
    expect(inPanel().getByTestId('light-state').textContent).toBe('60%')
    expect(inPanel().queryByRole('button')).toBeNull()
    expect(inPanel().queryByRole('slider')).toBeNull()
    expect(gets).toHaveLength(0)
  })

  it('shows a silent light\'s note and no controls', async () => {
    boat(props(SILENT))
    await open()
    expect(inPanel().getByTestId('light-state').textContent).toBe('—, No reading for 3m')
    expect(inPanel().queryByRole('button')).toBeNull()
    expect(inPanel().queryByRole('slider')).toBeNull()
  })

  it('claims no state and offers no controls with the live feed down', async () => {
    feed = 'reconnecting'
    boat()
    await open()
    expect(inPanel().getByText("Helmcentral has lost its live feed, so it can't tell what this light is doing.")).toBeInTheDocument()
    expect(inPanel().queryByTestId('light-state')).toBeNull()
    expect(inPanel().queryByRole('button')).toBeNull()
    expect(inPanel().queryByRole('slider')).toBeNull()
  })

  it('says a light dimmed to nothing is on, offers no On, and lets the level be set', async () => {
    boat(props(DIMMED_OUT))
    await open()
    expect(inPanel().getByTestId('light-state').textContent).toBe('On, but dimmed to 0%.')
    expect(button('On')).toBeDisabled()
    expect(button('On')).toHaveAttribute('aria-pressed', 'true')
    expect(button('Off')).toBeEnabled()
    expect(slider()).toBeEnabled()
    expect(inPanel().getByTestId('brightness-percent').textContent).toBe('0%')
    await drag(1)
    expect(puts.map((p) => p.body)).toEqual([{ level: 0.01 }])
  })

  it('holds the slider still while the light is off', async () => {
    boat(props(OFF))
    await open()
    expect(slider()).toBeDisabled()
    expect(inPanel().getByText('Turn the light on first.')).toBeInTheDocument()
  })
})

describe('sending', () => {
  it.each([['On', ON, true], ['Off', OFF, false]] as const)('sends %s although the reading already agrees, and is done at the answer', async (name, reading, on) => {
    boat(props(reading))
    await open()
    await press(name)
    expect(puts.map((p) => [p.body, p.url.endsWith('/api/floorplans/plan-1/lights/0')])).toEqual([[{ on }, true]])
    expect(progress()).toBe(on ? 'Turning on…' : 'Turning off…')
    expect(button('On')).toBeDisabled()
    expect(button('Off')).toBeDisabled()
    await answer(puts[0].ok)
    expect(progress()).toBeNull()
    expect(failure()).toBeNull()
    expect(button('Off')).toBeEnabled()
  })

  it('waits for the reading after the answer, and draws nothing before it', async () => {
    const view = boat(props(OFF))
    await open()
    await press('On')
    await answer(puts[0].ok)
    expect(progress()).toBe('Turning on…')
    expect(screen.getAllByTestId('lamp')[0].dataset.lamp).toBe('off')
    expect(row('Galley').textContent).toContain('Off')
    await flush(4000)
    await view.set(props(ON))
    expect(progress()).toBeNull()
    expect(failure()).toBeNull()
    await flush(5000)
    expect(failure()).toBeNull()
  })

  it('says it didn\'t confirm after 5 s without the reading, until the reading comes to agree', async () => {
    const view = boat(props(OFF))
    await open()
    await press('On')
    await answer(puts[0].ok)
    await flush(4900)
    expect(failure()).toBeNull()
    await flush(200)
    expect(failure()).toBe(DIDNT)
    expect(progress()).toBeNull()
    expect(button('On')).toBeEnabled()
    expect(puts).toHaveLength(1)
    await view.set(props(ON))
    expect(failure()).toBeNull()
  })

  it('does not count a light dimmed to nothing as turned off', async () => {
    const view = boat(props(ON))
    await open()
    await press('Off')
    await answer(puts[0].ok)
    await view.set(props(DIMMED_OUT))
    expect(progress()).toBe('Turning off…')
    await view.set(props(OFF))
    expect(progress()).toBeNull()
  })

  it('takes a level within 1.5 points', async () => {
    const view = boat(props(ON))
    await open()
    await drag(80)
    expect(puts.map((p) => p.body)).toEqual([{ level: 0.8 }])
    expect(progress()).toBe('Setting to 80%…')
    expect(slider()).toBeDisabled()
    expect(slider().value).toBe('80')
    await answer(puts[0].ok)
    await view.set(props({ state: 1, level: 0.78 }))
    expect(progress()).toBe('Setting to 80%…')
    await view.set(props({ state: 1, level: 0.79 }))
    expect(progress()).toBeNull()
    expect(slider().value).toBe('79')
  })

  it.each([
    ['the server\'s own words', (p: Put) => p.fail(409, { error: 'Another command for Galley is still being answered.' }), 'Another command for Galley is still being answered.'],
    ['an error with no words', (p: Put) => p.fail(502, {}), DIDNT],
    ['a proxy\'s page', (p: Put) => p.fail(504, 'gateway'), DIDNT],
    ['a dropped connection', (p: Put) => p.drop(), DIDNT],
  ])('fails on %s and is not retried', async (_name, how, text) => {
    boat(props(OFF))
    await open()
    await press('On')
    await answer(() => how(puts[0]))
    expect(failure()).toBe(text)
    expect(progress()).toBeNull()
    await flush(60_000)
    expect(puts).toHaveLength(1)
    expect(failure()).toBe(text)
  })

  it('keeps a failure for a command the reading already agreed with', async () => {
    boat(props(ON))
    await open()
    await press('On')
    await answer(() => puts[0].fail(409, { error: 'SignalK refused the command.' }))
    expect(failure()).toBe('SignalK refused the command.')
  })

  it('gives up on a request with no answer after 30 s', async () => {
    boat(props(OFF))
    await open()
    await press('On')
    await flush(29_900)
    expect(progress()).toBe('Turning on…')
    expect(puts[0].signal.aborted).toBe(false)
    await flush(200)
    expect(puts[0].signal.aborted).toBe(true)
    expect(failure()).toBe(DIDNT)
  })

  it('clears a failure with the next command', async () => {
    boat(props(OFF))
    await open()
    await press('On')
    await answer(puts[0].drop)
    await press('On')
    expect(failure()).toBeNull()
    expect(progress()).toBe('Turning on…')
  })

  it('takes one command at a time for a light, and leaves the others free', async () => {
    boat(props(OFF))
    await open()
    fireEvent.click(button('On'))
    fireEvent.click(button('On'))
    await flush()
    expect(puts).toHaveLength(1)
    await close()
    await open('Deck')
    expect(button('On')).toBeEnabled()
    expect(progress()).toBeNull()
  })

  it('keeps a command that is out when the panel is closed and opened again', async () => {
    boat(props(OFF))
    await open()
    await press('On')
    await close()
    await open()
    expect(progress()).toBe('Turning on…')
    expect(button('On')).toBeDisabled()
  })

  it('shows a failure that arrived while closed once, and forgets it when that panel closes', async () => {
    boat(props(OFF))
    await open()
    await press('On')
    await close()
    await answer(puts[0].drop)
    await open()
    expect(failure()).toBe(DIDNT)
    await close()
    await open()
    expect(failure()).toBeNull()
  })

  it('forgets a shown failure when the panel moves to another light', async () => {
    boat(props(OFF))
    await open()
    await press('On')
    await answer(puts[0].drop)
    await open('Deck')
    await open('Galley')
    expect(failure()).toBeNull()
  })

  it('leaves a command running when the tile goes', async () => {
    const errors = vi.spyOn(console, 'error')
    const view = boat(props(OFF))
    await open()
    await press('On')
    view.unmount()
    expect(puts[0].signal.aborted).toBe(false)
    await answer(puts[0].ok)
    await flush(60_000)
    expect(errors).not.toHaveBeenCalled()
    errors.mockRestore()
  })

  it('forgets everything when the plan changes', async () => {
    const view = boat(props(OFF))
    await open()
    await press('On')
    const other = { ...PLAN, id: 'plan-2' }
    await view.set(props(OFF, { config: { plans: ['plan-2'], readings: [] }, plans: [PLAN, other] }))
    await flush(50)
    noPanel()
    await open()
    expect(progress()).toBeNull()
    expect(button('On')).toBeEnabled()
    await answer(puts[0].drop)
    expect(failure()).toBeNull()
  })
})

describe('the brightness slider', () => {
  it('shows the finger\'s position and sends once when it lets go', async () => {
    boat()
    await open()
    fireEvent.pointerDown(slider())
    fireEvent.change(slider(), { target: { value: '30' } })
    fireEvent.change(slider(), { target: { value: '20' } })
    await flush(2000)
    expect(puts).toHaveLength(0)
    expect(slider().value).toBe('20')
    expect(inPanel().getByTestId('brightness-percent').textContent).toBe('20%')
    fireEvent.pointerUp(slider())
    await flush()
    expect(puts.map((p) => p.body)).toEqual([{ level: 0.2 }])
  })

  it('sends once, 500 ms after the last key', async () => {
    boat()
    await open()
    key(61)
    await flush(400)
    key(62)
    await flush(400)
    expect(puts).toHaveLength(0)
    expect(slider().value).toBe('62')
    await flush(100)
    expect(puts.map((p) => p.body)).toEqual([{ level: 0.62 }])
    await flush(2000)
    expect(puts).toHaveLength(1)
  })

  it('sends nothing for the value the reading already shows', async () => {
    boat()
    await open()
    await drag(60)
    key(61)
    key(60)
    await flush(1000)
    expect(puts).toHaveLength(0)
  })

  it('sends nothing when the pointer is cancelled, and goes back to the reading', async () => {
    boat()
    await open()
    fireEvent.pointerDown(slider())
    fireEvent.change(slider(), { target: { value: '20' } })
    fireEvent.pointerCancel(slider())
    await flush(2000)
    expect(slider().value).toBe('60')
    expect(puts).toHaveLength(0)
  })

  it('drops an unsent keyboard change when the panel closes', async () => {
    boat()
    await open()
    key(80)
    await close()
    await flush(2000)
    expect(puts).toHaveLength(0)
  })

  it('drops an unsent keyboard change when a button is pressed', async () => {
    boat()
    await open()
    key(80)
    await press('Off')
    await flush(2000)
    expect(puts.map((p) => p.body)).toEqual([{ on: false }])
  })

  it('goes back to the reading when the command fails', async () => {
    boat()
    await open()
    await drag(20)
    await answer(puts[0].drop)
    expect(slider().value).toBe('60')
  })
})

describe('a mouse press that ends off the panel', () => {
  // Safari then sends the click to the page, which looks like a press outside.
  it('stays open when the press began on the slider', async () => {
    boat()
    await open()
    fireEvent.pointerDown(slider(), { pointerType: 'mouse' })
    fireEvent.mouseDown(slider())
    fireEvent.pointerUp(slider(), { pointerType: 'mouse' })
    fireEvent.mouseUp(slider())
    await flush()
    fireEvent.click(document.body)
    await flush(500)
    expect(panel()).toBeInTheDocument()
  })

  it('closes for a press that began outside', async () => {
    boat()
    await open()
    fireEvent.pointerDown(slider(), { pointerType: 'mouse' })
    fireEvent.pointerUp(slider(), { pointerType: 'mouse' })
    fireEvent.pointerDown(document.body, { pointerType: 'mouse' })
    fireEvent.mouseDown(document.body)
    fireEvent.click(document.body)
    await flush(500)
    noPanel()
  })
})

describe('on a wall display', () => {
  it.each([[0, false], [180, true]] as const)('turned %s, the panel is turned %s', async (rotate, turned) => {
    boat(props(), { wall: { ...WALL, rotate } })
    await open()
    expect(panel().classList.contains('rotate-180')).toBe(turned)
    // About its own middle: about the lamp, it would swing off the screen.
    expect(panel().classList.contains('origin-center')).toBe(turned)
    expect(panel().classList.contains('origin-(--transform-origin)')).toBe(!turned)
  })

  it('closes after 30 s without a pointer or a key', async () => {
    boat(props(), { wall: WALL })
    await open()
    await flush(29_000)
    fireEvent.pointerDown(panel())
    await flush(29_000)
    fireEvent.keyDown(panel(), { key: 'Tab' })
    await flush(29_000)
    fireEvent.pointerMove(panel())
    await flush(29_000)
    expect(panel()).toBeInTheDocument()
    await flush(1100)
    noPanel()
  })

  it('stays open off the wall', async () => {
    boat()
    await open()
    await flush(120_000)
    expect(panel()).toBeInTheDocument()
  })

  it('closes when its page rests', async () => {
    const view = boat(props(), { wall: WALL })
    await open()
    await view.set(props(), { wall: WALL, active: false })
    await flush(50)
    noPanel()
  })
})

describe('closing with the page', () => {
  it('closes when the page is edited', async () => {
    const view = boat()
    await open()
    await view.set(props(ON, { editing: true }))
    await flush(50)
    noPanel()
  })

  it('closes when the picture is no longer shown', async () => {
    const view = boat()
    await open()
    fireEvent.error(screen.getByRole('img', { name: 'Main deck' }))
    await view.set(props())
    await flush(50)
    noPanel()
  })
})
