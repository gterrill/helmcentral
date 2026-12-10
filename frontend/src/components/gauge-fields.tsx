import { ChevronRight, Plus, Trash2 } from 'lucide-react'
import { useMemo } from 'react'

import { Button } from '@/components/ui/button'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import type { SignalKPath } from '@/hooks/use-signalk-paths'
import type { EngineProfileGauge } from '@/lib/engine-profiles'
import { GAUGE_TREND_WINDOWS, type GaugeDisplay, type GaugeWidgetConfig, type GaugeZone } from '@/lib/dashboard-widgets'
import { readingKey, splitReadingKey } from '@/lib/equipment-sources'
import { effectiveScale } from '@/lib/equipment-tiles'
import { identifierInputProps } from '@/lib/identifier-input'
import { inferredQuantityForSIUnit, QUANTITIES, quantityById, unitOption } from '@/lib/quantities'

/**
 * Severities are the alarm vocabulary (ADR 0038), because a zone *is* an alarm
 * rule now (ADR 0050) rather than a colour that happens to look like one.
 */
const ZONE_STATES: { id: GaugeZone['state']; label: string }[] = [
  // `normal` colours the band without raising anything — zoneDerivedAlarmRules
  // skips it. It is how an advisory operating range is expressed, and engine
  // profiles (ADR 0053) ship nothing else.
  { id: 'normal', label: 'Healthy (no alarm)' },
  { id: 'alert', label: 'Alert' },
  { id: 'warn', label: 'Warning' },
  { id: 'alarm', label: 'Alarm' },
  { id: 'emergency', label: 'Emergency' },
]

/** Only a display with a scale has anything to band. */
function hasScale(display: GaugeDisplay): boolean {
  return display === 'radial' || display === 'bar' || display === 'trend'
}

const DISPLAYS: { id: GaugeDisplay; label: string }[] = [
  { id: 'numeric', label: 'Numeric' },
  { id: 'radial', label: 'Dial' },
  { id: 'bar', label: 'Bar' },
  { id: 'lamp', label: 'Indicator' },
  { id: 'trend', label: 'Trend' },
]

const SELECT_CLASS = 'h-9 w-full rounded-md border bg-transparent px-3 text-sm'

export function defaultGaugeConfig(): GaugeWidgetConfig {
  return { path: '', label: '', display: 'numeric', quantity: 'raw', unit: 'raw' }
}

/**
 * Set when the gauge is a slot of a tile that shows an equipment item (ADR
 * 0187): it names a reading under the item's source instead of a path, and its
 * zones are the profile's, edited here but saved to the profile.
 */
export interface GaugeEquipmentMode {
  /** The gauges of the item's profile; their suffixes are offered, and picking one fills the slot. */
  profileGauges: readonly EngineProfileGauge[]
  /** The profile's bands for this reading; undefined when the profile has no gauge for it. */
  zones?: GaugeZone[]
  onZonesChange: (zones: GaugeZone[]) => void
  /** Readings the boat reports under the item's source that the profile has no gauge for. */
  reportedSuffixes?: readonly string[]
  /** What the boat reports under each of the item's other sources (an AC meter), offered as readings after the own source's. */
  otherSources?: readonly { group: string; label: string; suffixes: readonly string[] }[]
  /** The slot reads one of those other sources: it has no profile gauge, and its zones are its own. */
  onOtherSource?: boolean
  /** Says what editing the zones touches. */
  zoneNotice: string
  /** The slot still holds zones of its own, with none on the profile gauge to hold them, so its own unit applies. */
  holdsOwnZones?: boolean
}

interface GaugeFieldsProps {
  value: GaugeWidgetConfig
  onChange: (next: GaugeWidgetConfig) => void
  paths: SignalKPath[]
  /** Namespaces the input and datalist ids, so N copies coexist in one dialog. */
  idPrefix: string
  equipment?: GaugeEquipmentMode
  /**
   * A slot of an engine cluster. The card never reads a slot's display, so the
   * form leaves out Display and the trend window, and folds Quantity and Unit
   * away behind "Units and quantity".
   */
  variant?: 'cluster'
  /**
   * Whether the slot is drawn on a scale, which decides if the scale and zones
   * are offered. Absent, the display decides (a dial, bar or trend has one).
   */
  scaled?: boolean
  /** Offer the zone editor even where `scaled` is off (the scale fields stay hidden). */
  zoned?: boolean
}

/**
 * The slot with its reading cleared: no suffix or source group, and the zones,
 * scale, decimals, quantity and unit the old reading set put back to a new
 * gauge's. The label and display stay.
 */
export function clearedReading(slot: GaugeWidgetConfig): GaugeWidgetConfig {
  const { sourceGroup: _group, zones: _zones, min: _min, max: _max, decimals: _decimals, ...kept } = slot
  void _group; void _zones; void _min; void _max; void _decimals
  return { ...kept, suffix: '', quantity: 'raw', unit: 'raw' }
}

/** The slot with a profile gauge's label, display, units and scale filled in. */
export function slotFromProfileGauge(slot: GaugeWidgetConfig, gauge: EngineProfileGauge): GaugeWidgetConfig {
  return {
    ...slot,
    label: slot.label || gauge.label,
    display: gauge.display,
    quantity: gauge.quantity,
    unit: gauge.unit,
    decimals: gauge.decimals,
    min: gauge.min,
    max: gauge.max,
  }
}

/**
 * The per-gauge form, shared between the single-gauge dialog and each member
 * row of a gauge group (ADR 0049) so the two never drift apart.
 */
export function GaugeFields({ value, onChange, paths, idPrefix, equipment, variant, scaled, zoned }: GaugeFieldsProps) {
  const cluster = variant === 'cluster'
  const drawnOnScale = scaled ?? hasScale(value.display)
  // A slot with no scale can still hold zones that raise alarms, and then the
  // operator needs the editor to clear them.
  const offersZones = drawnOnScale || zoned === true
  // On an equipment slot the profile's gauge decides the quantity and unit,
  // because its zone thresholds are in that unit.
  const slotOwnsZones = equipment?.onOtherSource === true
  const profileGauge = equipment?.holdsOwnZones || slotOwnsZones
    ? undefined
    : equipment?.profileGauges.find((g) => g.path_suffix === (value.suffix ?? '').trim())
  const shownQuantity = profileGauge ? profileGauge.quantity : value.quantity
  const shownUnit = profileGauge ? profileGauge.unit : value.unit
  const quantity = quantityById(shownQuantity)
  const known = useMemo(() => new Map(paths.map((p) => [p.path, p])), [paths])
  const listId = `${idPrefix}-path-options`

  const set = <K extends keyof GaugeWidgetConfig>(key: K, next: GaugeWidgetConfig[K]) =>
    onChange({ ...value, [key]: next })

  /**
   * Picking a path preselects the quantity from SignalK's own meta.units, so
   * the operator does not have to know that oil pressure arrives in pascals.
   *
   * Most paths on a real boat carry no meta.units at all, so "nothing to
   * infer" has to leave the gauge's existing quantity and unit alone rather
   * than reset them to raw. Without this, repicking a path on a gauge that
   * was already set up (say temperature/C, with zones authored in °C) wipes
   * that config to raw/raw while the zone thresholds stay in °C — the
   * backend then compares a °C threshold against a Kelvin reading and fires
   * a bogus alarm. This is exactly what happens when the group-duplicate
   * button repicks every member's path.
   */
  const choosePath = (path: string) => {
    const match = known.get(path)
    const inferred = inferredQuantityForSIUnit(match?.units)
    onChange({
      ...value,
      path,
      ...(inferred ? { quantity: inferred.id, unit: inferred.units[0].id } : {}),
      label: value.label || path.split('.').slice(-1)[0],
    })
  }

  // The Reading pick's value is a suffix on the own source, or "<group>|<suffix>"
  // on another of the item's sources (readingKey).
  const chooseReading = (key: string) => {
    const { sourceGroup, suffix } = splitReadingKey(key)
    // A reading on another source has its own scale, unit and zones, and zone
    // thresholds are in the slot's unit. Moving the slot to or from one, or to
    // another reading on it, leaves nothing of the old reading's behind.
    const moved = (value.sourceGroup ?? '') !== (sourceGroup ?? '') || (sourceGroup !== undefined && suffix !== value.suffix)
    const base = moved ? clearedReading(value) : { ...value, sourceGroup: undefined }
    const gauge = sourceGroup === undefined ? equipment?.profileGauges.find((g) => g.path_suffix === suffix) : undefined
    const next = { ...base, suffix, ...(sourceGroup !== undefined ? { sourceGroup } : {}) }
    onChange(gauge ? slotFromProfileGauge(next, gauge) : next)
  }
  const others = equipment?.otherSources ?? []
  // A group naming the item's own source is the own source: only the item's other sources are keyed.
  const shownGroup = others.some((o) => o.group === value.sourceGroup) ? value.sourceGroup : undefined
  const readingKeyNow = readingKey(shownGroup, value.suffix ?? '')

  const { min, max } = effectiveScale(value.min, value.max, undefined)

  const pickedIsListed = shownGroup
    ? others.some((o) => o.group === shownGroup && o.suffixes.includes(value.suffix ?? ''))
    : (equipment?.profileGauges.some((g) => g.path_suffix === value.suffix) ?? false) || (equipment?.reportedSuffixes ?? []).includes(value.suffix ?? '')

  const unitLabel = unitOption(shownQuantity, shownUnit).label

  /**
   * Zones are edited as a direction plus a threshold, never as a free from/to
   * pair. The backend turns each band into one alarm threshold, and a band
   * floating in the middle of the scale has no equivalent — so the editor is
   * built so it cannot produce one, rather than rejecting it afterwards.
   */
  // On a slot of an equipment tile the zones are the profile's, so they are read
  // from and written to it rather than the slot.
  const profileZones = equipment !== undefined && !slotOwnsZones
  const zones = profileZones ? (equipment.zones ?? []) : (value.zones ?? [])
  const setZones = (next: GaugeZone[]) => (profileZones ? equipment.onZonesChange(next) : onChange({ ...value, zones: next }))

  const setZone = (index: number, next: GaugeZone) => setZones(zones.map((z, i) => (i === index ? next : z)))

  const anchoredZone = (direction: 'below' | 'above', threshold: number, state: GaugeZone['state']): GaugeZone =>
    direction === 'below' ? { from: min, to: threshold, state } : { from: threshold, to: max, state }

  const zoneDirection = (zone: GaugeZone): 'below' | 'above' => (zone.from <= min ? 'below' : 'above')
  const zoneThreshold = (zone: GaugeZone): number => (zoneDirection(zone) === 'below' ? zone.to : zone.from)

  const addZone = () => setZones([...zones, anchoredZone('below', min + (max - min) * 0.15, 'alarm')])

  const removeZone = (index: number) => setZones(zones.filter((_, i) => i !== index))

  const displayField = (
    <Field>
      <FieldLabel htmlFor={`${idPrefix}-display`}>Display</FieldLabel>
      <select id={`${idPrefix}-display`} className={SELECT_CLASS}
        value={value.display} onChange={(e) => set('display', e.target.value as GaugeDisplay)}>
        {DISPLAYS.map((d) => <option key={d.id} value={d.id}>{d.label}</option>)}
      </select>
    </Field>
  )
  const quantityField = (
    <Field>
      <FieldLabel htmlFor={`${idPrefix}-quantity`}>Quantity</FieldLabel>
      <select id={`${idPrefix}-quantity`} className={SELECT_CLASS}
        disabled={profileGauge !== undefined}
        value={shownQuantity}
        onChange={(e) => {
          const next = quantityById(e.target.value)
          onChange({ ...value, quantity: next.id, unit: next.units[0].id })
        }}>
        {QUANTITIES.map((q) => <option key={q.id} value={q.id}>{q.label}</option>)}
      </select>
    </Field>
  )
  const unitField = (
    <Field>
      <FieldLabel htmlFor={`${idPrefix}-unit`}>Unit</FieldLabel>
      <select id={`${idPrefix}-unit`} className={SELECT_CLASS}
        disabled={profileGauge !== undefined}
        value={shownUnit} onChange={(e) => set('unit', e.target.value)}>
        {quantity.units.map((u) => <option key={u.id} value={u.id}>{u.label || u.id}</option>)}
      </select>
    </Field>
  )

  return (
    <div className="grid gap-3">
      {equipment ? (
        <Field>
          <FieldLabel htmlFor={`${idPrefix}-suffix`}>Reading</FieldLabel>
          <select
            id={`${idPrefix}-suffix`}
            className={SELECT_CLASS}
            value={readingKeyNow}
            onChange={(e) => chooseReading(e.target.value)}
          >
            <option value="">Pick a reading…</option>
            {equipment.profileGauges.length > 0 && (
              <optgroup label="From the profile">
                {equipment.profileGauges.map((g) => (
                  <option key={g.path_suffix} value={g.path_suffix}>{g.label} ({g.path_suffix})</option>
                ))}
              </optgroup>
            )}
            {(equipment.reportedSuffixes ?? []).length > 0 && (
              <optgroup label="Reported by the boat">
                {(equipment.reportedSuffixes ?? []).map((suffix) => <option key={suffix} value={suffix}>{suffix}</option>)}
              </optgroup>
            )}
            {others.map((o) => o.suffixes.length > 0 && (
              <optgroup key={o.group} label={o.label}>
                {o.suffixes.map((suffix) => <option key={suffix} value={readingKey(o.group, suffix)}>{suffix}</option>)}
              </optgroup>
            ))}
            {(value.suffix ?? '') !== '' && !pickedIsListed && (
              <option value={readingKeyNow}>{value.suffix} (not reported now)</option>
            )}
          </select>
          <FieldDescription>
            {equipment.profileGauges.length === 0 && (equipment.reportedSuffixes ?? []).length === 0 && !others.some((o) => o.suffixes.length > 0)
              ? "Nothing to pick yet: the equipment has no profile and the boat reports nothing under its source."
              : "Pick a reading from the equipment's profile, or one the boat reports under any of its sources. A reading from the profile fills in the scale and units."}
          </FieldDescription>
        </Field>
      ) : (
      <Field>
        <FieldLabel htmlFor={`${idPrefix}-path`}>SignalK path</FieldLabel>
        <Input
          id={`${idPrefix}-path`}
          list={listId}
          {...identifierInputProps}
          value={value.path}
          onChange={(e) => choosePath(e.target.value)}
          placeholder="propulsion.port.oilPressure"
        />
        {/*
          Free text, not a closed dropdown: the snapshot only holds paths seen
          since the stream connected, so with the engines off propulsion.* is
          absent — and that is exactly when someone sets an engine gauge up.
        */}
        <datalist id={listId}>
          {paths.map((p) => <option key={p.path} value={p.path} />)}
        </datalist>
        <FieldDescription>
          {paths.length > 0
            ? `${paths.length} paths currently published. Not listed? Type it anyway — a sensor that is off has no path until it reports.`
            : 'No paths seen yet. You can still type one.'}
        </FieldDescription>
      </Field>
      )}

      <Field>
        <FieldLabel htmlFor={`${idPrefix}-label`}>Label</FieldLabel>
        <Input id={`${idPrefix}-label`} value={value.label} onChange={(e) => set('label', e.target.value)} />
      </Field>

      {cluster ? (
        <details className="group rounded-md border border-border">
          <summary className="cursor-pointer list-none p-2 text-xs text-muted-foreground focus-visible:outline-2 focus-visible:outline-ring [&::-webkit-details-marker]:hidden">
            <ChevronRight aria-hidden className="mr-1 inline size-3.5 align-text-bottom transition-transform group-open:rotate-90 motion-reduce:transition-none" />
            Units and quantity
            <span className="ml-2">{unitLabel || shownUnit}</span>
          </summary>
          <div className="grid gap-3 p-2 pt-0 sm:grid-cols-2">{quantityField}{unitField}</div>
        </details>
      ) : (
        <div className="grid gap-3 sm:grid-cols-3">{displayField}{quantityField}{unitField}</div>
      )}

      {!cluster && value.display === 'trend' && (
        <Field>
          <FieldLabel htmlFor={`${idPrefix}-window`}>History window</FieldLabel>
          <select id={`${idPrefix}-window`} className={SELECT_CLASS}
            value={value.window ?? '3h'} onChange={(e) => set('window', e.target.value)}>
            {GAUGE_TREND_WINDOWS.map((w) => <option key={w} value={w}>{w}</option>)}
          </select>
          <FieldDescription>History comes from InfluxDB. Without it configured, a trend gauge says so rather than drawing a flat line.</FieldDescription>
        </Field>
      )}

      {drawnOnScale && (
        <div className="grid gap-3 sm:grid-cols-2">
          <Field>
            <FieldLabel htmlFor={`${idPrefix}-min`}>Scale minimum</FieldLabel>
            <Input id={`${idPrefix}-min`} type="number" step="any" value={value.min ?? 0}
              onChange={(e) => set('min', Number(e.target.value))} />
          </Field>
          <Field>
            <FieldLabel htmlFor={`${idPrefix}-max`}>Scale maximum</FieldLabel>
            <Input id={`${idPrefix}-max`} type="number" step="any" value={value.max ?? 100}
              onChange={(e) => set('max', Number(e.target.value))} />
          </Field>
          <FieldDescription className="sm:col-span-2">
            {cluster
              ? `In ${unitLabel || 'the display unit'}, not SignalK's SI unit.`
              : "In the display unit above, not SignalK's SI unit."}
          </FieldDescription>
        </div>
      )}

      {equipment && !slotOwnsZones && offersZones && equipment.zones === undefined && (
        <FieldDescription>
          This reading is not on the equipment's profile, so it has no zones. Add it to the profile to give it some.
        </FieldDescription>
      )}

      {offersZones && (!equipment || slotOwnsZones || equipment.zones !== undefined) && (
        <div className="grid gap-2 rounded-md border border-border p-3">
          <span className="text-[10px] font-medium uppercase tracking-wider text-muted-foreground">
            Zones
          </span>
          <FieldDescription>
            A zone colours the gauge, and every severity except Healthy also raises an alarm at its threshold. Thresholds are in {unitLabel || 'the display unit'}, not SignalK's SI unit.
          </FieldDescription>
          {equipment && !slotOwnsZones && (
            <p data-testid="zone-notice" className="rounded-md border border-amber-500/40 bg-amber-50/60 p-2 text-xs text-foreground dark:bg-amber-950/30">
              {equipment.zoneNotice}
            </p>
          )}

          {zones.map((zone, index) => {
            const direction = zoneDirection(zone)
            return (
              <div key={index} className="grid items-end gap-2 sm:grid-cols-[auto_1fr_1fr_auto]">
                <select
                  aria-label={`Zone ${index + 1} direction`}
                  className={SELECT_CLASS}
                  value={direction}
                  onChange={(e) =>
                    setZone(index, anchoredZone(e.target.value as 'below' | 'above', zoneThreshold(zone), zone.state))
                  }
                >
                  <option value="below">Below</option>
                  <option value="above">Above</option>
                </select>
                <div className="flex items-center gap-1">
                  <Input
                    aria-label={`Zone ${index + 1} threshold`}
                    type="number"
                    step="any"
                    value={zoneThreshold(zone)}
                    onChange={(e) => setZone(index, anchoredZone(direction, Number(e.target.value), zone.state))}
                  />
                  {unitLabel && <span className="text-xs text-muted-foreground">{unitLabel}</span>}
                </div>
                <select
                  aria-label={`Zone ${index + 1} severity`}
                  className={SELECT_CLASS}
                  value={zone.state}
                  onChange={(e) =>
                    setZone(index, anchoredZone(direction, zoneThreshold(zone), e.target.value as GaugeZone['state']))
                  }
                >
                  {ZONE_STATES.map((s) => <option key={s.id} value={s.id}>{s.label}</option>)}
                </select>
                <Button size="sm" variant="ghost" aria-label={`Remove zone ${index + 1}`} onClick={() => removeZone(index)}>
                  <Trash2 className="size-3.5" />
                </Button>
              </div>
            )
          })}

          <Button variant="ghost" className="w-fit" onClick={addZone}>
            <Plus className="size-3.5" />
            Add zone
          </Button>
        </div>
      )}
    </div>
  )
}
