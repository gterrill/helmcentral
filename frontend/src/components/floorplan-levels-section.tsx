import { ArrowDown, ArrowUp, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState, type ChangeEvent } from 'react'

import { SELECT_CLASS } from '@/components/equipment-picker'
import { ConfirmDelete, ResourceList, WarningNote } from '@/components/patterns'
import { Button } from '@/components/ui/button'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { deleteFloorplan, uploadFloorplan } from '@/hooks/use-floorplans'
import { useVesselStateSelector } from '@/hooks/use-vessel-state'
import { ApiError } from '@/lib/api-query'
import { FLOORPLAN_MAX_PLANS } from '@/lib/dashboard-widgets'
import type { FloorplanSummary } from '@/lib/floorplan'
import { formatDayMonthIn, selectTimeZone } from '@/lib/vessel-time'
import { cn } from '@/lib/utils'

interface LevelsSectionProps {
  plans: FloorplanSummary[] | null
  plansError: string | null
  /** The tile's plan ids, top of the boat first. */
  levels: string[]
  /** The plan ids the saved tile holds, which the server judges a delete by. */
  savedLevels: string[]
  selected: string | undefined
  levelName: (planId: string) => string
  canAdmin: boolean
  /** Why the last removal didn't happen. */
  refusal: string | null
  /** What removals have done to the readings. */
  notes: string[]
  /** The selected level's new picture has other proportions than the one its pins were placed on. */
  reshaped: boolean
  onSelect: (planId: string) => void
  onMove: (from: number, by: number) => void
  onRemove: (planId: string) => void
  onAdd: (planId: string) => void
  onReplace: (from: string, to: string) => void
}

/** A floorplan tile's levels, and the uploaded plans they are picked from. */
export function FloorplanLevelsSection({
  plans, plansError, levels, savedLevels, selected, levelName, canAdmin, refusal, notes, reshaped, onSelect, onMove, onRemove, onAdd, onReplace,
}: LevelsSectionProps) {
  const timeZone = useVesselStateSelector(selectTimeZone)
  const uploadedOn = (plan: FloorplanSummary) => formatDayMonthIn(plan.uploaded_at, timeZone, { year: true })
  const unused = plans?.filter((p) => !levels.includes(p.id)) ?? []
  const options = unused.map((p) => <option key={p.id} value={p.id}>{p.name}, uploaded {uploadedOn(p)}</option>)
  const replaced = plans?.find((p) => p.id === selected)

  return (
    <div className="flex flex-col gap-3">
      {levels.length > 0 && (
        <section className="flex flex-col gap-2" aria-label="Levels">
          <div>
            <h3 className="text-sm font-medium">Levels</h3>
            <p className="text-xs text-muted-foreground">From the top of the boat down.</p>
          </div>
          <ul className="flex flex-col gap-1">
            {levels.map((id, i) => {
              const name = levelName(id)
              return (
                <li key={id} className="flex min-w-0 items-center gap-1">
                  <button
                    type="button"
                    aria-pressed={id === selected}
                    onClick={() => onSelect(id)}
                    className={cn('min-w-0 flex-1 truncate rounded-md border px-3 py-1.5 text-left text-sm', id === selected && 'border-primary bg-muted')}
                  >
                    {name}
                  </button>
                  <Button type="button" variant="ghost" size="icon" aria-label={`Move ${name} up`} disabled={i === 0} onClick={() => onMove(i, -1)}><ArrowUp /></Button>
                  <Button type="button" variant="ghost" size="icon" aria-label={`Move ${name} down`} disabled={i === levels.length - 1} onClick={() => onMove(i, 1)}><ArrowDown /></Button>
                  <Button type="button" variant="ghost" size="icon" aria-label={`Remove ${name} from this tile`} onClick={() => onRemove(id)}><Trash2 /></Button>
                </li>
              )
            })}
          </ul>
        </section>
      )}

      {refusal && <p role="alert" className="text-sm text-destructive">{refusal}</p>}
      {notes.length > 0 && (
        <div role="status" className="text-xs text-muted-foreground">
          {notes.map((note, i) => <p key={i}>{note}</p>)}
        </div>
      )}

      {selected !== undefined && unused.length > 0 && (
        <Field>
          <FieldLabel htmlFor="floorplan-replace">Replace {replaced?.name ?? 'the missing floorplan'}</FieldLabel>
          <select
            id="floorplan-replace"
            className={SELECT_CLASS}
            value=""
            onChange={(e) => { if (e.target.value) onReplace(selected, e.target.value) }}
          >
            <option value="">Replace with…</option>
            {options}
          </select>
        </Field>
      )}
      {reshaped && <WarningNote>This picture is a different shape. Check the pins.</WarningNote>}

      {levels.length >= FLOORPLAN_MAX_PLANS ? (
        <p className="text-xs text-muted-foreground">A floorplan holds at most {FLOORPLAN_MAX_PLANS} levels.</p>
      ) : (levels.length === 0 || unused.length > 0) && (
        <Field>
          <FieldLabel htmlFor="floorplan-add">{levels.length === 0 ? 'Floorplan' : 'Add a level'}</FieldLabel>
          <select id="floorplan-add" className={SELECT_CLASS} value="" onChange={(e) => { if (e.target.value) onAdd(e.target.value) }}>
            <option value="">Choose a floorplan…</option>
            {options}
          </select>
        </Field>
      )}
      {plansError && <p className="text-sm text-destructive">Couldn't load the floorplans: {plansError}</p>}

      {canAdmin ? (
        <>
          <Upload room={levels.length < FLOORPLAN_MAX_PLANS} onAdd={onAdd} />
          <UnusedPlans plans={unused} savedLevels={savedLevels} uploadedOn={uploadedOn} />
        </>
      ) : (
        <p className="text-xs text-muted-foreground">Only an admin can upload or remove a floorplan.</p>
      )}
    </div>
  )
}

/** Uploads a package, and adds it as a level while the tile has `room`. */
function Upload({ room, onAdd }: { room: boolean; onAdd: (planId: string) => void }) {
  const [uploading, setUploading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  // As the tile is when the upload answers, not as it was when it started.
  const latest = useRef({ room, onAdd })
  useEffect(() => { latest.current = { room, onAdd } })

  const upload = async (e: ChangeEvent<HTMLInputElement>) => {
    const input = e.target
    const file = input.files?.[0]
    if (!file) return
    setUploading(true)
    setError(null)
    try {
      const { id } = await uploadFloorplan(file)
      if (latest.current.room) latest.current.onAdd(id)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'The upload failed')
    } finally {
      setUploading(false)
      // So the same file can be chosen again after it is corrected.
      input.value = ''
    }
  }

  return (
    <>
      <Field>
        <FieldLabel htmlFor="floorplan-upload">Upload a floorplan package (.zip)</FieldLabel>
        <Input id="floorplan-upload" type="file" accept=".zip,application/zip" disabled={uploading} onChange={(e) => { void upload(e) }} />
        <FieldDescription>
          {uploading ? 'Uploading…' : "Uploading and deleting happen at once. Save and Cancel don't undo them."}
        </FieldDescription>
      </Field>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    </>
  )
}

const UNUSED = "Floorplans this tile doesn't use"

/** Without this list nothing could delete a replaced plan. */
function UnusedPlans({ plans, savedLevels, uploadedOn }: {
  plans: FloorplanSummary[]
  savedLevels: string[]
  uploadedOn: (plan: FloorplanSummary) => string
}) {
  const [target, setTarget] = useState<FloorplanSummary | null>(null)
  const [confirming, setConfirming] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const remove = async (id: string) => {
    setDeleting(true)
    setError(null)
    try {
      await deleteFloorplan(id)
      setConfirming(false)
    } catch (err) {
      // The server names the pages that still use the plan. It judges the
      // saved tile, so one just taken off it is refused until the save.
      const message = err instanceof Error ? err.message : 'The delete failed'
      const unsaved = err instanceof ApiError && err.status === 409 && savedLevels.includes(id)
      setError(unsaved ? `${message} This tile uses it until you save.` : message)
    } finally {
      setDeleting(false)
    }
  }

  return (
    <>
      {plans.length > 0 && (
        <ResourceList label={UNUSED} header={UNUSED}>
          {plans.map((p) => (
            <li key={p.id} className="flex min-w-0 items-center gap-2 px-3 py-1.5">
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm">{p.name}</p>
                <p className="text-xs text-muted-foreground">Uploaded {uploadedOn(p)}</p>
              </div>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                aria-label={`Delete ${p.name}, uploaded ${uploadedOn(p)}`}
                onClick={() => { setTarget(p); setError(null); setConfirming(true) }}
              >
                Delete
              </Button>
            </li>
          ))}
        </ResourceList>
      )}
      <ConfirmDelete
        open={confirming}
        onOpenChange={setConfirming}
        title={`Delete ${target?.name ?? 'floorplan'}?`}
        description="The picture is removed at once. To use it again, upload the package again."
        deleting={deleting}
        onConfirm={() => { if (target) void remove(target.id) }}
      >
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      </ConfirmDelete>
    </>
  )
}
