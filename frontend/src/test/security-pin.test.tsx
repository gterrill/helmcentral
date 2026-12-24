import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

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
