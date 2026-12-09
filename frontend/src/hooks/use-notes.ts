import { useCallback } from 'react'
import { apiRequest, useApiQuery } from '@/lib/api-query'
import type { ChecklistItem, ChecklistRun } from './use-checklist-run'
import { invalidateDocumentLists, type DocumentTag } from './use-documents'
import { invalidateManualTrees } from './use-manuals'

// Plan "Notes and the Boat's Manual" §7 / ADR 0116-a: the Notes inbox's data
// layer. Deliberately small next to use-documents.ts - Phase 2 needs list,
// get-one, create and patch, nothing else (no folder browsing, no search,
// no tag/embeddings plumbing; those either don't apply to the inbox view or
// are already served by the Documents panel's own search reaching kind='note'
// rows for free). Reads go through useApiQuery and writes through apiRequest
// (ADR 0173), which throws the server's own message (AGENTS.md fallback
// policy).

export type NoteType = 'contact' | 'quirk' | 'spec' | 'procedure' | 'recipe' | 'note'

// A note IS a documents row (kind='note') - see notes_handlers.go's
// toDocumentJSON, which this mirrors field-for-field, including the five
// notes-only columns (Kind/NoteType/NoteTypeSource/Pinned/SortIndex) that
// use-documents.ts's own DocumentRecord doesn't carry yet because the
// Documents panel has no use for them. DocumentTag is imported rather than
// redeclared - a note's tags are the exact same operator/suggested shape
// every other document's are.
export interface NoteRecord {
  id: string
  sha256: string
  folder_id: string | null
  filename: string
  title: string
  notes: string
  mime: string
  size_bytes: number
  page_count: number
  summary: string
  status: 'pending' | 'indexed' | 'failed'
  stage: string
  indexed_with: string
  error: string
  index_model: string
  index_cost_usd: number
  tags: DocumentTag[]
  created_at: string
  updated_at: string
  indexed_at: string | null
  kind: string
  note_type: string
  note_type_source: string
  pinned: boolean
  sort_index: number
}

// GET /api/notes/:id and every write below return this same general shape
// (notes_handlers.go's own comment: "one call serving both an editor and a
// reader") - the note's metadata plus its body, read fresh off disk.
// checklist/active_run (Phase 4, plan §4/ADR 0118) are GET /api/notes/:id's
// own addition only - createNoteHandler/patchNoteHandler still answer
// {document, body} alone, so both are typed optional here rather than
// promising every caller a field only the read path actually sends.
// checklist is [] on GET for a note with no checkbox items; active_run is
// null until the operator starts one - "you haven't started one yet" is a
// normal state, not an error, the same footing every other "nothing yet"
// response in this codebase gets.
export interface NoteDetail {
  document: NoteRecord
  body: string
  checklist?: ChecklistItem[]
  active_run?: ChecklistRun | null
}

export interface CreateNoteInput {
  /** The only required field (plan R1: capture demands nothing else). */
  body: string
  title?: string
  folder_id?: string | null
  tags?: string[]
  type?: NoteType
}

// Presence-aware, same idiom as patchDocumentHandler / DocumentPatch
// (use-documents.ts): a field left out of the object is left untouched by
// the server, not cleared. `folder_id: null` clears it to the root -
// distinct from leaving it out entirely - matching patchNoteHandler's own
// "null clears it to root" comment.
export interface NotePatch {
  title?: string
  tags?: string[]
  folder_id?: string | null
  type?: NoteType
  body?: string
  /** Plan §8 (Mate): the operator-facing way to pin/unpin a note for Mate's
   * pinned-notes prompt. Doesn't touch the note's rendered frontmatter -
   * patchNoteHandler applies it as a metadata-only write. */
  pinned?: boolean
}

export interface UseNotesOptions {
  /** Scopes the list to unfiled notes only (?filed=0) - the inbox's own
   * view (plan §4). False/omitted lists every note regardless of filing
   * state, for a future filed-notes view this phase doesn't build. */
  unfiledOnly?: boolean
  type?: string | null
  tag?: string | null
  /** False fetches nothing: a caller that only sometimes shows the list. */
  enabled?: boolean
}

const NOTES = '/api/notes'
const NO_NOTES: NoteRecord[] = []

export function useNotes(options: UseNotesOptions = {}) {
  const { unfiledOnly = false, type = null, tag = null, enabled = true } = options

  const params = new URLSearchParams()
  if (unfiledOnly) params.set('filed', '0')
  if (type) params.set('type', type)
  if (tag) params.set('tag', tag)
  const qs = params.toString()

  const { data, error, isLoading, refetch } = useApiQuery<NoteRecord[]>({
    queryKey: [NOTES, { unfiledOnly, type, tag }],
    path: `${NOTES}${qs ? `?${qs}` : ''}`,
    enabled,
    select: (raw: { notes?: NoteRecord[] }) => raw.notes ?? [],
  })

  // Resolves once the fresh list has landed. refetch starts a new read, so one
  // already in flight from before the write is superseded, not awaited.
  const reload = useCallback(async () => {
    await refetch()
  }, [refetch])

  // Fetches one note directly by id, bypassing whatever the list currently
  // holds - the reader (notes-panel.tsx) needs this for a note reached via
  // a hc-note: link or a `/notes?note=` deep link, neither of which is
  // guaranteed to be in the current (possibly filtered) list at all.
  const getNote = useCallback(async (id: string) => {
    return apiRequest<NoteDetail>(`${NOTES}/${encodeURIComponent(id)}`)
  }, [])

  const createNote = useCallback(async (input: CreateNoteInput) => {
    const created = await apiRequest<NoteDetail>(NOTES, { method: 'POST', json: input })
    // A note is a document: a fresh, unfiled note belongs at the top of the
    // inbox immediately, and a filed one shows in its folder's listing.
    invalidateDocumentLists({ counts: true })
    await reload()
    return created
  }, [reload])

  const patchNote = useCallback(async (id: string, patch: NotePatch) => {
    const updated = await apiRequest<NoteDetail>(`${NOTES}/${encodeURIComponent(id)}`, { method: 'PATCH', json: patch })
    // A type override or a file-out both change what the inbox shows, and a
    // file-out moves the note between folders.
    invalidateDocumentLists({ counts: true })
    // A retitled note shows its new name in the manual it is filed in.
    if (patch.title !== undefined) void invalidateManualTrees()
    await reload()
    return updated
  }, [reload])

  return {
    notes: data ?? NO_NOTES,
    loading: isLoading,
    error: error?.message ?? null,
    refresh: refetch,

    getNote,
    createNote,
    patchNote,
  }
}
