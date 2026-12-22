import { render, screen } from '@testing-library/react'
import { beforeEach, expect, test, vi } from 'vitest'

import type { TideToday } from '@/hooks/use-tide-today'
import type { LowWaterClearanceResult } from '@/lib/low-water-clearance'

const mocks = vi.hoisted(() => ({
  vessel: { depth: 4, depthLastUpdateAgeS: 1, navigationState: 'moored' as string | null },
  watchSet: false,
  lowWater: vi.fn(),
}))

vi.mock('@/hooks/use-vessel-state', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/use-vessel-state')>()),
  useVesselFields: () => mocks.vessel,
  useVesselStateSelector: () => 'UTC',
}))
vi.mock('@/hooks/use-tide-today', () => ({
  useTideToday: () => ({
    tide: {
      datetime: new Date().toISOString(),
      current_tide_height_ft: 3,
      tide_direction: 'Falling',
      high_tide_time: new Date(Date.now() - 3600_000).toISOString(),
      high_tide_height_ft: 5,
      low_tide_time: new Date(Date.now() + 3600_000).toISOString(),
      low_tide_height_ft: 1,
      station_name: 'Test Station',
      provider: 'test',
    } satisfies TideToday,
  }),
}))
vi.mock('@/hooks/use-depth-trend', () => ({ useDepthTrend: () => ({ points: [], since: 'window' }) }))
vi.mock('@/hooks/use-anchor-watch', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/use-anchor-watch')>()),
  useAnchorWatchSelector: () => mocks.watchSet,
}))
vi.mock('@/hooks/use-anchor-low-water', () => ({ useAnchorLowWater: (...args: unknown[]) => mocks.lowWater(...args) }))

import { LiveDepthTideTile } from '@/components/depth-tide-tile'

const verdict: LowWaterClearanceResult = {
  status: 'ok',
  depthAtLowM: 2.4,
  clearanceM: 1.2,
  lowTideTime: '2026-12-22T08:00:00Z',
  calibration: { ready: true, hoursOfReadings: 5.2, shallowestDiffers: false, k: 0.83, tideMinutesLater: -12, shallowestSounded: { depthM: 2.3, halfWidthM: 0.1 } },
}

beforeEach(() => {
  mocks.vessel.navigationState = 'moored'
  mocks.watchSet = false
  mocks.lowWater.mockReset()
  mocks.lowWater.mockReturnValue({ lowWater: verdict, workedOutAt: '2026-12-22T06:00:00Z', failed: false })
})

test('shows the calibration line at a berth', () => {
  render(<LiveDepthTideTile isImperialDistance={false} />)
  const line = screen.getByTestId('tide-calibration')
  expect(line.textContent).toBe('Calibration 83% of range · 12 min earlier · 5 h of readings')
  expect(line.className).not.toContain('opacity-70')
})

test('marks the line as not updated after a failed poll, as the Anchor Watch panel does', () => {
  mocks.lowWater.mockReturnValue({ lowWater: verdict, workedOutAt: '2026-12-22T06:00:00Z', failed: true })
  render(<LiveDepthTideTile isImperialDistance={false} />)
  const line = screen.getByTestId('tide-calibration')
  expect(line.textContent).toContain('not updated since 6.00 AM')
  expect(line.className).toContain('opacity-70')
  expect(line.className).toContain('italic')
})

test('does not ask for the low-water answer under way with no watch', () => {
  mocks.vessel.navigationState = 'motoring'
  mocks.lowWater.mockReturnValue({ lowWater: null, workedOutAt: null, failed: false })
  render(<LiveDepthTideTile isImperialDistance={false} />)
  expect(mocks.lowWater).toHaveBeenCalledWith(15, false)
  expect(screen.queryByTestId('tide-calibration')).not.toBeInTheDocument()
})

test('asks for it when anchored, moored or a watch is set', () => {
  for (const [state, watch] of [['anchored', false], ['moored', false], ['motoring', true]] as const) {
    mocks.vessel.navigationState = state
    mocks.watchSet = watch
    mocks.lowWater.mockClear()
    const { unmount } = render(<LiveDepthTideTile isImperialDistance={false} />)
    expect(mocks.lowWater).toHaveBeenLastCalledWith(15, true)
    unmount()
  }
})
