import { TriangleAlert } from 'lucide-react'

import type { PumpedTank } from '@/components/floorplan-tank-pumps'
import type { FloorplanPin } from '@/lib/dashboard-widgets'
import type { ShownReading } from '@/lib/floorplan-readings'
import { severityTextClass } from '@/lib/severity'
import { cn } from '@/lib/utils'

export interface Entry {
  key: number
  pin: FloorplanPin | null
  shown: ShownReading
  /** The tank this reading is the level of, when it has a pump. */
  tank?: PumpedTank
}

export type Pinned = Entry & { pin: FloorplanPin }

/** An entry's place as the button that opens its pumps, or null where the place is plain. */
export type PumpButton = (entry: Entry, place: React.ButtonHTMLAttributes<HTMLButtonElement> & { 'data-testid'?: string }) => React.ReactNode

export function Value({ shown, className }: { shown: ShownReading; className: string }) {
  return (
    <span data-big={shown.big ? '' : undefined} className={cn('font-display tabular-nums leading-none', severityTextClass(shown.severity ?? null, 'text-foreground'), className)}>
      {shown.text}
    </span>
  )
}

/** Read out in order: the name, the value, why there is none, and the warning. */
export const Pause = () => <span className="sr-only">, </span>

export function Warning({ shown }: { shown: Pick<ShownReading, 'levelPhrase' | 'severity'> }) {
  if (!shown.levelPhrase) return null
  return (
    <span role="img" aria-label={shown.levelPhrase} className={cn('inline-flex shrink-0', severityTextClass(shown.severity ?? null, 'text-foreground'))}>
      <TriangleAlert aria-hidden="true" className="size-4" />
    </span>
  )
}

export function Notes({ shown, className }: { shown: ShownReading; className?: string }) {
  return (
    <>
      {shown.note && (
        <>
          <Pause />
          <span className={cn('text-xs text-muted-foreground', className)}>{shown.note}</span>
        </>
      )}
      {shown.caution && (
        <>
          <Pause />
          <span className={cn('text-xs text-amber-600', className)}>{shown.caution}</span>
        </>
      )}
      {shown.pump && (
        <>
          <Pause />
          <span className={cn('text-xs', shown.pump === 'Still on' ? 'font-semibold text-red-600' : 'text-muted-foreground', className)}>{shown.pump}</span>
        </>
      )}
    </>
  )
}

export function LevelBar({ bar, severity }: { bar: NonNullable<ShownReading['bar']>; severity: ShownReading['severity'] }) {
  return (
    <span aria-hidden="true" className="relative block h-1 w-full basis-full rounded-full bg-muted">
      <span
        className={cn('block h-full rounded-full', severity === 'alarm' ? 'bg-red-600' : severity ? 'bg-amber-600' : 'bg-muted-foreground/70')}
        style={{ width: `${bar.percent}%` }}
      />
      {bar.warnPercent !== null && (
        <span data-testid="level-mark" className="absolute -inset-y-0.5 w-px bg-foreground" style={{ left: `${bar.warnPercent}%` }} />
      )}
    </span>
  )
}

const LIST_CLASS = {
  column: 'flex flex-col gap-3',
  row: 'flex flex-wrap gap-x-8 gap-y-3',
  // As many columns as fit, so fewer readings start below the fold.
  columns: 'grid grid-cols-[repeat(auto-fill,minmax(12rem,1fr))] content-start gap-x-8 gap-y-3',
}

export function ReadingList({ entries, label, flow = 'column', control, pumpButton }: {
  entries: Entry[]
  label: string
  flow?: keyof typeof LIST_CLASS
  /** Makes an entry's row a button. */
  control?: (key: number) => React.ButtonHTMLAttributes<HTMLButtonElement>
  pumpButton?: PumpButton
}) {
  const row = flow === 'row'
  return (
    <ul aria-label={label} className={cn('min-w-0', LIST_CLASS[flow])}>
      {entries.map((entry) => {
        const { key, shown } = entry
        const shape = cn(
          'flex min-w-0 gap-x-2 gap-y-1',
          shown.big ? 'flex-col items-start' : cn('flex-wrap content-start items-baseline', row ? 'min-w-32' : 'justify-between'),
        )
        const content = (
          <>
            <span className="min-w-0 truncate text-xs text-muted-foreground">{shown.name}</span>
            <Pause />
            <span className="flex items-center gap-1.5">
              <Value shown={shown} className={shown.big ? (row ? 'text-5xl' : 'text-6xl') : 'text-[22px]'} />
              <Warning shown={shown} />
            </span>
            <Notes shown={shown} className={shown.big ? undefined : 'basis-full'} />
            {shown.bar && <LevelBar bar={shown.bar} severity={shown.severity} />}
          </>
        )
        const pumps = pumpButton?.(entry, { className: cn(shape, 'min-h-11 w-full content-center text-left'), children: content })
        if (pumps) return <li key={key} className="flex min-w-0">{pumps}</li>
        if (!control) return <li key={key} className={shape}>{content}</li>
        return (
          <li key={key} className="flex min-w-0">
            <button
              type="button"
              {...control(key)}
              className={cn(shape, 'min-h-11 w-full cursor-pointer content-center rounded-md text-left focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring')}
            >
              {content}
            </button>
          </li>
        )
      })}
    </ul>
  )
}
