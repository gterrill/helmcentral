import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { SecurityPinDialog } from '@/components/security-pin-dialog'
import { ApiError } from '@/lib/api-query'
import { PIN_NOT_ENTERED, withSecurityPin } from '@/lib/security-pin'

const needsPin = (message: string, status = 403) => new ApiError(message, status, undefined, { error: message, needs_pin: true })

/** A server that wants 246810. */
function guarded() {
  return vi.fn(async (pin?: string) => {
    if (pin === undefined) throw needsPin('Enter the security PIN.')
    if (pin !== '246810') throw needsPin('That PIN is wrong.')
    return 'done'
  })
}

async function enter(pin: string) {
  fireEvent.change(await screen.findByLabelText('Security PIN'), { target: { value: pin } })
  fireEvent.click(screen.getByRole('button', { name: 'OK' }))
}

describe('withSecurityPin', () => {
  it('asks nothing when the server wants no PIN', async () => {
    render(<SecurityPinDialog />)
    await expect(withSecurityPin(async () => 'done')).resolves.toBe('done')
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('asks, says when it is wrong, and carries on when it is right', async () => {
    render(<SecurityPinDialog />)
    const run = guarded()
    const result = withSecurityPin(run)
    await enter('111111')
    expect(await screen.findByRole('alert')).toHaveTextContent('That PIN is wrong.')
    expect(screen.getByLabelText('Security PIN')).toHaveValue('')
    await enter('246810')
    await expect(result).resolves.toBe('done')
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  it('stops when cancelled, without trying again', async () => {
    render(<SecurityPinDialog />)
    const run = guarded()
    const result = withSecurityPin(run)
    const outcome = expect(result).rejects.toThrow(PIN_NOT_ENTERED)
    fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }))
    await outcome
    expect(run).toHaveBeenCalledTimes(1)
  })

  it('asks once for requests made together, and again for a later one', async () => {
    render(<SecurityPinDialog />)
    const both = Promise.all([withSecurityPin(guarded()), withSecurityPin(guarded())])
    await enter('246810')
    await expect(both).resolves.toEqual(['done', 'done'])
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    const later = withSecurityPin(guarded())
    await enter('246810')
    await expect(later).resolves.toBe('done')
  })

  it('passes on a refusal that is not about the PIN', async () => {
    render(<SecurityPinDialog />)
    const result = withSecurityPin(async (pin?: string) => {
      if (pin === undefined) throw needsPin('Enter the security PIN.')
      throw new ApiError('Already acknowledged.', 409)
    })
    const outcome = expect(result).rejects.toThrow('Already acknowledged.')
    await enter('246810')
    await outcome
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })
})

const box = () => screen.getByLabelText('Security PIN')
const key = (name: string) => screen.getByRole('button', { name })
const tap = (...names: string[]) => names.forEach((name) => fireEvent.click(key(name)))
const KEYS = ['1', '2', '3', '4', '5', '6', '7', '8', '9', 'Clear PIN', '0', 'Delete last digit']

describe('the PIN keypad', () => {
  it('fills the PIN from taps, and OK submits it', async () => {
    render(<SecurityPinDialog />)
    const run = guarded()
    const result = withSecurityPin(run)
    await screen.findByRole('dialog')
    tap('2', '4', '6', '8', '1', '0')
    expect(box()).toHaveValue('246810')
    expect(box()).toHaveAttribute('type', 'password')
    tap('OK')
    await expect(result).resolves.toBe('done')
  })

  it('takes back the last digit, or all of them', async () => {
    render(<SecurityPinDialog />)
    const outcome = expect(withSecurityPin(guarded())).rejects.toThrow(PIN_NOT_ENTERED)
    await screen.findByRole('dialog')
    tap('3', '5', '7', '9', 'Delete last digit')
    expect(box()).toHaveValue('357')
    tap('Clear PIN')
    expect(box()).toHaveValue('')
    tap('Cancel')
    await outcome
  })

  it('has its keys off while a PIN is being checked', async () => {
    render(<SecurityPinDialog />)
    let answer: (value: string) => void = () => {}
    const result = withSecurityPin((pin?: string) => (pin === undefined
      ? Promise.reject(needsPin('Enter the security PIN.'))
      : new Promise<string>((resolve) => { answer = resolve })))
    await enter('246810')
    for (const name of KEYS) expect(key(name)).toBeDisabled()
    answer('done')
    await expect(result).resolves.toBe('done')
  })
})

const flush = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms))

describe('a PIN prompt left alone', () => {
  afterEach(() => { vi.useRealTimers() })

  /** Asks under fake timers and records how it ended. */
  async function ask(run: (pin?: string) => Promise<string> = guarded()) {
    vi.useFakeTimers()
    const ended = vi.fn()
    withSecurityPin(run).then(ended, (err: Error) => ended(err.message))
    await flush()
    return ended
  }

  it('cancels itself after the idle time, as Cancel does', async () => {
    render(<SecurityPinDialog idleCancelMs={30_000} />)
    const ended = await ask()
    await flush(29_999)
    expect(ended).not.toHaveBeenCalled()
    await flush(1)
    expect(ended).toHaveBeenCalledWith(PIN_NOT_ENTERED)
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it.each([
    ['a tapped key', () => tap('1')],
    ['a tap that changes nothing', () => fireEvent.pointerDown(key('Clear PIN'))],
    ['a keypress', () => fireEvent.keyDown(box(), { key: 'Shift' })],
    ['a typed character', () => fireEvent.change(box(), { target: { value: '1' } })],
  ])('starts the wait again on %s', async (_, touch) => {
    render(<SecurityPinDialog idleCancelMs={30_000} />)
    const ended = await ask()
    await flush(20_000)
    act(() => { touch() })
    await flush(29_999)
    expect(ended).not.toHaveBeenCalled()
    await flush(1)
    expect(ended).toHaveBeenCalledWith(PIN_NOT_ENTERED)
  })

  it('waits for a check in flight, then starts again when the PIN is refused', async () => {
    render(<SecurityPinDialog idleCancelMs={30_000} />)
    let refuse = () => {}
    const ended = await ask((pin?: string) => (pin === undefined
      ? Promise.reject(needsPin('Enter the security PIN.'))
      : new Promise<string>((_, reject) => { refuse = () => reject(needsPin('That PIN is wrong.')) })))
    tap('1', 'OK')
    await flush(120_000)
    expect(ended).not.toHaveBeenCalled()
    refuse()
    await flush(29_999)
    expect(screen.getByRole('alert')).toHaveTextContent('That PIN is wrong.')
    expect(ended).not.toHaveBeenCalled()
    await flush(1)
    expect(ended).toHaveBeenCalledWith(PIN_NOT_ENTERED)
  })

  it('stays open where no idle time is given', async () => {
    render(<SecurityPinDialog />)
    const ended = await ask()
    await flush(3_600_000)
    expect(ended).not.toHaveBeenCalled()
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    tap('Cancel')
    await flush()
  })
})

describe('where the PIN prompt puts the focus', () => {
  async function open(prompt: React.ReactElement) {
    render(prompt)
    const outcome = expect(withSecurityPin(guarded())).rejects.toThrow(PIN_NOT_ENTERED)
    const dialog = await screen.findByRole('dialog')
    return { dialog, done: async () => { tap('Cancel'); await outcome } }
  }

  it('is the box, ready for a keyboard', async () => {
    const { done } = await open(<SecurityPinDialog />)
    await waitFor(() => expect(box()).toHaveFocus())
    await done()
  })

  it('is the dialog where the box is not to have it, so no on-screen keyboard covers the keypad', async () => {
    const { dialog, done } = await open(<SecurityPinDialog focusBox={false} />)
    await waitFor(() => expect(dialog).toHaveFocus())
    expect(box()).not.toHaveFocus()
    await done()
  })
})
