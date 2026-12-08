import { fireEvent, render, screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

import { AlarmsDrawer } from '@/components/alarms-drawer'
import type { AlarmRule } from '@/hooks/use-alarm-rules'
import type { SignalKPath } from '@/hooks/use-signalk-paths'
import { expectIdentifierInput } from '@/test/helpers/input-attributes'

/**
 * Rules are a prop now (lifted into App, see alarms-drawer-actions.test.tsx),
 * so this file passes a rules array straight into the component; only
 * useAlarmLog and useSignalKPaths still need stubbing.
 */
const pathsMock = vi.hoisted(() => ({ paths: [] as SignalKPath[] }))
const holdersMock = vi.hoisted(() => ({
  value: { vessel: { id: 'vessel', name: 'Vessel' }, items: [], roles: [] } as import('@/hooks/use-alarm-rules').AlarmRuleHolders,
}))

vi.mock('@/hooks/use-alarm-rules', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/use-alarm-rules')>()),
  useAlarmLog: () => ({ entries: [], refresh: vi.fn().mockResolvedValue(undefined) }),
  useAlarmRuleHolders: () => holdersMock.value,
}))

vi.mock('@/hooks/use-signalk-paths', () => ({
  useSignalKPaths: () => ({ paths: pathsMock.paths }),
}))

function rule(overrides: Partial<AlarmRule> = {}): AlarmRule {
  return {
    id: 'rule-1',
    enabled: true,
    path: 'environment.pressureRate',
    item_id: 'vessel',
    reading: 'environment.pressureRate',
    label: 'Barometer falling',
    op: 'below',
    value: -0.03,
    hysteresis: 0,
    dwell_seconds: 10,
    stale_after_seconds: 0,
    state: 'warn',
    methods: ['visual', 'sound'],
    notify: null,
    escalate_after_seconds: 0,
    ...overrides,
  }
}

function renderDrawer(rules: AlarmRule[], paths: SignalKPath[] = [], createRule = vi.fn()) {
  pathsMock.paths = paths
  render(
    <AlarmsDrawer
      alarms={[]}
      onAcknowledge={vi.fn()}
      onSilence={vi.fn()}
      rules={rules}
      loading={false}
      error={null}
      createRule={createRule}
      updateRule={vi.fn()}
      deleteRule={vi.fn()}
      collisionTuningUrl={null}
      forecastWarnings={null}
    />,
  )
}

describe('RuleForm reading', () => {
  it('keeps the phone keyboard from correcting the reading', () => {
    renderDrawer([])

    fireEvent.click(screen.getByRole('button', { name: /add rule/i }))

    const field = screen.getByLabelText('Reading')
    expectIdentifierInput(field)
  })
})

describe('RuleForm advanced disclosure', () => {
  it('hides Deadband, Must hold for and Escalate after until Advanced is opened when creating', () => {
    renderDrawer([])

    fireEvent.click(screen.getByRole('button', { name: /add rule/i }))

    expect(screen.queryByLabelText(/deadband/i)).toBeNull()
    expect(screen.queryByLabelText(/must hold for/i)).toBeNull()
    expect(screen.queryByLabelText(/escalate after/i)).toBeNull()

    const advancedToggle = screen.getByRole('button', { name: /advanced/i })
    expect(advancedToggle).toHaveAttribute('aria-expanded', 'false')

    fireEvent.click(advancedToggle)

    expect(screen.getByLabelText(/deadband/i)).toBeInTheDocument()
    expect(screen.getByLabelText(/must hold for/i)).toBeInTheDocument()
    expect(screen.getByLabelText(/escalate after/i)).toBeInTheDocument()
    expect(advancedToggle).toHaveAttribute('aria-expanded', 'true')
  })

  it('opens Advanced by default when editing a rule with a non-default dwell', () => {
    renderDrawer([rule({ dwell_seconds: 1800 })])

    fireEvent.click(screen.getByRole('button', { name: /edit barometer falling/i }))

    const dwellInput = screen.getByLabelText(/must hold for/i) as HTMLInputElement
    expect(dwellInput).toBeInTheDocument()
    expect(dwellInput.value).toBe('1800')
    expect(screen.getByRole('button', { name: /advanced/i })).toHaveAttribute('aria-expanded', 'true')
  })

  it('keeps Advanced closed by default when editing a rule that matches all the defaults', () => {
    // newAlarmRuleDraft() defaults: hysteresis 0, dwell_seconds 10, escalate_after_seconds 0.
    renderDrawer([rule({ hysteresis: 0, dwell_seconds: 10, escalate_after_seconds: 0 })])

    fireEvent.click(screen.getByRole('button', { name: /edit barometer falling/i }))

    expect(screen.getByRole('button', { name: /advanced/i })).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByLabelText(/must hold for/i)).toBeNull()
  })
})

describe('RuleForm threshold unit', () => {
  it('shows the SI unit on the Threshold label and a converted hint when the path has a known unit', () => {
    renderDrawer([rule({ path: 'helmcentral.environment.pressureRate', reading: 'helmcentral.environment.pressureRate', value: -0.03 })],
      [{ path: 'helmcentral.environment.pressureRate', units: 'Pa/s' }])

    fireEvent.click(screen.getByRole('button', { name: /edit barometer falling/i }))

    expect(screen.getByText('Threshold (Pa/s)')).toBeInTheDocument()
    expect(screen.getByText('= -1.1 mb/hr')).toBeInTheDocument()
  })

  it('leaves the Threshold label plain and shows no hint when the path has no known unit', () => {
    renderDrawer([rule({ path: 'some.unknown.path', reading: 'some.unknown.path', value: 5 })], [])

    fireEvent.click(screen.getByRole('button', { name: /edit barometer falling/i }))

    expect(screen.getByText('Threshold')).toBeInTheDocument()
    expect(screen.queryByText(/^=/)).toBeNull()
  })
})

describe('rule card marks', () => {
  it('keeps the marks outside the truncated label so a long label cannot hide them', () => {
    holdersMock.value = { vessel: { id: 'vessel', name: 'Vessel' }, items: [], roles: [] }
    renderDrawer([rule({ label: 'Cummins QSB 6.7 boost pressure running high', needs_item: true, enabled: false })])
    const label = screen.getByText('Cummins QSB 6.7 boost pressure running high')
    expect(label.className).toContain('truncate')
    for (const text of ['Choose its item', 'Disabled']) {
      const mark = screen.getByText(text)
      expect(label.contains(mark)).toBe(false)
      expect(mark.closest('.truncate')).toBeNull()
    }
  })

  it('keeps the derived mark outside the truncated label too', () => {
    holdersMock.value = { vessel: { id: 'vessel', name: 'Vessel' }, items: [], roles: [] }
    renderDrawer([rule({ label: 'A very long derived gauge zone alarm label', derived: true, id: 'gauge-zone:1' })])
    const mark = screen.getByText('From a gauge zone')
    expect(mark.closest('.truncate')).toBeNull()
  })
})

describe('what a rule watches', () => {
  const tank = { id: 'tank-1', name: 'Fuel starboard', source_group: 'tank', source: 'tanks.fuel.2' }
  const bare = { id: 'tank-2', name: 'Spare tank', source_group: 'tank' }

  it('lists the vessel, the equipment and the roles to watch', () => {
    holdersMock.value = {
      vessel: { id: 'vessel', name: 'Vessel' },
      items: [tank],
      roles: [{ role: 'house_bank', label: 'House bank', source_group: 'battery', item_id: 'b1', item_name: 'Lithium bank' }],
    }
    renderDrawer([])
    fireEvent.click(screen.getByRole('button', { name: /add rule/i }))
    const watches = screen.getByLabelText('Watches')
    expect(within(watches).getByRole('option', { name: 'Fuel starboard' })).toBeInTheDocument()
    expect(within(watches).getByRole('option', { name: 'House bank (Lithium bank)' })).toBeInTheDocument()
    expect(within(watches).getByRole('option', { name: /^Vessel/ })).toBeInTheDocument()
  })

  it('saves an item rule with the item, its group and a reading, and no path', async () => {
    holdersMock.value = { vessel: { id: 'vessel', name: 'Vessel' }, items: [tank], roles: [] }
    const createRule = vi.fn().mockResolvedValue(undefined)
    renderDrawer([], [], createRule)
    fireEvent.click(screen.getByRole('button', { name: /add rule/i }))
    fireEvent.change(screen.getByLabelText('Label'), { target: { value: 'Fuel low' } })
    fireEvent.change(screen.getByLabelText('Watches'), { target: { value: 'item:tank-1:tank' } })
    fireEvent.change(screen.getByLabelText('Reading'), { target: { value: 'currentLevel' } })
    fireEvent.click(screen.getByRole('button', { name: /create rule/i }))
    await vi.waitFor(() => expect(createRule).toHaveBeenCalled())
    const draft = createRule.mock.calls[0][0]
    expect(draft).toMatchObject({ item_id: 'tank-1', source_group: 'tank', reading: 'currentLevel' })
    expect(draft).not.toHaveProperty('path')
    expect(draft).not.toHaveProperty('path_role')
  })

  it('lists an item that holds two sources once per source, and the rule carries the group chosen', async () => {
    holdersMock.value = {
      vessel: { id: 'vessel', name: 'Vessel' },
      items: [
        { id: 'gen-1', name: 'Genset', source_group: 'generator', source: 'electrical.generator.0' },
        { id: 'gen-1', name: 'Genset', source_group: 'ac', source: 'electrical.ac.0', group_label: 'AC meter' },
      ],
      roles: [],
    }
    const createRule = vi.fn().mockResolvedValue(undefined)
    renderDrawer([], [], createRule)
    fireEvent.click(screen.getByRole('button', { name: /add rule/i }))
    const watches = screen.getByLabelText('Watches')
    expect(within(watches).getByRole('option', { name: 'Genset' })).toBeInTheDocument()
    expect(within(watches).getByRole('option', { name: 'Genset · AC meter' })).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Label'), { target: { value: 'Genset load' } })
    fireEvent.change(watches, { target: { value: 'item:gen-1:ac' } })
    fireEvent.change(screen.getByLabelText('Reading'), { target: { value: 'phase.A.realPower' } })
    fireEvent.click(screen.getByRole('button', { name: /create rule/i }))
    await vi.waitFor(() => expect(createRule).toHaveBeenCalled())
    expect(createRule.mock.calls[0][0]).toMatchObject({ item_id: 'gen-1', source_group: 'ac', reading: 'phase.A.realPower' })
  })

  it('saves a role rule with the role and no item', async () => {
    holdersMock.value = {
      vessel: { id: 'vessel', name: 'Vessel' }, items: [],
      roles: [{ role: 'house_bank', label: 'House bank', source_group: 'battery', item_id: 'b1', item_name: 'Lithium bank' }],
    }
    const createRule = vi.fn().mockResolvedValue(undefined)
    renderDrawer([], [], createRule)
    fireEvent.click(screen.getByRole('button', { name: /add rule/i }))
    fireEvent.change(screen.getByLabelText('Label'), { target: { value: 'House low' } })
    fireEvent.change(screen.getByLabelText('Watches'), { target: { value: 'role:house_bank' } })
    fireEvent.change(screen.getByLabelText('Reading'), { target: { value: 'capacity.stateOfCharge' } })
    fireEvent.click(screen.getByRole('button', { name: /create rule/i }))
    await vi.waitFor(() => expect(createRule).toHaveBeenCalled())
    const draft = createRule.mock.calls[0][0]
    expect(draft).toMatchObject({ role: 'house_bank', reading: 'capacity.stateOfCharge' })
    expect(draft.item_id).toBeUndefined()
  })

  it('says a role rule watches nothing when no item is chosen for the role', () => {
    holdersMock.value = {
      vessel: { id: 'vessel', name: 'Vessel' }, items: [],
      roles: [{ role: 'house_bank', label: 'House bank', source_group: 'battery' }],
    }
    renderDrawer([rule({ path: '', item_id: undefined, role: 'house_bank', reading: 'capacity.stateOfCharge', label: 'House low' })])
    fireEvent.click(screen.getByRole('button', { name: /edit house low/i }))
    expect(screen.getByRole('status')).toHaveTextContent(/house bank is not chosen, so this alarm watches nothing/i)
  })

  it('says an item rule watches nothing when the item has no source', () => {
    holdersMock.value = { vessel: { id: 'vessel', name: 'Vessel' }, items: [bare], roles: [] }
    renderDrawer([rule({ path: '', item_id: 'tank-2', source_group: 'tank', reading: 'currentLevel', label: 'Spare low' })])
    fireEvent.click(screen.getByRole('button', { name: /edit spare low/i }))
    expect(screen.getByRole('status')).toHaveTextContent(/has no signalk source, so this alarm watches nothing/i)
  })

  it('shows the item a rule watches even when it has no source and so is not in the list', () => {
    holdersMock.value = { vessel: { id: 'vessel', name: 'Vessel' }, items: [tank], roles: [] }
    renderDrawer([rule({ path: '', item_id: 'tank-2', item_name: 'Spare tank', source_group: 'tank', reading: 'currentLevel', label: 'Spare low' })])
    fireEvent.click(screen.getByRole('button', { name: /edit spare low/i }))
    const watches = screen.getByLabelText('Watches') as HTMLSelectElement
    expect(watches.value).toBe('item:tank-2:tank')
    expect(within(watches).getByRole('option', { name: 'Spare tank' })).toBeInTheDocument()
    expect(watches.selectedOptions[0]).toHaveTextContent('Spare tank')
  })

  it('keeps a rule on an AC meter the item has lost, and says why it watches nothing', () => {
    holdersMock.value = {
      vessel: { id: 'vessel', name: 'Vessel' },
      items: [{ id: 'gen-1', name: 'Genset', source_group: 'generator', source: 'electrical.generator.0' }],
      roles: [],
    }
    renderDrawer([rule({ path: '', item_id: 'gen-1', item_name: 'Genset', source_group: 'ac', reading: 'phase.A.realPower', label: 'Genset load' })])
    fireEvent.click(screen.getByRole('button', { name: /edit genset load/i }))

    const watches = screen.getByLabelText('Watches') as HTMLSelectElement
    expect(watches.value).toBe('item:gen-1:ac')
    expect(watches.selectedOptions[0]).toHaveTextContent('Genset')
    expect(screen.getByRole('status')).toHaveTextContent('Genset no longer has an AC meter, so this alarm watches nothing.')
    expect(screen.getByRole('status')).not.toHaveTextContent(/no signalk source/i)
  })

  it('names a lost temperature sensor in the words of its group', () => {
    holdersMock.value = {
      vessel: { id: 'vessel', name: 'Vessel' },
      items: [{ id: 'heater-1', name: 'Heater', source_group: 'switch', source: 'electrical.switches.gx.relay2' }],
      roles: [],
    }
    renderDrawer([rule({ path: '', item_id: 'heater-1', item_name: 'Heater', source_group: 'temperature', reading: 'temperature', label: 'Heater hot' })])
    fireEvent.click(screen.getByRole('button', { name: /edit heater hot/i }))

    expect(screen.getByRole('status')).toHaveTextContent('Heater no longer has a temperature sensor, so this alarm watches nothing.')
  })

  it('says nothing when the rule reads a path', () => {
    holdersMock.value = { vessel: { id: 'vessel', name: 'Vessel' }, items: [tank], roles: [] }
    renderDrawer([rule({ path: 'tanks.fuel.2.currentLevel', item_id: 'tank-1', source_group: 'tank', reading: 'currentLevel', label: 'Fuel low' })])
    fireEvent.click(screen.getByRole('button', { name: /edit fuel low/i }))
    expect(screen.queryByRole('status')).toBeNull()
  })

  it('tells two items with the same name apart by their source, and leaves a unique name alone', () => {
    const port = { id: 'e1', name: 'Cummins QSB 6.7', source_group: 'engine', source: 'propulsion.port' }
    const starboard = { id: 'e2', name: 'Cummins QSB 6.7', source_group: 'engine', source: 'propulsion.starboard' }
    holdersMock.value = {
      vessel: { id: 'vessel', name: 'Vessel' },
      items: [port, starboard, tank],
      roles: [{ role: 'port_engine', label: 'Port engine', source_group: 'engine', item_id: 'e1', item_name: 'Cummins QSB 6.7' }],
    }
    renderDrawer([])
    fireEvent.click(screen.getByRole('button', { name: /add rule/i }))
    const watches = screen.getByLabelText('Watches')
    expect(within(watches).getByRole('option', { name: 'Cummins QSB 6.7 (propulsion.port)' })).toBeInTheDocument()
    expect(within(watches).getByRole('option', { name: 'Cummins QSB 6.7 (propulsion.starboard)' })).toBeInTheDocument()
    expect(within(watches).getByRole('option', { name: 'Fuel starboard' })).toBeInTheDocument()
    expect(within(watches).getByRole('option', { name: 'Port engine (Cummins QSB 6.7 (propulsion.port))' })).toBeInTheDocument()
  })

  it('marks a rule stored before alarms followed equipment, and asks for its item', () => {
    holdersMock.value = { vessel: { id: 'vessel', name: 'Vessel' }, items: [tank], roles: [] }
    renderDrawer([rule({ path: 'tanks.fuel.2.currentLevel', reading: 'tanks.fuel.2.currentLevel', label: 'Fuel low', needs_item: true })])
    expect(screen.getByText('Choose its item')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /edit fuel low/i }))
    expect(screen.getByRole('status')).toHaveTextContent(/choose the item it watches/i)
  })
})
