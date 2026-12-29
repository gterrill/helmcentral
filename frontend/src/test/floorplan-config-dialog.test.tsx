import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { FloorplanConfigDialog } from '@/components/floorplan-config-dialog'
import type { DashboardLayoutItem } from '@/lib/dashboard-widgets'
import type { EquipmentTileContext } from '@/lib/equipment-tiles'

const PLAN = {
  id: 'plan-1', name: 'Main deck', size: [2000, 1000], night: 'night.webp', day: 'day.webp',
  lights: [{ label: 'Galley', image: 'galley.webp', path: 'electrical.switches.czone.galley', dimmable: true, lamps: [[0.5, 0.5]] }],
  uploaded_at: '2026-01-01T00:00:00Z', small: true,
}

const plan = (n: number, name: string, size = [2000, 1000]) => ({ ...PLAN, id: `plan-${n}`, name, size })
const FLYBRIDGE = plan(2, 'Flybridge')
/** A different shape from the others: 1.67 to 1 against 2 to 1. */
const HULLS = plan(3, 'Accommodations', [2000, 1200])

const answer = (status: number, body: unknown) => ({ ok: status < 300, status, json: async () => body })
/** What the server holds. */
let library = [PLAN]
let uploaded = FLYBRIDGE
let uploadRefusal: ReturnType<typeof answer> | null = null
let remove = answer(200, { status: 'deleted' })
const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
  if (init?.method === 'POST') {
    if (uploadRefusal) return uploadRefusal
    library = [...library, uploaded]
    return answer(201, uploaded)
  }
  if (init?.method === 'DELETE') {
    if (remove.ok) library = library.filter((p) => !String(url).endsWith(p.id))
    return remove
  }
  return answer(200, library)
})

vi.mock('@/hooks/use-vessel-state', () => ({
  useVesselStateSelector: (select: (state: { timeZone: string | null }) => unknown) => select({ timeZone: 'UTC' }),
}))

beforeEach(() => {
  library = [PLAN]
  uploaded = FLYBRIDGE
  uploadRefusal = null
  remove = answer(200, { status: 'deleted' })
  fetchMock.mockClear()
  vi.stubGlobal('fetch', fetchMock)
})
afterEach(() => { vi.unstubAllGlobals() })

const ctx: EquipmentTileContext = {
  items: [{ id: 'tank-1', name: 'Fuel port aft', sources: { tank: 'tanks.fuel.0' }, profile_id: '' }],
  profiles: [], reporting: null, loaded: true,
}

const widget = (readings: NonNullable<DashboardLayoutItem['floorplan']>['readings'] = [], plans = ['plan-1']): DashboardLayoutItem => ({
  id: 'floorplan:abcdefgh1234', x: 0, y: 0, w: 12, h: 14, floorplan: { plans, readings },
})

async function open(tile = widget(), canAdmin = true) {
  const onSave = vi.fn()
  const onCancel = vi.fn()
  render(<FloorplanConfigDialog widget={tile} ctx={ctx} canAdmin={canAdmin} onCancel={onCancel} onSave={onSave} />)
  // The list has answered once a plan is named, on a level or on offer.
  if (tile.floorplan!.plans.includes('plan-1')) await screen.findByRole('button', { name: 'Main deck' })
  else await screen.findAllByRole('option', { name: /^Main deck, uploaded/ })
  return { onSave, onCancel }
}

const save = () => fireEvent.click(screen.getByRole('button', { name: 'Save' }))
const addBuiltin = (id: string) => {
  fireEvent.change(screen.getByLabelText('Add a built-in reading'), { target: { value: id } })
}
const DEPTH = { kind: 'builtin' as const, builtin: 'depth' as const, label: '', pin: null }

function preview(height = 400) {
  const el = screen.getByTestId('floorplan-preview')
  el.getBoundingClientRect = () => ({ left: 0, top: 0, width: 400, height, right: 400, bottom: height, x: 0, y: 0, toJSON: () => ({}) })
  return el
}
function tap(x: number, y: number) {
  const el = preview()
  fireEvent.pointerDown(el, { pointerId: 1, clientX: x, clientY: y })
  fireEvent.pointerUp(el, { pointerId: 1, clientX: x, clientY: y })
}

describe('pins in the preview', () => {
  it('tells the selected pin from the others', async () => {
    const pin = (x: number) => ({ x, y: 0.5, label_y: 1.1, side: 'right' as const, plan: 'plan-1' })
    await open(widget([{ ...DEPTH, pin: pin(0.2) }, { ...DEPTH, builtin: 'pressure', pin: pin(0.8) }]))
    tap(80, 200)
    const [first, second] = screen.getAllByTestId('pin-dot')
    expect(first).toHaveClass('bg-primary', 'ring-2')
    expect(second).toHaveClass('bg-foreground')
    expect(second).not.toHaveClass('ring-2')
  })
})

describe('readings', () => {
  it('offers each built-in once', async () => {
    const { onSave } = await open()
    addBuiltin('depth')
    expect(within(screen.getByLabelText('Add a built-in reading')).queryByRole('option', { name: 'Depth' })).toBeNull()
    save()
    expect(onSave).toHaveBeenCalledWith({ plans: ['plan-1'], readings: [DEPTH] })
  })

  it('adds a tank level from the equipment picker', async () => {
    const { onSave } = await open()
    fireEvent.change(screen.getByLabelText('Equipment type'), { target: { value: 'tank' } })
    fireEvent.change(screen.getByLabelText('Equipment'), { target: { value: 'tank-1' } })
    fireEvent.change(screen.getByLabelText('Measure'), { target: { value: 'currentLevel' } })
    fireEvent.click(screen.getByRole('button', { name: 'Add reading' }))
    save()
    expect(onSave).toHaveBeenCalledWith({
      plans: ['plan-1'], readings: [{ kind: 'equipment', equipment_id: 'tank-1', suffix: 'currentLevel', label: '', pin: null }],
    })
  })

  it('saves nothing when cancelled', async () => {
    const { onSave, onCancel } = await open()
    addBuiltin('depth')
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(onCancel).toHaveBeenCalled()
    expect(onSave).not.toHaveBeenCalled()
  })
})

describe('the security alarm switch option', () => {
  const option = () => screen.getByRole('switch', { name: 'Show the security alarm switch' })

  it('is off for a tile saved without it, and saves on', async () => {
    const { onSave } = await open()
    expect(option()).not.toBeChecked()
    expect(screen.getByText('Off, Aboard and Away, at the top of the readings.')).toBeInTheDocument()
    fireEvent.click(option())
    save()
    expect(onSave).toHaveBeenCalledWith({ plans: ['plan-1'], readings: [], security_switch: true })
  })

  it('shows a saved one as on, and saves it off', async () => {
    const tile = widget()
    tile.floorplan!.security_switch = true
    const { onSave } = await open(tile)
    expect(option()).toBeChecked()
    fireEvent.click(option())
    save()
    expect(onSave).toHaveBeenCalledWith({ plans: ['plan-1'], readings: [], security_switch: false })
  })
})

describe('placing', () => {
  it('places a tap as fractions of a letterboxed picture, with the default label', async () => {
    const { onSave } = await open(widget([DEPTH]))
    fireEvent.click(screen.getByRole('button', { name: 'Place on picture' }))
    tap(100, 150)
    save()
    expect(onSave.mock.calls[0][0].readings[0].pin).toEqual({ x: 0.25, y: 0.25, label_y: -0.1, side: 'right', plan: 'plan-1' })
  })

  it('names only the selected pin, so names never cover the other pins', async () => {
    const at = (x: number) => ({ x, y: 0.5, label_y: 1.1, side: 'right' as const, plan: 'plan-1' })
    await open(widget([{ ...DEPTH, pin: at(0.5) }, { ...DEPTH, builtin: 'pressure', pin: at(0.52) }]))
    fireEvent.click(screen.getByRole('button', { name: /^Pressure/ }))
    expect(preview()).toHaveTextContent('Pressure')
    expect(preview()).not.toHaveTextContent('Depth')
  })

  it('places and nudges from the keyboard', async () => {
    const { onSave } = await open(widget([DEPTH]))
    fireEvent.click(screen.getByRole('button', { name: 'Place on picture' }))
    fireEvent.keyDown(preview(), { key: 'ArrowRight' })
    save()
    expect(onSave.mock.calls[0][0].readings[0].pin).toMatchObject({ x: 0.505, y: 0.5 })
  })

  it('takes a label height and side, and goes back to the column', async () => {
    const { onSave } = await open(widget([{ ...DEPTH, pin: { x: 0.5, y: 0.5, label_y: 1.1, side: 'right', plan: 'plan-1' } }]))
    fireEvent.change(screen.getByLabelText('Label height (% of the picture)'), { target: { value: '-15' } })
    fireEvent.change(screen.getByLabelText('Label side'), { target: { value: 'left' } })
    save()
    expect(onSave.mock.calls[0][0].readings[0].pin).toEqual({ x: 0.5, y: 0.5, label_y: -0.15, side: 'left', plan: 'plan-1' })
    fireEvent.click(screen.getByRole('button', { name: 'Move to column' }))
    // Save is busy until the first write answers.
    await waitFor(() => expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled())
    save()
    await waitFor(() => expect(onSave).toHaveBeenCalledTimes(2))
    expect(onSave.mock.calls[1][0].readings[0].pin).toBeNull()
  })

  it('will not save a label height out of range', async () => {
    await open(widget([{ ...DEPTH, pin: { x: 0.5, y: 0.5, label_y: 1.1, side: 'right', plan: 'plan-1' } }]))
    fireEvent.change(screen.getByLabelText('Label height (% of the picture)'), { target: { value: '116' } })
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
  })
})

describe('dragging', () => {
  // The plan is 2:1, so this box is exactly the picture.
  const picture = () => preview(200)
  const pinHandle = () => screen.getByTestId('pin-handle')
  const labelHandle = () => screen.getByTestId('label-handle')
  const at = (x: number, y: number, pointerId = 1) => ({ pointerId, button: 0, clientX: x, clientY: y })
  const down = (el: Element, x: number, y: number, id = 1) => fireEvent.pointerDown(el, at(x, y, id))
  const move = (el: Element, x: number, y: number, id = 1) => fireEvent.pointerMove(el, at(x, y, id))
  const up = (el: Element, x: number, y: number, id = 1) => fireEvent.pointerUp(el, at(x, y, id))
  function drag(el: Element, from: [number, number], to: [number, number]) {
    down(el, ...from)
    move(el, ...to)
    up(el, ...to)
  }

  // The dot at (200, 100), its label below the picture at y 220.
  const PIN = { x: 0.5, y: 0.5, label_y: 1.1, side: 'right' as const, plan: 'plan-1' }
  async function openPinned(pin = PIN) {
    const result = await open(widget([{ ...DEPTH, pin }]))
    picture()
    return result
  }
  const saved = (onSave: ReturnType<typeof vi.fn>) => {
    save()
    return onSave.mock.calls[0][0].readings[0].pin
  }

  it('drags the pin, keeping the grab offset', async () => {
    const { onSave } = await openPinned()
    // Grabbed 8 px right of and 6 px below the dot.
    drag(pinHandle(), [208, 106], [248, 126])
    expect(saved(onSave)).toEqual({ ...PIN, x: 0.6, y: 0.6 })
  })

  it.each([
    [[-50, 100], { x: 0, y: 0.5 }],
    [[500, 100], { x: 1, y: 0.5 }],
    [[200, -50], { x: 0.5, y: 0 }],
    [[200, 300], { x: 0.5, y: 1 }],
  ])('stops the pin at the edge when dragged to %s', async (to, expected) => {
    const { onSave } = await openPinned()
    drag(pinHandle(), [200, 100], to as [number, number])
    expect(saved(onSave)).toEqual({ ...PIN, ...expected })
  })

  it.each([
    [-100, -0.15],
    [400, 1.15],
  ])('stops the label at the limit when dragged to y %s, leaving the pin', async (y, labelY) => {
    const { onSave } = await openPinned()
    drag(labelHandle(), [220, 220], [220, y as number])
    expect(saved(onSave)).toEqual({ ...PIN, label_y: labelY })
    expect(screen.getByLabelText('Label height (% of the picture)')).toHaveValue(Math.round((labelY as number) * 100))
  })

  it('changes the label side only once the pointer is past the line, both ways', async () => {
    await openPinned()
    const side = screen.getByLabelText('Label side')
    const el = labelHandle()
    down(el, 220, 220)
    move(el, 189, 220)
    expect(side).toHaveValue('right')
    move(el, 187, 220)
    expect(side).toHaveValue('left')
    move(el, 211, 220)
    expect(side).toHaveValue('left')
    move(el, 213, 220)
    expect(side).toHaveValue('right')
  })

  it('takes no notice of a second pointer', async () => {
    const { onSave } = await openPinned()
    const el = pinHandle()
    down(el, 200, 100)
    move(el, 240, 100)
    down(el, 200, 100, 2)
    move(el, 100, 50, 2)
    up(el, 100, 50, 2)
    fireEvent.pointerCancel(el, at(100, 50, 2))
    fireEvent.lostPointerCapture(el, at(100, 50, 2))
    move(el, 280, 100)
    up(el, 280, 100)
    expect(saved(onSave)).toEqual({ ...PIN, x: 0.7 })
  })

  it.each(['pointerCancel', 'lostPointerCapture'] as const)('puts the pin back on %s', async (event) => {
    const { onSave } = await openPinned()
    const el = pinHandle()
    down(el, 200, 100)
    move(el, 280, 140)
    fireEvent[event](el, at(280, 140))
    move(el, 320, 140)
    expect(saved(onSave)).toEqual(PIN)
  })

  it('keeps the drag when capture is lost after release', async () => {
    const { onSave } = await openPinned()
    const el = pinHandle()
    drag(el, [200, 100], [280, 100])
    fireEvent.lostPointerCapture(el, at(280, 100))
    expect(saved(onSave)).toEqual({ ...PIN, x: 0.7 })
  })

  it('puts the pin back on Escape and stays open', async () => {
    const { onSave, onCancel } = await openPinned()
    const el = pinHandle()
    down(el, 200, 100)
    expect(picture()).toHaveFocus()
    move(el, 280, 140)
    fireEvent.keyDown(picture(), { key: 'Escape' })
    expect(onCancel).not.toHaveBeenCalled()
    move(el, 320, 140)
    up(el, 320, 140)
    expect(saved(onSave)).toEqual(PIN)
  })

  it('stays open while the Escape that undid a drag is held down', async () => {
    const { onCancel } = await openPinned()
    const el = pinHandle()
    down(el, 200, 100)
    move(el, 280, 140)
    fireEvent.keyDown(picture(), { key: 'Escape' })
    fireEvent.keyDown(picture(), { key: 'Escape', repeat: true })
    expect(onCancel).not.toHaveBeenCalled()
  })

  it('takes Escape on a handle that has not moved as letting go of it, not as Cancel', async () => {
    const { onSave, onCancel } = await openPinned()
    const el = pinHandle()
    down(el, 200, 100)
    fireEvent.keyDown(picture(), { key: 'Escape' })
    expect(onCancel).not.toHaveBeenCalled()
    move(el, 280, 140)
    up(el, 280, 140)
    expect(saved(onSave)).toEqual(PIN)
    fireEvent.keyDown(picture(), { key: 'Escape' })
    expect(onCancel).toHaveBeenCalled()
  })

  it('ignores arrow keys while dragging, and takes them afterwards', async () => {
    const { onSave } = await openPinned()
    const el = pinHandle()
    down(el, 200, 100)
    move(el, 240, 100)
    fireEvent.keyDown(picture(), { key: 'ArrowRight' })
    up(el, 240, 100)
    fireEvent.keyDown(picture(), { key: 'ArrowRight' })
    expect(saved(onSave)).toEqual({ ...PIN, x: 0.605 })
  })

  it('takes the finger only on the handles, which assistive technology skips', async () => {
    await openPinned()
    for (const el of [pinHandle(), labelHandle()]) {
      expect(el).toHaveClass('touch-none')
      expect(el.closest('[aria-hidden="true"]')).not.toBeNull()
      expect(el).not.toHaveAttribute('tabindex')
    }
    expect(picture()).not.toHaveClass('touch-none')
  })

  it('leaves everything alone when the picture is dragged elsewhere', async () => {
    const { onSave } = await open(widget([{ ...DEPTH, pin: PIN }, { ...DEPTH, builtin: 'pressure', pin: { ...PIN, x: 0.1 } }]))
    drag(picture(), [40, 100], [40, 40])
    expect(screen.getByRole('button', { name: /^Depth/ })).toHaveAttribute('aria-pressed', 'true')
    save()
    expect(onSave.mock.calls[0][0].readings.map((r: { pin: unknown }) => r.pin)).toEqual([PIN, { ...PIN, x: 0.1 }])
  })

  describe('crowded dots', () => {
    const two = () => widget([{ ...DEPTH, pin: PIN }, { ...DEPTH, builtin: 'pressure', pin: { ...PIN, x: 0.53 } }])
    const pressed = (name: RegExp) => screen.getByRole('button', { name }).getAttribute('aria-pressed') === 'true'

    it('selects the nearest, and nothing from far off', async () => {
      await open(two())
      drag(picture(), [330, 100], [330, 100])
      expect(pressed(/^Depth/)).toBe(true)
      drag(picture(), [216, 100], [216, 100])
      expect(pressed(/^Pressure/)).toBe(true)
    })

    it('selects a neighbour tapped under the selected pin\'s handle', async () => {
      await open(two())
      picture()
      drag(pinHandle(), [213, 100], [213, 100])
      expect(pressed(/^Pressure/)).toBe(true)
    })

    it('places on a dot instead of selecting it, with no handles', async () => {
      const { onSave } = await open(two())
      fireEvent.click(screen.getByRole('button', { name: 'Place on picture' }))
      expect(screen.queryByTestId('pin-handle')).toBeNull()
      expect(screen.queryByTestId('label-handle')).toBeNull()
      drag(picture(), [212, 100], [212, 100])
      expect(pressed(/^Depth/)).toBe(true)
      save()
      expect(onSave.mock.calls[0][0].readings[0].pin).toEqual({ ...PIN, x: 0.53 })
    })
  })

  it('can be saved after a label drag replaces an invalid typed height', async () => {
    const { onSave } = await openPinned()
    fireEvent.change(screen.getByLabelText('Label height (% of the picture)'), { target: { value: '116' } })
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
    drag(labelHandle(), [220, 220], [220, 180])
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
    expect(saved(onSave)).toEqual({ ...PIN, label_y: 0.9 })
  })

  it('changes nothing for a press under 5 px, or another button', async () => {
    const { onSave } = await openPinned()
    drag(pinHandle(), [200, 100], [203, 103])
    drag(labelHandle(), [220, 220], [220, 224])
    const el = pinHandle()
    fireEvent.pointerDown(el, { ...at(200, 100), button: 2 })
    move(el, 280, 100)
    up(el, 280, 100)
    expect(saved(onSave)).toEqual(PIN)
  })

  it('hints at dragging only for a pinned reading that is not being placed', async () => {
    await openPinned()
    const hint = 'Drag the pin or its label. Tap another pin to select it.'
    expect(screen.getByText(hint)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Place on picture' }))
    expect(screen.queryByText(hint)).toBeNull()
  })
})

const SPOT = { x: 0.2, y: 0.5, label_y: 1.1, side: 'right' as const }
const on = (planId: string, builtin: 'depth' | 'pressure' | 'solar' | 'anchor' = 'depth') =>
  ({ ...DEPTH, builtin, pin: { ...SPOT, plan: planId } })
/** `count` tank readings pinned on a plan, or in the column for ''. */
const many = (count: number, planId: string) => Array.from({ length: count }, (_, i) => ({
  kind: 'equipment' as const, equipment_id: 'tank-1', suffix: `m${planId}-${i}`, label: `R${planId}-${i}`,
  pin: planId === '' ? null : { ...SPOT, plan: planId },
}))

const levels = () => within(screen.getByRole('region', { name: 'Levels' }))
/** The levels' names, top first. */
const listed = () => levels().getAllByRole('button').filter((b) => b.hasAttribute('aria-pressed')).map((b) => b.textContent)
const level = (name: string) => levels().getByRole('button', { name })
const click = (name: string | RegExp) => fireEvent.click(screen.getByRole('button', { name }))
const choose = (label: string, value: string) => fireEvent.change(screen.getByRole('combobox', { name: label }), { target: { value } })
const offered = (label: string) =>
  within(screen.getByRole('combobox', { name: label })).getAllByRole('option').map((o) => o.textContent)
const uploadFile = () => fireEvent.change(screen.getByLabelText('Upload a floorplan package (.zip)'), {
  target: { files: [new File(['x'], 'plan.zip', { type: 'application/zip' })] },
})
const readingRow = (name: RegExp) => within(screen.getByRole('region', { name: 'Readings' })).getByRole('button', { name })

describe('levels', () => {
  it('offers the first floorplan as today, with no list', async () => {
    library = [PLAN, FLYBRIDGE]
    const { onSave } = await open(widget([], []))
    expect(screen.queryByRole('region', { name: 'Levels' })).toBeNull()
    expect(offered('Floorplan')).toEqual(['Choose a floorplan…', 'Main deck, uploaded 1 Jan 2026', 'Flybridge, uploaded 1 Jan 2026'])
    choose('Floorplan', 'plan-1')
    expect(listed()).toEqual(['Main deck'])
    expect(level('Main deck')).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByText('From the top of the boat down.')).toBeInTheDocument()
    save()
    expect(onSave).toHaveBeenCalledWith({ plans: ['plan-1'], readings: [] })
  })

  it('adds at the bottom, selects it, and offers only what is not listed', async () => {
    library = [PLAN, FLYBRIDGE, HULLS]
    const { onSave } = await open()
    expect(offered('Add a level')).toEqual(['Choose a floorplan…', 'Flybridge, uploaded 1 Jan 2026', 'Accommodations, uploaded 1 Jan 2026'])
    choose('Add a level', 'plan-3')
    expect(listed()).toEqual(['Main deck', 'Accommodations'])
    expect(level('Accommodations')).toHaveAttribute('aria-pressed', 'true')
    expect(offered('Add a level')).toEqual(['Choose a floorplan…', 'Flybridge, uploaded 1 Jan 2026'])
    save()
    expect(onSave).toHaveBeenCalledWith({ plans: ['plan-1', 'plan-3'], readings: [] })
  })

  it('reorders levels, leaving the readings as they are', async () => {
    library = [PLAN, FLYBRIDGE]
    const readings = [on('plan-1'), on('plan-2', 'pressure')]
    const { onSave } = await open(widget(readings, ['plan-1', 'plan-2']))
    expect(screen.getByRole('button', { name: 'Move Main deck up' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Move Flybridge down' })).toBeDisabled()
    click('Move Flybridge up')
    expect(listed()).toEqual(['Flybridge', 'Main deck'])
    save()
    expect(onSave).toHaveBeenCalledWith({ plans: ['plan-2', 'plan-1'], readings })
  })

  it('keeps the same level selected when the levels are reordered', async () => {
    library = [PLAN, FLYBRIDGE]
    await open(widget([DEPTH], ['plan-1', 'plan-2']))
    expect(level('Main deck')).toHaveAttribute('aria-pressed', 'true')
    click('Move Main deck down')
    expect(level('Main deck')).toHaveAttribute('aria-pressed', 'true')
  })

  it('takes no seventh level', async () => {
    library = [1, 2, 3, 4, 5, 6, 7].map((n) => plan(n, n === 1 ? 'Main deck' : `Deck ${n}`))
    await open(widget([], ['plan-1', 'plan-2', 'plan-3', 'plan-4', 'plan-5', 'plan-6']))
    expect(screen.queryByRole('combobox', { name: 'Add a level' })).toBeNull()
    expect(screen.getByText('A floorplan holds at most 6 levels.')).toBeInTheDocument()
  })

  it('uploads at six levels without touching them, and says how to use it', async () => {
    library = [1, 2, 3, 4, 5, 6].map((n) => plan(n, n === 1 ? 'Main deck' : `Deck ${n}`))
    uploaded = plan(7, 'Spare')
    const plans = library.map((p) => p.id)
    const { onSave } = await open(widget([], plans))
    click('Deck 3')
    uploadFile()
    expect(await screen.findByText('Spare is uploaded. Replace a level with it.')).toHaveAttribute('role', 'status')
    expect(offered('Replace Deck 3')).toEqual(['Replace with…', 'Spare, uploaded 1 Jan 2026'])
    expect(listed()).toHaveLength(6)
    expect(level('Deck 3')).toHaveAttribute('aria-pressed', 'true')
    save()
    expect(onSave).toHaveBeenCalledWith({ plans, readings: [] })
  })

  const added = 'Flybridge is uploaded. Add it as a level, or replace a level with it.'

  it('leaves the levels alone on upload, and offers the plan until it is added', async () => {
    const readings = [on('plan-1')]
    const { onSave } = await open(widget(readings))
    uploadFile()
    expect(await screen.findByText(added)).toHaveAttribute('role', 'status')
    expect(listed()).toEqual(['Main deck'])
    for (const label of ['Add a level', 'Replace Main deck']) expect(offered(label)).toContain('Flybridge, uploaded 1 Jan 2026')
    choose('Add a level', 'plan-2')
    expect(screen.queryByText(added)).toBeNull()
    // Taken off again, it is not news any more.
    click('Remove Flybridge from this tile')
    expect(screen.queryByText(added)).toBeNull()
    save()
    expect(onSave).toHaveBeenCalledWith({ plans: ['plan-1'], readings })
  })

  it('replaces a level with a plan just uploaded', async () => {
    const { onSave } = await open(widget([on('plan-1')]))
    uploadFile()
    await screen.findByText(added)
    choose('Replace Main deck', 'plan-2')
    expect(screen.queryByText(added)).toBeNull()
    save()
    expect(onSave).toHaveBeenCalledWith({ plans: ['plan-2'], readings: [on('plan-2')] })
  })

  it('drops the line when another upload starts', async () => {
    await open()
    uploadFile()
    await screen.findByText(added)
    uploadRefusal = answer(400, { error: 'the package has no floorplan.json' })
    uploadFile()
    await screen.findByRole('alert')
    expect(screen.queryByText(added)).toBeNull()
  })

  it('makes an upload the first level of a tile with none', async () => {
    const { onSave } = await open(widget([], []))
    uploadFile()
    await waitFor(() => expect(listed()).toEqual(['Flybridge']))
    expect(screen.queryByText(/is uploaded/)).toBeNull()
    save()
    expect(onSave).toHaveBeenCalledWith({ plans: ['plan-2'], readings: [] })
  })

  const OLD = 'Uploaded before levels were added. Upload it again to see it in the overview.'

  it('warns of a level with no small pictures, only among several, and saves', async () => {
    library = [{ ...PLAN, small: false }, FLYBRIDGE]
    const { onSave } = await open()
    expect(screen.queryByText(OLD)).toBeNull()
    choose('Add a level', 'plan-2')
    expect(levels().getByText(OLD).closest('li')).toHaveTextContent('Main deck')
    expect(levels().getAllByText(OLD)).toHaveLength(1)
    save()
    expect(onSave).toHaveBeenCalledWith({ plans: ['plan-1', 'plan-2'], readings: [] })
  })

  it('shows the upload date on levels and choices that share a name', async () => {
    const again = { ...plan(2, 'Main deck'), uploaded_at: '2026-02-03T00:00:00Z' }
    library = [PLAN, again, FLYBRIDGE, { ...plan(4, 'Hulls') }, { ...plan(5, 'Hulls'), uploaded_at: '2026-01-01T14:05:00Z' }]
    library[2] = plan(3, 'Flybridge')
    render(<FloorplanConfigDialog widget={widget([], ['plan-1', 'plan-2', 'plan-3'])} ctx={ctx} canAdmin onCancel={vi.fn()} onSave={vi.fn()} />)
    await screen.findByRole('button', { name: 'Flybridge' })
    expect(listed()).toEqual(['Main deck, uploaded 1 Jan 2026', 'Main deck, uploaded 3 Feb 2026', 'Flybridge'])
    expect(screen.getByRole('button', { name: 'Remove Main deck, uploaded 3 Feb 2026 from this tile' })).toBeInTheDocument()
    // The same name and date as well: the time tells them apart.
    const hulls = ['Hulls, uploaded 1 Jan 2026 12.00 AM', 'Hulls, uploaded 1 Jan 2026 2.05 PM']
    expect(offered('Add a level')).toEqual(['Choose a floorplan…', ...hulls])
    expect(offered('Replace Main deck, uploaded 1 Jan 2026')).toEqual(['Replace with…', ...hulls])
    for (const name of hulls) expect(screen.getByRole('button', { name: `Delete ${name}` })).toBeInTheDocument()
    // And the confirmation says which of the two goes.
    click(`Delete ${hulls[1]}`)
    expect(await screen.findByText(`Delete ${hulls[1]}?`)).toBeInTheDocument()
  })

  it('drops the note about moved readings at the next change', async () => {
    library = [PLAN, FLYBRIDGE]
    await open(widget([on('plan-2'), { ...DEPTH, builtin: 'pressure' }], ['plan-1', 'plan-2']))
    const note = '1 reading from Flybridge is now in the column.'
    click('Remove Flybridge from this tile')
    expect(screen.getByText(note)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('switch', { name: 'Show the security alarm switch' }))
    expect(screen.getByText(note)).toBeInTheDocument()
    addBuiltin('solar')
    expect(screen.queryByText(note)).toBeNull()
  })

  it('drops it at a change to the levels too', async () => {
    library = [PLAN, FLYBRIDGE]
    await open(widget([on('plan-2')], ['plan-1', 'plan-2']))
    click('Remove Flybridge from this tile')
    choose('Add a level', 'plan-2')
    expect(screen.queryByText(/now in the column/)).toBeNull()
  })

  it('says only that the column is full when there is no floorplan to place on', async () => {
    await open(widget(many(24, ''), []))
    expect(screen.getByText('The column holds at most 24 readings.')).toBeInTheDocument()
    expect(screen.queryByText(/Place one on a picture/)).toBeNull()
  })

  it('shows the server\'s upload error as it is', async () => {
    uploadRefusal = answer(400, { error: 'the package has no floorplan.json' })
    await open()
    uploadFile()
    expect(await screen.findByRole('alert')).toHaveTextContent('the package has no floorplan.json')
  })

  it('shows a plan the server does not have, which can be moved and removed', async () => {
    const { onSave } = await open(widget([on('plan-1'), on('plan-9', 'pressure')], ['plan-1', 'plan-9']))
    expect(listed()).toEqual(['Main deck', 'Floorplan not found'])
    click('Move Floorplan not found up')
    expect(listed()).toEqual(['Floorplan not found', 'Main deck'])
    click('Remove Floorplan not found from this tile')
    expect(screen.getByText('1 reading from the missing floorplan is now in the column.')).toBeInTheDocument()
    save()
    expect(onSave).toHaveBeenCalledWith({ plans: ['plan-1'], readings: [on('plan-1'), { ...DEPTH, builtin: 'pressure' }] })
  })

  it('cancels without saving what was done to the levels', async () => {
    library = [PLAN, FLYBRIDGE]
    const tile = widget([on('plan-1')])
    const before = structuredClone(tile)
    const { onSave, onCancel } = await open(tile)
    choose('Add a level', 'plan-2')
    click('Remove Main deck from this tile')
    click('Cancel')
    expect(onCancel).toHaveBeenCalled()
    expect(onSave).not.toHaveBeenCalled()
    expect(tile).toEqual(before)
  })
})

describe('replacing a level', () => {
  const warning = 'This picture is a different shape. Check the pins.'

  it('keeps its place and moves its pins', async () => {
    library = [PLAN, FLYBRIDGE, plan(4, 'Flybridge 2')]
    const readings = [on('plan-2'), on('plan-1', 'pressure'), { ...DEPTH, builtin: 'solar' as const }]
    const { onSave } = await open(widget(readings, ['plan-2', 'plan-1']))
    expect(offered('Replace Flybridge')).toEqual(['Replace with…', 'Flybridge 2, uploaded 1 Jan 2026'])
    choose('Replace Flybridge', 'plan-4')
    expect(listed()).toEqual(['Flybridge 2', 'Main deck'])
    expect(level('Flybridge 2')).toHaveAttribute('aria-pressed', 'true')
    expect(screen.queryByText(warning)).toBeNull()
    save()
    expect(onSave).toHaveBeenCalledWith({
      plans: ['plan-4', 'plan-1'], readings: [on('plan-4'), readings[1], readings[2]],
    })
  })

  /** A second plan of HULLS' shape. */
  const HULLS2 = plan(4, 'Hulls again', [2000, 1200])

  it('judges against the shape the pins were placed on, not the last plan', async () => {
    library = [PLAN, FLYBRIDGE, HULLS, HULLS2]
    await open(widget([on('plan-1')]))
    choose('Replace Main deck', 'plan-3')
    expect(screen.getByText(warning)).toBeInTheDocument()
    choose('Replace Accommodations', 'plan-4')
    expect(screen.getByText(warning)).toBeInTheDocument()
    choose('Replace Hulls again', 'plan-1')
    expect(screen.queryByText(warning)).toBeNull()
  })

  const onHulls = async () => {
    library = [PLAN, HULLS, HULLS2]
    await open(widget([on('plan-1')]))
    choose('Replace Main deck', 'plan-3')
    expect(screen.getByText(warning)).toBeInTheDocument()
  }
  /** A drag of the selected pin's handle; the box is exactly the picture. */
  const dragPinHandle = (finish: 'pointerUp' | 'pointerCancel') => {
    preview(240)
    const handle = screen.getByTestId('pin-handle')
    const at = (x: number) => ({ pointerId: 1, button: 0, clientX: x, clientY: 120 })
    fireEvent.pointerDown(handle, at(80))
    fireEvent.pointerMove(handle, at(120))
    fireEvent[finish](handle, at(120))
  }

  it.each([
    ['placed', () => { click('Place on picture'); tap(100, 200) }],
    ['nudged', () => { fireEvent.keyDown(preview(), { key: 'ArrowRight' }) }],
    ['dragged', () => dragPinHandle('pointerUp')],
  ])('takes the showing plan as the pins\' shape once a pin is %s', async (_how, move) => {
    await onHulls()
    move()
    expect(screen.queryByText(warning)).toBeNull()
    choose('Replace Accommodations', 'plan-4')
    expect(screen.queryByText(warning)).toBeNull()
    choose('Replace Hulls again', 'plan-1')
    expect(screen.getByText(warning)).toBeInTheDocument()
  })

  it('does not count a drag that is called off', async () => {
    await onHulls()
    dragPinHandle('pointerCancel')
    expect(screen.getByText(warning)).toBeInTheDocument()
  })

  it.each([
    ['1% apart', [2020, 1000], false],
    ['more than 1% apart', [2022, 1000], true],
  ])('judges pictures %s', async (_name, size, warns) => {
    library = [PLAN, plan(2, 'Flybridge', size as number[])]
    await open(widget([on('plan-1')]))
    choose('Replace Main deck', 'plan-2')
    expect(screen.queryByText(warning) !== null).toBe(warns)
  })

  it('says nothing for a level with no pins, or a missing one', async () => {
    library = [PLAN, HULLS]
    await open(widget([on('plan-9')], ['plan-1', 'plan-9']))
    click('Floorplan not found')
    choose('Replace the missing floorplan', 'plan-3')
    expect(screen.queryByText(warning)).toBeNull()
  })

  it('says nothing for a level with no pins', async () => {
    library = [PLAN, HULLS]
    await open(widget([DEPTH]))
    choose('Replace Main deck', 'plan-3')
    expect(screen.queryByText(warning)).toBeNull()
  })

  it('replaces a missing plan and keeps its pins', async () => {
    library = [PLAN, FLYBRIDGE]
    const { onSave } = await open(widget([on('plan-9')], ['plan-9', 'plan-1']))
    choose('Replace the missing floorplan', 'plan-2')
    save()
    expect(onSave).toHaveBeenCalledWith({ plans: ['plan-2', 'plan-1'], readings: [on('plan-2')] })
  })
})

describe('removing a level', () => {
  it('moves its readings to the column, says how many, and keeps their order', async () => {
    library = [PLAN, FLYBRIDGE]
    const readings = [on('plan-2'), on('plan-1', 'pressure'), on('plan-2', 'solar'), on('plan-2', 'anchor')]
    const { onSave } = await open(widget(readings, ['plan-2', 'plan-1']))
    click('Remove Flybridge from this tile')
    expect(screen.getByText('3 readings from Flybridge are now in the column.')).toBeInTheDocument()
    expect(listed()).toEqual(['Main deck'])
    expect(level('Main deck')).toHaveAttribute('aria-pressed', 'true')
    save()
    expect(onSave).toHaveBeenCalledWith({
      plans: ['plan-1'],
      readings: readings.map((r) => (r.pin.plan === 'plan-2' ? { ...r, pin: null } : r)),
    })
  })

  it('refuses while the column has no room, saying how many to delete', async () => {
    library = [PLAN, FLYBRIDGE]
    const readings = [...many(23, ''), ...many(3, 'plan-2')]
    const { onSave } = await open(widget(readings, ['plan-1', 'plan-2']))
    click('Remove Flybridge from this tile')
    expect(screen.getByRole('alert')).toHaveTextContent('The column holds 24 readings. Delete 2 readings first.')
    expect(listed()).toEqual(['Main deck', 'Flybridge'])
    click('Remove R-0')
    click('Remove Flybridge from this tile')
    expect(screen.getByRole('alert')).toHaveTextContent('The column holds 24 readings. Delete 1 reading first.')
    click('Remove R-1')
    click('Remove Flybridge from this tile')
    expect(screen.queryByRole('alert')).toBeNull()
    expect(listed()).toEqual(['Main deck'])
    save()
    expect(onSave.mock.calls[0][0].readings).toHaveLength(24)
  })
})

describe('readings on levels', () => {
  const two = (readings: Parameters<typeof widget>[0]) => {
    library = [PLAN, FLYBRIDGE]
    return open(widget(readings, ['plan-1', 'plan-2']))
  }

  it('says where each reading is, by level when there are two', async () => {
    await two([on('plan-2'), { ...DEPTH, builtin: 'pressure' }])
    expect(readingRow(/^Depth/)).toHaveTextContent('On Flybridge')
    expect(readingRow(/^Pressure/)).toHaveTextContent('In column')
  })

  it('says on picture with one level, which has no name on the preview', async () => {
    await open(widget([on('plan-1')]))
    expect(readingRow(/^Depth/)).toHaveTextContent('On picture')
    expect(screen.queryByTestId('floorplan-preview-level')).toBeNull()
  })

  it('selects the level of a pinned reading, and names it on the preview', async () => {
    await two([on('plan-2'), on('plan-1', 'pressure'), { ...DEPTH, builtin: 'solar' }])
    expect(level('Flybridge')).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByTestId('floorplan-preview-level')).toHaveTextContent('Flybridge')
    expect(screen.getByRole('img')).toHaveAttribute('alt', 'Flybridge')
    fireEvent.click(readingRow(/^Pressure/))
    expect(level('Main deck')).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('img')).toHaveAttribute('alt', 'Main deck')
    // A column reading leaves the level alone.
    fireEvent.click(readingRow(/^Solar/))
    expect(level('Main deck')).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getAllByTestId('pin-dot')).toHaveLength(1)
  })

  it('moves a pin from another level to the selected one', async () => {
    const { onSave } = await two([on('plan-1')])
    fireEvent.click(level('Flybridge'))
    expect(screen.queryByTestId('pin-dot')).toBeNull()
    click('Place on picture')
    tap(100, 150)
    expect(screen.getAllByTestId('pin-dot')).toHaveLength(1)
    expect(readingRow(/^Depth/)).toHaveTextContent('On Flybridge')
    save()
    expect(onSave.mock.calls[0][0].readings[0].pin).toEqual({ x: 0.25, y: 0.25, label_y: -0.1, side: 'right', plan: 'plan-2' })
  })

  it('moves it from the keyboard too', async () => {
    const { onSave } = await two([on('plan-1')])
    fireEvent.click(level('Flybridge'))
    // Not placing yet: an arrow key must not move a pin that is on another level.
    fireEvent.keyDown(preview(), { key: 'ArrowRight' })
    click('Place on picture')
    fireEvent.keyDown(preview(), { key: 'ArrowRight' })
    save()
    expect(onSave.mock.calls[0][0].readings[0].pin).toMatchObject({ x: 0.505, y: 0.5, plan: 'plan-2' })
  })

  it('refuses a 25th pin on a level', async () => {
    const { onSave } = await two([...many(24, 'plan-2'), DEPTH])
    fireEvent.click(readingRow(/^Depth/))
    click('Place on picture')
    expect(screen.getByRole('alert')).toHaveTextContent('Flybridge holds at most 24 readings.')
    expect(screen.queryByRole('button', { name: 'Done placing' })).toBeNull()
    fireEvent.click(level('Main deck'))
    expect(screen.queryByRole('alert')).toBeNull()
    click('Place on picture')
    tap(100, 150)
    save()
    expect(onSave.mock.calls[0][0].readings.at(-1).pin.plan).toBe('plan-1')
  })

  it('still moves a pin about on a full level', async () => {
    await two(many(24, 'plan-1'))
    click('Place on picture')
    expect(screen.getByRole('button', { name: 'Done placing' })).toBeInTheDocument()
  })

  it('adds nothing to a full column', async () => {
    await two(many(24, ''))
    expect(screen.queryByLabelText('Add a built-in reading')).toBeNull()
    expect(screen.queryByLabelText('Equipment type')).toBeNull()
    expect(screen.getByText('The column holds at most 24 readings. Place one on a picture to make room.')).toBeInTheDocument()
  })

  it('keeps a pin while the column is full', async () => {
    const { onSave } = await two([...many(24, ''), on('plan-1')])
    fireEvent.click(readingRow(/^Depth/))
    click('Move to column')
    expect(screen.getByRole('alert')).toHaveTextContent('The column holds at most 24 readings. Place one on a picture to make room.')
    save()
    expect(onSave.mock.calls[0][0].readings.at(-1).pin).toEqual(on('plan-1').pin)
  })

  it('adds past 24 readings while the column has room', async () => {
    await two([...many(24, 'plan-1'), ...many(23, '')])
    expect(screen.getByLabelText('Add a built-in reading')).toBeInTheDocument()
  })

  it('saves only pins on listed plans', async () => {
    const { onSave } = await two([on('plan-1'), on('plan-9', 'pressure')])
    expect(readingRow(/^Pressure/)).toHaveTextContent('In column')
    save()
    expect(onSave).toHaveBeenCalledWith({ plans: ['plan-1', 'plan-2'], readings: [on('plan-1'), { ...DEPTH, builtin: 'pressure' }] })
  })
})

describe('floorplans this tile does not use', () => {
  const heading = 'Floorplans this tile doesn\'t use'

  it('lists them with their dates, and deletes one', async () => {
    library = [PLAN, FLYBRIDGE]
    await open()
    const list = screen.getByRole('list', { name: heading })
    expect(within(list).getAllByRole('listitem')).toHaveLength(1)
    expect(list).toHaveTextContent('Flybridge')
    expect(list).toHaveTextContent('Uploaded 1 Jan 2026')
    click('Delete Flybridge, uploaded 1 Jan 2026')
    expect(await screen.findByText('Delete Flybridge?')).toBeInTheDocument()
    expect(screen.getByText('The picture is removed at once. To use it again, upload the package again.')).toBeInTheDocument()
    click('Delete')
    await waitFor(() => expect(screen.queryByRole('list', { name: heading })).toBeNull())
    expect(fetchMock.mock.calls.some(([url, init]) => init?.method === 'DELETE' && String(url).endsWith('plan-2'))).toBe(true)
  })

  it('is hidden with nothing unused', async () => {
    await open()
    expect(screen.queryByText(heading)).toBeNull()
  })

  it('shows the pages when another tile still uses one', async () => {
    library = [PLAN, FLYBRIDGE]
    remove = answer(409, { error: 'A tile still uses this floorplan, on: Saloon.', pages: ['Saloon'] })
    await open()
    click(/^Delete Flybridge/)
    click('Delete')
    expect((await screen.findByRole('alert')).textContent).toBe('A tile still uses this floorplan, on: Saloon.')
  })

  it('says why a plan just taken off this tile cannot be deleted yet', async () => {
    library = [PLAN, FLYBRIDGE]
    remove = answer(409, { error: 'A tile still uses this floorplan, on: Saloon.', pages: ['Saloon'] })
    await open(widget([], ['plan-1', 'plan-2']))
    click('Remove Flybridge from this tile')
    click(/^Delete Flybridge/)
    click('Delete')
    expect((await screen.findByRole('alert')).textContent).toBe(
      'A tile still uses this floorplan, on: Saloon. This tile uses it until you save.')
  })

  it('offers no upload or delete without admin', async () => {
    library = [PLAN, FLYBRIDGE]
    await open(widget(), false)
    expect(screen.queryByLabelText('Upload a floorplan package (.zip)')).toBeNull()
    expect(screen.queryByText(heading)).toBeNull()
    expect(screen.queryByRole('button', { name: /^Delete/ })).toBeNull()
    expect(screen.getByText('Only an admin can upload or remove a floorplan.')).toBeInTheDocument()
  })
})
