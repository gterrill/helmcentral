import { forwardRef, useImperativeHandle, useState } from 'react'

// A stand-in for the lazy Plate editor body (note-editor.tsx), for tests that
// are about what a screen does around the editor: a textarea that holds the
// markdown, reports an edit through onChange the way the real body does (never
// on mount), and answers getMarkdown() with what it holds. The real editor's
// own coverage is note-editor.test.tsx.
//
// Used from a vi.mock factory:
//   vi.mock('@/components/note-editor', () => import('./helpers/fake-note-editor'))

export const NoteEditorBody = forwardRef<
  { getMarkdown: () => string; insertDictation: () => void; focus: () => void },
  { value: string; onChange?: () => void; onMarkdownChange?: (markdown: string) => void }
>(function NoteEditorBody({ value, onChange, onMarkdownChange }, ref) {
  const [text, setText] = useState(value)
  useImperativeHandle(ref, () => ({ getMarkdown: () => text, insertDictation: () => {}, focus: () => {} }), [text])
  return (
    <textarea
      aria-label="Note body"
      value={text}
      onChange={(event) => {
        setText(event.target.value)
        onChange?.()
        onMarkdownChange?.(event.target.value)
      }}
    />
  )
})

export const prefetchNoteEditor = () => {}
