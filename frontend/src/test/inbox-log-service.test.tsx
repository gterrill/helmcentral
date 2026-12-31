import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { toast } from 'sonner'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { MaintenanceLogEntryDialog } from '@/components/inventory/maintenance-log-dialogs'
import { InboxView } from '@/components/passages/inbox-view'
import type { MaintenanceLogEntry } from '@/hooks/use-maintenance'
import { isLogAttachmentItem, type InboxItem } from '@/lib/inbox-api'

// Logging a service from an Inbox invoice (ADR 0316): the Add log entry form
// opens on a picked item, and the marked files go onto the entry once it is saved.

const env = vi.hoisted(() => ({ items: [] as InboxItem[] }))

vi.mock('@/hooks/use-inbox', () => ({
  useInbox: () => ({ items: env.items, loading: false, error: null, refresh: vi.fn() }),
}))
vi.mock('@/hooks/use-vessel-state', () => ({
  useVesselStateSelector: (select: (state: { timeZone: string | null }) => unknown) => select({ timeZone: 'Australia/Brisbane' }),
}))
vi.mock('@/hooks/use-vessel-clock', () => ({ useBoatDayKey: () => '2026-12-12' }))
vi.mock('@/hooks/use-document-folder-tree', () => ({ useDocumentFolderTree: () => ({ folders: [], loading: false }) }))
vi.mock('@/hooks/use-inventory', async (orig) => ({
  ...(await orig<typeof import('@/hooks/use-inventory')>()),
  useEquipment: () => ({ items: [
    { id: 'e1', name: 'Bilge pump', manufacturer: '', model: '', aliases: [], status: 'deployed', zone_name: '' },
    { id: 'e2', name: 'Anchor winch', manufacturer: '', model: '', aliases: [], status: 'deployed', zone_name: '' },
  ], loading: false, error: null, refresh: vi.fn() }),
}))
const maint = vi.hoisted(() => ({ create: vi.fn(), update: vi.fn() }))
vi.mock('@/hooks/use-maintenance', async (orig) => ({
  ...(await orig<typeof import('@/hooks/use-maintenance')>()),
  createMaintenanceLogEntry: maint.create,
  updateMaintenanceLogEntry: maint.update,
}))
const api = vi.hoisted(() => ({ bin: vi.fn(), fileToPassage: vi.fn(), fileToDocuments: vi.fn(), fileToEquipment: vi.fn(), fileToOpenJob: vi.fn(), fileToLogEntry: vi.fn(), suggestedTitles: vi.fn() }))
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
const gif = (): InboxItem => item({ mime: 'image/gif', filename: `anim_${n + 1}.gif` })
// Anchored so the Open button under each picture does not match.
const mark = (name: RegExp) => fireEvent.click(screen.getByRole('button', { name: new RegExp(`^${name.source}`) }))
const view = () => render(<InboxView canWrite passages={[]} onOpenUpload={vi.fn()} />)
const logButton = () => screen.getByRole('button', { name: /Log a service/ })

function entry(over: Partial<MaintenanceLogEntry> = {}): MaintenanceLogEntry {
  return {
    id: 'log-new', equipment_id: 'e1', rule_id: null, performed_at: '2026-12-12', started_at: null, hours: null, kind: 'maintenance',
    description: '', who: '', cost: null, currency: '', created_at: '', updated_at: '', parts: [], photo_ids: [], pdfs: [], ...over,
  }
}

async function pickEquipment(name: RegExp = /Bilge pump/, title = 'Add log entry') {
  fireEvent.click(logButton())
  expect(screen.getByText('Log a service on equipment')).toBeInTheDocument()
  fireEvent.click(screen.getByRole('radio', { name }))
  fireEvent.click(screen.getByRole('button', { name: 'Choose' }))
  expect(await screen.findByText(title)).toBeInTheDocument()
}

beforeEach(() => {
  vi.clearAllMocks()
  n = 0
  env.items = []
  window.localStorage.clear()
})

describe('isLogAttachmentItem', () => {
  it('takes JPEG, PNG and PDF, as the box does', () => {
    expect(isLogAttachmentItem({ mime: 'image/jpeg' })).toBe(true)
    expect(isLogAttachmentItem({ mime: 'image/png' })).toBe(true)
    expect(isLogAttachmentItem({ mime: 'application/pdf' })).toBe(true)
    expect(isLogAttachmentItem({ mime: 'image/gif' })).toBe(false)
    expect(isLogAttachmentItem({ mime: 'image/webp' })).toBe(false)
  })
})

describe('Log a service button', () => {
  it('is off with nothing marked or only files the entry cannot take, and says why', () => {
    env.items = [pdf(), gif()]
    view()
    expect(logButton()).toBeDisabled()
    expect(logButton()).toHaveAttribute('title', 'Mark an invoice first')
    mark(/anim_2\.gif/)
    expect(logButton()).toBeDisabled()
    expect(logButton()).toHaveAttribute('title', 'Only JPEG or PNG photos or a PDF can go on a log entry')
    mark(/invoice_1\.pdf/)
    expect(logButton()).toBeEnabled()
  })
})

describe('Log a service flow', () => {
  it('opens the form on the picked item as a Maintenance entry, with the other kinds selectable', async () => {
    env.items = [pdf()]
    view()
    mark(/invoice_1\.pdf/)
    await pickEquipment()
    expect(screen.getByRole('combobox', { name: 'Kind' })).toHaveTextContent('Maintenance')
    expect(screen.getByText(/Invoice: invoice_1\.pdf, added when you save/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('combobox', { name: 'Kind' }))
    expect(await screen.findByRole('option', { name: 'Repair' })).toBeInTheDocument()
    expect(screen.getByRole('option', { name: 'Improvement' })).toBeInTheDocument()
  })

  it('sends nothing when the form is cancelled, and leaves the files marked', async () => {
    env.items = [pdf()]
    view()
    mark(/invoice_1\.pdf/)
    await pickEquipment()
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(maint.create).not.toHaveBeenCalled()
    expect(api.fileToLogEntry).not.toHaveBeenCalled()
    expect(screen.getByRole('status')).toHaveTextContent('1 marked')
  })

  it('creates the entry, then files the marked files onto its id', async () => {
    env.items = [pdf(), item(), gif()]
    maint.create.mockResolvedValue(entry())
    api.fileToLogEntry.mockResolvedValue([{ id: 'i1', ok: true, document_id: 'd1' }, { id: 'i2', ok: true, document_id: 'd2' }])
    view()
    mark(/invoice_1\.pdf/)
    mark(/IMG_2\.jpg/)
    mark(/anim_3\.gif/)
    await pickEquipment()
    expect(screen.getByText(/2 files, added when you save/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.fileToLogEntry).toHaveBeenCalledWith('log-new', [{ id: 'i1' }, { id: 'i2' }]))
    expect(maint.create).toHaveBeenCalledTimes(1)
    expect(maint.create.mock.calls[0][0]).toMatchObject({ equipment_id: 'e1', kind: 'maintenance', performed_at: '2026-12-12' })
    expect(maint.create.mock.invocationCallOrder[0]).toBeLessThan(api.fileToLogEntry.mock.invocationCallOrder[0])
    await waitFor(() => expect(toast.success).toHaveBeenCalled())
    expect(window.localStorage.getItem('inbox.lastEquipment')).toBe('e1')
    expect(toast.message).toHaveBeenCalledWith('1 file stayed in the Inbox', expect.anything())
  })

  it('keeps the entry and files only what is left when Save is pressed again', async () => {
    env.items = [pdf()]
    maint.create.mockResolvedValue(entry())
    maint.update.mockResolvedValue(entry())
    api.fileToLogEntry.mockResolvedValueOnce([{ id: 'i1', ok: false, error: 'the disk is full' }])
    api.fileToLogEntry.mockResolvedValueOnce([{ id: 'i1', ok: true, document_id: 'd1' }])
    view()
    mark(/invoice_1\.pdf/)
    await pickEquipment()
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByRole('alert')).toHaveTextContent("The entry was saved, but Invoice: invoice_1.pdf couldn't be added: the disk is full")
    expect(screen.getByText('Add log entry')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.fileToLogEntry).toHaveBeenCalledTimes(2))
    expect(api.fileToLogEntry).toHaveBeenLastCalledWith('log-new', [{ id: 'i1' }])
    expect(maint.create).toHaveBeenCalledTimes(1)
    expect(maint.update).toHaveBeenCalledWith('log-new', expect.anything())
    await waitFor(() => expect(screen.queryByText('Add log entry')).not.toBeInTheDocument())
  })

  it('labels one photo as a photo, one PDF as an invoice and several as files', async () => {
    env.items = [item()]
    view()
    mark(/IMG_1\.jpg/)
    await pickEquipment()
    expect(screen.getByText(/Photo: IMG_1\.jpg, added when you save/)).toBeInTheDocument()
  })

  it('reopens the saved entry for editing when the same item is picked after a failed attach, and makes no second entry', async () => {
    env.items = [pdf()]
    maint.create.mockResolvedValue(entry({ description: 'Replaced the impeller' }))
    maint.update.mockResolvedValue(entry({ description: 'Replaced the impeller' }))
    api.fileToLogEntry.mockResolvedValueOnce([{ id: 'i1', ok: false, error: 'the disk is full' }])
    api.fileToLogEntry.mockResolvedValueOnce([{ id: 'i1', ok: true, document_id: 'd1' }])
    view()
    mark(/invoice_1\.pdf/)
    await pickEquipment()
    fireEvent.change(screen.getByLabelText('Description'), { target: { value: 'Replaced the impeller' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('the disk is full')
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByText('Add log entry')).not.toBeInTheDocument())

    await pickEquipment(/Bilge pump/, 'Edit log entry')
    expect(screen.getByLabelText('Description')).toHaveValue('Replaced the impeller')
    expect(screen.getByText(/The entry is saved\. Invoice: invoice_1\.pdf not added yet: Save tries again/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.fileToLogEntry).toHaveBeenCalledTimes(2))
    expect(api.fileToLogEntry).toHaveBeenLastCalledWith('log-new', [{ id: 'i1' }])
    expect(maint.create).toHaveBeenCalledTimes(1)
    expect(maint.update).toHaveBeenCalledWith('log-new', expect.anything())
    await waitFor(() => expect(screen.queryByText('Edit log entry')).not.toBeInTheDocument())
  })

  it('starts a fresh entry when a different item is picked after a failed attach', async () => {
    env.items = [pdf()]
    maint.create.mockResolvedValue(entry())
    api.fileToLogEntry.mockResolvedValueOnce([{ id: 'i1', ok: false, error: 'the disk is full' }])
    api.fileToLogEntry.mockResolvedValueOnce([{ id: 'i1', ok: true, document_id: 'd1' }])
    view()
    mark(/invoice_1\.pdf/)
    await pickEquipment()
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByRole('alert')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByText('Add log entry')).not.toBeInTheDocument())

    await pickEquipment(/Anchor winch/)
    expect(screen.queryByText('Edit log entry')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.fileToLogEntry).toHaveBeenCalledTimes(2))
    expect(maint.create).toHaveBeenCalledTimes(2)
    expect(maint.create.mock.calls[1][0]).toMatchObject({ equipment_id: 'e2' })
  })
})

describe('MaintenanceLogEntryDialog files', () => {
  it('heads the strip Photos and files', () => {
    render(<MaintenanceLogEntryDialog entry={entry()} equipmentId="e1" open onCancel={vi.fn()} onSave={vi.fn()} />)
    expect(screen.getByText('Photos and files')).toBeInTheDocument()
  })

  it('draws a PDF as a linked tile with no picture and no Make cover', () => {
    const e = entry({ photo_ids: ['p1'], pdfs: [{ id: 'd9', name: 'invoice.pdf' }] })
    const { container } = render(<MaintenanceLogEntryDialog entry={e} equipmentId="e1" open onCancel={vi.fn()} onSave={vi.fn()} />)
    const link = screen.getByRole('link', { name: /invoice\.pdf/ })
    expect(link.getAttribute('href')).toContain('d9')
    // The one photo has a picture; the PDF does not.
    expect(container.ownerDocument.querySelectorAll('img')).toHaveLength(1)
    expect(screen.queryByText('Make cover')).not.toBeInTheDocument()
  })

  it('takes a PDF from the file picker as well as photos', () => {
    render(<MaintenanceLogEntryDialog entry={entry()} equipmentId="e1" open onCancel={vi.fn()} onSave={vi.fn()} />)
    expect(screen.getByLabelText('Add from library')).toHaveAttribute('accept', 'image/*,application/pdf')
  })

  it('still opens as a Repair where nothing says otherwise', () => {
    render(<MaintenanceLogEntryDialog entry={undefined} equipmentId="e1" open onCancel={vi.fn()} onSave={vi.fn()} />)
    expect(screen.getByRole('combobox', { name: 'Kind' })).toHaveTextContent('Repair')
  })
})
