import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { HotWaterSettingsProvider, useHotWaterSettingsFormContext } from '@/components/settings/hot-water-settings-context'
import { HotWaterSection } from '@/components/settings/sections/hot-water-section'

const saveMock = vi.hoisted(() => vi.fn().mockResolvedValue(undefined))

vi.mock('@/hooks/use-hot-water', () => {
  const settings = {
    on_after_minutes: 5, off_after_minutes: 10, min_off_minutes: 15, morning_time: '07:00', morning_run_minutes: 60,
    floor_percent: 50, manual_run_minutes: 60, shore_gone_seconds: 60, stale_after_minutes: 10,
  }
  return {
    useHotWaterSettings: () => ({ settings, error: null }),
    saveHotWaterSettings: saveMock,
  }
})

function Probe() {
  const { dirty, save, reset } = useHotWaterSettingsFormContext()
  return (
    <div>
      <span data-testid="dirty">{String(dirty)}</span>
      <button onClick={() => void save().catch(() => undefined)}>save</button>
      <button onClick={reset}>reset</button>
    </div>
  )
}

function renderSection() {
  return render(
    <HotWaterSettingsProvider>
      <HotWaterSection />
      <Probe />
    </HotWaterSettingsProvider>,
  )
}

const input = (id: string) => document.querySelector(`#hot-water-${id}`) as HTMLInputElement

describe('Settings -> Hot water', () => {
  beforeEach(() => saveMock.mockClear())

  it('shows every timing and threshold the server holds', () => {
    renderSection()
    expect(input('morning_time')).toHaveValue('07:00')
    expect(input('on_after_minutes')).toHaveValue(5)
    expect(input('off_after_minutes')).toHaveValue(10)
    expect(input('min_off_minutes')).toHaveValue(15)
    expect(input('morning_run_minutes')).toHaveValue(60)
    expect(input('floor_percent')).toHaveValue(50)
    expect(input('manual_run_minutes')).toHaveValue(60)
    expect(input('shore_gone_seconds')).toHaveValue(60)
    expect(input('stale_after_minutes')).toHaveValue(10)
  })

  it('has no Save button of its own: an edit makes the page dirty and saving writes it once', async () => {
    renderSection()
    expect(screen.getByTestId('dirty')).toHaveTextContent('false')
    fireEvent.change(input('floor_percent'), { target: { value: '40' } })
    fireEvent.change(input('morning_time'), { target: { value: '06:30' } })
    expect(screen.getByTestId('dirty')).toHaveTextContent('true')
    fireEvent.click(screen.getByText('save'))
    await waitFor(() => expect(saveMock).toHaveBeenCalledTimes(1))
    expect(saveMock.mock.calls[0][0]).toMatchObject({ floor_percent: 40, morning_time: '06:30', on_after_minutes: 5 })
    await waitFor(() => expect(screen.getByTestId('dirty')).toHaveTextContent('false'))
  })

  it('names a value the server would refuse and does not save it', async () => {
    renderSection()
    fireEvent.change(input('on_after_minutes'), { target: { value: '500' } })
    expect(screen.getByText(/must be a whole number, 1 to 120 minutes/)).toBeInTheDocument()
    fireEvent.click(screen.getByText('save'))
    await Promise.resolve()
    expect(saveMock).not.toHaveBeenCalled()
  })

  it('puts the draft back on reset', () => {
    renderSection()
    fireEvent.change(input('min_off_minutes'), { target: { value: '30' } })
    fireEvent.click(screen.getByText('reset'))
    expect(input('min_off_minutes')).toHaveValue(15)
    expect(screen.getByTestId('dirty')).toHaveTextContent('false')
  })
})
