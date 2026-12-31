import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { MaintenanceLogEntryDialog } from '@/components/inventory/maintenance-log-dialogs'
import { InboxView } from '@/components/passages/inbox-view'
import type { MaintenanceLogEntry } from '@/hooks/use-maintenance'
import { ApiError } from '@/lib/api-query'
import type { InboxItem } from '@/lib/inbox-api'
import { invoiceFieldNotes, invoiceStatusLines, invoiceValues, type InvoiceRead } from '@/lib/inbox-invoice'

// Mate reads an Inbox invoice (ADR 0318): the Log a service flow starts a read
// when it opens, the picker's search box takes the equipment name as printed,
// and the form fills in what Mate found without touching what the operator typed.

const env = vi.hoisted(() => ({ items: [] as InboxItem[], mateSorting: true, mateError: null as string | null }))

vi.mock('@/hooks/use-inbox', () => ({
  useInbox: () => ({ items: env.items, mateSorting: env.mateSorting, mateError: env.mateError, loading: false, error: null, refresh: vi.fn() }),
}))
vi.mock('@/hooks/use-vessel-state', () => ({
  useVesselStateSelector: (select: (state: { timeZone: string | null }) => unknown) => select({ timeZone: 'Australia/Brisbane' }),
}))
vi.mock('@/hooks/use-vessel-clock', () => ({ useBoatDayKey: () => '2026-12-12' }))
vi.mock('@/hooks/use-document-folder-tree', () => ({ useDocumentFolderTree: () => ({ folders: [], loading: false }) }))
vi.mock('@/hooks/use-inventory', async (orig) => ({
  ...(await orig<typeof import('@/hooks/use-inventory')>()),
  // Every search lists both items but 'pump', which lists only the bilge pump.
  useEquipment: ({ q }: { q?: string }) => ({ items: [
    { id: 'e1', name: 'Bilge pump', manufacturer: '', model: '', aliases: [], status: 'deployed', zone_name: '' },
    { id: 'e2', name: 'Port engine', manufacturer: 'Yanmar', model: '4JH57', aliases: [], status: 'deployed', zone_name: '' },
  ].filter((i) => q !== 'pump' || i.id === 'e1'), loading: false, error: null, refresh: vi.fn() }),
}))
const maint = vi.hoisted(() => ({ create: vi.fn(), update: vi.fn() }))
vi.mock('@/hooks/use-maintenance', async (orig) => ({
  ...(await orig<typeof import('@/hooks/use-maintenance')>()),
  createMaintenanceLogEntry: maint.create,
  updateMaintenanceLogEntry: maint.update,
}))
const api = vi.hoisted(() => ({ bin: vi.fn(), fileToPassage: vi.fn(), fileToDocuments: vi.fn(), fileToEquipment: vi.fn(), fileToOpenJob: vi.fn(), fileToLogEntry: vi.fn(), suggestedTitles: vi.fn(), readInvoice: vi.fn() }))
vi.mock('@/lib/inbox-api', async (orig) => ({ ...(await orig<typeof import('@/lib/inbox-api')>()), inboxApi: api }))
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), message: vi.fn() } }))

let n = 0
function item(over: Partial<InboxItem> = {}): InboxItem {
  n += 1
  return {
    id: `i${n}`, filename: `IMG_${n}.jpg`, mime: 'image/jpeg', size_bytes: 1, capture_ms: null, bearing_deg: null, fingerprint: '', sharpness: 0,
    created_ms: n, content_url: `/api/inbox/i${n}/content`, thumb_url: `/api/inbox/i${n}/thumb`, group: { kind: 'no_time' }, gps_mismatch: false, ...over,
  }
}
const pdf = (): InboxItem => item({ mime: 'application/pdf', filename: `invoice_${n + 1}.pdf`, thumb_url: undefined })
// Anchored so the Open button under each picture does not match.
const mark = (name: RegExp) => fireEvent.click(screen.getByRole('button', { name: new RegExp(`^${name.source}`) }))
const view = () => render(<InboxView canWrite passages={[]} onOpenUpload={vi.fn()} />)

function entry(over: Partial<MaintenanceLogEntry> = {}): MaintenanceLogEntry {
  return {
    id: 'log-new', equipment_id: 'e2', rule_id: null, performed_at: '2026-12-12', started_at: null, hours: null, kind: 'maintenance',
    description: '', who: '', cost: null, currency: '', created_at: '', updated_at: '', parts: [], photo_ids: [], pdfs: [], ...over,
  }
}

function answer(over: Partial<InvoiceRead> = {}): InvoiceRead {
  return {
    fields: { performed_at: '2026-04-03', who: 'Hamilton Island Marine', cost: 620, currency: 'AUD', description: 'Replaced the raw water impeller' },
    missing: {}, equipment_hint: 'Yanmar 4JH57', equipment_match: null, date_as_printed: '03/04/26', date_basis: 'work',
    invoice_date_replaced: '', several_jobs: false, not_read: [], ...over,
  }
}

function deferred<T>() {
  let resolve!: (v: T) => void
  let reject!: (e: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}

/** Starts a read that stays pending until the test settles it. */
function pendingRead() {
  const d = deferred<InvoiceRead>()
  api.readInvoice.mockReturnValueOnce(d.promise)
  return d
}

const tapLog = () => fireEvent.click(screen.getByRole('button', { name: /Log a service/ }))
const search = () => screen.getByRole('searchbox', { name: 'Search equipment' }) as HTMLInputElement
async function pick(name = /Port engine/) {
  fireEvent.click(screen.getByRole('radio', { name }))
  fireEvent.click(screen.getByRole('button', { name: 'Choose' }))
  expect(await screen.findByText('Add log entry')).toBeInTheDocument()
}
const marks = () => screen.queryAllByText(/^From the invoice/)

beforeEach(() => {
  vi.clearAllMocks()
  Element.prototype.getAnimations = () => []
  n = 0
  env.items = []
  env.mateSorting = true
  env.mateError = null
  window.localStorage.clear()
})

describe('starting the read', () => {
  it('asks Mate when Log a service is tapped, for the marked files with PDFs first', () => {
    env.items = [item(), pdf()]
    pendingRead()
    view()
    mark(/IMG_1\.jpg/)
    mark(/invoice_2\.pdf/)
    tapLog()
    expect(api.readInvoice).toHaveBeenCalledTimes(1)
    expect(api.readInvoice.mock.calls[0][0]).toEqual(['i2', 'i1'])
  })

  it('makes no request and shows no line when Mate is off', async () => {
    env.mateSorting = false
    env.items = [pdf()]
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    expect(screen.queryByText(/Mate is reading/)).not.toBeInTheDocument()
    await pick()
    expect(api.readInvoice).not.toHaveBeenCalled()
    expect(within(screen.getByRole('dialog')).queryByText(/Mate/)).not.toBeInTheDocument()
  })

  it('lets the box decide when Mate\'s settings could not be read', () => {
    env.mateSorting = false
    env.mateError = "Mate's settings couldn't be read"
    env.items = [pdf()]
    pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    expect(api.readInvoice).toHaveBeenCalledTimes(1)
  })
})

describe('the picker', () => {
  it('says Mate is reading, then puts the printed name in the empty search box and marks it as Mate\'s', async () => {
    env.items = [pdf()]
    const d = pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    expect(screen.getByText('Mate is reading the invoice…')).toBeInTheDocument()
    expect(search().value).toBe('')
    await act(async () => { d.resolve(answer()) })
    expect(search().value).toBe('Yanmar 4JH57')
    expect(screen.getByText(/Mate read “Yanmar 4JH57” on the invoice/)).toBeInTheDocument()
    expect(screen.queryByText('Mate is reading the invoice…')).not.toBeInTheDocument()
    // Nothing is chosen for the operator.
    expect(screen.getByRole('button', { name: 'Choose' })).toBeDisabled()
  })

  it('keeps what the operator typed', async () => {
    env.items = [pdf()]
    const d = pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    fireEvent.change(search(), { target: { value: 'bilge' } })
    await act(async () => { d.resolve(answer()) })
    expect(search().value).toBe('bilge')
    expect(screen.queryByText(/Mate read “/)).not.toBeInTheDocument()
  })

  it('keeps an emptied box empty once the operator has been in it', async () => {
    env.items = [pdf()]
    const d = pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    fireEvent.change(search(), { target: { value: 'b' } })
    fireEvent.change(search(), { target: { value: '' } })
    await act(async () => { d.resolve(answer()) })
    expect(search().value).toBe('')
  })

  it('leaves the search box and the pick alone when the hint arrives after the operator has picked', async () => {
    env.items = [pdf()]
    const d = pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    fireEvent.click(screen.getByRole('radio', { name: /Port engine/ }))
    await act(async () => { d.resolve(answer()) })
    expect(search().value).toBe('')
    expect(screen.getByRole('radio', { name: /Port engine/ })).toBeChecked()
    expect(screen.getByRole('button', { name: 'Choose' })).toBeEnabled()
    expect(screen.queryByText(/Mate read “/)).not.toBeInTheDocument()
  })

  it('keeps the hint in the box, and says so, when the operator picks after it arrived', async () => {
    env.items = [pdf()]
    const d = pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    await act(async () => { d.resolve(answer()) })
    // The list follows the hint once the search debounce has passed.
    await act(async () => { await new Promise((r) => setTimeout(r, 300)) })
    fireEvent.click(screen.getByRole('radio', { name: /Port engine/ }))
    expect(search().value).toBe('Yanmar 4JH57')
    expect(screen.getByText(/Mate read “Yanmar 4JH57” on the invoice/)).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: /Port engine/ })).toBeChecked()
  })

  it('drops the hint, and says nothing of it, when the pick comes before the list has followed it', async () => {
    env.items = [pdf()]
    const d = pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    await act(async () => { d.resolve(answer()) })
    fireEvent.click(screen.getByRole('radio', { name: /Port engine/ }))
    expect(search().value).toBe('')
    expect(screen.queryByText(/Mate read “/)).not.toBeInTheDocument()
    expect(screen.getByRole('radio', { name: /Port engine/ })).toBeChecked()
  })

  it('drops the mark when the operator edits the hint', async () => {
    env.items = [pdf()]
    const d = pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    await act(async () => { d.resolve(answer()) })
    fireEvent.change(search(), { target: { value: 'Yanmar' } })
    expect(screen.queryByText(/Mate read “/)).not.toBeInTheDocument()
  })

  it('says why when the read failed, and the search stays usable', async () => {
    env.items = [pdf()]
    const d = pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    await act(async () => { d.reject(new ApiError("Mate didn't answer in time, so the invoice wasn't read", 504)) })
    expect(screen.getByText("Mate didn't answer in time, so the invoice wasn't read")).toBeInTheDocument()
    fireEvent.change(search(), { target: { value: 'bilge' } })
    expect(search().value).toBe('bilge')
  })
})

describe('a serial the box matched', () => {
  const matched = () => answer({ equipment_match: { id: 'e2', name: 'Port engine' } })
  const line = 'The serial number on the invoice matches “Port engine”.'
  const start = () => {
    env.items = [pdf()]
    const d = pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    return d
  }

  it('searches for the item by name, has it picked and says why; the operator still confirms', async () => {
    window.localStorage.setItem('inbox.lastEquipment', 'e1')
    const d = start()
    await act(async () => { d.resolve(matched()) })
    expect(search().value).toBe('Port engine')
    expect(screen.getByRole('radio', { name: /Port engine/ })).toBeChecked()
    expect(screen.getByText(line)).toBeInTheDocument()
    expect(screen.queryByText(/Mate read “/)).not.toBeInTheDocument()
    expect(screen.queryByText('Add log entry')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Choose' }))
    expect(await screen.findByText('Add log entry')).toBeInTheDocument()
  })

  it('is used when the invoice printed no equipment name', async () => {
    const d = start()
    await act(async () => { d.resolve({ ...matched(), equipment_hint: '' }) })
    expect(search().value).toBe('Port engine')
    expect(screen.getByRole('radio', { name: /Port engine/ })).toBeChecked()
  })

  it('gives way to what the operator typed first', async () => {
    const d = start()
    fireEvent.change(search(), { target: { value: 'bilge' } })
    await act(async () => { d.resolve(matched()) })
    expect(search().value).toBe('bilge')
    expect(screen.getByRole('radio', { name: /Port engine/ })).not.toBeChecked()
    expect(screen.queryByText(line)).not.toBeInTheDocument()
  })

  it('keeps the matched item chosen when the search is edited, not the one used last', async () => {
    window.localStorage.setItem('inbox.lastEquipment', 'e1')
    const d = start()
    await act(async () => { d.resolve(matched()) })
    fireEvent.change(search(), { target: { value: 'Port' } })
    expect(screen.getByRole('radio', { name: /Port engine/ })).toBeChecked()
    expect(screen.getByRole('radio', { name: /Bilge pump/ })).not.toBeChecked()
  })

  it('has nothing chosen when the search hides the matched item', async () => {
    window.localStorage.setItem('inbox.lastEquipment', 'e1')
    const d = start()
    await act(async () => { d.resolve(matched()) })
    fireEvent.change(search(), { target: { value: 'pump' } })
    await act(async () => { await new Promise((r) => setTimeout(r, 300)) })
    expect(screen.queryByRole('radio', { name: /Port engine/ })).not.toBeInTheDocument()
    expect(screen.getByRole('radio', { name: /Bilge pump/ })).not.toBeChecked()
    expect(screen.getByRole('button', { name: 'Choose' })).toBeDisabled()
  })

  it('drops the last-used highlight when the match comes after the typing', async () => {
    window.localStorage.setItem('inbox.lastEquipment', 'e1')
    const d = start()
    fireEvent.change(search(), { target: { value: 'b' } })
    expect(screen.getByRole('radio', { name: /Bilge pump/ })).toBeChecked()
    await act(async () => { d.resolve(matched()) })
    expect(screen.getByRole('button', { name: 'Choose' })).toBeDisabled()
  })

  it('gives way to what the operator picked first', async () => {
    const d = start()
    fireEvent.click(screen.getByRole('radio', { name: /Bilge pump/ }))
    await act(async () => { d.resolve(matched()) })
    expect(search().value).toBe('')
    expect(screen.getByRole('radio', { name: /Bilge pump/ })).toBeChecked()
    expect(screen.queryByText(line)).not.toBeInTheDocument()
  })
})

describe('a work date read from the header', () => {
  const read = () => answer({
    fields: { performed_at: '2026-10-08' }, date_as_printed: '08/10/26', date_basis: 'work', invoice_date_replaced: '2026-10-20',
  })

  it('says both the work date and the invoice date beside the date', () => {
    expect(invoiceFieldNotes(read()).performedAt).toBe("Work date 8 Oct 2026, from the invoice's header. The invoice is dated 20 Oct 2026.")
  })

  it('shows that line in the form', async () => {
    env.items = [pdf()]
    const d = pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    await pick()
    await act(async () => { d.resolve(read()) })
    expect(screen.getByLabelText('Date')).toHaveValue('2026-10-08')
    expect(screen.getByText("Work date 8 Oct 2026, from the invoice's header. The invoice is dated 20 Oct 2026.")).toBeInTheDocument()
  })
})

describe('the form', () => {
  it('opens at once with a reading line and a live Save', async () => {
    env.items = [pdf()]
    pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    await pick()
    expect(screen.getByText('Mate is reading the invoice…')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
  })

  it('fills the blank fields when Mate answers, and marks each as from the invoice', async () => {
    env.items = [pdf()]
    const d = pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    await pick()
    await act(async () => { d.resolve(answer()) })
    expect(screen.getByLabelText('Date')).toHaveValue('2026-04-03')
    expect(screen.getByLabelText('Who')).toHaveValue('Hamilton Island Marine')
    expect(screen.getByLabelText('Cost')).toHaveValue(620)
    expect(screen.getByLabelText('Currency')).toHaveValue('AUD')
    expect(screen.getByLabelText('Description')).toHaveValue('Replaced the raw water impeller')
    expect(marks()).toHaveLength(5)
    expect(screen.getByText('From the invoice. Printed 03/04/26')).toBeInTheDocument()
    expect(screen.getByText('Mate filled in the date, who, the cost, the currency and the description from the invoice.')).toBeInTheDocument()
    expect(screen.getByRole('combobox', { name: 'Kind' })).toHaveTextContent('Maintenance')
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
  })

  it('leaves what the operator typed alone and says so', async () => {
    env.items = [pdf()]
    const d = pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    await pick()
    fireEvent.change(screen.getByLabelText('Description'), { target: { value: 'My own words' } })
    await act(async () => { d.resolve(answer()) })
    expect(screen.getByLabelText('Description')).toHaveValue('My own words')
    expect(screen.getByLabelText('Who')).toHaveValue('Hamilton Island Marine')
    expect(marks()).toHaveLength(4)
    expect(screen.getByText(/You had already filled in the description, so it stayed/)).toBeInTheDocument()
  })

  it('does not fill a field the operator cleared', async () => {
    env.items = [pdf()]
    const d = pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    await pick()
    fireEvent.change(screen.getByLabelText('Who'), { target: { value: 'x' } })
    fireEvent.change(screen.getByLabelText('Who'), { target: { value: '' } })
    await act(async () => { d.resolve(answer()) })
    expect(screen.getByLabelText('Who')).toHaveValue('')
  })

  it('clears a mark when the operator edits that field', async () => {
    env.items = [pdf()]
    const d = pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    await pick()
    await act(async () => { d.resolve(answer()) })
    fireEvent.change(screen.getByLabelText('Cost'), { target: { value: '650' } })
    expect(marks()).toHaveLength(4)
    fireEvent.change(screen.getByLabelText('Date'), { target: { value: '2026-04-04' } })
    expect(marks()).toHaveLength(3)
    expect(screen.queryByText(/Printed 03\/04\/26/)).not.toBeInTheDocument()
  })

  it('saves the values it filled, as the operator would any others', async () => {
    env.items = [pdf()]
    const d = pendingRead()
    maint.create.mockResolvedValue(entry())
    api.fileToLogEntry.mockResolvedValue([{ id: 'i1', ok: true, document_id: 'd1' }])
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    await pick()
    await act(async () => { d.resolve(answer()) })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(maint.create).toHaveBeenCalled())
    expect(maint.create.mock.calls[0][0]).toMatchObject({ performed_at: '2026-04-03', who: 'Hamilton Island Marine', cost: 620, currency: 'AUD', description: 'Replaced the raw water impeller', kind: 'maintenance' })
  })

  it('says what it could not find, and says the cost is the whole invoice for several jobs', async () => {
    env.items = [pdf()]
    const d = pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    await pick()
    await act(async () => {
      d.resolve(answer({ fields: { who: 'Yard', description: 'Impeller; fuel filters' }, several_jobs: true, missing: { cost: 'no total' } }))
    })
    expect(screen.getByText(/Mate filled in who and the description from the invoice\. It didn't find the date or the currency\. The cost: no total\./)).toBeInTheDocument()
    expect(screen.getByText('The invoice lists several jobs, so the cost is for the whole invoice.')).toBeInTheDocument()
  })

  it('shows the failure in words and leaves the form empty and usable', async () => {
    env.items = [pdf()]
    const d = pendingRead()
    maint.create.mockResolvedValue(entry())
    api.fileToLogEntry.mockResolvedValue([{ id: 'i1', ok: true, document_id: 'd1' }])
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    await pick()
    await act(async () => { d.reject(new ApiError("Mate couldn't reach the model, so the invoice wasn't read.", 502)) })
    expect(screen.getByText("Mate couldn't reach the model, so the invoice wasn't read.")).toBeInTheDocument()
    expect(screen.getByLabelText('Who')).toHaveValue('')
    expect(marks()).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(maint.create).toHaveBeenCalled())
  })

  it('says so in its own words when the request never reached the box, not the browser\'s', async () => {
    env.items = [pdf()]
    const d = pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    await pick()
    await act(async () => { d.reject(new TypeError('Failed to fetch')) })
    expect(screen.getByText("Helmcentral couldn't ask Mate to read the invoice, so it wasn't read.")).toBeInTheDocument()
    expect(screen.queryByText(/Failed to fetch/)).not.toBeInTheDocument()
  })

  it('says plainly why a photo was not read', async () => {
    env.items = [item()]
    const d = pendingRead()
    view()
    mark(/IMG_1\.jpg/)
    tapLog()
    await pick()
    const reason = 'IMG_1.jpg is a photo. Mate reads only invoices saved as a PDF with text, so it wasn\'t sent.'
    await act(async () => { d.resolve(answer({ fields: {}, equipment_hint: '', not_read: [{ id: 'i1', name: 'IMG_1.jpg', reason }] })) })
    expect(screen.getByText(reason)).toBeInTheDocument()
    expect(screen.queryByText('Mate found nothing to fill in.')).not.toBeInTheDocument()
    expect(marks()).toHaveLength(0)
  })

  it('uses the box\'s own words when Mate found nothing', async () => {
    env.items = [pdf()]
    const d = pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    await pick()
    await act(async () => { d.resolve(answer({ fields: {}, equipment_hint: '', message: 'Mate found nothing to fill in.' })) })
    expect(screen.getByText('Mate found nothing to fill in.')).toBeInTheDocument()
  })
})

describe('stopping the read', () => {
  const signalOf = (call = 0) => api.readInvoice.mock.calls[call][1] as AbortSignal

  it('aborts when the picker is cancelled', () => {
    env.items = [pdf()]
    pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    expect(signalOf().aborted).toBe(false)
    fireEvent.click(screen.getByRole('button', { name: 'Close' }))
    expect(signalOf().aborted).toBe(true)
  })

  it('aborts when the form is cancelled', async () => {
    env.items = [pdf()]
    pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    await pick()
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(signalOf().aborted).toBe(true)
  })

  it('aborts when Save is pressed', async () => {
    env.items = [pdf()]
    pendingRead()
    maint.create.mockResolvedValue(entry())
    api.fileToLogEntry.mockResolvedValue([{ id: 'i1', ok: true, document_id: 'd1' }])
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    await pick()
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(maint.create).toHaveBeenCalled())
    expect(signalOf().aborted).toBe(true)
  })

  it('aborts when the Inbox goes away', () => {
    env.items = [pdf()]
    pendingRead()
    const { unmount } = view()
    mark(/invoice_1\.pdf/)
    tapLog()
    unmount()
    expect(signalOf().aborted).toBe(true)
  })

  it('ignores a late answer from a read that was stopped', async () => {
    env.items = [pdf()]
    const first = pendingRead()
    const second = pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    fireEvent.click(screen.getByRole('button', { name: 'Close' }))
    tapLog()
    await pick()
    await act(async () => { first.resolve(answer({ fields: { who: 'The wrong yard' } })) })
    expect(screen.getByLabelText('Who')).toHaveValue('')
    expect(screen.getByText('Mate is reading the invoice…')).toBeInTheDocument()
    await act(async () => { second.resolve(answer({ fields: { who: 'The right yard' } })) })
    expect(screen.getByLabelText('Who')).toHaveValue('The right yard')
  })

  it('does not report a stopped read as a failure', async () => {
    env.items = [pdf()]
    const d = pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    fireEvent.click(screen.getByRole('button', { name: 'Close' }))
    await act(async () => { d.reject(new DOMException('aborted', 'AbortError')) })
    expect(screen.queryByText(/aborted/)).not.toBeInTheDocument()
  })
})

describe('where no read is made', () => {
  it('does not read again when the form reopens an entry that was saved but not filed', async () => {
    env.items = [pdf()]
    pendingRead()
    maint.create.mockResolvedValue(entry())
    api.fileToLogEntry.mockResolvedValueOnce([{ id: 'i1', ok: false, error: 'the disk is full' }])
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    await pick()
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('the disk is full')
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByText('Add log entry')).not.toBeInTheDocument())
    tapLog()
    expect(api.readInvoice).toHaveBeenCalledTimes(1)
    expect(screen.queryByText('Mate is reading the invoice…')).not.toBeInTheDocument()
  })

  async function leaveASavedEntryUnfiled() {
    env.items = [pdf()]
    pendingRead()
    maint.create.mockResolvedValue(entry())
    api.fileToLogEntry.mockResolvedValueOnce([{ id: 'i1', ok: false, error: 'the disk is full' }])
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    await pick()
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('the disk is full')
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByText('Add log entry')).not.toBeInTheDocument())
    tapLog()
  }

  it('reads when a different item is picked while an unfiled entry waits, since a fresh entry starts', async () => {
    await leaveASavedEntryUnfiled()
    expect(api.readInvoice).toHaveBeenCalledTimes(1)
    pendingRead()
    await pick(/Bilge pump/)
    expect(api.readInvoice).toHaveBeenCalledTimes(2)
    expect(screen.getByText('Mate is reading the invoice…')).toBeInTheDocument()
  })

  it('does not read when the same item is picked again and the saved entry reopens', async () => {
    await leaveASavedEntryUnfiled()
    fireEvent.click(screen.getByRole('radio', { name: /Port engine/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Choose' }))
    expect(await screen.findByText('Edit log entry')).toBeInTheDocument()
    expect(api.readInvoice).toHaveBeenCalledTimes(1)
    expect(screen.queryByText('Mate is reading the invoice…')).not.toBeInTheDocument()
  })

  it('shows nothing about Mate on the form the equipment page opens', () => {
    render(<MaintenanceLogEntryDialog entry={undefined} equipmentId="e1" open onCancel={vi.fn()} onSave={vi.fn()} />)
    expect(screen.queryByText(/Mate/)).not.toBeInTheDocument()
    expect(api.readInvoice).not.toHaveBeenCalled()
  })
})

describe('the words made from an answer', () => {
  it('turns the answer into form values and a note for the date', () => {
    const read = answer({ date_basis: 'invoice', fields: { performed_at: '2026-04-03', cost: 12.5 } })
    expect(invoiceValues(read)).toEqual({ performedAt: '2026-04-03', cost: '12.5' })
    expect(invoiceFieldNotes(read).performedAt).toBe('From the invoice. Printed 03/04/26 (the invoice date)')
    expect(invoiceFieldNotes(read).who).toBe('From the invoice')
  })

  it('says nothing was found in the box\'s words, and the reasons when files were not read', () => {
    const none = { filled: [], kept: [] }
    expect(invoiceStatusLines(answer({ fields: {}, equipment_hint: '', message: 'Mate found nothing to fill in.' }), none)).toEqual(['Mate found nothing to fill in.'])
    const reason = 'x.jpg is a photo, so it wasn\'t sent.'
    expect(invoiceStatusLines(answer({ fields: {}, not_read: [{ id: 'a', name: 'x.jpg', reason }] }), none)).toEqual([reason])
  })

  it('gives the reason for a field the box dropped instead of saying it was not found', () => {
    const read = answer({
      fields: { who: 'Yard' },
      missing: { performed_at: 'the date Mate read is in the future', currency: 'the invoice shows only a $, so the currency was left blank' },
    })
    const first = invoiceStatusLines(read, { filled: ['who'], kept: [] })[0]
    expect(first).toContain('The date Mate read is in the future.')
    expect(first).toContain('The invoice shows only a $, so the currency was left blank.')
    expect(first).toContain("It didn't find the cost or the description.")
    expect(first).not.toContain("didn't find the date")
    expect(first).not.toContain("didn't find the cost, the currency")
  })

  it('gives the reason when nothing was found, after the box\'s own message', () => {
    const read = answer({ fields: {}, message: 'Mate found nothing to fill in.', missing: { cost: 'no total on the page' } })
    const lines = invoiceStatusLines(read, { filled: [], kept: [] })
    expect(lines[0]).toBe('Mate found nothing to fill in.')
    expect(lines.join(' ')).toContain('no total on the page')
  })

  it('shows the box\'s nothing-to-fill-in message when only the equipment hint was found', () => {
    const read = answer({ fields: {}, equipment_hint: 'Yanmar 4JH57', message: 'Mate found nothing to fill in.' })
    expect(invoiceStatusLines(read, { filled: [], kept: [] })).toEqual(['Mate found nothing to fill in.'])
  })

  it('ends a reason with one full stop, whether or not the box wrote one', () => {
    const none = { filled: [], kept: [] }
    for (const reason of ['no total on the page', 'no total on the page.', 'no total on the page..']) {
      const lines = invoiceStatusLines(answer({ fields: { who: 'Yard' }, missing: { cost: reason } }), none)
      expect(lines[0]).toContain('The cost: no total on the page.')
      expect(lines[0]).not.toContain('..')
    }
    const named = invoiceStatusLines(answer({ fields: { who: 'Yard' }, missing: { cost: "the cost wasn't a plain number." } }), none)
    expect(named[0]).toContain("The cost wasn't a plain number.")
    expect(named[0]).not.toContain('..')
  })

  it('shows two identical lines once, with no duplicate key warning', async () => {
    const error = vi.spyOn(console, 'error').mockImplementation(() => {})
    const reason = 'invoice.pdf is long, so Mate only read the first part of it.'
    env.items = [pdf()]
    const d = pendingRead()
    view()
    mark(/invoice_1\.pdf/)
    tapLog()
    await act(async () => { d.resolve(answer({ fields: {}, equipment_hint: '', not_read: [{ id: 'a', name: 'invoice.pdf', reason }, { id: 'b', name: 'invoice.pdf', reason }] })) })
    await pick()
    expect(screen.getAllByText(reason)).toHaveLength(1)
    expect(error.mock.calls.flat().join(' ')).not.toMatch(/same key/)
    error.mockRestore()
  })

  it('lists fields the way a person would, with no comma before the and', () => {
    const read = answer({ fields: { who: 'Yard' } })
    expect(invoiceStatusLines(read, { filled: ['who'], kept: [] })[0]).toBe("Mate filled in who from the invoice. It didn't find the date, the cost, the currency or the description.")
  })
})
