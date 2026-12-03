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
  const { items } = useEquipment({})
  const switchItems = items
    .filter((item) => item.source_kind === 'switch')
    .sort((a, b) => a.name.localeCompare(b.name))
  const owned = new Set(switchItems.map((item) => item.signalk_source))
  // Called empty only once the list has been read.
  const relayListRead = !pathsLoading && !pathsError
  const boatSwitches = livePaths
    .map((p) => p.path)
    .filter(isSavableRelayPath)
    .map(switchSourceOfStatePath)
    .filter((source) => !owned.has(source))
    .sort()
  const chosenSource = draft.hot_water_heater_source
  // A chosen switch the boat has stopped reporting stays in the list.
  if (chosenSource !== '' && !boatSwitches.includes(chosenSource)) boatSwitches.push(chosenSource)
  const chosenItem = switchItems.find((item) => item.id === draft.hot_water_heater)
  // A saved heater whose item isn't in the list (still loading, or one that lost its switch) stays visible.
  const heaterMissing = draft.hot_water_heater !== '' && chosenItem === undefined
  const heaterMissingLabel = savedSetup !== null && savedSetup.hot_water_heater === draft.hot_water_heater && savedSetup.heater_name !== ''
    ? `${savedSetup.heater_name} · ${savedSetup.heater_source}`
    : 'Item no longer assigned'
  const heaterError = errorOf('hot_water_heater') ?? errorOf('hot_water_heater_source')

  const chooseHeater = (value: string) => {
    if (value.startsWith(SOURCE_PREFIX)) onChange({ hot_water_heater: '', hot_water_heater_source: value.slice(SOURCE_PREFIX.length) })
    else onChange({ hot_water_heater: value, hot_water_heater_source: '' })
  }

  const solarRows = discoveryRows(discovery, 'solar')
  const watched = draft.solar_chargers_to_watch
  const solarChoices = [
    ...solarRows.map((row) => ({
      value: row.instance,
      label: row.bus_name !== '' ? row.bus_name : `Solar charger ${row.instance}`,
      details: [row.source, ...row.metrics.map((m) => m.text), row.reporting ? '' : notReportingText(row, timeZone)].filter((part) => part !== '').join(' · '),
    })),
    // A saved choice the boat no longer reports stays on screen, so it can be unticked.
    ...watched
      .filter((id) => !solarRows.some((row) => row.instance === id))
      .map((id) => ({ value: id, label: `Solar charger ${id}`, details: 'not reporting now' })),
  ]
  const solarEmpty = !discovery.connected ? "SignalK isn't connected." : "The boat isn't reporting any solar chargers."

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
            <option key={item.id} value={item.id}>{item.name} · {item.signalk_source}</option>
          ))}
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
        {pathsError && <p role="alert" className="text-xs text-destructive">Couldn&apos;t list the boat&apos;s switches: {pathsError.message}</p>}
        {switchItems.length === 0 && boatSwitches.length === 0 && relayListRead && !heaterMissing && (
          <p className="text-xs text-muted-foreground">{discovery.connected ? 'No switches found on the boat.' : "SignalK isn't connected."}</p>
        )}
      </Field>

      <ChoiceList
        multiple
        label="Solar chargers to watch"
        value={watched}
        disabled={readOnly}
        error={errorOf('solar_chargers_to_watch')}
        onChange={(next) => onChange({ solar_chargers_to_watch: next })}
        choices={solarChoices}
        details="The heater counts a charger as spare charge while it is held back because the batteries are full. Leave all unticked to leave solar out."
        empty={<p className="text-xs text-muted-foreground">{solarEmpty}</p>}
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
