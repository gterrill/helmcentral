import { useEffect, useId, useRef, useState } from 'react'

import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { errorMessage } from '@/lib/errors'
import { isSubmitEnter } from '@/lib/keyboard'

// One name or title to change, in a dialog: the Documents list's Rename and the
// manual tree's Rename share it. The dialog owns the typed value, the busy flag
// and the server's refusal; the caller owns which thing is being renamed and
// what saving does. A save that throws leaves the dialog open with the
// server's own message (AGENTS.md fallback policy).

export interface RenameDialogProps {
  open: boolean
  /** What the field is called: "Title" or "Folder name". */
  label: string
  /** The current name. Starts the field each time the dialog opens, and is quoted in its heading. */
  initialValue: string
  /** Writes the new name, already trimmed. Throws the server's message on failure. */
  onSubmit: (value: string) => Promise<void>
  onClose: () => void
}

export function RenameDialog({ open, label, initialValue, onSubmit, onClose }: RenameDialogProps) {
  const inputId = useId()
  const [value, setValue] = useState(initialValue)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  // Each opening starts from the current name, with no old error and no save
  // still marked as running.
  const [wasOpen, setWasOpen] = useState(open)
  if (open !== wasOpen) {
    setWasOpen(open)
    if (open) {
      setValue(initialValue)
      setError(null)
      setBusy(false)
    }
  }

  // Counts the openings and closings, so an answer that comes back after the
  // dialog was closed, or opened again for another thing, can tell it is late.
  const opening = useRef(0)
  useEffect(() => { opening.current += 1 }, [open])

  const submit = async () => {
    const trimmed = value.trim()
    if (trimmed === '' || busy) return
    if (trimmed === initialValue) {
      onClose()
      return
    }
    const startedIn = opening.current
    setBusy(true)
    setError(null)
    try {
      await onSubmit(trimmed)
      if (opening.current === startedIn) onClose()
    } catch (err) {
      if (opening.current === startedIn) setError(errorMessage(err))
    } finally {
      if (opening.current === startedIn) setBusy(false)
    }
  }

  // The save is still running: the dialog stays until it answers.
  const close = () => { if (!busy) onClose() }

  return (
    <Dialog open={open} onOpenChange={(next) => { if (!next) close() }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Rename "{initialValue}"</DialogTitle>
        </DialogHeader>
        <Label htmlFor={inputId}>{label}</Label>
        <Input
          id={inputId}
          value={value}
          onChange={(e) => setValue(e.target.value)}
          onKeyDown={(e) => { if (isSubmitEnter(e)) void submit() }}
          autoFocus
        />
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
        <DialogFooter>
          <Button type="button" variant="outline" disabled={busy} onClick={close}>Cancel</Button>
          <Button type="button" disabled={busy || value.trim() === ''} onClick={() => { void submit() }}>
            {busy ? 'Saving…' : 'Save'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
