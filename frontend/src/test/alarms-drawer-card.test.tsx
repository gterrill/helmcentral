import { render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { AlarmsDrawer } from '@/components/alarms-drawer'
import type { ActiveAlarm } from '@/hooks/use-alarms'
import { installFakeTelemetryStream } from './helpers/fake-telemetry-stream'

const stream = installFakeTelemetryStream()

// ADR 0230: the card's times are the boat's. The runner is on UTC; the boat is in Adelaide.
beforeEach(() => {
  stream.seed('vessel-state', { timezone: 'Australia/Adelaide', timezone_source: 'fix' })
})

// useAlarmLog is the one hook the drawer still owns itself; rules now come
// in as props (see alarms-drawer-actions.test.tsx for the pattern), so this
// file passes empty rules directly instead of mocking useAlarmRules.
vi.mock('@/hooks/use-alarm-rules', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/use-alarm-rules')>()),
  useAlarmLog: () => ({ entries: [], refresh: vi.fn().mockResolvedValue(undefined) }),
  useAlarmRuleHolders: () => ({ vessel: { id: 'vessel', name: 'Vessel' }, items: [], roles: [] }),
}))

function makeAlarm(overrides: Partial<ActiveAlarm> = {}): ActiveAlarm {
  return {
    rule_id: 'helmcentral:anchor-drag',
    label: 'Anchor dragging',
    path: 'notifications.navigation.anchor',
    phase: 'active',
    state: 'alarm',
    value: 62,
    message: 'Anchor dragging: 62m from where it was set',
    silenced: false,
    can_silence: false,
    can_acknowledge: true,
    ...overrides,
  }
}

function renderDrawer(alarms: ActiveAlarm[]) {
  const { container } = render(
    <AlarmsDrawer
      alarms={alarms}
      onAcknowledge={vi.fn().mockResolvedValue(undefined)}
      onSilence={vi.fn().mockResolvedValue(undefined)}
      rules={[]}
      loading={false}
      error={null}
      createRule={vi.fn()}
      updateRule={vi.fn()}
      deleteRule={vi.fn()}
      collisionTuningUrl={null}
      forecastWarnings={null}
    />,
  )
  return container
}

describe('AlarmsDrawer active alarm card', () => {
  it('renders the rule label as headline, the operator sentence, no path, and the acknowledged pill', () => {
    renderDrawer([
      makeAlarm({
        rule_id: 'helmcentral:barometer-falling',
        label: 'Barometer falling',
        path: 'helmcentral.environment.pressureRate',
        op: 'below',
        threshold: -0.03,
        hysteresis: 0.01,
        clear_value: -0.02,
        value: -0.0305,
        unit: 'Pa/s',
        state: 'warn',
        phase: 'acknowledged',
        raised_at: '2026-09-06T05:41:00Z',
        acked_at: '2026-09-06T06:12:00Z',
        silenced: true,
        can_silence: false,
        can_acknowledge: false,
      }),
    ])

    // Headline is the label, not the machine path.
    expect(screen.getByText('Barometer falling')).toBeInTheDocument()

    // The sailor's own sentence, not the raw Pa/s rule condition.
    expect(
      screen.getByText('Falling 1.1 mb/hr. Clears once the fall eases to 0.7 mb/hr.'),
    ).toBeInTheDocument()

    // The path is machinery; the meta line carries only the times.
    expect(screen.queryByText('helmcentral.environment.pressureRate')).toBeNull()

    // No missing-time placeholder anywhere on the card.
    expect(screen.queryByText(/--/)).toBeNull()

    expect(screen.getByText('Acknowledged · still live')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /acknowledge/i })).toBeNull()
    expect(screen.queryByRole('button', { name: /silence/i })).toBeNull()
  })

  it('renders a bus notification as title and plain sentence, with no path and no clearing claim', () => {
    renderDrawer([
      makeAlarm({
        rule_id: 'notifications:radar.fur6424A.guardZone.1',
        label: 'Radar Guard Zone 1',
        path: 'notifications.radar.fur6424A.guardZone.1',
        message: 'Target in guard zone 1.',
        state: 'alert',
        phase: 'active',
        acked_at: undefined,
        raised_at: undefined,
      }),
    ])

    expect(screen.getByText('Radar Guard Zone 1')).toBeInTheDocument()
    expect(screen.getByText('Target in guard zone 1.')).toBeInTheDocument()
    expect(screen.queryByText(/Clears when the source/)).toBeNull()
    expect(screen.queryByText(/fur6424A/)).toBeNull()
    expect(screen.queryByText(/^Raised/)).toBeNull()
  })

  it('renders no body line when the condition sentence is empty', () => {
    renderDrawer([
      makeAlarm({
        rule_id: 'notifications:navigation.anchor',
        label: 'Navigation Anchor',
        path: 'notifications.navigation.anchor',
        message: '',
        op: undefined,
        state: 'alert',
        phase: 'active',
      }),
    ])
    expect(screen.getByText('Navigation Anchor')).toBeInTheDocument()
    expect(screen.getByText('Navigation Anchor').nextElementSibling?.tagName).not.toBe('P')
  })

  it('renders the rule label without the path, for a rule alarm', () => {
    renderDrawer([
      makeAlarm({
        rule_id: 'house-bank-low',
        label: 'House bank low',
        path: 'electrical.batteries.house.voltage',
        op: 'above',
        threshold: 14.9,
        clear_value: 14.4,
        value: 14.9,
        unit: 'V',
        state: 'alarm',
        phase: 'active',
      }),
    ])

    expect(screen.getByText('House bank low')).toBeInTheDocument()
    expect(screen.queryByText('electrical.batteries.house.voltage')).toBeNull()
  })

  it('renders a generic above rule sentence for a voltage alarm', () => {
    renderDrawer([
      makeAlarm({
        rule_id: 'house-bank-low',
        label: 'House bank low',
        path: 'electrical.batteries.house.voltage',
        op: 'above',
        threshold: 14.9,
        clear_value: 14.4,
        value: 14.9,
        unit: 'V',
        state: 'alarm',
        phase: 'active',
      }),
    ])

    expect(screen.getByText('Now 14.9 V. Clears below 14.4 V.')).toBeInTheDocument()
  })

  it('stacks the right column under the text below the sm breakpoint, so a phone gets a row each rather than a squeeze', () => {
    renderDrawer([makeAlarm({ label: 'Anchor dragging' })])

    const headline = screen.getByText('Anchor dragging')
    // Headline -> text block (min-w-0) -> outer row. The outer row is the
    // one that switches from a column on a phone to a row at sm.
    const outerRow = headline.parentElement?.parentElement
    expect(outerRow?.className).toContain('flex-col')
    expect(outerRow?.className).toContain('sm:flex-row')
  })

  it('gives alert and warn cards different colour classes', () => {
    renderDrawer([
      makeAlarm({ rule_id: 'a', label: 'Alert one', state: 'alert' }),
      makeAlarm({ rule_id: 'b', label: 'Warn one', state: 'warn' }),
    ])

    const alertHeadline = screen.getByText('Alert one')
    const warnHeadline = screen.getByText('Warn one')
    expect(alertHeadline.className).not.toBe(warnHeadline.className)
  })
})

describe('AlarmsDrawer times', () => {
  it('writes raised and acknowledged times in the boat\'s zone, not the device\'s', () => {
    renderDrawer([
      makeAlarm({
        state: 'warn',
        phase: 'acknowledged',
        raised_at: '2020-01-02T05:41:00Z',
        acked_at: '2020-01-02T06:12:00Z',
        can_acknowledge: false,
      }),
    ])
    // Adelaide is UTC+10:30 in January: 05:41 UTC is 4.11 PM there, on the same day.
    expect(screen.getByText(/2 Jan 4.11 PM/)).toBeInTheDocument()
    expect(screen.getByText(/2 Jan 4.42 PM/)).toBeInTheDocument()
  })
})
