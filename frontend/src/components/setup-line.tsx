import { useState, type ReactNode } from 'react'

import { NewGearDialog } from '@/components/new-gear-dialog'
import { useSetupStatus } from '@/hooks/use-setup-status'
import {
  announcedSetupSteps,
  doneSetupCount,
  NEW_GEAR_STEP_ID,
  nextSetupStep,
  requiredSetupSteps,
  type SetupStep,
} from '@/lib/setup-status'

interface SetupLineProps {
  /** False on a wall display or for a read-only session: nothing is fetched or drawn. */
  enabled: boolean
  /** Only an admin can answer "New on the boat"; a session that can write still sees it, read-only. */
  canAdmin?: boolean
  onOpen: (step: SetupStep) => void
}

const barClass = 'flex min-w-0 shrink-0 items-center border-b px-2 py-1 sm:px-4'
const buttonClass = 'min-w-0 truncate text-xs text-muted-foreground underline-offset-2 hover:text-foreground hover:underline'

/**
 * One quiet line while first-run setup is unfinished: "Setup: 2 of 4 done ·
 * Next: House bank". It opens Settings -> SignalK at that step's control. There is
 * nothing to dismiss: it is drawn from the server's live setup status, so it
 * goes when the last step is done and returns if a step is undone later.
 *
 * Once setup is complete, an optional step that waits on an answer still shows
 * (ADR 0313): "New on the boat: 2 sources". It opens the answers in a dialog.
 * Other optional steps, such as the passage limits, never raise the line.
 */
export function SetupLine({ enabled, canAdmin = false, onOpen }: SetupLineProps) {
  const { status, loaded } = useSetupStatus(enabled)
  const [gearOpen, setGearOpen] = useState(false)
  if (!enabled || !loaded) return null

  const gear = announcedSetupSteps(status).find((s) => s.id === NEW_GEAR_STEP_ID)
  const sources = gear?.new_gear?.sources.length ?? 0
  const next = nextSetupStep(status) ?? requiredSetupSteps(status).find((s) => s.state !== 'done')

  let line: ReactNode = null
  if (!status.complete && next) {
    line = (
      <button type="button" className={buttonClass} onClick={() => onOpen(next)}>
        {`Setup: ${doneSetupCount(status)} of ${requiredSetupSteps(status).length} done · Next: ${next.title}`}
      </button>
    )
  } else if (gear) {
    line = (
      <button type="button" className={buttonClass} onClick={() => setGearOpen(true)}>
        {`New on the boat: ${sources === 1 ? '1 source' : `${sources} sources`} · Review`}
      </button>
    )
  }

  return (
    <>
      {line && <div className={barClass}>{line}</div>}
      <NewGearDialog
        open={gearOpen}
        canAdmin={canAdmin}
        onClose={() => setGearOpen(false)}
        onAddItem={(kind) => onOpen({
          id: NEW_GEAR_STEP_ID, title: 'New on the boat', state: 'todo', detail: '', optional: true,
          target: { section: 'signalk', control: `discovery-${kind}` },
        })}
      />
    </>
  )
}
