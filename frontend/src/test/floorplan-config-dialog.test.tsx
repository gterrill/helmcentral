import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { FloorplanConfigDialog } from '@/components/floorplan-config-dialog'
import type { DashboardLayoutItem } from '@/lib/dashboard-widgets'
import type { EquipmentTileContext } from '@/lib/equipment-tiles'

const PLAN = {
  id: 'plan-1', name: 'Main deck', size: [2000, 1000], night: 'night.webp', day: 'day.webp',
  lights: [{ label: 'Galley', image: 'galley.webp', path: 'electrical.switches.czone.galley', dimmable: true, lamps: [[0.5, 0.5]] }],
  uploaded_at: '2026-01-01T00:00:00Z',
}

const answer = (status: number, body: unknown) => ({ ok: status < 300, status, json: async () => body })
let upload = answer(201, { ...PLAN, id: 'plan-2', name: 'Flybridge' })
let remove = answer(200, { status: 'deleted' })
const fetchMock = vi.fn(async (_url: string, init?: RequestInit) => {
  if (init?.method === 'POST') return upload
  if (init?.method === 'DELETE') return remove
  return answer(200, [PLAN])
})

beforeEach(() => {
  upload = answer(201, { ...PLAN, id: 'plan-2', name: 'Flybridge' })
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
  await screen.findByRole('option', { name: 'Main deck' })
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

describe('plans', () => {
  const file = () => new File(['x'], 'plan.zip', { type: 'application/zip' })

  it('shows the server\'s upload error as it is', async () => {
    upload = answer(400, { error: 'the package has no floorplan.json' })
    await open()
    fireEvent.change(screen.getByLabelText('Upload a floorplan package (.zip)'), { target: { files: [file()] } })
    expect(await screen.findByRole('alert')).toHaveTextContent('the package has no floorplan.json')
  })

  it('chooses the plan it uploaded', async () => {
    const { onSave } = await open()
    fireEvent.change(screen.getByLabelText('Upload a floorplan package (.zip)'), { target: { files: [file()] } })
    await waitFor(() => expect(screen.getByRole('combobox', { name: 'Floorplan' })).toHaveValue('plan-2'))
    save()
    expect(onSave).toHaveBeenCalledWith({ plans: ['plan-2'], readings: [] })
  })

  const SPOT = { x: 0.2, y: 0.5, label_y: 1.1, side: 'right' as const }
  const pinnedDepth = { ...DEPTH, pin: { ...SPOT, plan: 'plan-1' } }
  const choose = (id: string) => fireEvent.change(screen.getByRole('combobox', { name: 'Floorplan' }), { target: { value: id } })
  const upload2 = async () => {
    fireEvent.change(screen.getByLabelText('Upload a floorplan package (.zip)'), { target: { files: [file()] } })
    await waitFor(() => expect(screen.getByRole('combobox', { name: 'Floorplan' })).toHaveValue('plan-2'))
  }

  it('moves the pins to the plan it is swapped for', async () => {
    const { onSave } = await open(widget([pinnedDepth]))
    await upload2()
    save()
    expect(onSave).toHaveBeenCalledWith({ plans: ['plan-2'], readings: [{ ...DEPTH, pin: { ...SPOT, plan: 'plan-2' } }] })
  })

  it('saves no pins with no plan chosen', async () => {
    const { onSave } = await open(widget([pinnedDepth]))
    choose('')
    save()
    expect(onSave).toHaveBeenCalledWith({ plans: [], readings: [DEPTH] })
  })

  it('keeps the pins through choosing none and then a plan again', async () => {
    const { onSave } = await open(widget([pinnedDepth]))
    choose('')
    await upload2()
    save()
    expect(onSave).toHaveBeenCalledWith({ plans: ['plan-2'], readings: [{ ...DEPTH, pin: { ...SPOT, plan: 'plan-2' } }] })
  })

  it('keeps a second plan and its pins through an unrelated edit', async () => {
    const second = { ...DEPTH, builtin: 'pressure' as const, pin: { ...SPOT, plan: 'plan-9' } }
    const { onSave } = await open(widget([pinnedDepth, second], ['plan-1', 'plan-9']))
    // Only the drawn plan's pin is on the preview.
    expect(screen.getAllByTestId('pin-dot')).toHaveLength(1)
    addBuiltin('solar')
    save()
    expect(onSave).toHaveBeenCalledWith({
      plans: ['plan-1', 'plan-9'], readings: [pinnedDepth, second, { ...DEPTH, builtin: 'solar' }],
    })
  })

  it('shows the pages when a plan is still in use', async () => {
    remove = answer(409, { error: 'A tile still uses this floorplan, on: Saloon.', pages: ['Saloon'] })
    await open()
    fireEvent.click(screen.getByRole('button', { name: 'Delete floorplan' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Delete' }))
    expect((await screen.findByRole('alert')).textContent).toBe('A tile still uses this floorplan, on: Saloon.')
  })

  it('offers no upload or delete without admin', async () => {
    await open(widget(), false)
    expect(screen.queryByLabelText('Upload a floorplan package (.zip)')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Delete floorplan' })).toBeNull()
    expect(screen.getByText('Only an admin can upload or remove a floorplan.')).toBeInTheDocument()
  })
})
