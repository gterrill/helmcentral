import { ArrowDown, ArrowUp, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState, type KeyboardEvent, type MouseEvent, type PointerEvent, type RefObject } from 'react'

import { EquipmentPicker, SELECT_CLASS } from '@/components/equipment-picker'
import { FloorplanLevelsSection } from '@/components/floorplan-levels-section'
import { Dot } from '@/components/floorplan-picture'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldContent, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { useFloorplans } from '@/hooks/use-floorplans'
import { useTileSave } from '@/hooks/use-tile-save'
import { useVesselStateSelector } from '@/hooks/use-vessel-state'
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
import { distinctName } from '@/lib/floorplan-names'
import { bindReading } from '@/lib/floorplan-readings'
import { SOURCE_KINDS, SOURCE_KIND_NOUNS, type SourceKind } from '@/lib/vessel-settings'
import { selectTimeZone } from '@/lib/vessel-time'
import { cn } from '@/lib/utils'

/** The kinds of equipment with readings a floorplan can show. */
const KINDS = SOURCE_KINDS.filter((k) => k !== 'ac' && k !== 'temperature' && k !== 'switch')

const blank: FloorplanWidgetConfig = { plans: [], readings: [] }

const COLUMN_HOLDS = `The column holds at most ${FLOORPLAN_MAX_READINGS} readings`
const COLUMN_FULL = `${COLUMN_HOLDS}. Place one on a picture to make room.`

/** A pin can't be saved on a plan the tile doesn't list: its reading is in the column. */
function listedPinsOnly(config: FloorplanWidgetConfig): FloorplanWidgetConfig {
  const next = structuredClone(config)
  next.readings = next.readings.map((r) => (r.pin && !next.plans.includes(r.pin.plan) ? { ...r, pin: null } : r))
  return next
}

/** The list with the item at `from` moved `by` places. */
function moved<T>(list: readonly T[], from: number, by: number): T[] {
  const next = [...list]
  const [item] = next.splice(from, 1)
  next.splice(from + by, 0, item)
  return next
}

/** Whether two pictures' proportions differ by more than 1%. In whole numbers, so exactly 1% doesn't. */
const differentShape = (was: [number, number], now: [number, number]) =>
  Math.abs(now[0] * was[1] - now[1] * was[0]) * 100 > now[1] * was[0]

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
  const [config, setConfig] = useState<FloorplanWidgetConfig>(() => listedPinsOnly(widget.floorplan ?? blank))
  const [selected, setSelected] = useState<number | null>(config.readings.length > 0 ? 0 : null)
  // The level chosen for placing pins: the first reading's, or else the top one.
  const [chosenLevel, setChosenLevel] = useState<string | undefined>(config.readings[0]?.pin?.plan ?? config.plans[0])
  const [placing, setPlacing] = useState(false)
  // The label height as typed, so "-" and an out of range figure can be seen.
  const [height, setHeight] = useState<string | null>(null)
  // Why the last removal, or the last move of a reading, didn't happen.
  const [levelRefusal, setLevelRefusal] = useState<string | null>(null)
  const [readingRefusal, setReadingRefusal] = useState<string | null>(null)
  // What the last removal did, shown until the readings or the levels change again.
  const [removal, setRemoval] = useState<{ text: string; plans: string[]; readings: FloorplanReading[] } | null>(null)
  // By level: the size of the picture its pins were placed on, while that isn't
  // the level's own plan. Null where that plan was missing.
  const [pinShapes, setPinShapes] = useState<Record<string, [number, number] | null>>({})
  const drag = useRef<Drag | null>(null)
  const { saving, error: saveError, run } = useTileSave(widget.id)
  const { plans, error: plansError } = useFloorplans()
  const timeZone = useVesselStateSelector(selectTimeZone)

  const level = chosenLevel !== undefined && config.plans.includes(chosenLevel) ? chosenLevel : config.plans[0]
  const plan = plans?.find((p) => p.id === level)
  const several = config.plans.length > 1
  const tiled = plans?.filter((p) => config.plans.includes(p.id)) ?? []
  const levelName = (id: string) => {
    const found = tiled.find((p) => p.id === id)
    if (!found) return plans ? 'Floorplan not found' : 'Floorplan'
    return distinctName(found, tiled, timeZone)
  }
  const pinned = (id: string) => config.readings.filter((r) => r.pin?.plan === id).length
  const inColumn = config.readings.filter((r) => !r.pin).length
  const columnFull = inColumn >= FLOORPLAN_MAX_READINGS
  // With no floorplan there is nothing to place a reading on.
  const columnFullText = config.plans.length > 0 ? COLUMN_FULL : `${COLUMN_HOLDS}.`
  const placedOn = level === undefined ? null : pinShapes[level]
  const reshaped = !!placedOn && !!plan && pinned(plan.id) > 0 && differentShape(placedOn, plan.size)
  const reading = selected === null ? undefined : config.readings[selected]
  const pin = reading?.pin ?? null

  const heightText = height ?? (pin ? String(Math.round(pin.label_y * 100)) : '')
  const heightValue = heightText.trim() === '' ? NaN : Number(heightText) / 100
  const heightOk = !pin || (heightValue >= FLOORPLAN_LABEL_Y_MIN && heightValue <= FLOORPLAN_LABEL_Y_MAX)
  const canSave = heightOk && isValidFloorplanConfig(config)

  const whereIs = (r: FloorplanReading) => {
    if (!r.pin) return 'In column'
    if (!several || !plans) return 'On picture'
    return plans.some((p) => p.id === r.pin!.plan) ? `On ${levelName(r.pin.plan)}` : 'On a missing floorplan'
  }

  const setReadings = (readings: FloorplanReading[]) => setConfig((prev) => ({ ...prev, readings }))
  const patchSelected = (patch: Partial<FloorplanReading>) =>
    setConfig((prev) => ({ ...prev, readings: prev.readings.map((r, i) => (i === selected ? { ...r, ...patch } : r)) }))
  // `next` is the reading now selected; a pinned one brings its level with it.
  const select = (index: number | null, next?: FloorplanReading) => {
    setSelected(index)
    setPlacing(false)
    setHeight(null)
    setReadingRefusal(null)
    if (next?.pin) setChosenLevel(next.pin.plan)
  }
  const add = (next: FloorplanReading) => {
    setReadings([...config.readings, next])
    select(config.readings.length)
  }
  const move = (from: number, by: number) => {
    setReadings(moved(config.readings, from, by))
    select(from + by, config.readings[from])
  }
  const remove = (index: number) => {
    setReadings(config.readings.filter((_, i) => i !== index))
    select(null)
    setLevelRefusal(null)
  }

  const selectLevel = (id: string) => {
    setChosenLevel(id)
    setPlacing(false)
    setLevelRefusal(null)
    setReadingRefusal(null)
  }
  const addLevel = (id: string) => {
    setConfig((prev) => (prev.plans.includes(id) ? prev : { ...prev, plans: [...prev.plans, id] }))
    selectLevel(id)
  }
  const moveLevel = (from: number, by: number) => {
    setConfig((prev) => ({ ...prev, plans: moved(prev.plans, from, by) }))
    setLevelRefusal(null)
  }
  // The level's own picture is the one its pins are placed on again.
  const forgetShape = (id: string) =>
    setPinShapes((prev) => {
      if (!(id in prev)) return prev
      const next = { ...prev }
      delete next[id]
      return next
    })
  const removeLevel = (id: string) => {
    const count = pinned(id)
    const over = inColumn + count - FLOORPLAN_MAX_READINGS
    if (count > 0 && over > 0) {
      setLevelRefusal(`The column holds ${FLOORPLAN_MAX_READINGS} readings. Delete ${over} ${over === 1 ? 'reading' : 'readings'} first.`)
      return
    }
    const next = config.plans.filter((p) => p !== id)
    const readings = config.readings.map((r) => (r.pin?.plan === id ? { ...r, pin: null } : r))
    setConfig((prev) => ({ ...prev, plans: next, readings }))
    if (count > 0) {
      const from = plans?.some((p) => p.id === id) ? levelName(id) : 'the missing floorplan'
      const text = `${count} ${count === 1 ? 'reading' : 'readings'} from ${from} ${count === 1 ? 'is' : 'are'} now in the column.`
      setRemoval({ text, plans: next, readings })
    }
    forgetShape(id)
    if (level === id) selectLevel(next[Math.min(config.plans.indexOf(id), next.length - 1)])
    else setLevelRefusal(null)
    setHeight(null)
  }
  // The new plan takes the old one's place, and its pins.
  const replaceLevel = (from: string, to: string) => {
    const was = plans?.find((p) => p.id === from)?.size ?? null
    setPinShapes((prev) => {
      const next = { ...prev, [to]: from in prev ? prev[from] : was }
      delete next[from]
      return next
    })
    setConfig((prev) => ({
      ...prev,
      plans: prev.plans.map((p) => (p === from ? to : p)),
      readings: prev.readings.map((r) => (r.pin?.plan === from ? { ...r, pin: { ...r.pin, plan: to } } : r)),
    }))
    selectLevel(to)
  }

  const togglePlacing = () => {
    // A level takes no more pins than this; one already on it may still be moved.
    if (!placing && level !== undefined && pin?.plan !== level && pinned(level) >= FLOORPLAN_MAX_READINGS) {
      setReadingRefusal(`${levelName(level)} holds at most ${FLOORPLAN_MAX_READINGS} readings.`)
      return
    }
    setReadingRefusal(null)
    setPlacing((on) => !on)
  }
  const toColumn = () => {
    if (columnFull) {
      setReadingRefusal(columnFullText)
      return
    }
    patchSelected({ pin: null })
    setPlacing(false)
    setHeight(null)
    setReadingRefusal(null)
  }
  const place = (next: FloorplanPin) => {
    if (pin?.plan !== next.plan) setHeight(null)
    patchSelected({ pin: next })
  }

  const handleSave = () => {
    if (!canSave) return
    void run(() => onSave({ ...config, readings: config.readings.map((r) => ({ ...r, label: r.label.trim() })) }))
  }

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
        if (escape && drag.current) callOff(drag, place)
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
          <FloorplanLevelsSection
            plans={plans}
            plansError={plansError}
            levels={config.plans}
            savedLevels={widget.floorplan?.plans ?? []}
            selected={level}
            levelName={levelName}
            canAdmin={canAdmin}
            refusal={levelRefusal}
            note={removal && removal.plans === config.plans && removal.readings === config.readings ? removal.text : null}
            reshaped={reshaped}
            onSelect={selectLevel}
            onMove={moveLevel}
            onRemove={removeLevel}
            onAdd={addLevel}
            onReplace={replaceLevel}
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
                        onClick={() => select(i, r)}
                        className={cn('flex min-w-0 flex-1 items-center justify-between gap-2 rounded-md border px-3 py-1.5 text-left text-sm', i === selected && 'border-primary bg-muted')}
                      >
                        <span className="truncate">{name}</span>
                        <span className="max-w-1/2 shrink-0 break-words text-right text-xs text-muted-foreground">{whereIs(r)}</span>
                      </button>
                      <Button type="button" variant="ghost" size="icon" aria-label={`Move ${name} up`} disabled={i === 0} onClick={() => move(i, -1)}><ArrowUp /></Button>
                      <Button type="button" variant="ghost" size="icon" aria-label={`Move ${name} down`} disabled={i === config.readings.length - 1} onClick={() => move(i, 1)}><ArrowDown /></Button>
                      <Button type="button" variant="ghost" size="icon" aria-label={`Remove ${name}`} onClick={() => remove(i)}><Trash2 /></Button>
                    </li>
                  )
                })}
              </ul>
            )}

            {columnFull ? (
              <p className="text-xs text-muted-foreground">{columnFullText}</p>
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
                <Button type="button" variant="outline" disabled={!plan} onClick={togglePlacing}>
                  {placing ? 'Done placing' : 'Place on picture'}
                </Button>
                {pin && (
                  <Button type="button" variant="ghost" onClick={toColumn}>
                    Move to column
                  </Button>
                )}
              </div>
              {readingRefusal && <p role="alert" className="text-sm text-destructive">{readingRefusal}</p>}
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

          {plan && several && <p data-testid="floorplan-preview-level" className="truncate text-sm font-medium">{levelName(plan.id)}</p>}
          {plan && (
            <Preview
              plan={plan}
              pins={config.readings.flatMap((r, i) => (r.pin?.plan === level ? [{ index: i, pin: r.pin!, name: names[i] }] : []))}
              selected={selected}
              placing={placing}
              drag={drag}
              onPlace={place}
              onPinMoved={() => forgetShape(plan.id)}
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

function Preview({ plan, pins, selected, placing, drag, onPlace, onPinMoved, onTapped, onSelect, onLabelDrag }: {
  plan: FloorplanSummary
  pins: { index: number; pin: FloorplanPin; name: string }[]
  selected: number | null
  placing: boolean
  drag: RefObject<Drag | null>
  onPlace: (pin: FloorplanPin) => void
  /** A pin was placed, or dragged or nudged and let go, rather than put back. */
  onPinMoved: () => void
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
    onPinMoved()
    onTapped()
  }

  const keyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (!pin && !placing) return
    const next = nudgePin(pin ?? { ...defaultPin(0.5, 0.5), plan: plan.id }, e.key)
    if (!next) return
    e.preventDefault()
    if (drag.current) return
    onPlace(next)
    onPinMoved()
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
              onPinMoved={onPinMoved}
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
function SelectedPin({ pin, name, size, draggable, picture, drag, onDrag, onPinMoved, onLabelDrag, onTap }: {
  pin: FloorplanPin
  name: string
  size: [number, number]
  draggable: boolean
  picture: RefObject<HTMLDivElement | null>
  drag: RefObject<Drag | null>
  onDrag: (pin: FloorplanPin) => void
  onPinMoved: () => void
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
      else if (d.part === 'pin') onPinMoved()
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
