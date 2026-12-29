import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'

// Which level one Floorplan tile has open (ADR 0323 §4). Each tile has its own.
// Only a person opens a level; the tile goes back by itself.

/** How long a level stays open with the tile untouched. */
const IDLE_MS = 120_000
/** How long after a level opens or closes before a press counts. */
const SETTLE_MS = 600
/** Any of these anywhere in the tile is a touch. */
const TOUCHES = ['pointerdown', 'pointermove', 'pointerup', 'keydown', 'wheel', 'scroll']

/**
 * What follows from a level having just opened or closed. `left` is the level
 * the overview has just come back from, whose picture shrinks to its place.
 * `settled` turns true once a press may count: until then the second tap of a
 * double tap would land on whatever has come up under the finger. `switched`
 * says that one open level gave way to another, so the names have not moved.
 */
export function useLevelArrival(level: string | null) {
  const [last, setLast] = useState(level)
  const [previous, setPrevious] = useState<string | null>(null)
  const [settled, setSettled] = useState(true)
  if (level !== last) {
    setLast(level)
    setPrevious(last)
    setSettled(false)
  }
  useEffect(() => {
    const timer = setTimeout(() => setSettled(true), SETTLE_MS)
    return () => clearTimeout(timer)
  }, [level])
  return { left: level === null ? previous : null, settled, switched: level !== null && previous !== null }
}

export function useFloorplanLevel({ planIds, holding, editing, pageActive, root, onReturn }: {
  /** The levels the tile lists. */
  planIds: readonly string[]
  /** A light or pump panel is open. */
  holding: boolean
  editing: boolean
  /** False while a wall display rests the tile's page. */
  pageActive: boolean
  /** The tile's outermost element. */
  root: Element | null
  /** Called before the tile goes back from a level, while what it shows is still there. */
  onReturn: (level: string, byItself: boolean) => void
}) {
  const [stored, setStored] = useState<string | null>(null)
  const level = stored !== null && !editing && pageActive && planIds.includes(stored) ? stored : null
  // Gone for good, so it doesn't come back when the page does.
  if (stored !== level) setStored(level)

  const latest = useRef({ level, onReturn })
  useLayoutEffect(() => { latest.current = { level, onReturn } })

  const open = useCallback((id: string) => setStored(id), [])
  const leave = useCallback((byItself: boolean) => {
    const { level: from, onReturn: returning } = latest.current
    if (from !== null) returning(from, byItself)
    setStored(null)
  }, [])
  const back = useCallback(() => leave(false), [leave])

  useEffect(() => {
    if (level === null || holding) return
    let timer: ReturnType<typeof setTimeout>
    const touched = () => {
      clearTimeout(timer)
      timer = setTimeout(() => leave(true), IDLE_MS)
    }
    touched()
    // Capture, because a scroll doesn't bubble and a control may stop the rest.
    const options = { capture: true, passive: true }
    for (const type of TOUCHES) root?.addEventListener(type, touched, options)
    return () => {
      clearTimeout(timer)
      for (const type of TOUCHES) root?.removeEventListener(type, touched, options)
    }
  }, [level, holding, root, leave])

  return { level, open, back }
}
