import { describe, it, expect, vi, afterEach } from 'vitest'
import { renderHook, act, waitFor } from '@testing-library/react'

import { ApiError } from '@/lib/api-query'
import { useMaintenanceRules } from '@/hooks/use-maintenance'
import { stubApi } from '@/test/helpers/stub-api'
import { deleteEquipment, useEquipment, useEquipmentItem, type EquipmentInput, type EquipmentItem } from '@/hooks/use-inventory'

// ADR 0123: the equipment registry's write path. The one thing worth pinning
// here is the shape of a rejected write. inventory_handlers.go answers a
// field validation failure with a single `{"field":…,"message":…}` object,
// NOT the `{errors:[…]}` array the first cut of this hook guessed at, and a
// client that only recognises the array shape falls through to a bare
// "HTTP 400" - throwing away the one thing the server took the trouble to
// say, and leaving the editor's per-field error block permanently empty.
// AGENTS.md's fallback policy is exactly about this: surface the upstream
// message, never a generic stand-in.

afterEach(() => { vi.restoreAllMocks() })

// Every field of EquipmentInput, so a test can vary just the one it is
// about. The hook sends the whole record on a PUT (the API replaces rather
// than patches), so a partial object is not a legal call.
function equipmentInput(overrides: Partial<EquipmentInput> = {}): EquipmentInput {
  return {
    name: 'Generator',
    system: 'electrical',
    manufacturer: '',
    model: '',
    serial: '',
    quantity: 1,
    part_number: '',
    required_quantity: null,
    status: 'deployed',
    zone_id: null,
    bin_id: null,
    location_detail: '',
    install_date: '',
    sources: {}, capacity_ah: 0, cells: 0, warn_voltage: 0, high_voltage: 0, tank_warn_percent: 0, tank_alarm_percent: 0, tank_alarms_off: false,
    profile_id: '', part_of: null,
    aliases: [],
    verified_aboard: false,
    notes: '',
    ...overrides,
  }
}

function jsonResponse(status: number, body: unknown) {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response
}

function equipmentItem(overrides: Partial<EquipmentItem> = {}): EquipmentItem {
  return {
    id: 'eq-new',
    name: 'Spare impeller',
    category: 'general',
    system: 'other',
    manufacturer: '',
    model: '',
    serial: '',
    quantity: 1,
    part_number: '',
    required_quantity: null,
    status: 'stored',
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

describe('use-inventory writes', () => {
  it('turns the server\'s own {field, message} validation body into a typed error', async () => {
    const fetchMock = vi.fn()
      .mockResolvedValueOnce(jsonResponse(200, {
        item: { id: 'eq-1', name: 'Generator', aliases: [] },
        documents: [],
      }))
      .mockResolvedValueOnce(jsonResponse(400, {
        field: 'install_date',
        message: 'install_date must be blank or YYYY-MM-DD',
      }))
    vi.stubGlobal('fetch', fetchMock)

    const { result } = renderHook(() => useEquipmentItem('eq-1'))
    await waitFor(() => { expect(result.current.item).not.toBeNull() })

    let caught: unknown
    await act(async () => {
      try {
        await result.current.update(equipmentInput({ install_date: '14/03/2026' }))
      } catch (err) {
        caught = err
      }
    })

    expect(caught).toBeInstanceOf(ApiError)
    const err = caught as ApiError
    expect(err.fieldErrors).toEqual({ install_date: 'install_date must be blank or YYYY-MM-DD' })
    // The message the editor shows is the server's own sentence, not a
    // status code.
    expect(err.message).toBe('install_date must be blank or YYYY-MM-DD')
  })

  it('still reads a plain {error} body, which is what conflicts and not-founds send', async () => {
    const fetchMock = vi.fn()
      .mockResolvedValueOnce(jsonResponse(200, {
        item: { id: 'eq-1', name: 'Generator', aliases: [] },
        documents: [],
      }))
      .mockResolvedValueOnce(jsonResponse(409, { error: 'zone is in use: 1 bin(s) still reference it' }))
    vi.stubGlobal('fetch', fetchMock)

    const { result } = renderHook(() => useEquipmentItem('eq-1'))
    await waitFor(() => { expect(result.current.item).not.toBeNull() })

    let caught: unknown
    await act(async () => {
      try {
        await result.current.update(equipmentInput())
      } catch (err) {
        caught = err
      }
    })

    expect(caught).toBeInstanceOf(ApiError)
    expect((caught as ApiError).fieldErrors).toBeUndefined()
    expect((caught as Error).message).toBe('zone is in use: 1 bin(s) still reference it')
  })
})

// ADR 0142: the Equipment index's row action menu deletes without ever
// opening the editor (no useEquipmentItem instance for the id), so it needs
// its own standalone call rather than useEquipmentItem's own `remove`.
describe('deleteEquipment', () => {
  it('sends a plain DELETE with no query string by default', async () => {
    const fetchMock = vi.fn().mockResolvedValueOnce(jsonResponse(204, undefined))
    vi.stubGlobal('fetch', fetchMock)

    await deleteEquipment('eq-1')

    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringMatching(/\/api\/inventory\/equipment\/eq-1$/),
      expect.objectContaining({ method: 'DELETE' }),
    )
  })

  it('appends delete_photos=true when asked to also delete exclusive photos', async () => {
    const fetchMock = vi.fn().mockResolvedValueOnce(jsonResponse(204, undefined))
    vi.stubGlobal('fetch', fetchMock)

    await deleteEquipment('eq-1', true)

    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringMatching(/\/api\/inventory\/equipment\/eq-1\?delete_photos=true$/),
      expect.objectContaining({ method: 'DELETE' }),
    )
  })

  it('throws the server\'s own message on a rejected delete', async () => {
    const fetchMock = vi.fn().mockResolvedValueOnce(jsonResponse(409, { error: 'has linked maintenance rules' }))
    vi.stubGlobal('fetch', fetchMock)

    await expect(deleteEquipment('eq-1')).rejects.toThrow('has linked maintenance rules')
  })
})

// ADR 0127 review finding: the create-then-upload race. equipment-editor.
// tsx's performSave POSTs a new draft, hands the created id to App.tsx
// (which flips the `id` prop this hook is keyed on - the id-change GET
// below), and then uploads each picked photo, applying every response
// directly via this hook's own setItem rather than waiting on that GET.
// setItem used to leave seqRef - the SAME ordering guard refresh() already
// uses to discard a stale reply - completely untouched, so a slow id-change
// GET that starts before the uploads but resolves after them was free to
// overwrite the newer, photo-bearing item with whatever it fetched.
function deferredResponse() {
  let resolve!: (v: unknown) => void
  const promise = new Promise<unknown>((r) => { resolve = r })
  return { promise, resolve }
}

describe('deleteEquipment and the queries it leaves behind', () => {
  it('waits only for the equipment list, and does not re-read the deleted item\'s own maintenance rules', async () => {
    let rulesReads = 0
    const slowRules = deferredResponse()
    stubApi({
      'GET /api/inventory/equipment': { items: [] },
      'GET /api/inventory/maintenance/rules': () => {
        rulesReads += 1
        // The first read of each answers at once; any later read hangs.
        return rulesReads <= 2 ? { rules: [] } : slowRules.promise
      },
      'DELETE /api/inventory/equipment/eq-1': () => new Response(null, { status: 204 }),
    })
    renderHook(() => useEquipment({}))
    renderHook(() => useMaintenanceRules({ equipment: 'eq-1' }))
    renderHook(() => useMaintenanceRules({ equipment: 'eq-2' }))
    await waitFor(() => expect(rulesReads).toBe(2))

    // Resolves although the other item's rules refetch is still outstanding.
    await act(async () => { await deleteEquipment('eq-1') })

    // eq-2's rules were re-read (3rd read); eq-1's, the deleted item's, were not.
    expect(rulesReads).toBe(3)
    slowRules.resolve({ rules: [] })
  })
})

describe('deleteEquipment and the parts of the deleted item', () => {
  it('re-reads another item that may have been part of it, but not the deleted item or an unrelated key', async () => {
    let partReads = 0
    let deletedReads = 0
    stubApi({
      'GET /api/inventory/equipment/bat': () => {
        partReads += 1
        return { item: equipmentItem({ id: 'bat', name: 'Starter', part_of: partReads === 1 ? 'eq-1' : null }), documents: [] }
      },
      'GET /api/inventory/equipment/eq-1': () => { deletedReads += 1; return { item: equipmentItem({ id: 'eq-1' }), documents: [] } },
      'GET /api/inventory/equipment': { items: [] },
      'DELETE /api/inventory/equipment/eq-1': () => new Response(null, { status: 204 }),
    })
    const part = renderHook(() => useEquipmentItem('bat'))
    renderHook(() => useEquipmentItem('eq-1'))
    await waitFor(() => expect(part.result.current.item?.part_of).toBe('eq-1'))
    expect(deletedReads).toBe(1)

    await act(async () => { await deleteEquipment('eq-1') })

    // The part's cached record named the deleted item; saving it as it stood would be refused.
    await waitFor(() => expect(part.result.current.item?.part_of).toBeNull())
    expect(deletedReads).toBe(1)
  })
})

describe('useEquipmentItem: the create-then-upload race', () => {
  it('discards a slow id-change GET that resolves after setItem has already applied a newer item', async () => {
    // Every GET is held until the test answers it. setItem while one is in
    // flight supersedes it with a fresh read, so the stale answer is the
    // first request's and the server's current truth is the second's.
    const gets: Array<(value: Response) => void> = []
    const fetchMock = vi.fn().mockImplementation(() => new Promise<Response>((resolve) => { gets.push(resolve) }))
    vi.stubGlobal('fetch', fetchMock)

    const { result, rerender } = renderHook(({ id }) => useEquipmentItem(id), { initialProps: { id: null as string | null } })
    expect(result.current.item).toBeNull()

    // App.tsx flips the id prop the instant create's POST resolves - this
    // hook's own effect fires the id-change GET (still pending, per the
    // fetchMock above) before any photo upload has even started.
    rerender({ id: 'eq-new' })
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1))

    // A photo upload lands and applies its own response - exactly what
    // equipment-editor.tsx's uploadPhotosToSavedItem/performSave do with
    // each upload's returned item.
    const newerItem = equipmentItem({ photo_ids: ['photo-1'] })
    act(() => { result.current.setItem(newerItem) })
    expect(result.current.item).toEqual(newerItem)

    // The id-change GET FINALLY resolves - with a STALE item (no photos, as
    // of just after create) fetched before the upload above ever happened.
    await act(async () => {
      gets[0](jsonResponse(200, { item: equipmentItem({ photo_ids: [] }), documents: [] }))
      await Promise.resolve()
    })
    expect(result.current.item).toEqual(newerItem)

    // The read that superseded it carries the upload.
    await act(async () => {
      gets[1](jsonResponse(200, { item: newerItem, documents: [] }))
      await Promise.resolve()
    })
    expect(result.current.item).toEqual(newerItem)
  })
})

// Release-fixes code-review finding: setItem's seqRef bump (above) fixes the
// create-then-upload race by invalidating a stale GET's `item` - but seqRef
// is the SAME guard refresh() itself uses to decide whether ANY part of a
// response should apply, so bumping it collaterally discarded that GET's
// `documents`/`error` too, and skipped the `finally` block's setLoading(false)
// (its own `seq === seqRef.current` check fails right along with the rest,
// with nothing else left to ever flip loading back off). update() had the
// opposite problem: it never bumped seqRef at all, so a slower, still-
// in-flight GET for the same id could resolve AFTER update() and win,
// clobbering the just-written item with stale data.
describe('useEquipmentItem: a write racing an in-flight GET', () => {
  it('does not leave loading stuck true when setItem races ahead of the GET that is still fetching this same item', async () => {
    let resolveGet!: (value: Response) => void
    const fetchMock = vi.fn().mockImplementation(() => new Promise<Response>((resolve) => { resolveGet = resolve }))
    vi.stubGlobal('fetch', fetchMock)

    const { result } = renderHook(() => useEquipmentItem('eq-1'))
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1))
    expect(result.current.loading).toBe(true)

    // A write (e.g. Make cover/Remove on the photo row) applies its own
    // response while the initial GET is still in flight.
    act(() => { result.current.setItem(equipmentItem({ id: 'eq-1', photo_ids: ['photo-1'] })) })

    await act(async () => {
      resolveGet(jsonResponse(200, { item: equipmentItem({ id: 'eq-1' }), documents: [] }))
      await Promise.resolve()
    })

    expect(result.current.loading).toBe(false)
  })

  it('applies the superseding GET\'s documents alongside the race-ahead setItem\'s item', async () => {
    const gets: Array<(value: Response) => void> = []
    const fetchMock = vi.fn().mockImplementation(() => new Promise<Response>((resolve) => { gets.push(resolve) }))
    vi.stubGlobal('fetch', fetchMock)

    const { result } = renderHook(() => useEquipmentItem('eq-1'))
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1))

    const newerItem = equipmentItem({ id: 'eq-1', photo_ids: ['photo-1'] })
    act(() => { result.current.setItem(newerItem) })

    const docs = [{ document_id: 'd1', title: 'Manual', filename: 'manual.pdf', kind: 'file', note_type: '', source: 'operator', sort_index: 0, mime: 'application/pdf', created_at: '2026-01-12T09:30:00Z' }]
    await act(async () => {
      gets[1](jsonResponse(200, { item: newerItem, documents: docs }))
      await Promise.resolve()
    })

    // item stays the race-ahead write's own, and documents, which the write
    // never carried, arrive with the read that superseded the stale one.
    expect(result.current.item).toEqual(newerItem)
    expect(result.current.documents).toEqual(docs)
  })

  it('update() invalidates a slower in-flight GET for the same id, so its stale item cannot win the race', async () => {
    let resolveGet!: (value: Response) => void
    const fetchMock = vi.fn()
      .mockImplementationOnce(() => new Promise<Response>((resolve) => { resolveGet = resolve }))
      .mockImplementationOnce(async () => jsonResponse(200, { item: equipmentItem({ id: 'eq-1', name: 'Updated name' }) }))
      // update() supersedes the pending GET with a fresh read, which sees the PUT.
      .mockImplementation(async () => jsonResponse(200, { item: equipmentItem({ id: 'eq-1', name: 'Updated name' }), documents: [] }))
    vi.stubGlobal('fetch', fetchMock)

    const { result } = renderHook(() => useEquipmentItem('eq-1'))
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1))

    // The PUT resolves (and applies) while the initial GET is still pending.
    await act(async () => {
      await result.current.update(equipmentInput({ name: 'Updated name' }))
    })
    expect(result.current.item?.name).toBe('Updated name')

    // The slow GET finally resolves with a STALE name, fetched before the
    // PUT above ever landed.
    await act(async () => {
      resolveGet(jsonResponse(200, { item: equipmentItem({ id: 'eq-1', name: 'Stale name' }), documents: [] }))
      await Promise.resolve()
    })

    expect(result.current.item?.name).toBe('Updated name')
  })
})

// Final pre-release review finding: the editor is not remounted between
// records, so a photo upload for item A that resolves after Back/Forward has
// moved the editor to item B used to setItem A's record into B's hook - and
// bump the write counter, so B's own GET was then discarded. The editor
// showed A's fields under B's id, and Save would have written them onto B.
describe('useEquipmentItem: a write for a record no longer open', () => {
  it('ignores setItem with another record, and still applies the open record\'s own GET', async () => {
    const resolvers: Record<string, (value: Response) => void> = {}
    const fetchMock = vi.fn().mockImplementation((url: string) => new Promise<Response>((resolve) => {
      resolvers[String(url).split('/').pop()!] = resolve
    }))
    vi.stubGlobal('fetch', fetchMock)

    const { result, rerender } = renderHook(({ id }) => useEquipmentItem(id), { initialProps: { id: 'eq-a' as string | null } })
    await act(async () => {
      resolvers['eq-a'](jsonResponse(200, { item: equipmentItem({ id: 'eq-a', name: 'Item A' }), documents: [] }))
      await Promise.resolve()
    })
    await waitFor(() => expect(result.current.item?.id).toBe('eq-a'))

    rerender({ id: 'eq-b' })
    await waitFor(() => expect(resolvers['eq-b']).toBeDefined())

    // A's photo upload lands late, after the editor has moved on to B. The
    // cache is keyed by id, so it lands under A and cannot show under B.
    act(() => { result.current.setItem(equipmentItem({ id: 'eq-a', name: 'Item A', photo_ids: ['photo-a'] })) })

    await act(async () => {
      resolvers['eq-b'](jsonResponse(200, { item: equipmentItem({ id: 'eq-b', name: 'Item B' }), documents: [] }))
      await Promise.resolve()
    })

    await waitFor(() => expect(result.current.item?.id).toBe('eq-b'))
    expect(result.current.item?.name).toBe('Item B')
  })
})
