import { Check, Loader2, Paperclip, TriangleAlert, Wrench } from 'lucide-react'
import { useCallback, useState } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { fieldLabel, fieldView, fieldViewFillsWidth, formatFieldValue } from '@/components/assistant-proposal-views'
import type { AssistantProposal, AssistantProposalFile, AssistantProposalOp } from '@/hooks/use-assistant-conversations'
import { appliedProposalOf, applyAssistantProposal, dismissAssistantProposal, ProposalActionError, refusedProposalStatus, undoAssistantProposal } from '@/lib/assistant-proposal-actions'
import { cn } from '@/lib/utils'
import { errorMessage } from '@/lib/errors'

interface AssistantProposalCardProps {
  proposal: AssistantProposal
  /** Below write tier the card still shows what Mate proposed, with no way to
   * apply or dismiss it. */
  canWrite: boolean
  /** Called with the server's answer to a successful Apply or Dismiss, so the
   * thread holds the new status. */
  onChange: (proposal: AssistantProposal) => void
}

/**
 * The card under a Mate reply that proposes changes to records (ADR 0146,
 * ADR 0158). Each change shows its description and, field by field, what it
 * was and what it will be; a delete shows what goes with it. Once applied each
 * change links to the page that shows its record. Mate writes nothing: Apply is the operator's tap, and
 * the server runs every change together or none. The card always renders from
 * the stored status, so a reloaded thread shows an applied or dismissed card
 * as it was left.
 *
 * A stale proposal (the schedule changed after Mate proposed) is a 409 from
 * Apply and is stored server-side as stale with its reason: the card shows the
 * reason with no buttons, before and after a reload. Anything else that fails
 * leaves Apply available to retry.
 */
export function AssistantProposalCard({ proposal, canWrite, onChange }: AssistantProposalCardProps) {
  const changeCount = proposal.ops.length
  const [busy, setBusy] = useState<'apply' | 'dismiss' | 'attach' | null>(null)
  const [error, setError] = useState<string | null>(null)

  const run = useCallback(
    async (kind: 'apply' | 'dismiss') => {
      setBusy(kind)
      setError(null)
      try {
        const updated =
          kind === 'apply' ? await applyAssistantProposal(proposal.id) : await dismissAssistantProposal(proposal.id)
        onChange(updated)
        if (kind === 'apply') {
          const left = unattached(updated)
          if (left.length > 0) toast.warning(`Saved, but ${left.map((f) => f.filename).join(', ')} ${left.length === 1 ? "isn't" : "aren't"} attached`)
          else toast.success(`Applied ${changeCount} ${changeCount === 1 ? 'change' : 'changes'}`)
        }
      } catch (err) {
        const message = errorMessage(err)
        // A 409 from Apply names the stored status it refused for. Stale
        // carries its reason; a dismissed proposal (dismissed in another tab)
        // shows as dismissed. The thread holds the same, so a reload agrees.
        if (kind === 'apply' && err instanceof ProposalActionError && err.status === 409) {
          if (refusedProposalStatus(err) === 'dismissed') {
            onChange({ ...proposal, status: 'dismissed' })
          } else {
            onChange({ ...proposal, status: 'stale', staleReason: message })
          }
        } else {
          // Saved but not fully in effect: show it applied, with the reason kept.
          const saved = kind === 'apply' ? appliedProposalOf(err) : undefined
          if (saved) onChange(saved)
          setError(message)
        }
      } finally {
        setBusy(null)
      }
    },
    [proposal, onChange, changeCount],
  )

  // The entries are saved; Apply again only files what is not yet attached, so
  // there is nothing to confirm and a failure never takes the card back.
  const attach = useCallback(async () => {
    setBusy('attach')
    setError(null)
    try {
      onChange(await applyAssistantProposal(proposal.id))
    } catch (err) {
      const saved = appliedProposalOf(err)
      if (saved) onChange(saved)
      setError(errorMessage(err))
    } finally {
      setBusy(null)
    }
  }, [proposal.id, onChange])
  const canAttach = proposal.status === 'applied' && canWrite && unattached(proposal).some((f) => f.retry !== false)

  // A fact kept because the skipper asked is saved with the reply. Undo is the
  // server's: it removes the fact and stores the card as undone, or refuses
  // with a reason when the fact has been rewritten since.
  const keptFact = proposal.ops.some((op) => op.type === 'memory' && op.action === 'create')
  const replacesFact = proposal.ops.some((op) => op.type === 'memory' && op.action === 'update')
  const applyLabel = keptFact ? 'Remember this' : replacesFact ? 'Replace fact' : 'Apply'
  const [undoing, setUndoing] = useState(false)
  const undo = useCallback(async () => {
    setUndoing(true)
    setError(null)
    try {
      onChange(await undoAssistantProposal(proposal.id))
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setUndoing(false)
    }
  }, [proposal.id, onChange])

  const applied = proposal.status === 'applied'
  const dismissed = proposal.status === 'dismissed'
  const stale = proposal.status === 'stale'
  const undone = proposal.status === 'undone'
  const pending = proposal.status === 'pending'

  return (
    <section
      aria-label="Proposed changes"
      data-testid="assistant-proposal-card"
      data-status={proposal.status}
      className="flex min-w-0 flex-col gap-2 rounded-md border border-border bg-card p-3"
    >
      <div className="flex min-w-0 items-center gap-2">
        {applied ? (
          <Check className="h-3.5 w-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
        ) : (
          <Wrench className="h-3.5 w-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
        )}
        <span className="min-w-0 truncate text-[10px] font-medium uppercase tracking-wider text-muted-foreground">
          {changeCount === 1 ? 'Proposed change' : `Proposed changes (${changeCount})`}
        </span>
        <span className="ml-auto shrink-0 text-xs text-muted-foreground">
          {applied ? 'Applied' : dismissed ? 'Dismissed' : undone ? 'Undone' : stale ? (keptFact ? 'Not kept' : 'Out of date') : 'Not applied yet'}
        </span>
      </div>

      <ul className="flex min-w-0 flex-col gap-2">
        {proposal.ops.map((op, index) => (
          <li key={index} className="flex min-w-0 flex-col gap-1">
            <span
              className={cn('min-w-0 break-words text-sm', dismissed || stale || undone ? 'text-muted-foreground' : 'text-foreground', (dismissed || undone) && 'line-through')}
            >
              {applied && op.href && !op.hrefLabel ? (
                <a href={op.href} className="text-primary underline underline-offset-2">
                  {op.description}
                </a>
              ) : (
                op.description
              )}
            </span>
            {op.notes?.map((note) => (
              <p key={note} className="min-w-0 break-words text-xs text-muted-foreground">
                {note}
              </p>
            ))}
            <OpFields op={op} ops={proposal.ops} />
            {applied && op.files?.map((file) => <FileLine key={file.inboxId} file={file} />)}
            {applied && op.href && op.hrefLabel && (
              <a href={op.href} className="text-xs text-primary underline underline-offset-2">
                {op.hrefLabel}
              </a>
            )}
          </li>
        ))}
      </ul>

      {proposal.notes?.map((note) => (
        <p key={note} className="min-w-0 break-words text-xs text-muted-foreground">
          {note}
        </p>
      ))}

      {pending && !canWrite && (
        <p className="text-xs text-muted-foreground">Read-only session. Applying these changes needs write access.</p>
      )}

      {stale && (
        <p role="alert" className="text-xs text-destructive">
          {proposal.staleReason}
          {keptFact ? '' : ' Ask Mate to redo it.'}
        </p>
      )}

      {error !== null && (
        <p role="alert" className="text-xs text-destructive">
          {error}
        </p>
      )}

      {undone && keptFact && <p className="text-xs text-muted-foreground">Removed from Mate&apos;s memory</p>}
      {applied && keptFact && canWrite && (
        <div className="flex flex-wrap gap-2">
          <Button type="button" size="sm" variant="ghost" disabled={undoing} onClick={() => { void undo() }}>
            {undoing && <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />}
            Undo
          </Button>
        </div>
      )}

      {canAttach && (
        <div className="flex flex-wrap gap-2">
          <Button type="button" size="sm" disabled={busy !== null} onClick={() => { void attach() }}>
            {busy === 'attach' && <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />}
            {busy === 'attach' ? 'Attaching…' : 'Attach file'}
          </Button>
        </div>
      )}

      {pending && canWrite && (
        <div className="flex flex-wrap gap-2">
          <Button type="button" size="sm" disabled={busy !== null} onClick={() => { void run('apply') }}>
            {busy === 'apply' && <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />}
            {busy === 'apply' ? 'Applying…' : applyLabel}
          </Button>
          <Button type="button" size="sm" variant="ghost" disabled={busy !== null} onClick={() => { void run('dismiss') }}>
            Dismiss
          </Button>
        </div>
      )}
    </section>
  )
}

/** The files of an applied proposal that are not on their record. */
function unattached(proposal: AssistantProposal): AssistantProposalFile[] {
  return proposal.ops.flatMap((op) => op.files ?? []).filter((f) => f.status !== 'attached')
}

/** How filing one Inbox file went. The words and the icon carry it, not the colour. */
function FileLine({ file }: { file: AssistantProposalFile }) {
  const attached = file.status === 'attached'
  const Icon = attached ? Paperclip : TriangleAlert
  const reason = file.reason ? `: ${file.reason.replace(/\.$/, '')}` : ''
  return (
    <p className={cn('flex min-w-0 items-start gap-1.5 text-xs', attached ? 'text-muted-foreground' : 'text-foreground')}>
      <Icon className="mt-0.5 h-3.5 w-3.5 shrink-0" aria-hidden="true" />
      <span className="min-w-0 break-words">
        {attached ? `${file.filename} is attached to the log entry.${file.reason ? ` ${file.reason}` : ''}` :`${file.filename} isn't attached${reason}. The log entry is saved.`}
      </span>
    </p>
  )
}

/** The fields a change names. A create shows what it sets, an update what
 * changes, and a delete what the record held. A field with its own view (a
 * deck plan) shows that instead of text. */
function OpFields({ op, ops }: { op: AssistantProposalOp; ops: AssistantProposalOp[] }) {
  const names = Array.from(new Set([...Object.keys(op.before ?? {}), ...Object.keys(op.after ?? {})]))
  if (names.length === 0) return null
  const value = (data: Record<string, unknown> | undefined, name: string) =>
    fieldView(op.type, name, data?.[name]) ?? <span className="min-w-0 break-words">{formatFieldValue(data?.[name], ops, op.type, name)}</span>
  return (
    <dl className="flex min-w-0 flex-col gap-1 rounded-sm bg-muted/40 p-2 text-xs">
      {names.map((name) =>
        op.action === 'create' && fieldViewFillsWidth(op.type, name, op.after?.[name]) ? (
          <div key={name} className="flex min-w-0">
            {value(op.after, name)}
          </div>
        ) : (
        <div key={name} className="flex min-w-0 flex-wrap items-start gap-x-2 gap-y-1">
          <dt className="w-24 shrink-0 truncate text-muted-foreground">{fieldLabel(name, op.type)}</dt>
          <dd className="flex min-w-0 flex-1 flex-wrap items-start gap-x-2 gap-y-1 text-foreground">
            {op.action === 'delete' ? (
              value(op.before, name)
            ) : (
              <>
                {op.action === 'update' && (
                  <>
                    <span className="min-w-0 text-muted-foreground">{value(op.before, name)}</span>
                    <span aria-hidden="true" className="text-muted-foreground">
                      →
                    </span>
                  </>
                )}
                {value(op.after, name)}
              </>
            )}
          </dd>
        </div>
        ),
      )}
    </dl>
  )
}
