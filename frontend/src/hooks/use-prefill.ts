import { useEffect, useState, type Dispatch, type ReactNode, type SetStateAction } from 'react'

// Values a caller worked out for a form that is already open (they may arrive
// after it opened). They go only into fields that are blank and that the
// operator has not touched, and never count as the operator's own edits.

/** What a prefill did to the form: the fields it filled and those the operator already had. */
export interface PrefillResult<F extends string> {
  filled: readonly F[]
  kept: readonly F[]
}

export interface Prefill<F extends string> {
  state: 'reading' | 'done' | 'failed'
  /** Used once the state is 'done'. */
  values?: Partial<Record<F, string>>
  /** A line beside a field this prefill filled, until the operator edits that field. */
  fieldNote?: Partial<Record<F, string>>
  /** A line for the form; once 'done' it may be worked out from what was filled and kept. */
  status?: ReactNode | ((result: PrefillResult<F>) => ReactNode)
}

/** How one form field is tested for blank and set. */
export interface PrefillFieldRule<T> {
  blank: (form: T) => boolean
  set: (form: T, value: string) => T
}

interface Applied<F extends string> extends PrefillResult<F> {
  prefill: Prefill<F>
}

interface UsePrefillOptions<T, F extends string> {
  prefill: Prefill<F> | undefined
  /** Whether the form is open. */
  active: boolean
  form: T
  setForm: Dispatch<SetStateAction<T>>
  /** Keep this object the same between renders; its key order is the order fields are filled in. */
  fields: Record<F, PrefillFieldRule<T>>
}

export function usePrefill<T, F extends string>({ prefill, active, form, setForm, fields }: UsePrefillOptions<T, F>) {
  // Fields the operator has edited, even if they have since emptied them.
  const [touched, setTouched] = useState<ReadonlySet<F>>(new Set())
  const [applied, setApplied] = useState<Applied<F> | null>(null)

  // Fills once per prefill object, as soon as it is done and the form is open.
  useEffect(() => {
    if (!active || prefill?.state !== 'done' || applied?.prefill === prefill) return
    const values: Partial<Record<F, string>> = prefill.values ?? {}
    let next = form
    const filled: F[] = []
    const kept: F[] = []
    for (const field of Object.keys(fields) as F[]) {
      const value = values[field]
      if (value === undefined) continue
      if (!fields[field].blank(form) || touched.has(field)) {
        kept.push(field)
      } else {
        next = fields[field].set(next, value)
        filled.push(field)
      }
    }
    if (filled.length > 0) setForm(next)
    setApplied({ prefill, filled, kept })
  }, [active, prefill, applied, form, touched, fields, setForm])

  // What was filled stays shown after the prefill goes (the caller stops offering it), until the form reopens.
  const shown = applied?.prefill.status ?? prefill?.status
  const status = typeof shown === 'function' ? (applied ? shown(applied) : null) : shown

  return {
    /** The operator edited this field: it is theirs from now on. */
    touch: (field: F) => setTouched((prev) => (prev.has(field) ? prev : new Set(prev).add(field))),
    /** The form was reopened: forget what was touched and filled. */
    reset: () => {
      setTouched((prev) => (prev.size === 0 ? prev : new Set()))
      setApplied(null)
    },
    /** The line beside a field this prefill filled and the operator has not edited since. */
    noteFor: (field: F): string | undefined =>
      applied !== null && applied.filled.includes(field) && !touched.has(field) ? applied.prefill.fieldNote?.[field] : undefined,
    status,
  }
}
