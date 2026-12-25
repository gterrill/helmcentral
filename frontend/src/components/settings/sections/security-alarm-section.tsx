import { Plus, Trash2 } from 'lucide-react'
import { useId, useState } from 'react'

import { ChoiceCheckbox, FormSection, SettingsLayout } from '@/components/patterns'
import { useSecurityAlarmSettingsFormContext, type SecurityCameraDraft } from '@/components/settings/security-alarm-context'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { useVesselStateSelector } from '@/hooks/use-vessel-state'
import { formatAlarmTime } from '@/lib/alarm-display'
import { errorMessage } from '@/lib/errors'
import { identifierInputProps, secretInputProps } from '@/lib/identifier-input'
import { selectTimeZone } from '@/lib/vessel-time'

/**
 * Settings -> Security alarm: the camera recorder, which of its cameras watch
 * in which mode, and the PIN. The alarm is switched on and off on the Security
 * Alarm tile, not here.
 */
export function SecurityAlarmSection() {
  const { draft, update, addCamera, updateCamera, removeCamera, hasPassword, pinSet, loadError, saveError } = useSecurityAlarmSettingsFormContext()
  const [pinOpen, setPinOpen] = useState(false)
  const id = useId()

  return (
    <SettingsLayout title="Security alarm">
      <FormSection
        title="Security PIN"
        description="Needed to turn the alarm off, to go from Away to Aboard, to acknowledge a security alarm, and to change these settings or ntfy's. Turning the alarm on needs none."
      >
        {(draft !== null || !loadError) && (
          <div className="flex items-center gap-3">
            <Button type="button" variant="outline" disabled={draft === null} onClick={() => setPinOpen(true)}>{pinSet ? 'Change PIN' : 'Set PIN'}</Button>
            {!pinSet && draft !== null && <p className="text-xs text-muted-foreground">No PIN is set, so the alarm can't be turned on.</p>}
          </div>
        )}
        <PinDialog open={pinOpen} onClose={() => setPinOpen(false)} />
      </FormSection>

      <FormSection
        title="Camera recorder"
        description="A Dahua recorder that detects people. Helmcentral only listens to it, so give it a recorder login that can view and not change anything. Turn the alarm off before changing these."
      >
        {loadError && <p role="alert" className="text-xs text-destructive">{loadError}</p>}
        {saveError && <p role="alert" className="text-xs text-destructive">{saveError}</p>}
        {draft === null && !loadError && <p className="text-xs uppercase tracking-[0.16em] text-muted-foreground">Loading…</p>}
        {draft !== null && (
          <div className="grid gap-3 sm:grid-cols-2">
            <Field>
              <FieldLabel htmlFor={`${id}-address`}>Recorder address</FieldLabel>
              <Input id={`${id}-address`} {...identifierInputProps} value={draft.address} placeholder="recorder.local" onChange={(e) => update({ address: e.target.value })} />
            </Field>
            <Field>
              <FieldLabel htmlFor={`${id}-user`}>User name</FieldLabel>
              <Input id={`${id}-user`} {...identifierInputProps} autoComplete="off" value={draft.username} onChange={(e) => update({ username: e.target.value })} />
            </Field>
            <Field>
              <FieldLabel htmlFor={`${id}-password`}>Password</FieldLabel>
              <Input
                id={`${id}-password`}
                type="password"
                {...secretInputProps}
                placeholder={hasPassword ? 'Saved — enter to replace' : ''}
                value={draft.password}
                onChange={(e) => update({ password: e.target.value })}
              />
            </Field>
          </div>
        )}
      </FormSection>

      {draft !== null && (
        <FormSection
          title="Cameras"
          description="Every camera here watches in Away. Each needs a person-detection rule set up on the recorder itself."
          action={<Button type="button" size="sm" variant="outline" onClick={addCamera}><Plus className="size-3.5" /> Add camera</Button>}
        >
          {draft.cameras.length === 0 && <p className="text-sm text-muted-foreground">No cameras yet.</p>}
          {draft.cameras.map((camera) => (
            <CameraRow key={camera.key} camera={camera} onChange={(patch) => updateCamera(camera.key, patch)} onRemove={() => removeCamera(camera.key)} />
          ))}
        </FormSection>
      )}
    </SettingsLayout>
  )
}

function CameraRow({ camera, onChange, onRemove }: { camera: SecurityCameraDraft; onChange: (patch: Partial<SecurityCameraDraft>) => void; onRemove: () => void }) {
  const id = useId()
  const timeZone = useVesselStateSelector(selectTimeZone)
  const seen = formatAlarmTime(camera.lastSeen, timeZone)
  return (
    <div className="rounded-md border bg-background/60 p-3">
      <div className="flex items-end gap-3">
        <Field className="w-20 shrink-0">
          <FieldLabel htmlFor={`${id}-channel`}>Channel</FieldLabel>
          <Input id={`${id}-channel`} inputMode="numeric" value={camera.channel} onChange={(e) => onChange({ channel: e.target.value })} />
        </Field>
        <Field className="min-w-0 flex-1">
          <FieldLabel htmlFor={`${id}-name`}>Camera name</FieldLabel>
          <Input id={`${id}-name`} value={camera.name} placeholder="Swim platform" onChange={(e) => onChange({ name: e.target.value })} />
        </Field>
        <Button type="button" size="icon" variant="ghost" aria-label={`Remove ${camera.name || 'camera'}`} onClick={onRemove}>
          <Trash2 className="size-4" />
        </Button>
      </div>
      <ChoiceCheckbox label="Watch in Aboard too" checked={camera.aboard} onCheckedChange={(aboard) => onChange({ aboard })} />
      <FieldDescription>{seen ? `Last saw someone ${seen}.` : 'Has not seen anyone yet. Walk past it to check.'}</FieldDescription>
    </div>
  )
}

const NO_PINS = { current: '', next: '', again: '' }

function PinDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { pinSet, savePin } = useSecurityAlarmSettingsFormContext()
  const id = useId()
  const [pins, setPins] = useState(NO_PINS)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const close = () => {
    if (busy) return
    setPins(NO_PINS)
    setError(null)
    onClose()
  }
  const submit = async () => {
    if (pins.next !== pins.again) {
      setError('The two new PINs are not the same.')
      return
    }
    setBusy(true)
    setError(null)
    try {
      await savePin(pins.current, pins.next)
      setPins(NO_PINS)
      onClose()
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }
  const field = (key: keyof typeof pins, label: string) => (
    <Field>
      <FieldLabel htmlFor={`${id}-${key}`}>{label}</FieldLabel>
      <Input id={`${id}-${key}`} type="password" inputMode="numeric" {...secretInputProps} value={pins[key]} onChange={(e) => setPins((p) => ({ ...p, [key]: e.target.value }))} />
    </Field>
  )

  return (
    <Dialog open={open} onOpenChange={(next) => { if (!next) close() }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{pinSet ? 'Change the security PIN' : 'Set a security PIN'}</DialogTitle>
          <DialogDescription>6 to 12 digits.</DialogDescription>
        </DialogHeader>
        {pinSet && field('current', 'Current PIN')}
        {field('next', 'New PIN')}
        {field('again', 'New PIN again')}
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
        <DialogFooter>
          <Button type="button" variant="outline" disabled={busy} onClick={close}>Cancel</Button>
          <Button type="button" disabled={busy || pins.next === '' || (pinSet && pins.current === '')} onClick={() => { void submit() }}>{busy ? 'Saving…' : 'Save PIN'}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
