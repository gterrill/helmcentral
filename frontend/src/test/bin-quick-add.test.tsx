import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { BinQuickAdd } from '@/components/inventory/bin-quick-add'
import type { AppRouter } from '@/lib/app-router'
import { testRouter } from './helpers/router'

// The wording the guard gives a move away from the bin, as the dialog would see it.
function heldDetail(router: AppRouter): string | null | undefined {
  act(() => { router.navigate({ panel: 'anchor-watch' }) })
  const detail = router.getSnapshot().pending?.detail
  act(() => { router.cancelPending() })
  return detail
}

// ADR 0127 (the plan's A5b): mirrors equipment-editor.test.tsx's own
// downscale-and-fetch mocking approach exactly (that file's own comment
// explains why canvas/createImageBitmap are stubbed away rather than run
// for real against jsdom).
vi.mock('@/lib/image-downscale', () => ({
  downscaleImage: vi.fn(async (file: Blob) => file),
  downscaleAll: vi.fn(async (files: File[]) => files.map((file) => ({ file, result: { ok: true, blob: file } }))),
  photoFilename: (original: string) => `${original.replace(/\.[^.]+$/, '').trim() || 'photo'}.jpg`,
}))

let uploadedPhotoOrder: string[]
let failingPhotoUploadNames: Set<string>
// Ids handed out by successive create POSTs; empty means every create is 'eq-new'.
let createdIdQueue: string[]
let photoUploadTargets: string[]
const fetchMock = vi.fn()

beforeEach(() => {
  uploadedPhotoOrder = []
  failingPhotoUploadNames = new Set()
  createdIdQueue = []
  photoUploadTargets = []
  fetchMock.mockReset()
  fetchMock.mockImplementation((url: string, init?: RequestInit) => {
    const u = String(url)
    const method = init?.method ?? 'GET'

    if (u.endsWith('/api/inventory/equipment') && method === 'POST') {
      const body = JSON.parse(String(init?.body))
      return Promise.resolve({
        ok: true,
        status: 201,
        json: async () => ({ item: { id: createdIdQueue.shift() ?? 'eq-new', photo_ids: [], ...body } }),
      })
    }
    const photoPost = u.match(/\/api\/inventory\/equipment\/([^/]+)\/photos$/)
    if (photoPost && method === 'POST') {
      const form = init?.body as FormData
      const file = form.get('file') as File
      uploadedPhotoOrder.push(file.name)
      photoUploadTargets.push(photoPost[1])
      if (failingPhotoUploadNames.has(file.name)) {
        return Promise.resolve({ ok: false, status: 500, json: async () => ({ error: `upload failed: ${file.name}` }) })
      }
      return Promise.resolve({ ok: true, status: 201, json: async () => ({ item: { id: photoPost[1], photo_ids: ['p1'] } }) })
    }
    return Promise.resolve({ ok: false, json: async () => ({ error: 'not found' }) })
  })
  vi.stubGlobal('fetch', fetchMock)
  vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:mock-url')
  vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {})
})

describe('BinQuickAdd', () => {
  it('creates the item, then uploads the picked photo', async () => {
    const onCreated = vi.fn()
    render(<BinQuickAdd zoneId="z1" binId="b1" binCode="LAZ-02" onCreated={onCreated} />)

    const file = new File(['a'], 'a.jpg', { type: 'image/jpeg' })
    fireEvent.change(screen.getByLabelText('Take photo'), { target: { files: [file] } })
    await waitFor(() => expect(screen.getByText('Remove')).toBeInTheDocument())

    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Gaffer tape' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url, init]) =>
        String(url).endsWith('/api/inventory/equipment') && (init as RequestInit | undefined)?.method === 'POST')
      expect(call).toBeDefined()
      const body = JSON.parse(String((call?.[1] as RequestInit).body))
      expect(body).toMatchObject({ name: 'Gaffer tape', status: 'stored', zone_id: 'z1', bin_id: 'b1' })
      // category is derived server-side from the hour meter; not sent.
      expect(body).not.toHaveProperty('category')
    })
    await waitFor(() => expect(uploadedPhotoOrder).toEqual(['a.jpg']))
    await waitFor(() => expect(onCreated).toHaveBeenCalled())
    // The form clears, ready for the next item.
    expect(screen.getByLabelText('Name')).toHaveValue('')
  })

  it('leaves the item saved and offers Retry when a photo upload fails', async () => {
    failingPhotoUploadNames.add('a.jpg')
    render(<BinQuickAdd zoneId="z1" binId="b1" binCode="LAZ-02" onCreated={vi.fn()} />)

    const file = new File(['a'], 'a.jpg', { type: 'image/jpeg' })
    fireEvent.change(screen.getByLabelText('Take photo'), { target: { files: [file] } })
    await waitFor(() => expect(screen.getByText('Remove')).toBeInTheDocument())

    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Gaffer tape' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await screen.findByText("Saved Gaffer tape, but 1 photo didn't upload: upload failed: a.jpg")
    expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument()

    failingPhotoUploadNames.clear()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))

    await waitFor(() => expect(uploadedPhotoOrder).toEqual(['a.jpg', 'a.jpg']))
    await waitFor(() => expect(screen.queryByText(/didn't upload/)).not.toBeInTheDocument())
  })

  // Release-fixes code-review finding: reports whether the form holds
  // anything a navigation away would clear - App.tsx routes the bin page's
  // "Full item" through the same unsaved-work guard when this is true.
  it('holds a move off the bin, but not one that stays on it', () => {
    const harness = testRouter('/inventory/bins/LAZ-02')
    render(<BinQuickAdd zoneId="z1" binId="b1" binCode="LAZ-02" onCreated={vi.fn()} />, { wrapper: harness.wrapper as never })
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Gaffer tape' } })
    expect(harness.router.navigate({ panel: 'inventory', route: { view: 'bin', code: 'LAZ-02' } })).toBe(true)
    expect(harness.router.navigate({ panel: 'inventory', route: { view: 'bin', code: 'LAZ-03' } })).toBe(false)
    expect(harness.router.getSnapshot().pending).toMatchObject({ kind: 'quick-add-work' })
  })

  it('reports hasWork as a name or photos are staged, and clears it after Save', async () => {
    const harness = testRouter('/inventory/bins/LAZ-02')
    render(<BinQuickAdd zoneId="z1" binId="b1" binCode="LAZ-02" onCreated={vi.fn()} />, { wrapper: harness.wrapper as never })
    expect(harness.router.hasGuards()).toBe(false)

    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Gaffer tape' } })
    expect(harness.router.hasGuards()).toBe(true)

    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue(''))
    expect(harness.router.hasGuards()).toBe(false)
  })

  it('reports hasWork from a staged photo alone, with no name typed', async () => {
    const harness = testRouter('/inventory/bins/LAZ-02')
    render(<BinQuickAdd zoneId="z1" binId="b1" binCode="LAZ-02" onCreated={vi.fn()} />, { wrapper: harness.wrapper as never })

    const file = new File(['a'], 'a.jpg', { type: 'image/jpeg' })
    fireEvent.change(screen.getByLabelText('Take photo'), { target: { files: [file] } })

    await waitFor(() => expect(harness.router.hasGuards()).toBe(true))
  })

  // Release-fixes code-review finding: the form clears name/photos on a
  // partial-failure save, so hasWork (name.trim() || photos.length) went
  // straight back to false even though failedUploads/savedItemId still hold
  // photos nothing has sent yet - leaving the bin dropped them with no
  // prompt. They now count as work, with wording that names what is
  // actually still queued (the cleared name/photo fields have nothing left
  // to describe).
  it('counts photos still queued for Retry as work, until Retry clears them', async () => {
    failingPhotoUploadNames.add('a.jpg')
    const harness = testRouter('/inventory/bins/LAZ-02')
    render(<BinQuickAdd zoneId="z1" binId="b1" binCode="LAZ-02" onCreated={vi.fn()} />, { wrapper: harness.wrapper as never })

    const file = new File(['a'], 'a.jpg', { type: 'image/jpeg' })
    fireEvent.change(screen.getByLabelText('Take photo'), { target: { files: [file] } })
    await waitFor(() => expect(screen.getByText('Remove')).toBeInTheDocument())

    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Gaffer tape' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await screen.findByText("Saved Gaffer tape, but 1 photo didn't upload: upload failed: a.jpg")
    // The form itself is cleared and ready for the next item...
    expect(screen.getByLabelText('Name')).toHaveValue('')
    // ...but the guard still has something real to warn about.
    expect(heldDetail(harness.router)).toBe("1 photo for Gaffer tape hasn't uploaded yet.")

    failingPhotoUploadNames.clear()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))

    await waitFor(() => expect(screen.queryByText(/didn't upload/)).not.toBeInTheDocument())
    expect(harness.router.hasGuards()).toBe(false)
  })

  it('pluralizes the queued-photo wording for more than one failed upload', async () => {
    failingPhotoUploadNames.add('a.jpg')
    failingPhotoUploadNames.add('b.jpg')
    const harness = testRouter('/inventory/bins/LAZ-02')
    render(<BinQuickAdd zoneId="z1" binId="b1" binCode="LAZ-02" onCreated={vi.fn()} />, { wrapper: harness.wrapper as never })

    const fileA = new File(['a'], 'a.jpg', { type: 'image/jpeg' })
    const fileB = new File(['b'], 'b.jpg', { type: 'image/jpeg' })
    fireEvent.change(screen.getByLabelText('Take photo'), { target: { files: [fileA, fileB] } })
    await waitFor(() => expect(screen.getAllByText('Remove')).toHaveLength(2))

    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Gaffer tape' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(uploadedPhotoOrder).toEqual(['a.jpg', 'b.jpg']))
    expect(heldDetail(harness.router)).toBe("2 photos for Gaffer tape haven't uploaded yet.")
  })

  // Final pre-release review finding: the Retry list held one item's failed
  // photos at a time, so saving the next item replaced it and the earlier
  // item's photos were silently lost - whether the next item's photos
  // uploaded or failed too.
  it('keeps each saved item\'s failed photos for Retry when the next item is saved', async () => {
    createdIdQueue = ['eq-a', 'eq-b']
    failingPhotoUploadNames.add('a.jpg')
    render(<BinQuickAdd zoneId="z1" binId="b1" binCode="LAZ-02" onCreated={vi.fn()} />)

    fireEvent.change(screen.getByLabelText('Take photo'), { target: { files: [new File(['a'], 'a.jpg', { type: 'image/jpeg' })] } })
    await waitFor(() => expect(screen.getByText('Remove')).toBeInTheDocument())
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Item A' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await screen.findByText(/Saved Item A, but 1 photo didn't upload/)

    fireEvent.change(screen.getByLabelText('Take photo'), { target: { files: [new File(['b'], 'b.jpg', { type: 'image/jpeg' })] } })
    await waitFor(() => expect(screen.getByText('Remove')).toBeInTheDocument())
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Item B' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(uploadedPhotoOrder).toEqual(['a.jpg', 'b.jpg']))
    await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue(''))

    // Item A's failed photo is still offered for Retry, and goes to Item A.
    expect(screen.getByText(/Saved Item A, but 1 photo didn't upload/)).toBeInTheDocument()
    failingPhotoUploadNames.clear()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    await waitFor(() => expect(photoUploadTargets).toEqual(['eq-a', 'eq-b', 'eq-a']))
    await waitFor(() => expect(screen.queryByText(/didn't upload/)).not.toBeInTheDocument())
  })

  it('blocks Save when the name is blank', async () => {
    render(<BinQuickAdd zoneId="z1" binId="b1" binCode="LAZ-02" onCreated={vi.fn()} />)

    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(fetchMock).not.toHaveBeenCalled()
  })

  // Review finding: Enter in the Name field calls handleSave directly, with
  // no in-flight guard - two Enters pressed before the first create's POST
  // has a chance to resolve (and re-render `saving` into the DOM) both ran
  // the whole create flow, same as pressing Enter then clicking Save before
  // the button had disabled itself.
  it('Enter pressed twice in quick succession creates exactly one item', async () => {
    const onCreated = vi.fn()
    render(<BinQuickAdd zoneId="z1" binId="b1" binCode="LAZ-02" onCreated={onCreated} />)

    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Gaffer tape' } })
    const nameField = screen.getByLabelText('Name')
    // Deliberately no await between these two - reproduces two Enters
    // landing before React has re-rendered `saving` into the closures
    // either keydown handler reads.
    fireEvent.keyDown(nameField, { key: 'Enter' })
    fireEvent.keyDown(nameField, { key: 'Enter' })

    await waitFor(() => expect(onCreated).toHaveBeenCalled())

    const createCalls = fetchMock.mock.calls.filter(([url, init]) =>
      String(url).endsWith('/api/inventory/equipment') && (init as RequestInit | undefined)?.method === 'POST')
    expect(createCalls).toHaveLength(1)
  })

  // Pre-release review finding 7: handleSave used to clear name/photos
  // unconditionally once the create-then-upload round trip finished, which
  // wiped a name typed or a photo taken WHILE that round trip was still in
  // flight. Only what THIS save actually captured (a snapshot taken before
  // the first await) should clear.
  it('keeps a name typed and a photo taken while the save was still in flight', async () => {
    let resolveCreate!: (value: unknown) => void
    fetchMock.mockImplementation((url: string, init?: RequestInit) => {
      const u = String(url)
      const method = init?.method ?? 'GET'
      if (u.endsWith('/api/inventory/equipment') && method === 'POST') {
        return new Promise((resolve) => { resolveCreate = resolve })
      }
      const photoPost = u.match(/\/api\/inventory\/equipment\/([^/]+)\/photos$/)
      if (photoPost && method === 'POST') {
        const form = init?.body as FormData
        const file = form.get('file') as File
        uploadedPhotoOrder.push(file.name)
        return Promise.resolve({ ok: true, status: 201, json: async () => ({ item: { id: photoPost[1], photo_ids: ['p1'] } }) })
      }
      return Promise.resolve({ ok: false, json: async () => ({ error: 'not found' }) })
    })

    const onCreated = vi.fn()
    render(<BinQuickAdd zoneId="z1" binId="b1" binCode="LAZ-02" onCreated={onCreated} />)

    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Gaffer tape' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    // While the create POST is still pending, the operator types a new name
    // for the NEXT item and takes a photo of it.
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Cable ties' } })
    const file = new File(['b'], 'b.jpg', { type: 'image/jpeg' })
    fireEvent.change(screen.getByLabelText('Take photo'), { target: { files: [file] } })
    await waitFor(() => expect(screen.getByText('Remove')).toBeInTheDocument())

    resolveCreate({ ok: true, status: 201, json: async () => ({ item: { id: 'eq-new', photo_ids: [], name: 'Gaffer tape' } }) })
    await waitFor(() => expect(onCreated).toHaveBeenCalled())

    // The saved item's own (empty) photo set uploaded nothing; the name and
    // photo captured AFTER Save was pressed both survive.
    expect(screen.getByLabelText('Name')).toHaveValue('Cable ties')
    expect(screen.getByText('Remove')).toBeInTheDocument()
    expect(uploadedPhotoOrder).toEqual([])
  })
})
