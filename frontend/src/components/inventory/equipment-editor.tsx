import { toast } from 'sonner'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useFollowingDraft, type FollowingDraftOptions } from '@/hooks/use-following-draft'
import { Download, ExternalLink, File as FileIcon, FileText, Plus, StickyNote, Trash2, Unlink, X } from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel, FieldSeparator } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { CHOICE_INDENT, ChoiceCheckbox, ConfirmDelete, DetailsLayout, FormRow, FormSection, Page, RefreshFailedNote, ResourceItem, ResourceList, SaveBar } from '@/components/patterns'
import { isSubmitEnter } from '@/lib/keyboard'
import { cn } from '@/lib/utils'
import { DocumentViewerSheet } from '@/components/documents/document-viewer-sheet'
import { Select, SelectItem, SelectPopup, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { useNavigationGuard } from '@/hooks/use-navigation-guard'
import { useEquipmentPager } from '@/hooks/use-inventory-pagers'
import type { InventoryList } from '@/lib/app-location'
import { inventoryEditorClosedBy } from '@/lib/inventory-navigation-guard'
import { DocumentLinkPicker, type DocumentLinkPickerResult } from '@/components/inventory/document-link-picker'
import { EquipmentSparesFields } from '@/components/inventory/equipment-spares-fields'
import { MaintenanceEquipmentBlock } from '@/components/inventory/maintenance-equipment-block'
import { PhotoStripEditor, type PhotoStripPhoto } from '@/components/inventory/photo-strip-editor'
import { ProfileChangeSummary, profileChangeIsEmpty } from '@/components/inventory/profile-change-summary'
import { PrintLabelButton } from '@/components/inventory/label-print'
import { TagRow } from '@/components/inventory/tag-row'
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { apiBaseUrl } from '@/config/api'
import { useEquipmentProfiles } from '@/hooks/use-equipment-profiles'
import { useEquipmentKinds } from '@/hooks/use-equipment-kinds'
import { isGenericProfileId, kindForSourceGroup } from '@/lib/equipment-kinds'
import type { EquipmentKindId } from '@/lib/engine-profiles'
import { previewProfileChange, useMaintenanceLogEntries, useMaintenanceRules, type MaintenanceProfileChangePreview } from '@/hooks/use-maintenance'
import { photoFilename, usePhotoStaging, type FailedPhotoUpload, type LocalPhoto } from '@/hooks/use-photo-staging'
import { useVesselDiscovery } from '@/hooks/use-vessel-discovery'
import { equipmentTagPath } from '@/lib/tag-url'
import {
  BLANK_DRAFT,
  EQUIPMENT_SYSTEMS,
  EQUIPMENT_SYSTEM_LABELS,
  createEquipment,
  deleteEquipmentPhoto,
  fetchEquipmentDependants,
  setEquipmentPhotoOrder,
  useEquipment,
  useEquipmentItem,
  useInventoryZones,
  type EquipmentInput,
  type EquipmentItem,
  type EquipmentStatus,
  type EquipmentSystem,
  type InventoryFieldError,
} from '@/hooks/use-inventory'
import { ApiError } from '@/lib/api-query'
import { formatAppLocation } from '@/lib/app-location'
import { partOfChoices, partsOf } from '@/lib/equipment-part-of'
import { documentIsImage, documentTypeBadge, formatDocumentTime } from '@/lib/document-display'
import { documentContentUrl, downloadDocument } from '@/lib/document-download'
import { downscaleAll, downscaleImage } from '@/lib/image-downscale'
import { fetchNote, saveNote } from '@/lib/note-api'
import { isBesideGroup, itemSource, ownSource } from '@/lib/equipment-sources'
import { SOURCE_KIND_NOUNS, hourMeterSourceFor, type SourceKind } from '@/lib/vessel-settings'
import { EquipmentSourceSection } from '@/components/inventory/equipment-source-section'
import { ALARM_VESSEL_ITEM_ID } from '@/hooks/use-alarm-rules'
import { sourceTakeLabel, sourceTakeMessage, sourceTakePlan, sourceTakeToast } from '@/lib/equipment-source-take'
import { EquipmentPumpSection } from '@/components/inventory/equipment-pump-section'
import { EquipmentTankLevelsSection } from '@/components/inventory/equipment-tank-levels-section'
import { LivePumpControl } from '@/components/pump-control'
import {
  CHANGE_SOURCE_CONSEQUENCE,
  CLEAR_SOURCE_CONSEQUENCE,
  DELETE_CONSEQUENCE,
  EquipmentDependantsNotice,
  dependantsBlock,
} from '@/components/inventory/equipment-dependants-notice'
import { useEquipmentDependants } from '@/hooks/use-equipment-dependants'
import { hasDependants, type EquipmentDependants } from '@/lib/equipment-dependants'
import { errorMessage } from '@/lib/errors'

// ADR 0123: the Specifications & IDs form plus the Documents tab, for one
// equipment record - `id === null` is the "New item" draft, everything else is
// an existing record bound to useEquipmentItem(id). Mirrors
// document-details-page.tsx's own shape throughout: an explicit local draft,
// a navigation guard it registers itself through useNavigationGuard (its
// performSave is the guard's "Save and Continue"), and the aliases chips are
// the same add/remove/Enter-to-add interaction as that page's own tags editor.
//
// ADR 0142: the chrome around all of that - the outer shell, each section's
// card, the delete confirmation - is now Page/DetailsLayout/FormSection/
// ConfirmDelete from components/patterns, the CRUD pattern library's pilot.
// None of the state or the write paths above changed; Save stayed a plain,
// always-rendered button rather than SaveBar - see that ADR's Consequences
// for why a dirty-gated Save doesn't fit this page.

/** A row in the Documents list: a saved link or a pick staged for the next
 * Save - both carry kind, MIME type and upload time (the picker reads them
 * from the document's record). */
type DisplayedDocument = DocumentLinkPickerResult

function DocumentTypeIcon({ doc }: { doc: DisplayedDocument }) {
  if (doc.kind === 'note') return <StickyNote className="h-5 w-5" aria-hidden="true" />
  if (doc.mime === 'application/pdf' || doc.mime?.startsWith('text/')) return <FileText className="h-5 w-5" aria-hidden="true" />
  return <FileIcon className="h-5 w-5" aria-hidden="true" />
}

const NO_ZONE_VALUE = '__no_zone__'
const NO_PART_OF_VALUE = '__no_part_of__'
const NO_BIN_VALUE = '__no_bin__'
/** Make and model "None": the kind's generic profile. */
const NO_MAKE_VALUE = '__no_make__'

function draftFromItem(item: EquipmentItem): EquipmentInput {
  return {
    name: item.name,
    system: item.system,
    manufacturer: item.manufacturer,
    model: item.model,
    serial: item.serial,
    quantity: item.quantity,
    part_number: item.part_number,
    required_quantity: item.required_quantity,
    status: item.status,
    zone_id: item.zone_id,
    bin_id: item.bin_id,
    location_detail: item.location_detail,
    install_date: item.install_date,
    sources: { ...item.sources },
    capacity_ah: item.capacity_ah,
    cells: item.cells,
    warn_voltage: item.warn_voltage,
    high_voltage: item.high_voltage,
    tank_warn_percent: item.tank_warn_percent,
    tank_alarm_percent: item.tank_alarm_percent,
    tank_alarms_off: item.tank_alarms_off,
    ...(item.pump_limit_s !== undefined ? { pump_limit_s: item.pump_limit_s } : {}),
    profile_id: item.profile_id,
    part_of: item.part_of,
    aliases: item.aliases,
    verified_aboard: item.verified_aboard,
    notes: item.notes,
  }
}

// A bin implies its zone (ADR 0123), so an edited zone or bin keeps both: a
// draft must not pair the operator's zone with the server's bin. Alias order
// carries no meaning, so a reordered echo is not an edit.
const FOLLOW_OPTIONS = { groups: [['zone_id', 'bin_id']], unordered: ['aliases'] } as const satisfies FollowingDraftOptions<EquipmentInput>

/** Only a pump holds a time limit: the server refuses one on any other kind, so a kind changed away from Pump sends 0. A kind that can't be read keeps the limit. */
function withPumpLimit(draft: EquipmentInput, kind: string): EquipmentInput {
  const unreadable = kind === 'unknown' || kind === 'loading' || kind === 'unavailable'
  return kind === 'pump' || unreadable || !draft.pump_limit_s ? draft : { ...draft, pump_limit_s: 0 }
}

function sameStringArray(a: string[], b: string[]): boolean {
  return a.length === b.length && a.every((v, i) => v === b[i])
}

function sameSources(a: Record<string, string>, b: Record<string, string>): boolean {
  const entriesA = Object.entries(a)
  return entriesA.length === Object.keys(b).length && entriesA.every(([group, source]) => b[group] === source)
}

function sameDraft(a: EquipmentInput, b: EquipmentInput): boolean {
  return a.name === b.name
    && a.system === b.system
    && a.manufacturer === b.manufacturer
    && a.model === b.model
    && a.serial === b.serial
    && a.quantity === b.quantity
    && a.part_number === b.part_number
    && a.required_quantity === b.required_quantity
    && a.status === b.status
    && a.zone_id === b.zone_id
    && a.bin_id === b.bin_id
    && a.location_detail === b.location_detail
    && a.install_date === b.install_date
    && sameSources(a.sources, b.sources)
    && (a.take_source_from ?? '') === (b.take_source_from ?? '')
    && a.capacity_ah === b.capacity_ah
    && a.cells === b.cells
    && a.warn_voltage === b.warn_voltage
    && a.high_voltage === b.high_voltage
    && a.tank_warn_percent === b.tank_warn_percent
    && a.tank_alarm_percent === b.tank_alarm_percent
    && a.tank_alarms_off === b.tank_alarms_off
    && (a.pump_limit_s ?? 0) === (b.pump_limit_s ?? 0)
    && a.profile_id === b.profile_id
    && a.part_of === b.part_of
    && a.verified_aboard === b.verified_aboard
    && a.notes === b.notes
    && sameStringArray(a.aliases, b.aliases)
}

/** One item's photos waiting for Retry, and the notice shown for them. */
interface PhotoStatus {
  failures: FailedPhotoUpload[]
  notice: string
}

interface EquipmentEditorProps {
  /** null is the "New item" draft - see this file's header comment. */
  id: string | null
  onBack: () => void
  /** Fired once, right after a successful create POST - App.tsx uses this to
   * navigate to `/inventory/equipment/<id>` (plan: "Create flow: POST, then
   * navigate to the new id; do not leave the operator on a blank form"). */
  onCreated: (id: string) => void
  /** Fired once the item is gone. `message`, when given (2026-09-25
   * amendment), is the server's own word that a photo file or document
   * could not be removed AFTER the item itself was already deleted
   * (deleteEquipmentHandler's own "the item was deleted, but ..." case) -
   * the item is still gone either way, so this still fires; App.tsx shows
   * the message on the destination rather than leaving the editor open on
   * a record that no longer exists. */
  onDeleted: (message?: string) => void
  /** Discard on a brand new item: the draft is abandoned, so this leaves the
   * editor WITHOUT the unsaved-changes guard that onBack goes through (the
   * editor is still reporting dirty at this moment, and the operator has just
   * declined to keep the changes). */
  onDiscarded: () => void
  canWrite?: boolean
  /** The Equipment index's filter, search and sort this record was opened
   * from. Its arrows step through that list. */
  list?: InventoryList
  /** Opens a neighbouring record from the arrows. Without it the page has no arrows. */
  onOpenNeighbour?: (id: string) => void
  /** ADR 0127: the bin page's "Full item" action pre-sets a brand new
   * draft's location - read only once, when a NEW draft (id === null)
   * first mounts (the same "re-seed only on a different record" effect
   * below), never on a saved record being edited. */
  initialZoneId?: string | null
  initialBinId?: string | null
}

/** The operator backed out of the source-change confirmation. */
class SourceChangeDeclined extends Error {
  constructor() {
    super('Source change not confirmed')
    this.name = 'SourceChangeDeclined'
  }
}

/** The operator backed out of the profile-change confirmation. */
class ProfileChangeDeclined extends Error {
  constructor() {
    super('Profile change not confirmed')
    this.name = 'ProfileChangeDeclined'
  }
}

/** "a battery", "an engine"; with capital true, the label as it is written ("a Battery"). */
function indefinite(label: string, keepCase = false): string {
  const word = keepCase ? label : label.toLowerCase()
  return `${/^[aeiou]/i.test(label) ? 'an' : 'a'} ${word}`
}

export function EquipmentEditor(
  { id, onBack, onCreated, onDeleted, onDiscarded, canWrite = true, initialZoneId = null, initialBinId = null, list, onOpenNeighbour }: EquipmentEditorProps,
) {
  const { item, documents, loading, error, refresh, update, remove, patchLinkedDocuments, setItem, refreshDocuments } = useEquipmentItem(id)
  const { zones } = useInventoryZones()
  const pager = useEquipmentPager(id, list, onOpenNeighbour)
  const { profiles, loading: profilesLoading, error: profilesError } = useEquipmentProfiles(true)
  const { kinds } = useEquipmentKinds(true)
  const { discovery } = useVesselDiscovery()
  // Every item, for the Part of choices and the Parts line (ADR 0314).
  const { items: allItems, loading: allItemsLoading, error: allItemsError } = useEquipment({})
  // Code-review finding: the delete confirmation only ever said "This
  // removes the equipment record," giving no hint that deleting an item
  // cascades away every maintenance rule and service log entry against it
  // (ADR 0138 §10 - deliberately, the cascade itself is by design, but the
  // operator deserves to see the size of it before confirming). Counted
  // here, independently of MaintenanceEquipmentBlock's own fetch of the
  // same data - this codebase's own "one hook instance per caller, no
  // shared cache" idiom (use-maintenance.ts's own header comment).
  const { rules: scheduleRules, removed: removedJobs } = useMaintenanceRules(id !== null ? { equipment: id, includeStored: true } : null)
  // Only what has a stored row goes with the item: a profile job nothing has
  // been written to (created_at null) is just the profile, not this item's.
  const maintenanceRules = [...scheduleRules.filter((r) => r.created_at !== null), ...removedJobs]
  const { entries: maintenanceLogEntries } = useMaintenanceLogEntries(id !== null ? { equipment: id } : null)

  // Seeded from the saved record and following it per field (a stale cached
  // record is followed by a fresh one); a brand new item starts blank.
  const [draft, setDraft] = useFollowingDraft(id === null ? null : item, draftFromItem, BLANK_DRAFT, FOLLOW_OPTIONS)
  // ADR 0148: what a profile change would do to this item's service
  // schedule, asked for the moment the select changes (saved items only) and
  // confirmed before the save goes through.
  const [profilePreview, setProfilePreview] = useState<MaintenanceProfileChangePreview | null>(null)
  const [profilePreviewError, setProfilePreviewError] = useState<string | null>(null)
  const [confirmingProfileChange, setConfirmingProfileChange] = useState(false)
  // Taking an item's source away, or moving it, is confirmed when something
  // uses the item: the list of what is asked for at save, like the profile
  // change above, and answered through the same kind of promise.
  const [sourceChange, setSourceChange] = useState<{ dependants: EquipmentDependants; clearing: boolean; itemName: string; group: SourceKind } | null>(null)
  // What the confirmation calls the source being cleared or changed: the AC meter,
  // the temperature sensor, the inverter, or just "source" for an item's own kinds.
  const sourceChangeNoun = sourceChange && isBesideGroup(sourceChange.group) ? SOURCE_KIND_NOUNS[sourceChange.group] : 'source'
  const sourceDecision = useRef<{ resolve: () => void; reject: (err: Error) => void } | null>(null)
  const profilePreviewSeq = useRef(0)
  const profilePreviewPending = useRef(false)
  // The operator's answer to the confirmation, awaited by performSave so every
  // save path (the Save bar, Save and Continue through the ref) passes it.
  const profileDecision = useRef<{ resolve: () => void; reject: (err: Error) => void } | null>(null)
  // 2026-09-25 refactor: the Documents tab's own PENDING diff - what the
  // operator has picked to add or removed, not yet saved. Replaces the
  // whole-set mirror (docEntries) the whole-set PUT used to require: now
  // that the write is a diff (patchLinkedDocuments), the tab only ever has
  // to say what IT changed, never restate `documents` itself (the server's
  // current truth, including a link some other code path - a photo upload -
  // just added, which this tab never has to know or care about).
  const [pendingAdds, setPendingAdds] = useState<DocumentLinkPickerResult[]>([])
  // After a photo write, reloads the Documents list for the item it touched.
  // A failure is shown, not swallowed: the write itself succeeded, but a
  // stale list would still show a removed photo as linked.
  const reloadDocuments = useCallback((targetId: string) => {
    refreshDocuments(targetId).catch((err: unknown) => {
      setSaveError(`The documents list could not be reloaded: ${errorMessage(err)}`)
    })
  }, [refreshDocuments])
  // A note renamed in the viewer shows its new title in the Documents tab:
  // the item's own record carries the linked documents' titles, and the
  // viewer can't name this item's query.
  const saveViewerNote = useCallback(async (noteId: string, patch: Parameters<typeof saveNote>[1]) => {
    const saved = await saveNote(noteId, patch)
    if (patch.title !== undefined && id !== null) reloadDocuments(id)
    return saved
  }, [id, reloadDocuments])
  const [pendingRemoves, setPendingRemoves] = useState<string[]>([])
  // Resets pendingAdds/pendingRemoves the moment `id` itself changes - in
  // the SAME render as the change, via React's own "adjust state while
  // rendering" pattern, not a passive effect. A passive effect can still
  // run after some OTHER effect has already read the stale pending state
  // for the previous id (the exact ordering trap the whole-set mirror this
  // replaces needed extra machinery to paper over) - this instead forces an
  // immediate re-render with the reset already applied, before anything
  // else (a photo write's own setItem, say) can observe the old id's
  // pending state under the new id.
  const [pendingForId, setPendingForId] = useState(id)
  if (pendingForId !== id) {
    setPendingForId(id)
    setPendingAdds([])
    setPendingRemoves([])
  }
  const [aliasInput, setAliasInput] = useState('')
  const [pickerOpen, setPickerOpen] = useState(false)
  // Which linked document the right-hand viewer drawer is showing, and the
  // last Download failure (fail loud: a missing file must not look like a
  // click that did nothing).
  const [viewerDocumentId, setViewerDocumentId] = useState<string | null>(null)
  const [documentError, setDocumentError] = useState<string | null>(null)
  const handleDownloadDocument = async (doc: DisplayedDocument) => {
    try {
      await downloadDocument(doc.document_id, doc.filename)
      setDocumentError(null)
    } catch (err) {
      setDocumentError(errorMessage(err))
    }
  }
  const [saving, setSaving] = useState(false)
  const [saveError, setSaveError] = useState<string | null>(null)
  const [fieldErrors, setFieldErrors] = useState<InventoryFieldError[]>([])
  const [pendingDelete, setPendingDelete] = useState(false)
  const deleteDependants = useEquipmentDependants(pendingDelete ? id : null)
  const [deleting, setDeleting] = useState(false)
  // 2026-09-25 amendment: the delete confirm dialog's own "Also delete N
  // photo(s) only this item uses" checkbox - off by default (the operator's
  // own decision: a delete must never destroy a document without being
  // explicitly asked), reset every time the dialog is (re)opened.
  const [deletePhotosOnDelete, setDeletePhotosOnDelete] = useState(false)

  // ADR 0127: the photo row's own state - see LocalPhoto/FailedPhotoUpload's
  // doc comments above for why a draft needs BOTH of these (not just one
  // list that empties on success) rather than folding into `draft` itself:
  // photo changes are never part of the specifications form's dirty check
  // (the plan's own "photo changes don't make the form dirty"), and they
  // survive the id===null -> id=<created> transition Save causes (this
  // component instance is NOT remounted by that - only `id` the prop
  // changes - so this local state rides straight through it, which is
  // exactly what lets the "Saved, but 2 of 5 didn't upload" notice still
  // show once the editor is showing the saved record).
  const {
    localPhotos,
    setLocalPhotos,
    addLocalPhotos,
    makeCoverLocal,
    removeLocalPhoto,
    uploadPhotosInOrder,
  } = usePhotoStaging({ onDownscaleError: setSaveError, setItem })
  // Failed photo uploads and their notice, per item. The editor stays
  // mounted across Back/Forward, so a single slot let another item show
  // them and Retry file their photos on it, and a failure on one item
  // replaced another item's and lost its photos (final pre-release review
  // findings). Each item's entry shows, and Retry sends, only for that item.
  const [photoStatus, setPhotoStatus] = useState<Record<string, PhotoStatus>>({})
  const [retryingPhotos, setRetryingPhotos] = useState(false)
  const currentPhotoStatus = id !== null ? photoStatus[id] : undefined
  const failedPhotoUploads = currentPhotoStatus?.failures ?? []
  const photoNotice = currentPhotoStatus?.notice ?? null

  // Records one upload batch's outcome against its own item. New failures
  // join any already waiting for that item.
  const recordPhotoOutcome = useCallback((itemId: string, failures: FailedPhotoUpload[], failureNotice: string) => {
    if (failures.length === 0) return
    setPhotoStatus((prev) => {
      const existing = prev[itemId]?.failures ?? []
      return { ...prev, [itemId]: { failures: [...existing, ...failures], notice: failureNotice } }
    })
  }, [])

  // finding 9 (pre-release review): a "Full item" draft's baseline used to
  // stay BLANK_DRAFT even when initialZoneId/initialBinId seeded the draft
  // itself with a real zone/bin - draftDirty compared the seeded draft
  // against a baseline that never saw the seed, so the form read dirty the
  // instant it opened. newDraftBaseline is the SAME seeded value the effect
  // below writes into `draft`, kept alongside it so id===null's own
  // baseline (below) is what was actually seeded, not the unseeded default.
  const [newDraftBaseline, setNewDraftBaseline] = useState<EquipmentInput>(BLANK_DRAFT)

  // A brand new draft is reset to blank once, when the editor opens on it.
  // ADR 0127: the bin page's "Full item" pre-sets its location - read once,
  // at the moment this draft is born (EquipmentEditor unmounts and remounts
  // fresh between one "New item" press and the next, so there is exactly one
  // render where initialZoneId/initialBinId matter).
  useEffect(() => {
    if (id !== null) return
    const seeded = { ...BLANK_DRAFT, zone_id: initialZoneId, bin_id: initialBinId }
    setDraft(seeded)
    setNewDraftBaseline(seeded)
    // eslint-disable-next-line react-hooks/exhaustive-deps -- keyed on id only: seeded once per new draft.
  }, [id])

  // finding 9: id===null's own baseline is the SEEDED draft (newDraftBaseline,
  // set by the effect above the moment this draft was born), not BLANK_DRAFT
  // itself - a "Full item" draft that pre-set zone_id/bin_id must compare
  // against a baseline that already carries them, or it reads dirty on
  // arrival with nothing yet typed.
  const baseline = id === null ? newDraftBaseline : (item ? draftFromItem(item) : null)
  // 2026-09-25 refactor: the Documents tab's own list is `documents` (the
  // server's current truth) with pendingRemoves filtered out and pendingAdds
  // appended - never a stored mirror of the whole set. A photo linked by
  // some other code path (an upload) shows up here the instant `documents`
  // itself picks it up (refreshDocuments, below) - this tab never has to be
  // told about it separately.
  //
  // Pending changes are read against `documents` as it is now, not as it was
  // when they were staged (Documents-save review): a removal whose document
  // has since been unlinked another way (the photo strip's Remove) is no
  // longer a change, and an addition that has since been linked another way
  // (the same image uploaded as a photo) is already there. Counting either
  // would leave the editor reading unsaved with nothing to save, or list the
  // document twice.
  const linkedIds = useMemo(() => new Set(documents.map((d) => d.document_id)), [documents])
  const effectiveRemoves = useMemo(() => pendingRemoves.filter((docId) => linkedIds.has(docId)), [pendingRemoves, linkedIds])
  const effectiveAdds = useMemo(() => pendingAdds.filter((d) => !linkedIds.has(d.document_id)), [pendingAdds, linkedIds])
  const displayedDocuments = useMemo<DisplayedDocument[]>(
    () => [
      ...documents.filter((d) => !effectiveRemoves.includes(d.document_id)),
      ...effectiveAdds,
    ],
    [documents, effectiveRemoves, effectiveAdds],
  )
  const draftDirty = baseline !== null && !sameDraft(draft, baseline)
  // Any pending change at all means dirty - no comparison against a moving
  // baseline needed, unlike the whole-set mirror this replaces.
  const linksDirty = effectiveAdds.length > 0 || effectiveRemoves.length > 0
  const dirty = draftDirty || linksDirty
  // Picking a source another item owns is a swap or move, spelled out in the
  // Save bar and confirmed by saving.
  const savedSources = useMemo(() => item?.sources ?? {}, [item])
  // The hour meter is the item's engine's or generator's: a generator's runtime, never the AC meter's.
  const draftSource = itemSource(draft, 'engine') || itemSource(draft, 'generator')
  const takePlan = useMemo(
    () => sourceTakePlan(draft.take_source_from, draft.sources, savedSources, discovery),
    [draft.take_source_from, draft.sources, savedSources, discovery],
  )

  // finding 8 (pre-release review): photos still waiting for Retry on the
  // OPEN item are unsaved work for the leave guard, the same way
  // bin-quick-add's own pendingRetries drive its onHasWorkChange - a
  // navigation away used to be free to drop them with no prompt at all,
  // because only draftDirty/linksDirty above ever fed onDirtyChange, and a
  // Retry failure by itself changes neither. Routed through onHasWorkChange
  // (not onDirtyChange) so App.tsx shows the Leave/Stay wording this
  // failure actually needs, not the dirty-draft Save-and-Continue prompt.
  const photoWorkDetail = useMemo(() => {
    const n = failedPhotoUploads.length
    if (n === 0) return undefined
    const who = (item?.name || draft.name || '').trim() || 'this item'
    return `${n} photo${n === 1 ? '' : 's'} for ${who} ${n === 1 ? "hasn't" : "haven't"} uploaded yet.`
  }, [failedPhotoUploads.length, item?.name, draft.name])
  const hasPhotoWork = photoWorkDetail !== undefined

  // Trap: the bin select is constrained to the CHOSEN zone's bins - with no
  // zone chosen yet, every bin across every zone is offered instead (so a
  // bin can be picked first), and picking one then derives its zone below.
  const availableBins = draft.zone_id
    ? (zones.find((z) => z.id === draft.zone_id)?.bins ?? [])
    : zones.flatMap((z) => z.bins)

  const handleZoneChange = (zoneId: string | null) => {
    setDraft((prev) => {
      const zone = zones.find((z) => z.id === zoneId)
      // Changing zones drops a bin selection that doesn't belong to the new
      // zone - the server rejects a zone/bin pair that disagree (ADR 0123),
      // and silently keeping a stale bin here would just move that failure
      // to Save instead of preventing it.
      const binStillValid = prev.bin_id !== null && (zone?.bins.some((b) => b.id === prev.bin_id) ?? false)
      return { ...prev, zone_id: zoneId, bin_id: binStillValid ? prev.bin_id : null }
    })
  }

  const handleBinChange = (binId: string | null) => {
    setDraft((prev) => {
      if (binId === null) return { ...prev, bin_id: null }
      // Trap: a bin picked with no zone set has to set the zone FROM that
      // bin (a bin implies its zone, ADR 0123) - otherwise this would send a
      // zone/bin pair that disagree and the server would reject it.
      const owningZone = zones.find((z) => z.bins.some((b) => b.id === binId))
      return { ...prev, bin_id: binId, zone_id: owningZone ? owningZone.id : prev.zone_id }
    })
  }

  // Picking a profile prefills BLANK manufacturer/model only - never
  // overwrites a value the operator has already typed (the plan's own
  // wording), the same "don't clobber an in-progress edit" rule this whole
  // page follows for everything else.
  // Drops the profile change preview, its error, any in-flight preview
  // request and an open confirmation. Called when a save lands by any path
  // and when the editor moves to another item, so one item's preview and
  // confirmation never reach the next.
  const clearProfileChange = useCallback(() => {
    profilePreviewSeq.current += 1
    profilePreviewPending.current = false
    setProfilePreview(null)
    setProfilePreviewError(null)
    setConfirmingProfileChange(false)
    const pending = profileDecision.current
    profileDecision.current = null
    pending?.reject(new ProfileChangeDeclined())
  }, [])
  useEffect(() => { clearProfileChange() }, [id, clearProfileChange])
  const clearSourceChange = useCallback(() => {
    setSourceChange(null)
    const pending = sourceDecision.current
    sourceDecision.current = null
    pending?.reject(new SourceChangeDeclined())
  }, [])
  useEffect(() => { clearSourceChange() }, [id, clearSourceChange])

  // The item's kind follows its profile: no profile is Other. The profiles
  // list answers first. When it can't (still loading, or it failed to load),
  // the saved profile's kind comes from the server. A profile that is not in
  // a list that did load is unknown, and shown as an error rather than guessed.
  const draftKind: EquipmentKindId | 'unknown' | 'loading' | 'unavailable' = (() => {
    if (draft.profile_id === '') return 'other'
    const found = profiles.find((p) => p.id === draft.profile_id)
    if (found) return found.kind ?? 'engine'
    if (id !== null && item && item.profile_id === draft.profile_id) {
      if (item.kind !== '') return item.kind
      return 'unknown'
    }
    if (profilesLoading) return 'loading'
    return profilesError ? 'unavailable' : 'unknown'
  })()
  // The Vessel is the boat itself: renamed, never deleted, no source, one profile.
  const isVessel = id === ALARM_VESSEL_ITEM_ID
  const kindLabel = (kind: string) => kinds.find((k) => k.kind === kind)?.label ?? kind
  const genericFor = (kind: string) => kinds.find((k) => k.kind === kind)?.generic_profile_id ?? ''
  const hintKind = draftKind === 'other' ? kindForSourceGroup(item ? ownSource(item)?.group : undefined) : null

  const handleProfileChange = (profileId: string) => {
    const seq = (profilePreviewSeq.current += 1)
    if (profilePreviewError) setSaveError(null)
    setProfilePreview(null)
    setProfilePreviewError(null)
    profilePreviewPending.current = false
    if (id !== null && item && profileId !== item.profile_id) {
      profilePreviewPending.current = true
      previewProfileChange(id, profileId).then(
        (preview) => {
          if (seq !== profilePreviewSeq.current) return
          profilePreviewPending.current = false
          setProfilePreview(preview)
        },
        (err: unknown) => {
          if (seq !== profilePreviewSeq.current) return
          profilePreviewPending.current = false
          setProfilePreviewError(errorMessage(err))
        },
      )
    }
    setDraft((prev) => {
      const profile = profiles.find((p) => p.id === profileId)
      const next: EquipmentInput = { ...prev, profile_id: profileId }
      if (profile) {
        if (!next.manufacturer.trim() && profile.manufacturer) next.manufacturer = profile.manufacturer
        if (!next.model.trim() && profile.model) next.model = profile.model
      }
      return next
    })
  }

  const addAlias = () => {
    const name = aliasInput.trim()
    // Case-insensitive, matching the server's own normalizeAliases
    // (backend/inventory_store.go) - otherwise "Genset" and "genset" would
    // sit in the draft as two aliases only for the save to collapse them to
    // one, leaving the draft one alias ahead of what actually got stored.
    if (name === '' || draft.aliases.some((a) => a.toLowerCase() === name.toLowerCase())) {
      setAliasInput('')
      return
    }
    setDraft((prev) => ({ ...prev, aliases: [...prev.aliases, name] }))
    setAliasInput('')
  }
  const removeAlias = (name: string) => setDraft((prev) => ({ ...prev, aliases: prev.aliases.filter((a) => a !== name) }))

  // Picking a document already linked server-side but staged for removal
  // (the operator removed it, then picked it again before Save) just
  // un-stages the removal - it's already linked, there's nothing to add.
  // Otherwise it's a genuinely new pick, staged in pendingAdds (a no-op if
  // already staged - a duplicate pick from the picker).
  const addDocument = (doc: DocumentLinkPickerResult) => {
    const alreadyLinked = documents.some((d) => d.document_id === doc.document_id)
    if (alreadyLinked && pendingRemoves.includes(doc.document_id)) {
      setPendingRemoves((prev) => prev.filter((docId) => docId !== doc.document_id))
      return
    }
    setPendingAdds((prev) => (prev.some((d) => d.document_id === doc.document_id) ? prev : [...prev, doc]))
  }

  // Removing a document that's only a pending add (never actually saved)
  // just un-stages the add - there's nothing server-side to unlink yet.
  // Otherwise it's one of `documents` (the server's current set), staged
  // for removal on the next Save.
  const removeDocument = (documentId: string) => {
    if (pendingAdds.some((d) => d.document_id === documentId) && !linkedIds.has(documentId)) {
      setPendingAdds((prev) => prev.filter((d) => d.document_id !== documentId))
      return
    }
    setPendingRemoves((prev) => (prev.includes(documentId) ? prev : [...prev, documentId]))
  }

  // ── photo row (ADR 0127) ────────────────────────────────────────────────
  // Two independent sets of handlers below - one for a brand new draft
  // (id === null, acting on localPhotos via usePhotoStaging), one for a
  // saved record (acting on the server immediately, like the document links
  // already do) - composed into the single onFilesPicked/onMakeCover/
  // onRemove PhotoStripEditor actually receives further down, which
  // branches on `id` itself. usePhotoStaging itself owns addLocalPhotos/
  // makeCoverLocal/removeLocalPhoto and the object-URL cleanup on unmount.

  // ADR 0127 review: this used to `break` on the first failed file, so the
  // remaining picks were never even tried and never offered for Retry -
  // every file gets its own attempt regardless of an earlier one failing. A
  // downscale failure queues for Retry using the ORIGINAL file, flagged
  // needsDownscale so Retry re-runs downscaling before it ever tries to
  // upload again (finding 10 below).
  //
  // uploadPhotosInOrder (usePhotoStaging) applies each successful upload's
  // own returned item via setItem as it lands (not a refresh() afterward) -
  // a write already gets the updated record back, so a second GET is
  // redundant, and - for the create-then-upload transition in particular
  // (performSave's id===null branch) - actively wrong, since
  // useEquipmentItem's own GET for a freshly created id can land before
  // these uploads finish and nothing else would ever catch the item up.
  const uploadPhotosToSavedItem = async (targetId: string, files: File[]) => {
    // Downscaling runs through downscaleAll's worker pool (at most 3 at
    // once, see usePhotoStaging's addLocalPhotos) - the network uploads
    // that follow stay strictly sequential and in the ORIGINAL file order
    // (not completion order), because the server assigns sort_index as
    // each one arrives. A downscale failure never reaches
    // uploadPhotosInOrder at all (there is no Blob to upload) - it is
    // recorded directly, in the same shape uploadPhotosInOrder's own
    // failures are, so Retry treats it identically (finding 10: except it
    // is also flagged needsDownscale, since the blob it holds is still the
    // full-size original).
    const downscaled = await downscaleAll(files)
    const downscaleFailures: FailedPhotoUpload[] = []
    const toUpload: LocalPhoto[] = []
    for (const { file, result } of downscaled) {
      if (result.ok) {
        // previewUrl '' - nothing displays this Blob before it uploads, so
        // there is no object URL for uploadPhotosInOrder to revoke.
        toUpload.push({ id: crypto.randomUUID(), blob: result.blob, filename: photoFilename(file.name), previewUrl: '' })
      } else {
        downscaleFailures.push({ blob: file, filename: photoFilename(file.name), error: result.error, needsDownscale: true })
      }
    }

    const { failures: uploadFailures } = await uploadPhotosInOrder(targetId, toUpload)
    const failures = [...downscaleFailures, ...uploadFailures]
    recordPhotoOutcome(targetId, failures,
      `${failures.length} of ${files.length} photo${files.length === 1 ? '' : 's'} didn't upload: ${failures[0]?.error ?? ''}`)
    // 2026-09-25 refactor: a successful upload already links the photo
    // server-side the instant it returns (item.photo_ids, applied above via
    // setItem inside uploadPhotosInOrder) - this documents-only refetch just
    // catches `documents` up to it, so the Documents tab shows it too. The
    // Documents tab's own pendingAdds/pendingRemoves are untouched - they're
    // only for what THIS tab has staged, orthogonal to what `documents`
    // itself contains.
    reloadDocuments(targetId)
  }

  const makeCoverSaved = async (photoId: string) => {
    if (id === null || !item) return
    try {
      const updated = await setEquipmentPhotoOrder(id, [photoId, ...item.photo_ids.filter((p) => p !== photoId)])
      setItem(updated)
    } catch (err) {
      setSaveError(errorMessage(err))
    }
  }

  // 2026-09-25 amendment: removing a photo from the strip is unlink-only by
  // default - `deletePhoto` (PhotoStripEditor's own "Remove and delete"
  // choice, offered only when item.exclusive_photo_ids names this photo)
  // additionally deletes the underlying document once nothing else links it.
  const removeSavedPhoto = async (photoId: string, deletePhoto: boolean) => {
    if (id === null) return
    try {
      const updated = await deleteEquipmentPhoto(id, photoId, deletePhoto)
      setItem(updated)
      // Review finding: without this, the removed photo's still-stale entry
      // in `documents` starts passing the Documents tab's own list the
      // instant item.photo_ids above stops naming it. 2026-09-25 refactor:
      // a documents-only refetch (replacing pruneDocument) catches
      // `documents` up to the removal - the Documents tab is a view over
      // `documents` now, not a stored mirror this write has to patch
      // directly.
      reloadDocuments(id)
    } catch (err) {
      const message = errorMessage(err)
      setSaveError(message)
      // deleteEquipmentPhotoHandler only ever fails AFTER the unlink itself
      // has already committed (its own "the photo was removed from the
      // item, but ..." wording) - re-syncing from the server here is what
      // keeps this item's local state from still claiming the photo is
      // linked when the server no longer agrees.
      if (message.includes('was removed from the item')) void refresh()
    }
  }

  // Retry re-sends ONLY the photos that failed - the ones that uploaded
  // fine on the first pass are already linked server-side and are never
  // touched again.
  const retryFailedPhotoUploads = async () => {
    if (id === null || failedPhotoUploads.length === 0) return
    const targetId = id
    setRetryingPhotos(true)
    // finding 10 (pre-release review): a photo that failed to DOWNSCALE was
    // queued holding the original, full-size File (needsDownscale: true) -
    // re-running downscaleImage here, before this photo is ever handed to
    // uploadPhotosInOrder, is what actually retries the failure that
    // happened. Simply re-sending photo.blob as-is (the old behaviour)
    // uploaded the full-size original straight past the size limit
    // downscaling exists to enforce. A photo that still fails to downscale
    // stays queued with that error and is never uploaded.
    const stillNeedsDownscale: FailedPhotoUpload[] = []
    const readyToUpload: LocalPhoto[] = []
    for (const photo of failedPhotoUploads) {
      if (photo.needsDownscale) {
        try {
          const blob = await downscaleImage(photo.blob)
          readyToUpload.push({ id: crypto.randomUUID(), blob, filename: photo.filename, previewUrl: '' })
        } catch (err) {
          stillNeedsDownscale.push({ ...photo, error: errorMessage(err) })
        }
      } else {
        // No previewUrl to revoke for an already-downscaled retry (none was
        // ever created - failedPhotoUploads holds only blob/filename/error)
        // - uploadPhotosInOrder skips the revoke for an empty one.
        readyToUpload.push({ id: crypto.randomUUID(), blob: photo.blob, filename: photo.filename, previewUrl: '' })
      }
    }
    const { failures: stillFailingUpload } = await uploadPhotosInOrder(targetId, readyToUpload)
    // 2026-09-25 refactor: same documents-only refetch as a fresh upload -
    // a retry that lands a photo links it server-side immediately too.
    reloadDocuments(targetId)
    const stillFailing = [...stillNeedsDownscale, ...stillFailingUpload]
    setPhotoStatus((prev) => {
      const next = { ...prev }
      if (stillFailing.length > 0) {
        next[targetId] = { failures: stillFailing, notice: `Saved, but ${stillFailing.length} photo${stillFailing.length === 1 ? '' : 's'} didn't upload: ${stillFailing[0].error}` }
      } else {
        delete next[targetId]
      }
      return next
    })
    setRetryingPhotos(false)
  }

  const photoStripPhotos: PhotoStripPhoto[] = id === null
    ? localPhotos.map((p, i) => ({ id: p.id, previewUrl: p.previewUrl, isCover: i === 0 }))
    : (item?.photo_ids ?? []).map((photoId, i) => ({
        id: photoId,
        previewUrl: `${apiBaseUrl}/api/documents/${encodeURIComponent(photoId)}/content`,
        isCover: i === 0,
      }))

  // The guard below carries this as its own "Save and Continue", so it has to
  // work without knowing anything about create vs. update. Throws rather than swallowing
  // (AGENTS.md fallback policy) so the guard dialog can show the server's
  // own message instead of navigating past a save that didn't happen.
  const performSave = useCallback(async () => {
    setSaveError(null)
    setFieldErrors([])
    try {
      // ADR 0148: a profile change is confirmed here, where every save path
      // passes. A failed preview blocks the save (nothing is known about what
      // it would do to the schedule); choosing the saved profile again clears it.
      if (id !== null) {
        if (profilePreviewError) {
          throw new Error(`Couldn't check what this profile change does to the service schedule: ${profilePreviewError}`)
        }
        if (profilePreviewPending.current) {
          throw new Error('Still checking what this profile change does to the service schedule. Try again in a moment.')
        }
        if (profilePreview && !profileChangeIsEmpty(profilePreview)) {
          await new Promise<void>((resolve, reject) => {
            profileDecision.current = { resolve, reject }
            setConfirmingProfileChange(true)
          })
        }
      }
      // Unmapping or moving the source of an item that something uses is
      // confirmed first, with what uses it. An item that nothing uses, or one
      // being mapped for the first time, asks nothing.
      // Each source that changes is asked about on its own: an AC meter
      // taken off an item is not the item's whole source going.
      if (id !== null && item) {
        for (const [group, savedSource] of Object.entries(item.sources)) {
          // Each group is asked on its own: an item holds one source per group.
          const draftSource = draft.sources[group] ?? ''
          if (savedSource.trim() === '' || draftSource.trim() === savedSource.trim()) continue
          // The own source changing kind (a battery to a tank) is a change of
          // source, not a clear: the Source row now holds the other kind.
          const savedOwn = ownSource(item)?.group
          const draftOwn = ownSource(draft, draftKind)?.group
          const movedToAnotherKind = draftSource === '' && group === savedOwn && draftOwn !== undefined && draftOwn !== group && item.sources[draftOwn] === undefined
          const dependants = await fetchEquipmentDependants(id, group)
          if (hasDependants(dependants)) {
            await new Promise<void>((resolve, reject) => {
              sourceDecision.current = { resolve, reject }
              setSourceChange({ dependants, clearing: draftSource.trim() === '' && !movedToAnotherKind, itemName: item.name, group: group as SourceKind })
            })
          }
        }
      }
      // Taking a source from another item changes that item's source too, so
      // what uses it is asked about the same way.
      if (id !== null && draft.take_source_from) {
        if (!takePlan) {
          throw new Error('That source has moved to another item. Reload the page and pick it again.')
        }
        const dependants = await fetchEquipmentDependants(takePlan.ownerId, takePlan.group)
        if (hasDependants(dependants)) {
          await new Promise<void>((resolve, reject) => {
            sourceDecision.current = { resolve, reject }
            setSourceChange({ dependants, clearing: takePlan.mode === 'move', itemName: takePlan.ownerName, group: takePlan.group })
          })
        }
      }
      if (id === null) {
        const created = await createEquipment(withPumpLimit(draft, draftKind))
        onCreated(created.id)
        // ADR 0127: "create the item; upload the photos one at a time, in
        // order; release the object URLs." A failed upload does NOT roll
        // back the create or stop the remaining photos from being tried -
        // "there is no silent rollback" (the plan's own words) means the
        // item stays exactly as saved, and every photo gets its own
        // attempt regardless of an earlier one failing.
        if (localPhotos.length > 0) {
          // finding 7 (pre-release review): this used to clear the WHOLE
          // localPhotos list once the upload settled - the same gap
          // bin-quick-add's own handleSave had, and the same fix: snapshot
          // exactly what this save is about to send, and afterward remove
          // only those ids, by id, leaving anything staged after this save
          // started untouched.
          const toUpload = localPhotos
          // Review finding: each upload's own returned item is applied via
          // setItem (usePhotoStaging's uploadPhotosInOrder) the moment it
          // lands, not a refresh() (or nothing at all, which is what this
          // did before) afterward - useEquipmentItem's own GET for
          // `created.id` (fired the instant onCreated above flips the `id`
          // prop) routinely lands before this loop finishes, and without
          // this the photo row stayed empty: nothing was ever going to
          // re-fetch it again once that GET's stale response was in.
          // adopt: this upload can land before the re-render that brings
          // created.id in as the hook's `id` (see setItem's own comment).
          const { failures } = await uploadPhotosInOrder(created.id, toUpload, { adopt: true })
          recordPhotoOutcome(created.id, failures,
            `Saved, but ${failures.length} of ${toUpload.length} photo${toUpload.length === 1 ? '' : 's'} didn't upload: ${failures[0]?.error ?? ''}`)
          const uploadedIds = new Set(toUpload.map((p) => p.id))
          setLocalPhotos((prev) => prev.filter((p) => !uploadedIds.has(p.id)))
          // 2026-09-25 refactor: catches `documents` up to the newly created
          // item's own just-uploaded photos, the same documents-only
          // refetch every other photo write site now does.
          reloadDocuments(created.id)
        }
        return
      }
      const sentDraft = draft
      const updated = await update(takePlan ? { ...withPumpLimit(draft, draftKind), take_source_mode: takePlan.mode } : withPumpLimit(draft, draftKind))
      if (takePlan) toast.success(sourceTakeToast(takePlan))
      // The change is saved: whichever path got here (Save bar, Save and
      // Continue), its preview and confirmation are spent.
      clearProfileChange()
      // Re-seed the draft from the server's own normalised record (trimmed
      // strings, case-insensitively deduped aliases - backend/inventory_
      // handlers.go and inventory_store.go's normalizeAliases). The effect
      // above only re-seeds on a DIFFERENT id, so without this a save that
      // only changed what the server trims off (e.g. "  Onan  " -> "Onan")
      // would leave `dirty` stuck true forever - the draft still says
      // "  Onan  ", the record now says "Onan", and nothing ever compares
      // them again.
      //
      // Code review: this used to call setDraft unconditionally, which
      // overwrote whatever the operator typed WHILE this PUT was in flight
      // - a functional setDraft here still snapshots `draft` as of when
      // Save was pressed (in `sentDraft`, captured above), so a newer draft
      // the operator has since typed is left alone. It only re-seeds when
      // the current draft is still exactly what was sent: sameDraft, not
      // `===`, because setDraft's own callback receives the very state that
      // would otherwise be replaced, and that's the one comparison that
      // means "nothing changed since Save was pressed." Left alone, the
      // newer draft still differs from the also-just-updated baseline (this
      // save's own record), so `dirty` correctly stays true instead of
      // dropping with no warning that the newer edit was never sent.
      // A swap or move is spent once saved: a draft edited meanwhile keeps its
      // edits but not the take, or the next save would ask for it again.
      setDraft((current) => {
        if (sameDraft(current, sentDraft)) return draftFromItem(updated)
        const { take_source_from: _spent, ...rest } = current
        void _spent
        return rest
      })
      // PATCH-based diff (backend replaced the whole-set PUT): this tab only
      // ever sends what IT staged - a link it doesn't know about (a photo
      // some other code path just uploaded) is never named in either list,
      // so it can never be silently unlinked. patchLinkedDocuments' own
      // refresh() afterward catches `documents` up; pendingAdds/pendingRemoves
      // are cleared here rather than left for the id-change reset, since
      // nothing about id changed - this Save just succeeded.
      if (effectiveAdds.length > 0 || effectiveRemoves.length > 0) {
        await patchLinkedDocuments(effectiveAdds.map((d) => d.document_id), effectiveRemoves)
        setPendingAdds([])
        setPendingRemoves([])
      }
    } catch (err) {
      if (err instanceof ApiError && err.fieldErrors) {
        setFieldErrors(Object.entries(err.fieldErrors).map(([field, message]) => ({ field, message })))
      }
      throw err
    }
  }, [id, item, draft, draftKind, takePlan, setDraft, profilePreview, profilePreviewError, effectiveAdds, effectiveRemoves, localPhotos, setLocalPhotos, uploadPhotosInOrder, recordPhotoOutcome, update, patchLinkedDocuments, reloadDocuments, onCreated, clearProfileChange])

  // ADR 0171: this editor owns the guard for its draft. An unsaved draft has a
  // Save behind Save and Continue; photos still waiting for Retry have nothing
  // to save and get Leave/Stay with their own wording. The draft wins when
  // both are present. A New item draft has no address, so any move closes it.
  useNavigationGuard(dirty || hasPhotoWork
    ? {
        owner: 'inventory',
        label: 'Inventory',
        blocks: (_from, to) => {
          if (!inventoryEditorClosedBy(id === null ? { view: 'equipment-new', preset: null } : { view: 'equipment', id }, to)) return null
          return dirty ? { kind: 'dirty' } : { kind: 'quick-add-work', detail: photoWorkDetail }
        },
        save: performSave,
      }
    : null)

  const decideProfileChange = (confirmed: boolean) => {
    const pending = profileDecision.current
    profileDecision.current = null
    setConfirmingProfileChange(false)
    if (!pending) return
    if (confirmed) pending.resolve()
    else pending.reject(new ProfileChangeDeclined())
  }

  const decideSourceChange = (confirmed: boolean) => {
    const pending = sourceDecision.current
    sourceDecision.current = null
    setSourceChange(null)
    if (!pending) return
    if (confirmed) pending.resolve()
    else pending.reject(new SourceChangeDeclined())
  }

  const handleSave = async () => {
    setSaving(true)
    try {
      await performSave()
    } catch (err) {
      // Declining the profile confirmation is a choice, not a failure.
      if (err instanceof ProfileChangeDeclined || err instanceof SourceChangeDeclined) return
      // AGENTS.md fallback policy: the server's own message, draft left
      // exactly as typed.
      setSaveError(errorMessage(err))
    } finally {
      setSaving(false)
    }
  }

  // ADR 0142: SaveBar's own Discard. For a saved record, this reverts to
  // the loaded baseline (the draft AND any staged document link changes) -
  // the operator stays on the same record, just with nothing left unsaved.
  // For a brand new draft there IS no loaded baseline to revert to, so
  // Discard instead abandons the draft entirely via the same `onBack` the
  // Page back arrow already uses - "returns to the index via the existing
  // close path" rather than resetting the form in place and leaving the
  // operator sitting on a blank "New item" they didn't ask to keep.
  const handleDiscard = () => {
    if (id === null) {
      onDiscarded()
      return
    }
    if (item) setDraft(draftFromItem(item))
    clearProfileChange()
    setPendingAdds([])
    setPendingRemoves([])
    setSaveError(null)
    setFieldErrors([])
  }

  const handleConfirmDelete = async () => {
    setPendingDelete(false)
    setDeleting(true)
    try {
      await remove(deletePhotosOnDelete)
      onDeleted()
    } catch (err) {
      const message = errorMessage(err)
      // deleteEquipmentHandler only ever fails AFTER the item row itself is
      // already gone - its one post-delete failure path is a photo file
      // that could not be removed, worded "the item was deleted, but ..."
      // (inventory_handlers.go). onDeleted still fires either way; the
      // message travels with it so App.tsx can show it on the destination
      // instead of leaving this editor open on a record that no longer
      // exists (2026-09-25 amendment).
      if (message.includes('the item was deleted')) {
        onDeleted(message)
      } else {
        setSaveError(message)
      }
    } finally {
      setDeleting(false)
    }
  }

  // ADR 0142: Page wraps every state, not just the loaded form - a
  // consistent frame (title, working Back) regardless of where loading
  // this record currently stands, rather than a bare message with no way
  // out except the browser's own Back.
  if (id !== null && loading && !item) {
    return (
      <Page title="Equipment" onBack={onBack}>
        <div className="flex h-full min-h-[240px] items-center justify-center text-sm text-muted-foreground">Loading...</div>
      </Page>
    )
  }
  // With the item loaded, a failed refresh is a note on the form (below), not
  // a replacement for it: edits in progress stay on screen.
  if (id !== null && error && !item) {
    return (
      <Page title="Equipment" onBack={onBack}>
        <div className="flex h-full min-h-[240px] flex-col items-center justify-center gap-3 text-center">
          <p role="alert" className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm text-destructive">
            {error}
          </p>
          <Button type="button" variant="outline" size="sm" onClick={() => { void refresh() }}>Retry</Button>
        </div>
      </Page>
    )
  }
  if (id !== null && !item) {
    return (
      <Page title="Equipment" onBack={onBack}>
        <div className="flex h-full min-h-[240px] items-center justify-center text-sm text-muted-foreground">
          This equipment record could not be found.
        </div>
      </Page>
    )
  }

  // Code-review finding: the delete confirmation named only the equipment
  // record, with no hint that its maintenance rules and service log
  // (ADR 0138 §10's own cascade, left as designed) go with it - stated in
  // operator words, only when there's actually something to say.
  const deleteCascadeParts: string[] = []
  if (maintenanceRules.length > 0) {
    deleteCascadeParts.push(`${maintenanceRules.length} maintenance rule${maintenanceRules.length === 1 ? '' : 's'}`)
  }
  if (maintenanceLogEntries.length > 0) {
    deleteCascadeParts.push(`${maintenanceLogEntries.length} service log entr${maintenanceLogEntries.length === 1 ? 'y' : 'ies'}`)
  }
  const deleteCascadeNote = deleteCascadeParts.length > 0
    ? ` This also removes ${deleteCascadeParts.join(' and ')}.`
    : ''

  return (
    <Page
      title={id === null ? 'New item' : (item?.name ?? 'Equipment')}
      onBack={onBack}
      pager={pager}
      secondaryActions={
        id !== null && !isVessel
          ? [
              {
                label: 'Delete equipment',
                icon: <Trash2 className="h-4 w-4" aria-hidden="true" />,
                destructive: true,
                disabled: deleting || !canWrite,
                onClick: () => { setDeletePhotosOnDelete(false); setPendingDelete(true) },
              },
            ]
          : undefined
      }
    >
      {/* ADR 0142: the Polaris "Details" template - editable content in the
          main column, scannable status/organisation in the aside.
          asidePosition="start" bumps Status ahead of the main column below
          `lg`, where the grid collapses to one - it's the one thing an
          operator glances at first ("is this deployed?"), not something to
          scroll a whole form past to reach. */}
      <DetailsLayout
        asidePosition="start"
        aside={
          <>
            <FormSection title="Status">
              <FieldGroup>
                {/* The Vessel stays deployed: stored would drop its maintenance out of Jobs. */}
                {!isVessel && (
                  <Field>
                    <FieldLabel htmlFor="equipment-status">Status</FieldLabel>
                    <Select value={draft.status} onValueChange={(v) => { if (v) setDraft((p) => ({ ...p, status: v as EquipmentStatus })) }}>
                      <SelectTrigger id="equipment-status" aria-label="Status">
                        <SelectValue>{(v: string) => (v === 'deployed' ? 'Deployed' : 'Stored')}</SelectValue>
                      </SelectTrigger>
                      <SelectPopup>
                        <SelectItem value="deployed">Deployed</SelectItem>
                        <SelectItem value="stored">Stored</SelectItem>
                      </SelectPopup>
                    </Select>
                  </Field>
                )}
                <Field orientation="horizontal">
                  <Switch checked={draft.verified_aboard} onCheckedChange={(checked) => setDraft((p) => ({ ...p, verified_aboard: checked }))} aria-label="Verified aboard" />
                  <FieldLabel>Verified aboard</FieldLabel>
                </Field>
              </FieldGroup>
            </FormSection>

            {/* ADR 0142 follow-up: moved from the main column - reference
                detail (where something is) belongs beside Status and
                Organisation, not mixed into the form the operator edits at
                length. The tag address (TagRow) moved here with it rather
                than into a section of its own - it names WHERE this record
                is, the same thing the zone/bin/detail fields above it do. */}
            <FormSection title="Location">
              <FieldGroup>
                <FormRow>
                  <Field>
                    <FieldLabel htmlFor="equipment-zone">Zone</FieldLabel>
                    <Select value={draft.zone_id ?? NO_ZONE_VALUE} onValueChange={(v) => handleZoneChange(v === NO_ZONE_VALUE ? null : (v ?? null))}>
                      <SelectTrigger id="equipment-zone" aria-label="Zone">
                        <SelectValue>{(v: string) => (v === NO_ZONE_VALUE ? 'No zone' : zones.find((z) => z.id === v)?.name ?? v)}</SelectValue>
                      </SelectTrigger>
                      <SelectPopup>
                        <SelectItem value={NO_ZONE_VALUE}>No zone</SelectItem>
                        {zones.map((z) => <SelectItem key={z.id} value={z.id}>{z.name}</SelectItem>)}
                      </SelectPopup>
                    </Select>
                  </Field>
                  {!isVessel && (
                    <Field>
                      <FieldLabel htmlFor="equipment-bin">Bin</FieldLabel>
                      <Select value={draft.bin_id ?? NO_BIN_VALUE} onValueChange={(v) => handleBinChange(v === NO_BIN_VALUE ? null : (v ?? null))}>
                        <SelectTrigger id="equipment-bin" aria-label="Bin">
                          <SelectValue>{(v: string) => (v === NO_BIN_VALUE ? 'No bin' : availableBins.find((b) => b.id === v)?.code ?? v)}</SelectValue>
                        </SelectTrigger>
                        <SelectPopup>
                          <SelectItem value={NO_BIN_VALUE}>No bin</SelectItem>
                          {availableBins.map((b) => <SelectItem key={b.id} value={b.id}>{b.code}</SelectItem>)}
                        </SelectPopup>
                      </Select>
                    </Field>
                  )}
                </FormRow>

                <Field>
                  <FieldLabel htmlFor="equipment-location-detail">Location detail</FieldLabel>
                  <Input id="equipment-location-detail" value={draft.location_detail} onChange={(e) => setDraft((p) => ({ ...p, location_detail: e.target.value }))} />
                  <FieldDescription>The part a bin code cannot carry - "outboard side, behind the raw water strainer".</FieldDescription>
                </Field>

                {id !== null && (
                  <>
                    <FieldSeparator />
                    {/* formatAppLocation (not raw interpolation) - same
                        reasoning as bin-page.tsx's own Tag row, so this path
                        is encoded exactly the way the app's own
                        /inventory/equipment/<id> URLs are. layout="stacked" -
                        the aside is DetailsLayout's 20rem column, too narrow
                        for the URL and its buttons on one row (TagRow's own
                        default, still used unchanged on bin-page.tsx). */}
                    <TagRow
                      layout="stacked"
                      path={equipmentTagPath(id)}
                    />
                    <PrintLabelButton
                      path={equipmentTagPath(id)}
                      code={draft.name.trim() || 'Equipment'}
                      caption={[draft.manufacturer, draft.model].map((v) => v.trim()).filter(Boolean).join(' ') || undefined}
                    />
                  </>
                )}
              </FieldGroup>
            </FormSection>

            <FormSection title="Organisation">
              <FieldGroup>
                <Field>
                  <FieldLabel htmlFor="equipment-kind">Kind</FieldLabel>
                  {isVessel ? (
                    <p id="equipment-kind" data-testid="equipment-kind-fixed" className="text-sm">{kindLabel('vessel')}</p>
                  ) : (
                    <Select
                      value={draftKind === 'unknown' || draftKind === 'loading' || draftKind === 'unavailable' ? null : draftKind}
                      disabled={kinds.length === 0}
                      onValueChange={(v) => { const generic = v ? genericFor(v) : ''; if (generic !== '') handleProfileChange(generic) }}
                    >
                      <SelectTrigger id="equipment-kind" aria-label="Kind">
                        <SelectValue>{(v: string | null) => (v ? kindLabel(v) : 'Choose a kind')}</SelectValue>
                      </SelectTrigger>
                      <SelectPopup>
                        {kinds.filter((k) => !k.reserved).map((k) => <SelectItem key={k.kind} value={k.kind}>{k.label}</SelectItem>)}
                      </SelectPopup>
                    </Select>
                  )}
                  <FieldDescription>
                    {isVessel
                      ? 'This item is the boat itself, so its kind stays Vessel.'
                      : "What sort of thing this is. Choosing a kind puts the item back on that kind's generic profile."}
                  </FieldDescription>
                  {profilesError && (
                    <p role="alert" className="text-sm text-destructive">
                      Couldn't load the profiles: {profilesError}. The item's profile is unchanged.
                    </p>
                  )}
                  {draftKind === 'unknown' && (
                    <p role="alert" className="text-sm text-destructive">
                      This item's profile "{draft.profile_id}" can't be read, so its kind is not known. Choose a kind to replace it.
                    </p>
                  )}
                  {hintKind !== null && genericFor(hintKind) !== '' && (
                    <p className="text-sm text-muted-foreground">
                      Reports as {indefinite(kindLabel(hintKind))}:{' '}
                      <Button type="button" variant="ghost" size="sm" className="h-auto px-1 py-0 underline" onClick={() => handleProfileChange(genericFor(hintKind))}>
                        make it {indefinite(kindLabel(hintKind), true)}
                      </Button>
                    </p>
                  )}
                </Field>

                {!isVessel && (
                  <Field>
                    <FieldLabel htmlFor="equipment-part-of">Part of</FieldLabel>
                    <Select
                      value={draft.part_of ?? NO_PART_OF_VALUE}
                      onValueChange={(v) => setDraft((p) => ({ ...p, part_of: !v || v === NO_PART_OF_VALUE ? null : v }))}
                    >
                      <SelectTrigger id="equipment-part-of" aria-label="Part of">
                        <SelectValue>{(v: string) => (v === NO_PART_OF_VALUE ? 'None' : allItems.find((i) => i.id === v)?.name ?? (allItemsLoading ? 'Loading…' : 'Unavailable'))}</SelectValue>
                      </SelectTrigger>
                      <SelectPopup>
                        <SelectItem value={NO_PART_OF_VALUE}>None</SelectItem>
                        {partOfChoices(allItems, id ?? '').map((i) => <SelectItem key={i.id} value={i.id}>{i.name}</SelectItem>)}
                      </SelectPopup>
                    </Select>
                    <FieldDescription>The larger item this sits inside, such as the engine a starter battery belongs to.</FieldDescription>
                  </Field>
                )}

                {allItemsError && (
                  <p role="alert" className="text-sm text-destructive">
                    Couldn't load the other items: {allItemsError}. Part of and Parts can't be shown until they load.
                  </p>
                )}

                {id !== null && partsOf(allItems, id).length > 0 && (
                  <Field>
                    <FieldLabel>Parts</FieldLabel>
                    <p data-testid="equipment-parts" className="text-sm">
                      {partsOf(allItems, id).map((part, i) => (
                        <span key={part.id}>
                          {i > 0 && ', '}
                          <a className="text-primary underline" href={formatAppLocation({ panel: 'inventory', route: { view: 'equipment', id: part.id } }, { firstPageId: null })}>{part.name}</a>
                        </span>
                      ))}
                    </p>
                  </Field>
                )}

                {!isVessel && draftKind !== 'unknown' && draftKind !== 'loading' && draftKind !== 'unavailable' && (
                  <Field>
                    <FieldLabel htmlFor="equipment-profile">Make and model</FieldLabel>
                    <Select
                      value={isGenericProfileId(draft.profile_id) || draft.profile_id === '' ? NO_MAKE_VALUE : draft.profile_id}
                      disabled={kinds.length === 0 || profilesError !== null}
                      onValueChange={(v) => {
                        // None is the kind's generic, or no profile at all for an
                        // item that is Other with none. Nothing is sent when the
                        // value would not change, and never a blank profile for a
                        // kind that has a generic.
                        const target = v === NO_MAKE_VALUE || !v ? (draft.profile_id === '' ? '' : genericFor(draftKind)) : v
                        if (target === draft.profile_id) return
                        if (target === '' && draft.profile_id !== '') return
                        handleProfileChange(target)
                      }}
                    >
                      <SelectTrigger id="equipment-profile" aria-label="Make and model">
                        <SelectValue>{(v: string) => (v === NO_MAKE_VALUE ? 'None' : profiles.find((p) => p.id === v)?.name ?? v)}</SelectValue>
                      </SelectTrigger>
                      <SelectPopup>
                        <SelectItem value={NO_MAKE_VALUE}>None</SelectItem>
                        {profiles
                          .filter((p) => (p.kind ?? 'engine') === draftKind && !isGenericProfileId(p.id))
                          .map((p) => <SelectItem key={p.id} value={p.id}>{p.name}</SelectItem>)}
                      </SelectPopup>
                    </Select>
                    <FieldDescription>
                      Fills in a blank manufacturer and model, and supplies the item's service schedule.
                      Gear with no make and model is normal.
                    </FieldDescription>
                    {profilePreviewError && (
                      <p role="alert" className="text-sm text-destructive">
                        Couldn't check what this changes in the service schedule: {profilePreviewError}
                      </p>
                    )}
                    {profilePreview && <ProfileChangeSummary preview={profilePreview} />}
                  </Field>
                )}

                <Field>
                  <FieldLabel>Aliases</FieldLabel>
                  <div className="flex flex-wrap gap-1.5">
                    {draft.aliases.length === 0 && <span className="text-xs text-muted-foreground">No aliases yet.</span>}
                    {draft.aliases.map((alias) => (
                      <Badge key={alias} variant="secondary" className="gap-1">
                        {alias}
                        <button type="button" aria-label={`Remove alias ${alias}`} onClick={() => removeAlias(alias)}>
                          <X className="h-3 w-3" aria-hidden="true" />
                        </button>
                      </Badge>
                    ))}
                  </div>
                  <div className="flex items-center gap-2">
                    <Input
                      aria-label="Add alias"
                      value={aliasInput}
                      onChange={(e) => setAliasInput(e.target.value)}
                      onKeyDown={(e) => { if (isSubmitEnter(e)) { e.preventDefault(); addAlias() } }}
                      className="max-w-48"
                    />
                    <Button type="button" variant="outline" size="sm" onClick={addAlias}>Add</Button>
                  </div>
                  <FieldDescription>What the crew actually calls it - "genset" finds the generator.</FieldDescription>
                </Field>

                <Field>
                  <FieldLabel htmlFor="equipment-install-date">Install date</FieldLabel>
                  <Input id="equipment-install-date" type="date" value={draft.install_date} onChange={(e) => setDraft((p) => ({ ...p, install_date: e.target.value }))} />
                </Field>
              </FieldGroup>
            </FormSection>
          </>
        }
      >
        <FormSection title="Specifications">
          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="equipment-name">Name</FieldLabel>
              <Input id="equipment-name" value={draft.name} onChange={(e) => setDraft((p) => ({ ...p, name: e.target.value }))} />
            </Field>

            <Field>
              <FieldLabel htmlFor="equipment-system">System</FieldLabel>
              <Select value={draft.system} onValueChange={(v) => { if (v) setDraft((p) => ({ ...p, system: v as EquipmentSystem })) }}>
                <SelectTrigger id="equipment-system" aria-label="System">
                  <SelectValue>{(v: string) => EQUIPMENT_SYSTEM_LABELS[v as EquipmentSystem]}</SelectValue>
                </SelectTrigger>
                <SelectPopup>
                  {EQUIPMENT_SYSTEMS.map((sys) => (
                    <SelectItem key={sys} value={sys}>{EQUIPMENT_SYSTEM_LABELS[sys]}</SelectItem>
                  ))}
                </SelectPopup>
              </Select>
            </Field>

            <FormRow>
              <Field>
                <FieldLabel htmlFor="equipment-manufacturer">Manufacturer</FieldLabel>
                <Input id="equipment-manufacturer" value={draft.manufacturer} onChange={(e) => setDraft((p) => ({ ...p, manufacturer: e.target.value }))} />
              </Field>
              <Field>
                <FieldLabel htmlFor="equipment-model">Model</FieldLabel>
                <Input id="equipment-model" value={draft.model} onChange={(e) => setDraft((p) => ({ ...p, model: e.target.value }))} />
              </Field>
            </FormRow>

            <Field>
              <FieldLabel htmlFor="equipment-serial">Serial</FieldLabel>
              <Input id="equipment-serial" value={draft.serial} onChange={(e) => setDraft((p) => ({ ...p, serial: e.target.value }))} />
            </Field>
          </FieldGroup>
        </FormSection>

        <EquipmentSparesFields draft={draft} onChange={(patch) => setDraft((p) => ({ ...p, ...patch }))} />

        <FormSection title="Photos">
          <PhotoStripEditor
            photos={photoStripPhotos}
            canWrite={canWrite}
            onFilesPicked={(files) => {
              if (id === null) { void addLocalPhotos(files) } else { void uploadPhotosToSavedItem(id, files) }
            }}
            onMakeCover={(photoId) => {
              if (id === null) { makeCoverLocal(photoId) } else { void makeCoverSaved(photoId) }
            }}
            onRemove={(photoId, deletePhoto) => {
              // A draft's local photos have no exclusivity to speak of yet -
              // nothing is linked or shared until Save - so deletePhoto is
              // never offered (exclusivePhotoIds is omitted below) and this
              // branch never receives true for one.
              if (id === null) { removeLocalPhoto(photoId) } else { void removeSavedPhoto(photoId, deletePhoto) }
            }}
            exclusivePhotoIds={id === null ? undefined : item?.exclusive_photo_ids}
          />
          {photoNotice && (
            <div role="alert" className="flex items-center justify-between gap-2 rounded-md border border-border bg-muted px-3 py-2 text-sm">
              <span>{photoNotice}</span>
              {/* Review finding: a 409 refusal never populates
                  failedPhotoUploads (it's dropped, not queued) - Retry has
                  nothing to re-send for a notice that's ONLY a 409, so the
                  button is withheld rather than offering a retry that can
                  only ever repeat the same refusal. */}
              {failedPhotoUploads.length > 0 && (
                <Button type="button" variant="outline" size="sm" disabled={retryingPhotos} onClick={() => { void retryFailedPhotoUploads() }}>
                  {retryingPhotos ? 'Retrying...' : 'Retry'}
                </Button>
              )}
            </div>
          )}
        </FormSection>

        {id !== null && (
          <FormSection
            title="Documents"
            action={canWrite ? (
              <Button type="button" variant="outline" size="sm" className="gap-2" onClick={() => setPickerOpen(true)}>
                <Plus className="h-4 w-4" aria-hidden="true" />
                Add document
              </Button>
            ) : undefined}
          >
            <ResourceList
              label="Documents"
              empty={<p className="text-sm text-muted-foreground">No documents linked yet.</p>}
            >
              {displayedDocuments.map((doc) => {
                const name = doc.title || doc.filename
                const date = formatDocumentTime(doc.created_at)
                return (
                  <ResourceItem
                    key={doc.document_id}
                    item={doc}
                    media={documentIsImage(doc)
                      ? <img src={documentContentUrl(doc.document_id)} alt="" loading="lazy" className="size-full object-cover" />
                      : <DocumentTypeIcon doc={doc} />}
                    title={name}
                    meta={date ?? '--'}
                    badge={<Badge variant="outline">{documentTypeBadge(doc)}</Badge>}
                    onOpen={(d) => setViewerDocumentId(d.document_id)}
                    actionsLabel={`Actions for ${name}`}
                    actions={[
                      { label: 'Open', icon: <ExternalLink className="h-4 w-4" aria-hidden="true" />, onSelect: (d) => setViewerDocumentId(d.document_id) },
                      { label: 'Download', icon: <Download className="h-4 w-4" aria-hidden="true" />, onSelect: (d) => { void handleDownloadDocument(d) } },
                      ...(canWrite ? [{ label: 'Remove from item', icon: <Unlink className="h-4 w-4" aria-hidden="true" />, destructive: true, onSelect: (d: DisplayedDocument) => removeDocument(d.document_id) }] : []),
                    ]}
                  />
                )
              })}
            </ResourceList>
            {documentError && <p role="alert" className="text-sm text-destructive">{documentError}</p>}
          </FormSection>
        )}

        {/* The Vessel owns no source: it holds every reading no item claims. */}
        {!isVessel && (
          <EquipmentSourceSection
            id={id}
            draft={draft}
            savedSources={savedSources}
            setDraft={setDraft}
            discovery={discovery}
            canWrite={canWrite}
            itemKind={draftKind}
          />
        )}

        {draftKind === 'pump' && id !== null && item && (
          <FormSection title="Pump control">
            <LivePumpControl itemId={id} readOnly={!canWrite} />
          </FormSection>
        )}
        {draftKind === 'pump' && (
          <EquipmentPumpSection
            draft={draft}
            setDraft={setDraft}
            canWrite={canWrite}
            partOfItem={draft.part_of === null ? null : allItems.find((i) => i.id === draft.part_of)}
            itemsReady={!allItemsLoading && !allItemsError}
          />
        )}

        <EquipmentTankLevelsSection draft={draft} setDraft={setDraft} canWrite={canWrite} />

        {/* An item has an hour meter when its SignalK source carries one: an
            engine's or a generator's runtime counter. The stored `category`
            (mechanical | general) is derived from the source by the server and
            is not a choice here. The rules/log block below needs a saved
            record. */}
        <FormSection title="Maintenance">
          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="equipment-hour-meter">Hour meter</FieldLabel>
              <Input id="equipment-hour-meter" readOnly value={hourMeterSourceFor(draftSource) || 'Not reporting'} />
              <FieldDescription>
                Read from the item's SignalK source: an engine or a generator has one. Rules counted in hours need it.
              </FieldDescription>
            </Field>
          </FieldGroup>

          {id !== null && (
            <MaintenanceEquipmentBlock
              equipmentId={id}
              scheduleKey={item?.profile_id ?? ''}
              hourMeterSource={hourMeterSourceFor(draftSource)}
              canWrite={canWrite}
            />
          )}
        </FormSection>

        <FormSection title="Notes">
          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="equipment-notes">Notes</FieldLabel>
              <Textarea id="equipment-notes" value={draft.notes} onChange={(e) => setDraft((p) => ({ ...p, notes: e.target.value }))} rows={3} />
            </Field>
          </FieldGroup>
        </FormSection>
      </DetailsLayout>

      {fieldErrors.length > 0 && (
        <FieldError
          className="rounded-md border border-destructive/40 bg-destructive/10 p-3"
          errors={fieldErrors.map((f) => ({ message: `${f.field}: ${f.message}` }))}
        />
      )}
      {/* Only shown while NOT dirty - a save-triggered failure keeps the
          draft dirty (it was never persisted), so it shows in SaveBar's own
          `error` slot instead, right beside the button that caused it. A
          failure with nothing dirty (e.g. the documents list not reloading
          after a photo write) has no save bar to show in, so it lands here. */}
      {id !== null && error && item && <RefreshFailedNote reason={error} onRetry={() => { void refresh() }} />}
      {saveError && !dirty && (
        <p role="alert" className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm text-destructive">
          {saveError}
        </p>
      )}

      <DocumentViewerSheet
        documentId={viewerDocumentId}
        onDocumentChange={setViewerDocumentId}
        getNote={fetchNote}
        patchNote={saveViewerNote}
      />
      <DocumentLinkPicker
        open={pickerOpen}
        onOpenChange={setPickerOpen}
        onPick={addDocument}
        // Excludes whatever the Documents tab is CURRENTLY showing -
        // displayedDocuments, not just `documents` - so a document already
        // staged as a pending add (not yet saved) is excluded too, the same
        // "no offering the same document twice" rule as an already-linked
        // one.
        excludeIds={displayedDocuments.map((d) => d.document_id)}
      />

      <AlertDialog open={confirmingProfileChange} onOpenChange={(isOpen) => { if (!isOpen) decideProfileChange(false) }}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Change this item's profile?</AlertDialogTitle>
            <AlertDialogDescription>
              Its service schedule follows the profile, so this is what changes.
            </AlertDialogDescription>
          </AlertDialogHeader>
          {profilePreview && <ProfileChangeSummary preview={profilePreview} />}
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <Button
              type="button"
              onClick={() => decideProfileChange(true)}
            >
              Change profile
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <ConfirmDelete
        open={sourceChange !== null}
        onOpenChange={(isOpen) => { if (!isOpen) decideSourceChange(false) }}
        title={sourceChange?.clearing ? `Clear the ${sourceChangeNoun} of "${sourceChange.itemName}"?` : `Change the ${sourceChangeNoun} of "${sourceChange?.itemName}"?`}
        description={sourceChange && isBesideGroup(sourceChange.group)
          ? (sourceChange.clearing
            ? `This item will stop reading from that ${sourceChangeNoun}. Everything that uses it is affected.`
            : `This item will read from a different ${sourceChangeNoun}. Everything that uses it is affected.`)
          : (sourceChange?.clearing
            ? 'This item will stop reading from the boat. Everything that uses it is affected.'
            : 'This item will read from a different source. Everything that uses it is affected.')}
        confirmLabel={sourceChange?.clearing ? `Clear ${sourceChangeNoun}` : `Change ${sourceChangeNoun}`}
        onConfirm={() => decideSourceChange(true)}
      >
        {sourceChange && (
          <EquipmentDependantsNotice
            state={{ status: 'ready', dependants: sourceChange.dependants }}
            consequence={sourceChange.clearing ? CLEAR_SOURCE_CONSEQUENCE : CHANGE_SOURCE_CONSEQUENCE}
          />
        )}
      </ConfirmDelete>

      <ConfirmDelete
        open={pendingDelete}
        onOpenChange={(isOpen) => { if (!isOpen) setPendingDelete(false) }}
        title={`Delete "${item?.name}"?`}
        description={`This removes the equipment record.${deleteCascadeNote} It can't be undone.`}
        deleting={deleting}
        confirmDisabled={dependantsBlock(deleteDependants)}
        onConfirm={() => { void handleConfirmDelete() }}
      >
        <EquipmentDependantsNotice state={deleteDependants} consequence={DELETE_CONSEQUENCE} />
        {/* 2026-09-25 amendment: only shown when N > 0 - an item with no
            exclusive photos has nothing this checkbox could offer to
            delete, and showing it anyway would ask about a choice that
            doesn't exist. Off by default: the operator's own decision
            that a delete never destroys a document without being asked. */}
        {(item?.exclusive_photo_ids.length ?? 0) > 0 && (
          <div className="flex flex-col gap-2">
            <ChoiceCheckbox
              label={`Also delete ${item?.exclusive_photo_ids.length} photo${item?.exclusive_photo_ids.length === 1 ? '' : 's'} only this item uses`}
              checked={deletePhotosOnDelete}
              onCheckedChange={setDeletePhotosOnDelete}
            />
            {/* Finding 3 (review): small thumbnails of exactly the photos
                this checkbox would delete - a bare count gives the
                operator nothing to actually recognise before confirming a
                delete that takes them along with the item. Not the box's
                selectedContent: each one's alt would join its description. */}
            {deletePhotosOnDelete && (
              <div className={cn('flex flex-wrap gap-1.5', CHOICE_INDENT)}>
                {(item?.exclusive_photo_ids ?? []).map((photoId) => (
                  <img
                    key={photoId}
                    src={`${apiBaseUrl}/api/documents/${encodeURIComponent(photoId)}/content`}
                    alt="Photo to delete"
                    className="h-12 w-12 shrink-0 rounded-md border border-border object-cover"
                  />
                ))}
              </div>
            )}
          </div>
        )}
      </ConfirmDelete>

      {/* ADR 0142: SaveBar, not a plain always-rendered button - hidden
          until `dirty`, which the two cross-item PATCH-leak regression tests
          now assert directly (the bar is absent right after switching to an
          undirtied record) rather than relying on a harmless-but-confusing
          Save-with-nothing-changed click to prove the same thing. It renders
          into the app header's slot (taking the header over while dirty), so
          it takes no room on the page and needs no bottom padding here. */}
      {canWrite && (
        <SaveBar
          dirty={dirty}
          saving={saving}
          error={saveError}
          onSave={() => { void handleSave() }}
          onDiscard={handleDiscard}
          message={takePlan ? sourceTakeMessage(takePlan, draft.name) : undefined}
          saveLabel={takePlan ? sourceTakeLabel(takePlan) : undefined}
        />
      )}
    </Page>
  )
}
