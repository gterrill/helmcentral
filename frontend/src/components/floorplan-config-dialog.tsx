import { ArrowDown, ArrowUp, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState, type ChangeEvent, type KeyboardEvent, type PointerEvent } from 'react'

import { EquipmentPicker } from '@/components/equipment-picker'
import { ConfirmDelete } from '@/components/patterns'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { deleteFloorplan, uploadFloorplan, useFloorplans } from '@/hooks/use-floorplans'
import { useTileSave } from '@/hooks/use-tile-save'
import { ApiError } from '@/lib/api-query'
import {
  FLOORPLAN_BUILTINS,
  FLOORPLAN_LABEL_MAX_LENGTH,
  FLOORPLAN_LABEL_Y_MAX,
  FLOORPLAN_LABEL_Y_MIN,
  FLOORPLAN_MAX_READINGS,
  isValidFloorplanConfig,
  type DashboardLayoutItem,
  type FloorplanBuiltin,
  type FloorplanPin,
  type FloorplanReading,
  type FloorplanWidgetConfig,
} from '@/lib/dashboard-widgets'
import { itemSource, ownSource } from '@/lib/equipment-sources'
import { findItem, profileOf, type EquipmentTileContext } from '@/lib/equipment-tiles'
import { defaultPin, floorplanPictureUrl, nudgePin, tapFraction, type FloorplanSummary } from '@/lib/floorplan'
import { bindReading } from '@/lib/floorplan-readings'
import { SOURCE_KINDS, SOURCE_KIND_NOUNS, type SourceKind } from '@/lib/vessel-settings'
import { cn } from '@/lib/utils'

const SELECT_CLASS = 'h-9 w-full rounded-md border bg-transparent px-3 text-sm'

/** The kinds of equipment with readings a floorplan can show. */
const KINDS = SOURCE_KINDS.filter((k) => k !== 'ac' && k !== 'temperature' && k !== 'switch')

const blank: FloorplanWidgetConfig = { plan_id: '', readings: [] }

interface FloorplanConfigDialogProps {
  widget: DashboardLayoutItem | null
  ctx: EquipmentTileContext
  /** Only an admin may upload or remove a plan. */
  canAdmin: boolean
  onCancel: () => void
  onSave: (config: FloorplanWidgetConfig) => void | Promise<void>
}

export function FloorplanConfigDialog({ widget, ...rest }: FloorplanConfigDialogProps) {
  // Nothing inside is mounted, or asks the server anything, while closed.
  if (!widget) return null
  return <OpenDialog key={widget.id} widget={widget} {...rest} />
}

function OpenDialog({ widget, ctx, canAdmin, onCancel, onSave }: FloorplanConfigDialogProps & { widget: DashboardLayoutItem }) {
  const [config, setConfig] = useState<FloorplanWidgetConfig>(() => structuredClone(widget.floorplan ?? blank))
  const [selected, setSelected] = useState<number | null>(config.readings.length > 0 ? 0 : null)
  const [placing, setPlacing] = useState(false)
  // The label height as typed, so "-" and an out of range figure can be seen.
  const [height, setHeight] = useState<{ index: number; text: string } | null>(null)
  const { saving, error: saveError, run } = useTileSave(widget.id)
  const { plans, error: plansError } = useFloorplans()

  const plan = plans?.find((p) => p.id === config.plan_id)
  const reading = selected === null ? undefined : config.readings[selected]
  const pin = reading?.pin ?? null

  const heightText = height && height.index === selected ? height.text : pin ? String(Math.round(pin.label_y * 100)) : ''
  const heightValue = heightText.trim() === '' ? NaN : Number(heightText) / 100
  const heightOk = !pin || (heightValue >= FLOORPLAN_LABEL_Y_MIN && heightValue <= FLOORPLAN_LABEL_Y_MAX)
  const canSave = heightOk && isValidFloorplanConfig(config)

  const setReadings = (readings: FloorplanReading[]) => setConfig((prev) => ({ ...prev, readings }))
  const patchSelected = (patch: Partial<FloorplanReading>) =>
    setConfig((prev) => ({ ...prev, readings: prev.readings.map((r, i) => (i === selected ? { ...r, ...patch } : r)) }))
  const select = (index: number | null) => {
    setSelected(index)
    setPlacing(false)
    setHeight(null)
  }
  const add = (next: FloorplanReading) => {
    setReadings([...config.readings, next])
    select(config.readings.length)
  }
  const move = (from: number, by: number) => {
    const next = [...config.readings]
    const [moved] = next.splice(from, 1)
    next.splice(from + by, 0, moved)
    setReadings(next)
    select(from + by)
  }
  const remove = (index: number) => {
    setReadings(config.readings.filter((_, i) => i !== index))
    select(null)
  }

  const handleSave = () => {
    if (!canSave) return
    void run(() => onSave({ ...config, readings: config.readings.map((r) => ({ ...r, label: r.label.trim() })) }))
  }

  const full = config.readings.length >= FLOORPLAN_MAX_READINGS
  const unused = FLOORPLAN_BUILTINS.filter((b) => !config.readings.some((r) => r.builtin === b.id))

  return (
    <Dialog
      open
      onOpenChange={(open, details) => {
        if (open) return
        // Escape leaves placing first, not the dialog.
        if (placing && details?.reason === 'escape-key') setPlacing(false)
        else onCancel()
      }}
    >
      <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Floorplan</DialogTitle>
          <DialogDescription>A picture of the boat with readings on it.</DialogDescription>
        </DialogHeader>

        <div className="flex min-w-0 flex-col gap-4">
          <PlanSection
            plans={plans}
            plansError={plansError}
            planId={config.plan_id}
            canAdmin={canAdmin}
            onChoose={(planId) => { setConfig((prev) => ({ ...prev, plan_id: planId })); setPlacing(false) }}
          />

          <section className="flex flex-col gap-3" aria-label="Readings">
            <h3 className="text-sm font-medium">Readings</h3>
            {config.readings.length > 0 && (
              <ul className="flex flex-col gap-1">
                {config.readings.map((r, i) => {
                  const name = bindReading(r, ctx).name
                  return (
                    <li key={i} className="flex min-w-0 items-center gap-1">
                      <button
                        type="button"
                        aria-pressed={i === selected}
                        onClick={() => select(i)}
                        className={cn('flex min-w-0 flex-1 items-center justify-between gap-2 rounded-md border px-3 py-1.5 text-left text-sm', i === selected && 'border-primary bg-muted')}
                      >
                        <span className="truncate">{name}</span>
                        <span className="shrink-0 text-xs text-muted-foreground">{r.pin ? 'On picture' : 'In column'}</span>
                      </button>
                      <Button type="button" variant="ghost" size="icon" aria-label={`Move ${name} up`} disabled={i === 0} onClick={() => move(i, -1)}><ArrowUp /></Button>
                      <Button type="button" variant="ghost" size="icon" aria-label={`Move ${name} down`} disabled={i === config.readings.length - 1} onClick={() => move(i, 1)}><ArrowDown /></Button>
                      <Button type="button" variant="ghost" size="icon" aria-label={`Remove ${name}`} onClick={() => remove(i)}><Trash2 /></Button>
                    </li>
                  )
                })}
              </ul>
            )}

            {full ? (
              <p className="text-xs text-muted-foreground">A floorplan holds at most {FLOORPLAN_MAX_READINGS} readings.</p>
            ) : (
              <>
                <Field>
                  <FieldLabel htmlFor="floorplan-builtin">Add a built-in reading</FieldLabel>
                  <select
                    id="floorplan-builtin"
                    className={SELECT_CLASS}
                    value=""
                    onChange={(e) => {
                      if (e.target.value) add({ kind: 'builtin', builtin: e.target.value as FloorplanBuiltin, label: '', pin: null })
                    }}
                  >
                    <option value="">Choose a reading…</option>
                    {unused.map((b) => <option key={b.id} value={b.id}>{b.label}</option>)}
                  </select>
                </Field>
                <AddEquipmentReading ctx={ctx} onAdd={add} />
              </>
            )}
          </section>

          {reading && (
            <section className="flex flex-col gap-3 rounded-md border border-border p-3" aria-label="Selected reading">
              <Field>
                <FieldLabel htmlFor="floorplan-label">Name (optional)</FieldLabel>
                <Input
                  id="floorplan-label"
                  value={reading.label}
                  maxLength={FLOORPLAN_LABEL_MAX_LENGTH}
                  placeholder={bindReading({ ...reading, label: '' }, ctx).name}
                  onChange={(e) => patchSelected({ label: e.target.value })}
                />
              </Field>
              <div className="flex flex-wrap gap-2">
                <Button type="button" variant="outline" disabled={!plan} onClick={() => setPlacing((on) => !on)}>
                  {placing ? 'Done placing' : 'Place on picture'}
                </Button>
                {pin && (
                  <Button type="button" variant="ghost" onClick={() => { patchSelected({ pin: null }); setPlacing(false); setHeight(null) }}>
                    Move to column
                  </Button>
                )}
              </div>
              {pin && (
                <div className="grid gap-3 sm:grid-cols-2">
                  <Field>
                    <FieldLabel htmlFor="floorplan-height">Label height (% of the picture)</FieldLabel>
                    <Input
                      id="floorplan-height"
                      type="number"
                      min={FLOORPLAN_LABEL_Y_MIN * 100}
                      max={FLOORPLAN_LABEL_Y_MAX * 100}
                      aria-invalid={!heightOk}
                      value={heightText}
                      onChange={(e) => {
                        const text = e.target.value
                        setHeight({ index: selected!, text })
                        const value = Number(text) / 100
                        if (text.trim() !== '' && value >= FLOORPLAN_LABEL_Y_MIN && value <= FLOORPLAN_LABEL_Y_MAX) {
                          patchSelected({ pin: { ...pin, label_y: value } })
                        }
                      }}
                    />
                    <FieldDescription>0 is the top of the picture, 100 the bottom. -15 to 115.</FieldDescription>
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="floorplan-side">Label side</FieldLabel>
                    <select
                      id="floorplan-side"
                      className={SELECT_CLASS}
                      value={pin.side}
                      onChange={(e) => patchSelected({ pin: { ...pin, side: e.target.value as FloorplanPin['side'] } })}
                    >
                      <option value="left">Left</option>
                      <option value="right">Right</option>
                    </select>
                  </Field>
                </div>
              )}
            </section>
          )}

          {plan && (
            <Preview
              plan={plan}
              pins={config.readings.flatMap((r, i) => (r.pin ? [{ index: i, pin: r.pin, name: bindReading(r, ctx).name }] : []))}
              selected={selected}
              placing={placing}
              pin={pin}
              canPlace={reading !== undefined}
              onPlace={(next) => patchSelected({ pin: next })}
              onTapped={() => setPlacing(false)}
            />
          )}
        </div>

        <DialogFooter>
          {saveError && <p role="alert" className="mr-auto text-sm text-destructive">{saveError}</p>}
          <Button variant="ghost" onClick={onCancel}>Cancel</Button>
          <Button disabled={!canSave || saving} onClick={handleSave}>{saving ? 'Saving…' : 'Save'}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function PlanSection({ plans, plansError, planId, canAdmin, onChoose }: {
  plans: FloorplanSummary[] | null
  plansError: string | null
  planId: string
  canAdmin: boolean
  onChoose: (planId: string) => void
}) {
  const [uploading, setUploading] = useState(false)
  const [uploadError, setUploadError] = useState<string | null>(null)
  const [confirming, setConfirming] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [deleteError, setDeleteError] = useState<{ message: string; pages: string[] } | null>(null)
  const plan = plans?.find((p) => p.id === planId)

  const upload = async (e: ChangeEvent<HTMLInputElement>) => {
    const input = e.target
    const file = input.files?.[0]
    if (!file) return
    setUploading(true)
    setUploadError(null)
    try {
      onChoose((await uploadFloorplan(file)).id)
    } catch (err) {
      setUploadError(err instanceof Error ? err.message : 'The upload failed')
    } finally {
      setUploading(false)
      // So the same file can be chosen again after it is corrected.
      input.value = ''
    }
  }

  const remove = async () => {
    setDeleting(true)
    setDeleteError(null)
    try {
      await deleteFloorplan(planId)
      setConfirming(false)
      onChoose('')
    } catch (err) {
      const body = err instanceof ApiError ? (err.body as { pages?: string[] } | undefined) : undefined
      setDeleteError({ message: err instanceof Error ? err.message : 'The delete failed', pages: body?.pages ?? [] })
    } finally {
      setDeleting(false)
    }
  }

  return (
    <section className="flex flex-col gap-3">
      <Field>
        <FieldLabel htmlFor="floorplan-plan">Floorplan</FieldLabel>
        <select id="floorplan-plan" className={SELECT_CLASS} value={planId} onChange={(e) => onChoose(e.target.value)}>
          <option value="">Choose a floorplan…</option>
          {planId !== '' && !plan && <option value={planId}>Floorplan not found</option>}
          {plans?.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
        </select>
        {plansError && <FieldDescription className="text-destructive">Couldn't load the floorplans: {plansError}</FieldDescription>}
        {plan && plan.light_count > 0 && <FieldDescription>The lights in this package aren't shown yet.</FieldDescription>}
      </Field>

      {canAdmin ? (
        <>
          <Field>
            <FieldLabel htmlFor="floorplan-upload">Upload a floorplan package (.zip)</FieldLabel>
            <Input id="floorplan-upload" type="file" accept=".zip,application/zip" disabled={uploading} onChange={(e) => { void upload(e) }} />
            <FieldDescription>
              {uploading ? 'Uploading…' : "Uploading and deleting happen at once. Save and Cancel don't undo them."}
            </FieldDescription>
          </Field>
          {uploadError && <p role="alert" className="text-sm text-destructive">{uploadError}</p>}
          {plan && (
            <Button type="button" variant="ghost" className="w-fit" onClick={() => { setDeleteError(null); setConfirming(true) }}>
              <Trash2 data-icon="inline-start" />
              Delete floorplan
            </Button>
          )}
        </>
      ) : (
        <p className="text-xs text-muted-foreground">Only an admin can upload or remove a floorplan.</p>
      )}

      <ConfirmDelete
        open={confirming}
        onOpenChange={setConfirming}
        title={`Delete ${plan?.name ?? 'floorplan'}?`}
        description="The picture is removed at once. To use it again, upload the package again."
        deleting={deleting}
        onConfirm={() => { void remove() }}
      >
        {deleteError && (
          <div role="alert" className="text-sm text-destructive">
            <p>{deleteError.message}</p>
            {deleteError.pages.length > 0 && (
              <ul className="list-disc pl-5">
                {deleteError.pages.map((page) => <li key={page}>{page}</li>)}
              </ul>
            )}
          </div>
        )}
      </ConfirmDelete>
    </section>
  )
}

/** An item's measures: its own source's from the profile, and its tank's level. */
function AddEquipmentReading({ ctx, onAdd }: { ctx: EquipmentTileContext; onAdd: (reading: FloorplanReading) => void }) {
  const [kind, setKind] = useState<SourceKind | ''>('')
  const [itemId, setItemId] = useState('')
  const [suffix, setSuffix] = useState('')

  const item = findItem(ctx, itemId)
  const tank = item ? itemSource(item, 'tank') !== '' : false
  const measures = item
    ? [
        ...(tank ? [{ value: 'currentLevel', label: 'Level' }] : []),
        ...(ownSource(item) ? (profileOf(ctx, item)?.gauges ?? []) : [])
          .filter((g) => !(tank && g.path_suffix === 'currentLevel'))
          .map((g) => ({ value: g.path_suffix, label: g.label })),
      ]
    : []

  return (
    <div className="flex flex-col gap-3">
      <Field>
        <FieldLabel htmlFor="floorplan-kind">Equipment type</FieldLabel>
        <select
          id="floorplan-kind"
          className={SELECT_CLASS}
          value={kind}
          onChange={(e) => { setKind(e.target.value as SourceKind | ''); setItemId(''); setSuffix('') }}
        >
          <option value="">Add an equipment reading…</option>
          {KINDS.map((k) => <option key={k} value={k}>{SOURCE_KIND_NOUNS[k].replace(/^./, (c) => c.toUpperCase())}</option>)}
        </select>
      </Field>
      {kind !== '' && (
        <EquipmentPicker idPrefix="floorplan" label="Equipment" kind={kind} value={itemId} ctx={ctx} onChange={(id) => { setItemId(id); setSuffix('') }} />
      )}
      {item && (
        <Field>
          <FieldLabel htmlFor="floorplan-measure">Measure</FieldLabel>
          <select id="floorplan-measure" className={SELECT_CLASS} value={suffix} onChange={(e) => setSuffix(e.target.value)}>
            <option value="">Choose a measure…</option>
            {measures.map((m) => <option key={m.value} value={m.value}>{m.label}</option>)}
          </select>
          {measures.length === 0 && (
            <FieldDescription>{item.name} has no measures yet. Give it a profile in Inventory.</FieldDescription>
          )}
        </Field>
      )}
      {suffix !== '' && (
        <Button
          type="button"
          variant="secondary"
          className="w-fit"
          onClick={() => {
            onAdd({ kind: 'equipment', equipment_id: itemId, suffix, label: '', pin: null })
            setKind('')
            setItemId('')
            setSuffix('')
          }}
        >
          Add reading
        </Button>
      )}
    </div>
  )
}

function Preview({ plan, pins, selected, placing, pin, canPlace, onPlace, onTapped }: {
  plan: FloorplanSummary
  pins: { index: number; pin: FloorplanPin; name: string }[]
  selected: number | null
  placing: boolean
  pin: FloorplanPin | null
  canPlace: boolean
  onPlace: (pin: FloorplanPin) => void
  onTapped: () => void
}) {
  const ref = useRef<HTMLDivElement>(null)
  const down = useRef<{ id: number; x: number; y: number } | null>(null)
  const [w, h] = plan.size

  // So the arrow keys work straight after Place on picture.
  useEffect(() => {
    if (placing) ref.current?.focus()
  }, [placing])

  const pointerUp = (e: PointerEvent<HTMLDivElement>) => {
    const start = down.current
    down.current = null
    // A drag is a scroll of the dialog, not a tap.
    if (!placing || !start || start.id !== e.pointerId || Math.hypot(e.clientX - start.x, e.clientY - start.y) > 10) return
    const at = tapFraction(e.clientX, e.clientY, e.currentTarget.getBoundingClientRect(), plan.size)
    if (!at) return
    onPlace(pin ? { ...pin, ...at } : defaultPin(at.x, at.y))
    onTapped()
  }

  const keyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (!canPlace || (!pin && !placing)) return
    const next = nudgePin(pin ?? defaultPin(0.5, 0.5), e.key)
    if (!next) return
    e.preventDefault()
    onPlace(next)
  }

  return (
    <div className="flex flex-col gap-1">
      <div
        ref={ref}
        data-testid="floorplan-preview"
        role="group"
        aria-label="Picture. Tap to place, or use the arrow keys."
        tabIndex={0}
        onPointerDown={(e) => { down.current = { id: e.pointerId, x: e.clientX, y: e.clientY } }}
        onPointerUp={pointerUp}
        onPointerCancel={() => { down.current = null }}
        onKeyDown={keyDown}
        className={cn('relative mx-auto w-full rounded-md focus-visible:outline-2 focus-visible:outline-ring', placing && 'cursor-crosshair ring-2 ring-primary')}
        style={{ aspectRatio: `${w} / ${h}`, maxWidth: `${(20 * w) / h}rem` }}
      >
        <img src={floorplanPictureUrl(plan, false)} alt={plan.name} draggable={false} className="absolute inset-0 size-full object-contain" />
        {pins.map(({ index, pin: p, name }) => (
          <span
            key={index}
            className="pointer-events-none absolute flex -translate-y-1/2 items-center gap-1"
            style={{ left: `${p.x * 100}%`, top: `${p.y * 100}%` }}
          >
            <span className={cn('size-2.5 shrink-0 -translate-x-1/2 rounded-full border border-background', index === selected ? 'bg-primary ring-2 ring-primary' : 'bg-gauge-primary')} />
            <span className="rounded-xs bg-card px-1 text-xs whitespace-nowrap">{name}</span>
          </span>
        ))}
      </div>
      {placing && <p role="status" className="text-xs text-muted-foreground">Tap the picture, or nudge with the arrow keys.</p>}
    </div>
  )
}
