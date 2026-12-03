/**
 * The Toaster unmounts while the login screen is up. A toast left over from
 * before, its Undo included, must not come back when the shell returns: it
 * could be acted on an hour later, by someone else. Runs against real sonner.
 */
import { act, render, screen } from '@testing-library/react'
import { toast } from 'sonner'
import { describe, expect, it } from 'vitest'

import { Toaster } from '@/components/ui/sonner'

describe('Toaster remount', () => {
  it('does not bring back a toast that was showing when the last Toaster went away', async () => {
    const first = render(<Toaster />)
    act(() => { toast('Anchor moved', { duration: 10_000 }) })
    expect(await screen.findByText('Anchor moved')).toBeInTheDocument()
    first.unmount()

    render(<Toaster />)
    act(() => { toast('Fresh message') })
    expect(await screen.findByText('Fresh message')).toBeInTheDocument()
    expect(screen.queryByText('Anchor moved')).not.toBeInTheDocument()
  })

  it('does not show a toast raised while no Toaster was mounted', async () => {
    toast('Raised at the login screen')

    render(<Toaster />)
    act(() => { toast('Fresh message') })
    expect(await screen.findByText('Fresh message')).toBeInTheDocument()
    expect(screen.queryByText('Raised at the login screen')).not.toBeInTheDocument()
  })
})
