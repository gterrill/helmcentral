import { useState } from 'react'

import { HotWaterSetupDialog } from '@/components/hot-water-setup-dialog'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { makeHeaterFromSwitch } from '@/hooks/use-hot-water'
import { createSwitchItem } from '@/hooks/use-inventory'
import { ignoreNewGear, restoreNewGear } from '@/hooks/use-new-gear'
import { useSetupStatus } from '@/hooks/use-setup-status'
import { newGearSourceName, newGearSourceOfPath, newGearStep, type NewGearDetail, type NewGearSource } from '@/lib/setup-status'

interface NewGearDialogProps {
  open: boolean
  /** Only an admin can answer; anyone else reads the list. */
  canAdmin: boolean
  onClose: () => void
  /** "Add an item" for a source that isn't a switch: the host goes to Discovery's list for that kind. */
  onAddItem: (kind: string) => void
}

function failure(err: unknown, fallback: string): string {
  return err instanceof Error && err.message !== '' ? err.message : fallback
}

interface RowProps {
  source: NewGearSource
  detail: NewGearDetail
  /** Why the row can't be answered now, or null. */
  lockedReason: string | null
  onHeater: (source: NewGearSource) => Promise<void>
  onAddItem: (kind: string) => void
}

function GearRow({ source, detail, lockedReason, onHeater, onAddItem }: RowProps) {
  const name = newGearSourceName(source)
  const [naming, setNaming] = useState(false)
  const [itemName, setItemName] = useState(name)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const locked = lockedReason !== null || busy

  const run = async (task: () => Promise<void>, fallback: string) => {
    setBusy(true)
    setError(null)
    try {
      await task()
    } catch (err) {
      setError(failure(err, fallback))
    } finally {
      setBusy(false)
    }
  }

  return (
    <li className="flex min-w-0 flex-col gap-2 rounded-md border border-border p-3">
      <p className="flex min-w-0 items-baseline gap-2">
        <span className="shrink-0 text-[10px] font-medium uppercase tracking-[0.14em] text-muted-foreground">{source.kind_label}</span>
        <span className="min-w-0 truncate text-sm font-medium text-foreground" title={source.path}>{name}</span>
      </p>
      {source.kind === 'switch' ? (
        <>
          <p className="text-sm text-muted-foreground">What does this switch power?</p>
          {naming ? (
            <div className="flex flex-wrap items-center gap-2">
              <Input
                aria-label={`Name for ${name}`}
                className="min-w-0 max-w-xs flex-1"
                value={itemName}
                disabled={locked}
                onChange={(e) => setItemName(e.target.value)}
              />
              <Button
                type="button"
                size="sm"
                disabled={locked || itemName.trim() === ''}
                onClick={() => { void run(async () => { await createSwitchItem(itemName.trim(), source.path) }, 'Could not add the item.') }}
              >
                Add item
              </Button>
              <Button type="button" size="sm" variant="ghost" disabled={busy} onClick={() => setNaming(false)}>Back</Button>
            </div>
          ) : (
            <div className="flex flex-wrap gap-2">
              {!detail.heater_set_up && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={locked}
                  onClick={() => { void run(() => onHeater(source), 'Could not set up the hot water heater.') }}
                >
                  Hot water heater
                </Button>
              )}
              <Button type="button" size="sm" variant="outline" disabled={locked} onClick={() => setNaming(true)}>Something else</Button>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                disabled={locked}
                onClick={() => { void run(() => ignoreNewGear(source.path), 'Could not ignore it.') }}
              >
                Ignore
              </Button>
            </div>
          )}
        </>
      ) : (
        <div className="flex flex-wrap gap-2">
          <Button type="button" size="sm" variant="outline" disabled={locked} onClick={() => onAddItem(source.kind)}>Add an item</Button>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={locked}
            onClick={() => { void run(() => ignoreNewGear(source.path), 'Could not ignore it.') }}
          >
            Ignore
          </Button>
        </div>
      )}
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    </li>
  )
}

/**
 * The "New on the boat" setup step's answers (ADR 0313): sources the boat has
 * reported steadily that no item owns. A switch asks what it powers; the hot
 * water heater answer makes the heater's item and opens the heater's setup
 * dialog. Anything else can be ignored, or given an item from Discovery. It
 * reads the server's step, so the list is whatever the server says is new.
 */
export function NewGearDialog({ open, canAdmin, onClose, onAddItem }: NewGearDialogProps) {
  const { status, loaded, error } = useSetupStatus()
  const [heaterOpen, setHeaterOpen] = useState(false)
  const step = newGearStep(status)
  const detail = step?.new_gear ?? null
  const blocked = step?.state === 'blocked'
  const lockedReason = !canAdmin ? 'Only an admin can answer these.' : (detail?.answers_blocked ?? null)

  const onHeater = async (source: NewGearSource) => {
    await makeHeaterFromSwitch(source.path)
    setHeaterOpen(true)
    onClose()
  }

  return (
    <>
      <Dialog open={open} onOpenChange={(next) => { if (!next) onClose() }}>
        <DialogContent className="max-h-[85vh] max-w-2xl overflow-y-auto">
          <DialogHeader>
            <DialogTitle>New on the boat</DialogTitle>
            <DialogDescription>
              The boat has been reporting these steadily, and no item owns them. Ignore any you don&apos;t want to keep track of.
            </DialogDescription>
          </DialogHeader>

          {error && !loaded && <p role="alert" className="text-sm text-destructive">Could not read the setup status: {error}</p>}
          {!loaded && !error && <p className="text-sm text-muted-foreground">Loading…</p>}
          {blocked && step && <p role="alert" className="text-sm text-destructive">{step.detail}</p>}
          {detail && detail.sources.length === 0 && <p className="text-sm text-muted-foreground">Nothing new is reporting.</p>}
          {detail && detail.sources.length > 0 && (
            <ul className="flex flex-col gap-2">
              {detail.sources.map((source) => (
                <GearRow
                  key={source.path}
                  source={source}
                  detail={detail}
                  lockedReason={lockedReason}
                  onHeater={onHeater}
                  onAddItem={(kind) => { onClose(); onAddItem(kind) }}
                />
              ))}
            </ul>
          )}
          {detail && detail.ignored.length > 0 && (
            <section className="flex flex-col gap-2" aria-label="Ignored sources">
              <h3 className="text-[10px] font-medium uppercase tracking-[0.14em] text-muted-foreground">Ignored</h3>
              <ul className="flex flex-col gap-1">
                {detail.ignored.map((path) => (
                  <IgnoredRow key={path} path={path} disabled={!canAdmin} />
                ))}
              </ul>
            </section>
          )}

          <DialogFooter>
            {lockedReason && detail && detail.sources.length > 0 && <p className="mr-auto text-sm text-muted-foreground">{lockedReason}</p>}
            <Button variant="ghost" onClick={onClose}>Done</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <HotWaterSetupDialog open={heaterOpen} canAdmin={canAdmin} onClose={() => setHeaterOpen(false)} />
    </>
  )
}

function IgnoredRow({ path, disabled }: { path: string; disabled: boolean }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const source = newGearSourceOfPath(path)
  return (
    <li className="flex min-w-0 flex-wrap items-center gap-2 text-sm text-muted-foreground">
      {source.kind_label !== '' && (
        <span className="shrink-0 text-[10px] font-medium uppercase tracking-[0.14em]">{source.kind_label}</span>
      )}
      <span className="min-w-0 truncate" title={path}>{newGearSourceName(source)}</span>
      <Button
        type="button"
        size="sm"
        variant="ghost"
        disabled={disabled || busy}
        onClick={() => {
          setBusy(true)
          setError(null)
          restoreNewGear(path)
            .catch((err: unknown) => setError(failure(err, 'Could not ask about it again.')))
            .finally(() => setBusy(false))
        }}
      >
        Ask again
      </Button>
      {error && <span role="alert" className="text-destructive">{error}</span>}
    </li>
  )
}
