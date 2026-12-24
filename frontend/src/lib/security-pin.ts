import { useSyncExternalStore } from 'react'

import { ApiError } from '@/lib/api-query'
import { errorMessage } from '@/lib/errors'

/*
 * One PIN prompt for everything the security alarm guards (ADR 0321): turning
 * it down, acknowledging it from any screen, and saving the settings it relies
 * on. A request is sent without a PIN first; the server says when it wants one,
 * so no screen has to know which requests are guarded.
 */

export const PIN_NOT_ENTERED = 'The security PIN was not entered, so nothing was changed.'

export class PinCancelledError extends Error {
  constructor() {
    super(PIN_NOT_ENTERED)
    this.name = 'PinCancelledError'
  }
}

export interface PinAsk {
  /** Why the last PIN was refused, or null on the first try. */
  error: string | null
  busy: boolean
  submit: (pin: string) => void
  cancel: () => void
}

let ask: PinAsk | null = null
const listeners = new Set<() => void>()

function show(next: PinAsk | null) {
  ask = next
  listeners.forEach((listener) => listener())
}

export function usePinAsk(): PinAsk | null {
  return useSyncExternalStore((listener) => {
    listeners.add(listener)
    return () => listeners.delete(listener)
  }, () => ask)
}

const wantsPin = (err: unknown) => err instanceof ApiError && (err.body as { needs_pin?: unknown } | undefined)?.needs_pin === true

/** The operator's PIN, or null when they cancelled. */
function nextPin(error: string | null): Promise<string | null> {
  return new Promise((resolve) => {
    const answer = (pin: string | null) => {
      show(pin === null ? null : { error: null, busy: true, submit: () => undefined, cancel: () => undefined })
      resolve(pin)
    }
    show({ error, busy: false, submit: answer, cancel: () => answer(null) })
  })
}

// Requests made together, as one press of the settings page's Save makes them,
// wait in line and share one answer. It is forgotten once the line is empty.
let line: Promise<unknown> = Promise.resolve()
let waiting = 0
let shared: string | null | undefined

async function askFor<T>(run: (pin?: string) => Promise<T>): Promise<T> {
  let error: string | null = null
  for (;;) {
    const pin: string | null = shared !== undefined ? shared : await nextPin(error)
    if (pin === null) {
      shared = null
      throw new PinCancelledError()
    }
    try {
      const result = await run(pin)
      shared = pin
      return result
    } catch (err) {
      if (!wantsPin(err)) {
        shared = pin
        throw err
      }
      shared = undefined
      error = errorMessage(err)
    } finally {
      if (shared !== undefined) show(null)
    }
  }
}

/** Runs a request, asking for the security PIN if the server wants it. Throws PinCancelledError when it is not given. */
export async function withSecurityPin<T>(run: (pin?: string) => Promise<T>): Promise<T> {
  try {
    return await run()
  } catch (err) {
    if (!wantsPin(err)) throw err
  }
  waiting += 1
  const turn = line.then(() => askFor(run)).finally(() => {
    waiting -= 1
    if (waiting === 0) shared = undefined
  })
  line = turn.catch(() => undefined)
  return turn
}
