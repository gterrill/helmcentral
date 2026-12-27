import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { TanksTile } from '@/components/tanks-tile'
import type { TankLevel } from '@/hooks/use-tanks-state'
import { resetQueryStore } from '@/lib/api-query'
import { resetTelemetryStoresForTest } from '@/lib/telemetry-store'

import { json, pump } from './fixtures/pumps'

function tank(overrides: Partial<TankLevel> = {}): TankLevel {
  return {
    id: 'tank-1', label: 'Black water PORT', category: 'blackWater', kind: 'waste', level_percent: 45,
    warn_percent: 80, alarm_percent: 90, alarms_off: false, filling: false, seconds_to_full: null, ...overrides,
  }
}

beforeEach(() => {
  vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(json({ runs: [] }))))
})

afterEach(() => {
  resetQueryStore()
  act(() => { resetTelemetryStoresForTest() })
  vi.unstubAllGlobals()
})

type Props = Partial<React.ComponentProps<typeof TanksTile>>
const show = (props: Props = {}) =>
  render(<TanksTile tanks={[tank()]} loading={false} lastUpdateAgeS={null} pumps={[pump()]} pumpsLive interactive timeZone="UTC" {...props} />)

describe('Tanks tile with pumps', () => {
  it('shows PUMPING in place of the status word only while pumping', () => {
    const { unmount } = show({ pumps: [pump({ state: 'on', pumping: false })] })
    expect(screen.queryByText('PUMPING')).toBeNull()
    expect(screen.getByText('OK')).toBeInTheDocument()
    unmount()

    show({ pumps: [pump({ state: 'on', pumping: true })] })
    expect(screen.getByText('PUMPING')).toBeInTheDocument()
    expect(screen.queryByText('OK')).toBeNull()
  })

  it('lets PUMPING win over FILLING', () => {
    show({ tanks: [tank({ filling: true, seconds_to_full: 600 })], pumps: [pump({ state: 'on', pumping: true })] })
    expect(screen.getByText('PUMPING')).toBeInTheDocument()
    expect(screen.queryByText('FILLING')).toBeNull()
    expect(screen.queryByText(/MIN/)).toBeNull()
  })

  it('keeps the tank level tone unchanged while pumping', () => {
    show({ tanks: [tank({ level_percent: 85 })], pumps: [pump({ state: 'on', pumping: true })] })
    expect(screen.getByText('85%')).toHaveClass('text-amber-600')
  })

  it('shows STILL ON in the alarm colour when a pump is still on', () => {
    show({ pumps: [pump({ state: 'on', still_on: true })] })
    const word = screen.getByText('STILL ON')
    expect(word).toHaveClass('text-red-600')
    expect(screen.getByText('45%')).toHaveClass('text-foreground')
  })

  it('shows no PUMPING when the tank feed is stale, and blanks the level as before', () => {
    show({ lastUpdateAgeS: 600, pumps: [pump({ state: 'on', pumping: true })] })
    expect(screen.queryByText('PUMPING')).toBeNull()
    expect(screen.queryByText('45%')).toBeNull()
  })

  it('shows no PUMPING when the stream is lost', () => {
    show({ pumpsLive: false, pumps: [pump({ state: 'on', pumping: true })] })
    expect(screen.queryByText('PUMPING')).toBeNull()
  })

  it('makes the row of a tank with a pump a button that names the tank and says what it opens', () => {
    show()
    const button = screen.getByRole('button', { name: /Black water PORT.*pump controls/i })
    expect(button.className).toMatch(/focus-visible:ring/)
    expect(button.className).toMatch(/after:-inset-y-2\.5/)
  })

  it('opens the pump panel from the row', async () => {
    show()
    fireEvent.click(screen.getByRole('button', { name: /pump controls/i }))
    expect(await screen.findByRole('button', { name: 'Start' })).toBeEnabled()
    expect(screen.getByText('Macerator port')).toBeInTheDocument()
  })

  it('gives the panel itself the focus, so Enter held on the row never starts the pump', async () => {
    show({ pumps: [pump()] })
    const button = screen.getByRole('button', { name: /Opens the pump controls/ })
    button.focus()
    fireEvent.click(button, { detail: 0 })
    await waitFor(() => expect(screen.getByRole('dialog')).toHaveFocus())
  })

  it('leaves a tank with no pump as a plain row', () => {
    show({ tanks: [tank({ id: 'tank-2', label: 'Fresh' })] })
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('has no button on a wall display', () => {
    show({ interactive: false })
    expect(screen.queryByRole('button')).toBeNull()
    expect(screen.getByText('Black water PORT')).toBeInTheDocument()
  })

  it('has no button while the layout is being edited, but still shows PUMPING', () => {
    show({ interactive: false, pumps: [pump({ state: 'on', pumping: true })] })
    expect(screen.queryByRole('button')).toBeNull()
    expect(screen.getByText('PUMPING')).toBeInTheDocument()
  })

  it('uses the one row for two pumps on a tank', () => {
    show({ pumps: [pump(), pump({ item_id: 'pump-2', name: 'Macerator starboard', state: 'on', pumping: true })] })
    expect(screen.getAllByRole('button')).toHaveLength(1)
    expect(screen.getByText('PUMPING')).toBeInTheDocument()
  })

  it('leaves the announcing to the panel while it is open, so nothing is said twice', async () => {
    show({ pumps: [pump({ state: 'on', pumping: true })] })
    const rowLine = () => screen.getAllByRole('status').filter((el) => el.textContent === 'Black water PORT: pumping')
    expect(rowLine()).toHaveLength(1)
    fireEvent.click(screen.getByRole('button', { name: /pump controls/i }))
    await screen.findByRole('button', { name: 'Stop' })
    expect(rowLine()).toHaveLength(0)
    expect(screen.getAllByRole('status').some((el) => el.textContent === 'Macerator port: pumping')).toBe(true)
  })

  it('announces a pump starting politely', () => {
    show({ pumps: [pump({ state: 'on', pumping: true })] })
    const status = screen.getByRole('status')
    expect(status).toHaveTextContent('Black water PORT: pumping')
  })
})
