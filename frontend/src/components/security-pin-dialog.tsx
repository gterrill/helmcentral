import { Delete } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'

import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { secretInputProps } from '@/lib/identifier-input'
import { isSubmitEnter } from '@/lib/keyboard'
import { usePinAsk } from '@/lib/security-pin'
import { cn } from '@/lib/utils'

const DIGITS = ['1', '2', '3', '4', '5', '6', '7', '8', '9']
const KEY_CLASS = 'h-11 text-lg tabular-nums'

interface SecurityPinDialogProps {
  /** Cancels the prompt after this long with no tap or keypress. A wall display sets it. */
  idleCancelMs?: number
  /** For a wall display mounted upside down: the dialog is outside the turned screen. */
  upsideDown?: boolean
  /**
   * Whether the box takes the focus on open, ready for a keyboard. A wall
   * display turns it off: its touchscreen would bring up its own keyboard over
   * the keypad.
   */
  focusBox?: boolean
}

/** The one prompt withSecurityPin asks through. App mounts it once on each route. */
export function SecurityPinDialog({ idleCancelMs, upsideDown = false, focusBox = true }: SecurityPinDialogProps) {
  const id = useId()
  const popupRef = useRef<HTMLDivElement>(null)
  const inputRef = useRef<HTMLInputElement>(null)
  const ask = usePinAsk()
  const [pin, setPin] = useState('')
  // Counts touches that may leave the PIN as it was, so the idle wait restarts.
  const [touches, setTouches] = useState(0)
  const touched = () => setTouches((n) => n + 1)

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

  useEffect(() => {
    if (idleCancelMs === undefined || !ask || ask.busy) return
    const timer = setTimeout(() => {
      setPin('')
      ask.cancel()
    }, idleCancelMs)
    return () => clearTimeout(timer)
  }, [idleCancelMs, ask, pin, touches])

  return (
    <Dialog
      open={ask !== null}
      onOpenChange={(open) => { if (!open) cancel() }}
    >
      {/* A wall strip is only 360 px tall, so a short screen puts the keypad beside the box. */}
      <DialogContent
        ref={popupRef}
        initialFocus={focusBox ? inputRef : popupRef}
        className={cn(
          'max-h-[100dvh] overflow-y-auto [@media(max-height:34rem)_and_(min-width:32rem)]:grid-cols-2',
          upsideDown && 'rotate-180',
        )}
        onPointerDown={touched}
        onKeyDown={touched}
      >
        <DialogHeader className="[@media(max-height:34rem)_and_(min-width:32rem)]:col-span-2">
          <DialogTitle>Security alarm</DialogTitle>
        </DialogHeader>
        <div className="flex min-w-0 flex-col gap-4">
          <Label htmlFor={id}>Security PIN</Label>
          <Input
            ref={inputRef}
            id={id}
            type="password"
            inputMode="numeric"
            {...secretInputProps}
            value={pin}
            onChange={(e) => setPin(e.target.value)}
            onKeyDown={(e) => { if (isSubmitEnter(e)) submit() }}
          />
          {ask?.error && <p role="alert" className="text-sm text-destructive">{ask.error}</p>}
        </div>
        <div className="grid grid-cols-3 gap-2 [@media(max-height:34rem)_and_(min-width:32rem)]:col-start-2 [@media(max-height:34rem)_and_(min-width:32rem)]:row-span-2 [@media(max-height:34rem)_and_(min-width:32rem)]:row-start-2">
          {DIGITS.map((digit) => (
            <Button key={digit} type="button" variant="outline" className={KEY_CLASS} disabled={ask?.busy} onClick={() => setPin((p) => p + digit)}>{digit}</Button>
          ))}
          <Button type="button" variant="outline" className="h-11" aria-label="Clear PIN" disabled={ask?.busy} onClick={() => setPin('')}>Clear</Button>
          <Button type="button" variant="outline" className={KEY_CLASS} disabled={ask?.busy} onClick={() => setPin((p) => p + '0')}>0</Button>
          <Button type="button" variant="outline" className="h-11" aria-label="Delete last digit" disabled={ask?.busy} onClick={() => setPin((p) => p.slice(0, -1))}>
            <Delete aria-hidden="true" />
          </Button>
        </div>
        <DialogFooter>
          <Button type="button" variant="outline" disabled={ask?.busy} onClick={cancel}>Cancel</Button>
          <Button type="button" disabled={ask?.busy || pin === ''} onClick={submit}>{ask?.busy ? 'Checking…' : 'OK'}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
