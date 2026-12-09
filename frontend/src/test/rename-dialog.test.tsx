import { describe, expect, it } from 'vitest'
import { act, fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'

import { RenameDialog } from '@/components/patterns/rename-dialog'

// The shared Rename dialog: one field, Save, Cancel. While a save is in flight
// the dialog cannot be cancelled, and an answer that arrives after it closed
// (or was reopened for another thing) belongs to nobody.

function deferred() {
  let resolve!: () => void
  let reject!: (err: Error) => void
  const promise = new Promise<void>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}

function Harness({ onSubmit }: { onSubmit: (target: string, value: string) => Promise<void> }) {
  const [target, setTarget] = useState<string | null>('Genset')
  return (
    <>
      <button type="button" onClick={() => setTarget('Bilge pump')}>Open Bilge pump</button>
      <button type="button" onClick={() => setTarget('Genset')}>Open Genset</button>
      <button type="button" onClick={() => setTarget(null)}>Close from outside</button>
      <RenameDialog
        open={target !== null}
        label="Title"
        initialValue={target ?? ''}
        onSubmit={(value) => onSubmit(target ?? '', value)}
        onClose={() => setTarget(null)}
      />
    </>
  )
}

const typeAndSave = (value: string) => {
  fireEvent.change(screen.getByLabelText('Title'), { target: { value } })
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
}

describe('RenameDialog', () => {
  it('disables Cancel while the save is in flight, and closing from Escape does nothing', async () => {
    const pending = deferred()
    render(<Harness onSubmit={() => pending.promise} />)
    typeAndSave('Genset 2')

    expect(screen.getByRole('button', { name: 'Cancel' })).toBeDisabled()
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    expect(screen.getByRole('dialog')).toBeInTheDocument()

    await act(async () => { pending.resolve(); await pending.promise })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('Cancel works again after a failed save', async () => {
    const pending = deferred()
    render(<Harness onSubmit={() => pending.promise} />)
    typeAndSave('Genset 2')

    await act(async () => { pending.reject(new Error('name taken')); await pending.promise.catch(() => {}) })

    expect(screen.getByRole('alert')).toHaveTextContent('name taken')
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeEnabled()
  })

  it('shows no late error on the next rename once the dialog was closed and reopened', async () => {
    const pending = deferred()
    render(<Harness onSubmit={() => pending.promise} />)
    typeAndSave('Genset 2')

    // The open dialog hides the page behind it from the accessibility tree.
    fireEvent.click(screen.getByText('Close from outside'))
    fireEvent.click(screen.getByText('Open Bilge pump'))
    await act(async () => { pending.reject(new Error('name taken')); await pending.promise.catch(() => {}) })

    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
  })

  it('does not close the dialog reopened for another target when an old save succeeds late', async () => {
    const pending = deferred()
    render(<Harness onSubmit={() => pending.promise} />)
    typeAndSave('Genset 2')

    fireEvent.click(screen.getByText('Close from outside'))
    fireEvent.click(screen.getByText('Open Bilge pump'))
    await act(async () => { pending.resolve(); await pending.promise })

    expect(screen.getByRole('dialog')).toBeInTheDocument()
    expect(screen.getByLabelText('Title')).toHaveValue('Bilge pump')
  })
})
