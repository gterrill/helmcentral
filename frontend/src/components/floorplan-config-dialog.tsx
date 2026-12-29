import { ArrowDown, ArrowUp, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState, type ChangeEvent, type KeyboardEvent, type MouseEvent, type PointerEvent, type RefObject } from 'react'

import { EquipmentPicker, SELECT_CLASS } from '@/components/equipment-picker'
import { Dot } from '@/components/floorplan-picture'
import { ConfirmDelete } from '@/components/patterns'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldContent, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { deleteFloorplan, uploadFloorplan, useFloorplans } from '@/hooks/use-floorplans'
import { useTileSave } from '@/hooks/use-tile-save'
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
import {
  containedRect, defaultPin, dragLabel, dragPin, floorplanPictureUrl, labelSide, nearestPin, nudgePin, pictureFraction, tapFraction,
  type FloorplanSummary,
} from '@/lib/floorplan'
import { bindReading } from '@/lib/floorplan-readings'
import { SOURCE_KINDS, SOURCE_KIND_NOUNS, type SourceKind } from '@/lib/vessel-settings'
import { cn } from '@/lib/utils'

/** The kinds of equipment with readings a floorplan can show. */
const KINDS = SOURCE_KINDS.filter((k) => k !== 'ac' && k !== 'temperature' && k !== 'switch')

const blank: FloorplanWidgetConfig = { plans: [], readings: [] }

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
  const [height, setHeight] = useState<string | null>(null)
  const drag = useRef<Drag | null>(null)
  const { saving, error: saveError, run } = useTileSave(widget.id)
  const { plans, error: plansError } = useFloorplans()

  // The one level the tile draws, and the dialog places pins on.
  const planId: string | undefined = config.plans[0]
  // The level its pins are on. Kept while no plan is chosen, so that choosing
  // one again carries them over.
  const pinnedLevel = useRef(planId)
  const plan = plans?.find((p) => p.id === planId)
  // A pin can't be saved on a plan the tile doesn't list: its reading goes to the column.
  const kept: FloorplanWidgetConfig = {
    ...config,
    readings: config.readings.map((r) => (r.pin && !config.plans.includes(r.pin.plan) ? { ...r, pin: null } : r)),
  }
  const reading = selected === null ? undefined : config.readings[selected]
  const pin = reading?.pin ?? null

  const heightText = height ?? (pin ? String(Math.round(pin.label_y * 100)) : '')
  const heightValue = heightText.trim() === '' ? NaN : Number(heightText) / 100
  const heightOk = !pin || (heightValue >= FLOORPLAN_LABEL_Y_MIN && heightValue <= FLOORPLAN_LABEL_Y_MAX)
  const canSave = heightOk && isValidFloorplanConfig(kept)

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

  // Swapping the plan keeps the pins: they move to the new one.
  const choosePlan = (id: string) => {
    const from = pinnedLevel.current
    if (id) pinnedLevel.current = id
    setConfig((prev) => ({
      ...prev,
      plans: id ? [id] : [],
      readings: id ? prev.readings.map((r) => (r.pin && r.pin.plan === from ? { ...r, pin: { ...r.pin, plan: id } } : r)) : prev.readings,
    }))
    setPlacing(false)
  }

  const handleSave = () => {
    if (!canSave) return
    void run(() => onSave({ ...kept, readings: kept.readings.map((r) => ({ ...r, label: r.label.trim() })) }))
  }

  const full = config.readings.length >= FLOORPLAN_MAX_READINGS
  const names = config.readings.map((r) => bindReading(r, ctx).name)
  const unused = FLOORPLAN_BUILTINS.filter((b) => !config.readings.some((r) => r.builtin === b.id))

  return (
    <Dialog
      open
      onOpenChange={(open, details) => {
        if (open) return
        // Escape undoes a drag or leaves placing first, not the dialog.
        const escape = details?.reason === 'escape-key'
        // Held down, the key that undid a drag must not go on to close the dialog.
        if (escape && details.event.repeat) return
        if (escape && drag.current) callOff(drag, (start) => patchSelected({ pin: start }))
        else if (escape && placing) setPlacing(false)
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
            planId={planId ?? ''}
            canAdmin={canAdmin}
            onChoose={choosePlan}
          />

          <Field orientation="horizontal">
            <Switch
              id="floorplan-security"
              aria-describedby="floorplan-security-help"
              checked={config.security_switch ?? false}
              onCheckedChange={(checked) => setConfig((prev) => ({ ...prev, security_switch: checked }))}
            />
            <FieldContent>
              <FieldLabel htmlFor="floorplan-security">Show the security alarm switch</FieldLabel>
              <FieldDescription id="floorplan-security-help">Off, Aboard and Away, at the top of the readings.</FieldDescription>
            </FieldContent>
          </Field>

          <section className="flex flex-col gap-3" aria-label="Readings">
            <h3 className="text-sm font-medium">Readings</h3>
            {config.readings.length > 0 && (
              <ul className="flex flex-col gap-1">
                {config.readings.map((r, i) => {
                  const name = names[i]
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
                        setHeight(text)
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
              pins={config.readings.flatMap((r, i) => (r.pin?.plan === planId ? [{ index: i, pin: r.pin!, name: names[i] }] : []))}
              selected={selected}
              placing={placing}
              drag={drag}
              onPlace={(next) => patchSelected({ pin: next })}
              onTapped={() => setPlacing(false)}
              onSelect={(index) => { if (index !== selected) select(index) }}
              // What was typed would otherwise stay in the field, and could keep Save off.
              onLabelDrag={() => setHeight(null)}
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
  const [deleteError, setDeleteError] = useState<string | null>(null)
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
      // The server names the pages that still use the plan.
      setDeleteError(err instanceof Error ? err.message : 'The delete failed')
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
        {deleteError && <p role="alert" className="text-sm text-destructive">{deleteError}</p>}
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

function Preview({ plan, pins, selected, placing, drag, onPlace, onTapped, onSelect, onLabelDrag }: {
  plan: FloorplanSummary
  pins: { index: number; pin: FloorplanPin; name: string }[]
  selected: number | null
  placing: boolean
  drag: RefObject<Drag | null>
  onPlace: (pin: FloorplanPin) => void
  onTapped: () => void
  onSelect: (index: number) => void
  onLabelDrag: () => void
}) {
  const ref = useRef<HTMLDivElement>(null)
  const down = useRef<{ id: number; x: number; y: number } | null>(null)
  const [w, h] = plan.size
  const chosen = pins.find((p) => p.index === selected)
  const pin = chosen?.pin

  // So the arrow keys work straight after Place on picture.
  useEffect(() => {
    if (placing) ref.current?.focus()
  }, [placing])

  const selectAt = (clientX: number, clientY: number) => {
    const box = ref.current!.getBoundingClientRect()
    const nearest = nearestPin(pins.map((p) => p.pin), clientX, clientY, box, plan.size)
    if (nearest !== null) onSelect(pins[nearest].index)
  }

  const pointerUp = (e: PointerEvent<HTMLDivElement>) => {
    const start = down.current
    down.current = null
    // A drag is a scroll of the dialog, not a tap. A second finger mid-drag does nothing.
    if (drag.current || !start || start.id !== e.pointerId || Math.hypot(e.clientX - start.x, e.clientY - start.y) > 10) return
    if (!placing) {
      selectAt(e.clientX, e.clientY)
      return
    }
    const at = tapFraction(e.clientX, e.clientY, e.currentTarget.getBoundingClientRect(), plan.size)
    if (!at) return
    onPlace(pin ? { ...pin, ...at } : { ...defaultPin(at.x, at.y), plan: plan.id })
    onTapped()
  }

  const keyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (!pin && !placing) return
    const next = nudgePin(pin ?? { ...defaultPin(0.5, 0.5), plan: plan.id }, e.key)
    if (!next) return
    e.preventDefault()
    if (!drag.current) onPlace(next)
  }

  let label = 'Picture. Tap a pin to select it.'
  if (placing) label = 'Picture. Tap to place, or use the arrow keys.'
  else if (pin) label = 'Picture. Tap a pin to select it, or move the selected one with the arrow keys.'

  return (
    <div className="flex flex-col gap-1">
      <div className="mx-auto w-full" style={{ maxWidth: `${(20 * w) / h}rem` }}>
        <div
          ref={ref}
          data-testid="floorplan-preview"
          role="group"
          aria-label={label}
          tabIndex={0}
          onPointerDown={(e) => { down.current = { id: e.pointerId, x: e.clientX, y: e.clientY } }}
          onPointerUp={pointerUp}
          onPointerCancel={() => { down.current = null }}
          onKeyDown={keyDown}
          className={cn('relative w-full rounded-md focus-visible:outline-2 focus-visible:outline-ring', placing && 'cursor-crosshair ring-2 ring-primary')}
          // Room above and below for a label at -15% or 115%: that share of the
          // picture's height and half a label. A margin's percentage is of the width.
          style={{ aspectRatio: `${w} / ${h}`, margin: `calc(${(-FLOORPLAN_LABEL_Y_MIN * 100 * h) / w}% + 1.375rem) 0` }}
        >
          <img src={floorplanPictureUrl(plan, false)} alt={plan.name} draggable={false} className="absolute inset-0 size-full object-contain [image-orientation:none]" />
          {chosen && (
            <span
              aria-hidden="true"
              className="pointer-events-none absolute w-px -translate-x-1/2 bg-foreground/60"
              style={{
                left: `${chosen.pin.x * 100}%`,
                top: `${Math.min(chosen.pin.y, chosen.pin.label_y) * 100}%`,
                height: `${Math.abs(chosen.pin.label_y - chosen.pin.y) * 100}%`,
              }}
            />
          )}
          {pins.map(({ index, pin: p }) => (
            <Dot
              key={index}
              left={`${p.x * 100}%`}
              top={`${p.y * 100}%`}
              className={cn('pointer-events-none', index === selected && 'bg-primary ring-2 ring-primary')}
            />
          ))}
          {/* Every name at once covers the neighbouring pins. */}
          {chosen && (
            <SelectedPin
              key={`${plan.id}:${chosen.index}:${placing}`}
              pin={chosen.pin}
              name={chosen.name}
              size={plan.size}
              draggable={!placing}
              picture={ref}
              drag={drag}
              onDrag={onPlace}
              onLabelDrag={onLabelDrag}
              onTap={selectAt}
            />
          )}
        </div>
      </div>
      {placing && <p role="status" className="text-xs text-muted-foreground">Tap the picture, or nudge with the arrow keys.</p>}
      {!placing && chosen && <p className="text-xs text-muted-foreground">Drag the pin or its label. Tap another pin to select it.</p>}
    </div>
  )
}

/** A press on the selected pin or its label, which becomes a drag once it moves. */
interface Drag {
  id: number
  part: 'pin' | 'label'
  /** The pin as it was, for a drag that is called off. */
  start: FloorplanPin
  /** From the pointer to the thing dragged, as fractions of the picture, so nothing jumps. */
  dx: number
  dy: number
  downX: number
  downY: number
  moved: boolean
  side: FloorplanPin['side']
  flipped: boolean
}

/** Ends a drag, putting the pin back where it started if it had moved. */
function callOff(drag: RefObject<Drag | null>, restore: (start: FloorplanPin) => void) {
  const d = drag.current
  drag.current = null
  if (d?.moved) restore(d.start)
}

/** Pixels a press moves before it is a drag. */
const DRAG_SLOP = 5

/** The selected reading's name and, while `draggable`, the handles that move it and its pin. */
function SelectedPin({ pin, name, size, draggable, picture, drag, onDrag, onLabelDrag, onTap }: {
  pin: FloorplanPin
  name: string
  size: [number, number]
  draggable: boolean
  picture: RefObject<HTMLDivElement | null>
  drag: RefObject<Drag | null>
  onDrag: (pin: FloorplanPin) => void
  onLabelDrag: () => void
  onTap: (clientX: number, clientY: number) => void
}) {
  // A drag doesn't outlive its handles.
  useEffect(() => () => { drag.current = null }, [drag])

  const handlers = (part: Drag['part']) => ({
    onPointerDown: (e: PointerEvent<HTMLElement>) => {
      e.stopPropagation()
      if (e.button !== 0 || drag.current) return
      const at = pictureFraction(e.clientX, e.clientY, picture.current!.getBoundingClientRect(), size)
      if (!at) return
      e.preventDefault()
      // So the arrow keys still move the pin afterwards.
      picture.current!.focus({ preventScroll: true })
      e.currentTarget.setPointerCapture?.(e.pointerId)
      drag.current = {
        id: e.pointerId, part, start: pin,
        dx: pin.x - at.x, dy: (part === 'pin' ? pin.y : pin.label_y) - at.y,
        downX: e.clientX, downY: e.clientY, moved: false, side: pin.side, flipped: false,
      }
    },
    onPointerMove: (e: PointerEvent<HTMLElement>) => {
      const d = drag.current
      if (!d || d.id !== e.pointerId) return
      if (!d.moved) {
        if (Math.hypot(e.clientX - d.downX, e.clientY - d.downY) < DRAG_SLOP) return
        d.moved = true
        if (d.part === 'label') onLabelDrag()
      }
      const box = picture.current!.getBoundingClientRect()
      const at = pictureFraction(e.clientX, e.clientY, box, size)
      if (!at) return
      if (d.part === 'pin') {
        onDrag(dragPin(d.start, at.x + d.dx, at.y + d.dy))
        return
      }
      const drawn = containedRect(box.width, box.height, size)
      const line = box.left + drawn.left + d.start.x * drawn.width
      // A label near the picture's edge is drawn across its own line, and may be
      // grabbed there: until it has changed side, the slack runs from the grab.
      const from = d.flipped ? line : (d.side === 'right' ? Math.min : Math.max)(line, d.downX)
      const side = labelSide(d.side, e.clientX, from)
      if (side !== d.side) {
        d.side = side
        d.flipped = true
      }
      onDrag(dragLabel({ ...d.start, side }, at.y + d.dy))
    },
    onPointerUp: (e: PointerEvent<HTMLElement>) => {
      e.stopPropagation()
      const d = drag.current
      if (!d || d.id !== e.pointerId) return
      drag.current = null
      // A tap on a handle may be meant for a dot underneath it.
      if (!d.moved) onTap(e.clientX, e.clientY)
    },
    onPointerCancel: (e: PointerEvent<HTMLElement>) => cancel(e.pointerId),
    onLostPointerCapture: (e: PointerEvent<HTMLElement>) => {
      // A finger is first captured by what it landed on, which reports losing it to the handle.
      if (e.target === e.currentTarget) cancel(e.pointerId)
    },
    // A long press on a phone opens a menu over the drag.
    onContextMenu: (e: MouseEvent) => e.preventDefault(),
  })

  function cancel(pointerId: number) {
    if (drag.current?.id === pointerId) callOff(drag, onDrag)
  }

  const HANDLE = 'cursor-grab touch-none select-none active:cursor-grabbing'
  const right = pin.side === 'right'

  return (
    <>
      {/* A row the picture's width: the label starts at its line, and only near an edge is pushed back across it. */}
      <div
        aria-hidden="true"
        className={cn('pointer-events-none absolute inset-x-0 flex h-11 -translate-y-1/2', !right && 'flex-row-reverse')}
        style={{ top: `${pin.label_y * 100}%` }}
      >
        <span style={{ flex: `0 1 calc(${(right ? pin.x : 1 - pin.x) * 100}% + 2px)` }} />
        <div
          data-testid={draggable ? 'label-handle' : undefined}
          className={cn('flex max-w-48 min-w-14 items-center', !right && 'justify-end', draggable && cn('pointer-events-auto', HANDLE))}
          // Shrinks long before the gap does, so a long name is cut short rather than moved.
          style={{ flex: '0 10000 auto' }}
          {...(draggable ? handlers('label') : {})}
        >
          <span className="truncate rounded-md bg-card px-1.5 py-0.5 text-xs">{name}</span>
        </div>
      </div>
      {draggable && (
        <div
          aria-hidden="true"
          data-testid="pin-handle"
          className={cn('absolute z-10 size-11 -translate-x-1/2 -translate-y-1/2 rounded-full', HANDLE)}
          style={{ left: `${pin.x * 100}%`, top: `${pin.y * 100}%` }}
          {...handlers('pin')}
        />
      )}
    </>
  )
}
