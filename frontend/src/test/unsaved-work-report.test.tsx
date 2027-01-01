/**
 * Drafts the update reload must ask about: a note being edited, a note being
 * captured, and a service log entry being entered. Each reports unsaved work
 * to the router while it holds some, and stops when saved, emptied or closed.
 * A note being edited is a real guard (it holds a move away); the others only
 * report, so the update reload asks and navigation stays free.
 */
import { afterEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'

vi.mock('@/hooks/use-notes')
vi.mock('@/hooks/use-inventory', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/hooks/use-inventory')>()
  return { ...actual, useEquipment: () => ({ items: [], loading: false, error: null, refresh: vi.fn() }) }
})

import { useEffect } from 'react'

import { NoteDraftEditor } from '@/components/documents/note-draft-editor'
import { useNoteDraft } from '@/hooks/use-note-draft'
import { MateSummaryNoteDialog } from '@/components/mate-summary-note-dialog'
import { NoteCaptureSheet } from '@/components/documents/note-capture-sheet'
import { MaintenanceCompleteDialog, MaintenanceLogEntryDialog } from '@/components/inventory/maintenance-log-dialogs'
import { useNotes } from '@/hooks/use-notes'
import type { MaintenanceLogEntry, MaintenanceRule } from '@/hooks/use-maintenance'
import { ITEM_RULE_PROVENANCE } from './maintenance-fixtures'
import { testRouter } from './helpers/router'

async function typeInSource(text: string) {
  fireEvent.click(await screen.findByRole('button', { name: 'Markdown source' }))
  fireEvent.change(await screen.findByLabelText('Note markdown source'), { target: { value: text } })
}

// The screens that edit a note (the manual's reading pane, the viewer) hold the
// draft through useNoteDraft; this is the smallest screen that does the same.
function NoteDraftScreen({ onSave }: { onSave: () => Promise<void> }) {
  const draft = useNoteDraft({ resetKey: 'note-1', onSave })
  const { start } = draft
  useEffect(() => { start('Genset start-up') }, [start])
  return (
    <>
      {draft.editing && <NoteDraftEditor draft={draft} body={'- [ ] Todo\n'} />}
      <button type="button" onClick={() => { void draft.save() }}>Save draft</button>
      <button type="button" onClick={draft.discard}>Discard draft</button>
    </>
  )
}

describe('a note being edited', () => {
  it('counts as unsaved work once edited, and not before', async () => {
    const { wrapper, router } = testRouter('/documents')
    render(<NoteDraftScreen onSave={vi.fn().mockResolvedValue(undefined)} />, { wrapper })
    await screen.findByText('Todo')
    expect(router.hasGuards()).toBe(false)

    await typeInSource('half a thought')
    expect(router.hasGuards()).toBe(true)

    fireEvent.click(screen.getByRole('button', { name: 'Save draft' }))
    await waitFor(() => expect(router.hasGuards()).toBe(false))
  })

  it('counts a changed title, and stops once the draft is discarded', async () => {
    const { wrapper, router } = testRouter('/documents')
    render(<NoteDraftScreen onSave={vi.fn()} />, { wrapper })
    await screen.findByText('Todo')
    expect(router.hasGuards()).toBe(false)

    fireEvent.change(screen.getByLabelText('Title'), { target: { value: 'Renamed' } })
    expect(router.hasGuards()).toBe(true)

    fireEvent.click(screen.getByRole('button', { name: 'Discard draft' }))
    expect(router.hasGuards()).toBe(false)
  })

  it('holds a move away from the note while it has unsaved edits, and lets Discard through', async () => {
    const { wrapper, router } = testRouter('/documents')
    render(<NoteDraftScreen onSave={vi.fn()} />, { wrapper })
    await screen.findByText('Todo')
    await typeInSource('half a thought')
    expect(router.navigate({ panel: 'anchor-watch' })).toBe(false)
    expect(router.getSnapshot().pending?.kind).toBe('dirty')
    expect(router.getSnapshot().pending?.label).toBe('Documents')

    act(() => { router.confirmPending() })
    expect(router.getSnapshot().location.panel).toBe('anchor-watch')
  })

  it('Save and continue saves the draft, then makes the move', async () => {
    const { wrapper, router } = testRouter('/documents')
    const onSave = vi.fn().mockResolvedValue(undefined)
    render(<NoteDraftScreen onSave={onSave} />, { wrapper })
    await screen.findByText('Todo')
    await typeInSource('half a thought')
    router.navigate({ panel: 'anchor-watch' })

    await act(async () => { await router.saveAndContinue() })

    expect(onSave).toHaveBeenCalledTimes(1)
    expect(router.getSnapshot().location.panel).toBe('anchor-watch')
  })

  it('keeps the move held when the save fails', async () => {
    const { wrapper, router } = testRouter('/documents')
    render(<NoteDraftScreen onSave={vi.fn().mockRejectedValue(new Error('disk full'))} />, { wrapper })
    await screen.findByText('Todo')
    await typeInSource('half a thought')
    router.navigate({ panel: 'anchor-watch' })

    await act(async () => { await router.saveAndContinue().catch(() => {}) })

    expect(router.getSnapshot().location.panel).toBe('documents')
    expect(router.getSnapshot().pending).not.toBeNull()
  })

  it('does not hold a clean note', async () => {
    const { wrapper, router } = testRouter('/documents')
    render(<NoteDraftScreen onSave={vi.fn()} />, { wrapper })
    await screen.findByText('Todo')
    expect(router.navigate({ panel: 'anchor-watch' })).toBe(true)
  })
})

describe('the new-note sheet', () => {
  it('counts as unsaved work while it holds text, and not once emptied or closed', async () => {
    vi.mocked(useNotes).mockReturnValue({
      notes: [], loading: false, error: null, refresh: vi.fn(), getNote: vi.fn(), createNote: vi.fn(), patchNote: vi.fn(),
    } as unknown as ReturnType<typeof useNotes>)
    const { wrapper, router } = testRouter('/documents')
    const { rerender } = render(<NoteCaptureSheet open onOpenChange={vi.fn()} />, { wrapper })
    fireEvent.click(await screen.findByRole('button', { name: 'Markdown source' }))
    const source = await screen.findByRole('textbox', { name: 'Note markdown source' })
    expect(router.hasGuards()).toBe(false)

    fireEvent.change(source, { target: { value: 'Ring Dave' } })
    expect(router.hasGuards()).toBe(true)

    fireEvent.change(source, { target: { value: '' } })
    expect(router.hasGuards()).toBe(false)

    fireEvent.change(source, { target: { value: 'Ring Dave again' } })
    expect(router.hasGuards()).toBe(true)
    rerender(<NoteCaptureSheet open={false} onOpenChange={vi.fn()} />)
    expect(router.hasGuards()).toBe(false)
  })
})

const rule = (): MaintenanceRule => ({
  id: 'rule-1', equipment_id: 'eq-1', equipment_name: 'Main engine', system: 'propulsion',
  description: 'Oil change', interval_hours: null, interval_months: null,
  due_soon_hours: null, due_soon_months: null, fixed_due_date: '', last_done_at: '',
  last_done_hours: null, profile_service_id: '', procedure_note_id: '',
  ack_reason: '', acknowledged: false, created_at: '', updated_at: '',
  status: 'due_soon', remaining_hours: null, remaining_days: null,
  hours_unknown: false, has_hour_meter_path: true, hours_as_of: null, current_hours: null, hours_by_hand: false, hours_read_on: '',
  ...ITEM_RULE_PROVENANCE,
})

const entry = (): MaintenanceLogEntry => ({
  id: 'log-1', equipment_id: 'eq-1', rule_id: null, performed_at: '2026-06-01', started_at: null,
  hours: 100, kind: 'repair', description: 'Replaced belt', who: 'Skipper',
  cost: null, currency: '', created_at: '', updated_at: '', parts: [], photo_ids: [], pdfs: [],
})

describe('the maintenance log dialogs', () => {
  it('Complete: counts as unsaved work once something is entered, and not when opened blank', () => {
    const { wrapper, router } = testRouter('/inventory')
    render(<MaintenanceCompleteDialog rule={rule()} onCancel={vi.fn()} onComplete={vi.fn()} />, { wrapper })
    expect(router.hasGuards()).toBe(false)

    fireEvent.change(screen.getByLabelText('Notes'), { target: { value: 'Changed oil and filter' } })
    expect(router.hasGuards()).toBe(true)
  })

  it('Complete: stops once closed', () => {
    const { wrapper, router } = testRouter('/inventory')
    const { rerender } = render(<MaintenanceCompleteDialog rule={rule()} onCancel={vi.fn()} onComplete={vi.fn()} />, { wrapper })
    fireEvent.change(screen.getByLabelText('Notes'), { target: { value: 'Changed oil' } })
    expect(router.hasGuards()).toBe(true)
    rerender(<MaintenanceCompleteDialog rule={null} onCancel={vi.fn()} onComplete={vi.fn()} />)
    expect(router.hasGuards()).toBe(false)
  })

  it('Entry: counts as unsaved work after an edit, and not after it is saved', async () => {
    const { wrapper, router } = testRouter('/inventory')
    const onSave = vi.fn().mockResolvedValue(entry())
    render(<MaintenanceLogEntryDialog entry={entry()} equipmentId="eq-1" open onCancel={vi.fn()} onSave={onSave} onDelete={vi.fn()} />, { wrapper })
    expect(router.hasGuards()).toBe(false)

    fireEvent.change(screen.getByLabelText('Who'), { target: { value: 'Mate' } })
    expect(router.hasGuards()).toBe(true)

    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(router.hasGuards()).toBe(false))
  })

  it('Complete: an untouched form is not unsaved work after midnight or a fresh hours reading', () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    try {
      vi.setSystemTime(new Date(2026, 5, 1, 23, 59))
      const { wrapper, router } = testRouter('/inventory')
      const { rerender } = render(<MaintenanceCompleteDialog rule={{ ...rule(), interval_hours: 250, current_hours: 100 }} onCancel={vi.fn()} onComplete={vi.fn()} />, { wrapper })
      expect(router.hasGuards()).toBe(false)

      vi.setSystemTime(new Date(2026, 5, 2, 0, 1))
      rerender(<MaintenanceCompleteDialog rule={{ ...rule(), interval_hours: 250, current_hours: 100 }} onCancel={vi.fn()} onComplete={vi.fn()} />)
      expect(router.hasGuards()).toBe(false)
    } finally {
      vi.useRealTimers()
    }
  })
})

describe('the Mate summary dialog', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('counts as unsaved work while a draft is on screen, and not once closed', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ title: 'T', body: 'B', type: 'quirk', equipment: [] }), { status: 200, headers: { 'Content-Type': 'application/json' } })))
    const { wrapper, router } = testRouter('/mate')
    const { rerender } = render(<MateSummaryNoteDialog open conversationId="c1" onOpenChange={vi.fn()} onSaved={vi.fn()} />, { wrapper })
    expect(router.hasGuards()).toBe(false)
    await screen.findByLabelText('Title')
    expect(router.hasGuards()).toBe(true)
    rerender(<MateSummaryNoteDialog open={false} conversationId="c1" onOpenChange={vi.fn()} onSaved={vi.fn()} />)
    expect(router.hasGuards()).toBe(false)
  })
})
