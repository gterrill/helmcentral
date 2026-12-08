import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { SetupLine } from '@/components/setup-line'
import { SignalKSetupSection } from '@/components/settings/sections/signalk-setup-section'
import { resetQueryStore } from '@/lib/api-query'
import type { HotWaterSetupView } from '@/lib/hot-water'
import { NEW_GEAR_STEP_ID, type NewGearDetail, type SetupStatus, type SetupStep } from '@/lib/setup-status'

// The heater's own dialog opens after the "Hot water heater" answer; it reads
// the boat's paths and Discovery, so those are stood in for.
vi.mock('@/hooks/use-signalk-paths', () => ({
  useSignalKPaths: () => ({
    paths: [{ path: 'electrical.switches.gx.gxInternalRelay2.state' }],
    loading: false,
    error: null,
  }),
}))
vi.mock('@/hooks/use-vessel-discovery', () => ({
  useVesselDiscovery: () => ({ loading: false, discovery: { connected: true, detectors: {}, groups: [] } }),
}))
vi.mock('@/hooks/use-vessel-state', () => ({
  useVesselStateSelector: (select: (state: { timeZone: string | null }) => unknown) => select({ timeZone: 'UTC' }),
}))

const required = (id: string, title: string): SetupStep => ({
  id, title, state: 'done', detail: 'Done.', target: { section: 'signalk', control: id },
})
const requiredDone = [
  required('connection', 'Connect to SignalK'),
  required('engines', 'Engines'),
  required('house_bank', 'House bank'),
  required('power', 'Charging and power sources'),
]

const relay: NewGearDetail['sources'][number] = {
  path: 'electrical.switches.gx.gxInternalRelay2', kind: 'switch', kind_label: 'switch',
}
const engine: NewGearDetail['sources'][number] = { path: 'propulsion.2', kind: 'engine', kind_label: 'engine' }

function gearStep(patch: Partial<NewGearDetail> = {}, state: SetupStep['state'] = 'todo', detail = 'Sources are reporting.'): SetupStep {
  return {
    id: NEW_GEAR_STEP_ID, title: 'New on the boat', state, detail, optional: true, announce: state === 'todo',
    target: { section: 'signalk', control: 'new-gear' },
    new_gear: { sources: [relay], ignored: [], heater_set_up: false, ...patch },
  }
}

const statusWith = (step: SetupStep, complete = true): SetupStatus => ({ complete, steps: [...requiredDone, step] })

const heaterSetup: HotWaterSetupView = {
  hot_water_heater: 'item-new', heater_name: 'Hot water heater', heater_source: 'electrical.switches.gx.gxInternalRelay2',
  solar_items_to_watch: [],
  on_after_minutes: 5, off_after_minutes: 10, min_off_minutes: 15, morning_time: '07:00', morning_run_minutes: 60,
  floor_percent: 50, manual_run_minutes: 60, shore_gone_seconds: 60, stale_after_minutes: 10,
}

interface Call { method: string; url: string; body: unknown }
let body: SetupStatus
let calls: Call[]
let reply: (call: Call) => { ok: boolean; status: number; json: () => Promise<unknown> } | null
const fetchMock = vi.fn()

beforeEach(() => {
  resetQueryStore()
  calls = []
  reply = () => null
  body = statusWith(gearStep())
  fetchMock.mockReset()
  fetchMock.mockImplementation((url: string, init?: RequestInit) => {
    const call: Call = {
      method: init?.method ?? 'GET',
      url: String(url),
      body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
    }
    calls.push(call)
    const custom = reply(call)
    if (custom) return Promise.resolve(custom)
    if (call.url.endsWith('/api/setup/status')) return Promise.resolve({ ok: true, status: 200, json: async () => body })
    if (call.url.endsWith('/api/hot-water/setup')) return Promise.resolve({ ok: true, status: 200, json: async () => heaterSetup })
    if (call.url.includes('/api/inventory/equipment')) return Promise.resolve({ ok: true, status: 200, json: async () => ({ items: [] }) })
    if (call.url.endsWith('/api/hot-water')) return Promise.resolve({ ok: false, status: 404, json: async () => ({}) })
    return Promise.resolve({ ok: true, status: 200, json: async () => ({}) })
  })
  vi.stubGlobal('fetch', fetchMock)
})

const sent = (method: string, suffix: string) => calls.filter((c) => c.method === method && c.url.endsWith(suffix))

async function openDialog(canAdmin = true, onOpen: (step: SetupStep) => void = () => {}) {
  render(<SetupLine enabled canAdmin={canAdmin} onOpen={onOpen} />)
  fireEvent.click(await screen.findByRole('button', { name: /^New on the boat/ }))
  return await screen.findByRole('dialog')
}

describe('The setup line and New on the boat', () => {
  it('shows once setup is complete when only the new gear step waits on an answer', async () => {
    render(<SetupLine enabled canAdmin onOpen={() => {}} />)
    expect(await screen.findByRole('button', { name: 'New on the boat: 1 source · Review' })).toBeInTheDocument()
  })

  it('counts the sources', async () => {
    body = statusWith(gearStep({ sources: [relay, engine] }))
    render(<SetupLine enabled canAdmin onOpen={() => {}} />)
    expect(await screen.findByRole('button', { name: 'New on the boat: 2 sources · Review' })).toBeInTheDocument()
  })

  it('stays out of the way when nothing is waiting, or the step is blocked', async () => {
    body = statusWith(gearStep({ sources: [] }, 'done', 'Nothing new is reporting.'))
    const { container, unmount } = render(<SetupLine enabled canAdmin onOpen={() => {}} />)
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    await new Promise((r) => setTimeout(r, 20))
    expect(container).toBeEmptyDOMElement()
    unmount()

    resetQueryStore()
    body = statusWith({ ...gearStep({ sources: [] }, 'blocked', 'Could not read the record.'), announce: undefined })
    const second = render(<SetupLine enabled canAdmin onOpen={() => {}} />)
    await waitFor(() => expect(fetchMock.mock.calls.length).toBeGreaterThan(1))
    await new Promise((r) => setTimeout(r, 20))
    expect(second.container).toBeEmptyDOMElement()
  })

  it('leaves the required steps first while one is open', async () => {
    body = { complete: false, steps: [{ ...requiredDone[0], state: 'todo' as const }, ...requiredDone.slice(1), gearStep()] }
    render(<SetupLine enabled canAdmin onOpen={() => {}} />)
    expect(await screen.findByRole('button', { name: /^Setup: 3 of 4 done/ })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /New on the boat/ })).toBeNull()
  })
})

describe('New on the boat answers', () => {
  it('asks what a switch powers and offers the three answers', async () => {
    const dialog = await openDialog()
    expect(within(dialog).getByText('What does this switch power?')).toBeInTheDocument()
    expect(within(dialog).getByText('gx.gxInternalRelay2')).toBeInTheDocument()
    for (const name of ['Hot water heater', 'Something else', 'Ignore']) {
      expect(within(dialog).getByRole('button', { name })).toBeEnabled()
    }
  })

  it('does not offer the heater when it is already set up', async () => {
    body = statusWith(gearStep({ heater_set_up: true }))
    const dialog = await openDialog()
    expect(within(dialog).queryByRole('button', { name: 'Hot water heater' })).toBeNull()
    expect(within(dialog).getByRole('button', { name: 'Something else' })).toBeEnabled()
  })

  it('makes the heater through the setup save and opens the heater dialog', async () => {
    const dialog = await openDialog()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Hot water heater' }))
    expect(await screen.findByText('Set up the hot water heater')).toBeInTheDocument()
    const puts = sent('PUT', '/api/hot-water/setup')
    expect(puts).toHaveLength(1)
    expect(puts[0].body).toEqual({ hot_water_heater_source: relay.path })
  })

  it('shows the server\'s refusal on the row and does not open the heater dialog', async () => {
    reply = (c) => c.method === 'PUT' && c.url.endsWith('/api/hot-water/setup')
      ? { ok: false, status: 400, json: async () => ({ field: 'hot_water_heater_source', error: "SignalK doesn't accept commands for that switch, so Helmcentral can't switch the heater with it." }) }
      : null
    const dialog = await openDialog()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Hot water heater' }))
    expect(await within(dialog).findByRole('alert')).toHaveTextContent("doesn't accept commands")
    expect(screen.queryByText('Set up the hot water heater')).toBeNull()
  })

  it('ignores a source by its path', async () => {
    const dialog = await openDialog()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Ignore' }))
    await waitFor(() => expect(sent('POST', '/api/setup/new-gear/ignored')).toHaveLength(1))
    expect(sent('POST', '/api/setup/new-gear/ignored')[0].body).toEqual({ path: relay.path })
  })

  it('names a plain switch item for Something else', async () => {
    const dialog = await openDialog()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Something else' }))
    const name = within(dialog).getByLabelText('Name for gx.gxInternalRelay2')
    fireEvent.change(name, { target: { value: 'Cabin fan' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Add item' }))
    await waitFor(() => expect(sent('POST', '/api/inventory/equipment')).toHaveLength(1))
    expect(sent('POST', '/api/inventory/equipment')[0].body).toEqual({ name: 'Cabin fan', system: 'electrical', sources: { switch: relay.path } })
  })

  it('offers Ignore and an item link for a source that is not a switch', async () => {
    body = statusWith(gearStep({ sources: [engine] }))
    const onOpen = vi.fn()
    const dialog = await openDialog(true, onOpen)
    expect(within(dialog).queryByText('What does this switch power?')).toBeNull()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Add an item' }))
    expect(onOpen).toHaveBeenCalledWith(expect.objectContaining({ target: { section: 'signalk', control: 'discovery-engine' } }))
    expect(sent('POST', '/api/setup/new-gear/ignored')).toHaveLength(0)
  })

  it('lets a non-admin read the list and answers nothing', async () => {
    const dialog = await openDialog(false)
    expect(within(dialog).getByText('gx.gxInternalRelay2')).toBeInTheDocument()
    expect(within(dialog).getByText('Only an admin can answer these.')).toBeInTheDocument()
    for (const name of ['Hot water heater', 'Something else', 'Ignore']) {
      expect(within(dialog).getByRole('button', { name })).toBeDisabled()
    }
  })

  it('does not let a non-admin add an item for a source that is not a switch', async () => {
    body = statusWith(gearStep({ sources: [engine] }))
    const onOpen = vi.fn()
    const dialog = await openDialog(false, onOpen)
    expect(within(dialog).getByRole('button', { name: 'Add an item' })).toBeDisabled()
    expect(within(dialog).getByRole('button', { name: 'Ignore' })).toBeDisabled()
  })

  it('blocks the answers, and says why, while SignalK is down', async () => {
    body = statusWith(gearStep({ answers_blocked: 'Waiting for SignalK to reconnect.' }))
    const dialog = await openDialog()
    expect(within(dialog).getByText('gx.gxInternalRelay2')).toBeInTheDocument()
    expect(within(dialog).getByText('Waiting for SignalK to reconnect.')).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: 'Ignore' })).toBeDisabled()
  })

  it('says why when the record could not be read, instead of an empty list', async () => {
    body = statusWith(gearStep({ sources: [] }, 'blocked', 'Helmcentral couldn\'t read its record of what the boat has reported: disk I/O error'))
    render(<SetupLine enabled canAdmin onOpen={() => {}} />)
    // A blocked step is not announced on the line; the Settings checklist opens it.
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    expect(screen.queryByRole('button', { name: /New on the boat/ })).toBeNull()
  })

  it('lists ignored paths and asks about one again', async () => {
    body = statusWith(gearStep({ ignored: ['electrical.switches.venus-0'] }))
    const dialog = await openDialog()
    // The same kind label and short name as the rows above; the path is the tooltip.
    expect(within(dialog).getByText('venus-0')).toHaveAttribute('title', 'electrical.switches.venus-0')
    expect(within(dialog).queryByText('electrical.switches.venus-0')).toBeNull()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Ask again' }))
    await waitFor(() => expect(sent('DELETE', '/api/setup/new-gear/ignored/electrical.switches.venus-0')).toHaveLength(1))
  })
})

describe('New on the boat in Settings', () => {
  it('shows the blocked reason and opens the same answers', async () => {
    body = statusWith(gearStep({ sources: [] }, 'blocked', 'Helmcentral couldn\'t read its record of what the boat has reported: disk I/O error'))
    render(<SignalKSetupSection />)
    expect(await screen.findByText(/disk I\/O error/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Review' }))
    expect(await screen.findByRole('dialog')).toHaveTextContent('disk I/O error')
  })

  it('opens the answers from the open step', async () => {
    render(<SignalKSetupSection />)
    fireEvent.click(await screen.findByRole('button', { name: 'Review' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByRole('button', { name: 'Ignore' })).toBeEnabled()
  })

  it('keeps a way back to the ignored sources once nothing else is waiting', async () => {
    body = statusWith(gearStep({ sources: [], ignored: ['electrical.switches.venus-0'] }, 'done', 'Nothing new is reporting.'))
    render(<SignalKSetupSection />)
    fireEvent.click(await screen.findByRole('button', { name: 'Review ignored' }))
    expect(await screen.findByRole('button', { name: 'Ask again' })).toBeInTheDocument()
  })
})
