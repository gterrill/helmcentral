import { useState } from 'react'

import { HotWaterSetupForm } from '@/components/hot-water-setup-form'
import { HotWaterSettingsProvider, useHotWaterSettingsFormContext } from '@/components/settings/hot-water-settings-context'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'

interface HotWaterSetupDialogProps {
  open: boolean
  /** Only an admin can change the setup; anyone else sees it and no more. */
  canAdmin: boolean
  onClose: () => void
}

function SetupBody({ canAdmin, onClose }: { canAdmin: boolean; onClose: () => void }) {
  const { draft, update, errors, serverErrors, loadError, dirty, save, reset } = useHotWaterSettingsFormContext()
  const [saving, setSaving] = useState(false)
  const [saveError, setSaveError] = useState<string | null>(null)
  const invalid = Object.keys(errors).length > 0

  const onSave = async () => {
    setSaving(true)
    setSaveError(null)
    try {
      await save()
      onClose()
    } catch (err) {
      // A refusal that names a field shows under it; the line here says it too,
      // so a field scrolled out of sight is still explained.
      setSaveError(err instanceof Error ? err.message : 'Could not save the hot water setup.')
    } finally {
      setSaving(false)
    }
  }

  return (
    <>
      <DialogHeader>
        <DialogTitle>Set up the hot water heater</DialogTitle>
        <DialogDescription>
          These settings are shared by every Hot Water tile and by Mate, so a change here changes them everywhere. They are also under Settings &gt; Hot water.
        </DialogDescription>
      </DialogHeader>

      {loadError && <p role="alert" className="text-sm text-destructive">{loadError}</p>}
      {draft === null && !loadError && <p className="text-sm text-muted-foreground">Loading…</p>}
      {draft !== null && (
        <HotWaterSetupForm draft={draft} onChange={update} errors={errors} serverErrors={serverErrors} readOnly={!canAdmin || saving} />
      )}

      <DialogFooter>
        {!canAdmin && <p className="mr-auto text-sm text-muted-foreground">Only an admin can change these settings.</p>}
        {saveError && <p role="alert" className="mr-auto text-sm text-destructive">{saveError}</p>}
        {canAdmin ? (
          <>
            <Button variant="ghost" disabled={saving} onClick={() => { reset(); onClose() }}>Cancel</Button>
            <Button disabled={saving || draft === null || !dirty || invalid} onClick={() => { void onSave() }}>{saving ? 'Saving…' : 'Save'}</Button>
          </>
        ) : (
          <Button variant="ghost" onClick={onClose}>Done</Button>
        )}
      </DialogFooter>
    </>
  )
}

/**
 * The heater's whole setup in a dialog, for the Hot Water tile (ADR 0309). It
 * is the boat's, not the tile's: App owns it, as it owns the ribbon's dialog,
 * so every Hot Water tile and the add-a-tile flow open the same one. It
 * saves on its own, straight to the server, with its own Save and Cancel.
 */
export function HotWaterSetupDialog({ open, canAdmin, onClose }: HotWaterSetupDialogProps) {
  return (
    <Dialog open={open} onOpenChange={(next) => { if (!next) onClose() }}>
      <DialogContent className="max-h-[85vh] max-w-2xl overflow-y-auto">
        {/* Mounted with the dialog, so a closed one reads and holds nothing. */}
        <HotWaterSettingsProvider>
          <SetupBody canAdmin={canAdmin} onClose={onClose} />
        </HotWaterSettingsProvider>
      </DialogContent>
    </Dialog>
  )
}
