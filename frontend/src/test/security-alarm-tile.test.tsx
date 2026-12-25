import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { AlarmsDrawer } from '@/components/alarms-drawer'
import { LiveSecurityAlarmTile, SecurityAlarmTile } from '@/components/security-alarm-tile'
import { DASHBOARD_WIDGET_DEFAULT_SIZE, DASHBOARD_WIDGET_IDS, DASHBOARD_WIDGET_LABELS } from '@/lib/dashboard-widgets'
import { WIDGET_CONSTRAINTS } from '@/components/dashboard-bento-grid'
import type { SecurityStatus } from '@/hooks/use-alarms'

let heard: SecurityStatus | null = null

vi.mock('@/hooks/use-alarms', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/use-alarms')>()),
  useSecurityStatus: () => heard,
}))
vi.mock('@/hooks/use-alarm-rules', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/use-alarm-rules')>()),
  useAlarmLog: () => ({ entries: [], refresh: vi.fn().mockResolvedValue(undefined) }),
}))

const status = (over: Partial<SecurityStatus> = {}): SecurityStatus => ({
  set_up: true, mode: 'off', effective: 'off', away_in_seconds: 0, recorder: 'ok', ntfy_on: true, ...over,
})

const WALL_LINE = 'Turn it off from a phone or laptop.'

beforeEach(() => { heard = null })

describe('the Security Alarm tile', () => {
  it.each([
    ['off', 'No camera raises an alarm.'],
    ['aboard', 'The Aboard cameras are watching.'],
    ['away', 'Every camera is watching.'],
  ] as const)('shows %s from the status', (mode, sentence) => {
    render(<SecurityAlarmTile status={status({ mode, effective: mode })} />)
    const pressed = screen.getAllByRole('button', { pressed: true }).map((b) => b.textContent)
    expect(pressed).toEqual([mode[0]!.toUpperCase() + mode.slice(1)])
    expect(screen.getAllByRole('button')).toHaveLength(3)
    expect(screen.getByRole('status')).toHaveTextContent(sentence)
  })

  it('reads the status from the alarms stream', () => {
    heard = status({ mode: 'aboard', effective: 'aboard' })
    render(<LiveSecurityAlarmTile />)
    expect(screen.getByRole('status')).toHaveTextContent('The Aboard cameras are watching.')
  })

  it('shows a neutral placeholder until the first event, not an error', () => {
    heard = null
    render(<LiveSecurityAlarmTile />)
    expect(screen.getByText('--')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Away' })).toBeNull()
  })

  it('disables the switch and says so when the session cannot write', () => {
    render(<SecurityAlarmTile status={status()} readOnly />)
    for (const name of ['Off', 'Aboard', 'Away']) expect(screen.getByRole('button', { name })).toBeDisabled()
    expect(screen.getByText("View only: this sign-in can't switch the alarm.")).toBeInTheDocument()
  })

  it('has no view-only line when it can write, or when there is no switch', () => {
    const { rerender } = render(<SecurityAlarmTile status={status()} />)
    expect(screen.queryByText(/View only/)).toBeNull()
    rerender(<SecurityAlarmTile status={status({ set_up: false })} readOnly />)
    expect(screen.queryByText(/View only/)).toBeNull()
    rerender(<SecurityAlarmTile status={null} readOnly />)
    expect(screen.queryByText(/View only/)).toBeNull()
  })

  it('says it is not set up, and links to Settings', () => {
    const onOpenSettings = vi.fn()
    render(<SecurityAlarmTile status={status({ set_up: false })} onOpenSettings={onOpenSettings} />)
    expect(screen.getByText("The security alarm isn't set up.")).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Away' })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Open Settings, Security alarm' }))
    expect(onOpenSettings).toHaveBeenCalled()
  })

  it('has no settings link where nobody can follow it', () => {
    render(<SecurityAlarmTile status={status({ set_up: false })} />)
    expect(screen.getByText("The security alarm isn't set up.")).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Settings/ })).toBeNull()
  })

  const disabled = () => ['Off', 'Aboard', 'Away'].filter((name) => (screen.getByRole('button', { name }) as HTMLButtonElement).disabled)

  it('on a wall in Away, cannot lower the alarm and says where to', () => {
    render(<SecurityAlarmTile status={status({ mode: 'away', effective: 'away' })} wall />)
    expect(disabled()).toEqual(['Off', 'Aboard'])
    expect(screen.getByText('Choose Aboard or Off from a phone or laptop.')).toBeInTheDocument()
  })

  it('on a wall in Aboard, can arm Away but not turn it off', () => {
    render(<SecurityAlarmTile status={status({ mode: 'aboard', effective: 'aboard' })} wall />)
    expect(disabled()).toEqual(['Off'])
    expect(screen.getByText(WALL_LINE)).toBeInTheDocument()
  })

  it('on a wall in Off, can arm either mode and has no line', () => {
    render(<SecurityAlarmTile status={status()} wall />)
    expect(disabled()).toEqual([])
    expect(screen.queryByText(/phone or laptop/)).toBeNull()
  })

  it('off the wall, nothing is disabled for want of a PIN box', () => {
    render(<SecurityAlarmTile status={status({ mode: 'away', effective: 'away' })} />)
    expect(disabled()).toEqual([])
    expect(screen.queryByText(/phone or laptop/)).toBeNull()
  })

  it('is a built-in widget with a floor it cannot shrink below', () => {
    expect(DASHBOARD_WIDGET_IDS).toContain('security-alarm')
    expect(DASHBOARD_WIDGET_LABELS['security-alarm']).toBe('Security Alarm')
    const floor = WIDGET_CONSTRAINTS['security-alarm']!
    expect(floor.minW).toBeGreaterThanOrEqual(4)
    expect(DASHBOARD_WIDGET_DEFAULT_SIZE['security-alarm'].h).toBeGreaterThanOrEqual(floor.minH ?? 0)
    expect(DASHBOARD_WIDGET_DEFAULT_SIZE['security-alarm'].w).toBeGreaterThanOrEqual(floor.minW ?? 0)
  })
})

describe('the Alarms drawer', () => {
  it('no longer carries the security switch', () => {
    render(
      <AlarmsDrawer
        alarms={[]}
        onAcknowledge={vi.fn()}
        onSilence={vi.fn()}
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
    expect(screen.queryByRole('button', { name: 'Away' })).toBeNull()
    expect(screen.queryByText('Security Alarm')).toBeNull()
  })
})
