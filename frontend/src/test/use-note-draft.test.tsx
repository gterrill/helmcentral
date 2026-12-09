import { describe, expect, it } from 'vitest'
import { act, renderHook } from '@testing-library/react'

import { useNoteDraft } from '@/hooks/use-note-draft'
import { testRouter } from './helpers/router'

// A save belongs to the note it started on. When the operator has moved to
// another note by the time the answer arrives, the answer must not end that
// note's edit mode or put its error under that note.

function deferred() {
  let resolve!: () => void
  let reject!: (err: Error) => void
  const promise = new Promise<void>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}

describe('useNoteDraft: a late save', () => {
  function setup() {
    const { wrapper } = testRouter('/documents')
    const pending = deferred()
    const hook = renderHook(
      ({ resetKey }) => useNoteDraft({ resetKey, onSave: () => pending.promise }),
      { wrapper, initialProps: { resetKey: 'A' } },
    )
    return { hook, pending }
  }

  it('does not end edit mode on the note that is open now', async () => {
    const { hook, pending } = setup()
    act(() => { hook.result.current.start('Note A') })
    act(() => { hook.result.current.setTitle('Note A renamed') })
    let saved!: Promise<void>
    act(() => { saved = hook.result.current.save() })

    hook.rerender({ resetKey: 'B' })
    act(() => { hook.result.current.start('Note B') })
    expect(hook.result.current.editing).toBe(true)

    await act(async () => { pending.resolve(); await saved })

    expect(hook.result.current.editing).toBe(true)
    expect(hook.result.current.saving).toBe(false)
  })

  it('does not put its error under the note that is open now', async () => {
    const { hook, pending } = setup()
    act(() => { hook.result.current.start('Note A') })
    act(() => { hook.result.current.setTitle('Note A renamed') })
    let saved!: Promise<void>
    act(() => { saved = hook.result.current.save() })

    hook.rerender({ resetKey: 'B' })
    act(() => { hook.result.current.start('Note B') })

    await act(async () => { pending.reject(new Error('disk full')); await saved })

    expect(hook.result.current.error).toBeNull()
    expect(hook.result.current.editing).toBe(true)
  })
})
