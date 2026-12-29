import { act, render, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { LiveFloorplanTile } from '@/components/floorplan-tile'
import { useFloorplanLevel } from '@/hooks/use-floorplan-level'
import { useFloorplanLight } from '@/hooks/use-floorplan-light'
import type { FloorplanLight, FloorplanSummary } from '@/lib/floorplan'
import type { LightState } from '@/lib/floorplan-lights'
import { jsonResponse } from '@/test/helpers/stub-api'

const asked = vi.fn()
let livePlans: FloorplanSummary[] = []
vi.mock('@/hooks/use-floorplans', () => ({ useFloorplans: () => ({ plans: livePlans, error: null }) }))
vi.mock('@/hooks/use-gauge-values', () => ({
  useGaugeSubset: (paths: string[]) => { asked(paths); return { values: {}, ages: {} } },
  useEngineStatuses: () => ({}),
}))
vi.mock('@/hooks/use-tanks-state', () => ({ useTankAlarmLevels: () => [] }))

beforeEach(() => { vi.useFakeTimers() })
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

const after = (ms: number) => act(() => { vi.advanceTimersByTime(ms) })

interface Around { planIds: string[]; holding: boolean; editing: boolean; pageActive: boolean }
const AROUND: Around = { planIds: ['fly', 'main'], holding: false, editing: false, pageActive: true }

function levels(over: Partial<Around> = {}, root: Element | null = document.createElement('div')) {
  const onReturn = vi.fn()
  const view = renderHook((around: Around) => useFloorplanLevel({ ...around, root, onReturn }), { initialProps: { ...AROUND, ...over } })
  return {
    ...view,
    onReturn,
    root: root!,
    set: (next: Partial<Around>) => view.rerender({ ...AROUND, ...next }),
    level: () => view.result.current.level,
    open: (id = 'main') => act(() => { view.result.current.open(id) }),
  }
}

describe('which level is open', () => {
  it('starts on the overview, opens a level and goes back', () => {
    const t = levels()
    expect(t.level()).toBeNull()
    t.open()
    expect(t.level()).toBe('main')
    act(() => { t.result.current.back() })
    expect(t.level()).toBeNull()
    expect(t.onReturn).toHaveBeenCalledWith('main', false)
  })

  it('goes back by itself after 120 s untouched, and not at 119', () => {
    const t = levels()
    t.open()
    after(119_000)
    expect(t.level()).toBe('main')
    after(1000)
    expect(t.level()).toBeNull()
    expect(t.onReturn).toHaveBeenCalledWith('main', true)
  })

  it.each(['pointerdown', 'pointermove', 'pointerup', 'keydown', 'wheel', 'scroll'])('starts the time again on %s anywhere in the tile', (type) => {
    const root = document.createElement('div')
    const inside = root.appendChild(document.createElement('div'))
    const t = levels({}, root)
    t.open()
    after(100_000)
    // A scroll doesn't bubble, so it has to be heard on the way down.
    inside.dispatchEvent(new Event(type, { bubbles: type !== 'scroll' }))
    after(119_000)
    expect(t.level()).toBe('main')
    after(1000)
    expect(t.level()).toBeNull()
  })

  it('waits while a panel is open, and starts from zero when it closes', () => {
    const t = levels()
    t.open()
    after(100_000)
    t.set({ holding: true })
    after(600_000)
    expect(t.level()).toBe('main')
    t.set({})
    after(119_000)
    expect(t.level()).toBe('main')
    after(1000)
    expect(t.level()).toBeNull()
  })

  it.each([
    ['its wall page is turned', { pageActive: false }],
    ['the page is edited', { editing: true }],
    ['the level leaves the tile', { planIds: ['fly'] }],
  ])('goes back at once when %s, and stays back', (_name, over) => {
    const t = levels()
    t.open()
    t.set(over)
    expect(t.level()).toBeNull()
    t.set({})
    expect(t.level()).toBeNull()
  })

  it('opens nothing while the page is edited', () => {
    const t = levels({ editing: true })
    t.open()
    expect(t.level()).toBeNull()
  })

  it('keeps one tile\'s level apart from another\'s', () => {
    const one = levels()
    const two = levels()
    one.open('fly')
    after(60_000)
    two.open('main')
    after(60_000)
    expect([one.level(), two.level()]).toEqual([null, 'main'])
  })
})

const OFF: LightState = { kind: 'off', dimmedOut: false }
const ON: LightState = { kind: 'on', level: 1 }

describe('commands to the lights of every level', () => {
  let puts: { url: string; ok: () => void; fail: () => void }[] = []
  beforeEach(() => {
    puts = []
    vi.stubGlobal('fetch', vi.fn((url: RequestInfo | URL) => new Promise<Response>((resolve) => {
      puts.push({ url: String(url), ok: () => resolve(jsonResponse({})), fail: () => resolve(jsonResponse({ error: 'Refused.' }, 409)) })
    })))
  })

  const lights = (main: LightState = OFF, fly: LightState = OFF): Record<string, LightState[]> => ({ main: [main], fly: [fly] })
  const store = () => renderHook((states: Record<string, LightState[]>) => useFloorplanLight(states), { initialProps: lights() })
  const answer = async (what: () => void) => { await act(async () => { what(); await vi.advanceTimersByTimeAsync(0) }) }
  const press = (t: ReturnType<typeof store>, plan: string) =>
    act(async () => { t.result.current.send(plan, 0, 'Galley', { on: true }, OFF) })

  it('keeps each level\'s commands apart, and sends to its own plan', async () => {
    const t = store()
    await press(t, 'main')
    await press(t, 'fly')
    expect(puts.map((p) => p.url.replace(/^.*\/api/, ''))).toEqual(['/floorplans/main/lights/0', '/floorplans/fly/lights/0'])
    await answer(puts[0].fail)
    expect(t.result.current.commands.main[0]).toMatchObject({ phase: 'failed', message: 'Refused.' })
    expect(t.result.current.commands.fly[0].phase).toBe('sending')
  })

  it('confirms a command from its own level\'s reading', async () => {
    const t = store()
    await press(t, 'main')
    await answer(puts[0].ok)
    t.rerender(lights(OFF, ON))
    expect(t.result.current.commands.main[0].phase).toBe('waiting')
    t.rerender(lights(ON))
    expect(t.result.current.commands.main?.[0]).toBeUndefined()
  })

  it('forgets the commands of a level that has left the tile', async () => {
    const t = store()
    await press(t, 'main')
    t.rerender({ fly: [OFF] })
    t.rerender(lights())
    expect(t.result.current.commands.main?.[0]).toBeUndefined()
  })

  it('drops a failure its panel has shown, on that level only', async () => {
    const t = store()
    await press(t, 'main')
    await press(t, 'fly')
    await answer(() => { puts[0].fail(); puts[1].fail() })
    act(() => { t.result.current.dismiss('main', 0) })
    expect(t.result.current.commands.main?.[0]).toBeUndefined()
    expect(t.result.current.commands.fly[0].phase).toBe('failed')
  })
})

describe('the live tile of several levels', () => {
  const light = (name: string): FloorplanLight => ({ label: name, image: `${name}.webp`, path: `electrical.switches.czone.${name}`, dimmable: false, lamps: [] })
  const plan = (id: string, lights: FloorplanLight[]): FloorplanSummary =>
    ({ id, name: id, size: [2000, 1000], night: 'night.webp', day: 'day.webp', lights, uploaded_at: '2026-01-01T00:00:00Z', small: true })

  it('asks for the lights of every listed plan, a circuit on two of them once', () => {
    livePlans = [plan('fly', [light('a'), light('b')]), plan('main', [light('b'), light('c')]), plan('other', [light('d')])]
    render(<LiveFloorplanTile config={{ plans: ['fly', 'main'], readings: [] }} ctx={{ items: [], profiles: [], reporting: null, loaded: true }}
      distanceUnits="metric" night={false} editing={false} onConfigure={() => {}} />)
    expect(asked).toHaveBeenLastCalledWith(['a', 'b', 'c'].flatMap((n) => [`electrical.switches.czone.${n}.state`, `electrical.switches.czone.${n}.dimmingLevel`]))
  })
})
