import { useEffect, useRef } from 'react'
import { apiBaseUrl } from '@/config/api'
import { useBoatDayKey } from '@/hooks/use-vessel-clock'
import { apiRequest, invalidateQueries, refetchQueryOnce, useApiQuery } from '@/lib/api-query'
import { formatDataAge } from '@/lib/staleness'
import { invalidateJobsAndServices } from '@/hooks/use-open-jobs'

// ADR 0138: the Maintenance section's data layer - service rules and the
// log they're completed into. Reads go through useApiQuery and writes through
// apiRequest (ADR 0173), which throws the server's own message (AGENTS.md
// fallback policy); a per-field validation failure arrives as ApiError with
// fieldErrors, the same {field, message} shape inventory's own writes use.
// The standalone write functions invalidate the lists they change, so a
// mounted list refreshes without the component wiring a callback.

export type MaintenanceStatus = 'overdue' | 'due_soon' | 'ok' | 'never_recorded' | 'interval_not_set' | 'hours_unknown' | 'not_applicable'

/** ADR 0148: a rule is either one of its equipment profile's service jobs
 * ("profile", resolved live, only per-item state stored) or one the operator
 * added for the item by hand ("item"). */
export type MaintenanceRuleSource = 'profile' | 'item'

/** The fields of a profile job an item may override (ADR 0148 section 3). */
export type MaintenanceOverrideField = 'description' | 'interval_hours' | 'interval_months' | 'not_applicable'

/** What "Reset to profile" would restore; null on a hand rule. */
export interface MaintenanceProfileValues {
  description: string
  interval_hours: number | null
  interval_months: number | null
}

export type MaintenanceLogKind = 'maintenance' | 'repair' | 'improvement'

/** maintenanceRuleView, backend/maintenance_handlers.go - a rule's own
 * stored fields plus a status computed fresh on every response. No field is
 * ever omitted server-side (ADR 0115 §7's "the browser binds these through
 * a TypeScript interface that declares every key" reasoning), so every
 * field here is required, never optional, even where blank/null is the
 * common case. */
export interface MaintenanceRule {
  id: string
  equipment_id: string | null
  equipment_name: string
  /** The item's first alias, null when it has none. */
  equipment_alias: string | null
  /** The item's location (zone) name, null when it has none. */
  equipment_location: string | null
  system: string
  description: string
  interval_hours: number | null
  interval_months: number | null
  due_soon_hours: number | null
  due_soon_months: number | null
  fixed_due_date: string
  last_done_at: string
  last_done_hours: number | null
  profile_service_id: string
  procedure_note_id: string
  ack_reason: string
  acknowledged: boolean
  /** null for a profile job nothing has been written to yet (it has no row). */
  created_at: string | null
  updated_at: string | null
  status: MaintenanceStatus
  remaining_hours: number | null
  remaining_days: number | null
  hours_unknown: boolean
  has_hour_meter_path: boolean
  /** RFC3339, set whenever current_hours is - when this reading was last
   * received (2026-09-27 amendment: an hour meter's last value is always
   * current, however old, since it only changes while its engine runs - it
   * never goes "stale" the way an ordinary telemetry path does). Show it as
   * "as of <time>", never as a staleness warning - hoursAsOfLabel below. */
  hours_as_of: string | null
  /** The item's own live GAUGE (raw meter) reading right now, not true
   * hours - what every "Hours" field below prefills itself with, since the
   * operator always works in gauge readings (2026-09-27 amendment); the
   * server adds whichever meter-reset offset applies when it stores
   * whatever is actually submitted. */
  current_hours: number | null
  /** True when current_hours is a gauge figure the operator typed for an item
   * with no hour meter (ADR 0268), not a live reading. hours_read_on is then
   * its date (YYYY-MM-DD) and hours_as_of is null. Always false for an item
   * that has a meter. */
  hours_by_hand: boolean
  hours_read_on: string

  // ADR 0148. description/interval_* above are EFFECTIVE values: the
  // profile's own with this item's overrides applied, for a profile job.
  source: MaintenanceRuleSource
  profile_id: string
  overridden_fields: MaintenanceOverrideField[]
  not_applicable: boolean
  profile_values: MaintenanceProfileValues | null
  first_at_hours: number | null
  supersedes: string[]
  removed_from_profile: boolean
}

/** A profile job is live: its definition belongs to the profile, so the
 * rule's own PUT/DELETE refuse it and only overrides change it. */
export function isProfileJob(rule: Pick<MaintenanceRule, 'source'>): boolean {
  return rule.source === 'profile'
}

/** The body PUT /rules/:id/overrides accepts: any subset. The first four are
 * overrides (null on an interval overrides it to "none"); the last three are
 * plain per-item state (null clears). */
export interface MaintenanceOverridesInput {
  description?: string
  interval_hours?: number | null
  interval_months?: number | null
  not_applicable?: boolean
  due_soon_hours?: number | null
  due_soon_months?: number | null
  fixed_due_date?: string | null
}

/** One item whose profile is missing or invalid: its profile jobs are not
 * shown from any stored copy. */
export interface MaintenanceScheduleError {
  equipment_id: string
  equipment_name: string
  profile_id: string
  error: string
}

export interface MaintenanceProfileChangeEntry {
  service_id: string
  description: string
}

/** GET .../maintenance/profile-change-preview */
export interface MaintenanceProfileChangePreview {
  kept: MaintenanceProfileChangeEntry[]
  leaving: MaintenanceProfileChangeEntry[]
  new: MaintenanceProfileChangeEntry[]
}

/** The body POST/PUT /api/inventory/maintenance/rules(/:id) accept - a
 * rule's CORE fields only. last_done_at/last_done_hours (setMaintenanceRuleLastDone
 * or completeMaintenanceRule), procedure_note_id (setMaintenanceRuleProcedureNote/
 * createMaintenanceProcedureNote) and the acknowledgement
 * (acknowledgeMaintenanceRule) each have their own dedicated write below -
 * see backend/maintenance_store.go's maintenanceRuleInput doc comment for
 * why an ordinary edit must never touch any of those as a side effect. */
export interface MaintenanceRuleInput {
  equipment_id: string | null
  description: string
  interval_hours: number | null
  interval_months: number | null
  due_soon_hours: number | null
  due_soon_months: number | null
  fixed_due_date: string
  profile_service_id: string
}

/** A brand new, unsaved rule draft - every field at its default. */
export const BLANK_RULE_DRAFT: MaintenanceRuleInput = {
  equipment_id: null,
  description: '',
  interval_hours: null,
  interval_months: null,
  due_soon_hours: null,
  due_soon_months: null,
  fixed_due_date: '',
  profile_service_id: '',
}

/** A part used on a log entry. equipment_id is null once the part item
 * itself has been deleted (backend: maintenance_log_parts.equipment_id ON
 * DELETE SET NULL, 2026-09-27 amendment) - the row survives as history,
 * equipment_name still carries its name either way (the item's own
 * current name while linked, a snapshot from when it was logged once it
 * isn't). Never editable once orphaned: PartsEditor only ever works with
 * an equipment_id to add or remove by. */
export interface MaintenanceLogPart {
  equipment_id: string | null
  equipment_name: string
  quantity: number
}

export interface MaintenanceLogEntry {
  id: string
  equipment_id: string | null
  rule_id: string | null
  performed_at: string
  /** When a repair's fault first showed, null when not said (ADR 0276). */
  started_at: string | null
  hours: number | null
  kind: MaintenanceLogKind
  description: string
  who: string
  cost: number | null
  currency: string
  created_at: string
  updated_at: string
  parts: MaintenanceLogPart[]
  /** JPEG and PNG photos only, in strip order. */
  photo_ids: string[]
  /** PDFs such as an invoice, in strip order. */
  pdfs: { id: string; name: string }[]
}

export interface MaintenanceLogPartInput {
  equipment_id: string
  quantity: number
}

/** The body every service-log write (standalone create, update, and
 * completeMaintenanceRule below) sends. equipment_id/kind are required by
 * createMaintenanceLogEntry (a standalone entry has no rule to source them
 * from); completeMaintenanceRule ignores both fields entirely - the backend
 * fixes them from the rule itself (kind is always 'maintenance'). */
export interface MaintenanceLogEntryInput {
  equipment_id?: string | null
  performed_at: string
  /** A repair's "started showing" date; blank or absent for none. Only a repair takes one. */
  started_at?: string
  hours: number | null
  kind: MaintenanceLogKind
  description: string
  who: string
  cost: number | null
  currency: string
  parts: MaintenanceLogPartInput[]
  /** completeMaintenanceRule's own field, meaningless to the standalone
   * create/update calls: the next fixed_due_date for a rule that has one
   * and no interval_months to compute it from - required in that case
   * (backend/maintenance_handlers.go's completeMaintenanceRuleHandler
   * 400s without it), ignored when interval_months lets the server
   * compute it instead. */
  new_due_date?: string
}

export interface HourMeterReset {
  old_reading: number
  new_reading: number
  changed_at: string
  created_at: string
}

/** One kept hand reading (ADR 0268): the gauge figure the operator typed, and
 * the same figure as true hours. */
export interface HandHourReading {
  id: string
  equipment_id: string
  read_on: string
  gauge: number
  hours: number
  note: string
  created_at: string
}

export interface HandHourReadingInput {
  read_on: string
  gauge: number
  note: string
}

export interface MaintenanceRuleFilter {
  equipment?: string
  system?: string
  includeStored?: boolean
}

const RULES = '/api/inventory/maintenance/rules'
const LOG = '/api/inventory/maintenance/log'
const NO_RULES: MaintenanceRule[] = []
const NO_SCHEDULE_ERRORS: MaintenanceScheduleError[] = []
const NO_RESETS: HourMeterReset[] = []
const NO_READINGS: HandHourReading[] = []
const NO_ENTRIES: MaintenanceLogEntry[] = []

/** The cache key and request path of a filtered rule list. useMaintenanceRules
 * reads exactly this, and anything that wants the same entry (the Jobs page)
 * builds it here rather than by hand. */
export function maintenanceRulesQuery(filter: MaintenanceRuleFilter): { queryKey: unknown[]; path: string } {
  const params = new URLSearchParams()
  if (filter.equipment) params.set('equipment', filter.equipment)
  if (filter.system) params.set('system', filter.system)
  if (filter.includeStored) params.set('include_stored', 'true')
  const query = params.toString()
  return {
    queryKey: [RULES, { equipment: filter.equipment ?? '', system: filter.system ?? '', includeStored: filter.includeStored ?? false }],
    path: query ? `${RULES}?${query}` : RULES,
  }
}

/**
 * The server judges every status on the boat's day. The browser's reading of
 * that day is never sent: it only tells a view left open over the boat's
 * midnight to read the list again. The first reading, which arrives after
 * the first render on a cold load, is not a turn of the day, unless the
 * list was refused for want of one: then the first fix is what it waited for.
 * Every view of the list sees the same turn; the first starts the read and the
 * rest share it.
 */
export function useRereadOnBoatDay(queryKey: unknown[], path: string, enabled: boolean, failed: boolean): void {
  const boatDay = useBoatDayKey()
  const lastBoatDay = useRef(boatDay)
  useEffect(() => {
    if (boatDay === null) return
    const previous = lastBoatDay.current
    lastBoatDay.current = boatDay
    const turned = previous !== null && previous !== boatDay
    const arrived = previous === null && failed
    if ((turned || arrived) && enabled) void refetchQueryOnce(queryKey, path, boatDay)
    // queryKey is a fresh array each render; path says which list it is.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [boatDay, failed, path, enabled])
}

interface RulesResponse {
  rules?: MaintenanceRule[]
  removed?: MaintenanceRule[]
  schedule_errors?: MaintenanceScheduleError[]
}

/**
 * The Maintenance section's own filtered rule listing -
 * `?equipment=&system=&include_stored=`. Mirrors useEquipment(filter)'s own
 * contract exactly (use-inventory.ts): `filter === null` fetches nothing at
 * all, for a caller with no scope yet to filter by.
 */
export function useMaintenanceRules(filter: MaintenanceRuleFilter | null) {
  const { queryKey, path } = maintenanceRulesQuery(filter ?? {})
  const { data, error, isLoading, refetch } = useApiQuery<RulesResponse>({ queryKey, path, enabled: filter !== null })
  useRereadOnBoatDay(queryKey, path, filter !== null, error !== null && error !== undefined)

  return {
    rules: data?.rules ?? NO_RULES,
    removed: data?.removed ?? NO_RULES,
    scheduleErrors: data?.schedule_errors ?? NO_SCHEDULE_ERRORS,
    loading: isLoading,
    error: error?.message ?? null,
    refresh: refetch,
  }
}

/** POST /api/inventory/maintenance/rules */
export async function createMaintenanceRule(input: MaintenanceRuleInput): Promise<MaintenanceRule> {
  const data = await apiRequest<{ rule: MaintenanceRule }>(RULES, { method: 'POST', json: input })
  invalidateJobsAndServices()
  return data.rule
}

/** PUT /api/inventory/maintenance/rules/:id */
export async function updateMaintenanceRule(id: string, input: MaintenanceRuleInput): Promise<MaintenanceRule> {
  const data = await apiRequest<{ rule: MaintenanceRule }>(`${RULES}/${encodeURIComponent(id)}`, { method: 'PUT', json: input })
  invalidateJobsAndServices()
  return data.rule
}

/** DELETE /api/inventory/maintenance/rules/:id */
export async function deleteMaintenanceRule(id: string): Promise<void> {
  await apiRequest<void>(`${RULES}/${encodeURIComponent(id)}`, { method: 'DELETE' })
  invalidateJobsAndServices()
}

/** POST /api/inventory/maintenance/rules/:id/acknowledge - a blank reason
 * clears the acknowledgement. */
export async function acknowledgeMaintenanceRule(id: string, reason: string): Promise<MaintenanceRule> {
  const data = await apiRequest<{ rule: MaintenanceRule }>(
    `${RULES}/${encodeURIComponent(id)}/acknowledge`, { method: 'POST', json: { reason } },
  )
  invalidateJobsAndServices()
  return data.rule
}

/** POST /api/inventory/maintenance/rules/:id/last-done - the onboarding-only
 * baseline write that writes NO log entry. Either argument may be omitted
 * to leave that half of the baseline untouched. */
export async function setMaintenanceRuleLastDone(id: string, lastDoneAt?: string, lastDoneHours?: number): Promise<MaintenanceRule> {
  const body: { last_done_at?: string; last_done_hours?: number } = {}
  if (lastDoneAt !== undefined) body.last_done_at = lastDoneAt
  if (lastDoneHours !== undefined) body.last_done_hours = lastDoneHours
  const data = await apiRequest<{ rule: MaintenanceRule }>(
    `${RULES}/${encodeURIComponent(id)}/last-done`, { method: 'POST', json: body },
  )
  invalidateJobsAndServices()
  // The server keeps the hours typed here as a hand reading when the item has no meter.
  if (data.rule.equipment_id) invalidateQueries([`${equipmentMaintenance(data.rule.equipment_id)}/hour-readings`])
  return data.rule
}

/** POST /api/inventory/maintenance/rules/:id/complete - writes a
 * kind='maintenance' log entry, resets the rule's own baseline to it, and
 * clears any acknowledgement. */
export async function completeMaintenanceRule(id: string, input: Omit<MaintenanceLogEntryInput, 'equipment_id' | 'kind'>): Promise<{ rule: MaintenanceRule; entry: MaintenanceLogEntry }> {
  const data = await apiRequest<{ rule: MaintenanceRule; entry: MaintenanceLogEntry }>(
    `${RULES}/${encodeURIComponent(id)}/complete`, { method: 'POST', json: input },
  )
  invalidateJobsAndServices()
  invalidateQueries([LOG])
  return data
}

/** PUT /api/inventory/maintenance/rules/:id/procedure-note - {note_id},
 * blank clears the link. */
export async function setMaintenanceRuleProcedureNote(id: string, noteId: string): Promise<MaintenanceRule> {
  const data = await apiRequest<{ rule: MaintenanceRule }>(
    `${RULES}/${encodeURIComponent(id)}/procedure-note`, { method: 'PUT', json: { note_id: noteId } },
  )
  invalidateJobsAndServices()
  return data.rule
}

/** POST /api/inventory/maintenance/rules/:id/procedure-note - creates a
 * fresh Procedure note titled from the rule and links it. */
export async function createMaintenanceProcedureNote(id: string): Promise<{ rule: MaintenanceRule; note: { id: string; title: string } }> {
  const data = await apiRequest<{ rule: MaintenanceRule; note: { id: string; title: string } }>(
    `${RULES}/${encodeURIComponent(id)}/procedure-note`, { method: 'POST' },
  )
  invalidateJobsAndServices()
  return data
}

/** PUT /api/inventory/maintenance/rules/:id/overrides - the only way to
 * change a profile job (ADR 0148). */
export async function setMaintenanceRuleOverrides(id: string, input: MaintenanceOverridesInput): Promise<MaintenanceRule> {
  const data = await apiRequest<{ rule: MaintenanceRule }>(
    `${RULES}/${encodeURIComponent(id)}/overrides`, { method: 'PUT', json: input },
  )
  invalidateJobsAndServices()
  return data.rule
}

/** DELETE /api/inventory/maintenance/rules/:id/overrides/:field - "Reset to
 * profile" for one field. */
export async function resetMaintenanceRuleOverride(id: string, field: MaintenanceOverrideField): Promise<MaintenanceRule> {
  const data = await apiRequest<{ rule: MaintenanceRule }>(
    `${RULES}/${encodeURIComponent(id)}/overrides/${encodeURIComponent(field)}`, { method: 'DELETE' },
  )
  invalidateJobsAndServices()
  return data.rule
}

/** GET /api/inventory/equipment/:id/maintenance/profile-change-preview -
 * which of the item's jobs carry over, leave or arrive if its profile
 * became profileId ('' for no profile). A one-shot probe for a dialog, so
 * it is not cached. */
export async function previewProfileChange(equipmentId: string, profileId: string): Promise<MaintenanceProfileChangePreview> {
  const qs = new URLSearchParams({ profile_id: profileId }).toString()
  const data = await apiRequest<Partial<MaintenanceProfileChangePreview>>(
    `${equipmentMaintenance(equipmentId)}/profile-change-preview?${qs}`,
  )
  return { kept: data.kept ?? [], leaving: data.leaving ?? [], new: data.new ?? [] }
}

/** Mate's Apply wrote maintenance rules. */
export function maintenanceRulesRecordApplied(): void {
  invalidateJobsAndServices()
}

/** Mate's Apply wrote log entries; a completed job also moves its rule. */
export function maintenanceLogRecordApplied(): void {
  invalidateQueries([LOG])
  invalidateJobsAndServices()
}

function equipmentMaintenance(equipmentId: string): string {
  return `/api/inventory/equipment/${encodeURIComponent(equipmentId)}/maintenance`
}

/** POST /api/inventory/equipment/:id/maintenance/meter-reset - records a
 * meter replacement (old reading, new reading, date) so true hours keep
 * counting across it. */
export async function recordHourMeterReset(equipmentId: string, oldReading: number, newReading: number, changedAt: string): Promise<HourMeterReset> {
  const data = await apiRequest<{ reset: HourMeterReset }>(
    `${equipmentMaintenance(equipmentId)}/meter-reset`, {
      method: 'POST',
      json: { old_reading: oldReading, new_reading: newReading, changed_at: changedAt },
    },
  )
  // The reset changes the hours every job on the item is measured against.
  invalidateQueries([`${equipmentMaintenance(equipmentId)}/meter-resets`])
  invalidateJobsAndServices()
  return data.reset
}

/** GET /api/inventory/equipment/:id/maintenance/meter-resets - the
 * equipment editor's own display of past meter replacements. */
export function useHourMeterResets(equipmentId: string | null) {
  const path = `${equipmentMaintenance(equipmentId ?? '')}/meter-resets`
  const { data, error, isLoading, refetch } = useApiQuery<HourMeterReset[]>({
    queryKey: [path],
    path,
    enabled: equipmentId !== null,
    select: (raw: { resets?: HourMeterReset[] }) => raw.resets ?? [],
  })

  return { resets: data ?? NO_RESETS, loading: isLoading, error: error?.message ?? null, refresh: refetch }
}

/** POST /api/inventory/equipment/:id/maintenance/hour-readings - keeps a
 * gauge figure read by hand (ADR 0268). The server refuses an item that has
 * an hour meter. */
export async function recordHandHourReading(equipmentId: string, input: HandHourReadingInput): Promise<HandHourReading> {
  const data = await apiRequest<{ reading: HandHourReading }>(
    `${equipmentMaintenance(equipmentId)}/hour-readings`, { method: 'POST', json: input },
  )
  invalidateQueries([`${equipmentMaintenance(equipmentId)}/hour-readings`])
  invalidateJobsAndServices()
  return data.reading
}

/** DELETE /api/inventory/equipment/:id/maintenance/hour-readings/:readingId */
export async function deleteHandHourReading(equipmentId: string, readingId: string): Promise<void> {
  await apiRequest(`${equipmentMaintenance(equipmentId)}/hour-readings/${encodeURIComponent(readingId)}`, { method: 'DELETE' })
  invalidateQueries([`${equipmentMaintenance(equipmentId)}/hour-readings`])
  invalidateJobsAndServices()
}

/** GET /api/inventory/equipment/:id/maintenance/hour-readings - the kept hand
 * readings, latest first. Pass null for an item with a meter: it has none. */
export function useHandHourReadings(equipmentId: string | null) {
  const path = `${equipmentMaintenance(equipmentId ?? '')}/hour-readings`
  const { data, error, isLoading } = useApiQuery<HandHourReading[]>({
    queryKey: [path],
    path,
    enabled: equipmentId !== null,
    select: (raw: { readings?: HandHourReading[] }) => raw.readings ?? [],
  })

  return { readings: data ?? NO_READINGS, loading: isLoading, error: error?.message ?? null }
}

export interface MaintenanceLogFilter {
  equipment?: string
}

/** GET /api/inventory/maintenance/log?equipment= - the item's own recent
 * log entries (the equipment editor's Maintenance block) or, with no
 * filter, the whole log. */
export function useMaintenanceLogEntries(filter: MaintenanceLogFilter | null) {
  const { data, error, isLoading, refetch } = useApiQuery<MaintenanceLogEntry[]>({
    queryKey: [LOG, { equipment: filter?.equipment ?? '' }],
    path: `${LOG}${filter?.equipment ? `?equipment=${encodeURIComponent(filter.equipment)}` : ''}`,
    enabled: filter !== null,
    select: (raw: { entries?: MaintenanceLogEntry[] }) => raw.entries ?? [],
  })

  return { entries: data ?? NO_ENTRIES, loading: isLoading, error: error?.message ?? null, refresh: refetch }
}

/** POST /api/inventory/maintenance/log - a standalone entry (repair,
 * improvement) against an item with no rule. */
export async function createMaintenanceLogEntry(input: MaintenanceLogEntryInput): Promise<MaintenanceLogEntry> {
  const data = await apiRequest<{ entry: MaintenanceLogEntry }>(LOG, { method: 'POST', json: input })
  invalidateQueries([LOG])
  // An entry's hours are the item's hand-read hours (ADR 0268).
  invalidateJobsAndServices()
  return data.entry
}

/** PUT /api/inventory/maintenance/log/:id */
export async function updateMaintenanceLogEntry(id: string, input: MaintenanceLogEntryInput): Promise<MaintenanceLogEntry> {
  const data = await apiRequest<{ entry: MaintenanceLogEntry }>(`${LOG}/${encodeURIComponent(id)}`, { method: 'PUT', json: input })
  invalidateQueries([LOG])
  // An entry's hours are the item's hand-read hours (ADR 0268).
  invalidateJobsAndServices()
  return data.entry
}

/** DELETE /api/inventory/maintenance/log/:id */
export async function deleteMaintenanceLogEntry(id: string): Promise<void> {
  await apiRequest<void>(`${LOG}/${encodeURIComponent(id)}`, { method: 'DELETE' })
  invalidateQueries([LOG])
  invalidateJobsAndServices()
}

/** POST /api/inventory/maintenance/log/:id/photos - one multipart upload,
 * linked at the end of the entry's photo order. Mirrors
 * uploadEquipmentPhoto's own contract (use-inventory.ts) exactly. */
export async function uploadMaintenanceLogPhoto(logEntryId: string, file: Blob, filename: string): Promise<MaintenanceLogEntry> {
  const form = new FormData()
  form.append('file', file, filename)
  const data = await apiRequest<{ entry: MaintenanceLogEntry }>(
    `${LOG}/${encodeURIComponent(logEntryId)}/photos`,
    { method: 'POST', body: form },
  )
  invalidateQueries([LOG])
  return data.entry
}

/** DELETE /api/inventory/maintenance/log/:id/photos/:documentId - unlink
 * only by default; deletePhotos additionally deletes the document once
 * nothing else (another log entry, or an equipment item's own strip)
 * still shows it. */
export async function deleteMaintenanceLogPhoto(logEntryId: string, documentId: string, deletePhoto = false): Promise<MaintenanceLogEntry> {
  const qs = deletePhoto ? '?delete=true' : ''
  const data = await apiRequest<{ entry: MaintenanceLogEntry }>(
    `${LOG}/${encodeURIComponent(logEntryId)}/photos/${encodeURIComponent(documentId)}${qs}`, { method: 'DELETE' },
  )
  invalidateQueries([LOG])
  return data.entry
}

/** GET /api/inventory/maintenance/log/export.csv[?equipment=] - a plain
 * URL for a download link/button, not a fetch wrapper: the server sets
 * Content-Disposition itself, so an ordinary `<a href download>` is the
 * whole implementation. */
export function maintenanceLogExportURL(equipmentId?: string): string {
  const qs = equipmentId ? `?equipment=${encodeURIComponent(equipmentId)}` : ''
  return `${apiBaseUrl}/api/inventory/maintenance/log/export.csv${qs}`
}

// ── due-soon defaults (mirrors backend/maintenance_status.go's own
// constants, spec's own "make defaults constants" - shown in the rule
// dialog as placeholder text, never sent unless the operator overrides
// them) ──────────────────────────────────────────────────────────────────
export const MAINTENANCE_DEFAULT_DUE_SOON_HOURS = 50
export const MAINTENANCE_DEFAULT_DUE_SOON_MONTHS = 1

export const MAINTENANCE_STATUS_LABELS: Record<MaintenanceStatus, string> = {
  overdue: 'Overdue',
  due_soon: 'Due soon',
  never_recorded: 'Never recorded',
  hours_unknown: 'Hours unknown',
  interval_not_set: 'Interval not set',
  not_applicable: 'Not applicable',
  ok: 'OK',
}

// Display order (spec §9): Overdue, Due soon, Never recorded, Hours
// unknown, Interval not set, OK.
export const MAINTENANCE_STATUS_ORDER: MaintenanceStatus[] = [
  'overdue', 'due_soon', 'never_recorded', 'hours_unknown', 'interval_not_set', 'ok', 'not_applicable',
]

/**
 * "as of <age> ago" for a rule's own hours_as_of - null when there's
 * nothing to show (no reading, or an unparseable timestamp). Reuses
 * lib/staleness.ts's formatDataAge, the same compact age formatter every
 * live-reading badge in the app already uses, so this can never disagree
 * with what a tile bound to the same kind of reading already shows.
 *
 * 2026-09-27 amendment: an hour meter's last received value is always the
 * current reading (maintenance_hours.go's own currentEquipmentHours) - this
 * label exists to say how long ago that was, never to warn that the figure
 * might be stale or untrustworthy.
 */
export function hoursAsOfLabel(hoursAsOf: string | null): string | null {
  if (!hoursAsOf) return null
  const ms = Date.parse(hoursAsOf)
  if (Number.isNaN(ms)) return null
  const ageSeconds = (Date.now() - ms) / 1000
  if (ageSeconds < 0) return null
  return `as of ${formatDataAge(ageSeconds)} ago`
}

/**
 * "3 weeks ago" for a hand-read figure's date (ADR 0268) - the
 * hand-read counterpart of hoursAsOfLabel, shown wherever that one shows so a
 * typed figure is never presented as live. null for a missing or future date.
 * today is the boat's calendar day; with it unknown there is no age to give.
 */
export function handReadAge(readOn: string, today: string | null): string | null {
  if (today === null) return null
  const day = (iso: string) => {
    const [y, m, d] = iso.split('-').map(Number)
    return Date.UTC(y, m - 1, d)
  }
  if (!/^\d{4}-\d{2}-\d{2}$/.test(readOn)) return null
  const days = Math.round((day(today) - day(readOn)) / 86_400_000)
  // A day or so ahead is the operator's clock east of the server's, not a bad date.
  if (days < -1) return null
  const plural = (n: number, unit: string) => `${n} ${unit}${n === 1 ? '' : 's'} ago`
  let age: string
  if (days <= 0) age = 'today'
  else if (days === 1) age = 'yesterday'
  else if (days < 14) age = plural(days, 'day')
  else if (days < 56) age = plural(Math.floor(days / 7), 'week')
  else age = plural(Math.floor(days / 30), 'month')
  return age
}

/** "Read by hand, 3 weeks ago" for a hand-read figure's date. */
export function handReadLabel(readOn: string, today: string | null): string | null {
  // With the boat's day unknown there is no age, but a typed figure is still
  // marked as typed, never passed off as a live one.
  if (today === null) return /^\d{4}-\d{2}-\d{2}$/.test(readOn) ? 'Read by hand' : null
  const age = handReadAge(readOn, today)
  return age === null ? null : `Read by hand, ${age}`
}

/** How old a rule's current hours are: "Read by hand, 3 weeks ago" for a typed
 * figure, "as of 6h ago" for a live one, null when there is no reading. */
export function hoursAgeLabel(rule: Pick<MaintenanceRule, 'hours_by_hand' | 'hours_read_on' | 'hours_as_of'>, today: string | null): string | null {
  return rule.hours_by_hand ? handReadLabel(rule.hours_read_on, today) : hoursAsOfLabel(rule.hours_as_of)
}

/** A rule on an item with no hour meter can take a hand reading (the server
 * refuses one on an item that has a meter). */
export function canLogHandReading(rule: Pick<MaintenanceRule, 'equipment_id' | 'has_hour_meter_path'>): boolean {
  return rule.equipment_id !== null && !rule.has_hour_meter_path
}
