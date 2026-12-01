import { FormSection, SettingsLayout } from '@/components/patterns'
import { useHotWaterSettingsFormContext } from '@/components/settings/hot-water-settings-context'
import { Field, FieldDescription, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { HOT_WATER_SETTING_FIELDS } from '@/lib/hot-water'

/**
 * Settings -> Hot water: every time and threshold the heater's rules use. The
 * relay and the solar chargers to watch are chosen under SignalK > Roles. The
 * draft and the save belong to HotWaterSettingsProvider, so this page is saved
 * by the settings page's own Save bar.
 */
export function HotWaterSection() {
  const { draft, setField, errors, loadError } = useHotWaterSettingsFormContext()

  return (
    <SettingsLayout title="Hot water">
      <FormSection
        title="Timing and limits"
        description="When the hot water heater comes on and goes off by itself. Shore power runs it. Away from shore power it follows the charging, with a morning run and a floor that protects the house bank. Choose the relay and the solar chargers to watch under Settings > SignalK > Roles."
      >
        {loadError && <p role="alert" className="text-xs text-destructive">{loadError}</p>}
        {draft === null && !loadError && (
          <p className="text-xs uppercase tracking-[0.16em] text-muted-foreground">Loading…</p>
        )}
        {draft !== null && (
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
            <Field data-invalid={errors.morning_time ? true : undefined}>
              <FieldLabel htmlFor="hot-water-morning_time">Morning run starts</FieldLabel>
              <Input
                id="hot-water-morning_time"
                type="time"
                value={draft.morning_time}
                onChange={(e) => setField('morning_time', e.target.value)}
              />
              <FieldDescription>The boat's own clock. The run only happens when the house bank is above the floor.</FieldDescription>
              {errors.morning_time && <FieldError>{errors.morning_time}</FieldError>}
            </Field>
            {HOT_WATER_SETTING_FIELDS.map((f) => (
              <Field key={f.key} data-invalid={errors[f.key] ? true : undefined}>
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
                    onChange={(e) => setField(f.key, e.target.value)}
                  />
                  <span className="text-xs text-muted-foreground">{f.unit}</span>
                </div>
                <FieldDescription>{f.help}</FieldDescription>
                {errors[f.key] && <FieldError>{errors[f.key]}</FieldError>}
              </Field>
            ))}
          </div>
        )}
      </FormSection>
    </SettingsLayout>
  )
}
