import { render, screen, fireEvent } from '@testing-library/react'
import { expect, test, vi } from 'vitest'

import { DepthTideTile } from '@/components/depth-tide-tile'
import type { DepthTrendData } from '@/hooks/use-depth-trend'
import type { TideToday } from '@/hooks/use-tide-today'

const emptyTrend: DepthTrendData = { points: [], since: 'window' }

const baseTide: TideToday = {
  datetime: new Date().toISOString(),
  current_tide_height_ft: 3,
  tide_direction: 'Falling',
  high_tide_time: new Date(Date.now() - 3600_000).toISOString(),
  high_tide_height_ft: 5,
  low_tide_time: new Date(Date.now() + 3600_000).toISOString(),
  low_tide_height_ft: 1,
  station_name: 'Test Station',
  provider: 'test',
}

test('shows estimated depth at the next low tide, in metric units', () => {
  render(
    <DepthTideTile
      depth={4}
      isImperialDistance={false}
      navigationState="anchored"
      depthTrend={emptyTrend}
      tide={baseTide}
      lastUpdateAgeS={null}
      timeZone="UTC"
    />,
  )

  // drop from current (3 ft) to low (1 ft) = 2 ft = 0.6096 m; 4 - 0.6096 = 3.3904 m
  expect(screen.getByText('Est. low')).toBeInTheDocument()
  expect(screen.getByText('3.4 m')).toBeInTheDocument()
})

test('shows estimated depth at the next low tide, in imperial units', () => {
  render(
    <DepthTideTile
      depth={4}
      isImperialDistance
      navigationState="anchored"
      depthTrend={emptyTrend}
      tide={baseTide}
      lastUpdateAgeS={null}
      timeZone="UTC"
    />,
  )

  // depth 13.1 ft - (3 ft - 1 ft) drop = 11.1 ft
  expect(screen.getByText('Est. low')).toBeInTheDocument()
  expect(screen.getByText('11.1 ft')).toBeInTheDocument()
})

const risingTide: TideToday = { ...baseTide, tide_direction: 'Rising' }

test('shows estimated depth at the next high tide when rising, in metric units', () => {
  render(
    <DepthTideTile
      depth={4}
      isImperialDistance={false}
      navigationState="anchored"
      depthTrend={emptyTrend}
      tide={risingTide}
      lastUpdateAgeS={null}
      timeZone="UTC"
    />,
  )

  // rise from current (3 ft) to high (5 ft) = 2 ft = 0.6096 m; 4 + 0.6096 = 4.6096 m
  expect(screen.getByText('Est. high')).toBeInTheDocument()
  expect(screen.getByText('4.6 m')).toBeInTheDocument()
  expect(screen.queryByText('Est. low')).not.toBeInTheDocument()
})

test('shows estimated depth at the next high tide when rising, in imperial units', () => {
  render(
    <DepthTideTile
      depth={4}
      isImperialDistance
      navigationState="anchored"
      depthTrend={emptyTrend}
      tide={risingTide}
      lastUpdateAgeS={null}
      timeZone="UTC"
    />,
  )

  // depth 13.1 ft + (5 ft - 3 ft) rise = 15.1 ft
  expect(screen.getByText('Est. high')).toBeInTheDocument()
  expect(screen.getByText('15.1 ft')).toBeInTheDocument()
})

test('hides the estimate when depth or tide data is unavailable', () => {
  render(
    <DepthTideTile
      depth={null}
      isImperialDistance={false}
      navigationState="anchored"
      depthTrend={emptyTrend}
      tide={baseTide}
      lastUpdateAgeS={null}
      timeZone="UTC"
    />,
  )

  expect(screen.queryByText('Est. low')).not.toBeInTheDocument()
})

// Code-review finding: tideToday sends the -1 height sentinel alongside an
// empty time for an extreme the station has none of - the old behaviour (a
// fabricated "now"/"tomorrow" time) rendered a "Low <tomorrow>" row here as
// if it were real data.
test('shows no Low row when the tide station has no future low', () => {
  const tide: TideToday = { ...baseTide, low_tide_time: '', low_tide_height_ft: -1 }
  const { container } = render(
    <DepthTideTile
      depth={4}
      isImperialDistance={false}
      navigationState="anchored"
      depthTrend={emptyTrend}
      tide={tide}
      lastUpdateAgeS={null}
      timeZone="UTC"
    />,
  )

  expect(container.textContent).toContain('High')
  expect(container.textContent).not.toContain('Low')
})

test('shows a negative next low height rather than hiding it', () => {
  const tide: TideToday = { ...baseTide, low_tide_height_ft: -0.4 }
  render(
    <DepthTideTile
      depth={4}
      isImperialDistance
      navigationState="anchored"
      depthTrend={emptyTrend}
      tide={tide}
      lastUpdateAgeS={null}
      timeZone="UTC"
    />,
  )

  expect(screen.getByText('(-0.4 ft)')).toBeInTheDocument()
})

// ── clickable-tile semantics ────────────────────────────────────────────
// Previously a bare <div onClick> with cursor-pointer styling: no role, no
// keyboard access, no focus ring. A touchscreen mouse-substitute is not a
// keyboard user's only way in.

test('becomes a real, clickable button when onOpen is provided', () => {
  const onOpen = vi.fn()
  render(
    <DepthTideTile
      depth={4}
      isImperialDistance={false}
      navigationState="anchored"
      depthTrend={emptyTrend}
      tide={baseTide}
      lastUpdateAgeS={null}
      timeZone="UTC"
      onOpen={onOpen}
    />,
  )

  const trigger = screen.getByRole('button')
  expect(trigger.tagName).toBe('BUTTON')
  expect(trigger.className).toMatch(/focus-visible:ring/)

  fireEvent.click(trigger)
  expect(onOpen).toHaveBeenCalledTimes(1)
})

test('stays a plain, non-interactive wrapper when there is nothing to open', () => {
  render(
    <DepthTideTile
      depth={4}
      isImperialDistance={false}
      navigationState="anchored"
      depthTrend={emptyTrend}
      tide={baseTide}
      lastUpdateAgeS={null}
      timeZone="UTC"
    />,
  )

  expect(screen.queryByRole('button')).not.toBeInTheDocument()
})

// ── staleness ────────────────────────────────────────────────────────────
// Depth is the number you run aground on. A dead transducer must not leave
// a confident reading on screen forever.

test('flags the tile stale once the feed age passes the threshold', () => {
  render(
    <DepthTideTile
      depth={4}
      isImperialDistance={false}
      navigationState="anchored"
      depthTrend={emptyTrend}
      tide={baseTide}
      lastUpdateAgeS={5940}
      timeZone="UTC"
    />,
  )

  const badge = screen.getByTestId('tile-stale-badge')
  expect(badge).toHaveTextContent('1h 39m')
})

test('does not flag the tile stale when no update age is known', () => {
  render(
    <DepthTideTile
      depth={4}
      isImperialDistance={false}
      navigationState="anchored"
      depthTrend={emptyTrend}
      tide={baseTide}
      lastUpdateAgeS={null}
      timeZone="UTC"
    />,
  )

  expect(screen.queryByTestId('tile-stale-badge')).not.toBeInTheDocument()
})

// ADR 0230: the tide times are the boat's, not the device's. The runner is on
// UTC, so a half-hour zone away from it shows the difference.
test('shows tide times in the boat\'s zone, not the device\'s', () => {
  const tide: TideToday = {
    ...baseTide,
    high_tide_time: '2026-06-14T04:00:00Z',
    low_tide_time: '2026-06-14T10:00:00Z',
  }
  const props = {
    depth: 4,
    isImperialDistance: false,
    navigationState: 'underway',
    depthTrend: emptyTrend,
    tide,
    lastUpdateAgeS: null,
  }
  const { container, rerender } = render(<DepthTideTile {...props} timeZone="Australia/Adelaide" />)
  // Adelaide is UTC+9:30 in June: 04:00 UTC is 1.30 PM and 10:00 UTC is 7.30 PM.
  expect(container.textContent).toContain('1.30 PM')
  expect(container.textContent).toContain('7.30 PM')

  rerender(<DepthTideTile {...props} timeZone="UTC" />)
  expect(container.textContent).toContain('4.00 AM')
  expect(container.textContent).toContain('10.00 AM')
})

test('shows -- for the tide times until the boat has reported a zone', () => {
  const tide: TideToday = { ...baseTide, high_tide_time: '2026-06-14T04:00:00Z', low_tide_time: '2026-06-14T10:00:00Z' }
  const { container } = render(
    <DepthTideTile depth={4} isImperialDistance={false} navigationState="underway" depthTrend={emptyTrend} tide={tide} lastUpdateAgeS={null} timeZone={undefined} />,
  )
  expect(container.textContent).not.toContain('AM')
  expect(container.textContent).not.toContain('PM')
})

// The tile answers its own width: a two-column tile (112-155px) cannot hold
// the 3h trend beside the depth, or High and Low on one line.
test('a narrow tile drops the trend, shrinks the figures and stacks High over Low', () => {
  const { container } = render(
    <DepthTideTile
      depth={4}
      isImperialDistance={false}
      navigationState="anchored"
      depthTrend={{ points: [0, 1, 2].map((i) => ({ time: new Date(Date.now() - (3 - i) * 600_000).toISOString(), depth_m: 4 + i / 10 })), since: 'window' }}
      tide={baseTide}
      lastUpdateAgeS={null}
      timeZone="UTC"
    />,
  )
  expect(container.querySelector('.\\@container')).not.toBeNull()
  const high = screen.getByText((_, el) => el?.tagName === 'P' && (el.textContent ?? '').startsWith('High')).closest('div')!
  expect(high.className).toContain('@max-sm:flex-col')
  expect(high.className).not.toMatch(/(^|\s)md:/)
  expect(screen.getByText(/trend/i).closest('.\\@max-2xs\\:hidden')).not.toBeNull()
  expect(screen.getByText(/Test Station/)).toHaveClass('truncate')
})

// The local tide calibration, shown at a berth as under the anchor watch.
test('shows the calibration line under the tide when the answer carries one', () => {
  render(
    <DepthTideTile
      depth={4}
      isImperialDistance={false}
      navigationState="moored"
      depthTrend={emptyTrend}
      tide={baseTide}
      lastUpdateAgeS={null}
      timeZone="UTC"
      calibrationText="83% of range · 12 min earlier · 5 h of readings"
    />,
  )
  const line = screen.getByTestId('tide-calibration')
  expect(line.textContent).toBe('Calibration 83% of range · 12 min earlier · 5 h of readings')
  expect(line).toHaveClass('truncate')
  // The narrowest tile has no height to spare, so the line goes there.
  expect(line.className).toContain('@max-2xs:hidden')
})

test('shows a calibration still in progress with its ready time', () => {
  render(
    <DepthTideTile depth={4} isImperialDistance={false} navigationState="moored" depthTrend={emptyTrend} tide={baseTide} lastUpdateAgeS={null} timeZone="UTC" calibrationText="in progress (ready at ~6.40 PM)" />,
  )
  expect(screen.getByTestId('tide-calibration').textContent).toBe('Calibration in progress (ready at ~6.40 PM)')
})

test('shows no calibration line when there is none', () => {
  render(
    <DepthTideTile depth={4} isImperialDistance={false} navigationState="moored" depthTrend={emptyTrend} tide={baseTide} lastUpdateAgeS={null} timeZone="UTC" />,
  )
  expect(screen.queryByTestId('tide-calibration')).not.toBeInTheDocument()
  expect(screen.queryByText('Calibration')).not.toBeInTheDocument()
})
