import { useState, type Dispatch, type SetStateAction } from 'react'

import { FormRow, FormSection } from '@/components/patterns'
import { Button } from '@/components/ui/button'
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { InputGroup, InputGroupAddon, InputGroupInput, InputGroupText } from '@/components/ui/input-group'
import { sourceOwner } from '@/lib/equipment-source-take'
import { EXTRA_GROUPS, addableGroups, isExtraGroup, itemSource, tileSource, withGroupSource } from '@/lib/equipment-sources'
import type { EquipmentInput } from '@/hooks/use-inventory'
import { useVesselStateSelector } from '@/hooks/use-vessel-state'
import { selectTimeZone } from '@/lib/vessel-time'
import {
  DISCOVERY_KINDS,
  SOURCE_KIND_LABELS,
  SOURCE_KIND_NOUNS,
  discoveryRowFor,
  notReportingText,
  signatureWarning,
  trackingNote,
  sourceKindOf,
  type DiscoveryRow,
  type SourceKind,
  type VesselDiscoveryResponse,
} from '@/lib/vessel-settings'

interface EquipmentSourceSectionProps {
  /** The saved item's id; null on a brand new draft. */
  id: string | null
  draft: EquipmentInput
  /** What the saved item holds now ({} for a new draft), to tell a staged take from a source already held. */
  savedSources?: Record<string, string>
  setDraft: Dispatch<SetStateAction<EquipmentInput>>
  discovery: VesselDiscoveryResponse
  canWrite: boolean
}

function rowLabel(row: DiscoveryRow, timeZone: string | undefined): string {
  const reading = row.metrics.map((m) => m.text).join(' · ')
  if (!row.reporting) return `${row.source} · ${notReportingText(row, timeZone)}`
  return reading === '' ? row.source : `${row.source} · ${reading}`
}

/** An item holds one source of its own and one in each extra group: the slots a take can fill. */
type Slot = 'own' | SourceKind

function slotOf(group: SourceKind | null): Slot {
  return group !== null && isExtraGroup(group) ? group : 'own'
}

/** What an extra group's row is called: "AC meter", "Temperature sensor". */
function extraLabel(group: SourceKind): string {
  const noun = SOURCE_KIND_NOUNS[group]
  return noun.startsWith('AC ') ? noun : noun.charAt(0).toUpperCase() + noun.slice(1)
}

/** What a row says about its extra group beneath it. */
const EXTRA_DESCRIPTIONS: Partial<Record<SourceKind, string>> = {
  ac: "The meter on this item's AC output. On the generator it is where the Generator tile's power comes from.",
  temperature: "A temperature sensor on a GX input, such as the one in the hot water tank. It does not change what the item's own source is.",
}

/**
 * The home of an equipment item's SignalK sources: what the boat reports that
 * this item is. An item holds one source of its own (an engine, a battery, a
 * tank, a generator and so on, or none for other gear) and may hold one AC meter
 * and one temperature sensor beside it; the generator's real power is read from
 * the generator item's AC meter. One row per source, each a list of what the boat is reporting now plus
 * whatever this item already owns, so a source cannot be typed in. A source
 * another item owns is listed with its reading and its owner; choosing it stages
 * a swap or move, which the editor confirms in its Save bar. One swap or move is
 * staged per save, and a new item cannot take one.
 *
 * A battery item also carries its bank's capacity, cell count and optional
 * voltage overrides, which no instrument reports reliably.
 */
export function EquipmentSourceSection({ id, draft, savedSources = {}, setDraft, discovery, canWrite }: EquipmentSourceSectionProps) {
  const draftSource = tileSource(draft)?.source ?? ''
  const kind = sourceKindOf(draftSource)
  const timeZone = useVesselStateSelector(selectTimeZone)
  const noData = !discovery.connected && discovery.groups.length === 0
  // The row of a source of one's own shows while the item holds one, and as the
  // empty first row of an item that holds nothing at all.
  const showOwnRow = draftSource !== '' || Object.keys(draft.sources).length === 0
  const addable = addableGroups(draft.sources).filter((g) => !(showOwnRow && !isExtraGroup(g)))

  const [pickError, setPickError] = useState('')
  const [adding, setAdding] = useState<SourceKind | null>(null)

  // The source this draft would take from another item, if any, and which slot
  // it fills: a second take in the other slot would be two per save.
  const stagedSlot = (() => {
    for (const [group, source] of Object.entries(draft.sources)) {
      const owner = sourceOwner(discovery, source)
      if (owner && owner.id !== id && savedSources[group] !== source) return slotOf(group as SourceKind)
    }
    return null
  })()

  const apply = (sources: Record<string, string>) => {
    setPickError('')
    setDraft((prev) => {
      const next = { ...prev, sources }
      // Choosing a source another item owns asks the server to take it from
      // that item when this one is saved.
      const owners = Object.values(sources)
        .map((source) => sourceOwner(discovery, source))
        .filter((owner) => owner !== null && owner.id !== id)
      if (owners.length > 0 && owners[0]) next.take_source_from = owners[0].id
      else delete next.take_source_from
      const own = Object.entries(sources).find(([g]) => !isExtraGroup(g))?.[1] ?? ''
      // Bank figures belong to a battery; the server refuses them anywhere else.
      if (sourceKindOf(own) !== 'battery') {
        next.capacity_ah = 0
        next.cells = 0
        next.warn_voltage = 0
        next.high_voltage = 0
      }
      // Tank levels belong to a tank, and the server refuses them anywhere else.
      if (sourceKindOf(own) !== 'tank') {
        next.tank_warn_percent = 0
        next.tank_alarm_percent = 0
        next.tank_alarms_off = false
      }
      return next
    })
  }

  /** Sets one source of the draft. An own source replaces the item's other own source; None removes it. */
  const pick = (slot: Slot, source: string) => {
    if (source === '') {
      // Removing a slot leaves every other: the own source or one extra group.
      const rest = Object.fromEntries(Object.entries(draft.sources).filter(([g]) => slotOf(g as SourceKind) !== slot))
      apply(rest)
      return
    }
    // A source that is none of the shapes cannot be chosen; say so here, never
    // inside the state updater, where it would blank the editor.
    const group = sourceKindOf(source)
    if (group === null) {
      setPickError(`${source} is not a source an item can own`)
      return
    }
    apply(withGroupSource(draft.sources, group, source))
    setAdding(null)
  }

  const number = (value: string, parse: (v: string) => number): number => {
    const parsed = parse(value)
    return Number.isFinite(parsed) && parsed > 0 ? parsed : 0
  }

  /** The options of one group's rows (an owned one is disabled for a new item and for a second take). */
  const rowOptions = (group: SourceKind) => {
    const rows = discovery.groups.find((g) => g.kind === group)?.rows ?? []
    return rows.map((row) => {
      const takenBy = row.item && row.item.id !== id ? row.item.name : null
      const conflicting = takenBy !== null && stagedSlot !== null && stagedSlot !== slotOf(group) && row.source !== draft.sources[group]
      // A new item has no saved record to swap with, so it cannot take one.
      return (
        <option key={row.source} value={row.source} disabled={takenBy !== null && (id === null || conflicting)}>
          {takenBy ? `${rowLabel(row, timeZone)} · on ${takenBy}` : rowLabel(row, timeZone)}
        </option>
      )
    })
  }

  const warnings = (source: string) => {
    const warning = signatureWarning(discoveryRowFor(discovery, source))
    return warning !== '' ? <p role="alert" className="text-sm text-destructive">{warning}</p> : null
  }

  return (
    <FormSection
      title="SignalK sources"
      description="What the boat reports that this item is: an engine, a battery, a tank and so on, plus an AC meter on a generator or a temperature sensor on a heater. Other gear leaves it empty. Tiles showing this item follow its sources, and its name is what tiles, alarms and Mate call it."
    >
      <FieldGroup>
        {showOwnRow && (
          <Field>
            <FieldLabel htmlFor="equipment-signalk-source">Source</FieldLabel>
            <select
              id="equipment-signalk-source"
              className="h-9 w-full min-w-0 rounded-md border bg-transparent px-3 text-sm"
              value={draftSource}
              disabled={!canWrite}
              onChange={(e) => pick('own', e.target.value)}
            >
              <option value="">None</option>
              {DISCOVERY_KINDS.filter((k) => !isExtraGroup(k)).map((k) => {
                const group = discovery.groups.find((g) => g.kind === k)
                if (!group || group.rows.length === 0) return null
                return <optgroup key={k} label={SOURCE_KIND_LABELS[k]}>{rowOptions(k)}</optgroup>
              })}
              {/* Discovery never lists a switch, so a switch item's own source is shown as it is. */}
              {draftSource !== '' && !discovery.groups.some((g) => g.rows.some((r) => r.source === draftSource)) && (
                <option value={draftSource}>{kind === 'switch' ? draftSource : `${draftSource} · not reporting now`}</option>
              )}
            </select>
            {noData ? (
              <FieldDescription>Helmcentral has no data from SignalK yet, so there is nothing to pick from. Check the connection in Settings.</FieldDescription>
            ) : (
              <FieldDescription>
                Only sources that report what this kind of item needs, now or when Helmcentral last saw them, can be chosen. A source belongs to one item: pick one that another item has to swap with it, or to move it here.
              </FieldDescription>
            )}
            {warnings(draftSource)}
          </Field>
        )}

        {EXTRA_GROUPS.filter((group) => itemSource(draft, group) !== '').map((group) => {
          const held = itemSource(draft, group)
          return (
            <Field key={group}>
              <FieldLabel htmlFor={`equipment-${group}-source`}>{extraLabel(group)}</FieldLabel>
              <select
                id={`equipment-${group}-source`}
                className="h-9 w-full min-w-0 rounded-md border bg-transparent px-3 text-sm"
                value={held}
                disabled={!canWrite}
                onChange={(e) => pick(group, e.target.value)}
              >
                <option value="">None</option>
                {rowOptions(group)}
                {!discovery.groups.some((g) => g.rows.some((r) => r.source === held)) && <option value={held}>{`${held} · not reporting now`}</option>}
              </select>
              <FieldDescription>{EXTRA_DESCRIPTIONS[group]}</FieldDescription>
              {warnings(held)}
            </Field>
          )
        })}

        {adding !== null && (
          <Field>
            <FieldLabel htmlFor="equipment-add-source">{isExtraGroup(adding) ? extraLabel(adding) : `Source (${SOURCE_KIND_NOUNS[adding]})`}</FieldLabel>
            <div className="flex min-w-0 items-center gap-2">
              <select
                id="equipment-add-source"
                className="h-9 w-full min-w-0 rounded-md border bg-transparent px-3 text-sm"
                value=""
                disabled={!canWrite}
                onChange={(e) => pick(slotOf(adding), e.target.value)}
              >
                <option value="">Choose one…</option>
                {rowOptions(adding)}
              </select>
              <Button type="button" variant="ghost" size="sm" onClick={() => setAdding(null)}>Cancel</Button>
            </div>
          </Field>
        )}

        {canWrite && addable.length > 0 && adding === null && (
          <Field>
            <FieldLabel htmlFor="equipment-add-source-group">Add a source</FieldLabel>
            <select
              id="equipment-add-source-group"
              className="h-9 w-full min-w-0 rounded-md border bg-transparent px-3 text-sm"
              value=""
              onChange={(e) => { if (e.target.value !== '') setAdding(e.target.value as SourceKind) }}
            >
              <option value="">Add a source…</option>
              {addable.map((g) => <option key={g} value={g}>{isExtraGroup(g) ? extraLabel(g) : SOURCE_KIND_NOUNS[g]}</option>)}
            </select>
            <FieldDescription>An item holds one source of its own, an AC meter and a temperature sensor.</FieldDescription>
          </Field>
        )}

        {pickError !== '' && <p role="alert" className="text-sm text-destructive">{pickError}</p>}
        {!noData && trackingNote(discovery.tracking) !== '' && (
          <FieldDescription>{trackingNote(discovery.tracking)}</FieldDescription>
        )}

        {kind === 'battery' && (
          <FormRow>
            <Field>
              <FieldLabel htmlFor="equipment-bank-cells">Cells</FieldLabel>
              <Input
                id="equipment-bank-cells"
                inputMode="numeric"
                value={draft.cells || ''}
                disabled={!canWrite}
                onChange={(e) => setDraft((p) => ({ ...p, cells: Math.trunc(number(e.target.value, Number.parseInt.bind(Number) as (v: string) => number)) }))}
                aria-label="Bank cell count"
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="equipment-bank-capacity">Capacity</FieldLabel>
              <InputGroup>
                <InputGroupInput
                  id="equipment-bank-capacity"
                  inputMode="decimal"
                  value={draft.capacity_ah || ''}
                  disabled={!canWrite}
                  onChange={(e) => setDraft((p) => ({ ...p, capacity_ah: number(e.target.value, Number.parseFloat) }))}
                  aria-label="Bank capacity in amp-hours"
                />
                <InputGroupAddon align="inline-end">
                  <InputGroupText>Ah</InputGroupText>
                </InputGroupAddon>
              </InputGroup>
            </Field>
            <Field>
              <FieldLabel htmlFor="equipment-bank-warn">Warn override</FieldLabel>
              <InputGroup>
                <InputGroupInput
                  id="equipment-bank-warn"
                  inputMode="decimal"
                  value={draft.warn_voltage || ''}
                  placeholder="profile"
                  disabled={!canWrite}
                  onChange={(e) => setDraft((p) => ({ ...p, warn_voltage: number(e.target.value, Number.parseFloat) }))}
                  aria-label="Pack warn voltage override"
                />
                <InputGroupAddon align="inline-end">
                  <InputGroupText>V</InputGroupText>
                </InputGroupAddon>
              </InputGroup>
            </Field>
            <Field>
              <FieldLabel htmlFor="equipment-bank-high">High override</FieldLabel>
              <InputGroup>
                <InputGroupInput
                  id="equipment-bank-high"
                  inputMode="decimal"
                  value={draft.high_voltage || ''}
                  placeholder="profile"
                  disabled={!canWrite}
                  onChange={(e) => setDraft((p) => ({ ...p, high_voltage: number(e.target.value, Number.parseFloat) }))}
                  aria-label="Pack high voltage override"
                />
                <InputGroupAddon align="inline-end">
                  <InputGroupText>V</InputGroupText>
                </InputGroupAddon>
              </InputGroup>
            </Field>
          </FormRow>
        )}
        {kind === 'battery' && (
          <FieldDescription>
            Cells and capacity describe this bank; no instrument reports them reliably. Leave the overrides empty to use the profile's
            thresholds, multiplied out by the cell count.
          </FieldDescription>
        )}

      </FieldGroup>
    </FormSection>
  )
}
