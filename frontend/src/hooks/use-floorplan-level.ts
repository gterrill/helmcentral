import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'

// Which level one Floorplan tile has open (ADR 0323 §4). Each tile has its own.
// Only a person opens a level; the tile goes back by itself.

/** How long a level stays open with the tile untouched. */
const IDLE_MS = 120_000
/** Any of these anywhere in the tile is a touch. */
const TOUCHES = ['pointerdown', 'pointermove', 'pointerup', 'keydown', 'wheel', 'scroll']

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
  onReturn: (level: string) => void
}) {
  const [stored, setStored] = useState<string | null>(null)
  const level = stored !== null && !editing && pageActive && planIds.includes(stored) ? stored : null
  // Gone for good, so it doesn't come back when the page does.
  if (stored !== level) setStored(level)

  const latest = useRef({ level, onReturn })
  useLayoutEffect(() => { latest.current = { level, onReturn } })

  const open = useCallback((id: string) => setStored(id), [])
  const back = useCallback(() => {
    const { level: from, onReturn: returning } = latest.current
    if (from !== null) returning(from)
    setStored(null)
  }, [])

  useEffect(() => {
    if (level === null || holding) return
    let timer: ReturnType<typeof setTimeout>
    const touched = () => {
      clearTimeout(timer)
      timer = setTimeout(back, IDLE_MS)
    }
    touched()
    // Capture, because a scroll doesn't bubble and a control may stop the rest.
    const options = { capture: true, passive: true }
    for (const type of TOUCHES) root?.addEventListener(type, touched, options)
    return () => {
      clearTimeout(timer)
      for (const type of TOUCHES) root?.removeEventListener(type, touched, options)
    }
  }, [level, holding, root, back])

  return { level, open, back }
}
