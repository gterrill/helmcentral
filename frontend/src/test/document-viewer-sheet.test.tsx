import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { DocumentViewerSheet } from '@/components/documents/document-viewer-sheet'
import { invalidateDocumentLists, type DocumentRecord } from '@/hooks/use-documents'
import { useApiQuery } from '@/lib/api-query'
import { testRouter } from '@/test/helpers/router'

// The full-screen alarm banner reads the live alarm list; seed it here.
const mockAlarms = vi.hoisted(() => ({ list: [] as unknown[] }))
vi.mock('@/hooks/use-alarms', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/use-alarms')>()),
  useAlarmListComparedOn: () => mockAlarms.list,
  acknowledgeAlarm: vi.fn(),
}))
vi.mock('@/hooks/use-forecast-warnings', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/use-forecast-warnings')>()),
  useForecastWarnings: () => ({ activeWarning: null }),
}))
vi.mock('@/hooks/use-documents', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/use-documents')>()),
  invalidateDocumentLists: vi.fn(),
}))
// The Plate editor is covered by note-editor.test.tsx; here it is a textarea
// that reports edits the way the real body does.
vi.mock('@/components/note-editor', () => import('./helpers/fake-note-editor'))

// The viewer fetches its own metadata for a document the caller does not
// already hold. Two review findings: a failed fetch used to leave the sheet
// on "Loading..." forever, and a slow first response could land after a
// second open and show the first document under the second's name.

function doc(id: string, name: string, mime = 'text/plain'): DocumentRecord {
  return { id, filename: name, title: name, mime, kind: 'file', size_bytes: 10, created_at: '2026-01-01T00:00:00Z', pinned: false } as unknown as DocumentRecord
}

const fetchMock = vi.fn()
beforeEach(() => { fetchMock.mockReset(); vi.stubGlobal('fetch', fetchMock) })
afterEach(() => { vi.unstubAllGlobals() })

const noNotes = { getNote: vi.fn(), patchNote: vi.fn() }

function deferred<T>() {
  let resolve!: (v: T) => void
  const promise = new Promise<T>((r) => { resolve = r })
  return { promise, resolve }
}

describe('DocumentViewerSheet', () => {
  it('shows the server message, not "Loading...", when the document record cannot be read', async () => {
    fetchMock.mockResolvedValue({ ok: false, status: 404, json: async () => ({ error: 'document not found' }) })
    render(<DocumentViewerSheet documentId="x" onDocumentChange={vi.fn()} {...noNotes} />)
    expect(await screen.findByRole('alert')).toHaveTextContent('document not found')
    expect(screen.queryByText('Loading…')).not.toBeInTheDocument()
  })

  it('shows a status-based message when the failure carries no body', async () => {
    fetchMock.mockResolvedValue({ ok: false, status: 500, json: async () => { throw new Error('no body') } })
    render(<DocumentViewerSheet documentId="x" onDocumentChange={vi.fn()} {...noNotes} />)
    expect(await screen.findByRole('alert')).toHaveTextContent('HTTP 500')
  })

  it('opening A then quickly B shows B only, even if A answers last', async () => {
    const a = deferred<unknown>()
    const b = deferred<unknown>()
    fetchMock.mockImplementation((url: string) => {
      const u = String(url)
      if (u.endsWith('/api/documents/A')) return a.promise
      if (u.endsWith('/api/documents/B')) return b.promise
      if (u.endsWith('/text')) return Promise.resolve({ ok: true, json: async () => ({ text: u.includes('/A/') ? 'text of A' : 'text of B' }) })
      return Promise.resolve({ ok: false, status: 404, json: async () => ({}) })
    })
    const { rerender } = render(<DocumentViewerSheet documentId="A" onDocumentChange={vi.fn()} {...noNotes} />)
    rerender(<DocumentViewerSheet documentId="B" onDocumentChange={vi.fn()} {...noNotes} />)

    await act(async () => { b.resolve({ ok: true, json: async () => doc('B', 'Bee.txt') }) })
    await screen.findByText('text of B')
    await act(async () => { a.resolve({ ok: true, json: async () => doc('A', 'Ay.txt') }) })

    expect(screen.getByText('Bee.txt')).toBeInTheDocument()
    expect(screen.queryByText('Ay.txt')).not.toBeInTheDocument()
    expect(screen.queryByText('text of A')).not.toBeInTheDocument()
  })

  it('does not show the previous document while the next one loads', async () => {
    const b = deferred<unknown>()
    fetchMock.mockImplementation((url: string) => {
      const u = String(url)
      if (u.endsWith('/api/documents/B')) return b.promise
      return Promise.resolve({ ok: true, json: async () => ({ text: 'x' }) })
    })
    const known = [doc('A', 'Ay.txt')]
    const { rerender } = render(<DocumentViewerSheet documentId="A" knownDocuments={known} onDocumentChange={vi.fn()} {...noNotes} />)
    await screen.findByText('Ay.txt')
    rerender(<DocumentViewerSheet documentId="B" knownDocuments={known} onDocumentChange={vi.fn()} {...noNotes} />)
    await waitFor(() => expect(screen.queryByText('Ay.txt')).not.toBeInTheDocument())
  })

  it('uses a known document without fetching its record', async () => {
    fetchMock.mockResolvedValue({ ok: true, json: async () => ({ text: 'hello' }) })
    render(<DocumentViewerSheet documentId="A" knownDocuments={[doc('A', 'Ay.txt')]} onDocumentChange={vi.fn()} {...noNotes} />)
    await screen.findByText('Ay.txt')
    expect(fetchMock.mock.calls.some(([u]) => String(u).endsWith('/api/documents/A'))).toBe(false)
  })

  it('shows the server message when the text of a document cannot be read', async () => {
    fetchMock.mockImplementation((url: string) => {
      if (String(url).endsWith('/text')) return Promise.resolve({ ok: false, status: 500, json: async () => ({ error: 'text extraction failed' }) })
      return Promise.resolve({ ok: true, json: async () => doc('A', 'Ay.txt') })
    })
    render(<DocumentViewerSheet documentId="A" onDocumentChange={vi.fn()} {...noNotes} />)
    expect(await screen.findByRole('alert')).toHaveTextContent('text extraction failed')
  })
  describe('full screen', () => {
    const known = [doc('I', 'Network.png', 'image/png'), doc('P', 'Manual.pdf', 'application/pdf'), doc('T', 'Notes.txt')]
    const dialog = () => screen.getByRole('dialog')
    const isFull = () => screen.queryByRole('button', { name: 'Exit full screen' }) !== null
    // Full screen shows the alarm banner, which navigates through the router.
    const { router, wrapper } = testRouter('/')
    const open = (id: string) => render(<DocumentViewerSheet documentId={id} knownDocuments={known} onDocumentChange={vi.fn()} {...noNotes} />, { wrapper })
    const alarm = { rule_id: 'r', label: 'Bilge high', path: 'notifications.bilge', phase: 'active', state: 'alarm', value: 1, message: 'Bilge high', silenced: false, can_silence: false, can_acknowledge: true }

    beforeEach(() => {
      mockAlarms.list = []
      fetchMock.mockResolvedValue({ ok: true, json: async () => ({ text: 'hello' }) })
    })

    it('the toolbar button toggles full screen and says where a click leads', async () => {
      open('P')
      fireEvent.click(await screen.findByRole('button', { name: 'Full screen' }))
      expect(isFull()).toBe(true)
      expect(dialog().className).toContain('sm:max-w-none')
      expect(dialog().className).not.toContain('sm:max-w-2xl')
      fireEvent.click(screen.getByRole('button', { name: 'Exit full screen' }))
      expect(isFull()).toBe(false)
      expect(dialog().className).toContain('sm:max-w-2xl')
      expect(screen.getByRole('button', { name: 'Full screen' })).toBeInTheDocument()
    })

    it('clicking an image enters full screen and keeps the same image node', async () => {
      open('I')
      const img = await screen.findByRole('img', { name: 'Network.png' })
      fireEvent.click(img)
      expect(isFull()).toBe(true)
      expect(screen.getByRole('img', { name: 'Network.png' })).toBe(img)
      expect(img.className).toContain('object-contain')
      fireEvent.click(img)
      expect(isFull()).toBe(true)
      fireEvent.click(screen.getByRole('button', { name: 'Exit full screen' }))
      expect(screen.getByRole('img', { name: 'Network.png' })).toBe(img)
    })

    it('the image is not a button', async () => {
      open('I')
      await screen.findByRole('img', { name: 'Network.png' })
      expect(screen.queryByRole('button', { name: /Network\.png/ })).not.toBeInTheDocument()
    })

    it('shows the toolbar button on a phone only for a picture, or once full screen', async () => {
      const { unmount } = open('P')
      const pdfButton = await screen.findByRole('button', { name: 'Full screen' })
      expect(pdfButton.className.split(' ')).toContain('hidden')
      expect(pdfButton.className.split(' ')).not.toContain('inline-flex')
      expect(pdfButton.className).toContain('sm:inline-flex')
      fireEvent.click(pdfButton)
      expect(screen.getByRole('button', { name: 'Exit full screen' }).className.split(' ')).not.toContain('hidden')
      unmount()
      open('I')
      expect((await screen.findByRole('button', { name: 'Full screen' })).className.split(' ')).not.toContain('hidden')
    })

    it('returns to the drawer when the viewer closes and reopens', async () => {
      const props = { knownDocuments: known, onDocumentChange: vi.fn(), ...noNotes }
      const { rerender } = render(<DocumentViewerSheet documentId="I" {...props} />, { wrapper })
      fireEvent.click(await screen.findByRole('button', { name: 'Full screen' }))
      rerender(<DocumentViewerSheet documentId={null} {...props} />)
      rerender(<DocumentViewerSheet documentId="I" {...props} />)
      await screen.findByRole('button', { name: 'Full screen' })
      expect(isFull()).toBe(false)
    })

    it('stays full screen when another document is opened', async () => {
      const props = { knownDocuments: known, onDocumentChange: vi.fn(), ...noNotes }
      const { rerender } = render(<DocumentViewerSheet documentId="I" {...props} />, { wrapper })
      fireEvent.click(await screen.findByRole('button', { name: 'Full screen' }))
      rerender(<DocumentViewerSheet documentId="P" {...props} />)
      await screen.findByTitle('Manual.pdf')
      expect(isFull()).toBe(true)
    })

    it('keeps the same PDF iframe node when toggling', async () => {
      open('P')
      const frame = await screen.findByTitle('Manual.pdf')
      fireEvent.click(screen.getByRole('button', { name: 'Full screen' }))
      expect(screen.getByTitle('Manual.pdf')).toBe(frame)
      fireEvent.click(screen.getByRole('button', { name: 'Exit full screen' }))
      expect(screen.getByTitle('Manual.pdf')).toBe(frame)
    })

    it('shows a live alarm across the top in full screen only, and View closes the viewer and opens Alarms', async () => {
      mockAlarms.list = [alarm]
      const onDocumentChange = vi.fn()
      render(<DocumentViewerSheet documentId="P" knownDocuments={known} onDocumentChange={onDocumentChange} {...noNotes} />, { wrapper })
      await screen.findByTitle('Manual.pdf')
      expect(screen.queryByRole('alert')).not.toBeInTheDocument()
      fireEvent.click(screen.getByRole('button', { name: 'Full screen' }))
      expect(within(dialog()).getByRole('alert')).toHaveTextContent('Bilge high')
      fireEvent.click(within(dialog()).getByRole('button', { name: /view/i }))
      expect(onDocumentChange).toHaveBeenCalledWith(null)
      expect(router.getSnapshot().location.panel).toBe('alarms')
    })
  })
})

// A note in the viewer: Edit swaps the text for the editor plus a Title field,
// and the unsaved-changes controls sit in the Sheet's own action row at the
// top (the Sheet is a modal, so the app header's save bar would be behind its
// overlay).
describe('DocumentViewerSheet: editing a note', () => {
  const noteDoc = { ...doc('N', 'Genset start-up', 'text/markdown'), kind: 'note' } as DocumentRecord
  const fileDoc = doc('F', 'Engine.md', 'text/markdown')
  const detail = { document: noteDoc, body: 'Open the seacock first.', checklist: [] }

  type PatchNote = React.ComponentProps<typeof DocumentViewerSheet>['patchNote']
  function openNote(overrides: { patchNote?: PatchNote } = {}) {
    const getNote = vi.fn().mockResolvedValue(detail)
    const patchNote = (overrides.patchNote ?? vi.fn().mockResolvedValue({ ...detail, body: 'Closed.' })) as ReturnType<typeof vi.fn> & PatchNote
    const { wrapper } = testRouter('/')
    render(
      <DocumentViewerSheet documentId="N" knownDocuments={[noteDoc]} onDocumentChange={vi.fn()} getNote={getNote} patchNote={patchNote} />,
      { wrapper },
    )
    return { patchNote }
  }
  const startEditing = async () => {
    fireEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    return screen.findByLabelText('Note body')
  }
  const actionRow = () => screen.getByRole('button', { name: 'Download' }).parentElement as HTMLElement

  it('offers Export PDF for a note, not while editing, and not for a plain file', async () => {
    openNote()
    await waitFor(() => expect(screen.getByRole('button', { name: 'Export PDF' })).toBeEnabled())
    await startEditing()
    expect(screen.queryByRole('button', { name: 'Export PDF' })).not.toBeInTheDocument()
  })

  it('does not offer Export PDF for an uploaded Markdown file', async () => {
    const { wrapper } = testRouter('/')
    render(<DocumentViewerSheet documentId="F" knownDocuments={[fileDoc]} onDocumentChange={vi.fn()} {...noNotes} />, { wrapper })
    await screen.findByRole('button', { name: 'Download' })
    expect(screen.queryByRole('button', { name: 'Export PDF' })).not.toBeInTheDocument()
  })

  it('shows a Title field with the note\'s title above the editor', async () => {
    openNote()
    const body = await startEditing()
    const title = screen.getByLabelText('Title')
    expect(title).toHaveValue('Genset start-up')
    expect(title.compareDocumentPosition(body) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('has no Save or Discard until something changes, and no Save under the text', async () => {
    openNote()
    const body = await startEditing()
    expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Discard' })).not.toBeInTheDocument()

    fireEvent.change(body, { target: { value: 'Closed.' } })

    const row = actionRow()
    expect(within(row).getByText('Unsaved changes')).toBeInTheDocument()
    expect(within(row).getByRole('button', { name: 'Discard' })).toBeInTheDocument()
    expect(within(row).getByRole('button', { name: 'Save' })).toBeEnabled()
    expect(screen.getAllByRole('button', { name: 'Save' })).toHaveLength(1)
  })

  it('replaces the Read toggle while there are unsaved changes', async () => {
    openNote()
    const body = await startEditing()
    expect(screen.getByRole('button', { name: 'Read' })).toBeInTheDocument()

    fireEvent.change(body, { target: { value: 'Closed.' } })

    expect(screen.queryByRole('button', { name: 'Read' })).not.toBeInTheDocument()
  })

  it('Save sends the title and body in one patch and returns to the read view', async () => {
    const { patchNote } = openNote()
    const body = await startEditing()
    fireEvent.change(screen.getByLabelText('Title'), { target: { value: 'Genset shutdown' } })
    fireEvent.change(body, { target: { value: 'Closed.' } })

    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(patchNote).toHaveBeenCalledTimes(1))
    expect(patchNote).toHaveBeenCalledWith('N', { title: 'Genset shutdown', body: 'Closed.' })
    await waitFor(() => expect(screen.queryByLabelText('Note body')).not.toBeInTheDocument())
    expect(screen.getByRole('button', { name: 'Edit' })).toBeInTheDocument()
  })

  it('Save sends only the title when only the title changed, and only the body when only the body changed', async () => {
    const { patchNote } = openNote()
    await startEditing()
    fireEvent.change(screen.getByLabelText('Title'), { target: { value: ' Genset shutdown ' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(patchNote).toHaveBeenCalledTimes(1))
    expect(patchNote).toHaveBeenLastCalledWith('N', { title: 'Genset shutdown' })
    await waitFor(() => expect(screen.queryByLabelText('Note body')).not.toBeInTheDocument())

    fireEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    fireEvent.change(await screen.findByLabelText('Note body'), { target: { value: 'Closed fully.' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(patchNote).toHaveBeenCalledTimes(2))
    expect(patchNote).toHaveBeenLastCalledWith('N', { body: 'Closed fully.' })
  })

  it('a retitle reads the open manual tree again, whichever patchNote saved it', async () => {
    const tree = (name: string) => ({ ok: true, status: 200, json: async () => ({ type: 'folder', id: 'M', name: 'Manual', children: [{ type: 'document', id: 'N', name }] }) })
    fetchMock.mockResolvedValueOnce(tree('Genset start-up')).mockResolvedValue(tree('Genset shutdown'))
    function TreeProbe() {
      const query = useApiQuery<{ children: { name: string }[] }>({ queryKey: ['/api/manuals/tree', 'M'], path: '/api/manuals/M/tree' })
      return <p data-testid="tree-row">{query.data?.children[0]?.name ?? '…'}</p>
    }
    const getNote = vi.fn().mockResolvedValue(detail)
    const patchNote = vi.fn().mockResolvedValue({ ...detail, body: 'Open the seacock first.' })
    const { wrapper } = testRouter('/')
    render(
      <>
        <TreeProbe />
        <DocumentViewerSheet documentId="N" knownDocuments={[noteDoc]} onDocumentChange={vi.fn()} getNote={getNote} patchNote={patchNote} />
      </>,
      { wrapper },
    )
    await waitFor(() => expect(screen.getByTestId('tree-row')).toHaveTextContent('Genset start-up'))
    await startEditing()
    fireEvent.change(screen.getByLabelText('Title'), { target: { value: 'Genset shutdown' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(screen.getByTestId('tree-row')).toHaveTextContent('Genset shutdown'))
  })

  it('a title change alone makes the draft dirty', async () => {
    openNote()
    await startEditing()
    fireEvent.change(screen.getByLabelText('Title'), { target: { value: 'Genset shutdown' } })
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
  })

  it('a blank title disables Save and says the note needs a title', async () => {
    const { patchNote } = openNote()
    await startEditing()

    fireEvent.change(screen.getByLabelText('Title'), { target: { value: '  ' } })

    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
    expect(screen.getByText('The note needs a title.')).toBeInTheDocument()
    expect(patchNote).not.toHaveBeenCalled()
  })

  it('Discard throws the edits away and shows the saved note', async () => {
    const { patchNote } = openNote()
    const body = await startEditing()
    fireEvent.change(body, { target: { value: 'Closed.' } })

    fireEvent.click(screen.getByRole('button', { name: 'Discard' }))

    expect(screen.queryByLabelText('Note body')).not.toBeInTheDocument()
    expect(await screen.findByText('Open the seacock first.')).toBeInTheDocument()
    expect(patchNote).not.toHaveBeenCalled()
    expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()
  })

  it('a failed save shows the error and stays dirty in edit mode', async () => {
    openNote({ patchNote: vi.fn().mockRejectedValue(new Error('disk full')) })
    const body = await startEditing()
    fireEvent.change(body, { target: { value: 'Closed.' } })

    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('disk full')
    expect(screen.getByLabelText('Note body')).toHaveValue('Closed.')
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
    expect(screen.queryByRole('button', { name: 'Read' })).not.toBeInTheDocument()
  })

  describe('closing the viewer', () => {
    function openWithClose() {
      const getNote = vi.fn().mockResolvedValue(detail)
      const onDocumentChange = vi.fn()
      const { router, wrapper } = testRouter('/documents')
      render(
        <DocumentViewerSheet documentId="N" knownDocuments={[noteDoc]} onDocumentChange={onDocumentChange} getNote={getNote} patchNote={vi.fn()} />,
        { wrapper },
      )
      return { onDocumentChange, router }
    }
    const pressEscape = () => fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })

    it('is refused while the draft is dirty, and the bar says why', async () => {
      const { onDocumentChange } = openWithClose()
      fireEvent.change(await startEditing(), { target: { value: 'Closed.' } })

      pressEscape()
      fireEvent.click(screen.getByRole('button', { name: 'Close' }))

      expect(onDocumentChange).not.toHaveBeenCalled()
      expect(within(actionRow()).getByText('Save or discard your changes first.')).toBeInTheDocument()
    })

    it('works as before when the draft is clean', async () => {
      const { onDocumentChange } = openWithClose()
      await startEditing()

      pressEscape()

      await waitFor(() => expect(onDocumentChange).toHaveBeenCalledWith(null))
    })

    it('works again once the unsaved edits are discarded', async () => {
      const { onDocumentChange } = openWithClose()
      fireEvent.change(await startEditing(), { target: { value: 'Closed.' } })
      fireEvent.click(screen.getByRole('button', { name: 'Discard' }))

      fireEvent.click(screen.getByRole('button', { name: 'Close' }))

      await waitFor(() => expect(onDocumentChange).toHaveBeenCalledWith(null))
    })

    it('holds a move through the router, such as Details, while the draft is dirty', async () => {
      const { router } = openWithClose()
      fireEvent.change(await startEditing(), { target: { value: 'Closed.' } })

      const moved = router.navigate({ panel: 'documents', route: { view: 'details', id: 'N', folderId: null, sectionId: null } })

      expect(moved).toBe(false)
      expect(router.getSnapshot().pending?.kind).toBe('dirty')
    })
  })

  describe('a note whose text did not load', () => {
    it('offers neither Edit nor Export PDF, so Save cannot overwrite the body with nothing', async () => {
      const getNote = vi.fn().mockRejectedValue(new Error('note file missing'))
      const { wrapper } = testRouter('/')
      render(<DocumentViewerSheet documentId="N" knownDocuments={[noteDoc]} onDocumentChange={vi.fn()} getNote={getNote} patchNote={vi.fn()} />, { wrapper })

      expect(await screen.findByRole('alert')).toHaveTextContent('note file missing')

      expect(screen.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Export PDF' })).not.toBeInTheDocument()
    })
  })

  describe('a save that answers late', () => {
    it('leaves the note that is open now alone', async () => {
      const other = { ...doc('M', 'Genset shutdown', 'text/markdown'), kind: 'note' } as DocumentRecord
      const bodies: Record<string, string> = { N: 'Open the seacock first.', M: 'Close the seacock last.' }
      const getNote = vi.fn(async (id: string) => ({ document: noteDoc, body: bodies[id], checklist: [] }))
      let finish!: (value: typeof detail) => void
      const patchNote = vi.fn(() => new Promise<typeof detail>((resolve) => { finish = resolve }))
      const { wrapper } = testRouter('/')
      const props = { knownDocuments: [noteDoc, other], onDocumentChange: vi.fn(), getNote, patchNote }
      const { rerender } = render(<DocumentViewerSheet documentId="N" {...props} />, { wrapper })
      fireEvent.change(await startEditing(), { target: { value: 'Closed.' } })
      fireEvent.click(screen.getByRole('button', { name: 'Save' }))
      await waitFor(() => expect(patchNote).toHaveBeenCalled())

      rerender(<DocumentViewerSheet documentId="M" {...props} />)
      await screen.findByText('Close the seacock last.')
      await act(async () => { finish({ ...detail, body: 'Closed.' }) })

      expect(screen.getByText('Close the seacock last.')).toBeInTheDocument()
      expect(screen.queryByText('Closed.')).not.toBeInTheDocument()
    })
  })

  describe('renaming', () => {
    it('reads the document lists again, whichever patchNote saved it', async () => {
      vi.mocked(invalidateDocumentLists).mockClear()
      openNote()
      await startEditing()
      fireEvent.change(screen.getByLabelText('Title'), { target: { value: 'Genset shutdown' } })
      fireEvent.click(screen.getByRole('button', { name: 'Save' }))

      await waitFor(() => expect(invalidateDocumentLists).toHaveBeenCalledWith({ counts: false }))
    })

    it('leaves the lists alone when only the body changed', async () => {
      vi.mocked(invalidateDocumentLists).mockClear()
      const { patchNote } = openNote()
      fireEvent.change(await startEditing(), { target: { value: 'Closed.' } })
      fireEvent.click(screen.getByRole('button', { name: 'Save' }))

      await waitFor(() => expect(patchNote).toHaveBeenCalled())
      await waitFor(() => expect(screen.queryByLabelText('Note body')).not.toBeInTheDocument())
      expect(invalidateDocumentLists).not.toHaveBeenCalled()
    })
  })

  describe('the Title field of an untitled note', () => {
    const untitled = { ...doc('U', 'genset-notes.md', 'text/markdown'), kind: 'note', title: '' } as DocumentRecord

    function openUntitled() {
      const getNote = vi.fn().mockResolvedValue({ document: untitled, body: 'Open the seacock first.', checklist: [] })
      const patchNote = vi.fn().mockResolvedValue({ document: untitled, body: 'Open the seacock first.', checklist: [] })
      const { wrapper } = testRouter('/')
      render(<DocumentViewerSheet documentId="U" knownDocuments={[untitled]} onDocumentChange={vi.fn()} getNote={getNote} patchNote={patchNote} />, { wrapper })
      return { patchNote }
    }

    it('starts empty with the file name as its placeholder, not as a value', async () => {
      openUntitled()
      await startEditing()

      const title = screen.getByLabelText('Title')
      expect(title).toHaveValue('')
      expect(title).toHaveAttribute('placeholder', 'genset-notes.md')
    })

    it('is not dirty until the operator types, and an empty title blocks Save', async () => {
      const { patchNote } = openUntitled()
      fireEvent.change(await startEditing(), { target: { value: 'Closed.' } })

      expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
      expect(screen.getByText('The note needs a title.')).toBeInTheDocument()

      fireEvent.change(screen.getByLabelText('Title'), { target: { value: 'Genset notes' } })
      expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
      expect(patchNote).not.toHaveBeenCalled()
    })
  })
})
