import { HotWaterSetupForm } from '@/components/hot-water-setup-form'
import { FormSection, SettingsLayout } from '@/components/patterns'
import { useHotWaterSettingsFormContext } from '@/components/settings/hot-water-settings-context'

/**
 * Settings -> Hot water: everything about the heater in one form, the relay,
 * the solar chargers to watch and every time and threshold its rules use. The
 * Hot Water tile's Set up dialog opens the same form. The draft and the save
 * belong to HotWaterSettingsProvider, so this page is saved by the settings
 * page's own Save bar.
 */
export function HotWaterSection() {
  const { draft, setup, update, errors, serverErrors, loadError, saving } = useHotWaterSettingsFormContext()

  return (
    <SettingsLayout title="Hot water">
      <FormSection
        title="Hot water heater"
        description="The relay that switches the heater, the solar chargers it may use, and when it comes on and goes off by itself. Shore power runs it. Away from shore power it follows the charging, with a morning run and a floor that protects the house bank. Every Hot water tile and Mate use these settings."
      >
        {loadError && <p role="alert" className="text-xs text-destructive">{loadError}</p>}
        {draft === null && !loadError && (
          <p className="text-xs uppercase tracking-[0.16em] text-muted-foreground">Loading…</p>
        )}
        {draft !== null && <HotWaterSetupForm draft={draft} onChange={update} errors={errors} serverErrors={serverErrors} readOnly={saving} savedSetup={setup} />}
      </FormSection>
    </SettingsLayout>
  )
}
