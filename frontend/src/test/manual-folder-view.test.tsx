import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { act, render, screen, fireEvent, waitFor, within } from '@testing-library/react'
import { testRouter } from './helpers/router'

import { ManualFolderView } from '@/components/documents/manual-folder-view'
import { SaveBarSlot } from '@/components/patterns/save-bar-slot'
import { useManuals } from '@/hooks/use-manuals'
import { useNotes } from '@/hooks/use-notes'
import type { ManualTreeNode } from '@/hooks/use-manuals'

// Revision "one panel, not three" (2026-09-20): ManualFolderView is what's
// left of the deleted manuals-panel.tsx once its none/one/several state
// machine and switcher move out to Documents' own folder browsing (a
// manual IS a folder, so switching between manuals is just navigating
// between folders the ordinary way) - this file re-expresses that panel's
// surviving coverage (tree order, Arrange, reading a section, promote/
// demote) against the standalone component. Same mocking convention as the
// deleted manuals-panel.test.tsx: useManuals and useNotes mocked,
// findManualTreeNode left real (a pure helper the component calls
// directly, not through the hook).
vi.mock('@/hooks/use-manuals', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/hooks/use-manuals')>()
  return { ...actual, useManuals: vi.fn() }
})
vi.mock('@/hooks/use-notes')

// note-editor.tsx is the lazy-loaded Plate-based WYSIWYG editor (ADR 0117) -
// its own round-trip/golden-file coverage lives in note-editor.test.tsx.
// This file only needs to prove ManualFolderView's Edit toggle reaches it
// and that Save goes through use-notes.ts's patchNote, so it stands in a
// lightweight fake exposing exactly that contract (value/onSave), the same
// way a heavy lazy dependency is stubbed anywhere else in this suite.
vi.mock('@/components/note-editor', () => import('./helpers/fake-note-editor'))

// checklist-runner.tsx has its own full coverage (checklist-runner.test.tsx)
// against a mocked use-checklist-run - this file only needs to prove
// ManualFolderView's "Start checklist" reaches it with the right note, and
// that Back exits the runner mode back to the reading view, so it stands in
// the same lightweight fake shape as the NoteEditor mock above.
vi.mock('@/components/documents/checklist-runner', () => ({
  ChecklistRunner: ({ noteId, noteTitle, onExit }: { noteId: string; noteTitle: string; onExit: () => void }) => (
    <div>
      <p>checklist runner: {noteId} ({noteTitle})</p>
      <button type="button" onClick={onExit}>Back</button>
    </div>
  ),
}))

const mockedUseManuals = vi.mocked(useManuals)
const mockedUseNotes = vi.mocked(useNotes)

type ManualsMock = ReturnType<typeof useManuals>
type NotesMock = ReturnType<typeof useNotes>

function makeManualsMock(overrides: Partial<ManualsMock> = {}): ManualsMock {
  return {
    manuals: [],
    manualsLoading: false,
    manualsError: null,
    refreshManuals: vi.fn(),
    tree: null,
    treeLoading: false,
    treeError: null,
    refreshTree: vi.fn(),
    createManual: vi.fn(),
    flagManual: vi.fn(),
    clearManual: vi.fn(),
    reorder: vi.fn(),
    renameNode: vi.fn(),
    ...overrides,
  }
}

function makeNotesMock(overrides: Partial<NotesMock> = {}): NotesMock {
  return {
    notes: [],
    loading: false,
    error: null,
    refresh: vi.fn(),
    getNote: vi.fn(),
    createNote: vi.fn(),
    patchNote: vi.fn(),
    ...overrides,
  }
}

function docNode(overrides: Partial<ManualTreeNode> = {}): ManualTreeNode {
  return {
    type: 'document', id: 'n1', name: 'Genset start-up', sort_index: 0, updated_at: '2026-01-01T00:00:00Z',
    kind: 'note', note_type: 'procedure',
    ...overrides,
  }
}

function rootTree(children: ManualTreeNode[], overrides: Partial<ManualTreeNode> = {}): ManualTreeNode {
  return {
    type: 'folder', id: 'm1', name: 'Operations Manual', sort_index: 0, updated_at: '2026-01-01T00:00:00Z',
    children,
    ...overrides,
  }
}

// The shell's header carries the SaveBarSlot a dirty draft's save bar portals
// into (App.tsx); this stand-in header is what the tests look for it in.
function renderView(props: Partial<React.ComponentProps<typeof ManualFolderView>> = {}) {
  return render(
    <>
      <header data-testid="header" className="relative"><SaveBarSlot /></header>
      <ManualFolderView
        folderId="m1"
        sectionId="n1"
        onSectionChange={vi.fn()}
        onDemoted={vi.fn()}
        onNavigateDocument={vi.fn()}
        {...props}
      />
    </>,
  )
}

beforeEach(() => {
  vi.clearAllMocks()
  mockedUseManuals.mockReturnValue(makeManualsMock())
  mockedUseNotes.mockReturnValue(makeNotesMock())
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ManualFolderView: tree order', () => {
  it('renders sections in the order the server sent them (sort_index), not re-sorted by name', () => {
    const tree = rootTree([
      docNode({ id: 'n-z', name: 'Zebra procedure', sort_index: 0 }),
      docNode({ id: 'n-a', name: 'Alpha procedure', sort_index: 1 }),
    ])
    mockedUseManuals.mockReturnValue(makeManualsMock({ tree }))

    render(<ManualFolderView folderId="m1" sectionId={null} onSectionChange={vi.fn()} onDemoted={vi.fn()} onNavigateDocument={vi.fn()} />)

    const names = screen.getAllByText(/procedure$/).map((el) => el.textContent)
    expect(names).toEqual(['Zebra procedure', 'Alpha procedure'])
  })
})

describe('ManualFolderView: Arrange', () => {
  it('turning on Arrange reveals move controls, and moving the second item up commits one renumbered reorder call', async () => {
    const reorder = vi.fn().mockResolvedValue(undefined)
    const tree = rootTree([
      docNode({ id: 'n-1', name: 'Startup', sort_index: 3 }),
      docNode({ id: 'n-2', name: 'Shutdown', sort_index: 7 }),
    ])
    mockedUseManuals.mockReturnValue(makeManualsMock({ tree, reorder }))

    render(<ManualFolderView folderId="m1" sectionId={null} onSectionChange={vi.fn()} onDemoted={vi.fn()} onNavigateDocument={vi.fn()} />)
    expect(screen.queryByRole('button', { name: /Move "Shutdown" up/ })).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Arrange' }))
    fireEvent.click(screen.getByRole('button', { name: 'Move "Shutdown" up' }))

    await waitFor(() => expect(reorder).toHaveBeenCalledWith('m1', [
      { kind: 'document', id: 'n-2', sort_index: 0 },
      { kind: 'document', id: 'n-1', sort_index: 1 },
    ]))
  })
})

describe('ManualFolderView: reading and editing a section', () => {
  it('selecting a note section fetches its body through use-notes.ts and renders it', async () => {
    const getNote = vi.fn().mockResolvedValue({ document: docNode(), body: 'Open the seacock first.' })
    mockedUseManuals.mockReturnValue(makeManualsMock({ tree: rootTree([docNode({ id: 'n1', name: 'Genset start-up' })]) }))
    mockedUseNotes.mockReturnValue(makeNotesMock({ getNote }))

    render(<ManualFolderView folderId="m1" sectionId="n1" onSectionChange={vi.fn()} onDemoted={vi.fn()} onNavigateDocument={vi.fn()} />)

    await waitFor(() => expect(getNote).toHaveBeenCalledWith('n1'))
    expect(await screen.findByText('Open the seacock first.')).toBeInTheDocument()
  })

  it('selecting a non-note (filed document) section shows a placeholder instead of calling getNote', () => {
    const getNote = vi.fn()
    mockedUseManuals.mockReturnValue(makeManualsMock({
      tree: rootTree([docNode({ id: 'd1', name: 'Data plate photo', kind: 'file', note_type: undefined })]),
    }))
    mockedUseNotes.mockReturnValue(makeNotesMock({ getNote }))

    render(<ManualFolderView folderId="m1" sectionId="d1" onSectionChange={vi.fn()} onDemoted={vi.fn()} onNavigateDocument={vi.fn()} />)

    expect(screen.getByText(/filed document, not a note/)).toBeInTheDocument()
    expect(getNote).not.toHaveBeenCalled()
  })

  // ADR 0117 / the revision's own "Editing" requirement: the Edit toggle is
  // the only way NoteEditor is reachable from a manual section, and Save
  // must go through use-notes.ts's patchNote, not a raw fetch (the deleted
  // manuals-panel.tsx's own ManualReadingPane did exactly that raw fetch -
  // this is the regression it must not repeat).
  it('a note section opens in the editor and saves through patchNote', async () => {
    const getNote = vi.fn().mockResolvedValue({ document: docNode(), body: 'Open the seacock first.' })
    const patchNote = vi.fn().mockResolvedValue({ document: docNode(), body: 'Open the seacock first. edited' })
    mockedUseManuals.mockReturnValue(makeManualsMock({ tree: rootTree([docNode({ id: 'n1', name: 'Genset start-up' })]) }))
    mockedUseNotes.mockReturnValue(makeNotesMock({ getNote, patchNote }))

    renderView()
    await screen.findByText('Open the seacock first.')

    fireEvent.click(screen.getByRole('button', { name: 'Edit' }))
    expect(screen.getByLabelText('Note body')).toHaveValue('Open the seacock first.')

    fireEvent.change(screen.getByLabelText('Note body'), { target: { value: 'Open the seacock first. edited' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(patchNote).toHaveBeenCalledWith('n1', { body: 'Open the seacock first. edited' }))
  })
})

// Save sits at the top: the app header's save bar (the CRUD pattern library's
// SaveBar), not a button under the text. It appears once the operator has
// changed something, and while it is there the only ways out are Save and
// Discard.
describe('ManualFolderView: saving a note from the header', () => {
  async function openEditor(overrides: Partial<NotesMock> = {}) {
    const getNote = vi.fn().mockResolvedValue({ document: docNode(), body: 'Open the seacock first.' })
    const patchNote = vi.fn().mockResolvedValue({ document: docNode(), body: 'Open the seacock first. edited' })
    mockedUseManuals.mockReturnValue(makeManualsMock({ tree: rootTree([docNode({ id: 'n1', name: 'Genset start-up' })]) }))
    mockedUseNotes.mockReturnValue(makeNotesMock({ getNote, patchNote, ...overrides }))
    renderView()
    await screen.findByText('Open the seacock first.')
    fireEvent.click(screen.getByRole('button', { name: 'Edit' }))
    return { patchNote }
  }
  const header = () => within(screen.getByTestId('header'))

  it('shows no Save until something changes, then offers Save and Discard in the header', async () => {
    await openEditor()
    expect(header().queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()

    fireEvent.change(screen.getByLabelText('Note body'), { target: { value: 'Closed.' } })

    expect(header().getByText('Unsaved changes')).toBeInTheDocument()
    expect(header().getByRole('button', { name: 'Save' })).toBeEnabled()
    expect(header().getByRole('button', { name: 'Discard' })).toBeInTheDocument()
  })

  it('draws no Save button under the text', async () => {
    await openEditor()
    fireEvent.change(screen.getByLabelText('Note body'), { target: { value: 'Closed.' } })
    const pane = screen.getByLabelText('Note body').closest('[data-testid="reading-pane"]') as HTMLElement
    expect(within(pane).queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()
  })

  it('hides the Read toggle while there are unsaved changes', async () => {
    await openEditor()
    expect(screen.getByRole('button', { name: 'Read' })).toBeInTheDocument()

    fireEvent.change(screen.getByLabelText('Note body'), { target: { value: 'Closed.' } })

    expect(screen.queryByRole('button', { name: 'Read' })).not.toBeInTheDocument()
  })

  it('Save patches the note and returns to the read view', async () => {
    const { patchNote } = await openEditor()
    fireEvent.change(screen.getByLabelText('Note body'), { target: { value: 'Closed.' } })

    fireEvent.click(header().getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(patchNote).toHaveBeenCalledWith('n1', { body: 'Closed.' }))
    await waitFor(() => expect(screen.queryByLabelText('Note body')).not.toBeInTheDocument())
    expect(header().queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()
  })

  it('Discard throws the edits away and shows the saved note again', async () => {
    const { patchNote } = await openEditor()
    fireEvent.change(screen.getByLabelText('Note body'), { target: { value: 'Closed.' } })
    fireEvent.change(screen.getByLabelText('Title'), { target: { value: 'Something else' } })

    fireEvent.click(header().getByRole('button', { name: 'Discard' }))

    expect(screen.queryByLabelText('Note body')).not.toBeInTheDocument()
    expect(screen.getByText('Open the seacock first.')).toBeInTheDocument()
    expect(header().queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()
    expect(patchNote).not.toHaveBeenCalled()

    // The next Edit starts from the saved note, not from the thrown-away draft.
    fireEvent.click(screen.getByRole('button', { name: 'Edit' }))
    expect(screen.getByLabelText('Note body')).toHaveValue('Open the seacock first.')
    expect(screen.getByLabelText('Title')).toHaveValue('Genset start-up')
  })

  it('a failed save shows the error in the bar and stays dirty in edit mode', async () => {
    const patchNote = vi.fn().mockRejectedValue(new Error('disk full'))
    await openEditor({ patchNote })
    fireEvent.change(screen.getByLabelText('Note body'), { target: { value: 'Closed.' } })

    fireEvent.click(header().getByRole('button', { name: 'Save' }))

    expect(await header().findByRole('alert')).toHaveTextContent('disk full')
    expect(screen.getByLabelText('Note body')).toHaveValue('Closed.')
    expect(header().getByRole('button', { name: 'Save' })).toBeEnabled()
    expect(screen.queryByRole('button', { name: 'Read' })).not.toBeInTheDocument()
  })
})

describe('ManualFolderView: Export PDF', () => {
  async function openNote() {
    const getNote = vi.fn().mockResolvedValue({ document: docNode(), body: 'Open the seacock first.' })
    mockedUseManuals.mockReturnValue(makeManualsMock({ tree: rootTree([docNode({ id: 'n1', name: 'Genset start-up' })]) }))
    mockedUseNotes.mockReturnValue(makeNotesMock({ getNote }))
    renderView()
    await screen.findByText('Open the seacock first.')
  }

  it('is offered beside Edit once the note has loaded', async () => {
    await openNote()
    expect(screen.getByRole('button', { name: 'Export PDF' })).toBeEnabled()
  })

  it('is hidden while editing, and back after Read', async () => {
    await openNote()
    fireEvent.click(screen.getByRole('button', { name: 'Edit' }))
    expect(screen.queryByRole('button', { name: 'Export PDF' })).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Read' }))
    expect(screen.getByRole('button', { name: 'Export PDF' })).toBeInTheDocument()
  })

  it('is hidden while a checklist runs', async () => {
    const getNote = vi.fn().mockResolvedValue({
      document: docNode(),
      body: '- [ ] Seacocks open',
      checklist: [{ item_key: 'k1', occurrence: 0, text: 'Seacocks open', depth: 0 }],
    })
    mockedUseManuals.mockReturnValue(makeManualsMock({ tree: rootTree([docNode({ id: 'n1', name: 'Genset start-up' })]) }))
    mockedUseNotes.mockReturnValue(makeNotesMock({ getNote }))
    renderView()
    fireEvent.click(await screen.findByRole('button', { name: /Start checklist/ }))

    expect(screen.queryByRole('button', { name: 'Export PDF' })).not.toBeInTheDocument()
  })

  it('is not offered for a filed document that is not a note', () => {
    mockedUseManuals.mockReturnValue(makeManualsMock({
      tree: rootTree([docNode({ id: 'd1', name: 'Data plate photo', kind: 'file', note_type: undefined })]),
    }))
    renderView({ sectionId: 'd1' })

    expect(screen.queryByRole('button', { name: 'Export PDF' })).not.toBeInTheDocument()
  })
})

describe('ManualFolderView: the title field in Edit', () => {
  async function openEditor(patchNote = vi.fn().mockResolvedValue({ document: docNode(), body: 'Open the seacock first.' })) {
    const getNote = vi.fn().mockResolvedValue({ document: docNode(), body: 'Open the seacock first.' })
    mockedUseManuals.mockReturnValue(makeManualsMock({ tree: rootTree([docNode({ id: 'n1', name: 'Genset start-up' })]) }))
    mockedUseNotes.mockReturnValue(makeNotesMock({ getNote, patchNote }))
    renderView()
    await screen.findByText('Open the seacock first.')
    fireEvent.click(screen.getByRole('button', { name: 'Edit' }))
    return { patchNote }
  }
  const header = () => within(screen.getByTestId('header'))

  it('shows a Title field above the editor holding the current title', async () => {
    await openEditor()
    const title = screen.getByLabelText('Title')
    expect(title).toHaveValue('Genset start-up')
    expect(title.compareDocumentPosition(screen.getByLabelText('Note body')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('changing the title alone makes the draft dirty and saves the title alone', async () => {
    const { patchNote } = await openEditor()
    expect(header().queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()

    fireEvent.change(screen.getByLabelText('Title'), { target: { value: '  Genset shutdown  ' } })
    fireEvent.click(header().getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(patchNote).toHaveBeenCalledTimes(1))
    expect(patchNote).toHaveBeenCalledWith('n1', { title: 'Genset shutdown' })
  })

  it('a blank title blocks Save and says the note needs a title', async () => {
    const { patchNote } = await openEditor()

    fireEvent.change(screen.getByLabelText('Title'), { target: { value: '   ' } })

    expect(header().getByRole('button', { name: 'Save' })).toBeDisabled()
    expect(screen.getByText('The note needs a title.')).toBeInTheDocument()
    expect(patchNote).not.toHaveBeenCalled()
  })
})

// A draft that is dirty holds any move off the open section: the router's own
// unsaved-changes prompt (Save and continue / Discard / Cancel) decides.
describe('ManualFolderView: unsaved edits and moving to another section', () => {
  const twoSections = () => rootTree([
    docNode({ id: 'n1', name: 'Genset start-up' }),
    docNode({ id: 'n2', name: 'Genset shutdown', sort_index: 1 }),
  ])
  const bodies: Record<string, string> = { n1: 'Open the seacock first.', n2: 'Close the seacock last.' }
  const getNote = vi.fn().mockImplementation(async (id: string) => ({ document: docNode({ id }), body: bodies[id] }))
  const sectionOf = (router: ReturnType<typeof testRouter>['router']) => {
    const location = router.getSnapshot().location
    return location.panel === 'documents' && location.route.view === 'browse' ? location.route.sectionId : undefined
  }

  function renderRouted(patchNote = vi.fn()) {
    mockedUseManuals.mockReturnValue(makeManualsMock({ tree: twoSections() }))
    mockedUseNotes.mockReturnValue(makeNotesMock({ getNote, patchNote }))
    const { router, wrapper } = testRouter('/documents?folder=m1&section=n1')
    const onSectionChange = (id: string | null) =>
      router.navigate({ panel: 'documents', route: { view: 'browse', folderId: 'm1', sectionId: id, documentId: null } })
    const view = (sectionId: string | null) => (
      <>
        <header data-testid="header" className="relative"><SaveBarSlot /></header>
        <ManualFolderView folderId="m1" sectionId={sectionId} onSectionChange={onSectionChange} onNavigateDocument={vi.fn()} />
      </>
    )
    const utils = render(view('n1'), { wrapper })
    return { router, patchNote, utils, view }
  }

  it('holds the move to another section while the draft is dirty', async () => {
    const { router } = renderRouted()
    await screen.findByText('Open the seacock first.')
    fireEvent.click(screen.getByRole('button', { name: 'Edit' }))
    fireEvent.change(screen.getByLabelText('Note body'), { target: { value: 'Closed.' } })

    fireEvent.click(screen.getByRole('button', { name: 'Genset shutdown' }))

    expect(sectionOf(router)).toBe('n1')
    expect(router.getSnapshot().pending).not.toBeNull()
    expect(router.getSnapshot().pending?.kind).toBe('dirty')
  })

  it('Save and continue saves the draft and then opens the other section', async () => {
    const patchNote = vi.fn().mockResolvedValue({ document: docNode(), body: 'Closed.' })
    const { router } = renderRouted(patchNote)
    await screen.findByText('Open the seacock first.')
    fireEvent.click(screen.getByRole('button', { name: 'Edit' }))
    fireEvent.change(screen.getByLabelText('Note body'), { target: { value: 'Closed.' } })
    fireEvent.click(screen.getByRole('button', { name: 'Genset shutdown' }))

    await act(async () => { await router.saveAndContinue() })

    expect(patchNote).toHaveBeenCalledWith('n1', { body: 'Closed.' })
    expect(sectionOf(router)).toBe('n2')
  })

  it('does not hold the move while the note is only being read, or is open but untouched', async () => {
    const { router } = renderRouted()
    await screen.findByText('Open the seacock first.')
    fireEvent.click(screen.getByRole('button', { name: 'Edit' }))

    fireEvent.click(screen.getByRole('button', { name: 'Genset shutdown' }))

    expect(router.getSnapshot().pending).toBeNull()
    expect(sectionOf(router)).toBe('n2')
  })

  it('a save that answers after another section was opened leaves that section alone', async () => {
    let finish!: (value: { document: ManualTreeNode; body: string }) => void
    const patchNote = vi.fn(() => new Promise<{ document: ManualTreeNode; body: string }>((resolve) => { finish = resolve }))
    const { utils, view } = renderRouted(patchNote)
    await screen.findByText('Open the seacock first.')
    fireEvent.click(screen.getByRole('button', { name: 'Edit' }))
    fireEvent.change(screen.getByLabelText('Note body'), { target: { value: 'Closed.' } })
    fireEvent.click(within(screen.getByTestId('header')).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(patchNote).toHaveBeenCalled())

    utils.rerender(view('n2'))
    await screen.findByText('Close the seacock last.')
    await act(async () => { finish({ document: docNode(), body: 'Closed.' }) })

    expect(screen.getByText('Close the seacock last.')).toBeInTheDocument()
    expect(screen.queryByText('Closed.')).not.toBeInTheDocument()
  })
})

describe('ManualFolderView: renaming and details from the tree', () => {
  const tree = () => rootTree([
    docNode({ id: 'n1', name: 'Departure Checklist' }),
    { type: 'folder', id: 'f1', name: 'Engine room', sort_index: 1, updated_at: '2026-01-01T00:00:00Z', children: [] },
  ])

  it('every section row has an actions menu named for the section', () => {
    mockedUseManuals.mockReturnValue(makeManualsMock({ tree: tree() }))
    renderView({ sectionId: null })

    expect(screen.getByRole('button', { name: 'Actions for "Departure Checklist"' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Actions for "Engine room"' })).toBeInTheDocument()
  })

  it('keeps the menu trigger at the 44px touch target', () => {
    mockedUseManuals.mockReturnValue(makeManualsMock({ tree: tree() }))
    renderView({ sectionId: null })

    const trigger = screen.getByRole('button', { name: 'Actions for "Departure Checklist"' })
    expect(trigger.className).toContain('h-11')
    expect(trigger.className).toContain('w-11')
  })

  it('hides the menus while Arrange is on', () => {
    mockedUseManuals.mockReturnValue(makeManualsMock({ tree: tree() }))
    renderView({ sectionId: null })

    fireEvent.click(screen.getByRole('button', { name: 'Arrange' }))

    expect(screen.queryByRole('button', { name: /^Actions for/ })).not.toBeInTheDocument()
  })

  it('a document row offers Rename and Details…, a folder row only Rename', () => {
    mockedUseManuals.mockReturnValue(makeManualsMock({ tree: tree() }))
    renderView({ sectionId: null, onEditDocument: vi.fn() })

    fireEvent.click(screen.getByRole('button', { name: 'Actions for "Departure Checklist"' }))
    expect(screen.getByRole('menuitem', { name: 'Rename' })).toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: 'Details…' })).toBeInTheDocument()
  })

  it('Rename on a document asks for a Title and renames it', async () => {
    const renameNode = vi.fn().mockResolvedValue(undefined)
    mockedUseManuals.mockReturnValue(makeManualsMock({ tree: tree(), renameNode }))
    renderView({ sectionId: null })

    fireEvent.click(screen.getByRole('button', { name: 'Actions for "Departure Checklist"' }))
    fireEvent.click(screen.getByRole('menuitem', { name: 'Rename' }))
    const field = await screen.findByLabelText('Title')
    expect(field).toHaveValue('Departure Checklist')
    fireEvent.change(field, { target: { value: 'Leaving the dock' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(renameNode).toHaveBeenCalledWith({ type: 'document', id: 'n1' }, 'Leaving the dock'))
    await waitFor(() => expect(screen.queryByLabelText('Title')).not.toBeInTheDocument())
  })

  it('Rename on a folder asks for a Folder name and renames the folder', async () => {
    const renameNode = vi.fn().mockResolvedValue(undefined)
    mockedUseManuals.mockReturnValue(makeManualsMock({ tree: tree(), renameNode }))
    renderView({ sectionId: null })

    fireEvent.click(screen.getByRole('button', { name: 'Actions for "Engine room"' }))
    expect(screen.queryByRole('menuitem', { name: 'Details…' })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('menuitem', { name: 'Rename' }))
    const field = await screen.findByLabelText('Folder name')
    fireEvent.change(field, { target: { value: 'Engine bay' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(renameNode).toHaveBeenCalledWith({ type: 'folder', id: 'f1' }, 'Engine bay'))
  })

  it('a failed rename says why and keeps the dialog open', async () => {
    const renameNode = vi.fn().mockRejectedValue(new Error('folder name already exists'))
    mockedUseManuals.mockReturnValue(makeManualsMock({ tree: tree(), renameNode }))
    renderView({ sectionId: null })

    fireEvent.click(screen.getByRole('button', { name: 'Actions for "Engine room"' }))
    fireEvent.click(screen.getByRole('menuitem', { name: 'Rename' }))
    fireEvent.change(await screen.findByLabelText('Folder name'), { target: { value: 'Galley' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByText('folder name already exists')).toBeInTheDocument()
    expect(screen.getByLabelText('Folder name')).toBeInTheDocument()
  })

  it('Details… opens that document\'s Details page', () => {
    const onEditDocument = vi.fn()
    mockedUseManuals.mockReturnValue(makeManualsMock({ tree: tree() }))
    renderView({ sectionId: null, onEditDocument })

    fireEvent.click(screen.getByRole('button', { name: 'Actions for "Departure Checklist"' }))
    fireEvent.click(screen.getByRole('menuitem', { name: 'Details…' }))

    expect(onEditDocument).toHaveBeenCalledWith('n1')
  })
})

describe('ManualFolderView: checklist runner (plan §7, ADR 0118)', () => {
  it('shows Start checklist when the section has checklist items, and opens the runner', async () => {
    const getNote = vi.fn().mockResolvedValue({
      document: docNode(),
      body: '- [ ] Seacocks open\n- [ ] Check bilge',
      checklist: [
        { item_key: 'k1', occurrence: 0, text: 'Seacocks open', depth: 0 },
        { item_key: 'k2', occurrence: 0, text: 'Check bilge', depth: 0 },
      ],
    })
    mockedUseManuals.mockReturnValue(makeManualsMock({ tree: rootTree([docNode({ id: 'n1', name: 'Genset shutdown' })]) }))
    mockedUseNotes.mockReturnValue(makeNotesMock({ getNote }))

    render(<ManualFolderView folderId="m1" sectionId="n1" onSectionChange={vi.fn()} onDemoted={vi.fn()} onNavigateDocument={vi.fn()} />)
    await screen.findByText('Seacocks open')

    const startButton = screen.getByRole('button', { name: /Start checklist/ })
    fireEvent.click(startButton)

    expect(screen.getByText('checklist runner: n1 (Genset shutdown)')).toBeInTheDocument()

    // Back exits the runner MODE, back to the reading view - it does not
    // navigate away from the section.
    fireEvent.click(screen.getByRole('button', { name: 'Back' }))
    expect(screen.getByText('Seacocks open')).toBeInTheDocument()
  })

  it('hides Start checklist when the section has no checklist items', async () => {
    const getNote = vi.fn().mockResolvedValue({
      document: docNode(),
      body: 'Fuel return is the inboard valve.',
      checklist: [],
    })
    mockedUseManuals.mockReturnValue(makeManualsMock({ tree: rootTree([docNode({ id: 'n1', name: 'Fuel valves' })]) }))
    mockedUseNotes.mockReturnValue(makeNotesMock({ getNote }))

    render(<ManualFolderView folderId="m1" sectionId="n1" onSectionChange={vi.fn()} onDemoted={vi.fn()} onNavigateDocument={vi.fn()} />)
    await screen.findByText('Fuel return is the inboard valve.')

    expect(screen.queryByRole('button', { name: /Start checklist/ })).not.toBeInTheDocument()
  })
})

describe('ManualFolderView: demoting', () => {
  it('"Stop treating as manual" calls clearManual and reports back to the caller', async () => {
    const clearManual = vi.fn().mockResolvedValue(undefined)
    mockedUseManuals.mockReturnValue(makeManualsMock({ tree: rootTree([]), clearManual }))
    const onDemoted = vi.fn()

    render(<ManualFolderView folderId="m1" sectionId={null} onSectionChange={vi.fn()} onDemoted={onDemoted} onNavigateDocument={vi.fn()} />)
    fireEvent.click(screen.getByRole('button', { name: 'Stop treating as manual' }))

    await waitFor(() => expect(clearManual).toHaveBeenCalledWith('m1'))
    expect(onDemoted).toHaveBeenCalled()
  })
})
