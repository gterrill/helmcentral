import { useEffect, useMemo, useState, type ReactNode } from 'react'

import { ChoiceList } from '@/components/patterns/choice-list'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { ScrollArea } from '@/components/ui/scroll-area'
import { useEquipment } from '@/hooks/use-inventory'
import { useOpenJobs } from '@/hooks/use-open-jobs'
import { plural } from '@/lib/inbox-api'
import { matchesAllWords } from '@/lib/word-match'

// The picker for "Add to equipment" and "Add to a job": the operator searches
// the boat's own list and chooses the item or job; nothing is guessed. Mounted
// only while open, so each opening starts fresh, with the item used last time
// highlighted if it is among those shown.

export type InboxTargetKind = 'equipment' | 'job'

interface TargetOption {
  id: string
  name: string
  detail: string
}

interface TargetList {
  options: TargetOption[]
  loading: boolean
  error: string | null
  /** The query the options on show were fetched for; it trails the box while typing pauses. */
  listedFor: string
}

/** How long the typing pauses before the box is asked. */
const SEARCH_DEBOUNCE_MS = 250

// The box searches equipment, so the picker finds what the Equipment screen
// finds: every word typed must hit the name, make, model, an alias or the
// zone name, in any order.
function useEquipmentTargets(query: string): TargetList {
  const [asked, setAsked] = useState('')
  useEffect(() => {
    const timer = setTimeout(() => setAsked(query.trim()), SEARCH_DEBOUNCE_MS)
    return () => clearTimeout(timer)
  }, [query])
  const { items, loading, error } = useEquipment({ q: asked })
  const options = useMemo<TargetOption[]>(() => items.map((i) => ({
    id: i.id,
    name: i.name,
    detail: [[i.manufacturer, i.model].filter(Boolean).join(' '), i.zone_name, i.status === 'stored' ? 'Stored' : ''].filter(Boolean).join(' · '),
  })), [items])
  return { options, loading, error, listedFor: asked }
}

// The box has no job search, and a boat has few open jobs: ask for them all,
// those on stored equipment too, and narrow here. The default listing is the
// open jobs, the only ones that take photos.
function useJobTargets(query: string): TargetList {
  const { jobs, loading, error } = useOpenJobs({ includeStored: true })
  const options = useMemo<TargetOption[]>(() => {
    return jobs
      .filter((j) => matchesAllWords(`${j.title} ${j.equipment_name}`, query))
      .map((j) => ({ id: j.id, name: j.title, detail: j.equipment_name }))
  }, [jobs, query])
  return { options, loading, error, listedFor: query }
}

const TARGETS = {
  equipment: { to: 'equipment', noun: 'equipment item', searchLabel: 'Search equipment', empty: 'No equipment matches.', useTargets: useEquipmentTargets },
  job: { to: 'a job', noun: 'job', searchLabel: 'Search jobs', empty: 'No open job matches.', useTargets: useJobTargets },
} as const

export interface InboxTargetDialogProps {
  kind: InboxTargetKind
  /** How many photos are being added; not used by 'choose'. */
  count?: number
  /** The item used last time on this device, only a starting highlight. */
  lastId: string | null
  onPick: (id: string, name: string) => void
  onClose: () => void
  /** 'add' files photos here; 'choose' only picks an equipment item to log a service on. */
  mode?: 'add' | 'choose'
  /** Goes into the search box, but only until the operator types there (even if they empty it again) or picks an item. It only searches; the operator still picks. */
  seedQuery?: string
  /** An item to have picked if it arrives while the seed is in the box, unless the operator has picked one. Once given, the item used last time no longer counts. The operator still confirms it. */
  seedId?: string
  /** A line under the search box; given a function, it is told whether the seed is still in the box as it was put there. */
  status?: ReactNode | ((seeded: boolean) => ReactNode)
}

// A dialog is mounted for one kind at a time, so the hook it calls never changes.
export function InboxTargetDialog({ kind, count = 0, lastId, onPick, onClose, mode = 'add', seedQuery, seedId, status }: InboxTargetDialogProps) {
  const target = TARGETS[kind]
  // What the operator has typed; null until they have, so the seed shows until then.
  const [typedQuery, setTypedQuery] = useState<string | null>(null)
  const query = typedQuery ?? seedQuery ?? ''
  const seeded = !!seedQuery && query === seedQuery // the seed is in the box, put there or typed
  const [pickedId, setPickedId] = useState<string | null>(null)
  const { options, loading, error, listedFor } = target.useTargets(query)
  // The seeded item that was offered: it arrived with its search in the box. It
  // stays offered when the operator then edits the search.
  const [offeredId, setOfferedId] = useState<string | null>(null)
  if (seeded && seedId && offeredId !== seedId) setOfferedId(seedId)
  // Add here files only to an item on show: the choice, or failing that the
  // fallback, counts only while it is among those listed. A search that hides
  // the choice clears it. A seeded item replaces the remembered one for good,
  // so editing the search never moves the choice to another item.
  const chosen = options.find((o) => o.id === (pickedId ?? (seedId ? offeredId : lastId))) ?? null
  // Picking settles the search on the query the list on show was fetched for,
  // which trails a seed that has just come until the debounce passes. The seed
  // stays in the box only if that list is its search.
  const settle = (id: string) => {
    setPickedId(id)
    setTypedQuery((q) => q ?? (seedQuery !== undefined && listedFor === seedQuery.trim() ? seedQuery : listedFor))
  }

  return (
    <Dialog open onOpenChange={(open) => { if (!open) onClose() }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{mode === 'choose' ? 'Log a service on equipment' : `Add ${plural(count, 'photo')} to ${target.to}`}</DialogTitle>
          <DialogDescription>Search, then pick the {target.noun}.</DialogDescription>
        </DialogHeader>
        <div className="flex min-w-0 flex-col gap-2">
          <Input
            type="search"
            aria-label={target.searchLabel}
            placeholder="Search"
            value={query}
            onChange={(e) => setTypedQuery(e.target.value)}
          />
          {typeof status === 'function' ? status(seeded) : status}
          {error && <p role="alert" className="text-sm text-destructive">Could not read the list: {error}</p>}
          <ScrollArea
            className="h-56 w-full min-w-0 rounded-md border"
            // A radio that is checked already fires no change event when tapped (or
            // when Space is pressed on it), only a click; that settles the pick too.
            onClick={(e) => {
              const el = e.target
              if (el instanceof HTMLInputElement && el.type === 'radio' && el.checked) settle(el.value)
            }}
          >
            <ChoiceList
              label={target.noun}
              labelHidden
              className="min-w-0 p-1"
              value={chosen?.id}
              onChange={settle}
              choices={options.map((o) => ({
                value: o.id,
                label: <span className="block truncate">{o.name}</span>,
                details: o.detail ? <span className="block truncate">{o.detail}</span> : undefined,
              }))}
              empty={
                loading ? <p className="p-3 text-sm text-muted-foreground">Loading…</p>
                : !error ? <p className="p-3 text-sm text-muted-foreground">{target.empty}</p>
                : null
              }
            />
          </ScrollArea>
          <Button type="button" disabled={!chosen} onClick={() => { if (chosen) onPick(chosen.id, chosen.name) }}>{mode === 'choose' ? 'Choose' : 'Add here'}</Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}
