// Mate reading an Inbox invoice (ADR 0318): the box's answer, and what the Add
// log entry form and the equipment picker make of it. Nothing here saves
// anything: the values are suggestions the operator can change, and an item the
// box matched by serial number still has to be confirmed.

import { formatDayMonthIn } from '@/lib/vessel-time'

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
  /** The invoice's own date, when the work date the box read from its header took its place; blank otherwise. */
  invoice_date_replaced: string
  /** The one item whose serial number the box found on the invoice. */
  equipment_match: { id: string; name: string } | null
  several_jobs: boolean
  not_read: InvoiceNotRead[]
  /** Set when Mate read the invoice and found nothing to fill in. */
  message?: string
}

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

export const READING_LINE = 'Mate is reading the invoice…'

/** The form values an answer gives, as the form holds them. */
export function invoiceValues(read: InvoiceRead): Partial<Record<SuggestField, string>> {
  const f = read.fields
  const values: Partial<Record<SuggestField, string>> = {}
  if (f.performed_at) values.performedAt = f.performed_at
  if (f.who) values.who = f.who
  if (typeof f.cost === 'number') values.cost = String(f.cost)
  if (f.currency) values.currency = f.currency
  if (f.description) values.description = f.description
  return values
}

/** "8 Oct 2026" from YYYY-MM-DD; read as UTC so no zone shifts the day. */
const dayWords = (ymd: string) => formatDayMonthIn(`${ymd}T00:00:00Z`, 'UTC', { year: true })

/** The line beside each field the invoice filled; the date also says how the invoice printed it. */
export function invoiceFieldNotes(read: InvoiceRead): Partial<Record<SuggestField, string>> {
  const notes: Partial<Record<SuggestField, string>> = {}
  for (const field of SUGGEST_FIELDS) notes[field] = 'From the invoice'
  if (read.invoice_date_replaced && read.fields.performed_at) {
    notes.performedAt = `Work date ${dayWords(read.fields.performed_at)}, from the invoice's header. The invoice is dated ${dayWords(read.invoice_date_replaced)}.`
  } else if (read.date_as_printed) {
    notes.performedAt = `From the invoice. Printed ${read.date_as_printed}${read.date_basis === 'invoice' ? ' (the invoice date)' : ''}`
  }
  return notes
}

/** The box's name for each form field, as it keys `missing`. */
const SERVER_FIELD: Record<SuggestField, string> = {
  performedAt: 'performed_at',
  who: 'who',
  cost: 'cost',
  currency: 'currency',
  description: 'description',
}

/** "The cost: no total on the page." The box's reasons often name the field already; then it is not named twice. */
function reasonSentence(field: SuggestField, why: string): string {
  const word = SUGGEST_FIELD_WORDS[field]
  const reason = why.replace(/[.\s]+$/, '') // the sentence ends in one full stop, whether or not the box wrote one
  const text = reason.charAt(0).toUpperCase() + reason.slice(1)
  return `${reason.toLowerCase().includes(word.replace(/^the /, '')) ? text : `${word.charAt(0).toUpperCase()}${word.slice(1)}: ${reason}`}.`
}

/** "a, b and c" (no comma before the and, as written here); disjunction gives "a, b or c". */
function fieldWords(fields: readonly SuggestField[], type: 'conjunction' | 'disjunction' = 'conjunction'): string {
  return new Intl.ListFormat('en-AU', { style: 'long', type }).format(fields.map((f) => SUGGEST_FIELD_WORDS[f]))
}

/** The lines under the form once an answer is in: what was filled and kept, what was missing, then the files not read and the box's own notes. */
export function invoiceStatusLines(read: InvoiceRead, { filled, kept }: { filled: readonly SuggestField[]; kept: readonly SuggestField[] }): string[] {
  const values = invoiceValues(read)
  const lines: string[] = []
  if (filled.length > 0) lines.push(`Mate filled in ${fieldWords(filled)} from the invoice.`)
  if (kept.length > 0) lines.push(`You had already filled in ${fieldWords(kept)}, so ${kept.length === 1 ? 'it' : 'they'} stayed.`)
  const found = SUGGEST_FIELDS.filter((f) => values[f] !== undefined)
  const notFound = SUGGEST_FIELDS.filter((f) => values[f] === undefined)
  // A field the box dropped says why; one it never had a reason for is just not found.
  const reasons = notFound.flatMap((f) => {
    const why = read.missing[SERVER_FIELD[f]]
    return why ? [reasonSentence(f, why)] : []
  })
  const unexplained = notFound.filter((f) => !read.missing[SERVER_FIELD[f]])
  if (found.length > 0 && unexplained.length > 0) lines.push(`It didn't find ${fieldWords(unexplained, 'disjunction')}.`)
  if (found.length > 0) lines.push(...reasons)

  const notes = read.not_read.map((n) => n.reason)
  if (found.length === 0) {
    notes.unshift(...(read.message ? [read.message] : []), ...reasons)
  } else if (read.several_jobs) {
    notes.push('The invoice lists several jobs, so the cost is for the whole invoice.')
  }
  return [lines.join(' '), ...notes].filter((l) => l !== '')
}

/** The line under the equipment search when the invoice carries an item's serial number. */
export function invoiceMatchLine(name: string): string {
  return `The serial number on the invoice matches “${name}”.`
}

/** The line under the equipment search once the invoice has named something. */
export function invoiceSeedLine(hint: string): string {
  return `Mate read “${hint}” on the invoice. Pick the item it belongs to.`
}
