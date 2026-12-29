import { Map as MapIcon, Settings2 } from 'lucide-react'
import { memo, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'

import { DisplayTransformContext } from '@/components/display-shell'
import { FloorplanLightPanel } from '@/components/floorplan-light-panel'
import { isAbove, isBelow, lampTapped, ListPicture, Stage, useFailedPicture, useLayoutSize, type LightNow } from '@/components/floorplan-picture'
import { ReadingList, type Entry, type Pinned, type PumpButton } from '@/components/floorplan-reading-list'
import { PumpsFeed, TankPumpsButton, type PumpsFed } from '@/components/floorplan-tank-pumps'
import { LiveSecurityAlarmControl } from '@/components/security-alarm-tile'
import { Button } from '@/components/ui/button'
import { Popover } from '@/components/ui/popover'
import { Tile, tilePillButtonClass } from '@/components/ui/tile'
import { useFloorplanLight } from '@/hooks/use-floorplan-light'
import { useFloorplans } from '@/hooks/use-floorplans'
import { useEngineStatuses, useGaugeSubset, type EngineStatus } from '@/hooks/use-gauge-values'
import type { Pump } from '@/hooks/use-pumps-state'
import { useTankAlarmLevels, type TankLevel } from '@/hooks/use-tanks-state'
import type { FloorplanReading, FloorplanWidgetConfig } from '@/lib/dashboard-widgets'
import { propulsionId, type EquipmentTileContext } from '@/lib/equipment-tiles'
import { floorplanLayout, floorplanPictureUrl, type FloorplanLayout, type FloorplanSummary } from '@/lib/floorplan'
import { lightsOnce } from '@/lib/floorplan-levels'
import { lightPaths, lightState, lightsSummary, showLight } from '@/lib/floorplan-lights'
import { bindReading, showReading, type BoundReading } from '@/lib/floorplan-readings'
import { pumpsOnTank, tankPumpRun } from '@/lib/pumps'
import { cn } from '@/lib/utils'
import { useWallPageActive } from '@/lib/wall-page-active'

const NO_PUMPS: Pump[] = []

export interface FloorplanTileProps {
  config: FloorplanWidgetConfig
  /** Null until the list of plans has answered. */
  plans: FloorplanSummary[] | null
  plansError: string | null
  values: Record<string, number | null>
  ages: Record<string, number | null>
  engines: Record<string, EngineStatus | undefined>
  tanks: readonly TankLevel[]
  ctx: EquipmentTileContext
  distanceUnits: string
  /** The tile sits on a dark ground, so it draws the night picture. */
  night: boolean
  editing: boolean
  onConfigure: () => void
  /** The pumps, joined to tank readings by tank id. */
  pumps?: Pump[]
  /** The pumps stream is connected and heard; without it nothing is said of a pump. */
  pumpsLive?: boolean
  /** A tank reading with a pump opens the pump panel. False on a wall display. */
  interactive?: boolean
  /** The session may not write: no security switch, no switching lights and no running pumps. */
  readOnly?: boolean
  /** For the security switch; absent where nobody can follow it. */
  onOpenSecuritySettings?: () => void
}

/** The light whose panel is, or last was, open. */
interface PanelAt {
  light: number
  anchor: Element
  /** The button it was opened from, to give the focus back to. */
  opener: HTMLElement | null
  seq: number
  open: boolean
}

/** One number for each panel opened by any tile. */
let panelsOpened = 0

export const FloorplanTile = memo(function FloorplanTile({
  config, plans, plansError, values, ages, engines, tanks, ctx, distanceUnits, night, editing, onConfigure,
  readOnly, onOpenSecuritySettings, pumps = NO_PUMPS, pumpsLive = false, interactive = false,
}: FloorplanTileProps) {
  const [bodyRef, body] = useLayoutSize()
  const [areaRef, area] = useLayoutSize()
  const [failed, setFailed] = useFailedPicture()

  // The one level the tile draws: the top one.
  const planId: string | undefined = config.plans[0]
  const plan = plans?.find((p) => p.id === planId)
  const src = plan ? floorplanPictureUrl(plan, night) : null
  const picture = plan && src !== failed ? plan : null
  const title = plan?.name ?? 'Floorplan'

  const entries: Entry[] = config.readings.map((reading: FloorplanReading, key) => {
    const bound = bindReading(reading, ctx)
    const shown = showReading(bound, { values, ages, engines, tanks, imperial: distanceUnits === 'imperial' })
    // A pin on any other level has no picture here, so it is read in the column.
    const entry = { key, pin: reading.pin?.plan === planId ? reading.pin : null, shown }
    const id = bound.tankSource?.slice('tanks.'.length) ?? ''
    const onTank = pumpsOnTank(pumps, id)
    if (onTank.length === 0) return entry
    // A level that can't be read has no bar.
    const level = shown.bar?.percent ?? null
    const run = tankPumpRun(onTank, pumpsLive, level !== null)
    const name = tanks.find((t) => t.id === id)?.label ?? shown.name
    return {
      ...entry,
      shown: run ? { ...shown, pump: run === 'still_on' ? 'Still on' as const : 'Pumping' as const } : shown,
      tank: { id, name, level, pumps: onTank },
    }
  })
  const pinned = entries.filter((e): e is Pinned => e.pin !== null)
  const column = entries.filter((e) => !e.pin)
  const busiest = Math.max(pinned.filter(isAbove).length, pinned.filter(isBelow).length)
  const layout: FloorplanLayout = picture ? floorplanLayout(body.w, body.h, busiest) : 'list'

  // Known from the plan, so they are listed whether or not its picture loads.
  const lights: LightNow[] = plan?.lights.map((light) => ({ light, state: lightState(light, { values, ages }) })) ?? []
  const lightEntries: Entry[] = lights.map(({ light, state }, key) => ({ key, pin: null, shown: showLight(light, state) }))
  const states = lights.map((l) => l.state)
  const summary = lightsSummary(states)

  // Switching a light (ADR 0322 §5).
  const pictureBox = useRef<HTMLDivElement>(null)
  const wall = useContext(DisplayTransformContext)
  const pageActive = useWallPageActive()
  const lightStates = Object.fromEntries(config.plans.map((id) => [id, plans?.find((p) => p.id === id)?.lights.map((l) => lightState(l, { values, ages })) ?? []]))
  const { commands, send, dismiss } = useFloorplanLight(lightStates)
  const [panel, setPanel] = useState<PanelAt | null>(null)
  const [focused, setFocused] = useState<number | null>(null)
  const openLight = panel?.open ? panel.light : null

  // A tank's pumps (ADR 0322 §6). Only one panel, a light's or a tank's, is open.
  const [openTank, setOpenTank] = useState<{ key: number; id: string } | null>(null)
  const pumpsTappable = interactive && !editing
  // Its button has gone, so its panel must not come back with it.
  if (openTank && !(pumpsTappable && entries.some((e) => e.key === openTank.key && e.tank?.id === openTank.id))) setOpenTank(null)

  const openPanel = (light: number, anchor: Element, opener: HTMLElement | null) => {
    setOpenTank(null)
    const seq = openLight === light && panel ? panel.seq : ++panelsOpened
    setPanel({ light, anchor, opener, seq, open: true })
  }
  const closePanel = useCallback(() => setPanel((now) => (now?.open ? { ...now, open: false } : now)), [])
  // Once a panel has left a light, the failure it showed there is done with.
  useEffect(() => {
    if (openLight === null) return
    return () => dismiss(planId ?? '', openLight)
  }, [planId, openLight, dismiss])
  // Where the last press began. A mouse drag on the slider can end anywhere,
  // and Safari then sends its click to the page behind.
  const pressedInPanel = useRef(false)
  useEffect(() => {
    if (openLight === null) return
    const note = (e: PointerEvent) => { pressedInPanel.current = e.target instanceof Element && e.target.closest('[role="dialog"]') !== null }
    window.addEventListener('pointerdown', note, true)
    return () => window.removeEventListener('pointerdown', note, true)
  }, [openLight])
  // What the panel stands on has gone: the page is edited or resting, or the
  // plan, the layout or the picture has changed.
  useEffect(() => {
    closePanel()
  }, [planId, layout, picture !== null, editing, pageActive, closePanel]) // eslint-disable-line react-hooks/exhaustive-deps

  // A tank's panel stays while its button is there somewhere: the picture may
  // come and go under a pump that somebody is waiting to stop.
  useEffect(() => { setOpenTank(null) }, [planId])
  // The panel open now, for one that is closing to see whether it was replaced.
  const openNow = useRef<{ light: number | null; tank: number | null }>({ light: null, tank: null })
  useLayoutEffect(() => { openNow.current = { light: openLight, tank: openTank?.key ?? null } })

  const lampElement = (light: number, lamp: number) => pictureBox.current?.querySelector(`[data-lamp-at="${light}-${lamp}"]`) ?? null
  const tap = lights.length > 0 && !editing
    ? (hit: { light: number; lamp: number } | null) => {
      const anchor = hit && lampElement(hit.light, hit.lamp)
      if (hit && anchor) openPanel(hit.light, anchor, null)
      else closePanel()
    }
    : undefined
  const onPicture = { lights, ringed: [openLight, focused], boxRef: pictureBox, onTap: tap }

  const lightButton = (light: number): React.ButtonHTMLAttributes<HTMLButtonElement> => ({
    // Said outright: a name made up from the row's parts gains stray spaces.
    'aria-label': `${[lightEntries[light].shown.name, lightEntries[light].shown.text, lightEntries[light].shown.note].filter(Boolean).join(', ')}. Opens the light's controls.`,
    onClick: (e) => {
      const button = e.currentTarget
      // Beside a wide picture the button is out of sight, so the panel stands at a lamp.
      const lamp = layout !== 'list' ? lampElement(light, 0) : null
      openPanel(light, lamp ?? button, button)
    },
    onFocus: () => setFocused(light),
    onBlur: () => setFocused(null),
  })
  const shownPanel = panel && lights[panel.light] ? panel : null

  const pumpButton: PumpButton | undefined = pumpsTappable
    ? ({ key, shown, tank }, place) => tank && (
      <TankPumpsButton
        {...place}
        aria-label={`${[shown.name, shown.text, shown.levelPhrase, shown.note, shown.caution, shown.pump].filter(Boolean).join(', ')}. Opens the pump controls.`}
        tank={tank}
        live={pumpsLive}
        readOnly={readOnly ?? false}
        open={openTank?.key === key}
        replaced={() => openNow.current.light !== null || (openNow.current.tank !== null && openNow.current.tank !== key)}
        onOpenChange={(open, press) => {
          // The touch area reaches past what is drawn. A press out there that
          // lands on a lamp was meant for the lamp, never for a pump.
          const box = pictureBox.current
          if (press && box && tap) {
            const drawn = press.button.getBoundingClientRect()
            if (press.y < drawn.top || press.y > drawn.bottom) {
              const hit = lampTapped(box, press, wall?.rotate === 180, lights)
              if (hit) {
                tap(hit)
                return false
              }
            }
          }
          if (open) closePanel()
          setOpenTank(open ? { key, id: tank.id } : null)
          return true
        }}
      />
    )
    : undefined

  let problem: string | null = null
  if (planId !== undefined && !plan) {
    if (plans) problem = 'Floorplan not found'
    else if (plansError) problem = `Couldn't load the floorplans: ${plansError}`
    else problem = 'Loading the floorplan…'
  } else if (plan && !picture) {
    problem = "The picture couldn't be loaded."
  }

  // Padded so a button's focus ring isn't cut off by the box that scrolls.
  const security = config.security_switch ? (
    <div className={cn('flex w-full shrink-0 flex-col gap-1 p-[3px]', layout !== 'list' && 'max-w-60')}>
      <h3 className="text-xs text-muted-foreground">Security alarm</h3>
      <LiveSecurityAlarmControl readOnly={readOnly} onOpenSettings={onOpenSecuritySettings} />
    </div>
  ) : null

  return (
    <Tile
      title={title}
      fill
      icon={<MapIcon className="h-3.5 w-3.5 text-gauge-secondary" />}
      titleExtra={
        summary || editing ? (
          <>
            {/* Capped and truncated, so a narrow tile keeps its title and button. */}
            {summary && (
              <span data-testid="lights-summary" className="max-w-40 truncate rounded-sm bg-card px-1.5 text-xs text-muted-foreground">{summary}</span>
            )}
            {editing && (
              <button type="button" className={tilePillButtonClass} onClick={onConfigure} aria-label={`Configure ${title}`}>
                <Settings2 className="size-3.5" />
              </button>
            )}
          </>
        ) : undefined
      }
    >
      <div
        ref={bodyRef}
        data-testid="floorplan-body"
        data-layout={layout}
        className={cn(
          'flex min-h-0 min-w-0 flex-1 gap-4 pt-2',
          layout === 'beside' ? 'flex-row' : 'flex-col',
          layout === 'list' && 'overflow-y-auto',
        )}
      >
        {layout === 'list' && security}
        {planId === undefined && (
          <div className="flex flex-col items-center gap-2 py-4 text-center">
            <p className="text-sm text-muted-foreground">No floorplan chosen.</p>
            <Button type="button" variant="outline" onClick={onConfigure}>Choose a floorplan</Button>
          </div>
        )}
        {problem && <p className="text-sm text-muted-foreground">{problem}</p>}

        {layout === 'beside' && (
          <div className="flex w-60 shrink-0 flex-col gap-3 overflow-y-auto">
            {security}
            {/* Auto margins centre a short list and, unlike justify-center, leave the top of a long one in reach. */}
            <div className="my-auto"><ReadingList entries={column} label="Readings" pumpButton={pumpButton} /></div>
          </div>
        )}
        {picture && layout !== 'list' && (
          <div ref={areaRef} className="relative min-h-0 min-w-0 flex-1">
            <Stage area={area} plan={picture} night={night} {...onPicture} pinned={pinned} pumpButton={pumpButton} onError={() => setFailed(src)} />
          </div>
        )}
        {layout === 'below' && (
          <div className="flex shrink-0 items-start gap-8">
            {security}
            {/* Only the readings are capped and scroll: the switch says last why a press was refused. */}
            <div className="min-w-0 flex-1 overflow-y-auto" style={{ maxHeight: body.h * 0.4 }}><ReadingList entries={column} label="Readings" pumpButton={pumpButton} flow="row" /></div>
          </div>
        )}

        {layout === 'list' && (
          <>
            {picture && (
              <ListPicture plan={picture} night={night} {...onPicture} pinned={pinned} short={security !== null} onError={() => setFailed(src)} />
            )}
            {entries.length > 0 && <ReadingList entries={[...pinned, ...column]} label="Readings" flow="columns" pumpButton={pumpButton} />}
          </>
        )}
        {/* Beside a wide picture the lamps say this to the eye; the list says it to a screen reader. */}
        {lightEntries.length > 0 && (
          <div className={layout === 'list' ? 'flex shrink-0 flex-col gap-2' : 'sr-only'}>
            <h3 className="text-xs text-muted-foreground">Lights</h3>
            <ReadingList entries={lightEntries} label="Lights" flow="columns" control={editing ? undefined : lightButton} />
          </div>
        )}
        {shownPanel && (
          <Popover
            open={shownPanel.open}
            onOpenChange={(open, details) => {
              if (open) return
              // A press on this picture is the picture's to answer: a lamp moves
              // the panel there, and bare picture closes it.
              const at = details.event.target
              const onThePicture = tap !== undefined && at instanceof Node && pictureBox.current?.contains(at)
              if (details.reason === 'outside-press' && (pressedInPanel.current || onThePicture)) {
                details.cancel()
                return
              }
              closePanel()
            }}
          >
            <FloorplanLightPanel
              anchor={shownPanel.anchor}
              opener={openTank ? null : shownPanel.opener}
              wall={wall}
              onClose={closePanel}
              planId={planId ?? ''}
              index={shownPanel.light}
              seq={shownPanel.seq}
              light={lights[shownPanel.light].light}
              state={lights[shownPanel.light].state}
              open={shownPanel.open}
              readOnly={readOnly ?? false}
              sent={commands[planId ?? '']?.[shownPanel.light]}
              onSend={(command) => send(planId ?? '', shownPanel.light, lights[shownPanel.light].light.label, command, lights[shownPanel.light].state)}
            />
          </Popover>
        )}
      </div>
    </Tile>
  )
})

export const LiveFloorplanTile = memo(function LiveFloorplanTile({
  config, ...rest
}: Pick<FloorplanTileProps, 'config' | 'ctx' | 'distanceUnits' | 'night' | 'editing' | 'onConfigure' | 'readOnly' | 'interactive' | 'onOpenSecuritySettings'>) {
  const { plans, error } = useFloorplans()
  const bound: BoundReading[] = useMemo(() => config.readings.map((r) => bindReading(r, rest.ctx)), [config, rest.ctx])
  const paths = useMemo(() => {
    // Every level's lights: the overview and the header speak of them all.
    const lights = lightsOnce(config.plans.map((id) => plans?.find((p) => p.id === id)?.lights ?? []))
    return [...bound.flatMap((b) => b.paths), ...lights.flatMap(lightPaths)]
  }, [bound, config, plans])
  const { values, ages } = useGaugeSubset(paths)
  const engines = useEngineStatuses(paths.map(propulsionId).filter((id): id is string => id !== null))
  const tanks = useTankAlarmLevels()
  // The pumps stream, for a tile that shows a tank and no other.
  const tanked = bound.some((b) => b.tankSource !== undefined)
  const [fed, setFed] = useState<PumpsFed | null>(null)
  return (
    <>
      {tanked && <PumpsFeed onFed={setFed} />}
      <FloorplanTile
        config={config}
        plans={plans}
        plansError={error}
        values={values}
        ages={ages}
        engines={engines}
        tanks={tanks}
        pumps={fed?.pumps}
        pumpsLive={fed?.live}
        {...rest}
      />
    </>
  )
})
