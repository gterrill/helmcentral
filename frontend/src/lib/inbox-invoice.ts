// Mate reading an Inbox invoice (ADR 0318): the box's answer, and what the Add
// log entry form and the equipment picker make of it. Nothing here chooses an
// equipment item or saves anything; Mate's values are suggestions the operator
// can change.

/** A file the box did not send to Mate, with the reason in words for the operator. */
export interface InvoiceNotRead {
  id: string
  name: string
  reason: string
}

/** POST /api/inbox/read-invoice: only the fields that held up are present. */
export interface InvoiceRead {
  fields: { performed_at?: string; who?: string; cost?: number; currency?: string; description?: string }
  /** Why a field is missing, by field name. */
  missing: Record<string, string>
  /** The equipment name, make or model as the invoice prints it; blank when none. */
  equipment_hint: string
  date_as_printed: string
  /** Whether performed_at is the day the work was done or the invoice's own date. */
  date_basis: 'work' | 'invoice' | ''
  several_jobs: boolean
  not_read: InvoiceNotRead[]
  /** Set when Mate read the invoice and found nothing to fill in. */
  message?: string
}

/** Where a read stands, as the Inbox holds it between the tap on Log a service and the end of the form. */
export type InvoiceReadState =
  | { state: 'reading' }
  | { state: 'done'; answer: InvoiceRead }
  | { state: 'failed'; message: string }

/** The form fields Mate can fill, in the order the form shows them. */
export type SuggestField = 'performedAt' | 'who' | 'cost' | 'currency' | 'description'

export const SUGGEST_FIELDS: readonly SuggestField[] = ['performedAt', 'who', 'cost', 'currency', 'description']

/** How a field is named in a sentence. */
export const SUGGEST_FIELD_WORDS: Record<SuggestField, string> = {
  performedAt: 'the date',
  who: 'who',
  cost: 'the cost',
  currency: 'the currency',
  description: 'the description',
}

export type LogSuggestionValues = Partial<Record<SuggestField, string>>

/** What the log entry form is told about a read; it fills only blank fields the operator has not touched. */
export type LogSuggestion =
  | { state: 'reading' }
  | {
      state: 'done'
      values: LogSuggestionValues
      /** The date as the invoice prints it, with what it is the date of: "Printed 03/04/26". */
      printedDate?: string
      /** Lines the form shows beside what it filled: files not read, several jobs. */
      notes: string[]
    }
  | { state: 'failed'; message: string }

const NOTHING_FOUND = 'Mate found nothing to fill in.'

export function logSuggestionFrom(read: InvoiceRead): LogSuggestion {
  const f = read.fields
  const values: LogSuggestionValues = {}
  if (f.performed_at) values.performedAt = f.performed_at
  if (f.who) values.who = f.who
  if (typeof f.cost === 'number') values.cost = String(f.cost)
  if (f.currency) values.currency = f.currency
  if (f.description) values.description = f.description

  const notes = read.not_read.map((n) => n.reason)
  if (Object.keys(values).length === 0) {
    if (read.message || notes.length === 0) notes.unshift(read.message ?? NOTHING_FOUND)
  } else if (read.several_jobs) {
    notes.push('The invoice lists several jobs, so the cost is for the whole invoice.')
  }

  let printedDate: string | undefined
  if (values.performedAt && read.date_as_printed) {
    printedDate = `Printed ${read.date_as_printed}${read.date_basis === 'invoice' ? ' (the invoice date)' : ''}`
  }
  return { state: 'done', values, printedDate, notes }
}

/** What the equipment picker is told about a read: the printed name to search for. */
export type SearchHint =
  | { state: 'reading' }
  | { state: 'done'; text: string }
  | { state: 'failed'; message: string }

export function searchHintFrom(read: InvoiceReadState): SearchHint {
  return read.state === 'done' ? { state: 'done', text: read.answer.equipment_hint } : read
}

/** "a", "a and b", "a, b and c"; with or: "a, b or c". */
export function joinWords(words: readonly string[], joiner: 'and' | 'or' = 'and'): string {
  if (words.length <= 1) return words.join('')
  return `${words.slice(0, -1).join(', ')} ${joiner} ${words[words.length - 1]}`
}
