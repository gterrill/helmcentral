import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { SecurityPinDialog } from '@/components/security-pin-dialog'
import { SecurityAlarmSettingsProvider, useSecurityAlarmSettingsFormContext } from '@/components/settings/security-alarm-context'
import { SecurityAlarmSection } from '@/components/settings/sections/security-alarm-section'

const view = {
  address: '192.0.2.5', username: 'cam', pin_set: true, password_set: true,
  cameras: [{ channel: 2, name: 'Swim platform', aboard: true, last_seen: '2026-08-13T16:14:00Z' }],
}
let saved: Record<string, unknown>
const puts: { url: string; body: Record<string, unknown> }[] = []
type Refusal = { status: number; body: unknown } | null
let refuse: (body: Record<string, unknown>) => Refusal | Promise<Refusal>

beforeEach(() => {
  saved = structuredClone(view)
  puts.length = 0
  refuse = () => null
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    if (init?.method === 'PUT') {
      const body = JSON.parse(String(init.body)) as Record<string, unknown>
      puts.push({ url: String(url), body })
      const no = await refuse(body)
      if (no) return new Response(JSON.stringify(no.body), { status: no.status })
      if (String(url).endsWith('/settings')) saved = { ...saved, address: body.address, username: body.username, cameras: body.cameras }
      else saved = { ...saved, pin_set: true }
    }
    return new Response(JSON.stringify(saved), { status: 200 })
  }))
})

function Page() {
  const { dirty, save, reset } = useSecurityAlarmSettingsFormContext()
  return (
    <>
      <SecurityAlarmSection />
      <button type="button" disabled={!dirty} onClick={() => void save().catch(() => undefined)}>Save page</button>
      <button type="button" onClick={reset}>Discard page</button>
      <SecurityPinDialog />
    </>
  )
}

async function open() {
  render(<SecurityAlarmSettingsProvider><Page /></SecurityAlarmSettingsProvider>)
  await screen.findByLabelText('Recorder address')
}

describe('Settings, Security alarm', () => {
  it('shows what is saved, and never a password', async () => {
    await open()
    expect(screen.getByLabelText('Recorder address')).toHaveValue('192.0.2.5')
    expect(screen.getByLabelText('Password')).toHaveValue('')
    expect(screen.getByLabelText('Camera name')).toHaveValue('Swim platform')
    expect(screen.getByText(/Last saw someone/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Save page' })).toBeDisabled()
  })

  it('adds a camera and saves it with the PIN', async () => {
    refuse = (body) => body.pin === '246810' ? null : { status: 403, body: { error: 'Enter the security PIN.', needs_pin: true } }
    await open()
    fireEvent.click(screen.getByRole('button', { name: 'Add camera' }))
    fireEvent.change(screen.getAllByLabelText('Channel')[1], { target: { value: '4' } })
    fireEvent.change(screen.getAllByLabelText('Camera name')[1], { target: { value: 'Side deck' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save page' }))
    fireEvent.change(await screen.findByLabelText('Security PIN'), { target: { value: '246810' } })
    fireEvent.click(screen.getByRole('button', { name: 'OK' }))
    await waitFor(() => expect(screen.getByRole('button', { name: 'Save page' })).toBeDisabled())
    expect(puts.at(-1)?.body).toEqual({
      address: '192.0.2.5', username: 'cam', password: '', pin: '246810',
      cameras: [{ channel: 2, name: 'Swim platform', aboard: true }, { channel: 4, name: 'Side deck', aboard: false }],
    })
  })

  it('says whether a password is saved from the server\'s word, not from the address', async () => {
    saved = { ...saved, password_set: false }
    await open()
    expect(screen.getByLabelText('Password')).toHaveAttribute('placeholder', '')
  })

  it('shows in full why a save was refused, until the next edit', async () => {
    refuse = () => ({ status: 400, body: { error: 'Enter the recorder password again.' } })
    await open()
    fireEvent.change(screen.getByLabelText('User name'), { target: { value: 'other' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save page' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Enter the recorder password again.')
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'x' } })
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('keeps what is typed while a save is on its way', async () => {
    let answer = () => {}
    refuse = () => new Promise((resolve) => { answer = () => resolve(null) })
    await open()
    fireEvent.change(screen.getByLabelText('Camera name'), { target: { value: 'Stern' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save page' }))
    await waitFor(() => expect(puts).toHaveLength(1))
    fireEvent.click(screen.getByRole('checkbox', { name: /Watch in Aboard too/ }))
    answer()
    await waitFor(() => expect(saved.cameras).toEqual([{ channel: 2, name: 'Stern', aboard: true }]))
    await waitFor(() => expect(screen.getByRole('checkbox', { name: /Watch in Aboard too/ })).not.toBeChecked())
    await new Promise((resolve) => setTimeout(resolve, 50))
    expect(screen.getByRole('checkbox', { name: /Watch in Aboard too/ })).not.toBeChecked()
    expect(screen.getByRole('button', { name: 'Save page' })).toBeEnabled()
  })

  it('puts everything back on Discard', async () => {
    await open()
    fireEvent.click(screen.getByRole('button', { name: 'Remove Swim platform' }))
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'x' } })
    fireEvent.click(screen.getByRole('button', { name: 'Discard page' }))
    expect(screen.getByLabelText('Camera name')).toHaveValue('Swim platform')
    expect(screen.getByLabelText('Password')).toHaveValue('')
    expect(screen.getByRole('button', { name: 'Save page' })).toBeDisabled()
  })

  it('sets the first PIN, typed twice', async () => {
    saved = { ...saved, pin_set: false }
    await open()
    fireEvent.click(screen.getByRole('button', { name: 'Set PIN' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).queryByLabelText('Current PIN')).toBeNull()
    fireEvent.change(within(dialog).getByLabelText('New PIN'), { target: { value: '246810' } })
    fireEvent.change(within(dialog).getByLabelText('New PIN again'), { target: { value: '246811' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save PIN' }))
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('not the same')
    expect(puts).toHaveLength(0)
    fireEvent.change(within(dialog).getByLabelText('New PIN again'), { target: { value: '246810' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save PIN' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(puts).toEqual([{ url: expect.stringContaining('/api/security/pin'), body: { pin: '', new_pin: '246810' } }])
    expect(await screen.findByRole('button', { name: 'Change PIN' })).toBeInTheDocument()
  })
})
