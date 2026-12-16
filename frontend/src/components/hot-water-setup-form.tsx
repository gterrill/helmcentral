import { ChoiceList } from '@/components/patterns'
import { Field, FieldDescription, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { useEquipment } from '@/hooks/use-inventory'
import { useSignalKPaths } from '@/hooks/use-signalk-paths'
import { useVesselDiscovery } from '@/hooks/use-vessel-discovery'
import { useVesselStateSelector } from '@/hooks/use-vessel-state'
import {
  HOT_WATER_SETTING_FIELDS,
  isSavableRelayPath,
  switchSourceOfStatePath,
  type HotWaterSetupDraft,
  type HotWaterSetupField,
  type HotWaterSetupView,
} from '@/lib/hot-water'
import { itemSource } from '@/lib/equipment-sources'
import { discoveryRows, notReportingText } from '@/lib/vessel-settings'
import { selectTimeZone } from '@/lib/vessel-time'

/** An option value that means "make an item from this switch when saved", never a stored role. */
const SOURCE_PREFIX = 'source:'

interface HotWaterSetupFormProps {
  draft: HotWaterSetupDraft
  onChange: (patch: Partial<HotWaterSetupDraft>) => void
  /** Why the draft can't be saved yet, by field. */
  errors: Partial<Record<HotWaterSetupField, string>>
  /** What the server refused on the last save, by field. */
  serverErrors?: Partial<Record<HotWaterSetupField, string>>
  /** Shows the values and changes nothing. */
  readOnly?: boolean
  /** The setup the server holds, from the provider that owns the draft: names a saved heater whose item is not in the list. */
  savedSetup?: HotWaterSetupView | null
}

/**
 * Everything about the hot water heater in one form: the switch item that
 * powers it, the solar chargers whose spare charge it may use, and the timings of its
 * rules. Settings > Hot water and the Hot Water tile's Set up dialog both
 * render it over the same draft (ADR 0309).
 */
export function HotWaterSetupForm({ draft, onChange, errors, serverErrors = {}, readOnly = false, savedSetup = null }: HotWaterSetupFormProps) {
  const { discovery } = useVesselDiscovery()
  const { paths: livePaths, loading: pathsLoading, error: pathsError } = useSignalKPaths(true)
  const timeZone = useVesselStateSelector(selectTimeZone)
  const errorOf = (field: HotWaterSetupField) => errors[field] ?? serverErrors[field]

  // The heater is a switch item. The list holds the switch items already made,
  // then the switches the boat reports that no item owns. Choosing one of those
  // only notes it in the draft: the save makes its item, so cancelling leaves
  // nothing behind. Whether the switch takes commands is not in the live paths,
  // so SignalK is asked when the choice is saved, and its refusal shows here.
  const { items, loading: itemsLoading } = useEquipment({})
  // A generator item's switch is the relay the GX starts the generator with: the
  // GX owns it and Helmcentral never writes it, so it is no heater switch.
  const isGeneratorItem = (item: (typeof items)[number]) => item.kind === 'generator' || itemSource(item, 'generator') !== ''
  const switchItems = items
    // A circuit's switch carries everything on the circuit, and a pump must
    // never run with no time limit, so neither can be the heater.
    .filter((item) => itemSource(item, 'switch') !== '' && item.kind !== 'circuit' && item.kind !== 'pump' && !isGeneratorItem(item))
    .sort((a, b) => a.name.localeCompare(b.name))
  // Every switch an item already holds is taken, so none is offered again as one from the boat.
  const owned = new Set(items.map((item) => itemSource(item, 'switch')).filter((source) => source !== ''))
  // Called empty only once the list has been read.
  const relayListRead = !pathsLoading && !pathsError
  const reportedSwitches = livePaths
    .map((p) => p.path)
    .filter(isSavableRelayPath)
    .map(switchSourceOfStatePath)
  const boatSwitches = reportedSwitches
    .filter((source) => !owned.has(source))
    .sort()
  const chosenSource = draft.hot_water_heater_source
  // A chosen switch the boat has stopped reporting stays in the list.
  if (chosenSource !== '' && !boatSwitches.includes(chosenSource)) boatSwitches.push(chosenSource)
  const chosenItem = switchItems.find((item) => item.id === draft.hot_water_heater)
  // A saved heater whose item isn't in the list (still loading, or one that lost its switch) stays visible.
  // A saved heater whose item became a circuit or a pump isn't missing: it is listed, with why it can't run.
  const circuitHeater = items.find((item) => item.id === draft.hot_water_heater && item.kind === 'circuit' && itemSource(item, 'switch') !== '')
  const pumpHeater = items.find((item) => item.id === draft.hot_water_heater && item.kind === 'pump' && itemSource(item, 'switch') !== '')
  const heaterMissing = draft.hot_water_heater !== '' && chosenItem === undefined && circuitHeater === undefined && pumpHeater === undefined
  const heaterMissingLabel = savedSetup !== null && savedSetup.hot_water_heater === draft.hot_water_heater && savedSetup.heater_name !== ''
    ? `${savedSetup.heater_name} · ${savedSetup.heater_source}`
    : 'Item no longer assigned'
  // The sensor belongs to the saved heater, so the line is shown only while that one is chosen.
  const sensorLine = savedSetup !== null && savedSetup.hot_water_heater !== '' && savedSetup.hot_water_heater === draft.hot_water_heater && draft.hot_water_heater_source === ''
    ? ((savedSetup.heater_temperature_source ?? '') !== ''
      ? `Temperature sensor: ${savedSetup.heater_temperature_source}`
      : 'Temperature sensor: None. Assign one under Settings > SignalK > Discovery.')
    : null
  const heaterError = errorOf('hot_water_heater') ?? errorOf('hot_water_heater_source')

  const chooseHeater = (value: string) => {
    if (value.startsWith(SOURCE_PREFIX)) onChange({ hot_water_heater: '', hot_water_heater_source: value.slice(SOURCE_PREFIX.length) })
    else onChange({ hot_water_heater: value, hot_water_heater_source: '' })
  }

  // The solar chargers are solar equipment items, valued by item id so a swap
  // or a move of a source follows. A reading comes from the Discovery row that
  // has the item's source.
  const solarRows = discoveryRows(discovery, 'solar')
  const solarItems = items
    .filter((item) => itemSource(item, 'solar') !== '')
    .sort((a, b) => a.name.localeCompare(b.name))
  const watched = draft.solar_items_to_watch
  const solarChoices = [
    ...solarItems.map((item) => {
      const solarSource = itemSource(item, 'solar')
      const row = solarRows.find((r) => r.source === solarSource)
      return {
        value: item.id,
        label: item.name,
        details: [
          solarSource,
          ...(row?.metrics.map((m) => m.text) ?? []),
          row !== undefined && !row.reporting ? notReportingText(row, timeZone) : '',
        ].filter((part) => part !== '').join(' · '),
      }
    }),
    // A saved choice that is not a solar item stays on screen, so it can be unticked.
    // While the items are loading none can be told from a missing one, so none is listed.
    ...(itemsLoading ? [] : watched)
      .filter((id) => !solarItems.some((item) => item.id === id))
      .map((id) => {
        const other = items.find((item) => item.id === id)
        return other !== undefined
          ? { value: id, label: `${other.name} · no solar charger source`, details: '' }
          : { value: id, label: `${id} · not an equipment item`, details: '' }
      }),
  ]
  const unclaimedSolar = solarRows.filter((row) => row.item === null).length
  const solarEmpty = itemsLoading ? null : (
    <p className="text-xs text-muted-foreground">
      {discovery.connected ? 'No solar charger items yet.' : "SignalK isn't connected."} Make the boat&apos;s solar controllers into items under Settings &gt; SignalK &gt; Discovery.
    </p>
  )

  return (
    <div className="grid min-w-0 gap-4">
      <Field data-invalid={heaterError ? true : undefined}>
        <FieldLabel htmlFor="hot-water-hot_water_heater">Hot water heater switch</FieldLabel>
        <select
          id="hot-water-hot_water_heater"
          className="h-9 w-full min-w-0 rounded-md border bg-transparent px-3 text-sm disabled:cursor-not-allowed disabled:opacity-60"
          value={chosenSource !== '' ? SOURCE_PREFIX + chosenSource : draft.hot_water_heater}
          disabled={readOnly}
          onChange={(e) => chooseHeater(e.target.value)}
        >
          <option value="">Not set</option>
          {switchItems.map((item) => (
            <option key={item.id} value={item.id}>{item.name} · {itemSource(item, 'switch')}</option>
          ))}
          {circuitHeater && <option value={circuitHeater.id}>{circuitHeater.name} · {itemSource(circuitHeater, 'switch')}</option>}
          {pumpHeater && <option value={pumpHeater.id}>{pumpHeater.name} · {itemSource(pumpHeater, 'switch')}</option>}
          {heaterMissing && <option value={draft.hot_water_heater}>{heaterMissingLabel}</option>}
          {boatSwitches.length > 0 && (
            <optgroup label="From the boat">
              {boatSwitches.map((source) => (
                <option key={source} value={SOURCE_PREFIX + source}>{source}</option>
              ))}
            </optgroup>
          )}
        </select>
        <FieldDescription>
          The switch that powers the heater, kept as an equipment item so it shows in Inventory. Choosing one from the boat makes the item when you save. SignalK must accept commands for the switch; Save checks.
        </FieldDescription>
        {heaterError && <FieldError>{heaterError}</FieldError>}
        {circuitHeater && <p data-testid="hot-water-circuit" className="text-xs text-amber-600 dark:text-amber-400">{circuitHeater.name} is a circuit; switching it switches everything on it. The heater needs a switch of its own.</p>}
        {pumpHeater && <p data-testid="hot-water-pump" className="text-xs text-amber-600 dark:text-amber-400">{pumpHeater.name} is a pump. The heater needs a switch of its own.</p>}
        {sensorLine !== null && <p data-testid="hot-water-sensor" className="text-xs text-muted-foreground">{sensorLine}</p>}
        {pathsError && <p role="alert" className="text-xs text-destructive">Couldn&apos;t list the boat&apos;s switches: {pathsError.message}</p>}
        {switchItems.length === 0 && boatSwitches.length === 0 && relayListRead && !heaterMissing && !circuitHeater && !pumpHeater && (
          <p className="text-xs text-muted-foreground">
            {!discovery.connected
              ? "SignalK isn't connected."
              : reportedSwitches.length === 0
                ? 'No switches found on the boat.'
                : 'Every switch on the boat already belongs to another item.'}
          </p>
        )}
      </Field>

      <ChoiceList
        multiple
        label="Solar charger items to watch"
        value={watched}
        disabled={readOnly}
        error={errorOf('solar_items_to_watch')}
        onChange={(next) => onChange({ solar_items_to_watch: next })}
        choices={solarChoices}
        details={(
          <>
            The heater counts a solar charger item as spare charge while it is held back because the batteries are full. Leave all unticked to leave solar out.
            {unclaimedSolar > 0 && ` ${unclaimedSolar} of the boat's solar controllers ${unclaimedSolar === 1 ? 'has' : 'have'} no item yet; make ${unclaimedSolar === 1 ? 'it' : 'them'} under Settings > SignalK > Discovery.`}
          </>
        )}
        empty={solarEmpty}
      />

      <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
        <Field data-invalid={errorOf('morning_time') ? true : undefined}>
          <FieldLabel htmlFor="hot-water-morning_time">Morning run starts</FieldLabel>
          <Input
            id="hot-water-morning_time"
            type="time"
            value={draft.morning_time}
            disabled={readOnly}
            onChange={(e) => onChange({ morning_time: e.target.value })}
          />
          <FieldDescription>The boat's own clock. The run only happens when the house bank is above the floor.</FieldDescription>
          {errorOf('morning_time') && <FieldError>{errorOf('morning_time')}</FieldError>}
        </Field>
        {HOT_WATER_SETTING_FIELDS.map((f) => (
          <Field key={f.key} data-invalid={errorOf(f.key) ? true : undefined}>
            <FieldLabel htmlFor={`hot-water-${f.key}`}>{f.label}</FieldLabel>
            <div className="flex items-center gap-2">
              <Input
                id={`hot-water-${f.key}`}
                type="number"
                inputMode={f.key === 'floor_percent' ? 'decimal' : 'numeric'}
                step={f.key === 'floor_percent' ? 'any' : 1}
                min={f.min}
                max={f.max}
                value={draft[f.key]}
                disabled={readOnly}
                onChange={(e) => onChange({ [f.key]: e.target.value })}
              />
              <span className="text-xs text-muted-foreground">{f.unit}</span>
            </div>
            <FieldDescription>{f.help}</FieldDescription>
            {errorOf(f.key) && <FieldError>{errorOf(f.key)}</FieldError>}
          </Field>
        ))}
      </div>
    </div>
  )
}
