import { useCallback, useLayoutEffect, useRef, useState } from 'react'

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

/** Whether a command is still out. */
export const busy = (sent: SentCommand | undefined): sent is SentCommand => sent !== undefined && sent.phase !== 'failed'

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

type Store = Record<string, Commands>

/**
 * The store as the readings now leave it: the same object when nothing changes.
 * The commands of a level the tile no longer lists are forgotten.
 */
function reconcileAll(store: Store, states: Record<string, readonly LightState[]>): Store {
  let changed = false
  const next: Store = {}
  for (const [planId, commands] of Object.entries(store)) {
    if (!(planId in states)) {
      changed = true
      continue
    }
    next[planId] = reconcile(commands, states[planId])
    if (next[planId] !== commands) changed = true
  }
  return changed ? next : store
}

/** `states` holds every level of the tile, by plan id, with its lights in the plan's order. */
export function useFloorplanLight(states: Record<string, readonly LightState[]>) {
  const [store, setStore] = useState<Store>({})
  const commands = reconcileAll(store, states)
  // Set while rendering, so no frame shows what the reading has already answered.
  if (commands !== store) setStore(commands)

  // What `send` checks, so that two presses in one tick send one command.
  const latest = useRef(commands)
  useLayoutEffect(() => { latest.current = commands })

  /**
   * Changes one command, if it is still the one sent as `seq`. A request
   * outlives the tile and is left to the server; its answer then changes nothing.
   */
  const update = useCallback((planId: string, index: number, seq: number, change: (sent: SentCommand) => SentCommand) => {
    setStore((prev) => {
      const sent = prev[planId]?.[index]
      return sent?.seq === seq ? { ...prev, [planId]: { ...prev[planId], [index]: change(sent) } } : prev
    })
  }, [])

  const send = useCallback((planId: string, index: number, label: string, command: LightCommand, state: LightState) => {
    if (busy(latest.current[planId]?.[index])) return
    const seq = ++lastSeq
    const sent: SentCommand = {
      seq, label, command, phase: 'sending', message: '',
      disagreed: state.kind !== 'silent' && !agreesWith(command, state),
    }
    latest.current = { ...latest.current, [planId]: { ...latest.current[planId], [index]: sent } }
    setStore((prev) => ({ ...prev, [planId]: { ...prev[planId], [index]: sent } }))

    const fail = (message: string) => update(planId, index, seq, (now) => ({ ...now, phase: 'failed', message }))
    const abort = new AbortController()
    const timeout = setTimeout(() => abort.abort(), REQUEST_TIMEOUT_MS)
    apiRequest(`/api/floorplans/${encodeURIComponent(planId)}/lights/${index}`, { method: 'PUT', json: command, signal: abort.signal })
      .then(() => {
        update(planId, index, seq, (now) => ({ ...now, phase: 'waiting' }))
        // The command is gone by then if the reading agreed in time.
        setTimeout(() => fail(didntConfirm(label)), READING_TIMEOUT_MS)
      })
      .catch((err: unknown) => fail(failureText(err, label)))
      .finally(() => clearTimeout(timeout))
  }, [update])

  /** The panel that showed this light has closed: a failure it showed is done with. */
  const dismiss = useCallback((planId: string, index: number) => {
    setStore((prev) => {
      if (prev[planId]?.[index]?.phase !== 'failed') return prev
      const rest = { ...prev[planId] }
      delete rest[index]
      return { ...prev, [planId]: rest }
    })
  }, [])

  return { commands, send, dismiss }
}
