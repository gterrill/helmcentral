import { memo, useEffect, useMemo, useRef, useState } from 'react'
import { Minus, Pause, Play, Plus } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { Tile } from '@/components/ui/tile'
import { apiBaseUrl } from '@/config/api'
import { useElementSize } from '@/hooks/use-element-size'
import { useLocalStorageId } from '@/hooks/use-local-storage-id'
import { useRain, type Rain, type RainLevel, type RainRadar } from '@/hooks/use-rain'
import { useVesselStateSelector, type VesselStateValue } from '@/hooks/use-vessel-state'
import { apiRequest } from '@/lib/api-query'
import { useIsDarkTheme } from '@/lib/map-theme'
import { drawScope, timeline, ZOOM_STEPS, zoomsFor, type Box, type NamedPoint } from '@/lib/rain-scope'
import { cn } from '@/lib/utils'
import { formatTimeOfDay, selectTimeZone } from '@/lib/vessel-time'
import { useWallPageActive } from '@/lib/wall-page-active'

// ── the pictures ─────────────────────────────────────────────────────────────
//
// The backend serves finished PNGs. A set is one picture square and a base is
// the map under it; their URLs never change content.

interface MapLines {
  shoreline: number[][]
  unmapped: number[][]
  places: NamedPoint[]
}

/** One set's pictures with the answer they came with. */
interface Scene {
  asOf: string
  radar: RainRadar
  dark: boolean
  frames: Map<string, HTMLImageElement>
  cover: HTMLImageElement
  land: HTMLImageElement | null
  lines: MapLines | null
}

function loadImage(url: string): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const image = new Image()
    image.onload = () => resolve(image)
    image.onerror = () => reject(new Error(`can't load ${url}`))
    image.src = url
  })
}

async function loadLines(path: string): Promise<MapLines> {
  const { shoreline, unmapped, places } = await apiRequest<MapLines>(path)
  if (!Array.isArray(shoreline) || !Array.isArray(unmapped) || !Array.isArray(places)) throw new Error('the map answer is not the expected shape')
  return { shoreline, unmapped, places }
}

function useScene(rain: Rain | null, dark: boolean): { scene: Scene | null; failed: boolean } {
  const [scene, setScene] = useState<Scene | null>(null)
  const [failed, setFailed] = useState(false)
  // By URL, so a poll that answers the same set loads nothing again. A failed
  // load is dropped, and the next poll tries it again.
  const loads = useRef(new Map<string, Promise<unknown>>())

  useEffect(() => {
    if (!rain) return
    const { radar, as_of: asOf } = rain
    if (radar.set === null) {
      loads.current.clear()
      setScene(null)
      setFailed(false)
      return
    }
    let cancelled = false
    const used = new Set<string>()
    const once = <T,>(url: string, load: (url: string) => Promise<T>): Promise<T> => {
      used.add(url)
      let pending = loads.current.get(url) as Promise<T> | undefined
      if (!pending) {
        pending = load(url)
        loads.current.set(url, pending)
        pending.catch(() => loads.current.delete(url))
      }
      return pending
    }
    // A failed load keeps only its own pictures too, so failures don't pile up.
    const dropUnused = () => {
      for (const url of loads.current.keys()) if (!used.has(url)) loads.current.delete(url)
    }
    const root = `/api/rain-radar/${encodeURIComponent(radar.set)}`
    const map = radar.base === null ? null : `/api/rain-map/${encodeURIComponent(radar.base)}`
    const mode = dark ? 'dark' : 'light'
    const frames = radar.frames.map(async (f) =>
      [f.id, await once(`${apiBaseUrl}${root}/frame/${encodeURIComponent(f.id)}/${mode}`, loadImage)] as const)

    Promise.all([
      Promise.all(frames),
      // Without the cover a hole in the radar would look dry, so it is required.
      once(`${apiBaseUrl}${root}/cover`, loadImage),
      map === null ? null : once(`${apiBaseUrl}${map}/land`, loadImage).catch(() => null),
      map === null ? null : once(`${map}/lines`, loadLines).catch(() => null),
    ]).then(([loaded, cover, land, lines]) => {
      if (cancelled) return
      dropUnused()
      setScene({ asOf, radar, dark, frames: new Map(loaded), cover, land, lines })
      setFailed(false)
    }).catch((err: unknown) => {
      if (cancelled) return
      dropUnused()
      console.error('rain radar picture:', err)
      setScene(null)
      setFailed(true)
    })
    return () => { cancelled = true }
  }, [rain, dark])

  return { scene, failed }
}

// ── zoom ─────────────────────────────────────────────────────────────────────

const ZOOM_KEY = 'rain-radar.zoom'
const DEFAULT_ZOOM = 40

// ── the tile ─────────────────────────────────────────────────────────────────

const PLAY_MS = 400
const HOLD_MS = 1400
const BACK_TO_NOW_MS = 30_000
/** Below this width the key has no room beside the scope. */
const KEY_FROM_PX = 340
const NO_STEPS: ReturnType<typeof timeline> = { steps: [], now: 0 }

export interface RainRadarTileProps {
  rain: Rain | null
  /** Set means any words held are from an earlier poll. */
  error: string | null
  timeZone: string | undefined
  heading: number | null
  dark: boolean
}

export function RainRadarTile({ rain, error, timeZone, heading, dark }: RainRadarTileProps) {
  const active = useWallPageActive()
  const { scene, failed } = useScene(rain, dark)
  const [box, size] = useElementSize<HTMLDivElement>()
  const canvas = useRef<HTMLCanvasElement>(null)
  const [savedZoom, setSavedZoom] = useLocalStorageId(ZOOM_KEY)
  const zoom = ZOOM_STEPS.includes(Number(savedZoom)) ? Number(savedZoom) : DEFAULT_ZOOM
  // Null is "now", which is where the tile rests.
  const [chosen, setChosen] = useState<number | null>(null)
  const [playing, setPlaying] = useState(false)

  const radar = scene?.radar ?? null
  const { steps, now } = useMemo(() => (radar ? timeline(radar) : NO_STEPS), [radar])
  const index = Math.min(chosen ?? now, steps.length - 1)
  const step = steps[index]
  const live = chosen === null || index === now
  // "Now" is only true of a current picture heard from on the last poll.
  const current = !error && radar?.state === 'ok'
  const clock = step ? formatTimeOfDay(live && current ? scene!.asOf : step.time, timeZone) : ''
  const timeLabel = live && current ? 'Now' : step ? formatTimeOfDay(step.time, timeZone) : ''

  const zooms = zoomsFor(radar?.set_reach_nm ?? 0)
  const reach = zooms.filter((nm) => nm <= zoom).at(-1) ?? zooms[0]
  const zoomBy = (by: number) => setSavedZoom(String(zooms[zooms.indexOf(reach) + by]))

  const uncoveredShows = radar?.uncovered_within_nm != null && radar.uncovered_within_nm < reach

  const count = steps.length
  useEffect(() => {
    if (!active || count === 0) return
    if (playing) {
      const id = setTimeout(
        () => setChosen((at) => (at === null || at >= count - 1 ? 0 : at + 1)),
        chosen === count - 1 ? HOLD_MS : PLAY_MS,
      )
      return () => clearTimeout(id)
    }
    // An old picture left on screen would be read as now.
    if (chosen === null) return
    const id = setTimeout(() => setChosen(null), BACK_TO_NOW_MS)
    return () => clearTimeout(id)
  }, [active, playing, chosen, count])

  const approach = live && current ? radar?.approach ?? null : null
  useEffect(() => {
    const el = canvas.current
    if (!el || !scene || !step || !size || size.w < 2 || size.h < 2) return
    const frame = scene.frames.get(step.frameId)
    if (!frame) return
    const dpr = Math.max(2, window.devicePixelRatio)
    // Setting a canvas size reallocates it, even to the size it has.
    const width = Math.floor(size.w * dpr)
    const height = Math.floor(size.h * dpr)
    if (el.width !== width) el.width = width
    if (el.height !== height) el.height = height
    const g = el.getContext('2d')
    if (!g) return
    g.save()
    g.setTransform(dpr, 0, 0, dpr, 0, 0)
    const css = getComputedStyle(el)
    const token = (name: string, alpha = 1) => `hsl(${css.getPropertyValue(`--${name}`)} / ${alpha})`
    g.font = `500 12px ${css.fontFamily}`
    const taken: Box[] = [[size.w - 44, 0, size.w, 44], [size.w - 44, size.h - 44, size.w, size.h]]
    if (size.w >= KEY_FROM_PX) taken.push([0, size.h - 100, 96, size.h])
    drawScope(g, {
      w: size.w,
      h: size.h,
      reach,
      nmPerPx: scene.radar.nm_per_px,
      picturePx: scene.radar.picture_px,
      step,
      frame,
      cover: scene.cover,
      land: scene.land,
      shoreline: scene.lines?.shoreline ?? [],
      unmapped: scene.lines?.unmapped ?? [],
      places: scene.lines?.places ?? [],
      headingDeg: heading,
      approach,
      taken,
      tokens: {
        ink: token('foreground'),
        halo: token('card'),
        sea: token('muted'),
        land: token('foreground', scene.dark ? 0.16 : 0.1),
        coast: token('muted-foreground', 0.6),
        ringOuter: token('foreground', 0.35),
        ring: token('foreground', 0.22),
        mutedInk: token('muted-foreground'),
        noRadar: token('muted-foreground', 0.5),
      },
    })
    g.restore()
  }, [scene, step, size, reach, heading, approach])

  const answer = !error ? rain?.answer : undefined
  const headline = error ? 'Rain can\'t be read' : answer?.headline ?? 'Loading rain'
  const detail = error ?? answer?.detail ?? ''

  const noPicture = !rain ? ''
    : failed ? 'Radar picture couldn\'t be loaded'
    : rain.radar.set !== null || rain.radar.state === 'loading' ? 'Getting radar pictures'
    : rain.radar.problem || 'No radar picture'
  const radarProblem = scene ? rain?.radar.problem : ''
  const mapProblem = scene && scene.radar.base !== null && (!scene.lines || !scene.land) && !rain?.radar.coastline_problem ? 'Map couldn\'t be loaded' : ''
  const mapNotes = [rain?.radar.coastline_problem, rain?.radar.places_problem, mapProblem].filter(Boolean)

  const legendOf = (level: RainLevel) => radar?.legend.find((l) => l.level === level)
  const colourOf = (level: RainLevel) => legendOf(level)?.[scene?.dark ? 'dark' : 'light']
  const levelWord = !step ? '' : step.level === null ? 'No radar' : step.level === 0 ? 'Dry' : legendOf(step.level)?.label ?? ''

  return (
    <Tile title="Rain Radar" fill>
      <div className="flex min-h-48 flex-1 flex-col gap-1 [container-type:size] max-lg:min-h-80">
        <div
          className={cn(
            'grid min-h-0 flex-1 grid-cols-1 grid-rows-[auto_minmax(0,1fr)_auto] gap-2',
            "[grid-template-areas:'head'_'scope'_'time']",
            "@min-[560px]:grid-cols-2 @min-[560px]:grid-rows-2 @min-[560px]:gap-x-8 @min-[560px]:[grid-template-areas:'scope_head'_'scope_time']",
          )}
        >
          <div className="min-w-0 [grid-area:head] @min-[560px]:self-end">
            <p className="truncate font-display text-2xl leading-tight tabular-nums text-gauge-secondary @min-[560px]:text-4xl">{headline}</p>
            <p className="line-clamp-2 text-sm text-muted-foreground @min-[560px]:text-2xl">{detail}</p>
          </div>

          <div ref={box} className="relative min-h-0 min-w-0 [grid-area:scope]">
            {scene && step ? (
              <>
                <canvas ref={canvas} className="absolute inset-0 h-full w-full font-sans" role="img" aria-label={`Rain within ${reach} nm of the boat at ${clock}`} />
                <ul className="absolute bottom-0 left-0 hidden space-y-0.5 text-xs text-muted-foreground @min-[340px]:block">
                  {radar!.legend.map(({ level, label }) => (
                    <li key={level} className="flex items-center gap-1.5">
                      <span className="size-2.5 rounded-xs" style={{ background: colourOf(level) }} />
                      {label}
                    </li>
                  ))}
                  {uncoveredShows && (
                    <li className="flex items-center gap-1.5">
                      <span className="size-2.5 rounded-xs border border-muted-foreground bg-[repeating-linear-gradient(135deg,currentColor_0_1px,transparent_1px_3px)]" />
                      No radar
                    </li>
                  )}
                </ul>
                <Button type="button" size="icon" variant="outline" aria-label="Zoom in" className="absolute right-0 top-0 rounded-full" disabled={reach === zooms[0]} onClick={() => zoomBy(-1)}>
                  <Plus className="size-4" />
                </Button>
                <Button type="button" size="icon" variant="outline" aria-label="Zoom out" className="absolute bottom-0 right-0 rounded-full" disabled={reach === zooms[zooms.length - 1]} onClick={() => zoomBy(1)}>
                  <Minus className="size-4" />
                </Button>
              </>
            ) : (
              <p className="absolute inset-0 flex items-center justify-center text-center text-sm text-muted-foreground">{noPicture}</p>
            )}
          </div>

          {step && (
            <div className="flex min-w-0 items-end gap-3 [grid-area:time] @min-[560px]:self-start">
              <Button type="button" size="icon" variant="outline" aria-label={playing ? 'Pause' : 'Play'} className="rounded-full" onClick={() => setPlaying((p) => !p)}>
                {playing ? <Pause className="size-4" /> : <Play className="size-4" />}
              </Button>
              <div className="min-w-0 flex-1">
                <div className="flex justify-between gap-2 text-xs">
                  <span className="shrink-0 font-medium tabular-nums text-foreground">{timeLabel}</span>
                  <span className="truncate text-muted-foreground">{step.ahead ? 'If it keeps moving this way' : `${levelWord} at the boat`}</span>
                </div>
                <div className="relative flex h-10 items-end gap-px rounded-xs has-focus-visible:ring-2 has-focus-visible:ring-ring">
                  {steps.map((at, i) => (
                    <span key={`${at.ahead}-${at.time}`} className={cn('flex h-full min-w-0 flex-1 items-end rounded-xs', i === index && 'bg-foreground/15', i === now + 1 && 'ml-1')}>
                      {at.level !== null && (
                        <span
                          className={cn('w-full rounded-xs', at.level === 0 && 'bg-border', at.ahead && 'opacity-55')}
                          style={at.level === 0 ? { height: 2 } : { height: `${10 + at.level * 22}%`, background: colourOf(at.level) }}
                        />
                      )}
                    </span>
                  ))}
                  <input
                    type="range" min={0} max={steps.length - 1} step={1} value={index}
                    aria-label="Picture time" aria-valuetext={timeLabel}
                    className="absolute inset-0 m-0 h-full w-full cursor-pointer opacity-0"
                    onChange={(e) => {
                      const i = Number(e.target.value)
                      setPlaying(false)
                      setChosen(i === now ? null : i)
                    }}
                  />
                </div>
              </div>
            </div>
          )}
        </div>

        {(radarProblem || mapNotes.length > 0) && (
          <p className="line-clamp-2 shrink-0 text-xs text-muted-foreground">
            {radarProblem && <span className="mr-2 text-amber-600 dark:text-amber-400">{radarProblem}</span>}
            {mapNotes.map((note) => <span key={note} className="mr-2">{note}</span>)}
          </p>
        )}
        {scene && radar && step && (
          <p className="shrink-0 truncate text-xs text-muted-foreground">
            {formatTimeOfDay(radar.frames[radar.frames.length - 1].time, timeZone)} picture from{' '}
            <a className="underline underline-offset-2" href="https://www.rainviewer.com/" target="_blank" rel="noreferrer">RainViewer</a>
          </p>
        )}
      </div>
    </Tile>
  )
}

// To 5 degrees: the mark is 18 px long, and a finer heading only redraws it.
const selectHeading = (state: VesselStateValue): number | null =>
  state.headingTrue === null ? null : Math.round(state.headingTrue / 5) * 5

/** The Rain Radar tile: the shared rain answer, the boat's heading and zone. */
export const LiveRainRadarTile = memo(function LiveRainRadarTile({ forceDark }: { forceDark: boolean }) {
  const { rain, error } = useRain()
  const timeZone = useVesselStateSelector(selectTimeZone)
  const heading = useVesselStateSelector(selectHeading)
  const dark = useIsDarkTheme() || forceDark
  return <RainRadarTile rain={rain} error={error} timeZone={timeZone} heading={heading} dark={dark} />
})
