import { useState, type Dispatch, type SetStateAction } from 'react'

import { FormRow, FormSection } from '@/components/patterns'
import { Button } from '@/components/ui/button'
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { InputGroup, InputGroupAddon, InputGroupInput, InputGroupText } from '@/components/ui/input-group'
import { sourceOwner } from '@/lib/equipment-source-take'
import { addableGroups, isExtraGroup, itemSource, ownSource, withGroupSource } from '@/lib/equipment-sources'
import { useSignalKPaths } from '@/hooks/use-signalk-paths'
import { isSavableRelayPath, switchSourceOfStatePath } from '@/lib/hot-water'
import type { EquipmentInput } from '@/hooks/use-inventory'
import { useVesselStateSelector } from '@/hooks/use-vessel-state'
import { selectTimeZone } from '@/lib/vessel-time'
import {
  DISCOVERY_KINDS,
  SOURCE_KINDS,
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
  /** The item's kind, once known: a generator takes the relay the GX starts it with. */
  itemKind?: string
}

function rowLabel(row: DiscoveryRow, timeZone: string | undefined): string {
  const reading = row.metrics.map((m) => m.text).join(' · ')
  if (!row.reporting) return `${row.source} · ${notReportingText(row, timeZone)}`
  return reading === '' ? row.source : `${row.source} · ${reading}`
}

/** What a group's row is called: "AC meter", "Temperature sensor", "Inverter". */
function groupLabel(group: SourceKind): string {
  const noun = SOURCE_KIND_NOUNS[group]
  return noun.startsWith('AC ') ? noun : noun.charAt(0).toUpperCase() + noun.slice(1)
}

/** What a row says about its group beneath it. */
const GROUP_DESCRIPTIONS: Partial<Record<SourceKind, string>> = {
  ac: "The meter on this item's AC output. On the generator it is where the Generator tile's power comes from.",
  temperature: "A temperature sensor on a GX input, such as the one in the hot water tank. It does not change what the item's own source is.",
  charger: 'The charger side of this item, as a MultiPlus has beside its inverter. The Shore charger role reads it.',
  inverter: 'The inverter side of this item, as a MultiPlus has beside its charger. The Inverter role reads it.',
  switch: "The relay the GX drives to start the generator. Helmcentral reads it and never switches it: start and stop the generator from its tile, or at the panel or the generator's own button.",
}

/**
 * The home of an equipment item's SignalK sources: what the boat reports that
 * this item is. An item holds at most one source of each group (an engine, a
 * battery, a tank, a charger, an inverter, a generator, an AC meter, a
 * temperature sensor), or none for other gear; the first it holds is the
 * Source row, the rest follow it. The generator's real power is read from the
 * generator item's AC meter. One row per source, each a list of what the boat is reporting now plus
 * whatever this item already owns, so a source cannot be typed in. A source
 * another item owns is listed with its reading and its owner; choosing it stages
 * a swap or move, which the editor confirms in its Save bar. One swap or move is
 * staged per save, and a new item cannot take one.
 *
 * A battery item also carries its bank's capacity, cell count and optional
 * voltage overrides, which no instrument reports reliably.
 */
export function EquipmentSourceSection({ id, draft, savedSources = {}, setDraft, discovery, canWrite, itemKind }: EquipmentSourceSectionProps) {
  // A generator's start relay is held beside the generator, never as its own
  // source: with the generator cleared it keeps its row and the Source row is empty.
  const rawOwn = ownSource(draft, itemKind)
  const own = itemKind === 'generator' && rawOwn?.group === 'switch' ? null : rawOwn
  const draftSource = own?.source ?? ''
  const kind = sourceKindOf(draftSource)
  const timeZone = useVesselStateSelector(selectTimeZone)
  const noData = !discovery.connected && discovery.groups.length === 0
  // The row of a source of one's own shows while the item holds one, and as the
  // empty first row of an item that holds nothing at all.
  const showOwnRow = draftSource !== '' || Object.keys(draft.sources).length === 0 || (itemKind === 'generator' && rawOwn !== null)
  // An item that holds nothing has the empty Source row to pick its first source from.
  const nothingHeld = Object.keys(draft.sources).length === 0
  const addable = addableGroups(draft.sources, itemKind).filter((g) => g === 'switch' || !nothingHeld || isExtraGroup(g))

  const [pickError, setPickError] = useState('')
  const [adding, setAdding] = useState<SourceKind | null>(null)
  // Discovery never lists a switch, so the generator's start relay is chosen from
  // the switches the boat reports, read only while that choice is open.
  const { paths: livePaths } = useSignalKPaths(adding === 'switch')
  const boatSwitches = livePaths.map((p) => p.path).filter(isSavableRelayPath).map(switchSourceOfStatePath).sort()

  // The source this draft would take from another item, if any, and which slot
  // it fills: a second take in the other slot would be two per save.
  const stagedGroup = (() => {
    for (const [group, source] of Object.entries(draft.sources)) {
      const owner = sourceOwner(discovery, source)
      if (owner && owner.id !== id && savedSources[group] !== source) return group as SourceKind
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
      // Bank figures belong to a battery group; the server refuses them anywhere else.
      if (sources.battery === undefined) {
        next.capacity_ah = 0
        next.cells = 0
        next.warn_voltage = 0
        next.high_voltage = 0
      }
      // Tank levels belong to a tank, and the server refuses them anywhere else.
      if (sources.tank === undefined) {
        next.tank_warn_percent = 0
        next.tank_alarm_percent = 0
        next.tank_alarms_off = false
      }
      return next
    })
  }

  /**
   * Sets one source of the draft. `replacing` is the group the choice stands in
   * for: it is dropped when the new source is of another group. A group the item
   * holds elsewhere is refused, since an item holds one source per group. None
   * removes the group.
   */
  const pick = (replacing: SourceKind | null, source: string) => {
    if (source === '') {
      if (replacing !== null) apply(withGroupSource(draft.sources, replacing, ''))
      return
    }
    // A source that is none of the shapes cannot be chosen; say so here, never
    // inside the state updater, where it would blank the editor.
    const group = sourceKindOf(source)
    if (group === null) {
      setPickError(`${source} is not a source an item can own`)
      return
    }
    if (group !== replacing && draft.sources[group] !== undefined) {
      setPickError(`This item already holds ${SOURCE_KIND_NOUNS[group].match(/^[aeiou]/i) ? 'an' : 'a'} ${SOURCE_KIND_NOUNS[group]}. An item holds one source of each kind: change that one instead.`)
      return
    }
    const base = replacing !== null && replacing !== group ? withGroupSource(draft.sources, replacing, '') : draft.sources
    apply(withGroupSource(base, group, source))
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
      const conflicting = takenBy !== null && stagedGroup !== null && stagedGroup !== group && row.source !== draft.sources[group]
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
      description="What the boat reports that this item is: an engine, a battery, a tank and so on. One item may hold one source of each kind, such as a MultiPlus with its charger and inverter, a generator with its AC meter, or a heater with its temperature sensor. Other gear leaves it empty. Tiles showing this item follow its sources, and its name is what tiles, alarms and Mate call it."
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
              onChange={(e) => pick(own?.group ?? null, e.target.value)}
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

        {SOURCE_KINDS.filter((group) => group !== own?.group && itemSource(draft, group) !== '').map((group) => {
          const held = itemSource(draft, group)
          return (
            <Field key={group}>
              <FieldLabel htmlFor={`equipment-${group}-source`}>{groupLabel(group)}</FieldLabel>
              <select
                id={`equipment-${group}-source`}
                className="h-9 w-full min-w-0 rounded-md border bg-transparent px-3 text-sm"
                value={held}
                disabled={!canWrite}
                onChange={(e) => pick(group, e.target.value)}
              >
                <option value="">None</option>
                {rowOptions(group)}
                {!discovery.groups.some((g) => g.rows.some((r) => r.source === held)) && (
                  <option value={held}>{group === 'switch' ? held : `${held} · not reporting now`}</option>
                )}
              </select>
              <FieldDescription>{GROUP_DESCRIPTIONS[group]}</FieldDescription>
              {warnings(held)}
            </Field>
          )
        })}

        {adding !== null && (
          <Field>
            <FieldLabel htmlFor="equipment-add-source">{groupLabel(adding)}</FieldLabel>
            <div className="flex min-w-0 items-center gap-2">
              <select
                id="equipment-add-source"
                className="h-9 w-full min-w-0 rounded-md border bg-transparent px-3 text-sm"
                value=""
                disabled={!canWrite}
                onChange={(e) => pick(null, e.target.value)}
              >
                <option value="">Choose one…</option>
                {adding === 'switch' ? boatSwitches.map((source) => <option key={source} value={source}>{source}</option>) : rowOptions(adding)}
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
              {addable.map((g) => <option key={g} value={g}>{groupLabel(g)}</option>)}
            </select>
            <FieldDescription>An item holds one source of each kind: a MultiPlus holds its charger and its inverter, and a generator its AC meter and its start relay.</FieldDescription>
          </Field>
        )}

        {pickError !== '' && <p role="alert" className="text-sm text-destructive">{pickError}</p>}
        {!noData && trackingNote(discovery.tracking) !== '' && (
          <FieldDescription>{trackingNote(discovery.tracking)}</FieldDescription>
        )}

        {itemSource(draft, 'battery') !== '' && (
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
        {itemSource(draft, 'battery') !== '' && (
          <FieldDescription>
            Cells and capacity describe this bank; no instrument reports them reliably. Leave the overrides empty to use the profile's
            thresholds, multiplied out by the cell count.
          </FieldDescription>
        )}

      </FieldGroup>
    </FormSection>
  )
}
