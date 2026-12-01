import { ChoiceList } from '@/components/patterns'
import { Field, FieldDescription, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { useSignalKPaths } from '@/hooks/use-signalk-paths'
import { useVesselDiscovery } from '@/hooks/use-vessel-discovery'
import { useVesselStateSelector } from '@/hooks/use-vessel-state'
import {
  HOT_WATER_SETTING_FIELDS,
  isSavableRelayPath,
  type HotWaterSetupDraft,
  type HotWaterSetupField,
} from '@/lib/hot-water'
import { discoveryRows, notReportingText } from '@/lib/vessel-settings'
import { selectTimeZone } from '@/lib/vessel-time'

interface HotWaterSetupFormProps {
  draft: HotWaterSetupDraft
  onChange: (patch: Partial<HotWaterSetupDraft>) => void
  /** Why the draft can't be saved yet, by field. */
  errors: Partial<Record<HotWaterSetupField, string>>
  /** What the server refused on the last save, by field. */
  serverErrors?: Partial<Record<HotWaterSetupField, string>>
  /** Shows the values and changes nothing. */
  readOnly?: boolean
}

/**
 * Everything about the hot water heater in one form: the relay that switches
 * it, the solar chargers whose spare charge it may use, and the timings of its
 * rules. Settings > Hot water and the Hot Water tile's Set up dialog both
 * render it over the same draft (ADR 0309).
 */
export function HotWaterSetupForm({ draft, onChange, errors, serverErrors = {}, readOnly = false }: HotWaterSetupFormProps) {
  const { discovery } = useVesselDiscovery()
  const { paths: livePaths, loading: pathsLoading, error: pathsError } = useSignalKPaths(true)
  const timeZone = useVesselStateSelector(selectTimeZone)
  const errorOf = (field: HotWaterSetupField) => errors[field] ?? serverErrors[field]

  // The relay is a switch the boat reports, not an item. Whether the switch
  // takes commands is not in the live paths, so SignalK is asked when the
  // choice is saved, and its refusal shows here.
  const relayPaths = livePaths.map((p) => p.path).filter(isSavableRelayPath).sort()
  // Called not reporting only once the list has been read.
  const relayListRead = !pathsLoading && !pathsError
  const relayMissing = draft.hot_water_relay !== '' && !relayPaths.includes(draft.hot_water_relay)
  const relayError = errorOf('hot_water_relay')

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
      <Field data-invalid={relayError ? true : undefined}>
        <FieldLabel htmlFor="hot-water-hot_water_relay">Hot water heater relay</FieldLabel>
        <select
          id="hot-water-hot_water_relay"
          className="h-9 w-full min-w-0 rounded-md border bg-transparent px-3 text-sm disabled:cursor-not-allowed disabled:opacity-60"
          value={draft.hot_water_relay}
          disabled={readOnly}
          onChange={(e) => onChange({ hot_water_relay: e.target.value })}
        >
          <option value="">Not set</option>
          {relayPaths.map((path) => (
            <option key={path} value={path}>{path}</option>
          ))}
          {relayMissing && <option value={draft.hot_water_relay}>{draft.hot_water_relay}{relayListRead ? ' · not reporting' : ''}</option>}
        </select>
        <FieldDescription>The switch that powers the heater. SignalK must accept commands for it; Save checks.</FieldDescription>
        {relayError && <FieldError>{relayError}</FieldError>}
        {pathsError && <p role="alert" className="text-xs text-destructive">Couldn&apos;t list the boat&apos;s switches: {pathsError.message}</p>}
        {relayPaths.length === 0 && relayListRead && !relayMissing && (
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
