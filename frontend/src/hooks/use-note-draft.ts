import { useCallback, useEffect, useRef, useState } from 'react'

import type { NoteEditorHandle } from '@/components/note-editor'
import { useNavigationGuard } from '@/hooks/use-navigation-guard'
import { errorMessage } from '@/lib/errors'
import type { AppLocation } from '@/lib/app-location'

// ADR 0315: the draft of one note being edited - its title and its body - for
// the two screens that edit a note (the manual's reading pane and the document
// viewer). Both save from the top of the screen, so the draft lives in the
// screen that holds the editor, not inside the editor: the screen reads
// `editing`, `dirty`, `saving` and `error` for its own controls and calls
// `start`, `save` and `discard` from them.
//
// Dirty comes from operator edits only (ADR 0117): the editor body reports an
// edit through `markBodyEdited`, and the title counts once it differs from the
// title the draft started with. Opening a note never makes it dirty and
// nothing is saved on its own.
//
// While the draft is dirty it holds the app's navigation (the unsaved-changes
// prompt: Save and continue, Discard, Cancel). The one move it lets through is
// one that stays on this note's own screen.

export const NOTE_NEEDS_TITLE = 'The note needs a title.'

/** What a save writes: only the parts the operator changed. */
export interface NoteDraftSave {
  title?: string
  body?: string
}

export interface UseNoteDraftOptions {
  /** The open note's id. Edit mode ends when it changes, since a draft belongs to the note it started on. */
  resetKey: string | null | undefined
  /** Writes the draft. Throws the server's own message on failure. */
  onSave: (draft: NoteDraftSave) => Promise<void>
}

// The same Documents listing with the same folder and section open: the viewer
// opening or closing, or the listing correcting its own address, leaves the
// note where it is. Anything else is a move away from it.
function staysOnNote(from: AppLocation, to: AppLocation): boolean {
  return (
    from.panel === 'documents' && to.panel === 'documents'
    && from.route.view === 'browse' && to.route.view === 'browse'
    && from.route.folderId === to.route.folderId
    && from.route.sectionId === to.route.sectionId
  )
}

export function useNoteDraft({ resetKey, onSave }: UseNoteDraftOptions) {
  const bodyRef = useRef<NoteEditorHandle>(null)
  const [editing, setEditing] = useState(false)
  const [title, setTitle] = useState('')
  const [baseTitle, setBaseTitle] = useState('')
  const [bodyEdited, setBodyEdited] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  // Which note is open right now, readable from a save that finishes later.
  const openKeyRef = useRef(resetKey)
  useEffect(() => { openKeyRef.current = resetKey }, [resetKey])

  const [seenKey, setSeenKey] = useState(resetKey)
  if (seenKey !== resetKey) {
    setSeenKey(resetKey)
    setEditing(false)
    // A save still running belongs to the note that was open; this one starts
    // without its busy flag or its error.
    setSaving(false)
    setError(null)
  }

  const dirty = editing && (bodyEdited || title.trim() !== baseTitle.trim())

  /** Enters edit mode with a fresh draft from the saved title. */
  const start = useCallback((savedTitle: string) => {
    setTitle(savedTitle)
    setBaseTitle(savedTitle)
    setBodyEdited(false)
    setError(null)
    setEditing(true)
  }, [])

  /** Leaves edit mode; the editor unmounts, so the next start reads the saved text again. */
  const stop = useCallback(() => setEditing(false), [])

  const markBodyEdited = useCallback(() => setBodyEdited(true), [])

  const titleMissing = title.trim() === ''

  // Writes the draft and throws when it could not, so a caller that has to know
  // (Save and continue) keeps its move held. The draft's own error line is set
  // on the way out.
  const write = useCallback(async () => {
    const trimmed = title.trim()
    if (trimmed === '') throw new Error(NOTE_NEEDS_TITLE)
    const patch: NoteDraftSave = {}
    if (trimmed !== baseTitle.trim()) patch.title = trimmed
    if (bodyEdited) {
      const body = bodyRef.current?.getMarkdown()
      if (body === undefined) {
        // Sending an empty body because the editor has not finished loading
        // would wipe the note.
        const message = 'The editor is still loading. Try again in a moment.'
        setError(message)
        throw new Error(message)
      }
      patch.body = body
    }
    const startedOn = openKeyRef.current
    setSaving(true)
    setError(null)
    try {
      await onSave(patch)
      if (openKeyRef.current === startedOn) setEditing(false)
    } catch (err) {
      // AGENTS.md fallback policy: the server's own message, and the draft
      // stays dirty - a failed save must not look like a saved one.
      if (openKeyRef.current === startedOn) setError(errorMessage(err))
      throw err
    } finally {
      if (openKeyRef.current === startedOn) setSaving(false)
    }
  }, [title, baseTitle, bodyEdited, onSave])

  const save = useCallback(async () => {
    if (titleMissing) return
    try {
      await write()
    } catch {
      // Already on the draft's error line.
    }
  }, [titleMissing, write])

  useNavigationGuard(dirty
    ? {
        owner: 'note-editor',
        label: 'Documents',
        blocks: (from, to) => (staysOnNote(from, to) ? null : { kind: 'dirty' }),
        save: write,
      }
    : null)

  return {
    bodyRef,
    editing,
    title,
    setTitle,
    titleMissing,
    markBodyEdited,
    dirty,
    saving,
    error,
    start,
    stop,
    save,
    discard: stop,
  }
}

export type NoteDraft = ReturnType<typeof useNoteDraft>
