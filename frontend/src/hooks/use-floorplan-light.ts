import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'

import { ApiError, apiRequest } from '@/lib/api-query'
import { agreesWith, type LightCommand, type LightState } from '@/lib/floorplan-lights'

// The commands one Floorplan tile has sent to its lights (ADR 0322 §5). They
// live with the tile, not the panel, so closing the panel loses nothing. The
// reading confirms a command, never the answer to the request, and nothing is
// ever sent twice.

/** Longer than the 25 s the server gives a command. */
const REQUEST_TIMEOUT_MS = 30_000
/** How long the reading has to agree after the server's 200. */
const READING_TIMEOUT_MS = 5_000

export interface SentCommand {
  seq: number
  label: string
  command: LightCommand
  phase: 'sending' | 'waiting' | 'failed'
  /** Why it failed; empty until it has. */
  message: string
  /**
   * The reading has disagreed with the command at some point. A failure is only
   * taken back by a reading that comes to agree, not by one that always did.
   */
  disagreed: boolean
}

type Commands = Record<number, SentCommand>

const NONE: Commands = {}

const busy = (sent: SentCommand | undefined) => sent !== undefined && sent.phase !== 'failed'

const didntConfirm = (label: string) => `${label} didn't confirm. Check the light.`

/** Only words the server wrote are shown; anything else may have reached the light. */
function failureText(err: unknown, label: string): string {
  if (err instanceof ApiError) {
    const own = (err.body as { error?: unknown } | null | undefined)?.error
    if (typeof own === 'string' && own !== '') return own
  }
  return didntConfirm(label)
}

/** What the readings now say of the commands: the same object when nothing changes. */
function reconcile(commands: Commands, states: readonly LightState[]): Commands {
  let next = commands
  for (const [key, sent] of Object.entries(commands)) {
    const index = Number(key)
    const state = states[index]
    if (!state || state.kind === 'silent') continue
    const agrees = agreesWith(sent.command, state)
    const done = agrees && (sent.phase === 'waiting' || (sent.phase === 'failed' && sent.disagreed))
    if (done) {
      if (next === commands) next = { ...commands }
      delete next[index]
    } else if (!agrees && !sent.disagreed) {
      if (next === commands) next = { ...commands }
      next[index] = { ...sent, disagreed: true }
    }
  }
  return next
}

let lastSeq = 0

export function useFloorplanLight(planId: string, states: readonly LightState[]) {
  const [store, setStore] = useState<{ planId: string; commands: Commands }>({ planId, commands: NONE })
  const current = store.planId === planId ? store.commands : NONE
  const commands = reconcile(current, states)
  // Set while rendering, so no frame shows what the reading has already answered.
  if (store.planId !== planId || commands !== current) setStore({ planId, commands })

  // What `send` checks, so that two presses in one tick send one command.
  const latest = useRef(commands)
  useLayoutEffect(() => { latest.current = commands })

  // A request outlives the tile and is left to the server; only its answer is
  // ignored.
  const alive = useRef(true)
  const readingTimers = useRef(new Set<ReturnType<typeof setTimeout>>())
  useEffect(() => {
    alive.current = true
    const timers = readingTimers.current
    return () => {
      alive.current = false
      timers.forEach(clearTimeout)
      timers.clear()
    }
  }, [])

  /** Changes one command, if it is still the one sent as `seq`. */
  const update = useCallback((index: number, seq: number, change: (sent: SentCommand) => SentCommand) => {
    if (!alive.current) return
    setStore((prev) => {
      const sent = prev.commands[index]
      return sent?.seq === seq ? { ...prev, commands: { ...prev.commands, [index]: change(sent) } } : prev
    })
  }, [])

  const send = useCallback((index: number, label: string, command: LightCommand, state: LightState) => {
    if (busy(latest.current[index])) return
    const seq = ++lastSeq
    const sent: SentCommand = {
      seq, label, command, phase: 'sending', message: '',
      disagreed: state.kind !== 'silent' && !agreesWith(command, state),
    }
    latest.current = { ...latest.current, [index]: sent }
    setStore((prev) => ({ planId, commands: { ...(prev.planId === planId ? prev.commands : NONE), [index]: sent } }))

    const fail = (message: string) => update(index, seq, (now) => ({ ...now, phase: 'failed', message }))
    const abort = new AbortController()
    const timeout = setTimeout(() => abort.abort(), REQUEST_TIMEOUT_MS)
    apiRequest(`/api/floorplans/${encodeURIComponent(planId)}/lights/${index}`, { method: 'PUT', json: command, signal: abort.signal })
      .then(() => {
        if (!alive.current) return
        update(index, seq, (now) => ({ ...now, phase: 'waiting' }))
        const timer = setTimeout(() => {
          readingTimers.current.delete(timer)
          // Gone already if the reading agreed in time.
          update(index, seq, (now) => (now.phase === 'waiting' ? { ...now, phase: 'failed', message: didntConfirm(label) } : now))
        }, READING_TIMEOUT_MS)
        readingTimers.current.add(timer)
      })
      .catch((err: unknown) => fail(failureText(err, label)))
      .finally(() => clearTimeout(timeout))
  }, [planId, update])

  /** The panel that showed this light has closed: a failure it showed is done with. */
  const dismiss = useCallback((index: number) => {
    setStore((prev) => {
      if (prev.commands[index]?.phase !== 'failed') return prev
      const rest = { ...prev.commands }
      delete rest[index]
      return { ...prev, commands: rest }
    })
  }, [])

  return { commands, send, dismiss }
}
