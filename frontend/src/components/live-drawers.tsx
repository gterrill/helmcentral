import { lazy, memo, useCallback, useMemo, useState, type ComponentProps } from 'react'

import { AnchorSaveDepth } from '@/components/anchor-save-depth'
import { FORECAST_REFRESH_SECONDS, TRAIL_POLL_MS } from '@/config/app-config'
import { useAlarmRules } from '@/hooks/use-alarm-rules'
import { useAssistantStatus } from '@/hooks/use-assistant-status'
import { acknowledgeAlarm, silenceAlarm, useAisCollisionAlarms, useKnownAlarmList } from '@/hooks/use-alarms'
import { setAnchorHere, useAnchorWatch } from '@/hooks/use-anchor-watch'
import { useAnchorTrail } from '@/hooks/use-anchor-trail'
import { useForecastWarnings } from '@/hooks/use-forecast-warnings'
import { useAisTrails } from '@/hooks/use-ais-anchor-tracks'
import { useAisAnchorEstimates } from '@/hooks/use-ais-anchor-estimates'
import { useTideToday } from '@/hooks/use-tide-today'
import { useLightning } from '@/hooks/use-lightning'
import { useUpperAir } from '@/hooks/use-upper-air'
import { selectTimeZone } from '@/lib/vessel-time'
import { getVesselStateSnapshot, useVesselFields, useVesselStateSelector } from '@/hooks/use-vessel-state'
import { useWaveForecast } from '@/hooks/use-wave-forecast'
import { useWeatherForecast } from '@/hooks/use-weather-forecast'
import { useApiQuerySelector } from '@/lib/api-query'
import { collisionTuningUrl as buildCollisionTuningUrl } from '@/lib/collision-tuning'
import { buildForecastDrawerProps } from '@/lib/forecast-drawer-props'
import { tideCapture } from '@/lib/rode-plan'
import { usePins, useWatchAtFix } from '@/hooks/use-anchor-map-inputs'
import { useNearbyVesselList } from '@/hooks/use-nearby-vessels'

/*
 * The wrappers for the pages AppShell opens as lazy chunks (ADR 0215): Alarms,
 * Anchor Watch, Windy and Forecast. They cannot sit beside the page they feed,
 * because the wrapper is eager and the page is not: a wrapper in the page's
 * own file would pull its chunk into the main bundle. So the pages stay behind
 * React.lazy here, as in App.tsx's own panels, and each wrapper reads its
 * stores and hands the page the props it always took.
 */

// The drawers are lazy in App.tsx too; these resolve to the same chunks.
const AlarmsDrawer = lazy(() => import('@/components/alarms-drawer').then((mod) => ({ default: mod.AlarmsDrawer })))
const AnchorWatchDrawer = lazy(() => import('@/components/anchor-watch-drawer').then((mod) => ({ default: mod.AnchorWatchDrawer })))
const LazyForecastPage = lazy(() => loadForecastPage().then((page) => ({ default: page })))
const RadarDrawer = lazy(() => import('@/components/radar-drawer').then((mod) => ({ default: mod.RadarDrawer })))

// The forecast page is kept once loaded: React.lazy shows its fallback on a
// first render even when the import has resolved, and the tile's view
// transition would grow into that fallback.
type ForecastPageComponent = typeof import('@/components/forecast-page').ForecastPage
let loadedForecastPage: ForecastPageComponent | null = null
let forecastPageLoad: Promise<ForecastPageComponent> | null = null

function loadForecastPage(): Promise<ForecastPageComponent> {
  forecastPageLoad ??= import('@/components/forecast-page').then(
    (mod) => (loadedForecastPage = mod.ForecastPage),
    (error: unknown) => {
      forecastPageLoad = null
      throw error
    },
  )
  return forecastPageLoad
}

export function prefetchForecastPage(): void {
  // A failure here is left for the next real open, which tries again and reports it.
  loadForecastPage().catch(() => {})
}

export function isForecastPageLoaded(): boolean {
  return loadedForecastPage !== null
}

type AlarmsDrawerProps = ComponentProps<typeof AlarmsDrawer>
type AnchorWatchDrawerProps = ComponentProps<typeof AnchorWatchDrawer>

const selectCollisionTuningUrl = (settings: { signalk?: { address?: string; port?: number } } | undefined) =>
  buildCollisionTuningUrl(settings?.signalk?.address, settings?.signalk?.port)

/**
 * The Alarms page: the whole active list, or null until it is known, and the
 * two actions; the rules it edits; the forecast warnings its forecast cards
 * link to; and the AIS Target Prioritizer link, which lives on the SignalK
 * server and so is only as good as the configured address (ADR 0090). With no
 * address, or settings that could not be read, there is no link.
 */
export const LiveAlarmsDrawer = memo(function LiveAlarmsDrawer(props: Omit<AlarmsDrawerProps,
  'alarms' | 'onAcknowledge' | 'onSilence' | 'rules' | 'loading' | 'error' | 'createRule' | 'updateRule' | 'deleteRule'
  | 'collisionTuningUrl' | 'forecastWarnings' | 'mateOn'>) {
  const alarms = useKnownAlarmList()
  // The "Mate reviews it" switch shows while Mate is on (ADR 0120).
  const mateOn = useAssistantStatus().status?.enabled === true
  const { rules, loading, error, createRule, updateRule, deleteRule } = useAlarmRules()
  const { activeWarning } = useForecastWarnings(FORECAST_REFRESH_SECONDS)
  const collisionTuningUrl = useApiQuerySelector({ queryKey: ['/api/settings'], path: '/api/settings' }, selectCollisionTuningUrl)
  return (
    <AlarmsDrawer
      {...props}
      alarms={alarms}
      onAcknowledge={acknowledgeAlarm}
      onSilence={silenceAlarm}
      rules={rules}
      loading={loading}
      error={error}
      createRule={createRule}
      updateRule={updateRule}
      deleteRule={deleteRule}
      collisionTuningUrl={collisionTuningUrl}
      forecastWarnings={activeWarning}
      mateOn={mateOn}
    />
  )
})

const ANCHOR_DRAWER_FIELDS = [
  'latitude', 'longitude', 'gnssCriticalAlert', 'headingTrue', 'depth', 'depthLastUpdateAgeS',
  'currentDriftKts', 'currentSetDeg', 'currentDriftImpactKts', 'windSpeedApparentKts', 'maxGustKts',
  'vesselLengthOverallM',
] as const

/**
 * The anchor watch page. Like the tile, it reads the watch record and applies
 * the live fix; the record's fields and writes, the pins, the trails, the AIS
 * contacts and everything from vessel state are filled in here.
 *
 * vesselLat/vesselLon fall back from the live fix to the anchor point (e.g.
 * GPS lost after the anchor was already set), and stay null only when neither
 * is available: the drawer renders an explicit "No GPS fix" placeholder in the
 * map slot for that case rather than being handed a fabricated 0,0.
 *
 * hasGpsFix tells the drawer whether that substitution happened. Its own
 * Adjust-mode "Alarm would sound now" check must not evaluate against the
 * anchor point (distance ~0, warning wrongly never fires) or the backend's
 * -1/-1 "no fix" sentinel (thousands of km away, warning wrongly always fires;
 * see gnss_critical_alert and ~/papercuts.md's entry on this sentinel). The
 * latitude and longitude here are a plain range check away from being -1, not
 * null, when the sentinel fires, which is why the pair is checked explicitly.
 */
export const LiveAnchorWatchDrawer = memo(function LiveAnchorWatchDrawer(props: Omit<AnchorWatchDrawerProps,
  'aisCollisionAlarms' | 'vesselLat' | 'vesselLon' | 'hasGpsFix' | 'vesselHeadingDeg' | 'depthMeters' | 'depthLastUpdateAgeS'
  | 'currentDriftKts' | 'currentSetDeg' | 'currentDriftImpactKts' | 'distanceMeters' | 'bearingDeg' | 'anchorState'
  | 'canDrop' | 'windSpeedApparentKts' | 'maxGustKts' | 'vesselLengthOverallM'
  | 'anchorLat' | 'anchorLon' | 'radiusMeters' | 'bowOffsetM' | 'bowOffsetApplied' | 'bowOffsetReason' | 'headingAtSetDeg'
  | 'placeName' | 'saveDepth' | 'anchorSetAt' | 'anchorStateKnown' | 'error' | 'onRadiusChange' | 'adjustAnchor' | 'onClearAnchor'
  | 'rodeDeployedM' | 'seaState' | 'seabedType' | 'onUpdateRodeAndConditions'
  | 'vesselTrail' | 'aisTrails' | 'aisAnchorEstimates' | 'placemarks' | 'onPlacemarkCreate' | 'onPlacemarkRemove'
  | 'aisVessels' | 'tide' | 'onDropAnchor'>) {
  const watch = useAnchorWatch()
  const aisVessels = useNearbyVesselList()
  const v = useVesselFields(ANCHOR_DRAWER_FIELDS)
  const { tide } = useTideToday(FORECAST_REFRESH_SECONDS)
  // Read at the tap, not subscribed: the fix and depth come from the store as
  // the operator drops, and the tide from the reading this page shows.
  const onDropAnchor = useCallback(() => {
    const { latitude, longitude, depth, gnssCriticalAlert } = getVesselStateSnapshot()
    if (latitude === null || longitude === null || gnssCriticalAlert) return
    void setAnchorHere(latitude, longitude, {
      planningDepthM: depth,
      planningTide: tideCapture(tide),
    })
  }, [tide])
  const aisCollisionAlarms = useAisCollisionAlarms()
  const atFix = useWatchAtFix(watch, v.latitude, v.longitude, v.gnssCriticalAlert)
  const anchorTrail = useAnchorTrail(TRAIL_POLL_MS)
  const aisTrails = useAisTrails(TRAIL_POLL_MS)
  const aisAnchorEstimates = useAisAnchorEstimates()
  const pins = usePins()
  const hasFix = v.latitude !== null && v.longitude !== null
  const canDrop = hasFix && !v.gnssCriticalAlert
  return (
    <AnchorWatchDrawer
      {...props}
      {...pins}
      aisVessels={aisVessels}
      tide={tide}
      onDropAnchor={onDropAnchor}
      anchorLat={watch.anchorLat}
      anchorLon={watch.anchorLon}
      radiusMeters={watch.radiusMeters}
      bowOffsetM={watch.bowOffsetM}
      bowOffsetApplied={watch.bowOffsetApplied}
      bowOffsetReason={watch.bowOffsetReason}
      headingAtSetDeg={watch.headingAtSetDeg}
      placeName={watch.placeName}
      saveDepth={<AnchorSaveDepth watch={watch} />}
      anchorSetAt={watch.setAt}
      anchorStateKnown={watch.loaded}
      error={watch.error}
      onRadiusChange={watch.updateRadius}
      adjustAnchor={watch.adjustAnchor}
      onClearAnchor={watch.clearAnchor}
      rodeDeployedM={watch.rodeDeployedM}
      seaState={watch.seaState}
      seabedType={watch.seabedType}
      onUpdateRodeAndConditions={watch.updateRodeAndConditions}
      vesselTrail={anchorTrail}
      aisTrails={aisTrails}
      aisAnchorEstimates={aisAnchorEstimates}
      vesselLat={v.latitude ?? watch.anchorLat}
      vesselLon={v.longitude ?? watch.anchorLon}
      hasGpsFix={canDrop}
      vesselHeadingDeg={v.headingTrue}
      depthMeters={v.depth}
      depthLastUpdateAgeS={v.depthLastUpdateAgeS}
      currentDriftKts={v.currentDriftKts}
      currentSetDeg={v.currentSetDeg}
      currentDriftImpactKts={v.currentDriftImpactKts}
      distanceMeters={atFix.distanceMeters}
      bearingDeg={atFix.bearingDeg}
      anchorState={atFix.anchorState}
      canDrop={canDrop}
      windSpeedApparentKts={v.windSpeedApparentKts}
      maxGustKts={v.maxGustKts}
      vesselLengthOverallM={v.vesselLengthOverallM}
      aisCollisionAlarms={aisCollisionAlarms}
    />
  )
})

const RADAR_FIELDS = ['latitude', 'longitude'] as const

/** The Windy page, centred on the fix. */
export const LiveRadarDrawer = memo(function LiveRadarDrawer() {
  const { latitude, longitude } = useVesselFields(RADAR_FIELDS)
  return <RadarDrawer latitude={latitude} longitude={longitude} />
})


/**
 * The Forecast page: the boat's own forecast feeds, and the boat's time zone it
 * compares a planned stay's clock with. The page fetches a planned stay's feeds
 * itself.
 */
export const LiveForecastPage = memo(function LiveForecastPage({ unit, ...props }: Omit<ComponentProps<ForecastPageComponent>, 'boatTimeZone' | 'boat'> & { unit: 'imperial' | 'metric' }) {
  // Chosen once per mount: switching component type later would remount the page.
  const [ForecastPage] = useState(() => loadedForecastPage ?? LazyForecastPage)
  const boatTimeZone = useVesselStateSelector(selectTimeZone)
  const weather = useWeatherForecast(FORECAST_REFRESH_SECONDS)
  const waves = useWaveForecast(FORECAST_REFRESH_SECONDS)
  // Upper air keeps its own cadence: the global models behind it run four
  // times a day, so the surface-forecast interval would fetch the same numbers.
  const upperAir = useUpperAir()
  // Lightning is the boat's alone, with its own cadence: it follows the
  // forecast runs and polls fast only while the host is still fetching.
  const lightning = useLightning()
  const warnings = useForecastWarnings(FORECAST_REFRESH_SECONDS)
  const boat = useMemo(
    () => buildForecastDrawerProps({ weather, waves, upperAir, lightning, warnings, unit }),
    [weather, waves, upperAir, lightning, warnings, unit],
  )
  return <ForecastPage {...props} boat={boat} boatTimeZone={boatTimeZone} />
})
