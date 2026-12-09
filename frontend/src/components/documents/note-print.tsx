import { FileDown } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { createPortal, flushSync } from 'react-dom'

import { loadNoteMarkdown } from '@/components/note-markdown'
import { Button } from '@/components/ui/button'
import { errorMessage } from '@/lib/errors'

// ADR 0315: Export PDF is the browser's own print sheet. Pressing the button
// loads the Markdown renderer, mounts a print-only copy of the note on <body>
// (the .note-print-root rules in index.css hide the rest of the app, the way
// inventory labels do), waits for its pictures, and calls window.print(). The
// operator picks Save as PDF or a printer there.

const PRINT_READY_TIMEOUT_MS = 15_000
const NOT_READY = 'The note could not be laid out for printing. Try again in a moment.'

type NoteMarkdownImpl = Awaited<ReturnType<typeof loadNoteMarkdown>>['default']

// Resolves once every picture under root has loaded, or rejects with the
// signal's reason. A picture that fails to load is the note's own broken
// picture; it prints as its alt text rather than holding the print sheet back.
function pictureSettled(root: HTMLElement, signal: AbortSignal): Promise<void> {
  const loading = Array.from(root.querySelectorAll('img')).filter((img) => !img.complete)
  if (loading.length === 0) return Promise.resolve()
  return new Promise<void>((resolve, reject) => {
    let remaining = loading.length
    const settle = () => { if (--remaining === 0) resolve() }
    // The signal also removes these listeners when the job is aborted.
    for (const img of loading) {
      img.addEventListener('load', settle, { once: true, signal })
      img.addEventListener('error', settle, { once: true, signal })
    }
    signal.addEventListener('abort', () => reject(signal.reason), { once: true })
  })
}

const NO_NAVIGATION = () => {}

interface NotePrintButtonProps {
  title: string
  /** The note's Markdown as loaded in this view; null until it has loaded. */
  body: string | null
}

// preparing: the print root is being laid out and its pictures loaded.
// printed: window.print() has returned. The button is usable again, while the
// print root and the page title stay until afterprint, the next export or the
// button going away, since a browser may show its print sheet after print()
// returns and some never fire afterprint at all.
type Phase = 'idle' | 'preparing' | 'printed'

export function NotePrintButton({ title, body }: NotePrintButtonProps) {
  const [phase, setPhase] = useState<Phase>('idle')
  const [Markdown, setMarkdown] = useState<NoteMarkdownImpl | null>(null)
  const [error, setError] = useState<string | null>(null)
  const rootRef = useRef<HTMLDivElement>(null)
  // The job reads the page title it should print under without restarting
  // when the caller's props change.
  const titleRef = useRef(title)
  useEffect(() => { titleRef.current = title })

  // The page title as it was before an export changed it; null when it is not
  // changed now.
  const savedTitle = useRef<string | null>(null)
  const restoreTitle = useCallback(() => {
    if (savedTitle.current === null) return
    document.title = savedTitle.current
    savedTitle.current = null
  }, [])
  // Some browsers fire afterprint before window.print() returns.
  const inPrint = useRef(false)
  const firedInPrint = useRef(false)

  useEffect(() => {
    const onAfterPrint = () => {
      if (inPrint.current) {
        firedInPrint.current = true
        return
      }
      setPhase((current) => (current === 'printed' ? 'idle' : current))
    }
    window.addEventListener('afterprint', onAfterPrint)
    return () => window.removeEventListener('afterprint', onAfterPrint)
  }, [])

  // Leaving the printed phase - afterprint, the next export, unmount - puts the
  // page title back.
  useEffect(() => {
    if (phase !== 'printed') return
    return restoreTitle
  }, [phase, restoreTitle])

  useEffect(() => {
    if (phase !== 'preparing') return
    let cancelled = false
    const job = new AbortController()
    // One deadline for the whole job: the renderer and the pictures.
    const deadline = setTimeout(() => job.abort(new Error(NOT_READY)), PRINT_READY_TIMEOUT_MS)

    void (async () => {
      try {
        const loaded = await loadNoteMarkdown()
        if (job.signal.aborted) throw job.signal.reason
        // Commit the print root now, so its pictures are on the page to count.
        flushSync(() => setMarkdown(() => loaded.default))
        if (!rootRef.current) throw new Error(NOT_READY)
        await pictureSettled(rootRef.current, job.signal)
        if (cancelled) return
        clearTimeout(deadline)
        // Save as PDF suggests the page title as the file name.
        savedTitle.current = document.title
        document.title = titleRef.current
        firedInPrint.current = false
        inPrint.current = true
        try {
          window.print()
        } finally {
          inPrint.current = false
        }
        if (firedInPrint.current) {
          restoreTitle()
          setPhase('idle')
        } else {
          setPhase('printed')
        }
      } catch (err) {
        restoreTitle()
        if (cancelled) return
        setError(errorMessage(err))
        setPhase('idle')
      }
    })()

    return () => {
      cancelled = true
      clearTimeout(deadline)
      job.abort()
    }
  }, [phase, restoreTitle])

  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={body === null || phase === 'preparing'}
        onClick={() => {
          setError(null)
          setPhase('preparing')
        }}
      >
        <FileDown className="h-4 w-4" data-icon="inline-start" aria-hidden="true" />
        Export PDF
      </Button>
      {error && <p role="alert" className="text-xs text-destructive">{error}</p>}
      {phase !== 'idle' && Markdown && body !== null && createPortal(
        <div ref={rootRef} className="note-print-root" data-print-root>
          <h1>{title}</h1>
          <Markdown content={body} onNavigate={NO_NAVIGATION} />
        </div>,
        document.body,
      )}
    </>
  )
}
