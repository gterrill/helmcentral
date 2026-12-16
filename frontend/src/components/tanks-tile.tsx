import { faucet } from '@lucide/lab'
import { Droplet, Droplets, Fuel, Icon } from 'lucide-react'
import { memo, useState } from 'react'

import { TankPumpsPanel } from '@/components/pump-control'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Tile } from '@/components/ui/tile'
import { usePumpsState, type Pump } from '@/hooks/use-pumps-state'
import { useTanksState, type TankLevel } from '@/hooks/use-tanks-state'
import { useVesselStateSelector } from '@/hooks/use-vessel-state'
import { selectTimeZone } from '@/lib/vessel-time'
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
  /** Rows with a pump open the pump panel. False on a wall display and while the layout is edited, where the row is plain. */
  interactive?: boolean
  /** The session may not write: the panel shows state and no buttons. */
  readOnly?: boolean
  timeZone?: string
}

const NO_PUMPS: Pump[] = []
const NO_VALUE = '—'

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
  timeZone,
}: TanksTileProps) {
  const [openTankId, setOpenTankId] = useState<string | null>(null)
  const feedStale = isStale(lastUpdateAgeS)
  const visibleTanks = tanks.slice(0, 8)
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

                  // A pump on this tank (the server joins them by the tank's id; an
                  // empty id joins nothing). Its words replace the status word and
                  // leave the level's tone alone. A lost pumps stream or a stale tank
                  // feed shows no PUMPING: neither can vouch for it. STILL ON is the
                  // pump's own alarm and does not wait for the level.
                  const tankPumps = tank.id === '' ? [] : pumps.filter((pump) => pump.tank_id === tank.id)
                  const stillOn = pumpsLive && tankPumps.some((pump) => pump.still_on)
                  const pumping = !stillOn && pumpsLive && percent !== null && tankPumps.some((pump) => pump.pumping)
                  const pumpWord = stillOn ? 'STILL ON' : pumping ? 'PUMPING' : null
                  // While this row's panel is open the panel announces the pump; saying it here too would be twice.
                  const panelOpen = openTankId === tank.id
                  const announce = panelOpen ? '' : stillOn ? `${tank.label}: pump still on` : pumping ? `${tank.label}: pumping` : ''

                  const row = (
                    <>
                      <span className="grid h-6 w-6 shrink-0 place-items-center">{tankKindIcon(tank.kind)}</span>
                      <span className={cn('w-28 shrink-0 font-display text-sm uppercase leading-tight tracking-[0.08em] sm:w-32', toneTextClass(tone))}>
                        {tank.label}
                      </span>
                      <span className="block h-5 min-w-0 flex-1 overflow-hidden rounded-md border bg-muted/30">
                        <span className={cn('block h-full transition-[width] duration-500', toneBarClass(tone))} style={{ width: `${percent ?? 0}%` }} />
                      </span>
                      <span className="flex w-20 shrink-0 flex-col items-end">
                        <span className={cn('font-display text-2xl leading-none tabular-nums', toneTextClass(tone))}>{percentLabel}</span>
                        <span
                          className={cn(
                            'font-display text-[10px] uppercase leading-none',
                            stillOn
                              ? 'font-semibold tracking-[0.12em] text-red-600'
                              : pumpWord || fillWord ? 'tracking-[0.06em] text-muted-foreground' : cn('tracking-[0.12em]', toneWordClass(tone)),
                          )}
                        >
                          {pumpWord ? (
                            pumpWord
                          ) : fillWord ? (
                            <>
                              <span aria-hidden="true">{fillWord.text}</span>
                              <span className="sr-only">{fillWord.spoken}</span>
                            </>
                          ) : (
                            toneWord
                          )}
                        </span>
                      </span>
                    </>
                  )

                  if (tankPumps.length === 0) {
                    return <div key={tank.id} className="flex items-center gap-3">{row}</div>
                  }

                  return (
                    <div key={tank.id} className="relative">
                      {interactive ? (
                        <Popover open={panelOpen} onOpenChange={(open) => setOpenTankId(open ? tank.id : null)}>
                          <PopoverTrigger
                            className={cn(
                              'relative flex w-full cursor-pointer items-center gap-3 rounded-md text-left',
                              // A 44px touch target without a taller row: the hit area reaches 10px past it.
                              "after:absolute after:-inset-y-2.5 after:inset-x-0 after:content-['']",
                              'ring-offset-background focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2',
                            )}
                          >
                            {row}
                            <span className="sr-only">. Opens the pump controls.</span>
                          </PopoverTrigger>
                          <PopoverContent align="center" className="max-h-(--available-height) w-[min(92vw,24rem)] overflow-y-auto p-3">
                            <TankPumpsPanel tankName={tank.label} level={percent} pumps={tankPumps} live={pumpsLive} readOnly={readOnly} timeZone={timeZone} />
                          </PopoverContent>
                        </Popover>
                      ) : (
                        <div className="flex items-center gap-3">{row}</div>
                      )}
                      <span role="status" className="sr-only">{announce}</span>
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
  const timeZone = useVesselStateSelector(selectTimeZone)
  return <TanksTile {...useTanksState()} pumps={pumps} pumpsLive={live} interactive={interactive} readOnly={readOnly} timeZone={timeZone} />
})
