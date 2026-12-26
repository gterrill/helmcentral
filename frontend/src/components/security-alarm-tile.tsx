import { ShieldCheck } from 'lucide-react'
import { memo, useState } from 'react'

import { Button } from '@/components/ui/button'
import { Tile } from '@/components/ui/tile'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { useSecurityStatus, type SecurityMode, type SecurityStatus } from '@/hooks/use-alarms'
import { apiRequest } from '@/lib/api-query'
import { errorMessage } from '@/lib/errors'
import { PinCancelledError, withSecurityPin } from '@/lib/security-pin'

const MODES: { mode: SecurityMode; label: string }[] = [
  { mode: 'off', label: 'Off' },
  { mode: 'aboard', label: 'Aboard' },
  { mode: 'away', label: 'Away' },
]

function modeSentence(status: SecurityStatus): string {
  if (status.mode !== status.effective) {
    const wait = `Away starts in ${status.away_in_seconds} ${status.away_in_seconds === 1 ? 'second' : 'seconds'}.`
    return status.effective === 'aboard' ? `${wait} The Aboard cameras are watching until then.` : wait
  }
  switch (status.mode) {
    case 'away': return 'Every camera is watching.'
    case 'aboard': return 'The Aboard cameras are watching.'
    default: return 'No camera raises an alarm. The recorder still records.'
  }
}

/** What would stop an alert reaching a phone, or null. */
function problemSentence(status: SecurityStatus): string | null {
  if (status.recorder === 'refused') return 'The camera recorder refused its login. Enter it again in Settings, Security alarm.'
  if (status.recorder === 'lost') return 'The camera recorder is not answering.'
  if (status.recorder === 'starting') return 'Waiting for the camera recorder to answer.'
  if (!status.ntfy_on) return 'ntfy is off, so no alert reaches a phone. Turn it on in Settings, Alarms.'
  return null
}

// The PIN prompt stays up, and can't be cancelled, until the request ends. A
// link that drops mid-request would otherwise leave it there for good.
const MODE_TIMEOUT_MS = 15_000
const NO_ANSWER = "The boat didn't answer in time. Check the mode before you try again."

const ICON = <ShieldCheck className="h-3.5 w-3.5 text-gauge-secondary" />

interface SecurityAlarmTileProps {
  /** Null until the alarms stream's first event: the tile shows a placeholder. */
  status: SecurityStatus | null
  /** Cosmetic only: the server refuses a change from a session that may not write. */
  readOnly?: boolean
  /** Opens Settings, Security alarm; absent where nobody can follow it. */
  onOpenSettings?: () => void
}

/** The security alarm's switch, a tile for any dashboard page. */
export function SecurityAlarmTile(props: SecurityAlarmTileProps) {
  return (
    <Tile title="Security Alarm" icon={ICON}>
      <SecurityAlarmControl {...props} />
    </Tile>
  )
}

/** What the tile shows inside its frame, for any tile that carries the switch. */
export function SecurityAlarmControl({ status, readOnly = false, onOpenSettings }: SecurityAlarmTileProps) {
  if (status === null) return <p className="text-sm text-muted-foreground">--</p>
  if (!status.set_up) {
    return (
      <div className="flex flex-col items-start gap-2">
        <p className="text-sm text-foreground/90">The security alarm isn&apos;t set up.</p>
        {onOpenSettings && (
          <Button variant="outline" size="sm" className="h-8 text-xs" aria-label="Open Settings, Security alarm" onClick={onOpenSettings}>
            Settings, Security alarm
          </Button>
        )}
      </div>
    )
  }
  return <SecurityAlarmSwitch heard={status} readOnly={readOnly} />
}

function SecurityAlarmSwitch({ heard, readOnly }: { heard: SecurityStatus; readOnly: boolean }) {
  // The server's answer to a press stands until its next word on the stream.
  const [answer, setAnswer] = useState<{ after: SecurityStatus; status: SecurityStatus } | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const status = answer !== null && answer.after === heard ? answer.status : heard
  const problem = problemSentence(status)

  const choose = async (mode: SecurityMode | undefined) => {
    if (mode === undefined || mode === status.mode || busy) return
    setBusy(true)
    setError(null)
    try {
      const next = await withSecurityPin((pin) => apiRequest<SecurityStatus>('/api/security/mode', { method: 'PUT', json: { mode, pin }, signal: AbortSignal.timeout(MODE_TIMEOUT_MS) }))
      setAnswer({ after: heard, status: next })
    } catch (err) {
      if (err instanceof DOMException && err.name === 'TimeoutError') setError(NO_ANSWER)
      else if (!(err instanceof PinCancelledError)) setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="flex flex-col gap-2">
      {/* Three 80 px buttons where there is room; equal shares of less. */}
      <ToggleGroup
        variant="outline"
        aria-label="Security alarm"
        className="w-full max-w-64"
        value={[status.mode]}
        disabled={busy || readOnly}
        onValueChange={(value) => { void choose(value[0] as SecurityMode | undefined) }}
      >
        {MODES.map(({ mode, label }) => (
          <ToggleGroupItem key={mode} value={mode} className="min-h-11 min-w-0 flex-1 aria-pressed:border-primary aria-pressed:bg-primary/15 aria-pressed:text-primary">{label}</ToggleGroupItem>
        ))}
      </ToggleGroup>
      <p role="status" className="text-sm text-foreground/90">{modeSentence(status)}</p>
      {problem && <p className="text-xs text-amber-600 dark:text-amber-400">{problem}</p>}
      {readOnly && <p className="text-xs text-muted-foreground">View only: this sign-in can&apos;t switch the alarm.</p>}
      {error && <p role="alert" className="text-xs text-destructive">{error}</p>}
    </div>
  )
}

/**
 * The switch with its status from the alarms stream, so a status event
 * re-renders this and not the tile around it.
 */
export const LiveSecurityAlarmControl = memo(function LiveSecurityAlarmControl({ readOnly, onOpenSettings }: { readOnly?: boolean; onOpenSettings?: () => void }) {
  return <SecurityAlarmControl status={useSecurityStatus()} readOnly={readOnly} onOpenSettings={onOpenSettings} />
})

/** The Security Alarm tile with its status from the alarms stream. */
export const LiveSecurityAlarmTile = memo(function LiveSecurityAlarmTile({ readOnly, onOpenSettings }: { readOnly?: boolean; onOpenSettings?: () => void }) {
  return <SecurityAlarmTile status={useSecurityStatus()} readOnly={readOnly} onOpenSettings={onOpenSettings} />
})
