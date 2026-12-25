import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { AlarmBanner } from '@/components/alarm-banner'
import { SecurityAlarmTile } from '@/components/security-alarm-tile'
import { SecurityPinDialog } from '@/components/security-pin-dialog'
import { acknowledgeAlarm, type ActiveAlarm, type SecurityStatus } from '@/hooks/use-alarms'

const status = (over: Partial<SecurityStatus> = {}): SecurityStatus => ({
  set_up: true, mode: 'off', effective: 'off', away_in_seconds: 0, recorder: 'ok', ntfy_on: true, ...over,
})

const person: ActiveAlarm = {
  rule_id: 'helmcentral:security:camera:2', label: 'Person Detected', path: 'notifications.helmcentral.security.camera2',
  phase: 'active', state: 'alarm', value: 0, message: 'Swim platform at 2.14 AM.', silenced: false, can_silence: false, can_acknowledge: true,
}
const bilge: ActiveAlarm = { ...person, rule_id: 'bilge', label: 'Bilge High', path: 'bilge' }

const calls: { url: string; method: string; body: Record<string, unknown> }[] = []
let answer: (url: string, body: Record<string, unknown>) => { status: number; body: unknown }

beforeEach(() => {
  calls.length = 0
  answer = () => ({ status: 200, body: status() })
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const body = init?.body ? JSON.parse(String(init.body)) as Record<string, unknown> : {}
    calls.push({ url: String(url), method: init?.method ?? 'GET', body })
    const a = answer(String(url), body)
    return new Response(JSON.stringify(a.body), { status: a.status })
  }))
})

const chosen = () => screen.getAllByRole('button', { pressed: true }).map((b) => b.textContent)

describe('SecurityAlarmTile', () => {
  it('turns on without a PIN and shows the new mode at once', async () => {
    answer = () => ({ status: 200, body: status({ mode: 'away', effective: 'off', away_in_seconds: 60 }) })
    render(<SecurityAlarmTile status={status()} />)
    expect(chosen()).toEqual(['Off'])
    fireEvent.click(screen.getByRole('button', { name: 'Away' }))
    await waitFor(() => expect(chosen()).toEqual(['Away']))
    expect(calls).toEqual([expect.objectContaining({ url: expect.stringContaining('/api/security/mode'), method: 'PUT', body: { mode: 'away' } })])
    expect(screen.getByRole('status')).toHaveTextContent('Away starts in 60 seconds.')
  })

  it('asks for the PIN to turn it off', async () => {
    answer = (_url, body) => body.pin === '246810'
      ? { status: 200, body: status() }
      : { status: 403, body: { error: 'Enter the security PIN.', needs_pin: true } }
    render(<><SecurityAlarmTile status={status({ mode: 'away', effective: 'away' })} /><SecurityPinDialog /></>)
    fireEvent.click(screen.getByRole('button', { name: 'Off' }))
    fireEvent.change(await screen.findByLabelText('Security PIN'), { target: { value: '246810' } })
    fireEvent.click(screen.getByRole('button', { name: 'OK' }))
    await waitFor(() => expect(chosen()).toEqual(['Off']))
  })

  it('stays as it is when the PIN is not entered', async () => {
    answer = () => ({ status: 403, body: { error: 'Enter the security PIN.', needs_pin: true } })
    render(<><SecurityAlarmTile status={status({ mode: 'away', effective: 'away' })} /><SecurityPinDialog /></>)
    fireEvent.click(screen.getByRole('button', { name: 'Off' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(chosen()).toEqual(['Away'])
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('says why it would not turn on', async () => {
    answer = () => ({ status: 409, body: { error: 'The camera recorder is not answering, so the alarm was not turned on.' } })
    render(<SecurityAlarmTile status={status({ recorder: 'lost' })} />)
    fireEvent.click(screen.getByRole('button', { name: 'Away' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('not answering')
    expect(chosen()).toEqual(['Off'])
  })

  it('says what is still watching while Away waits, and follows the server', () => {
    const { rerender } = render(<SecurityAlarmTile status={status({ mode: 'away', effective: 'aboard', away_in_seconds: 12 })} />)
    expect(screen.getByRole('status')).toHaveTextContent('Away starts in 12 seconds. The Aboard cameras are watching until then.')
    rerender(<SecurityAlarmTile status={status({ mode: 'off' })} />)
    expect(chosen()).toEqual(['Off'])
  })

  it('warns when nobody would be told', () => {
    const { rerender } = render(<SecurityAlarmTile status={status({ mode: 'away', effective: 'away', ntfy_on: false })} />)
    expect(screen.getByText(/ntfy is off/)).toBeInTheDocument()
    rerender(<SecurityAlarmTile status={status({ mode: 'away', effective: 'away', recorder: 'refused' })} />)
    expect(screen.getByText(/refused its login/)).toBeInTheDocument()
  })
})

describe('acknowledging a security alarm', () => {
  it('asks for the PIN and sends it in the body', async () => {
    answer = (_url, body) => body.pin === '246810'
      ? { status: 200, body: {} }
      : { status: 403, body: { error: 'Enter the security PIN.', needs_pin: true } }
    render(<SecurityPinDialog />)
    let done!: Promise<void>
    act(() => { done = acknowledgeAlarm(person.rule_id) })
    fireEvent.change(await screen.findByLabelText('Security PIN'), { target: { value: '246810' } })
    fireEvent.click(screen.getByRole('button', { name: 'OK' }))
    await done
    expect(calls.at(-1)?.body).toEqual({ pin: '246810' })
    expect(calls.every((c) => !c.url.includes('246810'))).toBe(true)
  })

  it('is left out when the banner acknowledges the others', async () => {
    const onAcknowledge = vi.fn().mockResolvedValue(undefined)
    render(<AlarmBanner alarms={[person, bilge]} onOpen={vi.fn()} onAcknowledge={onAcknowledge} forecastWarnings={null} />)
    fireEvent.click(within(screen.getByRole('alert')).getByRole('button', { name: 'Acknowledge others' }))
    await waitFor(() => expect(onAcknowledge).toHaveBeenCalledTimes(1))
    expect(onAcknowledge).toHaveBeenCalledWith('bilge')
  })

  it('can be done from the banner when it is the only one', async () => {
    const onAcknowledge = vi.fn().mockResolvedValue(undefined)
    render(<AlarmBanner alarms={[person]} onOpen={vi.fn()} onAcknowledge={onAcknowledge} forecastWarnings={null} />)
    fireEvent.click(screen.getByRole('button', { name: 'Acknowledge' }))
    await waitFor(() => expect(onAcknowledge).toHaveBeenCalledWith(person.rule_id))
  })
})

describe('a mode change the boat never answers', () => {
  const NO_ANSWER = "The boat didn't answer in time. Check the mode before you try again."

  beforeEach(() => {
    vi.useFakeTimers()
    // AbortSignal.timeout keeps its own clock, so drive it from the fake one.
    vi.spyOn(AbortSignal, 'timeout').mockImplementation((ms) => {
      const controller = new AbortController()
      setTimeout(() => controller.abort(new DOMException('signal timed out', 'TimeoutError')), ms)
      return controller.signal
    })
    // Asks for the PIN, then goes quiet: only the signal ends the request.
    vi.stubGlobal('fetch', vi.fn((_url: string, init?: RequestInit) => {
      const body = JSON.parse(String(init?.body)) as { pin?: string }
      if (body.pin === undefined) {
        return Promise.resolve(new Response(JSON.stringify({ error: 'Enter the security PIN.', needs_pin: true }), { status: 403 }))
      }
      return new Promise<Response>((_, reject) => { init?.signal?.addEventListener('abort', () => reject(init.signal?.reason)) })
    }))
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  const flush = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms))

  it('gives up after 15 seconds, closes the prompt and hands the buttons back', async () => {
    render(<><SecurityAlarmTile status={status({ mode: 'away', effective: 'away' })} /><SecurityPinDialog idleCancelMs={30_000} /></>)
    fireEvent.click(screen.getByRole('button', { name: 'Off' }))
    await flush()
    fireEvent.change(screen.getByLabelText('Security PIN'), { target: { value: '246810' } })
    fireEvent.click(screen.getByRole('button', { name: 'OK' }))
    await flush(14_999)
    expect(screen.getByRole('button', { name: 'Checking…' })).toBeDisabled()
    await flush(1)
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.getByRole('alert')).toHaveTextContent(NO_ANSWER)
    expect(chosen()).toEqual(['Away'])
    for (const name of ['Off', 'Aboard', 'Away']) expect(screen.getByRole('button', { name })).toBeEnabled()
  })
})
