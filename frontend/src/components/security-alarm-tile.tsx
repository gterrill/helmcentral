import { ShieldCheck } from 'lucide-react'
import { useState } from 'react'

import { Tile } from '@/components/ui/tile'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import type { SecurityMode, SecurityStatus } from '@/hooks/use-alarms'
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

/** The security alarm's switch, at the top of the Alarms page. */
export function SecurityAlarmTile({ status: heard }: { status: SecurityStatus }) {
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
    <Tile title="Security Alarm" icon={<ShieldCheck className="h-3.5 w-3.5 text-gauge-secondary" />}>
      <div className="flex flex-col gap-2">
        <ToggleGroup
          variant="outline"
          aria-label="Security alarm"
          value={[status.mode]}
          disabled={busy}
          onValueChange={(value) => { void choose(value[0] as SecurityMode | undefined) }}
        >
          {MODES.map(({ mode, label }) => (
            <ToggleGroupItem key={mode} value={mode} className="min-h-11 min-w-20">{label}</ToggleGroupItem>
          ))}
        </ToggleGroup>
        <p role="status" className="text-sm text-foreground/90">{modeSentence(status)}</p>
        {problem && <p className="text-xs text-amber-600 dark:text-amber-400">{problem}</p>}
        {error && <p role="alert" className="text-xs text-destructive">{error}</p>}
      </div>
    </Tile>
  )
}
