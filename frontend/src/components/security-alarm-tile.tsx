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

/**
 * True when moving from one mode to the other lowers the alarm, which takes the
 * PIN. Mirrors securityReduces in backend/security.go. A wall display has no
 * PIN box, so it leaves these buttons off.
 */
function lowers(from: SecurityMode, to: SecurityMode): boolean {
  return to !== from && (to === 'off' || from === 'away')
}

function wallSentence(mode: SecurityMode): string | null {
  if (mode === 'away') return 'Choose Aboard or Off from a phone or laptop.'
  if (mode === 'aboard') return 'Turn it off from a phone or laptop.'
  return null
}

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

const ICON = <ShieldCheck className="h-3.5 w-3.5 text-gauge-secondary" />

interface SecurityAlarmTileProps {
  /** Null until the alarms stream's first event: the tile shows a placeholder. */
  status: SecurityStatus | null
  /** On a wall display, which has no PIN prompt: it can arm, not lower the alarm. */
  wall?: boolean
  /** Cosmetic only: the server refuses a change from a session that may not write. */
  readOnly?: boolean
  /** Opens Settings, Security alarm; absent where nobody can follow it. */
  onOpenSettings?: () => void
}

/** The security alarm's switch, a tile for any dashboard page. */
export function SecurityAlarmTile({ status, wall = false, readOnly = false, onOpenSettings }: SecurityAlarmTileProps) {
  if (status === null) {
    return (
      <Tile title="Security Alarm" icon={ICON}>
        <p className="text-sm text-muted-foreground">--</p>
      </Tile>
    )
  }
  if (!status.set_up) {
    return (
      <Tile title="Security Alarm" icon={ICON}>
        <div className="flex flex-col items-start gap-2">
          <p className="text-sm text-foreground/90">The security alarm isn&apos;t set up.</p>
          {onOpenSettings && (
            <Button variant="outline" size="sm" className="h-8 text-xs" aria-label="Open Settings, Security alarm" onClick={onOpenSettings}>
              Settings, Security alarm
            </Button>
          )}
        </div>
      </Tile>
    )
  }
  return <SecurityAlarmSwitch heard={status} wall={wall} readOnly={readOnly} />
}

function SecurityAlarmSwitch({ heard, wall, readOnly }: { heard: SecurityStatus; wall: boolean; readOnly: boolean }) {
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
      const next = await withSecurityPin((pin) => apiRequest<SecurityStatus>('/api/security/mode', { method: 'PUT', json: { mode, pin } }))
      setAnswer({ after: heard, status: next })
    } catch (err) {
      if (!(err instanceof PinCancelledError)) setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Tile title="Security Alarm" icon={ICON}>
      <div className="flex flex-col gap-2">
        <ToggleGroup
          variant="outline"
          aria-label="Security alarm"
          value={[status.mode]}
          disabled={busy || readOnly}
          onValueChange={(value) => { void choose(value[0] as SecurityMode | undefined) }}
        >
          {MODES.map(({ mode, label }) => (
            <ToggleGroupItem key={mode} value={mode} disabled={wall && lowers(status.mode, mode)} className="min-h-11 min-w-20">{label}</ToggleGroupItem>
          ))}
        </ToggleGroup>
        <p role="status" className="text-sm text-foreground/90">{modeSentence(status)}</p>
        {problem && <p className="text-xs text-amber-600 dark:text-amber-400">{problem}</p>}
        {wall && wallSentence(status.mode) && <p className="text-xs text-muted-foreground">{wallSentence(status.mode)}</p>}
        {readOnly && <p className="text-xs text-muted-foreground">View only: this sign-in can&apos;t switch the alarm.</p>}
        {error && <p role="alert" className="text-xs text-destructive">{error}</p>}
      </div>
    </Tile>
  )
}

/** The Security Alarm tile with its status from the alarms stream. */
export const LiveSecurityAlarmTile = memo(function LiveSecurityAlarmTile({ wall, readOnly, onOpenSettings }: { wall?: boolean; readOnly?: boolean; onOpenSettings?: () => void }) {
  return <SecurityAlarmTile status={useSecurityStatus()} wall={wall} readOnly={readOnly} onOpenSettings={onOpenSettings} />
})
