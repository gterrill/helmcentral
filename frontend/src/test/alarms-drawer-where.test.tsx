import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

import { AlarmsDrawer } from '@/components/alarms-drawer'
import type { ActiveAlarm } from '@/hooks/use-alarms'

vi.mock('@/hooks/use-alarm-rules', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/use-alarm-rules')>()),
  useAlarmLog: () => ({ entries: [], refresh: vi.fn().mockResolvedValue(undefined) }),
  useAlarmRuleHolders: () => ({ vessel: { id: 'vessel', name: 'Vessel' }, items: [], roles: [] }),
}))

const base: ActiveAlarm = {
  rule_id: 'rule-1',
  label: 'Starter battery low',
  path: 'electrical.batteries.7.voltage',
  phase: 'active',
  state: 'alarm',
  value: 11,
  message: 'Starter battery low: 11 V',
  op: 'below',
  threshold: 12,
  hysteresis: 0.3,
  clear_value: 12.3,
  unit: 'V',
  raised_at: '2026-10-27T02:14:00Z',
  silenced: false,
  can_silence: false,
  can_acknowledge: true,
}

function renderCard(alarm: ActiveAlarm) {
  render(
    <AlarmsDrawer
      alarms={[alarm]}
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
}

describe('AlarmsDrawer where line (ADR 0314)', () => {
  it('names the item and the larger item it is part of', () => {
    renderCard({ ...base, item_id: 'b', item_name: 'Battery', part_of: 'e', part_of_name: 'Port engine' })
    expect(screen.getByTestId('alarm-where').textContent).toBe('Battery · Port engine')
  })

  it('names the item alone when it is part of nothing', () => {
    renderCard({ ...base, item_id: 'e', item_name: 'Port engine' })
    expect(screen.getByTestId('alarm-where').textContent).toBe('Port engine')
  })

  it('shows no line when the alarm has no item', () => {
    renderCard(base)
    expect(screen.queryByTestId('alarm-where')).not.toBeInTheDocument()
  })

  it('shows the engine alone under a quiet alternator that is part of it', () => {
    renderCard({
      ...base,
      rule_id: 'quiet:alt:alternator',
      label: 'Port alternator Silent',
      message: 'Port alternator has stopped sending.',
      item_id: 'alt',
      item_name: 'Port alternator',
      part_of: 'e',
      part_of_name: 'Port engine',
    })
    expect(screen.getByTestId('alarm-where').textContent).toBe('Port engine')
  })

  it('offers Ignore for the silent device on a quiet item alarm, and shows its message once', () => {
    renderCard({
      ...base,
      rule_id: 'quiet:t:tank',
      label: 'Diesel tank Silent',
      path: 'helmcentral.anomaly.items.t.tank.quiet',
      op: 'above',
      value: 1,
      clear_value: 0.5,
      unit: undefined,
      message: 'Diesel tank has stopped sending.',
      evidence: 'Diesel tank has stopped sending.',
      live_sensors: [{ identifier: 'n2k.tank.1', name: 'Fuel sender', label: 'Fuel sender', text: 'Fuel sender has stopped sending' }],
    })
    expect(screen.getByRole('button', { name: 'Ignore Fuel sender' })).toBeInTheDocument()
    expect(screen.getAllByText('Diesel tank has stopped sending.')).toHaveLength(1)
  })

  it('leaves the item out when the title already starts with its name', () => {
    renderCard({ ...base, label: 'Port starter battery Low', item_id: 'b', item_name: 'Port starter battery', part_of: 'e', part_of_name: 'Port engine' })
    expect(screen.getByTestId('alarm-where').textContent).toBe('Port engine')
  })

  it('shows no line when the title starts with the item name and there is no parent', () => {
    renderCard({ ...base, label: 'Fuel starboard Low', item_id: 't', item_name: 'Fuel starboard' })
    expect(screen.queryByTestId('alarm-where')).not.toBeInTheDocument()
  })

  it('matches the item name at the start of the title without regard to case or padding', () => {
    renderCard({ ...base, label: 'FUEL STARBOARD low', item_id: 't', item_name: '  fuel starboard ' })
    expect(screen.queryByTestId('alarm-where')).not.toBeInTheDocument()
  })

  it('keeps the item when the title only mentions it later', () => {
    renderCard({ ...base, label: 'Low on Fuel starboard', item_id: 't', item_name: 'Fuel starboard' })
    expect(screen.getByTestId('alarm-where').textContent).toBe('Fuel starboard')
  })
})
