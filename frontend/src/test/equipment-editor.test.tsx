import { useState } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { EquipmentEditor } from '@/components/inventory/equipment-editor'
import type { EquipmentItem, EquipmentDocument, InventoryZone } from '@/hooks/use-inventory'
import { ITEM_RULE_PROVENANCE } from './maintenance-fixtures'
import { downscaleAll, downscaleImage } from '@/lib/image-downscale'
import { downloadDocument } from '@/lib/document-download'
import type { EquipmentDependants } from '@/lib/equipment-dependants'
import { testRouter } from './helpers/router'
import { invalidateQueries, setQueryData } from '@/lib/api-query'
import { toast } from 'sonner'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

// ADR 0127: the photo row runs every picked file through downscaleImage
// before it ever reaches the network (canvas/createImageBitmap aren't
// implemented by jsdom - image-downscale.test.ts covers that function's
// OWN logic against mocked browser APIs; this file only needs it to be a
// harmless pass-through so the rest of the upload flow can be exercised).
vi.mock('@/lib/image-downscale', () => ({
  downscaleImage: vi.fn(async (file: Blob) => file),
  downscaleAll: vi.fn(async (files: File[]) => files.map((file) => ({ file, result: { ok: true, blob: file } }))),
  photoFilename: (original: string) => `${original.replace(/\.[^.]+$/, '').trim() || 'photo'}.jpg`,
}))

// A minimal stand-in for the real picker (its own search flow is a separate
// small fetch, covered by document-link-picker's own tests) - just enough
// to drive `onPick` with a fixed result so this file's own save-error test
// can pin what happens when the server refuses that pick.
// The viewer drawer has its own tests (documents-panel's viewer); here only
// which document the editor asks it to open matters.
// viewerPatchNote is the patchNote the editor hands the viewer, so a test can
// save through it the way the viewer would.
let viewerPatchNote: ((id: string, patch: { title?: string; body?: string }) => Promise<unknown>) | null = null
vi.mock('@/components/documents/document-viewer-sheet', () => ({
  DocumentViewerSheet: ({ documentId, patchNote }: { documentId: string | null; patchNote: typeof viewerPatchNote }) => {
    viewerPatchNote = patchNote
    return documentId ? <div data-testid="viewer-stub">viewing {documentId}</div> : null
  },
}))
vi.mock('@/lib/document-download', () => ({
  documentContentUrl: (id: string) => `/api/documents/${id}/content`,
  downloadDocument: vi.fn(async () => {}),
}))

async function removeFromItem(title: string) {
  fireEvent.click(screen.getByRole('button', { name: `Actions for ${title}` }))
  fireEvent.click(await screen.findByRole('menuitem', { name: 'Remove from item' }))
}

vi.mock('@/components/inventory/document-link-picker', () => ({
  DocumentLinkPicker: ({ open, onPick }: { open: boolean; onPick: (doc: { document_id: string; title: string; filename: string; kind: string; mime: string; created_at: string }) => void }) => (
    open
      ? (
          <>
            <button type="button" onClick={() => onPick({ document_id: 'picked-doc', title: '', filename: 'engine.jpg', kind: 'file', mime: 'image/jpeg', created_at: '2026-02-03T10:00:00Z' })}>
              Pick document
            </button>
            <button type="button" onClick={() => onPick({ document_id: 'picked-note', title: 'Service notes', filename: 'service-notes.md', kind: 'note', mime: 'text/markdown', created_at: '2026-02-04T10:00:00Z' })}>
              Pick note
            </button>
          </>
        )
      : null
  ),
}))

function makeItem(overrides: Partial<EquipmentItem> = {}): EquipmentItem {
  return {
    id: 'eq-1',
    name: 'Generator',
    category: 'mechanical',
    system: 'electrical',
    manufacturer: 'Onan',
    model: '13.5 kW',
    serial: '',
    quantity: 1,
    part_number: '',
    required_quantity: null,
    status: 'deployed',
    zone_id: null,
    bin_id: null,
    zone_name: '',
    bin_code: '',
    location_detail: '',
    install_date: '',
    sources: {}, capacity_ah: 0, cells: 0, warn_voltage: 0, high_voltage: 0, tank_warn_percent: 0, tank_alarm_percent: 0, tank_alarms_off: false, hour_meter_source: '',
    profile_id: '', kind: 'other', part_of: null,
    aliases: [],
    verified_aboard: false,
    notes: '',
    link_count: 0,
    created_at: '',
    updated_at: '',
    photo_ids: [],
    exclusive_photo_ids: [],
    ...overrides,
  }
}

const zones: InventoryZone[] = [
  {
    id: 'z1', name: 'Engine room (stbd)', sort_index: 0,
    bins: [{ id: 'b1', zone_id: 'z1', code: 'ER-01', name: '', sort_index: 0 }],
  },
  {
    id: 'z2', name: 'Lazarette', sort_index: 1,
    bins: [{ id: 'b2', zone_id: 'z2', code: 'LAZ-01', name: '', sort_index: 0 }],
  },
]

const profiles = [
  {
    schema_version: 1, kind: 'generator', id: 'cummins-onan-13-5kw-60hz', name: 'Onan 13.5kW',
    manufacturer: 'Onan', model: '13.5 kW MDKD', gauges: [],
  },
  { schema_version: 1, kind: 'generator', id: 'old-profile', name: 'Old generator', gauges: [] },
  { schema_version: 1, kind: 'engine', id: 'yanmar-4jh', name: 'Yanmar 4JH', gauges: [] },
  { schema_version: 1, kind: 'engine', id: 'generic.engine', name: 'Engine' },
  { schema_version: 1, kind: 'generator', id: 'generic.generator', name: 'Generator' },
  { schema_version: 1, kind: 'battery', id: 'generic.battery', name: 'Battery' },
  { schema_version: 1, kind: 'other', id: 'generic.other', name: 'Other' },
  { schema_version: 1, kind: 'pump', id: 'generic.pump', name: 'Pump' },
]

const KIND_LABELS: Record<string, string> = {
  engine: 'Engine', alternator: 'Alternator', generator: 'Generator', battery: 'Battery', heater: 'Heater', tank: 'Tank',
  solar_charger: 'Solar charger', charger: 'Charger', inverter: 'Inverter', circuit: 'Circuit', pump: 'Pump', vessel: 'Vessel', other: 'Other',
}
const kindsBody = Object.entries(KIND_LABELS).map(([kind, label]) => ({
  kind, label, generic_profile_id: `generic.${kind}`, reserved: kind === 'vessel',
}))

// What the boat reports: a generator and an engine the item can own, a
// battery owned by another item, and a battery bank source.
const discoveryBody = {
  connected: true,
  groups: [
    { kind: 'engine', mappable: true, rows: [
      { source: 'propulsion.port', instance: 'port', bus_name: '', charger_input: false, charger_input_mark: 'none', can_mark: false, reporting: true, metrics: [{ label: 'RPM', text: '1800 rpm' }], item: null },
    ] },
    { kind: 'battery', mappable: true, rows: [
      { source: 'electrical.batteries.0', instance: '0', bus_name: '', charger_input: false, charger_input_mark: 'none', can_mark: false, reporting: true, metrics: [{ label: 'Voltage', text: '27.20 V' }], item: null },
      { source: 'electrical.batteries.512', instance: '512', bus_name: '', charger_input: false, charger_input_mark: 'none', can_mark: false, reporting: true, metrics: [{ label: 'Voltage', text: '13.10 V' }], item: { id: 'eq-9', name: 'Lithium bank' } },
    ] },
    { kind: 'generator', mappable: true, rows: [
      { source: 'electrical.generator.0', instance: '0', bus_name: '', charger_input: false, charger_input_mark: 'none', can_mark: false, reporting: true, metrics: [{ label: 'State', text: 'stopped' }], item: null },
      { source: 'electrical.generator.7', instance: '7', bus_name: '', charger_input: false, charger_input_mark: 'none', can_mark: false, reporting: false, metrics: [], item: { id: 'eq-1', name: 'Generator' } },
    ] },
  ],
  detectors: {},
}

let currentItem: EquipmentItem
/** What the Equipment index's list answers, for the arrows. */
let listItems: EquipmentItem[]
/** What GET .../dependants answers: by default nothing uses the item. */
const NO_DEPENDANTS: EquipmentDependants = { item_id: 'eq-1', tiles: [], roles: [], alarm_rules: [], features: [], parts: [] }
let dependantsBody: EquipmentDependants
let currentDocuments: EquipmentDocument[]
// When set, every item GET fails with this server message.
let failItemGetsWith: string | null
let uploadedPhotoOrder: string[]
let failingPhotoUploadNames: Set<string>
/** Whether the last DELETE /api/inventory/equipment/eq-1 carried
 * ?delete_photos=true - the delete-checkbox tests' own assertion. */
let deletedWithPhotos: boolean
const fetchMock = vi.fn()
/** What GET .../maintenance/profile-change-preview answers (ADR 0148). */
let profilePreviewBody: { kept: unknown[]; leaving: unknown[]; new: unknown[] }

// Mirrors backend/inventory_store.go's normalizeAliases: trim every alias,
// drop blanks, dedupe case-insensitively (folding only the comparison key,
// keeping first-seen casing) - see that function's own comment.
function normalizeAliasesLikeServer(aliases: string[]): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const alias of aliases) {
    const trimmed = alias.trim()
    if (trimmed === '') continue
    const key = trimmed.toLowerCase()
    if (seen.has(key)) continue
    seen.add(key)
    out.push(trimmed)
  }
  return out
}

function stubFetch() {
  fetchMock.mockImplementation((url: string, init?: RequestInit) => {
    const u = String(url)
    const method = init?.method ?? 'GET'

    if (u.match(/\/api\/inventory\/equipment(\?|$)/) && method === 'GET') {
      return Promise.resolve({ ok: true, json: async () => ({ items: listItems }) })
    }
    if (u.includes('/api/inventory/zones')) {
      return Promise.resolve({ ok: true, json: async () => ({ zones }) })
    }
    if (u.endsWith('/api/equipment-kinds')) {
      return Promise.resolve({ ok: true, json: async () => kindsBody })
    }
    if (u.includes('/api/equipment-profiles')) {
      return Promise.resolve({ ok: true, json: async () => ({ profiles, problems: [] }) })
    }
    if (u.endsWith('/api/vessel/discovery')) {
      return Promise.resolve({ ok: true, json: async () => discoveryBody })
    }
    if (u.match(/\/api\/inventory\/equipment\/eq-1\/documents$/) && method === 'PATCH') {
      const body = JSON.parse(String(init?.body)) as { add: string[]; remove: string[] }
      // Diff-based PATCH (replaces the old whole-set PUT): add links every
      // id not already known (e.g. 'picked-doc' from the picker mock
      // above), remove unlinks only the ids named - anything not named in
      // either list is left exactly as it was.
      currentDocuments = [
        ...currentDocuments.filter((d) => !body.remove.includes(d.document_id)),
        ...body.add
          .filter((docId) => !currentDocuments.some((d) => d.document_id === docId))
          .map((docId) => ({ document_id: docId, title: '', filename: 'engine.jpg', kind: 'file', note_type: '', source: 'operator', sort_index: 0, mime: 'image/jpeg', created_at: '2026-01-12T09:30:00Z' })),
      ]
      currentItem = { ...currentItem, photo_ids: currentItem.photo_ids.filter((id) => !body.remove.includes(id)) }
      return Promise.resolve({ ok: true, status: 204, json: async () => ({}) })
    }
    if (u.split('?')[0].endsWith('/dependants')) {
      return Promise.resolve({ ok: true, json: async () => dependantsBody })
    }
    // Generic, not just eq-1: once a draft's create POST assigns 'eq-new'
    // (below), the useEquipmentItem hook immediately GETs that new id -
    // currentItem is the single record these fixtures track either way.
    if (u.match(/\/api\/inventory\/equipment\/[^/]+$/) && method === 'GET') {
      if (failItemGetsWith) return Promise.resolve({ ok: false, status: 500, json: async () => ({ error: failItemGetsWith }) })
      return Promise.resolve({ ok: true, json: async () => ({ item: currentItem, documents: currentDocuments }) })
    }
    // Generic, not just eq-1 (same reasoning as the GET matcher just below):
    // a second Save after the create-then-navigate transition (id ===
    // null -> the server-assigned id, with no remount) PUTs to that new
    // id, not eq-1.
    if (u.match(/\/api\/inventory\/equipment\/[^/]+$/) && method === 'PUT') {
      const body = JSON.parse(String(init?.body))
      // Same normalisation the real handler applies (backend/inventory_
      // handlers.go / inventory_store.go) before it ever echoes the item
      // back - trimmed strings, deduped aliases. A fixture that skipped
      // this would go green against a shape the real server never sends.
      currentItem = {
        ...currentItem,
        ...body,
        name: String(body.name).trim(),
        manufacturer: String(body.manufacturer).trim(),
        model: String(body.model).trim(),
        serial: String(body.serial).trim(),
        location_detail: String(body.location_detail).trim(),
        install_date: String(body.install_date).trim(),
        aliases: normalizeAliasesLikeServer(body.aliases ?? []),
      }
      return Promise.resolve({ ok: true, json: async () => ({ item: currentItem }) })
    }
    if (u.match(/\/api\/inventory\/equipment\/eq-1(\?|$)/) && method === 'DELETE') {
      deletedWithPhotos = u.includes('delete_photos=true')
      return Promise.resolve({ ok: true, status: 204, json: async () => ({}) })
    }
    if (u.match(/\/api\/inventory\/equipment$/) && method === 'POST') {
      const body = JSON.parse(String(init?.body))
      currentItem = { ...makeItem(body), id: 'eq-new' }
      return Promise.resolve({ ok: true, status: 201, json: async () => ({ item: currentItem }) })
    }
    // ADR 0127's photo routes - a plain in-memory stand-in for
    // AddEquipmentPhoto/SetEquipmentPhotoOrder/RemoveEquipmentPhoto
    // (backend/inventory_store.go), tracked on whichever record (eq-1 or a
    // freshly created eq-new) the URL names.
    const photoPost = u.match(/\/api\/inventory\/equipment\/([^/]+)\/photos$/)
    if (photoPost && method === 'POST') {
      const targetId = photoPost[1]
      const form = init?.body as FormData
      const file = form.get('file') as File
      uploadedPhotoOrder.push(file.name)
      if (failingPhotoUploadNames.has(file.name)) {
        return Promise.resolve({ ok: false, status: 500, json: async () => ({ error: `upload failed: ${file.name}` }) })
      }
      const photoId = `photo-${uploadedPhotoOrder.length}`
      if (targetId === currentItem.id) {
        currentItem = { ...currentItem, photo_ids: [...currentItem.photo_ids, photoId] }
        // A photo IS an ordinary equipmentDocument link server-side the
        // instant it uploads (2026-09-25 amendment) - refreshDocuments'
        // own GET needs to see it here, not just in item.photo_ids, or the
        // Documents tab would never show a photo that hasn't ALSO gone
        // through a whole-item refresh() for some unrelated reason.
        currentDocuments = [
          ...currentDocuments,
          { document_id: photoId, title: '', filename: file.name, kind: 'file', note_type: '', source: 'operator', sort_index: 0, mime: 'image/jpeg', created_at: '2026-01-12T09:30:00Z' },
        ]
      }
      return Promise.resolve({ ok: true, status: 201, json: async () => ({ item: currentItem }) })
    }
    const photoPut = u.match(/\/api\/inventory\/equipment\/([^/]+)\/photos$/)
    if (photoPut && method === 'PUT') {
      const body = JSON.parse(String(init?.body)) as { document_ids: string[] }
      currentItem = { ...currentItem, photo_ids: body.document_ids }
      return Promise.resolve({ ok: true, json: async () => ({ item: currentItem }) })
    }
    const photoDelete = u.match(/\/api\/inventory\/equipment\/[^/]+\/photos\/([^/?]+)/)
    if (photoDelete && method === 'DELETE') {
      // Unlink happens either way (2026-09-25 amendment) - the `?delete=true`
      // flag this fixture doesn't otherwise model only controls whether the
      // underlying document ROW also goes away, which currentDocuments (this
      // item's own LINKS) reflects the same way regardless: the link is gone.
      currentItem = { ...currentItem, photo_ids: currentItem.photo_ids.filter((p) => p !== photoDelete[1]) }
      currentDocuments = currentDocuments.filter((d) => d.document_id !== photoDelete[1])
      return Promise.resolve({ ok: true, json: async () => ({ item: currentItem }) })
    }
    // ADR 0138: the equipment editor's own Maintenance block fetches all
    // three of these for whichever record is open - empty results are a
    // perfectly normal state (a fresh item has no rules, no log, no meter
    // history yet) and none of this suite's own tests are about
    // Maintenance, so there is nothing more specific for them to return.
    if (u.includes('/maintenance/profile-change-preview')) {
      return Promise.resolve({ ok: true, json: async () => profilePreviewBody })
    }
    if (u.includes('/api/inventory/maintenance/rules')) {
      return Promise.resolve({ ok: true, json: async () => ({ rules: [] }) })
    }
    if (u.includes('/api/inventory/open-jobs')) return Promise.resolve({ ok: true, json: async () => ({ jobs: [] }) })
    if (u.includes('/api/inventory/maintenance/log')) {
      return Promise.resolve({ ok: true, json: async () => ({ entries: [] }) })
    }
    if (u.includes('/maintenance/meter-resets')) {
      return Promise.resolve({ ok: true, json: async () => ({ resets: [] }) })
    }
    return Promise.resolve({ ok: false, json: async () => ({ error: 'not found' }) })
  })
  vi.stubGlobal('fetch', fetchMock)
}

// ADR 0142: the save bar portals into the app header's SaveBarSlot. The
// editor is rendered here without the app shell, so stand in a header with
// the same slot (App.tsx mounts exactly this inside its <header>).
let headerHost: HTMLElement

beforeEach(() => {
  headerHost = document.createElement('header')
  headerHost.setAttribute('data-testid', 'app-header')
  headerHost.className = 'relative'
  const slot = document.createElement('div')
  slot.id = 'save-bar-slot'
  headerHost.appendChild(slot)
  document.body.appendChild(headerHost)

  fetchMock.mockReset()
  currentItem = makeItem()
  listItems = []
  currentDocuments = []
  failItemGetsWith = null
  uploadedPhotoOrder = []
  failingPhotoUploadNames = new Set()
  deletedWithPhotos = false
  profilePreviewBody = { kept: [], leaving: [], new: [] }
  dependantsBody = NO_DEPENDANTS
  stubFetch()
  vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:mock-url')
  vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {})
})

afterEach(() => { headerHost.remove() })

async function waitForLoaded() {
  await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue('Generator'))
}

async function pickFrom(combobox: string, option: string) {
  // The kinds and profiles arrive a moment after the item does.
  await waitFor(() => expect(screen.getByRole('combobox', { name: combobox })).toBeEnabled())
  fireEvent.click(screen.getByRole('combobox', { name: combobox }))
  // The source select on the same page is a native one with its own "None".
  const choice = (await screen.findAllByRole('option', { name: option })).find((el) => el.tagName !== 'OPTION')!
  fireEvent.pointerDown(choice)
  fireEvent.pointerUp(choice)
  fireEvent.click(choice)
}
const pickKind = (label: string) => pickFrom('Kind', label)
const pickMake = (name: string) => pickFrom('Make and model', name)

// ADR 0142: Delete moved from its own always-visible button into Page's
// overflow "More actions" menu (Page's secondaryActions slot, the Polaris
// details-header convention this pattern library follows) - opening the
// confirm dialog now takes two clicks instead of one.
async function openDeleteDialog() {
  fireEvent.click(screen.getByRole('button', { name: 'More actions' }))
  fireEvent.click(await screen.findByRole('menuitem', { name: 'Delete equipment' }))
}

describe('EquipmentEditor', () => {
  // useEquipmentItem answers from the cache first and then revalidates. When
  // the cached record is stale (a Stocktake changed the item meanwhile), the
  // draft seeded from it must follow the fresh record, or the editor reads
  // dirty on arrival and Save would PUT the old values back.
  describe('when the cached record is stale', () => {
    async function renderWithHeldRevalidation() {
      setQueryData(['/api/inventory/equipment/eq-1'], { item: makeItem({ name: 'Stale generator' }), documents: [] })
      let release: () => void = () => {}
      const held = new Promise<void>((resolve) => { release = resolve })
      const baseImpl = fetchMock.getMockImplementation()!
      fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
        if (/\/api\/inventory\/equipment\/eq-1$/.test(String(url)) && (init?.method ?? 'GET') === 'GET') await held
        return baseImpl(url, init)
      })
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue('Stale generator'))
      return release
    }

    it('re-seeds an untouched draft from the fresh record and reads clean', async () => {
      const release = await renderWithHeldRevalidation()
      await act(async () => { release() })
      await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue('Generator'))
      expect(screen.queryByRole('button', { name: 'Discard' })).not.toBeInTheDocument()
    })

    it('follows the fresh record field by field, keeping only the fields the operator edited', async () => {
      const release = await renderWithHeldRevalidation()
      fireEvent.change(screen.getByLabelText('Notes'), { target: { value: 'checked at anchor' } })
      await act(async () => { release() })

      // The untouched Name takes the fresh value although Notes was edited.
      await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue('Generator'))
      expect(screen.getByLabelText('Notes')).toHaveValue('checked at anchor')

      fireEvent.click(screen.getByRole('button', { name: 'Save' }))
      await waitFor(() => expect(fetchMock.mock.calls.some(([u, i]) => /equipment\/eq-1$/.test(String(u)) && (i as RequestInit | undefined)?.method === 'PUT')).toBe(true))
      const put = fetchMock.mock.calls.find(([u, i]) => /equipment\/eq-1$/.test(String(u)) && (i as RequestInit | undefined)?.method === 'PUT')!
      expect(JSON.parse(String((put[1] as RequestInit).body))).toMatchObject({ name: 'Generator', notes: 'checked at anchor' })
    })

    it('leaves a draft the operator has edited alone', async () => {
      const release = await renderWithHeldRevalidation()
      fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'My edit' } })
      await act(async () => { release() })
      await waitFor(() => expect(fetchMock.mock.calls.some(([u]) => /equipment\/eq-1$/.test(String(u)))).toBe(true))
      await new Promise((r) => setTimeout(r, 20))
      expect(screen.getByLabelText('Name')).toHaveValue('My edit')
    })
  })

  // ADR 0142: the Polaris "Details" template - editable content in the main
  // column, scannable status/organisation/location in the aside. Status is
  // the one thing an operator glances at first ("is this thing deployed?"),
  // Location says where it is without being edited at length, and
  // Organisation (profile/aliases/install date) is
  // reference detail, not something typed into on every visit - none of the
  // three belongs beside Name/System in the main editing flow.
  it('puts Status, Location and Organisation in the aside, and the rest of the form in the main column', async () => {
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    const aside = screen.getByRole('complementary')
    expect(within(aside).getByLabelText('Status')).toBeInTheDocument()
    expect(within(aside).getByLabelText('Verified aboard')).toBeInTheDocument()
    expect(within(aside).getByLabelText('Zone')).toBeInTheDocument()
    expect(within(aside).getByLabelText('Bin')).toBeInTheDocument()
    expect(within(aside).getByLabelText('Location detail')).toBeInTheDocument()
    expect(within(aside).getByLabelText('Kind')).toBeInTheDocument()
    expect(within(aside).getByLabelText('Make and model')).toBeInTheDocument()
    expect(within(aside).getByLabelText('Add alias')).toBeInTheDocument()
    expect(within(aside).getByLabelText('Install date')).toBeInTheDocument()

    // Specifications fields stay in the main column, not the aside.
    expect(within(aside).queryByLabelText('Name')).not.toBeInTheDocument()
    expect(screen.getByLabelText('Name')).not.toBe(within(aside).queryByLabelText('Name'))
  })

  // ADR 0142 follow-up: the tag address used to sit at the top of the main
  // column - moved into the aside's own Location section (after the
  // zone/bin/detail fields, which is where it lives conceptually: it names
  // WHERE this record is) rather than above the form the operator actually
  // edits.
  it("puts the tag address (TagRow) in the aside's own Location section, not the main column", async () => {
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    const aside = screen.getByRole('complementary')
    expect(within(aside).getByText('Location')).toBeInTheDocument()
    expect(within(aside).getByText(`${window.location.origin}/inventory/equipment/eq-1`)).toBeInTheDocument()
  })

  // ADR 0142: Manufacturer+Model and Part number+On hand sit side by side (a
  // container-query FormRow), not each on its own line.
  it('lays Manufacturer+Model and Part number+On hand out as FormRow pairs', async () => {
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    for (const [a, b] of [['Manufacturer', 'Model'], ['Part number', 'On hand']]) {
      const row = screen.getByLabelText(a).closest('[data-slot="form-row"]')
      expect(row, `${a} is in a FormRow`).not.toBeNull()
      expect(row).toContainElement(screen.getByLabelText(b))
    }
    // Name stands alone on its line.
    expect(screen.getByLabelText('Name').closest('[data-slot="form-row"]')).toBeNull()
  })

  // category is derived on the server from the SignalK source, so the editor
  // has no such choice: the source decides whether there is an hour meter.
  // ADR 0314, PR 3b: the Vessel is an item of its own. It is renamed and given
  // documents and maintenance like any item, but never deleted, never given a
  // source and always on its one profile.
  describe('the Vessel item', () => {
    async function renderVessel() {
      currentItem = makeItem({
        id: 'vessel', name: 'Vessel', manufacturer: '', model: '', system: 'other', kind: 'vessel', profile_id: 'generic.vessel',
      })
      render(<EquipmentEditor id="vessel" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue('Vessel'))
    }

    it('has no Delete, no SignalK source section, no Make and model, and a Kind that cannot change', async () => {
      await renderVessel()
      expect(screen.queryByRole('button', { name: 'More actions' })).not.toBeInTheDocument()
      expect(screen.queryByText('SignalK sources')).not.toBeInTheDocument()
      expect(screen.queryByRole('combobox', { name: 'Make and model' })).not.toBeInTheDocument()
      expect(screen.queryByLabelText('Make and model')).not.toBeInTheDocument()
      // Kind is plain text, not a select with no matching option.
      expect(screen.queryByRole('combobox', { name: 'Kind' })).not.toBeInTheDocument()
      expect(screen.getByTestId('equipment-kind-fixed')).toHaveTextContent('Vessel')
    })

    it('has no Status choice and no Bin choice, so it stays deployed and out of every bin', async () => {
      await renderVessel()
      expect(screen.queryByRole('combobox', { name: 'Status' })).not.toBeInTheDocument()
      expect(screen.queryByRole('combobox', { name: 'Bin' })).not.toBeInTheDocument()
      expect(screen.getByRole('combobox', { name: 'Zone' })).toBeInTheDocument()
    })

    it('lets the name be renamed and sends the profile unchanged', async () => {
      await renderVessel()
      fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Test Boat' } })
      fireEvent.click(await screen.findByRole('button', { name: 'Save' }))
      await waitFor(() => {
        const put = fetchMock.mock.calls.find(([url, init]) => String(url).endsWith('/api/inventory/equipment/vessel') && (init as RequestInit | undefined)?.method === 'PUT')
        expect(put).toBeDefined()
        expect(JSON.parse(String((put![1] as RequestInit).body))).toMatchObject({ name: 'Test Boat', profile_id: 'generic.vessel', sources: {} })
      })
    })

    it('still shows Delete, the source and Make and model on an ordinary item', async () => {
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      expect(screen.getByRole('button', { name: 'More actions' })).toBeInTheDocument()
      expect(screen.getByText('SignalK sources')).toBeInTheDocument()
      expect(screen.getByLabelText('Make and model')).toBeInTheDocument()
    })
  })

  it('has no Serviced by / Category choice', async () => {
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()
    expect(screen.queryByRole('combobox', { name: 'Serviced by' })).not.toBeInTheDocument()
    expect(screen.queryByLabelText('Category')).not.toBeInTheDocument()
    expect(screen.queryByText('Running hours')).not.toBeInTheDocument()
  })

  it('shows the hour meter read-only, derived from the source', async () => {
    currentItem = makeItem({ sources: { generator: 'electrical.generator.0' }, hour_meter_source: 'electrical.generator.0.runtime' })
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    const maintenance = screen.getByText('Maintenance').closest('[data-slot="card"]') as HTMLElement
    const meter = within(maintenance).getByLabelText('Hour meter')
    expect(meter).toHaveValue('electrical.generator.0.runtime')
    expect(meter).toHaveAttribute('readonly')
    expect(screen.queryByLabelText('Hour-meter path')).not.toBeInTheDocument()
  })

  it('says Not reporting for the hour meter when the source has none, on a saved and a new item', async () => {
    currentItem = makeItem({ sources: {} })
    const { unmount } = render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()
    expect(screen.getByLabelText('Hour meter')).toHaveValue('Not reporting')
    unmount()

    render(<EquipmentEditor id={null} onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue(''))
    const maintenance = screen.getByText('Maintenance').closest('[data-slot="card"]') as HTMLElement
    expect(within(maintenance).getByLabelText('Hour meter')).toHaveValue('Not reporting')
    // The parts that need a saved record stay hidden.
    expect(screen.queryByRole('button', { name: 'Add rule' })).not.toBeInTheDocument()
  })

  it('offers the sources the boat reports, and a source another item owns shows its reading and owner', async () => {
    currentItem = makeItem()
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    const picker = await screen.findByLabelText('Source')
    await waitFor(() => expect(within(picker).getByRole('option', { name: 'propulsion.port · 1800 rpm' })).toBeInTheDocument())
    expect(within(picker).getByRole('option', { name: 'None' })).toBeInTheDocument()
    expect(within(picker).getByRole('option', { name: 'electrical.batteries.512 · 13.10 V · on Lithium bank' })).not.toBeDisabled()
    expect(within(picker).getByRole('option', { name: 'electrical.generator.0 · stopped' })).not.toBeDisabled()
  })

  describe('taking a source another item owns', () => {
    const putBody = () => {
      const call = fetchMock.mock.calls.find(([url, init]) =>
        String(url).endsWith('/api/inventory/equipment/eq-1') && (init as RequestInit | undefined)?.method === 'PUT')
      return call ? JSON.parse(String((call[1] as RequestInit).body)) : undefined
    }

    async function pick(source: string) {
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      const picker = await screen.findByLabelText('Source')
      await waitFor(() => expect(within(picker).getByRole('option', { name: new RegExp(`^${source.replace(/\./g, '\\.')} · .* · on `) })).toBeInTheDocument())
      fireEvent.change(picker, { target: { value: source } })
    }

    beforeEach(() => {
      vi.mocked(toast.success).mockClear()
    })

    it('stages a swap when the item has a source of the same kind, and sends take_source_from on save', async () => {
      currentItem = makeItem({ sources: { battery: 'electrical.batteries.0' } })
      await pick('electrical.batteries.512')

      expect(screen.getByText('Swap sources with Lithium bank. Generator gets electrical.batteries.512, Lithium bank gets electrical.batteries.0.')).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()
      fireEvent.click(screen.getByRole('button', { name: 'Swap sources' }))
      await waitFor(() => expect(putBody()).toMatchObject({ sources: { battery: 'electrical.batteries.512' }, take_source_from: 'eq-9', take_source_mode: 'swap' }))
      await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Sources swapped'))
    })

    it('stages a move when the item has no source', async () => {
      currentItem = makeItem()
      await pick('electrical.batteries.512')

      expect(screen.getByText('Move electrical.batteries.512 from Lithium bank. Lithium bank will have no source of its own.')).toBeInTheDocument()
      fireEvent.click(screen.getByRole('button', { name: 'Move source' }))
      await waitFor(() => expect(putBody()).toMatchObject({ sources: { battery: 'electrical.batteries.512' }, take_source_from: 'eq-9', take_source_mode: 'move' }))
      await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Source moved'))
    })

    it('stages a move, not a swap, when the item\'s own source is another kind', async () => {
      currentItem = makeItem({ sources: { generator: 'electrical.generator.0' }, hour_meter_source: 'electrical.generator.0.runtime' })
      await pick('electrical.batteries.512')

      expect(screen.getByText('Move electrical.batteries.512 from Lithium bank. Lithium bank will have no source of its own.')).toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Move source' })).toBeInTheDocument()
    })

    it('sends no take_source_from for a source nobody owns', async () => {
      currentItem = makeItem()
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      const picker = await screen.findByLabelText('Source')
      await waitFor(() => expect(within(picker).getByRole('option', { name: 'electrical.generator.0 · stopped' })).toBeInTheDocument())
      fireEvent.change(picker, { target: { value: 'electrical.batteries.512' } })
      fireEvent.change(picker, { target: { value: 'electrical.generator.0' } })
      fireEvent.click(screen.getByRole('button', { name: 'Save' }))
      await waitFor(() => expect(putBody()).toBeDefined())
      expect(putBody()).not.toHaveProperty('take_source_from')
      expect(toast.success).not.toHaveBeenCalled()
    })

    it('says when a move takes the owner\'s figures with it', async () => {
      currentItem = makeItem()
      const row = discoveryBody.groups[1].rows[1] as { item: { figures?: string } }
      row.item.figures = 'bank'
      try {
        await pick('electrical.batteries.512')
        expect(screen.getByText('Move electrical.batteries.512 from Lithium bank. Lithium bank will have no source of its own and loses its bank figures.')).toBeInTheDocument()
      } finally {
        delete row.item.figures
      }
    })

    it('drops the take from the draft after a save even when the operator edited during the request', async () => {
      currentItem = makeItem()
      const base = fetchMock.getMockImplementation()!
      let release: () => void = () => {}
      let held = false
      const gate = new Promise<void>((resolve) => { release = resolve })
      fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
        if (String(url).endsWith('/api/inventory/equipment/eq-1') && init?.method === 'PUT' && !held) {
          held = true
          await gate
        }
        return base(url, init)
      })
      await pick('electrical.batteries.512')
      fireEvent.click(screen.getByRole('button', { name: 'Move source' }))
      await waitFor(() => expect(held).toBe(true))
      fireEvent.change(screen.getByLabelText('Notes'), { target: { value: 'typed while saving' } })
      release()
      await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Source moved'))

      fetchMock.mockClear()
      await waitFor(() => expect(screen.getByRole('button', { name: 'Save' })).toBeInTheDocument())
      fireEvent.click(screen.getByRole('button', { name: 'Save' }))
      await waitFor(() => expect(putBody()).toBeDefined())
      expect(putBody()).not.toHaveProperty('take_source_from')
      expect(putBody()).not.toHaveProperty('take_source_mode')
    })

    it('confirms before the owner loses its source when something uses it', async () => {
      currentItem = makeItem()
      dependantsBody = { ...NO_DEPENDANTS, item_id: 'eq-9', roles: [{ role: 'house_bank', label: 'House bank' }] }
      await pick('electrical.batteries.512')
      fireEvent.click(screen.getByRole('button', { name: 'Move source' }))

      expect(await screen.findByText('Clear the source of "Lithium bank"?')).toBeInTheDocument()
      expect(putBody()).toBeUndefined()
      expect(fetchMock.mock.calls.some(([url]) => String(url).includes('/api/inventory/equipment/eq-9/dependants'))).toBe(true)
      fireEvent.click(screen.getByRole('button', { name: 'Clear source' }))
      await waitFor(() => expect(putBody()).toBeDefined())
    })

    it('asks to change the owner\'s source on a swap, and saves nothing when that is declined', async () => {
      currentItem = makeItem({ sources: { battery: 'electrical.batteries.0' } })
      dependantsBody = { ...NO_DEPENDANTS, item_id: 'eq-9', roles: [{ role: 'house_bank', label: 'House bank' }] }
      await pick('electrical.batteries.512')
      fireEvent.click(screen.getByRole('button', { name: 'Swap sources' }))

      // The item's own source changes too, so it is asked first, then the owner.
      expect(await screen.findByText('Change the source of "Generator"?')).toBeInTheDocument()
      fireEvent.click(screen.getByRole('button', { name: 'Change source' }))
      expect(await screen.findByText('Change the source of "Lithium bank"?')).toBeInTheDocument()
      fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
      await waitFor(() => expect(screen.queryByText('Change the source of "Lithium bank"?')).not.toBeInTheDocument())
      expect(putBody()).toBeUndefined()
    })

    it('shows the server\'s refusal and keeps the draft when the owner changed meanwhile', async () => {
      currentItem = makeItem()
      const base = fetchMock.getMockImplementation()!
      fetchMock.mockImplementation((url: string, init?: RequestInit) => {
        if (String(url).endsWith('/api/inventory/equipment/eq-1') && init?.method === 'PUT') {
          return Promise.resolve({ ok: false, status: 409, json: async () => ({ error: 'that source has moved to another item since this page loaded; reload and pick it again' }) })
        }
        return base(url, init)
      })
      await pick('electrical.batteries.512')
      fireEvent.click(screen.getByRole('button', { name: 'Move source' }))

      expect(await screen.findByRole('alert')).toHaveTextContent('that source has moved to another item')
      expect(toast.success).not.toHaveBeenCalled()
      expect((screen.getByLabelText('Source') as HTMLSelectElement).value).toBe('electrical.batteries.512')
    })
  })

  it('picking a source derives the hour meter and saves the source', async () => {
    currentItem = makeItem()
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    const picker = await screen.findByLabelText('Source')
    await waitFor(() => expect(within(picker).getByRole('option', { name: 'electrical.generator.0 · stopped' })).toBeInTheDocument())
    fireEvent.change(picker, { target: { value: 'electrical.generator.0' } })
    expect(screen.getByLabelText('Hour meter')).toHaveValue('electrical.generator.0.runtime')

    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url, init]) =>
        String(url).endsWith('/api/inventory/equipment/eq-1') && (init as RequestInit | undefined)?.method === 'PUT')
      expect(call).toBeDefined()
      const body = JSON.parse(String((call?.[1] as RequestInit).body))
      expect(body.sources).toEqual({ generator: 'electrical.generator.0' })
      expect(body).not.toHaveProperty('signalk_source')
      expect(body).not.toHaveProperty('hour_meter_path')
    })
  })

  it('keeps a saved source the boat has stopped reporting, marked not reporting', async () => {
    currentItem = makeItem({ sources: { generator: 'electrical.generator.9' }, hour_meter_source: 'electrical.generator.9.runtime' })
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    const picker = await screen.findByLabelText('Source')
    expect((picker as HTMLSelectElement).value).toBe('electrical.generator.9')
    expect(within(picker).getByRole('option', { name: 'electrical.generator.9 · not reporting now' })).toBeInTheDocument()
  })

  it('asks for a bank only on a battery item, and clears the figures when the source moves off one', async () => {
    currentItem = makeItem({ sources: { battery: 'electrical.batteries.0' }, capacity_ah: 400, cells: 8 })
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    expect(screen.getByLabelText('Bank cell count')).toHaveValue('8')
    expect(screen.getByLabelText('Bank capacity in amp-hours')).toHaveValue('400')
    expect(screen.getByLabelText('Pack warn voltage override')).toBeInTheDocument()

    const picker = await screen.findByLabelText('Source')
    await waitFor(() => expect(within(picker).getByRole('option', { name: 'electrical.generator.0 · stopped' })).toBeInTheDocument())
    fireEvent.change(picker, { target: { value: 'electrical.generator.0' } })
    expect(screen.queryByLabelText('Bank cell count')).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url, init]) =>
        String(url).endsWith('/api/inventory/equipment/eq-1') && (init as RequestInit | undefined)?.method === 'PUT')
      const body = JSON.parse(String((call?.[1] as RequestInit).body))
      expect(body).toMatchObject({ sources: { generator: 'electrical.generator.0' }, capacity_ah: 0, cells: 0 })
    })
  })

  it('does not send category on save (create or update)', async () => {
    currentItem = makeItem({ sources: { generator: 'electrical.generator.0' }, hour_meter_source: 'electrical.generator.0.runtime' })
    const { unmount } = render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Generator (aft)' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url, init]) =>
        String(url).endsWith('/api/inventory/equipment/eq-1') && (init as RequestInit | undefined)?.method === 'PUT')
      expect(call).toBeDefined()
      const body = JSON.parse(String((call?.[1] as RequestInit).body))
      expect(body).not.toHaveProperty('category')
      expect(body.sources).toEqual({ generator: 'electrical.generator.0' })
    })
    unmount()

    const onCreated = vi.fn()
    render(<EquipmentEditor id={null} onBack={vi.fn()} onCreated={onCreated} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue(''))
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Spare alternator' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(onCreated).toHaveBeenCalledWith('eq-new'))
    const post = fetchMock.mock.calls.find(([url, init]) =>
      String(url).endsWith('/api/inventory/equipment') && (init as RequestInit | undefined)?.method === 'POST')
    expect(JSON.parse(String((post?.[1] as RequestInit).body))).not.toHaveProperty('category')
  })

  it('takes over the app header with the save bar while dirty, and leaves the page body alone', async () => {
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()
    expect(within(headerHost).queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()

    fireEvent.change(screen.getByLabelText('Manufacturer'), { target: { value: 'Kohler' } })

    expect(within(headerHost).getByRole('button', { name: 'Save' })).toBeInTheDocument()
    expect(within(headerHost).getByText('Unsaved changes')).toBeInTheDocument()
  })

  it('shows the save bar once a field is edited, and Discard restores the loaded value', async () => {
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()
    expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()

    fireEvent.change(screen.getByLabelText('Manufacturer'), { target: { value: 'Kohler' } })
    expect(screen.getByRole('button', { name: 'Save' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Discard' })).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Discard' }))

    expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()
    expect(screen.getByLabelText('Manufacturer')).toHaveValue('Onan')
  })

  it("shows the server's save error in the save bar", async () => {
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    fetchMock.mockImplementation((url: string, init?: RequestInit) => {
      const u = String(url)
      const method = init?.method ?? 'GET'
      if (u.match(/\/api\/inventory\/equipment\/eq-1$/) && method === 'PUT') {
        return Promise.resolve({ ok: false, status: 409, json: async () => ({ error: 'name already in use' }) })
      }
      throw new Error(`unexpected fetch in this test: ${method} ${u}`)
    })

    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Renamed' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    const saveBarError = await screen.findByRole('alert')
    expect(saveBarError).toHaveTextContent('name already in use')
    // Still dirty - the failed save must not have closed the bar.
    expect(screen.getByRole('button', { name: 'Save' })).toBeInTheDocument()
  })

  it('New item: Discard leaves through onDiscarded (unguarded), not onBack and not by resetting the blank draft in place', async () => {
    const onBack = vi.fn()
    const onDiscarded = vi.fn()
    render(<EquipmentEditor id={null} onBack={onBack} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={onDiscarded} />)
    await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue(''))

    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Spare impeller' } })
    expect(screen.getByRole('button', { name: 'Save' })).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Discard' }))

    expect(onDiscarded).toHaveBeenCalled()
    expect(onBack).not.toHaveBeenCalled()
  })

  it('wraps the loading state in Page, with a working Back', () => {
    fetchMock.mockImplementation(() => new Promise(() => {}))
    const onBack = vi.fn()
    render(<EquipmentEditor id="eq-1" onBack={onBack} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)

    expect(screen.getByText('Loading...')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Back' }))
    expect(onBack).toHaveBeenCalled()
  })

  it('wraps the load-failure state in Page, with a working Back and Retry', async () => {
    failItemGetsWith = 'database is locked'
    const onBack = vi.fn()
    render(<EquipmentEditor id="eq-1" onBack={onBack} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)

    await screen.findByText('database is locked')
    fireEvent.click(screen.getByRole('button', { name: 'Back' }))
    expect(onBack).toHaveBeenCalled()

    failItemGetsWith = null
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    await waitForLoaded()
  })

  it('keeps the form, with the edits pending, and notes the failure when a refresh of a loaded item fails', async () => {
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()
    fireEvent.change(screen.getByLabelText('Notes'), { target: { value: 'checked at anchor' } })

    failItemGetsWith = 'database is locked'
    act(() => { invalidateQueries(['/api/inventory/equipment/eq-1']) })

    expect(await screen.findByText(/Couldn't refresh: database is locked/)).toBeInTheDocument()
    expect(screen.getByLabelText('Notes')).toHaveValue('checked at anchor')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('wraps the not-found state in Page, with a working Back', async () => {
    fetchMock.mockImplementation((url: string, init?: RequestInit) => {
      const u = String(url)
      const method = init?.method ?? 'GET'
      if (u.match(/\/api\/inventory\/equipment\/eq-1$/) && method === 'GET') {
        return Promise.resolve({ ok: true, json: async () => ({ item: null, documents: [] }) })
      }
      if (u.includes('/api/inventory/zones')) return Promise.resolve({ ok: true, json: async () => ({ zones }) })
      if (u.includes('/api/equipment-profiles')) return Promise.resolve({ ok: true, json: async () => ({ profiles, problems: [] }) })
      if (u.includes('/api/signalk/paths')) return Promise.resolve({ ok: true, json: async () => ({ paths: [] }) })
      if (u.includes('/api/inventory/maintenance/rules')) return Promise.resolve({ ok: true, json: async () => ({ rules: [] }) })
      if (u.includes('/api/inventory/maintenance/log')) return Promise.resolve({ ok: true, json: async () => ({ entries: [] }) })
      if (u.includes('/maintenance/meter-resets')) return Promise.resolve({ ok: true, json: async () => ({ resets: [] }) })
      return Promise.resolve({ ok: false, json: async () => ({ error: 'not found' }) })
    })
    const onBack = vi.fn()
    render(<EquipmentEditor id="eq-1" onBack={onBack} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)

    await screen.findByText('This equipment record could not be found.')
    fireEvent.click(screen.getByRole('button', { name: 'Back' }))
    expect(onBack).toHaveBeenCalled()
  })

  it('sends the edited draft fields in the PUT body on Save', async () => {
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Onan Generator' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url, init]) =>
        String(url).endsWith('/api/inventory/equipment/eq-1') && (init as RequestInit | undefined)?.method === 'PUT')
      expect(call).toBeDefined()
      const body = JSON.parse(String((call?.[1] as RequestInit).body))
      expect(body.name).toBe('Onan Generator')
    })
  })

  it('saves a pump\'s Stop after as pump_limit_s, and is dirty only once it changes', async () => {
    currentItem = makeItem({ name: 'Macerator', profile_id: 'generic.pump', kind: 'pump', pump_limit_s: 90, sources: { switch: 'electrical.switches.macerator' } })
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue('Macerator'))
    const field = await screen.findByLabelText('Stop after')
    expect(field).toHaveValue('90')
    expect(screen.queryByRole('button', { name: 'Discard' })).not.toBeInTheDocument()

    fireEvent.change(field, { target: { value: '45' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url, init]) =>
        String(url).endsWith('/api/inventory/equipment/eq-1') && (init as RequestInit | undefined)?.method === 'PUT')
      expect(call).toBeDefined()
      expect(JSON.parse(String((call?.[1] as RequestInit).body)).pump_limit_s).toBe(45)
    })
  })

  it('keeps a pump\'s Stop after when its profile cannot be read', async () => {
    currentItem = makeItem({ name: 'Macerator', profile_id: 'broken.pump', kind: '', pump_limit_s: 90 })
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue('Macerator'))

    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Macerator port' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url, init]) =>
        String(url).endsWith('/api/inventory/equipment/eq-1') && (init as RequestInit | undefined)?.method === 'PUT')
      expect(call).toBeDefined()
      expect(JSON.parse(String((call?.[1] as RequestInit).body)).pump_limit_s).toBe(90)
    })
  })

  it('has no Stop after on an item that is not a pump', async () => {
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()
    expect(screen.queryByLabelText('Stop after')).not.toBeInTheDocument()
  })

  it('POSTs a new item and calls onCreated with the new id', async () => {
    const onCreated = vi.fn()
    render(<EquipmentEditor id={null} onBack={vi.fn()} onCreated={onCreated} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)

    await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue(''))
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Spare impeller' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(onCreated).toHaveBeenCalledWith('eq-new'))
    const postCall = fetchMock.mock.calls.find(([url, init]) =>
      String(url).endsWith('/api/inventory/equipment') && (init as RequestInit | undefined)?.method === 'POST')
    expect(postCall).toBeDefined()
  })

  it('prefills blank manufacturer/model when a profile is chosen', async () => {
    currentItem = makeItem({ manufacturer: '', model: '' })
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    await pickKind('Generator')
    await pickMake('Onan 13.5kW')

    await waitFor(() => expect(screen.getByLabelText('Manufacturer')).toHaveValue('Onan'))
    expect(screen.getByLabelText('Model')).toHaveValue('13.5 kW MDKD')
  })

  describe('changing the profile of an item with a schedule (ADR 0148)', () => {
    async function pickProfile(name: string) {
      await pickMake(name === 'No profile' ? 'None' : name)
    }
    const putCalls = () => fetchMock.mock.calls.filter(([url, init]) =>
      /\/equipment\/eq-1$/.test(String(url)) && (init as RequestInit | undefined)?.method === 'PUT')

    it('shows what is kept, leaving and new, and asks before saving', async () => {
      currentItem = makeItem({ profile_id: 'old-profile' })
      profilePreviewBody = {
        kept: [{ service_id: 'oil', description: 'Engine oil and filter' }],
        leaving: [{ service_id: 'belt', description: 'Drive belt' }],
        new: [{ service_id: 'coolant', description: 'Coolant flush' }],
      }
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()

      await pickProfile('Onan 13.5kW')

      await waitFor(() => expect(fetchMock.mock.calls.some(([u]) =>
        String(u).includes('/equipment/eq-1/maintenance/profile-change-preview?profile_id=cummins-onan-13-5kw-60hz'))).toBe(true))
      expect(await screen.findByText('Engine oil and filter')).toBeInTheDocument()
      expect(screen.getByText('Drive belt')).toBeInTheDocument()
      expect(screen.getByText('Coolant flush')).toBeInTheDocument()

      fireEvent.click(screen.getByRole('button', { name: 'Save' }))
      const dialog = await screen.findByRole('alertdialog')
      expect(within(dialog).getByText('Drive belt')).toBeInTheDocument()
      expect(putCalls()).toHaveLength(0)

      fireEvent.click(within(dialog).getByRole('button', { name: 'Change profile' }))
      await waitFor(() => expect(putCalls()).toHaveLength(1))
    })

    it('keeps the old profile when the operator backs out of the confirmation', async () => {
      currentItem = makeItem({ profile_id: 'old-profile' })
      profilePreviewBody = { kept: [], leaving: [{ service_id: 'belt', description: 'Drive belt' }], new: [] }
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      await pickProfile('Onan 13.5kW')
      await screen.findByText('Drive belt')

      fireEvent.click(screen.getByRole('button', { name: 'Save' }))
      const dialog = await screen.findByRole('alertdialog')
      fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))

      await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
      expect(putCalls()).toHaveLength(0)
    })

    it('saves straight away when the change touches no maintenance jobs', async () => {
      currentItem = makeItem({ profile_id: 'old-profile' })
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      await pickProfile('Onan 13.5kW')
      await waitFor(() => expect(fetchMock.mock.calls.some(([u]) => String(u).includes('profile-change-preview'))).toBe(true))

      fireEvent.click(screen.getByRole('button', { name: 'Save' }))
      await waitFor(() => expect(putCalls()).toHaveLength(1))
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
    })

    it('gates the Save and Continue behind the same confirmation', async () => {
      currentItem = makeItem({ profile_id: 'old-profile' })
      profilePreviewBody = { kept: [], leaving: [{ service_id: 'belt', description: 'Drive belt' }], new: [] }
      const harness = testRouter('/inventory/equipment/eq-1')
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />, { wrapper: harness.wrapper as never })
      await waitForLoaded()
      await pickProfile('Onan 13.5kW')
      await screen.findByText('Drive belt')

      act(() => { harness.router.navigate({ panel: 'anchor-watch' }) })
      let result: Promise<void> | undefined
      act(() => { result = harness.router.saveAndContinue() })
      const dialog = await screen.findByRole('alertdialog')
      expect(putCalls()).toHaveLength(0)
      fireEvent.click(within(dialog).getByRole('button', { name: 'Change profile' }))
      await act(async () => { await result })
      expect(putCalls()).toHaveLength(1)
    })

    it('rejects the Save and Continue when the operator declines', async () => {
      currentItem = makeItem({ profile_id: 'old-profile' })
      profilePreviewBody = { kept: [], leaving: [{ service_id: 'belt', description: 'Drive belt' }], new: [] }
      const harness = testRouter('/inventory/equipment/eq-1')
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />, { wrapper: harness.wrapper as never })
      await waitForLoaded()
      await pickProfile('Onan 13.5kW')
      await screen.findByText('Drive belt')

      act(() => { harness.router.navigate({ panel: 'anchor-watch' }) })
      let result: Promise<void> | undefined
      act(() => { result = harness.router.saveAndContinue() })
      const dialog = await screen.findByRole('alertdialog')
      fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
      await expect(result).rejects.toThrow(/not confirmed/i)
      expect(putCalls()).toHaveLength(0)
    })

    it('blocks Save when the preview fails, and choosing the original profile unblocks it', async () => {
      currentItem = makeItem({ profile_id: 'cummins-onan-13-5kw-60hz' })
      const baseImpl = fetchMock.getMockImplementation()!
      fetchMock.mockImplementation((url: string, init?: RequestInit) => {
        if (String(url).includes('profile-change-preview')) {
          return Promise.resolve({ ok: false, status: 500, json: async () => ({ error: 'preview exploded' }) })
        }
        return baseImpl(url, init)
      })
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      await pickProfile('No profile')
      await screen.findByText(/preview exploded/)

      fireEvent.click(screen.getByRole('button', { name: 'Save' }))
      await waitFor(() => expect(screen.getAllByText(/preview exploded/).length).toBeGreaterThan(1))
      expect(putCalls()).toHaveLength(0)

      await pickProfile('Onan 13.5kW')
      await waitFor(() => expect(screen.queryByText(/preview exploded/)).not.toBeInTheDocument())
      fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Generator 2' } })
      fireEvent.click(screen.getByRole('button', { name: 'Save' }))
      await waitFor(() => expect(putCalls()).toHaveLength(1))
    })

    it('clears the profile change summary once the Save and Continue succeeds', async () => {
      currentItem = makeItem({ profile_id: 'old-profile' })
      profilePreviewBody = { kept: [], leaving: [{ service_id: 'belt', description: 'Drive belt' }], new: [] }
      const harness = testRouter('/inventory/equipment/eq-1')
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />, { wrapper: harness.wrapper as never })
      await waitForLoaded()
      await pickProfile('Onan 13.5kW')
      await screen.findByText('Drive belt')

      act(() => { harness.router.navigate({ panel: 'anchor-watch' }) })
      let result: Promise<void> | undefined
      act(() => { result = harness.router.saveAndContinue() })
      const dialog = await screen.findByRole('alertdialog')
      fireEvent.click(within(dialog).getByRole('button', { name: 'Change profile' }))
      await act(async () => { await result })

      expect(putCalls()).toHaveLength(1)
      expect(screen.queryByText('Drive belt')).not.toBeInTheDocument()
    })

    it('does not carry one item\'s profile change preview onto the next item', async () => {
      currentItem = makeItem({ profile_id: 'old-profile' })
      profilePreviewBody = { kept: [], leaving: [{ service_id: 'belt', description: 'Drive belt' }], new: [] }
      const props = { onBack: vi.fn(), onCreated: vi.fn(), onDeleted: vi.fn(), onDiscarded: vi.fn() }
      const { rerender } = render(<EquipmentEditor id="eq-1" {...props} />)
      await waitForLoaded()
      await pickProfile('Onan 13.5kW')
      await screen.findByText('Drive belt')

      currentItem = makeItem({ id: 'eq-2', name: 'Item B' })
      rerender(<EquipmentEditor id="eq-2" {...props} />)
      await screen.findByDisplayValue('Item B')

      expect(screen.queryByText('Drive belt')).not.toBeInTheDocument()
      fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Item B2' } })
      fireEvent.click(screen.getByRole('button', { name: 'Save' }))
      await waitFor(() => expect(fetchMock.mock.calls.some(([u, init]) =>
        /\/equipment\/eq-2$/.test(String(u)) && (init as RequestInit | undefined)?.method === 'PUT')).toBe(true))
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
    })

    it('does not ask for a preview on an unsaved new item', async () => {
      render(<EquipmentEditor id={null} onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await screen.findByLabelText('Name')
      await pickKind('Generator')
      await pickProfile('Onan 13.5kW')
      await screen.findByLabelText('Model')
      expect(fetchMock.mock.calls.some(([u]) => String(u).includes('profile-change-preview'))).toBe(false)
    })
  })

  describe('kind and make and model (ADR 0314)', () => {
    const putBodies = () => fetchMock.mock.calls
      .filter(([url, init]) => /\/equipment\/eq-1$/.test(String(url)) && (init as RequestInit | undefined)?.method === 'PUT')
      .map(([, init]) => JSON.parse(String((init as RequestInit).body)) as { profile_id: string })

    it('shows an item with no profile as Other', async () => {
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      await waitFor(() => expect(screen.getByRole('combobox', { name: 'Kind' })).toHaveTextContent('Other'))
    })

    it('sets the kind\'s generic profile when a kind is chosen', async () => {
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      await pickKind('Battery')
      await waitFor(() => expect(fetchMock.mock.calls.some(([u]) =>
        String(u).includes('/equipment/eq-1/maintenance/profile-change-preview?profile_id=generic.battery'))).toBe(true))
      expect(screen.getByRole('combobox', { name: 'Kind' })).toHaveTextContent('Battery')

      fireEvent.click(screen.getByRole('button', { name: 'Save' }))
      await waitFor(() => expect(putBodies()).toHaveLength(1))
      expect(putBodies()[0].profile_id).toBe('generic.battery')
    })

    it('puts the item back on the generic when the kind changes away from a make and model, after the jobs confirmation', async () => {
      currentItem = makeItem({ profile_id: 'cummins-onan-13-5kw-60hz' })
      profilePreviewBody = { kept: [], leaving: [{ service_id: 'belt', description: 'Drive belt' }], new: [] }
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      await pickKind('Engine')
      await screen.findByText('Drive belt')

      fireEvent.click(screen.getByRole('button', { name: 'Save' }))
      const dialog = await screen.findByRole('alertdialog')
      expect(putBodies()).toHaveLength(0)
      fireEvent.click(within(dialog).getByRole('button', { name: 'Change profile' }))
      await waitFor(() => expect(putBodies()).toHaveLength(1))
      expect(putBodies()[0].profile_id).toBe('generic.engine')
    })

    it('lists only the non-generic profiles of the item\'s kind under Make and model', async () => {
      currentItem = makeItem({ profile_id: 'yanmar-4jh' })
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      await waitFor(() => expect(screen.getByRole('combobox', { name: 'Make and model' })).toHaveTextContent('Yanmar 4JH'))
      fireEvent.click(screen.getByRole('combobox', { name: 'Make and model' }))
      await screen.findAllByRole('option', { name: 'Yanmar 4JH' })
      const names = screen.getAllByRole('option').filter((el) => el.tagName !== 'OPTION').map((el) => el.textContent)
      expect(names).toEqual(expect.arrayContaining(['None', 'Yanmar 4JH']))
      expect(names).not.toContain('Onan 13.5kW')
      expect(names).not.toContain('Engine')
      expect(names).not.toContain('Old generator')
    })

    it('offers a one-click hint from what the item reports, and the click sets the generic', async () => {
      currentItem = makeItem({ sources: { battery: 'electrical.batteries.0' } })
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      const hint = await screen.findByRole('button', { name: /make it a battery/i })
      expect(screen.getByText(/reports as a battery/i)).toBeInTheDocument()
      fireEvent.click(hint)

      await waitFor(() => expect(screen.getByRole('combobox', { name: 'Kind' })).toHaveTextContent('Battery'))
      expect(screen.queryByRole('button', { name: /make it a battery/i })).not.toBeInTheDocument()
      fireEvent.click(screen.getByRole('button', { name: 'Save' }))
      await waitFor(() => expect(putBodies()).toHaveLength(1))
      expect(putBodies()[0].profile_id).toBe('generic.battery')
    })

    it('gives no hint when the item reports nothing that maps to a kind', async () => {
      currentItem = makeItem({ sources: { switch: 'electrical.switches.4' } })
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      await waitFor(() => expect(screen.getByRole('combobox', { name: 'Kind' })).toHaveTextContent('Other'))
      expect(screen.queryByText(/reports as/i)).not.toBeInTheDocument()
    })

    it('keeps Make and model off until the kinds have loaded, and never blanks the profile from it', async () => {
      currentItem = makeItem({ profile_id: 'generic.battery', kind: 'battery' })
      const baseImpl = fetchMock.getMockImplementation()!
      fetchMock.mockImplementation((url: string, init?: RequestInit) => {
        if (String(url).endsWith('/api/equipment-kinds')) {
          return Promise.resolve({ ok: false, status: 500, json: async () => ({ error: 'kinds exploded' }) })
        }
        return baseImpl(url, init)
      })
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      await waitFor(() => expect(screen.getByRole('combobox', { name: 'Kind' })).toHaveTextContent(/battery/i))
      expect(screen.getByRole('combobox', { name: 'Kind' })).toBeDisabled()
      expect(screen.getByRole('combobox', { name: 'Make and model' })).toBeDisabled()
    })

    it('trusts the server\'s kind for the saved profile when the profiles list fails to load', async () => {
      currentItem = makeItem({ profile_id: 'yanmar-4jh', kind: 'engine' })
      const baseImpl = fetchMock.getMockImplementation()!
      fetchMock.mockImplementation((url: string, init?: RequestInit) => {
        if (String(url).includes('/api/equipment-profiles')) {
          return Promise.resolve({ ok: false, status: 500, json: async () => ({ error: 'profiles exploded' }) })
        }
        return baseImpl(url, init)
      })
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      await waitFor(() => expect(screen.getByRole('combobox', { name: 'Kind' })).toHaveTextContent('Engine'))
      await screen.findByText(/profiles exploded/)
      expect(screen.queryByText(/can't be read/)).not.toBeInTheDocument()
      expect(screen.queryByText(/Choose a kind to replace it/)).not.toBeInTheDocument()
    })

    it('does nothing when None is chosen on an item that is already Other with no profile', async () => {
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      await pickMake('None')
      expect(fetchMock.mock.calls.some(([u]) => String(u).includes('profile-change-preview'))).toBe(false)
      // Nothing changed, so the form is not dirty.
      expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()
      expect(screen.getByRole('combobox', { name: 'Kind' })).toHaveTextContent('Other')
    })

    it('shows an error naming the profile when it cannot be read, not Other', async () => {
      currentItem = makeItem({ profile_id: 'gone-profile', kind: '' })
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      const alert = await screen.findByRole('alert')
      expect(alert).toHaveTextContent('gone-profile')
      expect(screen.getByRole('combobox', { name: 'Kind' })).not.toHaveTextContent('Other')
    })
  })

  it('never overwrites a manufacturer the operator already typed when picking a profile', async () => {
    currentItem = makeItem({ manufacturer: 'Kohler', model: '' })
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()
    expect(screen.getByLabelText('Manufacturer')).toHaveValue('Kohler')

    await pickKind('Generator')
    await pickMake('Onan 13.5kW')

    await waitFor(() => expect(screen.getByLabelText('Model')).toHaveValue('13.5 kW MDKD'))
    // The operator's own manufacturer survives - only the blank model filled in.
    expect(screen.getByLabelText('Manufacturer')).toHaveValue('Kohler')
  })

  it('constrains the bin select to the chosen zone\'s bins', async () => {
    currentItem = makeItem({ zone_id: 'z1', zone_name: 'Engine room (stbd)' })
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    fireEvent.click(screen.getByRole('combobox', { name: 'Bin' }))
    expect(await screen.findByRole('option', { name: 'ER-01' })).toBeInTheDocument()
    expect(screen.queryByRole('option', { name: 'LAZ-01' })).not.toBeInTheDocument()
  })

  it('setting a bin with no zone chosen sets the zone from that bin', async () => {
    currentItem = makeItem({ zone_id: null, bin_id: null })
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    fireEvent.click(screen.getByRole('combobox', { name: 'Bin' }))
    const option = await screen.findByRole('option', { name: 'LAZ-01' })
    fireEvent.pointerDown(option)
    fireEvent.pointerUp(option)
    fireEvent.click(option)

    await waitFor(() => expect(screen.getByRole('combobox', { name: 'Zone' })).toHaveTextContent('Lazarette'))
  })

  it('adds and removes alias chips', async () => {
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    fireEvent.change(screen.getByLabelText('Add alias'), { target: { value: 'genset' } })
    fireEvent.keyDown(screen.getByLabelText('Add alias'), { key: 'Enter' })
    expect(screen.getByText('genset')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Remove alias genset' }))
    expect(screen.queryByText('genset')).not.toBeInTheDocument()
  })

  it('re-seeds the draft from the saved item after a successful save, so server-side trimming does not leave it dirty forever', async () => {
    const harness = testRouter()
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />, { wrapper: harness.wrapper as never })
    await waitForLoaded()

    // The server trims this to "Onan" and echoes that back - the draft has
    // to pick up the trimmed value, not keep comparing against what was typed.
    fireEvent.change(screen.getByLabelText('Manufacturer'), { target: { value: '  Onan  ' } })
    expect(harness.router.hasGuards()).toBe(true)

    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(harness.router.hasGuards()).toBe(false))
    expect(screen.getByLabelText('Manufacturer')).toHaveValue('Onan')
  })

  it('keeps a newer edit typed while a save is in flight instead of the server echo overwriting it, and dirty stays true', async () => {
    const harness = testRouter()
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />, { wrapper: harness.wrapper as never })
    await waitForLoaded()

    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Onan Generator' } })

    // The PUT this Save sends is held open, so the operator's next edit
    // lands while it's still in flight - the same race as a slow network.
    let resolvePut!: (value: { ok: boolean; json: () => Promise<unknown> }) => void
    fetchMock.mockImplementation((url: string, init?: RequestInit) => {
      const u = String(url)
      const method = init?.method ?? 'GET'
      if (u.match(/\/api\/inventory\/equipment\/eq-1$/) && method === 'PUT') {
        return new Promise((resolve) => { resolvePut = resolve })
      }
      throw new Error(`unexpected fetch in this test: ${method} ${u}`)
    })

    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    // A further, still-unsaved edit, typed before the PUT above resolves.
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Onan Generator 2' } })

    await act(async () => {
      resolvePut({ ok: true, json: async () => ({ item: { ...currentItem, name: 'Onan Generator' } }) })
      await Promise.resolve()
    })

    // The newer edit survives - it was never sent, so the server's echo of
    // the OLDER draft must not stomp it - and the editor keeps reporting it
    // dirty rather than silently losing the warning along with the edit.
    await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue('Onan Generator 2'))
    expect(harness.router.hasGuards()).toBe(true)
  })

  it('addAlias dedupes case-insensitively, matching the server\'s normalizeAliases', async () => {
    currentItem = makeItem({ aliases: ['Genset'] })
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()
    expect(screen.getByText('Genset')).toBeInTheDocument()

    fireEvent.change(screen.getByLabelText('Add alias'), { target: { value: 'genset' } })
    fireEvent.keyDown(screen.getByLabelText('Add alias'), { key: 'Enter' })

    // Only the one chip - a case-only variant of an existing alias is not
    // a second alias, the same rule the server's own normalizeAliases applies.
    expect(screen.getAllByText(/^genset$/i)).toHaveLength(1)
  })

  it('reports dirty as soon as a field changes and clears it after a successful save', async () => {
    const harness = testRouter()
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />, { wrapper: harness.wrapper as never })
    await waitForLoaded()

    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Renamed' } })
    expect(harness.router.hasGuards()).toBe(true)

    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(harness.router.hasGuards()).toBe(false))
  })

  it('does not PATCH the documents link set when it was not touched', async () => {
    currentDocuments = [{ document_id: 'd1', title: 'Manual', filename: 'manual.pdf', kind: 'file', note_type: '', source: 'operator', sort_index: 0, mime: 'application/pdf', created_at: '2026-01-12T09:30:00Z' }]
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()
    await screen.findByText('Manual')

    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Generator 2' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(fetchMock.mock.calls.some(([url, init]) =>
      String(url).endsWith('/api/inventory/equipment/eq-1') && (init as RequestInit | undefined)?.method === 'PUT')).toBe(true))

    expect(fetchMock.mock.calls.some(([url]) => String(url).endsWith('/documents'))).toBe(false)
  })

  it('PATCHes remove with the dropped id once a linked document is removed', async () => {
    currentDocuments = [{ document_id: 'd1', title: 'Manual', filename: 'manual.pdf', kind: 'file', note_type: '', source: 'operator', sort_index: 0, mime: 'application/pdf', created_at: '2026-01-12T09:30:00Z' }]
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()
    await screen.findByText('Manual')

    await removeFromItem('Manual')
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url, init]) =>
        String(url).endsWith('/api/inventory/equipment/eq-1/documents') && (init as RequestInit | undefined)?.method === 'PATCH')
      expect(call).toBeDefined()
      const body = JSON.parse(String((call?.[1] as RequestInit).body))
      expect(body.add).toEqual([])
      expect(body.remove).toEqual(['d1'])
    })
  })

  // 2026-09-25 amendment (still true under the PATCH-based diff): a picked
  // document (whatever its own MIME type) is linked as an ordinary document
  // through the picker, with no refusal.
  it('links a document picked through the picker on Save', async () => {
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    fireEvent.click(screen.getByRole('button', { name: 'Add document' }))
    fireEvent.click(screen.getByRole('button', { name: 'Pick document' }))
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url, init]) =>
        String(url).endsWith('/api/inventory/equipment/eq-1/documents') && (init as RequestInit | undefined)?.method === 'PATCH')
      expect(call).toBeDefined()
      const body = JSON.parse(String((call?.[1] as RequestInit).body)) as { add: string[]; remove: string[] }
      expect(body.add).toEqual(['picked-doc'])
      expect(body.remove).toEqual([])
    })
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('asks for confirmation before deleting and calls onDeleted once accepted', async () => {
    const onDeleted = vi.fn()
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={onDeleted} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    await openDeleteDialog()
    expect(screen.getByText('Delete "Generator"?')).toBeInTheDocument()
    expect(fetchMock.mock.calls.some(([, init]) => (init as RequestInit | undefined)?.method === 'DELETE')).toBe(false)

    await waitFor(() => expect(screen.getByRole('button', { name: 'Delete' })).not.toBeDisabled())
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }))

    await waitFor(() => expect(onDeleted).toHaveBeenCalled())
    expect(fetchMock.mock.calls.some(([, init]) => (init as RequestInit | undefined)?.method === 'DELETE')).toBe(true)
  })

  // Code-review finding: the confirmation used to say only "This removes
  // the equipment record," with no hint that deleting an item cascades
  // away its maintenance rules and service log (ADR 0138 §10 - the cascade
  // itself is by design and unchanged; the operator just deserves to see
  // the size of it first).
  it('states how many maintenance rules and log entries will be deleted with the item', async () => {
    fetchMock.mockImplementation((url: string, init?: RequestInit) => {
      const u = String(url)
      const method = init?.method ?? 'GET'
      if (u.includes('/api/inventory/maintenance/rules')) {
        return Promise.resolve({ ok: true, json: async () => ({ rules: [{ id: 'r1', description: 'Oil', status: 'ok', ...ITEM_RULE_PROVENANCE }, { id: 'r2', description: 'Belt', status: 'ok', ...ITEM_RULE_PROVENANCE }] }) })
      }
      if (u.includes('/api/inventory/open-jobs')) return Promise.resolve({ ok: true, json: async () => ({ jobs: [] }) })
      if (u.includes('/api/inventory/maintenance/log')) {
        return Promise.resolve({ ok: true, json: async () => ({ entries: [{ id: 'e1' }] }) })
      }
      if (u.match(/\/api\/inventory\/equipment\/eq-1$/) && method === 'GET') {
        return Promise.resolve({ ok: true, json: async () => ({ item: currentItem, documents: currentDocuments }) })
      }
      if (u.includes('/api/inventory/zones')) return Promise.resolve({ ok: true, json: async () => ({ zones }) })
      if (u.split('?')[0].endsWith('/dependants')) return Promise.resolve({ ok: true, json: async () => NO_DEPENDANTS })
      if (u.includes('/api/equipment-profiles')) return Promise.resolve({ ok: true, json: async () => ({ profiles, problems: [] }) })
      if (u.includes('/api/signalk/paths')) return Promise.resolve({ ok: true, json: async () => ({ paths: [] }) })
      if (u.includes('/maintenance/meter-resets')) return Promise.resolve({ ok: true, json: async () => ({ resets: [] }) })
      return Promise.resolve({ ok: false, json: async () => ({ error: 'not found' }) })
    })

    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    await openDeleteDialog()
    await screen.findByText(/2 maintenance rules and 1 service log entry/)
  })

  it('says nothing about a cascade when the item has no maintenance rules or log entries', async () => {
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    await openDeleteDialog()
    expect(screen.getByText("This removes the equipment record. It can't be undone.")).toBeInTheDocument()
  })

  // ── dependants: what uses an item, before its source goes or it is deleted ──

  const USED: EquipmentDependants = {
    item_id: 'eq-1',
    tiles: [
      { page_id: 'p1', page_name: 'Underway', tile_id: 'cluster:a', title: 'Port' },
      { page_id: 'p2', page_name: 'Wall', tile_id: 'gauge-group:b', title: 'Engines: Port' },
    ],
    roles: [{ role: 'house_bank', label: 'House bank' }],
    alarm_rules: [
      { id: 'r1', label: 'House low', kind: 'state_of_charge' },
      { id: 'r2', label: 'House critical', kind: 'state_of_charge' },
      { id: 'r3', label: 'House full', kind: 'state_of_charge' },
    ],
    features: ['Anchor auto-raise', 'Engine checks'],
    parts: [],
  }

  const putCall = () => fetchMock.mock.calls.find(([url, init]) =>
    String(url).endsWith('/api/inventory/equipment/eq-1') && (init as RequestInit | undefined)?.method === 'PUT')

  it('lists what uses the item in the delete confirmation', async () => {
    dependantsBody = USED
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    await openDeleteDialog()
    const notice = await screen.findByTestId('equipment-dependants')
    expect(notice).toHaveTextContent(
      'Used by 2 tiles (Underway: Port, Wall: Engines: Port), anchor auto-raise, engine checks, the House bank role, 3 state-of-charge alarm rules.',
    )
  })

  it('keeps Delete off until what uses the item is known, and when it cannot be read', async () => {
    let release: () => void = () => {}
    const gate = new Promise<void>((resolve) => { release = resolve })
    const base = fetchMock.getMockImplementation() as (url: string, init?: RequestInit) => Promise<unknown>
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
      if (String(url).split('?')[0].endsWith('/dependants')) {
        await gate
        return { ok: false, status: 500, json: async () => ({ error: 'store down' }) }
      }
      return base(url, init)
    })
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    await openDeleteDialog()
    expect(screen.getByText('Checking what uses this item…')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Delete' })).toBeDisabled()
    release()
    expect(await screen.findByText(/Could not check what uses this item: store down/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Delete' })).toBeDisabled()
  })

  it('asks nothing extra to delete an item that nothing uses', async () => {
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    await openDeleteDialog()
    await waitFor(() => expect(screen.getByRole('button', { name: 'Delete' })).not.toBeDisabled())
    expect(screen.queryByTestId('equipment-dependants')).not.toBeInTheDocument()
  })

  it('confirms before clearing the source of an item that something uses, and saves only once confirmed', async () => {
    currentItem = makeItem({ sources: { generator: 'electrical.generator.0' }, hour_meter_source: 'electrical.generator.0.runtime' })
    dependantsBody = USED
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    fireEvent.change(await screen.findByLabelText('Source'), { target: { value: '' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByText('Clear the source of "Generator"?')).toBeInTheDocument()
    expect(screen.getByTestId('equipment-dependants')).toHaveTextContent('Used by 2 tiles (Underway: Port, Wall: Engines: Port)')
    expect(screen.getByTestId('equipment-dependants')).toHaveTextContent('Tiles stay and show Not mapped')
    expect(putCall()).toBeUndefined()

    fireEvent.click(screen.getByRole('button', { name: 'Clear source' }))
    await waitFor(() => expect(putCall()).toBeDefined())
    expect(JSON.parse(String((putCall()?.[1] as RequestInit).body)).sources).toEqual({})
  })

  it('saves nothing when the operator backs out of clearing the source', async () => {
    currentItem = makeItem({ sources: { generator: 'electrical.generator.0' }, hour_meter_source: 'electrical.generator.0.runtime' })
    dependantsBody = USED
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    fireEvent.change(await screen.findByLabelText('Source'), { target: { value: '' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await screen.findByText('Clear the source of "Generator"?')
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))

    await waitFor(() => expect(screen.queryByText('Clear the source of "Generator"?')).not.toBeInTheDocument())
    expect(putCall()).toBeUndefined()
    // The draft is still there to save or discard.
    expect((screen.getByLabelText('Source') as HTMLSelectElement).value).toBe('')
  })

  it('confirms moving the source of an item that something uses', async () => {
    currentItem = makeItem({ sources: { generator: 'electrical.generator.7' }, hour_meter_source: 'electrical.generator.7.runtime' })
    dependantsBody = USED
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    const picker = await screen.findByLabelText('Source')
    await waitFor(() => expect(within(picker).getByRole('option', { name: 'electrical.generator.0 · stopped' })).toBeInTheDocument())
    fireEvent.change(picker, { target: { value: 'electrical.generator.0' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByText('Change the source of "Generator"?')).toBeInTheDocument()
    expect(screen.getByTestId('equipment-dependants')).toHaveTextContent('follows the item to the new source')
    fireEvent.click(screen.getByRole('button', { name: 'Change source' }))
    await waitFor(() => expect(putCall()).toBeDefined())
  })

  it('says Change, not Clear, when the own source moves to another kind of source', async () => {
    currentItem = makeItem({ sources: { generator: 'electrical.generator.7' }, hour_meter_source: 'electrical.generator.7.runtime' })
    dependantsBody = USED
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    const picker = await screen.findByLabelText('Source')
    await waitFor(() => expect(within(picker).getByRole('option', { name: /^electrical\.batteries\.0/ })).toBeInTheDocument())
    fireEvent.change(picker, { target: { value: 'electrical.batteries.0' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByText('Change the source of "Generator"?')).toBeInTheDocument()
    expect(screen.queryByText(/Clear the source of/)).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
  })

  it('saves a source change without asking when nothing uses the item, and never asks for a first mapping', async () => {
    currentItem = makeItem({ sources: { generator: 'electrical.generator.7' }, hour_meter_source: 'electrical.generator.7.runtime' })
    const { unmount } = render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()
    fireEvent.change(await screen.findByLabelText('Source'), { target: { value: '' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(putCall()).toBeDefined())
    expect(screen.queryByText(/Clear the source of/)).not.toBeInTheDocument()
    unmount()

    // Mapping an item that has no source yet takes nothing from anything.
    fetchMock.mockClear()
    currentItem = makeItem()
    dependantsBody = USED
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()
    const picker = await screen.findByLabelText('Source')
    await waitFor(() => expect(within(picker).getByRole('option', { name: 'electrical.generator.0 · stopped' })).toBeInTheDocument())
    fireEvent.change(picker, { target: { value: 'electrical.generator.0' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(putCall()).toBeDefined())
    expect(fetchMock.mock.calls.some(([url]) => String(url).split('?')[0].endsWith('/dependants'))).toBe(false)
  })

  it('does not save a source change when what uses the item cannot be checked', async () => {
    currentItem = makeItem({ sources: { generator: 'electrical.generator.7' }, hour_meter_source: 'electrical.generator.7.runtime' })
    const base = fetchMock.getMockImplementation() as (url: string, init?: RequestInit) => Promise<unknown>
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) => (
      String(url).split('?')[0].endsWith('/dependants') ? { ok: false, status: 500, json: async () => ({ error: 'store down' }) } : base(url, init)
    ))
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()
    fireEvent.change(await screen.findByLabelText('Source'), { target: { value: '' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByText(/store down/)).toBeInTheDocument()
    expect(putCall()).toBeUndefined()
  })

  // ── photos (ADR 0127) ────────────────────────────────────────────────

  // Review finding: baselineDocIds (the dirty check's own "what the server
  // has" side) was built from the RAW `documents` list GET returns, which
  // includes photo-tagged links - while docEntries (the Documents tab's own
  // list, and the other side of the same comparison) excludes them, the
  // same filtering the effect just above this component's Documents tab
  // applies. Any item with a photo was therefore permanently dirty: the two
  // sides could never agree, even with nothing actually changed.
  it('is not dirty when opening a saved item that has one photo and nothing else changes', async () => {
    currentItem = makeItem({ photo_ids: ['photo-1'] })
    currentDocuments = [
      { document_id: 'photo-1', title: '', filename: 'a.jpg', kind: 'file', note_type: '', source: 'operator', sort_index: 0, mime: 'image/jpeg', created_at: '2026-01-12T09:30:00Z' },
    ]
    const harness = testRouter()
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />, { wrapper: harness.wrapper as never })
    await waitForLoaded()
    await screen.findByText('Remove')

    // Settles to NOT dirty - the ordinary transient true along the way
    // (item loaded, draft not yet re-seeded from it - every dirty-check
    // test in this file settles past that same moment) is not what this
    // pins; a permanently mismatched baseline never settles back to false
    // at all.
    await waitFor(() => expect(harness.router.hasGuards()).toBe(false))
  })

  // 2026-09-25 amendment: the Documents tab now lists ALL of an item's
  // linked documents, photos included - the earlier "the photo never shows
  // in the Documents tab" exclusion is gone along with the photo tag
  // itself. removeSavedPhoto's setItem(updated) drops the photo from
  // item.photo_ids, but `documents` (fetched separately, at mount) still
  // carries its link until pruneDocument removes it too - without that,
  // the still-stale `documents` array would make the just-removed photo
  // look like it's STILL an ordinary linked document, and a later Save
  // that touches the link set at all would PUT it right back as one.
  it('keeps a removed photo out of the Documents tab and off the next document save', async () => {
    currentItem = makeItem({ photo_ids: ['p1'] })
    currentDocuments = [
      { document_id: 'p1', title: '', filename: 'cover.jpg', kind: 'file', note_type: '', source: 'operator', sort_index: 0, mime: 'image/jpeg', created_at: '2026-01-12T09:30:00Z' },
      { document_id: 'd1', title: 'Manual', filename: 'manual.pdf', kind: 'file', note_type: '', source: 'operator', sort_index: 0, mime: 'application/pdf', created_at: '2026-01-12T09:30:00Z' },
    ]
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()
    await screen.findByText('Manual')
    // The photo IS in the Documents tab to begin with - it's an ordinary
    // linked document too, the strip is just a view over the same links.
    // (Two matches: the doc entry's title falls back to its filename, and
    // the filename shows again underneath it.)
    expect(screen.getAllByText('cover.jpg')).toHaveLength(1)

    fireEvent.click(screen.getByText('Remove'))
    await waitFor(() => expect(fetchMock.mock.calls.some(([url, init]) =>
      String(url).endsWith('/api/inventory/equipment/eq-1/photos/p1') && (init as RequestInit | undefined)?.method === 'DELETE')).toBe(true))

    // Gone from the Documents tab after the removal - via refreshDocuments'
    // own documents-only refetch (2026-09-25 refactor: replaces
    // pruneDocument), which lands after the DELETE itself, hence waitFor
    // rather than a synchronous assertion.
    await waitFor(() => expect(screen.queryByText('cover.jpg')).not.toBeInTheDocument())

    // Touch the link set (remove the genuinely-linked Manual) and save - the
    // PATCH must name only Manual in remove, never the already-unlinked
    // photo (which this diff-based call never has to mention at all).
    await removeFromItem('Manual')
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url, init]) =>
        String(url).endsWith('/api/inventory/equipment/eq-1/documents') && (init as RequestInit | undefined)?.method === 'PATCH')
      expect(call).toBeDefined()
      const body = JSON.parse(String((call?.[1] as RequestInit).body)) as { add: string[]; remove: string[] }
      expect(body.add).toEqual([])
      expect(body.remove).toEqual(['d1'])
    })
  })

  it("POSTs a saved item's Take photo pick to /photos", async () => {
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    const file = new File(['data'], 'impeller.jpg', { type: 'image/jpeg' })
    fireEvent.change(screen.getByLabelText('Take photo'), { target: { files: [file] } })

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url, init]) =>
        String(url).endsWith('/api/inventory/equipment/eq-1/photos') && (init as RequestInit | undefined)?.method === 'POST')
      expect(call).toBeDefined()
    })
  })

  it('PUTs the reordered ids when Make cover is clicked', async () => {
    currentItem = makeItem({ photo_ids: ['p1', 'p2'] })
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    // p1 is the cover already - its own "Make cover" is disabled - so the
    // second thumbnail's (p2) is the one that actually does anything.
    fireEvent.click(screen.getAllByText('Make cover')[1])

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url, init]) =>
        String(url).endsWith('/api/inventory/equipment/eq-1/photos') && (init as RequestInit | undefined)?.method === 'PUT')
      expect(call).toBeDefined()
      const body = JSON.parse(String((call?.[1] as RequestInit).body)) as { document_ids: string[] }
      expect(body.document_ids).toEqual(['p2', 'p1'])
    })
  })

  it('DELETEs a photo when Remove is clicked', async () => {
    currentItem = makeItem({ photo_ids: ['p1'] })
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    fireEvent.click(screen.getByText('Remove'))

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url, init]) =>
        String(url).endsWith('/api/inventory/equipment/eq-1/photos/p1') && (init as RequestInit | undefined)?.method === 'DELETE')
      expect(call).toBeDefined()
    })
  })

  // ADR 0127 review finding: every photo write already gets the updated
  // item back from the server (the same shape update() applies via
  // setItem) - Make cover should use THAT rather than firing a second,
  // redundant GET afterward. 2026-09-25 refactor: Remove is different now -
  // the DELETE response updates `item` directly the same way, but the
  // Documents tab also needs `documents` (a separate field the DELETE
  // response doesn't carry) kept in sync, which is refreshDocuments' own
  // one job - so Remove DOES trigger a follow-up GET, deliberately, while
  // Make cover still does not.
  it('applies the server response directly on Make cover, and only Remove triggers a documents-only refetch', async () => {
    currentItem = makeItem({ photo_ids: ['p1', 'p2'] })
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()
    fetchMock.mockClear()

    fireEvent.click(screen.getAllByText('Make cover')[1])
    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url, init]) =>
        String(url).endsWith('/api/inventory/equipment/eq-1/photos') && (init as RequestInit | undefined)?.method === 'PUT')
      expect(call).toBeDefined()
    })

    // No bare GET /api/inventory/equipment/eq-1 after Make cover (since the
    // mount's own initial GET was just cleared) - the returned {item} is
    // applied directly instead of triggering a refetch.
    const getEq1AfterMakeCover = fetchMock.mock.calls.filter(([url, init]) =>
      String(url).endsWith('/api/inventory/equipment/eq-1') && ((init as RequestInit | undefined)?.method ?? 'GET') === 'GET')
    expect(getEq1AfterMakeCover).toHaveLength(0)

    fetchMock.mockClear()
    fireEvent.click(screen.getAllByText('Remove')[0])
    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([, init]) =>
        (init as RequestInit | undefined)?.method === 'DELETE')
      expect(call).toBeDefined()
    })

    // Remove DOES follow up with a documents-only GET (refreshDocuments).
    await waitFor(() => {
      const getEq1AfterRemove = fetchMock.mock.calls.filter(([url, init]) =>
        String(url).endsWith('/api/inventory/equipment/eq-1') && ((init as RequestInit | undefined)?.method ?? 'GET') === 'GET')
      expect(getEq1AfterRemove.length).toBeGreaterThan(0)
    })
  })

  // ADR 0127 review finding: uploadPhotosToSavedItem `break`s on the first
  // failure, so the remaining files never even get tried and are never
  // offered for Retry - unlike the new-draft path, which tries every file
  // and queues each failure. Also proves bug #5's fix for THIS call site:
  // the strip reflects the two successful uploads rather than staying
  // stuck on a stale refresh().
  it('tries every file when adding several photos to a saved item, queuing only the failure for Retry', async () => {
    currentItem = makeItem({ photo_ids: [] })
    failingPhotoUploadNames.add('b.jpg')
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    const fileA = new File(['a'], 'a.jpg', { type: 'image/jpeg' })
    const fileB = new File(['b'], 'b.jpg', { type: 'image/jpeg' })
    const fileC = new File(['c'], 'c.jpg', { type: 'image/jpeg' })
    fireEvent.change(screen.getByLabelText('Add from library'), { target: { files: [fileA, fileB, fileC] } })

    // All three tried, in order - b.jpg failing must not stop c.jpg.
    await waitFor(() => expect(uploadedPhotoOrder).toEqual(['a.jpg', 'b.jpg', 'c.jpg']))
    await screen.findByText("1 of 3 photos didn't upload: upload failed: b.jpg")
    // a.jpg and c.jpg made it onto the item - the strip isn't stuck empty.
    await waitFor(() => expect(screen.getAllByText('Remove')).toHaveLength(2))

    failingPhotoUploadNames.clear()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))

    await waitFor(() => expect(uploadedPhotoOrder).toEqual(['a.jpg', 'b.jpg', 'c.jpg', 'b.jpg']))
    await waitFor(() => expect(screen.queryByText(/didn't upload/)).not.toBeInTheDocument())
    await waitFor(() => expect(screen.getAllByText('Remove')).toHaveLength(3))
  })

  // Final pre-release review finding: the editor stays mounted across
  // Back/Forward, and failed photo uploads were held with no record of which
  // item they belonged to - item B showed item A's "didn't upload" notice,
  // and Retry filed A's photo on B.
  it('keeps a failed photo upload with its own item: another item neither shows it nor retries it', async () => {
    currentItem = makeItem({ photo_ids: [] })
    failingPhotoUploadNames.add('b.jpg')
    const props = { onBack: vi.fn(), onCreated: vi.fn(), onDeleted: vi.fn(), onDiscarded: vi.fn() }
    const { rerender } = render(<EquipmentEditor id="eq-1" {...props} />)
    await waitForLoaded()

    fireEvent.change(screen.getByLabelText('Add from library'), { target: { files: [new File(['b'], 'b.jpg', { type: 'image/jpeg' })] } })
    await screen.findByText(/didn't upload/)

    currentItem = makeItem({ id: 'eq-2', name: 'Item B', photo_ids: [] })
    rerender(<EquipmentEditor id="eq-2" {...props} />)
    await screen.findByDisplayValue('Item B')

    expect(screen.queryByText(/didn't upload/)).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Retry' })).not.toBeInTheDocument()
  })

  // Final pre-release review finding: the failed-upload list held one item
  // at a time, so a failure on item B replaced item A's and A's photos were
  // lost with no prompt.
  it('keeps each item\'s failed photo uploads when another item\'s upload also fails', async () => {
    currentItem = makeItem({ photo_ids: [] })
    failingPhotoUploadNames.add('a.jpg')
    failingPhotoUploadNames.add('b.jpg')
    const props = { onBack: vi.fn(), onCreated: vi.fn(), onDeleted: vi.fn(), onDiscarded: vi.fn() }
    const { rerender } = render(<EquipmentEditor id="eq-1" {...props} />)
    await waitForLoaded()
    fireEvent.change(screen.getByLabelText('Add from library'), { target: { files: [new File(['a'], 'a.jpg', { type: 'image/jpeg' })] } })
    await screen.findByText("1 of 1 photo didn't upload: upload failed: a.jpg")

    currentItem = makeItem({ id: 'eq-2', name: 'Item B', photo_ids: [] })
    rerender(<EquipmentEditor id="eq-2" {...props} />)
    await screen.findByDisplayValue('Item B')
    fireEvent.change(screen.getByLabelText('Add from library'), { target: { files: [new File(['b'], 'b.jpg', { type: 'image/jpeg' })] } })
    await screen.findByText("1 of 1 photo didn't upload: upload failed: b.jpg")

    currentItem = makeItem({ photo_ids: [] })
    rerender(<EquipmentEditor id="eq-1" {...props} />)
    await screen.findByText("1 of 1 photo didn't upload: upload failed: a.jpg")
    expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument()
  })

  // ADR 0127 review finding: the photo row was empty after creating an item
  // with photos - useEquipmentItem's own GET for the newly created id (the
  // id-change effect) can land BEFORE the photo uploads that follow it in
  // performSave finish, and nothing ever applied the uploads' own returned
  // item afterward. Deliberately holds that GET open (rather than trusting
  // the mock's natural timing, which doesn't reliably reproduce the race
  // either way) so this proves the strip comes from the uploads' own
  // responses, not from that GET landing to already show the finished
  // state.
  it('shows both uploaded photos even while the id-change GET is still in flight', async () => {
    const onCreated = vi.fn()
    let resolveGetNew!: (value: { ok: boolean; json: () => Promise<unknown> }) => void
    const withoutRace = fetchMock.getMockImplementation()!
    fetchMock.mockImplementation((url: string, init?: RequestInit) => {
      const u = String(url)
      const method = init?.method ?? 'GET'
      if (u.endsWith('/api/inventory/equipment/eq-new') && method === 'GET') {
        return new Promise((resolve) => { resolveGetNew = resolve })
      }
      return withoutRace(url, init)
    })

    render(<DraftHarness onCreatedSpy={onCreated} />)
    await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue(''))

    const fileA = new File(['a'], 'a.jpg', { type: 'image/jpeg' })
    const fileB = new File(['b'], 'b.jpg', { type: 'image/jpeg' })
    fireEvent.change(screen.getByLabelText('Add from library'), { target: { files: [fileA, fileB] } })
    await waitFor(() => expect(screen.getAllByText('Remove')).toHaveLength(2))

    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Spare impeller' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(onCreated).toHaveBeenCalledWith('eq-new'))
    await waitFor(() => expect(uploadedPhotoOrder).toEqual(['a.jpg', 'b.jpg']))

    // The id-change GET is STILL pending here - the strip must already show
    // both photos from the uploads' own returned item, not from that GET.
    await waitFor(() => expect(screen.getAllByText('Remove')).toHaveLength(2))

    resolveGetNew({ ok: true, json: async () => ({ item: currentItem, documents: currentDocuments }) })
  })

  // The precise "GET starts before the uploads, resolves after them" race
  // (setItem's own seqRef bump, so that late reply is discarded) is
  // deterministic only at the hook level, where the id-change GET's start
  // and each upload's own setItem can be sequenced exactly - see
  // use-inventory.test.ts's own "discards a slow GET..." test. This
  // component-level suite proves the strip is right while that GET is
  // in flight (the test above); forcing the GET to start before a mocked
  // photo upload resolves, without an artificial delay that would just be
  // testing jsdom's own scheduling, isn't reliable here.

  // Mirrors how InventoryPanel/App.tsx actually wire onCreated - id starts
  // null and flips to the server-assigned id once Save's create succeeds,
  // WITHOUT unmounting EquipmentEditor (same component instance, only the
  // `id` prop changes) - the exact transition the plan's own Retry
  // scenario depends on (this component's local photo-failure state has
  // to survive it). A bare `render(<EquipmentEditor id={null} .../>)` with
  // a plain vi.fn() onCreated would never actually make that transition
  // happen, which is why this harness exists rather than every draft test
  // reaching for it directly.
  function DraftHarness({ onCreatedSpy }: { onCreatedSpy: (id: string) => void }) {
    const [id, setId] = useState<string | null>(null)
    return (
      <EquipmentEditor
        id={id}
        onBack={vi.fn()}
        onCreated={(newId) => { onCreatedSpy(newId); setId(newId) }}
        onDeleted={vi.fn()} onDiscarded={vi.fn()}
      />
    )
  }

  it('creates the item then uploads two draft photos in order', async () => {
    const onCreated = vi.fn()
    render(<DraftHarness onCreatedSpy={onCreated} />)
    await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue(''))

    const fileA = new File(['a'], 'a.jpg', { type: 'image/jpeg' })
    const fileB = new File(['b'], 'b.jpg', { type: 'image/jpeg' })
    fireEvent.change(screen.getByLabelText('Add from library'), { target: { files: [fileA, fileB] } })
    await waitFor(() => expect(screen.getAllByText('Remove')).toHaveLength(2))

    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Spare impeller' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(onCreated).toHaveBeenCalledWith('eq-new'))
    await waitFor(() => expect(uploadedPhotoOrder).toEqual(['a.jpg', 'b.jpg']))
  })

  // 2026-09-25 amendment: a byte-identical upload is no longer refused with
  // a 409 - the server links the existing document and returns 200/201
  // like any other successful upload, so it shows up on the strip exactly
  // like a fresh upload would, no notice and no Retry queue involved.
  it('a duplicate upload links successfully with no refusal notice', async () => {
    currentItem = makeItem({ photo_ids: [] })
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    const file = new File(['a'], 'a.jpg', { type: 'image/jpeg' })
    fireEvent.change(screen.getByLabelText('Add from library'), { target: { files: [file] } })

    await waitFor(() => expect(screen.getByText('Remove')).toBeInTheDocument())
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Retry' })).not.toBeInTheDocument()
  })

  it('shows Retry after a partial upload failure, and Retry re-sends only that one photo', async () => {
    failingPhotoUploadNames.add('b.jpg')
    const onCreated = vi.fn()
    render(<DraftHarness onCreatedSpy={onCreated} />)
    await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue(''))

    const fileA = new File(['a'], 'a.jpg', { type: 'image/jpeg' })
    const fileB = new File(['b'], 'b.jpg', { type: 'image/jpeg' })
    fireEvent.change(screen.getByLabelText('Add from library'), { target: { files: [fileA, fileB] } })
    await waitFor(() => expect(screen.getAllByText('Remove')).toHaveLength(2))

    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Spare impeller' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(onCreated).toHaveBeenCalledWith('eq-new'))
    await screen.findByText("Saved, but 1 of 2 photos didn't upload: upload failed: b.jpg")
    expect(uploadedPhotoOrder).toEqual(['a.jpg', 'b.jpg'])

    failingPhotoUploadNames.clear() // the retry itself succeeds
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))

    await waitFor(() => expect(uploadedPhotoOrder).toEqual(['a.jpg', 'b.jpg', 'b.jpg']))
    await waitFor(() => expect(screen.queryByText(/didn't upload/)).not.toBeInTheDocument())
  })

  // finding 9 (pre-release review): the bin page's "Full item" pre-sets a
  // brand new draft's zone/bin (initialZoneId/initialBinId) - the baseline
  // this draft compares against must ALSO carry them, or draftDirty reads
  // true the instant the form opens, with nothing yet typed.
  it('is not dirty when a "Full item" draft opens with a pre-set zone and bin', async () => {
    const harness = testRouter()
    render(
      <EquipmentEditor
        id={null}
        onBack={vi.fn()}
        onCreated={vi.fn()}
        onDeleted={vi.fn()} onDiscarded={vi.fn()}
        initialZoneId="z1"
        initialBinId="b1"
      />,
      { wrapper: harness.wrapper as never },
    )
    await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue(''))
    await waitFor(() => expect(screen.getByRole('combobox', { name: 'Zone' })).toHaveTextContent('Engine room (stbd)'))

    expect(harness.router.hasGuards()).toBe(false)
  })

  // finding 8 (pre-release review): photos still waiting for Retry on the
  // OPEN item are unsaved work for the leave guard - routed through
  // the work kind (Leave/Stay wording, with a detail), not the dirty kind
  // (which would give the Save-and-Continue wording bin-quick-add's own
  // identical case deliberately avoids for this failure).
  it('holds a move away over a failed photo upload on the open item, with Leave/Stay wording', async () => {
    failingPhotoUploadNames.add('a.jpg')
    const harness = testRouter('/inventory/equipment/eq-1')
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />, { wrapper: harness.wrapper as never })
    await waitForLoaded()

    const file = new File(['a'], 'a.jpg', { type: 'image/jpeg' })
    fireEvent.change(screen.getByLabelText('Add from library'), { target: { files: [file] } })
    await screen.findByText(/didn't upload/)

    act(() => { harness.router.navigate({ panel: 'anchor-watch' }) })
    expect(harness.router.getSnapshot().pending).toMatchObject({
      kind: 'quick-add-work',
      detail: "1 photo for Generator hasn't uploaded yet.",
    })
    act(() => { harness.router.cancelPending() })

    failingPhotoUploadNames.clear()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    await waitFor(() => expect(screen.queryByText(/didn't upload/)).not.toBeInTheDocument())
    expect(harness.router.hasGuards()).toBe(false)
  })

  // finding 10 (pre-release review): a photo that fails to DOWNSCALE used to
  // be queued holding the original, full-size File, and Retry re-sent that
  // original as-is - never downscaling it - straight past the size limit
  // downscaling exists to enforce. Retry must downscale it again first.
  it('re-downscales a photo that failed to downscale before Retry uploads it', async () => {
    currentItem = makeItem({ photo_ids: [] })
    vi.mocked(downscaleAll).mockImplementationOnce(async (files: File[]) =>
      files.map((file) => ({ file, result: { ok: false, error: 'canvas failed' } })))

    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    const file = new File(['a'], 'a.jpg', { type: 'image/jpeg' })
    fireEvent.change(screen.getByLabelText('Add from library'), { target: { files: [file] } })
    await screen.findByText("1 of 1 photo didn't upload: canvas failed")
    // Nothing was ever uploaded - the downscale failure never reached the
    // network at all.
    expect(uploadedPhotoOrder).toEqual([])

    vi.mocked(downscaleImage).mockClear()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))

    // downscaleImage (not downscaleAll - Retry re-downscales one photo at a
    // time) is what actually retries the failure that happened.
    await waitFor(() => expect(downscaleImage).toHaveBeenCalledTimes(1))
    await waitFor(() => expect(uploadedPhotoOrder).toEqual(['a.jpg']))
    await waitFor(() => expect(screen.queryByText(/didn't upload/)).not.toBeInTheDocument())
  })

  // finding 10, the "still fails" half: a photo that fails to downscale
  // AGAIN on Retry stays queued with that error and is never uploaded as
  // the raw original.
  it('keeps a photo queued, never uploaded raw, when Retry also fails to downscale it', async () => {
    currentItem = makeItem({ photo_ids: [] })
    vi.mocked(downscaleAll).mockImplementationOnce(async (files: File[]) =>
      files.map((file) => ({ file, result: { ok: false, error: 'canvas failed' } })))
    vi.mocked(downscaleImage).mockRejectedValueOnce(new Error('still cannot downscale'))

    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    const file = new File(['a'], 'a.jpg', { type: 'image/jpeg' })
    fireEvent.change(screen.getByLabelText('Add from library'), { target: { files: [file] } })
    await screen.findByText("1 of 1 photo didn't upload: canvas failed")

    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))

    await screen.findByText("Saved, but 1 photo didn't upload: still cannot downscale")
    expect(uploadedPhotoOrder).toEqual([])
  })

  // ── delete confirm dialog (2026-09-25 amendment) ─────────────────────────

  it('shows no "Also delete" checkbox when the item has no exclusive photos', async () => {
    currentItem = makeItem({ photo_ids: [], exclusive_photo_ids: [] })
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    await openDeleteDialog()
    expect(screen.queryByText(/Also delete/)).not.toBeInTheDocument()
  })

  it('shows the "Also delete N photos" checkbox, off by default, when the item has exclusive photos', async () => {
    currentItem = makeItem({ photo_ids: ['p1', 'p2'], exclusive_photo_ids: ['p1'] })
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    await openDeleteDialog()
    expect(screen.getByText('Also delete 1 photo only this item uses')).toBeInTheDocument()
    expect(screen.getByRole('checkbox')).not.toBeChecked()
  })

  it('sends delete_photos=true only when the checkbox is checked', async () => {
    currentItem = makeItem({ photo_ids: ['p1'], exclusive_photo_ids: ['p1'] })
    const onDeleted = vi.fn()
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={onDeleted} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    await openDeleteDialog()
    // The Checkbox component (Base UI) exposes role="checkbox" on a
    // non-form <span> and drives the actual toggle through a real, visually
    // hidden <input type="checkbox"> sibling - that hidden input is what a
    // plain fireEvent.click needs to land on for jsdom's native checkbox
    // activation behavior (toggling .checked, firing 'change') to run at all.
    // The Checkbox component (Base UI) exposes role="checkbox" on a
    // non-form <span> and drives the actual toggle through a real, visually
    // hidden <input type="checkbox"> sibling - a plain fireEvent.click needs
    // to land on THAT hidden input for jsdom's native checkbox activation
    // behavior (toggling .checked, firing 'change') to run. Scoped to the
    // checkbox span's own parent - the form's unrelated "Verified aboard"
    // Switch is ALSO backed by an input[type=checkbox], so an unscoped
    // document-wide query can find the wrong one.
    const checkboxSpan = screen.getByRole('checkbox')
    const hiddenInput = checkboxSpan.parentElement!.querySelector('input[type="checkbox"]') as HTMLInputElement
    fireEvent.click(hiddenInput)
    expect(hiddenInput).toBeChecked()
    await waitFor(() => expect(screen.getByRole('button', { name: 'Delete' })).not.toBeDisabled())
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }))

    await waitFor(() => expect(onDeleted).toHaveBeenCalled())
    expect(deletedWithPhotos).toBe(true)
  })

  it('does not send delete_photos when the checkbox is left unchecked', async () => {
    currentItem = makeItem({ photo_ids: ['p1'], exclusive_photo_ids: ['p1'] })
    const onDeleted = vi.fn()
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={onDeleted} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    await openDeleteDialog()
    await waitFor(() => expect(screen.getByRole('button', { name: 'Delete' })).not.toBeDisabled())
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }))

    await waitFor(() => expect(onDeleted).toHaveBeenCalled())
    expect(deletedWithPhotos).toBe(false)
  })

  // Finding 3 (review): the delete dialog's checkbox names a COUNT, with
  // nothing to show which pictures that count actually means - showing
  // small thumbnails of exactly the deletable photos, once the box is
  // ticked, is what lets the operator actually recognise them before
  // confirming a delete that takes them along with the item.
  it('shows a thumbnail for each exclusive photo once the "Also delete" checkbox is ticked', async () => {
    currentItem = makeItem({ photo_ids: ['p1', 'p2'], exclusive_photo_ids: ['p1', 'p2'] })
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()

    await openDeleteDialog()
    // No thumbnails before the box is ticked.
    expect(screen.queryByRole('img', { name: /photo to delete/i })).not.toBeInTheDocument()

    const checkboxSpan = screen.getByRole('checkbox')
    const hiddenInput = checkboxSpan.parentElement!.querySelector('input[type="checkbox"]') as HTMLInputElement
    fireEvent.click(hiddenInput)

    const thumbs = screen.getAllByRole('img', { name: /photo to delete/i })
    expect(thumbs).toHaveLength(2)
    expect(thumbs.map((img) => img.getAttribute('src'))).toEqual(
      expect.arrayContaining([expect.stringContaining('/api/documents/p1/content'), expect.stringContaining('/api/documents/p2/content')]),
    )
    // Beside the box, not its description: twelve photos would read out twelve times.
    expect(checkboxSpan).not.toHaveAccessibleDescription(/Photo to delete/)
    expect(thumbs[0].parentElement).toHaveClass('pl-7')
  })

  // ── photo strip: unlink vs. "Remove and delete" (2026-09-25 amendment) ──

  // Documents-save review: a photo staged for removal in the Documents tab
  // and then removed from the photo strip stayed counted as a pending
  // change, so the editor read unsaved with nothing left to save.
  it('is not left unsaved when a photo staged for removal is then removed from the strip', async () => {
    currentItem = makeItem({ photo_ids: ['p1'], exclusive_photo_ids: [] })
    currentDocuments = [{ document_id: 'p1', title: 'Pump label', filename: 'pump.jpg', kind: 'file', note_type: '', source: 'operator', sort_index: 0, mime: 'image/jpeg', created_at: '2026-01-12T09:30:00Z' }]
    const harness = testRouter()
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />, { wrapper: harness.wrapper as never })
    await waitForLoaded()
    await removeFromItem('Pump label')
    await waitFor(() => expect(harness.router.hasGuards()).toBe(true))

    fireEvent.click(screen.getByText('Remove'))
    await waitFor(() => expect(harness.router.hasGuards()).toBe(false))
  })

  // Documents-save review: the documents reload after a photo write
  // swallowed its failures, leaving a removed photo listed with no error.
  it('shows an error when the documents list cannot be reloaded after a photo write', async () => {
    currentItem = makeItem({ photo_ids: ['p1'], exclusive_photo_ids: [] })
    currentDocuments = [{ document_id: 'p1', title: 'Pump label', filename: 'pump.jpg', kind: 'file', note_type: '', source: 'operator', sort_index: 0, mime: 'image/jpeg', created_at: '2026-01-12T09:30:00Z' }]
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()
    await screen.findByText('Remove')

    failItemGetsWith = 'database is locked'
    fireEvent.click(screen.getByText('Remove'))

    await screen.findByText(/database is locked/)
  })

  it('offers only a plain Remove for a photo that is not exclusive', async () => {
    currentItem = makeItem({ photo_ids: ['p1'], exclusive_photo_ids: [] })
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()
    await screen.findByText('Remove')

    expect(screen.queryByText('Remove and delete')).not.toBeInTheDocument()
  })

  // Finding 1 (review, originally against the whole-set PUT): a photo
  // uploaded earlier in the session updated item.photo_ids but not the
  // Documents tab's own docEntries/baseline - the next Documents-tab save
  // PUT the whole link set, and that set lacked the new photo, so its link
  // was deleted even though the upload itself had already succeeded
  // server-side. The PATCH-based diff removes the failure mode outright:
  // the earlier-uploaded photo is never named in add at all, since it's
  // already linked and untouched by this save - only the genuinely new
  // picked document is.
  it('keeps an earlier-uploaded photo linked when the Documents tab is saved afterward', async () => {
    currentItem = makeItem({ photo_ids: [] })
    const harness = testRouter()
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />, { wrapper: harness.wrapper as never })
    await waitForLoaded()

    const file = new File(['a'], 'a.jpg', { type: 'image/jpeg' })
    fireEvent.change(screen.getByLabelText('Add from library'), { target: { files: [file] } })
    await waitFor(() => expect(screen.getByText('Remove')).toBeInTheDocument())

    // Uploading a photo alone must not make the editor dirty.
    fireEvent.click(screen.getByRole('button', { name: 'Add document' }))
    fireEvent.click(screen.getByRole('button', { name: 'Pick document' }))
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url, init]) =>
        String(url).endsWith('/api/inventory/equipment/eq-1/documents') && (init as RequestInit | undefined)?.method === 'PATCH')
      expect(call).toBeDefined()
      const body = JSON.parse(String((call?.[1] as RequestInit).body)) as { add: string[]; remove: string[] }
      // The photo, already linked server-side the instant it uploaded, is
      // never restated here - only the genuinely new picked document is.
      expect(body.add).toEqual(['picked-doc'])
      expect(body.remove).toEqual([])
    })
    // Still on the strip after the save.
    await waitFor(() => expect(screen.getByText('Remove')).toBeInTheDocument())
    await waitFor(() => expect(harness.router.hasGuards()).toBe(false))
  })

  // Mirrors the test above, but through the create (id === null -> created)
  // flow rather than an already-saved item - the created item's own photos
  // must never be restated in `add` either, the same "already linked,
  // never touched by this save" reasoning.
  it('POSTs a new item with photos, then PATCHes only the added document on Save - never the created photo', async () => {
    const onCreated = vi.fn()
    render(<DraftHarness onCreatedSpy={onCreated} />)
    await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue(''))

    const file = new File(['a'], 'a.jpg', { type: 'image/jpeg' })
    fireEvent.change(screen.getByLabelText('Add from library'), { target: { files: [file] } })
    await waitFor(() => expect(screen.getAllByText('Remove')).toHaveLength(1))

    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Spare impeller' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(onCreated).toHaveBeenCalledWith('eq-new'))
    await waitFor(() => expect(uploadedPhotoOrder).toEqual(['a.jpg']))
    await screen.findByRole('button', { name: 'Add document' })

    fireEvent.click(screen.getByRole('button', { name: 'Add document' }))
    fireEvent.click(screen.getByRole('button', { name: 'Pick document' }))
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url, init]) =>
        String(url).endsWith('/api/inventory/equipment/eq-new/documents') && (init as RequestInit | undefined)?.method === 'PATCH')
      expect(call).toBeDefined()
      const body = JSON.parse(String((call?.[1] as RequestInit).body)) as { add: string[]; remove: string[] }
      expect(body.add).toEqual(['picked-doc'])
      expect(body.remove).toEqual([])
    })
  })

  // The Documents tab's own X button (as opposed to the photo strip's own
  // Remove) unlinks a photo that is ALREADY saved server-side - unlike
  // removing a still-pending add, this genuinely has to go in `remove`.
  it('PATCHes remove when an uploaded photo is removed from the Documents tab (not the photo strip), and clears dirty', async () => {
    currentItem = makeItem({ photo_ids: [] })
    const harness = testRouter()
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />, { wrapper: harness.wrapper as never })
    await waitForLoaded()

    const file = new File(['a'], 'a.jpg', { type: 'image/jpeg' })
    fireEvent.change(screen.getByLabelText('Add from library'), { target: { files: [file] } })
    await waitFor(() => expect(screen.getByText('Remove')).toBeInTheDocument())
    // Wait for the documents-only refetch to land, so the photo shows in
    // the Documents tab (title falls back to filename, twice - the entry's
    // own title line and the filename line beneath it).
    await waitFor(() => expect(screen.getAllByText('a.jpg')).toHaveLength(1))

    await removeFromItem('a.jpg')
    expect(harness.router.hasGuards()).toBe(true)

    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url, init]) =>
        String(url).endsWith('/api/inventory/equipment/eq-1/documents') && (init as RequestInit | undefined)?.method === 'PATCH')
      expect(call).toBeDefined()
      const body = JSON.parse(String((call?.[1] as RequestInit).body)) as { add: string[]; remove: string[] }
      expect(body.add).toEqual([])
      expect(body.remove).toEqual(['photo-1'])
    })
    await waitFor(() => expect(harness.router.hasGuards()).toBe(false))
  })

  it('is not dirty when the editor mounts fresh on a saved item', async () => {
    const harness = testRouter()
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />, { wrapper: harness.wrapper as never })
    await waitForLoaded()
    await waitFor(() => expect(harness.router.hasGuards()).toBe(false))
  })

  // Bug #3 in the workaround this pending-diff model replaces: an effect
  // ordering trap where extras staged on item A leaked into item B once the
  // editor switched ids without remounting. The render-time reset
  // (`pendingForId !== id`) is what this proves - it lands in the SAME
  // commit as the id change, not a later effect.
  //
  // ADR 0142 amendment: this used to prove the negative (no leaked PATCH) by
  // Saving a completely undirtied B - which only worked because Save was a
  // plain, always-rendered button. Now that Save lives in the dirty-gated
  // SaveBar, the STRONGER property is available and checked first: B isn't
  // dirty at all once the switch lands, so the bar isn't even there to
  // click. The original PATCH-leak assertion still runs afterward, on a
  // field dirtied deliberately, so a save that DOES happen from here is
  // still proven clean.
  it('clears pending document adds/removes staged on one item when switching to a different item, leaving the new item undirtied', async () => {
    currentDocuments = [{ document_id: 'd1', title: 'Manual', filename: 'manual.pdf', kind: 'file', note_type: '', source: 'operator', sort_index: 0, mime: 'application/pdf', created_at: '2026-01-12T09:30:00Z' }]
    const props = { onBack: vi.fn(), onCreated: vi.fn(), onDeleted: vi.fn(), onDiscarded: vi.fn() }
    const { rerender } = render(<EquipmentEditor id="eq-1" {...props} />)
    await waitForLoaded()
    await screen.findByText('Manual')

    // Stage a remove and an add on item A, but never save either.
    await removeFromItem('Manual')
    fireEvent.click(screen.getByRole('button', { name: 'Add document' }))
    fireEvent.click(screen.getByRole('button', { name: 'Pick document' }))
    await waitFor(() => expect(screen.getAllByText('engine.jpg')).toHaveLength(1))

    currentItem = makeItem({ id: 'eq-2', name: 'Item B' })
    currentDocuments = [{ document_id: 'd2', title: 'Spec sheet', filename: 'spec.pdf', kind: 'file', note_type: '', source: 'operator', sort_index: 0, mime: 'application/pdf', created_at: '2026-01-12T09:30:00Z' }]
    rerender(<EquipmentEditor id="eq-2" {...props} />)
    await screen.findByDisplayValue('Item B')
    await screen.findByText('Spec sheet')

    // Neither A's pending add nor its pending (but never saved) removal of
    // Manual leaked onto B - B shows only its own actual document...
    expect(screen.queryByText('engine.jpg')).not.toBeInTheDocument()
    expect(screen.queryByText('Manual')).not.toBeInTheDocument()
    // ...and the stronger property: B reads completely undirtied by A's
    // staged-but-unsaved changes, so the save bar isn't even showing.
    expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()

    // A save that DOES happen from here - one field dirtied on B, deliberately
    // this time - still carries nothing stale in its documents PATCH.
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Item B renamed' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(fetchMock.mock.calls.some(([url, init]) =>
      String(url).endsWith('/api/inventory/equipment/eq-2') && (init as RequestInit | undefined)?.method === 'PUT')).toBe(true))
    expect(fetchMock.mock.calls.some(([url, init]) =>
      String(url).endsWith('/documents') && (init as RequestInit | undefined)?.method === 'PATCH')).toBe(false)
  })

  // The precise cross-item race: a photo write for item A can resolve AFTER
  // the operator has already switched to item B (Back/Forward without
  // remounting) - refreshDocuments' own idRef guard (mirroring setItem's)
  // must drop that late response rather than write A's document onto B's
  // open record.
  //
  // ADR 0142 amendment: same stronger-property rewrite as the test above -
  // proves B isn't dirty (no save bar) before proving a deliberate save
  // from there still carries nothing stale.
  it('drops a documents-only refetch for an item the operator has since switched away from, leaving the new item undirtied', async () => {
    const itemA = makeItem({ id: 'eq-1', name: 'Item A', photo_ids: [] })
    const itemB = makeItem({ id: 'eq-2', name: 'Item B', photo_ids: [] })
    const itemsById: Record<string, EquipmentItem> = { 'eq-1': itemA, 'eq-2': itemB }
    const docsByItem: Record<string, EquipmentDocument[]> = { 'eq-1': [], 'eq-2': [] }

    let resolveUpload!: (value: { ok: boolean; status: number; json: () => Promise<unknown> }) => void
    const withoutRace = fetchMock.getMockImplementation()!
    fetchMock.mockImplementation((url: string, init?: RequestInit) => {
      const u = String(url)
      const method = init?.method ?? 'GET'
      const getMatch = u.match(/\/api\/inventory\/equipment\/([^/]+)$/)
      if (getMatch && method === 'GET') {
        const targetId = getMatch[1]
        return Promise.resolve({ ok: true, json: async () => ({ item: itemsById[targetId], documents: docsByItem[targetId] }) })
      }
      if (u.endsWith('/api/inventory/equipment/eq-1/photos') && method === 'POST') {
        return new Promise((resolve) => { resolveUpload = resolve })
      }
      return withoutRace(url, init)
    })

    const props = { onBack: vi.fn(), onCreated: vi.fn(), onDeleted: vi.fn(), onDiscarded: vi.fn() }
    const { rerender } = render(<EquipmentEditor id="eq-1" {...props} />)
    await screen.findByDisplayValue('Item A')

    fireEvent.change(screen.getByLabelText('Add from library'), { target: { files: [new File(['a'], 'a.jpg', { type: 'image/jpeg' })] } })

    rerender(<EquipmentEditor id="eq-2" {...props} />)
    await screen.findByDisplayValue('Item B')

    const getCallsForA = () => fetchMock.mock.calls.filter(([url, init]) =>
      String(url).endsWith('/api/inventory/equipment/eq-1') && ((init as RequestInit | undefined)?.method ?? 'GET') === 'GET')
    const getsBeforeResolve = getCallsForA().length

    itemsById['eq-1'] = { ...itemA, photo_ids: ['photo-a'] }
    docsByItem['eq-1'] = [{ document_id: 'photo-a', title: '', filename: 'a.jpg', kind: 'file', note_type: '', source: 'operator', sort_index: 0, mime: 'image/jpeg', created_at: '2026-01-12T09:30:00Z' }]
    resolveUpload({ ok: true, status: 201, json: async () => ({ item: itemsById['eq-1'] }) })

    await waitFor(() => expect(getCallsForA().length).toBeGreaterThan(getsBeforeResolve))

    // B's Documents tab must never show A's photo...
    expect(screen.queryByText('a.jpg')).not.toBeInTheDocument()
    // ...and the stronger property: B reads completely undirtied by the
    // race, so the save bar isn't even showing.
    expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()

    // A save that DOES happen from here - one field dirtied on B, deliberately
    // this time - still carries nothing stale in its documents PATCH.
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Item B renamed' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(fetchMock.mock.calls.some(([url, init]) =>
      String(url).endsWith('/api/inventory/equipment/eq-2') && (init as RequestInit | undefined)?.method === 'PUT')).toBe(true))
    expect(fetchMock.mock.calls.some(([url, init]) =>
      String(url).endsWith('/documents') && (init as RequestInit | undefined)?.method === 'PATCH')).toBe(false)
  })

  it('uploading a photo alone does not make the editor dirty', async () => {
    currentItem = makeItem({ photo_ids: [] })
    const harness = testRouter()
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />, { wrapper: harness.wrapper as never })
    await waitForLoaded()

    const file = new File(['a'], 'a.jpg', { type: 'image/jpeg' })
    fireEvent.change(screen.getByLabelText('Add from library'), { target: { files: [file] } })
    await waitFor(() => expect(screen.getByText('Remove')).toBeInTheDocument())

    expect(harness.router.hasGuards()).toBe(false)
  })

  it('offers "Remove and delete" alongside Remove for an exclusive photo, and it sends ?delete=true', async () => {
    currentItem = makeItem({ photo_ids: ['p1'], exclusive_photo_ids: ['p1'] })
    render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
    await waitForLoaded()
    await screen.findByText('Remove and delete')

    fireEvent.click(screen.getByText('Remove and delete'))

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url, init]) =>
        String(url).includes('/api/inventory/equipment/eq-1/photos/p1') && (init as RequestInit | undefined)?.method === 'DELETE')
      expect(call).toBeDefined()
      expect(String(call?.[0])).toContain('delete=true')
    })
  })

  // Documents section as a ResourceList (ADR 0142): media, title, date, type
  // badge and a menu, with the viewer drawer behind Open.
  describe('Documents list', () => {
    const pdf = { document_id: 'd1', title: 'Manual', filename: 'manual.pdf', kind: 'file', note_type: '', source: 'operator', sort_index: 0, mime: 'application/pdf', created_at: '2026-01-12T12:00:00Z' }
    const image = { document_id: 'p1', title: '', filename: 'pump.jpg', kind: 'file', note_type: '', source: 'operator', sort_index: 0, mime: 'image/jpeg', created_at: '2026-01-13T12:00:00Z' }

    it('lists each linked document with title, upload date and a type badge', async () => {
      currentDocuments = [pdf, image]
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      const list = await screen.findByRole('list', { name: 'Documents' })
      const items = within(list).getAllByRole('listitem')
      expect(items).toHaveLength(2)
      const manual = items.find((li) => within(li).queryByText('Manual'))!
      expect(within(manual).getByText('PDF')).toBeInTheDocument()
      expect(within(manual).getByText(/Jan 2026/)).toBeInTheDocument()
      // No title: falls back to the filename.
      const photo = items.find((li) => within(li).queryByText('pump.jpg'))!
      expect(within(photo).getByText('JPG')).toBeInTheDocument()
    })

    it('shows a lazy thumbnail for an image and a file icon for anything else', async () => {
      currentDocuments = [pdf, image]
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      const list = await screen.findByRole('list', { name: 'Documents' })
      const imgs = Array.from(list.querySelectorAll('img'))
      expect(imgs).toHaveLength(1)
      expect(imgs[0]).toHaveAttribute('src', expect.stringContaining('/api/documents/p1/content'))
      expect(imgs[0]).toHaveAttribute('loading', 'lazy')
      expect(imgs[0]).toHaveClass('object-cover')
    })

    it('the menu offers Open, Download and Remove from item', async () => {
      currentDocuments = [pdf]
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      fireEvent.click(await screen.findByRole('button', { name: 'Actions for Manual' }))
      expect(await screen.findByRole('menuitem', { name: 'Open' })).toBeInTheDocument()
      expect(screen.getByRole('menuitem', { name: 'Download' })).toBeInTheDocument()
      expect(screen.getByRole('menuitem', { name: 'Remove from item' })).toBeInTheDocument()
    })

    it('clicking a document, or choosing Open, opens it in the viewer drawer', async () => {
      currentDocuments = [pdf]
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      fireEvent.click(await screen.findByText('Manual'))
      expect(screen.getByTestId('viewer-stub')).toHaveTextContent('viewing d1')
    })

    it('renaming a note in the viewer shows the new title in the Documents list', async () => {
      const note = { ...pdf, title: 'Old name', kind: 'note', mime: 'text/markdown' }
      currentDocuments = [note]
      const baseImpl = fetchMock.getMockImplementation()!
      fetchMock.mockImplementation((url: string, init?: RequestInit) => {
        if (String(url).endsWith('/api/notes/d1') && init?.method === 'PATCH') {
          currentDocuments = [{ ...note, title: 'New name' }]
          return Promise.resolve({ ok: true, json: async () => ({ document: { id: 'd1', title: 'New name' }, body: '' }) })
        }
        return baseImpl(url, init)
      })
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      expect(await screen.findByText('Old name')).toBeInTheDocument()
      await act(async () => { await viewerPatchNote!('d1', { title: 'New name' }) })
      expect(await screen.findByText('New name')).toBeInTheDocument()
    })

    it('Open from the menu opens the viewer without dirtying the form', async () => {
      currentDocuments = [pdf]
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      fireEvent.click(await screen.findByRole('button', { name: 'Actions for Manual' }))
      fireEvent.click(await screen.findByRole('menuitem', { name: 'Open' }))
      expect(screen.getByTestId('viewer-stub')).toHaveTextContent('viewing d1')
      expect(screen.queryByText('Unsaved changes')).not.toBeInTheDocument()
    })

    it('Download saves the file through the existing content route', async () => {
      currentDocuments = [pdf]
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      fireEvent.click(await screen.findByRole('button', { name: 'Actions for Manual' }))
      fireEvent.click(await screen.findByRole('menuitem', { name: 'Download' }))
      await waitFor(() => expect(downloadDocument).toHaveBeenCalledWith('d1', 'manual.pdf'))
    })

    it('a failed download is reported, not swallowed', async () => {
      vi.mocked(downloadDocument).mockRejectedValueOnce(new Error('document file missing on disk'))
      currentDocuments = [pdf]
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      fireEvent.click(await screen.findByRole('button', { name: 'Actions for Manual' }))
      fireEvent.click(await screen.findByRole('menuitem', { name: 'Download' }))
      expect(await screen.findByText('document file missing on disk')).toBeInTheDocument()
    })

    it('Remove from item only stages the unlink: dirty, nothing deleted, list drops it', async () => {
      currentDocuments = [pdf]
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      await screen.findByText('Manual')
      await removeFromItem('Manual')
      expect(screen.queryByRole('list', { name: 'Documents' })).not.toBeInTheDocument()
      expect(screen.getByText('No documents linked yet.')).toBeInTheDocument()
      expect(screen.getByText('Unsaved changes')).toBeInTheDocument()
      expect(fetchMock.mock.calls.some(([url, init]) =>
        String(url).includes('/documents') && (init as RequestInit | undefined)?.method === 'DELETE')).toBe(false)
    })

    it('a picked document shows its real type and date before it is saved', async () => {
      currentDocuments = []
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      fireEvent.click(await screen.findByRole('button', { name: 'Add document' }))
      fireEvent.click(await screen.findByRole('button', { name: 'Pick document' }))
      const list = await screen.findByRole('list', { name: 'Documents' })
      expect(within(list).getByText('JPG')).toBeInTheDocument()
      expect(within(list).getByText(/Feb 2026/)).toBeInTheDocument()
    })

    it('a picked note shows the NOTE badge before it is saved', async () => {
      currentDocuments = []
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      fireEvent.click(await screen.findByRole('button', { name: 'Add document' }))
      fireEvent.click(await screen.findByRole('button', { name: 'Pick note' }))
      const list = await screen.findByRole('list', { name: 'Documents' })
      expect(within(list).getByText('NOTE')).toBeInTheDocument()
      expect(within(list).queryByText('MD')).not.toBeInTheDocument()
    })
  })

  // The arrows step through the list the Equipment index showed: the same
  // filter, search and sort, then the index's own grouping.
  describe('the arrows', () => {
    beforeEach(() => {
      listItems = [
        makeItem({ id: 'eq-3', name: 'Charger' }),
        makeItem({ id: 'eq-1', name: 'Generator' }),
        makeItem({ id: 'eq-2', name: 'Alternator' }),
      ]
    })

    it('name the neighbours in the list as the index sorted it, and open them', async () => {
      const open = vi.fn()
      render(
        <EquipmentEditor
          id="eq-1" list={{ q: 'o', sort: { id: 'name', desc: false } }} onOpenNeighbour={open}
          onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()}
        />,
      )
      await waitForLoaded()
      // Alternator, Charger, Generator: Generator is last.
      fireEvent.click(await screen.findByRole('button', { name: 'Previous: Charger' }))
      expect(open).toHaveBeenLastCalledWith('eq-3')
      expect(screen.getByRole('button', { name: 'Next' })).toBeDisabled()
      // The search went to the server with the filter the index used.
      expect(fetchMock.mock.calls.some(([u]) => String(u).includes('/api/inventory/equipment?q=o'))).toBe(true)
    })

    it('are absent on a new item', async () => {
      render(<EquipmentEditor id={null} onOpenNeighbour={vi.fn()} onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await screen.findByLabelText('Name')
      expect(screen.queryByRole('button', { name: /^Previous/ })).not.toBeInTheDocument()
    })
  })

  // ADR 0314, PR 6a: an item may be part of one larger item.
  describe('Part of', () => {
    const engine = () => makeItem({ id: 'eng', name: 'Port engine' })
    const starter = () => makeItem({ id: 'bat', name: 'Port starter battery', part_of: 'eq-1' })
    const sensor = () => makeItem({ id: 'sens', name: 'Battery sensor', part_of: 'bat' })
    const vessel = () => makeItem({ id: 'vessel', name: 'Vessel', kind: 'vessel', profile_id: 'generic.vessel' })
    const putBody = () => {
      const put = fetchMock.mock.calls.find(([u, i]) => /equipment\/eq-1$/.test(String(u)) && (i as RequestInit | undefined)?.method === 'PUT')
      return put ? JSON.parse(String((put[1] as RequestInit).body)) : undefined
    }

    it('offers None and the other items, but not the item or anything inside it, and offers the Vessel', async () => {
      listItems = [makeItem(), engine(), starter(), sensor(), vessel()]
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      await waitFor(() => expect(screen.getByRole('combobox', { name: 'Part of' })).toBeEnabled())
      fireEvent.click(screen.getByRole('combobox', { name: 'Part of' }))
      const names = (await screen.findAllByRole('option')).map((o) => o.textContent)
      expect(names).toContain('None')
      expect(names).toContain('Port engine')
      expect(names).toContain('Vessel')
      expect(names).not.toContain('Generator')
      expect(names).not.toContain('Port starter battery')
      expect(names).not.toContain('Battery sensor')
    })

    it('shows the larger item the draft names, and says what the field means', async () => {
      currentItem = makeItem({ part_of: 'eng' })
      listItems = [makeItem({ part_of: 'eng' }), engine()]
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      await waitFor(() => expect(screen.getByRole('combobox', { name: 'Part of' })).toHaveTextContent('Port engine'))
      expect(screen.getByText('The larger item this sits inside, such as the engine a starter battery belongs to.')).toBeInTheDocument()
    })

    it('is hidden on the Vessel', async () => {
      currentItem = vessel()
      listItems = [vessel(), engine()]
      render(<EquipmentEditor id="vessel" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue('Vessel'))
      expect(screen.queryByRole('combobox', { name: 'Part of' })).not.toBeInTheDocument()
    })

    it('lists the item\'s parts as links to their pages, and none when it has none', async () => {
      listItems = [makeItem(), starter(), sensor()]
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      const parts = await screen.findByTestId('equipment-parts')
      expect(within(parts).getByRole('link', { name: 'Port starter battery' })).toHaveAttribute('href', '/inventory/equipment/bat')
      expect(within(parts).queryByRole('link', { name: 'Battery sensor' })).not.toBeInTheDocument()
    })

    it('shows no Parts line for an item with no parts', async () => {
      listItems = [makeItem(), engine()]
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      await waitFor(() => expect(screen.getByRole('combobox', { name: 'Part of' })).toBeEnabled())
      expect(screen.queryByTestId('equipment-parts')).not.toBeInTheDocument()
    })

    it('reads dirty once a larger item is chosen, and saves part_of', async () => {
      listItems = [makeItem(), engine()]
      const harness = testRouter()
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />, { wrapper: harness.wrapper as never })
      await waitForLoaded()
      await waitFor(() => expect(screen.getByRole('combobox', { name: 'Part of' })).toBeEnabled())
      expect(harness.router.hasGuards()).toBe(false)

      await pickFrom('Part of', 'Port engine')
      await waitFor(() => expect(harness.router.hasGuards()).toBe(true))
      fireEvent.click(screen.getByRole('button', { name: 'Save' }))
      await waitFor(() => expect(putBody()).toBeDefined())
      expect(putBody().part_of).toBe('eng')
      await waitFor(() => expect(harness.router.hasGuards()).toBe(false))
    })

    it('sends null when None is chosen, and sends part_of on every save', async () => {
      currentItem = makeItem({ part_of: 'eng' })
      listItems = [makeItem({ part_of: 'eng' }), engine()]
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      await waitFor(() => expect(screen.getByRole('combobox', { name: 'Part of' })).toHaveTextContent('Port engine'))

      await pickFrom('Part of', 'None')
      fireEvent.click(await screen.findByRole('button', { name: 'Save' }))
      await waitFor(() => expect(putBody()).toBeDefined())
      expect(putBody()).toHaveProperty('part_of', null)
    })

    // The list of every item reaches the editor after the item itself does.
    function holdListWith(answer: () => Promise<unknown>) {
      const base = fetchMock.getMockImplementation() as (url: string, init?: RequestInit) => Promise<unknown>
      fetchMock.mockImplementation((url: string, init?: RequestInit) => (
        /\/api\/inventory\/equipment(\?|$)/.test(String(url)) && (init?.method ?? 'GET') === 'GET' ? answer() : base(url, init)
      ))
    }

    it('says Loading while the larger item is not known yet, never the bare id', async () => {
      currentItem = makeItem({ part_of: 'eng-uuid-1234' })
      holdListWith(() => new Promise(() => {}))
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      const trigger = screen.getByRole('combobox', { name: 'Part of' })
      expect(trigger).toHaveTextContent('Loading…')
      expect(trigger).not.toHaveTextContent('eng-uuid-1234')
    })

    it('says Unavailable, with the reason, when the list of items could not be read', async () => {
      currentItem = makeItem({ part_of: 'eng-uuid-1234' })
      holdListWith(async () => ({ ok: false, status: 500, json: async () => ({ error: 'store down' }) }))
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      await waitFor(() => expect(screen.getByRole('combobox', { name: 'Part of' })).toHaveTextContent('Unavailable'))
      expect(screen.getByRole('combobox', { name: 'Part of' })).not.toHaveTextContent('eng-uuid-1234')
      expect(screen.getByText(/Couldn't load the other items: store down/)).toBeInTheDocument()
    })

    it('shows the load error on the Vessel too, where the Part of choice is hidden', async () => {
      currentItem = vessel()
      holdListWith(async () => ({ ok: false, status: 500, json: async () => ({ error: 'store down' }) }))
      render(<EquipmentEditor id="vessel" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue('Vessel'))
      expect(await screen.findByText(/Couldn't load the other items: store down/)).toBeInTheDocument()
      expect(screen.queryByRole('combobox', { name: 'Part of' })).not.toBeInTheDocument()
    })

    it('names the parts in the delete confirmation', async () => {
      dependantsBody = { ...NO_DEPENDANTS, parts: [{ id: 'bat', name: 'Port starter battery' }] }
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      await openDeleteDialog()
      expect(await screen.findByTestId('equipment-dependants')).toHaveTextContent('Its part, Port starter battery, becomes an item of its own.')
    })

    it('puts the parts first in the delete confirmation, ahead of what else uses the item', async () => {
      dependantsBody = { ...NO_DEPENDANTS, roles: [{ role: 'house_bank', label: 'House bank' }], parts: [{ id: 'bat', name: 'Port starter battery' }] }
      render(<EquipmentEditor id="eq-1" onBack={vi.fn()} onCreated={vi.fn()} onDeleted={vi.fn()} onDiscarded={vi.fn()} />)
      await waitForLoaded()
      await openDeleteDialog()
      const text = (await screen.findByTestId('equipment-dependants')).textContent ?? ''
      expect(text.indexOf('Its part, Port starter battery')).toBe(0)
      expect(text.indexOf('Used by')).toBeGreaterThan(0)
    })
  })

})
