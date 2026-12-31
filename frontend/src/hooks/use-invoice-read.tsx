import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'

import type { Prefill } from '@/hooks/use-prefill'
import { ApiError } from '@/lib/api-query'
import { inboxApi, type InboxItem } from '@/lib/inbox-api'
import {
  invoiceFieldNotes,
  invoiceMatchLine,
  invoiceSeedLine,
  invoiceStatusLines,
  invoiceValues,
  READING_LINE,
  type InvoiceRead,
  type SuggestField,
} from '@/lib/inbox-invoice'

// Mate reading the invoice for the service being logged (ADR 0318). A read
// starts when Log a service is tapped, so the picker can show what the invoice
// names, and ends when the picker and the form are both gone. Its answer only
// suggests: the picker's search text and the form's blank fields.

/** The most files one read takes; the box refuses more (inboxInvoiceMaxFiles in backend/inbox_invoice.go). */
const MAX_INVOICE_FILES = 5

const NOT_ASKED = "Helmcentral couldn't ask Mate to read the invoice, so it wasn't read."

/** What the picker and the form are each told about the read, worked out when the answer arrives. */
interface Held {
  prefill: Prefill<SuggestField>
  seedQuery?: string
  /** The item the box matched by serial number, picked while its name is the search. */
  seedId?: string
  pickerStatus: ReactNode | ((seeded: boolean) => ReactNode)
}

// A line said twice (two files with one name) is shown once, which also keeps each key its own.
const lines = (texts: readonly string[]) => <>{[...new Set(texts)].map((t) => <p key={t}>{t}</p>)}</>
const pickerLine = (text: string) => <p role="status" className="text-xs text-muted-foreground">{text}</p>

const reading = (): Held => ({
  prefill: { state: 'reading', status: lines([READING_LINE]) },
  pickerStatus: pickerLine(READING_LINE),
})

const failed = (message: string): Held => ({
  prefill: { state: 'failed', status: lines([message]) },
  pickerStatus: pickerLine(message),
})

const done = (answer: InvoiceRead): Held => ({
  prefill: {
    state: 'done',
    values: invoiceValues(answer),
    fieldNote: invoiceFieldNotes(answer),
    status: (result) => lines(invoiceStatusLines(answer, result)),
  },
  seedQuery: answer.equipment_match?.name ?? answer.equipment_hint,
  seedId: answer.equipment_match?.id,
  pickerStatus: (seeded) => (seeded ? (
    <p className="text-xs text-muted-foreground">
      {answer.equipment_match ? invoiceMatchLine(answer.equipment_match.name) : invoiceSeedLine(answer.equipment_hint)}
    </p>
  ) : null),
})

interface UseInvoiceReadOptions {
  /** Mate is on, or its settings could not be read (the box then says which). Off: nothing is asked. */
  enabled: boolean
  /** The picker or the form is open; the read is stopped as soon as neither is. */
  active: boolean
}

export function useInvoiceRead({ enabled, active }: UseInvoiceReadOptions) {
  const [held, setHeld] = useState<Held | null>(null)
  // The request's abort: a read that was stopped, or replaced by a newer one, is not heard.
  const abort = useRef<AbortController | null>(null)

  const stop = useCallback(() => {
    abort.current?.abort()
    abort.current = null
    setHeld(null)
  }, [])

  useEffect(() => {
    if (!active) stop()
  }, [active, stop])
  useEffect(() => () => abort.current?.abort(), [])

  const start = (files: readonly InboxItem[]) => {
    stop()
    if (!enabled || files.length === 0) return
    const ctrl = new AbortController()
    abort.current = ctrl
    setHeld(reading())
    // PDFs first: they are the only files the box reads.
    const ordered = [...files.filter((i) => i.mime === 'application/pdf'), ...files.filter((i) => i.mime !== 'application/pdf')]
    const ids = ordered.slice(0, MAX_INVOICE_FILES).map((i) => i.id)
    inboxApi.readInvoice(ids, ctrl.signal).then(
      (answer) => { if (abort.current === ctrl) setHeld(done(answer)) },
      (err: unknown) => {
        if (abort.current !== ctrl) return // stopped: nobody is waiting for the answer
        setHeld(failed(err instanceof ApiError ? err.message : NOT_ASKED))
      },
    )
  }

  return {
    /** For the log entry form. */
    prefill: held?.prefill,
    /** For the equipment picker. */
    seedQuery: held?.seedQuery,
    seedId: held?.seedId,
    pickerStatus: held?.pickerStatus,
    start,
    stop,
  }
}
