import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { AlarmTransportsProvider, useAlarmTransportsFormContext } from '@/components/settings/alarm-transports-context'
import { resetQueryStore } from '@/lib/api-query'
import { PinCancelledError, usePinAsk } from '@/lib/security-pin'

// A save that fails before anything is written must leave the draft alone.

const HELD = {
  ntfy: { enabled: true, server: 'https://old.example', topic: 'alarms' }, smtp: { enabled: false, host: '', port: 587, username: '', from: '', to: [] },
  webhook: { enabled: false, url: '' }, signalk: { enabled: false }, webpush: { enabled: false },
  watchdog: { stream_silence_seconds: 0, heartbeat_minutes: 0 }, link_address: '',
}

function Probe({ onSave }: { onSave: (outcome: Promise<unknown>) => void }) {
  const { draft, secrets, setSection, setSecret, save } = useAlarmTransportsFormContext()
  return (
    <div>
      <output data-testid="server">{draft.ntfy.server}</output>
      <output data-testid="token">{secrets.NTFY_TOKEN ?? ''}</output>
      <button type="button" onClick={() => setSection('ntfy', { server: 'https://new.example' })}>set-server</button>
      <button type="button" onClick={() => setSecret('NTFY_TOKEN', 'tk_new')}>set-token</button>
      <button type="button" onClick={() => onSave(save().catch((err) => err))}>save</button>
    </div>
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
  resetQueryStore()
})

function PinPrompt() {
  const pin = usePinAsk()
  return pin ? <button type="button" onClick={() => pin.cancel()}>cancel-pin</button> : null
}

describe('a save that fails before anything is written', () => {
  it('keeps the typed server and token in the draft', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const ok = (data: unknown) => ({ ok: true, status: 200, json: async () => data })
      if (init?.method === 'POST') {
        return { ok: false, status: 403, json: async () => ({ error: 'Enter the security PIN.', needs_pin: true }) }
      }
      if (String(url).endsWith('/api/alarm-transports')) return ok(structuredClone(HELD))
      if (String(url).includes('/api/settings/secrets')) return ok({ NTFY_TOKEN: true })
      return { ok: false, status: 404, json: async () => ({}) }
    }))
    let outcome: Promise<unknown> = Promise.resolve()
    render(<AlarmTransportsProvider><Probe onSave={(p) => { outcome = p }} /><PinPrompt /></AlarmTransportsProvider>)
    await waitFor(() => expect(screen.getByTestId('server')).toHaveTextContent('https://old.example'))

    fireEvent.click(screen.getByText('set-server'))
    fireEvent.click(screen.getByText('set-token'))
    fireEvent.click(screen.getByText('save'))
    fireEvent.click(await screen.findByText('cancel-pin'))
    expect(await outcome).toBeInstanceOf(PinCancelledError)

    // Let the refetch behind the failed save settle.
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 50)) })
    expect(screen.getByTestId('server')).toHaveTextContent('https://new.example')
    expect(screen.getByTestId('token')).toHaveTextContent('tk_new')
  })
})
