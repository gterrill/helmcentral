import { useId } from 'react'

import { NoteEditorBody } from '@/components/note-editor'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NOTE_NEEDS_TITLE, type NoteDraft } from '@/hooks/use-note-draft'

// ADR 0315: what a note's Edit mode shows - a Title field above the editor
// body. The draft (title, dirty, save) belongs to the screen that holds this,
// which draws its own Save and Discard at the top.

interface NoteDraftEditorProps {
  draft: NoteDraft
  /** The note's saved body, read once when the editor mounts. */
  body: string
  /** Shown in the empty Title field, for a note that has no title of its own. */
  titlePlaceholder?: string
}

export function NoteDraftEditor({ draft, body, titlePlaceholder }: NoteDraftEditorProps) {
  const titleId = useId()
  const messageId = `${titleId}-message`

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3">
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={titleId}>Title</Label>
        <Input
          id={titleId}
          value={draft.title}
          placeholder={titlePlaceholder}
          onChange={(event) => draft.setTitle(event.target.value)}
          aria-invalid={draft.titleMissing}
          aria-describedby={draft.titleMissing ? messageId : undefined}
        />
        {draft.titleMissing && (
          <p id={messageId} className="text-xs text-destructive">{NOTE_NEEDS_TITLE}</p>
        )}
      </div>
      <NoteEditorBody ref={draft.bodyRef} value={body} onChange={draft.markBodyEdited} />
    </div>
  )
}
