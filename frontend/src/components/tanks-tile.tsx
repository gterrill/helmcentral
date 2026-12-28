import { faucet } from '@lucide/lab'
import { Droplet, Droplets, Fuel, Icon } from 'lucide-react'
import { memo } from 'react'

import { PUMP_COLUMN_CLASS } from '@/components/pump-power-button'
import { TankPumpSlot } from '@/components/tank-pump-slot'
import { Tile } from '@/components/ui/tile'
import { usePumpsState, type Pump } from '@/hooks/use-pumps-state'
import { useTanksState, type TankLevel } from '@/hooks/use-tanks-state'
import { pumpsOnTank } from '@/lib/pumps'
import { fillingWord, isLowBadKind, tankTone, type TankTone } from '@/lib/tank-levels'
import { worstZoneState, type ZoneState } from '@/lib/severity'
import { formatDataAge, isStale } from '@/lib/staleness'
import { cn } from '@/lib/utils'

type TanksTileProps = {
  tanks: TankLevel[]
  loading: boolean
  /** Why the tanks have no levels (ADR 0214), shown instead of the list. */
  error?: string | null
  /**
   * Seconds since the tanks feed last reported, or null if the upstream
   * source carries no age at all. `useTanksState`'s payload does not
   * currently publish one (see hooks/use-tanks-state.ts) — a null age reads
   * as "not stale" rather than being defaulted to a number, per the
   * fail-fast/no-masking policy: this tile cannot claim staleness it has no
   * evidence for.
   */
  lastUpdateAgeS: number | null
  /** The pumps, joined to tanks by tank id. */
  pumps?: Pump[]
  /** The pumps stream is connected and heard; without it no pump word is shown. */
  pumpsLive?: boolean
  /** A pump's power button can be pressed. False on a wall display and while the layout is edited, where it is only a mark. */
  interactive?: boolean
  /** The session may not write: the power button is greyed. */
  readOnly?: boolean
}

const NO_PUMPS: Pump[] = []
const NO_VALUE = '—'
/**
 * On a tile under 21rem wide (an iPad held upright) the name takes a line of its
 * own beside the icon, and the bar, percent and power button go under it. On
 * one line they would run off the tile, and Stop with them.
 */
const NARROW_LABEL_CLASS = '@max-[21rem]:w-auto @max-[21rem]:basis-[calc(100%-2rem)]'
const STATUS_SLOT_CLASS = 'flex h-3 items-center justify-end gap-1 whitespace-nowrap font-display uppercase leading-none'

function clampPercent(value: number) {
  return Math.max(0, Math.min(100, value))
}

function tankToneFor(tank: TankLevel, percent: number): TankTone {
  return tankTone(tank.kind, percent, tank)
}

/** TankTone in the tile-edge vocabulary (ADR 0081). */
const TONE_STATE: Record<TankTone, ZoneState> = { critical: 'alarm', warn: 'warn', normal: 'normal' }

/**
 * The non-colour channel a red/green-colour-deficient operator (or anyone
 * reading a washed-out screen in direct sun) gets instead of the tone colour
 * alone: OK for a healthy tank, LOW/HIGH for whichever direction is bad for
 * this tank kind once it crosses the warn threshold, CRIT past that. This is
 * the accessible signal; the colour below is reinforcement, not the message.
 */
function tankToneWord(kind: TankLevel['kind'], tone: TankTone): string {
  if (tone === 'normal') {
    return 'OK'
  }

  if (tone === 'critical') {
    return 'CRIT'
  }

  return isLowBadKind(kind) ? 'LOW' : 'HIGH'
}

// A healthy tank is visually neutral (Rationed Colour Rule): colour is spent
// only at warn and critical, never on the normal reading.
function toneTextClass(tone: TankTone): string {
  if (tone === 'critical') return 'text-red-600'
  if (tone === 'warn') return 'text-amber-600'
  return 'text-foreground'
}

function toneBarClass(tone: TankTone): string {
  if (tone === 'critical') return 'bg-red-600'
  if (tone === 'warn') return 'bg-amber-600'
  return 'bg-muted-foreground/70'
}

function toneWordClass(tone: TankTone): string {
  return tone === 'normal' ? 'text-muted-foreground' : toneTextClass(tone)
}

function tankKindIcon(kind: TankLevel['kind']) {
  if (kind === 'fuel') {
    return <Fuel className="h-4 w-4 text-amber-600" aria-hidden="true" />
  }

  if (kind === 'waste') {
    return <Droplet className="h-4 w-4 text-amber-900" aria-hidden="true" />
  }

  return <Icon iconNode={faucet} className="h-4 w-4 text-emerald-700" aria-hidden="true" />
}

export const TanksTile = memo(function TanksTile({
  tanks,
  loading,
  error = null,
  lastUpdateAgeS,
  pumps = NO_PUMPS,
  pumpsLive = false,
  interactive = false,
  readOnly = false,
}: TanksTileProps) {
  const feedStale = isStale(lastUpdateAgeS)
  const visibleTanks = tanks.slice(0, 8)
  // With a pump anywhere on the tile, every row keeps the button's column.
  const hasPumps = visibleTanks.some((tank) => pumpsOnTank(pumps, tank.id).length > 0)
  // The server lists tanks grouped by category; each run of one category is
  // drawn as a group with a faint rule between groups.
  const tankGroups = visibleTanks.reduce<TankLevel[][]>((groups, tank) => {
    const last = groups[groups.length - 1]
    if (last && last[0].category === tank.category) {
      last.push(tank)
    } else {
      groups.push([tank])
    }
    return groups
  }, [])
  // Worst tone across the visible tanks, in the tile-edge vocabulary. A stale
  // feed's tanks all read null here (mirroring the JSX below), which is moot
  // anyway: Tile suppresses the state whenever `stale` is set.
  const state = worstZoneState(
    visibleTanks.map((tank) => {
      if (feedStale) return null
      return TONE_STATE[tankToneFor(tank, clampPercent(tank.level_percent))]
    }),
  )

  return (
    <Tile
      title="Tanks"
      className="@container"
      state={state}
      icon={<Droplets className="h-3.5 w-3.5 text-gauge-secondary" />}
      stale={feedStale}
      staleLabel={formatDataAge(lastUpdateAgeS)}
    >
      <div className="mt-3 space-y-2">
        {tankGroups.length > 0 ? (
          <div className="divide-y divide-border/60">
            {tankGroups.map((group) => (
              <div key={group[0].id} data-testid="tank-group" className="space-y-2 py-2 first:pt-0 last:pb-0">
                {group.map((tank) => {
                  // A stale feed is showing a historical artefact, not a live level —
                  // blanked rather than tinted by a tone it can no longer vouch for.
                  const percent = feedStale ? null : clampPercent(tank.level_percent)
                  const tone: TankTone = percent === null ? 'normal' : tankToneFor(tank, percent)
                  const percentLabel = percent === null ? NO_VALUE : `${Math.round(percent)}%`
                  // The time to full (FILLING until there is one) takes the status word's place, and its colour: the
                  // fill is news, not a warning. The bar, label and percent keep
                  // the tone the alarm levels give them.
                  const fillWord = percent !== null && tank.filling ? fillingWord(tank.seconds_to_full) : null
                  const toneWord = percent === null ? NO_VALUE : tankToneWord(tank.kind, tone)

                  const tankPumps = pumpsOnTank(pumps, tank.id)
                  const word = (
                    <span
                      className={cn(
                        'font-display text-[10px] uppercase leading-none',
                        fillWord ? 'tracking-[0.06em] text-muted-foreground' : cn('tracking-[0.12em]', toneWordClass(tone)),
                      )}
                    >
                      {fillWord ? (
                        <>
                          <span aria-hidden="true">{fillWord.text}</span>
                          <span className="sr-only">{fillWord.spoken}</span>
                        </>
                      ) : (
                        toneWord
                      )}
                    </span>
                  )

                  // `status` is what a pump says in the word's place; `end` is the power button's column.
                  const row = (status: React.ReactNode, end: React.ReactNode) => (
                    <div className={cn('flex items-center @max-[21rem]:flex-wrap @max-[21rem]:gap-x-2 @max-[21rem]:gap-y-1', hasPumps ? 'gap-2 @min-[24rem]:gap-3' : 'gap-3')}>
                      <span className="grid h-6 w-6 shrink-0 place-items-center">{tankKindIcon(tank.kind)}</span>
                      <span className={cn('shrink-0 font-display text-sm uppercase leading-tight tracking-[0.08em]', hasPumps ? 'w-24 @min-[24rem]:w-32' : 'w-28 sm:w-32', NARROW_LABEL_CLASS, toneTextClass(tone))}>
                        {tank.label}
                      </span>
                      <span className="block h-5 min-w-0 flex-1 overflow-hidden rounded-md border bg-muted/30 @max-[21rem]:basis-10">
                        <span className={cn('block h-full transition-[width] duration-500', toneBarClass(tone))} style={{ width: `${percent ?? 0}%` }} />
                      </span>
                      <span className={cn('flex shrink-0 flex-col items-end', hasPumps ? 'w-[5.5rem]' : 'w-20')}>
                        <span className={cn('font-display text-2xl leading-none tabular-nums', toneTextClass(tone))}>{percentLabel}</span>
                        {/* A fixed height where pumps are shown, so a figure does not make the row taller than a word. */}
                        {hasPumps ? <span className={STATUS_SLOT_CLASS}>{status ?? word}</span> : word}
                      </span>
                      {end}
                    </div>
                  )
                  const spacer = hasPumps ? <span data-testid="pump-column-spacer" className={PUMP_COLUMN_CLASS} /> : null
                  const pumpProps = { live: pumpsLive, readOnly, interactive }

                  if (tankPumps.length === 1) {
                    return (
                      <TankPumpSlot key={`${tank.id} ${tankPumps[0].item_id}`} pump={tankPumps[0]} {...pumpProps}>
                        {({ status, button }) => row(status, button)}
                      </TankPumpSlot>
                    )
                  }

                  return (
                    <div key={tank.id} className="space-y-2.5">
                      {row(null, spacer)}
                      {tankPumps.map((pump) => (
                        <TankPumpSlot key={pump.item_id} pump={pump} {...pumpProps}>
                          {({ status, button }) => (
                            <div className="flex h-8 items-center gap-2 @min-[24rem]:gap-3 @max-[21rem]:h-auto @max-[21rem]:flex-wrap @max-[21rem]:justify-end">
                              <span className="w-6 shrink-0 @max-[21rem]:hidden" />
                              <span className="min-w-0 flex-1 truncate @max-[21rem]:basis-full font-display text-xs uppercase tracking-[0.08em]">{pump.name}</span>
                              <span className={cn(STATUS_SLOT_CLASS, 'w-[5.5rem] shrink-0')}>{status}</span>
                              {button}
                            </div>
                          )}
                        </TankPumpSlot>
                      ))}
                    </div>
                  )
                })}
              </div>
            ))}
          </div>
        ) : null}

        {error ? (
          <div role="alert" className="rounded-md border border-dashed bg-muted/25 px-3 py-4 text-center text-sm text-destructive">{error}</div>
        ) : null}

        {!loading && !error && visibleTanks.length === 0 ? (
          <div className="rounded-md border border-dashed bg-muted/25 px-3 py-4 text-center text-sm text-muted-foreground">No tank data available</div>
        ) : null}

        {loading ? (
          <div className="rounded-md border border-dashed bg-muted/25 px-3 py-4 text-center text-sm text-muted-foreground">Loading tank levels...</div>
        ) : null}
      </div>
    </Tile>
  )
})

/**
 * The Tanks tile: the tanks stream and the pumps stream. `interactive` is false
 * on a wall display and while the layout is edited; `readOnly` is a session
 * that may not write.
 */
export const LiveTanksTile = memo(function LiveTanksTile({ interactive = false, readOnly = false }: { interactive?: boolean; readOnly?: boolean }) {
  const { pumps, live } = usePumpsState()
  return <TanksTile {...useTanksState()} pumps={pumps} pumpsLive={live} interactive={interactive} readOnly={readOnly} />
})
