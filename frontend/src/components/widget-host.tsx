import { memo, useCallback } from 'react'

import { EmbedTile } from '@/components/embed-tile'
import { EngineClusterHost, GaugeGroupHost, LampStripHost } from '@/components/equipment-tile-hosts'
import { GaugeTile } from '@/components/gauge-tile'
import { LiveFloorplanTile } from '@/components/floorplan-tile'
import { LiveHotWaterTile } from '@/components/hot-water-tile'
import { LiveSecurityAlarmTile } from '@/components/security-alarm-tile'
import { LiveAlternatorTile } from '@/components/alternator-tile'
import { LiveAnchorWatchTile } from '@/components/anchor-watch-tile'
import { LiveAutopilotTile } from '@/components/autopilot-tile'
import { LiveBatteryPowerTile } from '@/components/battery-power-tile'
import { LiveClockTile } from '@/components/clock-tile'
import { LiveCurrentConditionsTile } from '@/components/current-conditions-tile'
import { LiveDepthTideTile } from '@/components/depth-tide-tile'
import { LiveForecastConditionsTile } from '@/components/forecast-conditions-tile'
import { LiveGeneratorTile } from '@/components/generator-tile'
import { LiveNearbyVesselsTile } from '@/components/nearby-vessels-tile'
import { LivePoiMapTile } from '@/components/poi-map-tile'
import { LivePositionTile } from '@/components/position-tile'
import { LiveRainRadarTile } from '@/components/rain-radar-tile'
import { LiveRouteTile } from '@/components/route-tile'
import { LiveSolarTile } from '@/components/solar-tile'
import { LiveWaterCurrentTile } from '@/components/water-current-tile'
import { LiveTanksTile } from '@/components/tanks-tile'
import { LiveTodayNowTile } from '@/components/today-now-tile'
import { LiveWindTile } from '@/components/wind-tile'
import { MarineHeader } from '@/components/marine-header'
import { type DistanceUnits } from '@/config/app-config'
import {
  isClusterWidgetId,
  isEmbedWidgetId,
  isFloorplanWidgetId,
  isGaugeGroupWidgetId,
  isGaugeWidgetId,
  isLampStripWidgetId,
  isPoiMapWidgetId,
  type DashboardLayoutItem,
  type DashboardWidgetId,
} from '@/lib/dashboard-widgets'
import { type EquipmentTileContext } from '@/lib/equipment-tiles'

/**
 * The shell's callbacks a tile can call, in one object the shell builds once
 * (ADR 0215 phase 7). Every member is stable, so the object is too, and a
 * WidgetHost's memo never sees it change.
 */
export interface WidgetHostActions {
  /** Opens the config dialog for the widget with this id. */
  onConfigure: (id: DashboardWidgetId) => void
  onOpenAlarms: () => void
  /** Takes the tile's widget id, so the page can grow out of that tile. */
  onOpenForecast: (widgetId: DashboardWidgetId) => void
  onOpenAnchorWatch: () => void
  /** Undefined on the wall display, where nobody can act on a roles link. */
  onOpenHouseBankRoles: (() => void) | undefined
  onOpenGeneratorRoles: (() => void) | undefined
  /** Opens the heater's setup dialog; undefined on the wall display. */
  onOpenHotWaterSetup: (() => void) | undefined
  /** Opens Settings, Security alarm; undefined on the wall display. */
  onOpenSecuritySettings: (() => void) | undefined
  onAnchorImageryToggle: (on: boolean) => void
}

export interface WidgetHostProps {
  /** The widget record: its id, geometry and config. */
  widget: DashboardLayoutItem
  /** Layout editing: the tiles show their gear and stop navigating. */
  editing: boolean
  /** False on the wall display, where maps take no pointer input. */
  interactive: boolean
  isDarkTheme: boolean
  /** The page wears the instrument skin, so maps draw dark whatever the theme. */
  forceDark: boolean
  distanceUnits: DistanceUnits
  /** The session may not write: switches, the generator and the autopilot are read-only. */
  readOnly: boolean
  /** Items, profiles and reporting sources for the equipment tiles. */
  ctx: EquipmentTileContext
  showAnchorImagery: boolean
  actions: WidgetHostActions
}

/**
 * One tile on a dashboard page: picks the component for the widget's kind and
 * hands it its config, the shell's flags and stable callbacks. Live values never
 * pass through here; each tile reads its own (ADR 0215).
 *
 * Memoized, so a shell render that changes nothing about this widget, its
 * flags or the shell's callbacks stops here. The page list keeps a widget's
 * record while the server answers it unchanged (use-dashboard-pages.ts), so a
 * write to one tile reaches only that tile.
 */
export const WidgetHost = memo(function WidgetHost({
  widget,
  editing,
  interactive,
  isDarkTheme,
  forceDark,
  distanceUnits,
  readOnly,
  ctx,
  showAnchorImagery,
  actions,
}: WidgetHostProps) {
  // One stable handler per widget id: the tiles below are memoized too, and
  // an arrow built here on every render would defeat them.
  const { onConfigure: configure } = actions
  const onConfigure = useCallback(() => configure(widget.id), [configure, widget.id])
  const { onOpenForecast: openForecast } = actions
  const onOpenForecast = useCallback(() => openForecast(widget.id), [openForecast, widget.id])
  const { id } = widget
  if (isClusterWidgetId(id)) {
    if (!widget.cluster) return null
    return (
      <EngineClusterHost
        config={widget.cluster}
        ctx={ctx}
        editing={editing}
        onConfigure={onConfigure}
      />
    )
  }

  if (isLampStripWidgetId(id)) {
    if (!widget.lamps) return null
    return (
      <LampStripHost
        config={widget.lamps}
        ctx={ctx}
        editing={editing}
        onConfigure={onConfigure}
        onOpenAlarms={actions.onOpenAlarms}
      />
    )
  }

  if (isGaugeGroupWidgetId(id)) {
    if (!widget.gaugeGroup) return null
    return (
      <GaugeGroupHost
        config={widget.gaugeGroup}
        ctx={ctx}
        editing={editing}
        onConfigure={onConfigure}
      />
    )
  }

  if (isGaugeWidgetId(id)) {
    if (!widget.gauge) return null
    return (
      <GaugeTile
        config={widget.gauge}
        editing={editing}
        onConfigure={onConfigure}
      />
    )
  }

  if (isEmbedWidgetId(id)) {
    return (
      <EmbedTile
        config={widget.embed}
        editing={editing}
        onConfigure={onConfigure}
        isDarkTheme={isDarkTheme}
      />
    )
  }

  if (isFloorplanWidgetId(id)) {
    if (!widget.floorplan) return null
    return (
      <LiveFloorplanTile
        config={widget.floorplan}
        ctx={ctx}
        distanceUnits={distanceUnits}
        // A wall display is dark through isDarkTheme.
        night={isDarkTheme || forceDark}
        editing={editing}
        onConfigure={onConfigure}
        readOnly={readOnly}
        // A tank's pump is never started from a wall display (ADR 0319).
        interactive={interactive && !editing}
        onOpenSecuritySettings={actions.onOpenSecuritySettings}
      />
    )
  }

  if (isPoiMapWidgetId(id)) {
    if (!widget.poiMap) return null
    return (
      <LivePoiMapTile
        config={widget.poiMap}
        editing={editing}
        onConfigure={onConfigure}
        isDarkTheme={isDarkTheme}
        forceDark={forceDark}
        distanceUnits={distanceUnits}
        interactive={interactive}
      />
    )
  }

  switch (id) {
    case 'vessel':
      return <MarineHeader />
    case 'wind':
      return (
        <LiveWindTile />
      )
    case 'depth-tide':
      return (
        <LiveDepthTideTile
          isImperialDistance={distanceUnits === 'imperial'}
          onOpen={editing ? undefined : onOpenForecast}
        />
      )
    case 'position':
      return (
        <LivePositionTile />
      )
    case 'today-now':
      return (
        <LiveTodayNowTile
          distanceUnits={distanceUnits}
          onOpen={editing ? undefined : onOpenForecast}
        />
      )
    case 'clock':
      return <LiveClockTile />
    case 'current-conditions':
      return <LiveCurrentConditionsTile distanceUnits={distanceUnits} />
    case 'forecast-conditions':
      return <LiveForecastConditionsTile units={distanceUnits} />
    case 'rain-radar':
      return <LiveRainRadarTile forceDark={forceDark} />
    case 'anchor-watch':
      return (
        <LiveAnchorWatchTile
          isImperial={distanceUnits === 'imperial'}
          isDarkTheme={isDarkTheme}
          showImageryLayer={showAnchorImagery}
          onImageryToggle={actions.onAnchorImageryToggle}
          onFullscreen={actions.onOpenAnchorWatch}
          interactive={interactive}
        />
      )
    case 'tanks':
      return <LiveTanksTile interactive={interactive && !editing} readOnly={readOnly} />
    case 'route':
      return <LiveRouteTile />
    case 'nearby-vessels':
      return <LiveNearbyVesselsTile distanceUnits={distanceUnits} />
    case 'battery-power':
      return <LiveBatteryPowerTile onOpenRoles={actions.onOpenHouseBankRoles} />
    case 'water-current':
      return <LiveWaterCurrentTile />
    case 'solar':
      return <LiveSolarTile />
    case 'alternator':
      return <LiveAlternatorTile />
    case 'generator':
      return <LiveGeneratorTile onOpenRoles={actions.onOpenGeneratorRoles} readOnly={readOnly} />
    case 'autopilot':
      return <LiveAutopilotTile readOnly={readOnly} />
    case 'hot-water':
      return <LiveHotWaterTile onOpenSetup={actions.onOpenHotWaterSetup} readOnly={readOnly} distanceUnits={distanceUnits} />
    case 'security-alarm':
      return <LiveSecurityAlarmTile readOnly={readOnly} onOpenSettings={actions.onOpenSecuritySettings} />
    default:
      return null
  }
})
