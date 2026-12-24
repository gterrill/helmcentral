import { useId, useState } from 'react'

import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { secretInputProps } from '@/lib/identifier-input'
import { isSubmitEnter } from '@/lib/keyboard'
import { usePinAsk } from '@/lib/security-pin'

/** The one prompt withSecurityPin asks through. App mounts it once. */
export function SecurityPinDialog() {
  const id = useId()
  const ask = usePinAsk()
  const [pin, setPin] = useState('')

  const submit = () => {
    if (!ask || ask.busy || pin === '') return
    setPin('')
    ask.submit(pin)
  }

  const cancel = () => {
    if (ask?.busy) return
    setPin('')
    ask?.cancel()
  }

  return (
    <Dialog
      open={ask !== null}
      onOpenChange={(open) => { if (!open) cancel() }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Security alarm</DialogTitle>
        </DialogHeader>
        <Label htmlFor={id}>Security PIN</Label>
        <Input
          id={id}
          type="password"
          inputMode="numeric"
          {...secretInputProps}
          value={pin}
          onChange={(e) => setPin(e.target.value)}
          onKeyDown={(e) => { if (isSubmitEnter(e)) submit() }}
          autoFocus
        />
        {ask?.error && <p role="alert" className="text-sm text-destructive">{ask.error}</p>}
        <DialogFooter>
          <Button type="button" variant="outline" disabled={ask?.busy} onClick={cancel}>Cancel</Button>
          <Button type="button" disabled={ask?.busy || pin === ''} onClick={submit}>{ask?.busy ? 'Checking…' : 'OK'}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
