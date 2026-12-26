import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { FloorplanConfigDialog } from '@/components/floorplan-config-dialog'
import type { DashboardLayoutItem } from '@/lib/dashboard-widgets'
import type { EquipmentTileContext } from '@/lib/equipment-tiles'

const PLAN = {
  id: 'plan-1', name: 'Main deck', size: [2000, 1000], night: 'night.webp', day: 'day.webp',
  light_count: 0, uploaded_at: '2026-01-01T00:00:00Z',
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

const widget = (readings: NonNullable<DashboardLayoutItem['floorplan']>['readings'] = []): DashboardLayoutItem => ({
  id: 'floorplan:abcdefgh1234', x: 0, y: 0, w: 12, h: 14, floorplan: { plan_id: 'plan-1', readings },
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

function preview() {
  const el = screen.getByTestId('floorplan-preview')
  el.getBoundingClientRect = () => ({ left: 0, top: 0, width: 400, height: 400, right: 400, bottom: 400, x: 0, y: 0, toJSON: () => ({}) })
  return el
}
function tap(x: number, y: number) {
  const el = preview()
  fireEvent.pointerDown(el, { pointerId: 1, clientX: x, clientY: y })
  fireEvent.pointerUp(el, { pointerId: 1, clientX: x, clientY: y })
}

describe('readings', () => {
  it('offers each built-in once', async () => {
    const { onSave } = await open()
    addBuiltin('depth')
    expect(within(screen.getByLabelText('Add a built-in reading')).queryByRole('option', { name: 'Depth' })).toBeNull()
    save()
    expect(onSave).toHaveBeenCalledWith({ plan_id: 'plan-1', readings: [DEPTH] })
  })

  it('adds a tank level from the equipment picker', async () => {
    const { onSave } = await open()
    fireEvent.change(screen.getByLabelText('Equipment type'), { target: { value: 'tank' } })
    fireEvent.change(screen.getByLabelText('Equipment'), { target: { value: 'tank-1' } })
    fireEvent.change(screen.getByLabelText('Measure'), { target: { value: 'currentLevel' } })
    fireEvent.click(screen.getByRole('button', { name: 'Add reading' }))
    save()
    expect(onSave).toHaveBeenCalledWith({
      plan_id: 'plan-1', readings: [{ kind: 'equipment', equipment_id: 'tank-1', suffix: 'currentLevel', label: '', pin: null }],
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

describe('placing', () => {
  it('places a tap as fractions of a letterboxed picture, with the default label', async () => {
    const { onSave } = await open(widget([DEPTH]))
    fireEvent.click(screen.getByRole('button', { name: 'Place on picture' }))
    tap(100, 150)
    save()
    expect(onSave.mock.calls[0][0].readings[0].pin).toEqual({ x: 0.25, y: 0.25, label_y: -0.1, side: 'right' })
  })

  it('names only the selected pin, so names never cover the other pins', async () => {
    const at = (x: number) => ({ x, y: 0.5, label_y: 1.1, side: 'right' as const })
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
    const { onSave } = await open(widget([{ ...DEPTH, pin: { x: 0.5, y: 0.5, label_y: 1.1, side: 'right' } }]))
    fireEvent.change(screen.getByLabelText('Label height (% of the picture)'), { target: { value: '-15' } })
    fireEvent.change(screen.getByLabelText('Label side'), { target: { value: 'left' } })
    save()
    expect(onSave.mock.calls[0][0].readings[0].pin).toEqual({ x: 0.5, y: 0.5, label_y: -0.15, side: 'left' })
    fireEvent.click(screen.getByRole('button', { name: 'Move to column' }))
    // Save is busy until the first write answers.
    await waitFor(() => expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled())
    save()
    await waitFor(() => expect(onSave).toHaveBeenCalledTimes(2))
    expect(onSave.mock.calls[1][0].readings[0].pin).toBeNull()
  })

  it('will not save a label height out of range', async () => {
    await open(widget([{ ...DEPTH, pin: { x: 0.5, y: 0.5, label_y: 1.1, side: 'right' } }]))
    fireEvent.change(screen.getByLabelText('Label height (% of the picture)'), { target: { value: '116' } })
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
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
    expect(onSave).toHaveBeenCalledWith({ plan_id: 'plan-2', readings: [] })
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
