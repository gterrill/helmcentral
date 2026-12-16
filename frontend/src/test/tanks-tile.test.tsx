import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

import { TanksTile } from '@/components/tanks-tile'
import type { TankLevel } from '@/hooks/use-tanks-state'

function tank(overrides: Partial<TankLevel>): TankLevel {
  return {
    id: 'tank-1',
    label: 'Fuel',
    category: 'fuel',
    kind: 'fuel',
    level_percent: 60,
    warn_percent: 20,
    alarm_percent: 10,
    alarms_off: false,
    filling: false,
    seconds_to_full: null,
    ...overrides,
  }
}

describe('TanksTile', () => {
  it('puts consecutive tanks of one category in a group of their own', () => {
    render(
      <TanksTile
        tanks={[
          tank({ id: 'freshWater.1', label: 'Fresh', category: 'freshWater', kind: 'water' }),
          tank({ id: 'fuel.1', label: 'Fuel Port', category: 'fuel' }),
          tank({ id: 'fuel.2', label: 'Fuel Stbd', category: 'fuel' }),
          tank({ id: 'blackWater.1', label: 'Black', category: 'blackWater', kind: 'waste' }),
        ]}
        loading={false}
        lastUpdateAgeS={null}
      />,
    )

    const groups = screen.getAllByTestId('tank-group')
    expect(groups).toHaveLength(3)
    expect(groups[1]).toContainElement(screen.getByText('Fuel Port'))
    expect(groups[1]).toContainElement(screen.getByText('Fuel Stbd'))
    expect(groups[0]).not.toContainElement(screen.getByText('Fuel Port'))
    expect(groups[2]).toContainElement(screen.getByText('Black'))
  })

  // Finding: eight tank rows sat permanently green on a live board. A
  // healthy tank must render with no alert colour at all — neither on the
  // label, the bar nor the number — and the earlier hardcoded hex is gone
  // entirely.
  it('renders a healthy tank with no alert colour on the label, bar or number', () => {
    render(<TanksTile tanks={[tank({ kind: 'fuel', level_percent: 60 })]} loading={false} lastUpdateAgeS={null} />)

    const label = screen.getByText('Fuel')
    expect(label).not.toHaveClass('text-amber-600', 'text-red-600')
    expect(label).toHaveClass('text-foreground')

    const percent = screen.getByText('60%')
    expect(percent).toHaveClass('text-foreground')
    expect(percent).not.toHaveClass('text-amber-600', 'text-red-600')

    expect(screen.getByText('OK')).toBeInTheDocument()

    const { container } = render(<TanksTile tanks={[tank({ kind: 'fuel', level_percent: 60 })]} loading={false} lastUpdateAgeS={null} />)
    expect(container.innerHTML).not.toMatch(/#[0-9a-fA-F]{3,8}/)
  })

  it('warns a low fuel tank in amber with a LOW word, not the resting-normal colour', () => {
    render(<TanksTile tanks={[tank({ kind: 'fuel', level_percent: 15 })]} loading={false} lastUpdateAgeS={null} />)

    expect(screen.getByText('15%')).toHaveClass('text-amber-600')
    expect(screen.getByText('LOW')).toBeInTheDocument()
  })

  it('flags a critically low fuel tank in red with a CRIT word', () => {
    render(<TanksTile tanks={[tank({ kind: 'fuel', level_percent: 5 })]} loading={false} lastUpdateAgeS={null} />)

    expect(screen.getByText('5%')).toHaveClass('text-red-600')
    expect(screen.getByText('CRIT')).toBeInTheDocument()
  })

  // Water inverts: a nearly-full water tank is healthy, a nearly-empty one
  // is critical. Preserve that direction exactly.
  it('treats a full water tank as healthy and a near-empty one as critical', () => {
    render(
      <TanksTile
        tanks={[
          tank({ id: 'w1', label: 'Fresh Water', kind: 'water', level_percent: 95 }),
          tank({ id: 'w2', label: 'Fresh Water 2', kind: 'water', level_percent: 8 }),
        ]}
        loading={false}
        lastUpdateAgeS={null}
      />,
    )

    expect(screen.getByText('95%')).toHaveClass('text-foreground')
    expect(screen.getByText('8%')).toHaveClass('text-red-600')
  })

  // Waste inverts again: a nearly-full waste tank is the bad state, so its
  // warn/critical word reads HIGH, not LOW.
  it('flags a nearly-full waste tank as warn with a HIGH word, and overflowing as critical', () => {
    render(
      <TanksTile
        tanks={[
          tank({ id: 'ws1', label: 'Waste', kind: 'waste', level_percent: 85, warn_percent: 80, alarm_percent: 90 }),
          tank({ id: 'ws2', label: 'Waste 2', kind: 'waste', level_percent: 95, warn_percent: 80, alarm_percent: 90 }),
        ]}
        loading={false}
        lastUpdateAgeS={null}
      />,
    )

    expect(screen.getByText('85%')).toHaveClass('text-amber-600')
    expect(screen.getByText('HIGH')).toBeInTheDocument()
    expect(screen.getByText('95%')).toHaveClass('text-red-600')
    expect(screen.getByText('CRIT')).toBeInTheDocument()
  })

  // One set of levels drives the tile and the alarms (ADR 0214): the tile
  // colours by the levels the server resolved for this tank, not by numbers of
  // its own.
  it('colours a tank by its own resolved levels', () => {
    render(
      <TanksTile
        tanks={[tank({ kind: 'fuel', level_percent: 28, warn_percent: 30, alarm_percent: 25 })]}
        loading={false}
        lastUpdateAgeS={null}
      />,
    )
    expect(screen.getByText('28%')).toHaveClass('text-amber-600')
    expect(screen.getByText('LOW')).toBeInTheDocument()
  })

  it('keeps colouring a tank whose alarms are off', () => {
    render(
      <TanksTile tanks={[tank({ kind: 'fuel', level_percent: 5, alarms_off: true })]} loading={false} lastUpdateAgeS={null} />,
    )
    expect(screen.getByText('5%')).toHaveClass('text-red-600')
    expect(screen.getByText('CRIT')).toBeInTheDocument()
  })

  it('says why there are no levels instead of colouring by numbers the alarms do not use', () => {
    render(<TanksTile tanks={[]} loading={false} error="tank levels unavailable, the equipment items could not be read" lastUpdateAgeS={null} />)
    expect(screen.getByRole('alert')).toHaveTextContent(/equipment items could not be read/)
    expect(screen.queryByText('No tank data available')).not.toBeInTheDocument()
  })

  it('greys the tile and blanks readings once the feed is stale', () => {
    render(<TanksTile tanks={[tank({ level_percent: 5 })]} loading={false} lastUpdateAgeS={999} />)

    expect(screen.getByTestId('tile-stale-badge')).toBeInTheDocument()
    // A stale critical reading can't be trusted, so both the percent and its
    // state word read as unknown, not as a frozen "CRIT" claim.
    expect(screen.getAllByText('—')).toHaveLength(2)
    expect(screen.queryByText('CRIT')).not.toBeInTheDocument()
  })

  it('does not go stale when no age has ever been reported for this source', () => {
    render(<TanksTile tanks={[tank({})]} loading={false} lastUpdateAgeS={null} />)

    expect(screen.queryByTestId('tile-stale-badge')).not.toBeInTheDocument()
  })

  // The tile edge carries the worst tank tone (ADR 0081).
  describe('tile state (ADR 0081)', () => {
    it('carries a critical tank as the alarm state', () => {
      const { container } = render(
        <TanksTile
          tanks={[tank({ id: 't1', kind: 'fuel', level_percent: 60 }), tank({ id: 't2', kind: 'fuel', level_percent: 5 })]}
          loading={false} lastUpdateAgeS={null}
        />,
      )
      expect(container.querySelector('[data-slot="card"]')).toHaveAttribute('data-state', 'alarm')
    })

    it('carries a warn tank as the warn state when nothing is worse', () => {
      const { container } = render(
        <TanksTile tanks={[tank({ kind: 'fuel', level_percent: 15 })]} loading={false} lastUpdateAgeS={null} />,
      )
      expect(container.querySelector('[data-slot="card"]')).toHaveAttribute('data-state', 'warn')
    })

    it('carries no state when every tank is healthy', () => {
      const { container } = render(
        <TanksTile tanks={[tank({ kind: 'fuel', level_percent: 60 })]} loading={false} lastUpdateAgeS={null} />,
      )
      expect(container.querySelector('[data-slot="card"]')).not.toHaveAttribute('data-state')
    })

    it('suppresses the state on a stale feed', () => {
      const { container } = render(
        <TanksTile tanks={[tank({ kind: 'fuel', level_percent: 5 })]} loading={false} lastUpdateAgeS={999} />,
      )
      expect(container.querySelector('[data-slot="card"]')).not.toHaveAttribute('data-state')
    })
  })

  it('shows no fuel aboard, range or time to empty row under the tank bars', () => {
    render(<TanksTile tanks={[tank({ kind: 'fuel' })]} loading={false} lastUpdateAgeS={null} />)

    expect(screen.queryByText(/fuel aboard/i)).not.toBeInTheDocument()
    expect(screen.queryByText(/range/i)).not.toBeInTheDocument()
    expect(screen.queryByText(/time to empty/i)).not.toBeInTheDocument()
  })
})

describe('TanksTile filling word', () => {
  const water = (overrides: Partial<TankLevel>) =>
    tank({ id: 'freshWater.3', label: 'Fresh', category: 'freshWater', kind: 'water', level_percent: 60, ...overrides })

  it('shows only the minutes left instead of OK', () => {
    render(<TanksTile tanks={[water({ filling: true, seconds_to_full: 12 * 60 })]} loading={false} lastUpdateAgeS={null} />)

    expect(screen.getByText('12 MIN')).toBeInTheDocument()
    expect(screen.queryByText(/FILLING/)).not.toBeInTheDocument()
    expect(screen.queryByText('OK')).not.toBeInTheDocument()
  })

  it('shows plain FILLING when no time is known', () => {
    render(<TanksTile tanks={[water({ filling: true, seconds_to_full: null })]} loading={false} lastUpdateAgeS={null} />)

    expect(screen.getByText('FILLING')).toBeInTheDocument()
    expect(screen.getByText('Filling')).toHaveClass('sr-only')
  })

  it('replaces LOW and CRIT with the time in the neutral word colour', () => {
    render(<TanksTile tanks={[water({ level_percent: 5, filling: true, seconds_to_full: 600 })]} loading={false} lastUpdateAgeS={null} />)

    expect(screen.queryByText('CRIT')).not.toBeInTheDocument()
    expect(screen.getByText('10 MIN').parentElement).toHaveClass('text-muted-foreground')
  })

  it('says what the word means to a screen reader', () => {
    render(<TanksTile tanks={[water({ filling: true, seconds_to_full: 12 * 60 })]} loading={false} lastUpdateAgeS={null} />)

    expect(screen.getByText('12 MIN')).toHaveAttribute('aria-hidden', 'true')
    expect(screen.getByText('Filling, about 12 minutes to full')).toHaveClass('sr-only')
  })

  it('keeps the usual word on a tank that is not filling', () => {
    render(<TanksTile tanks={[water({ filling: false, seconds_to_full: null })]} loading={false} lastUpdateAgeS={null} />)

    expect(screen.getByText('OK')).toBeInTheDocument()
  })

  it('shows no filling word on a stale feed', () => {
    render(<TanksTile tanks={[water({ filling: true, seconds_to_full: 600 })]} loading={false} lastUpdateAgeS={999} />)

    expect(screen.queryByText(/FILLING/)).not.toBeInTheDocument()
  })
})
