import { flushSync } from 'react-dom'

import { prefersReducedMotion } from '@/hooks/use-prefers-reduced-motion'
import type { PresentMove } from '@/lib/app-router'

// A dashboard tile grows into the Forecast page and the page shrinks back into
// it (same-document View Transitions). Every other move is shown at once.

const NAME = 'forecast-surface'
const ATTRIBUTE = 'data-forecast-transition'
// How `ready` rejects when the browser skips a transition; the update still runs.
const SKIPPED = ['AbortError', 'InvalidStateError', 'TimeoutError']

const tileCard = (widgetId: string) =>
  document.querySelector<HTMLElement>(`[data-widget-cell="${widgetId}"] [data-slot="card"]`)
const pageSurface = () => document.querySelector<HTMLElement>('[data-panel-surface]')

function inViewport(element: Element): boolean {
  const rect = element.getBoundingClientRect()
  return rect.width > 0 && rect.height > 0
    && rect.bottom > 0 && rect.right > 0
    && rect.top < window.innerHeight && rect.left < window.innerWidth
}

/** Only when needed: the window is the scroller on every page. */
function scrollWindowTo(y: number) {
  if (window.scrollY !== y) window.scrollTo(0, y)
}

interface Run {
  transition: ViewTransition | null
  /** The one element carrying the name, so whoever ends the run can take it off. */
  named: HTMLElement | null
  /** The frame that puts the page's scroll back for its picture. */
  frame: number | null
}

export function createForecastPresenter({ isForecastLoaded }: { isForecastLoaded: () => boolean }): PresentMove {
  /** The tile the forecast now open was made from. */
  let source: { pageId: string | null; widgetId: string; scrollY: number } | null = null
  let current: Run | null = null

  function name(run: Run, element: HTMLElement) {
    element.style.setProperty('view-transition-name', NAME)
    run.named = element
  }

  function unname(run: Run) {
    run.named?.style.removeProperty('view-transition-name')
    run.named = null
  }

  /** Once the new page is in place, the old one's scroll no longer matters. */
  function dropFrame(run: Run) {
    if (run.frame !== null) cancelAnimationFrame(run.frame)
    run.frame = null
  }

  /** Takes down the running transition's name, if `run` is still the running one. */
  function end(run: Run | null) {
    if (run === null || run !== current) return
    dropFrame(run)
    unname(run)
    document.documentElement.removeAttribute(ATTRIBUTE)
    current = null
  }

  return (move, notify) => {
    const { from, to } = move
    let opening: string | null = null
    let closing: typeof source = null
    const entering = to.panel === 'forecast' && from.panel !== 'forecast'
    // The page replaces the board in one go, so the window would keep the
    // board's scroll and open the forecast part-way down.
    const toTop = entering && !move.animatedByBrowser
    const show = () => {
      notify()
      if (toTop) scrollWindowTo(0)
    }
    if (entering) {
      source = null
      if (from.panel === null && move.origin !== null) {
        source = { pageId: from.pageId, widgetId: move.origin, scrollY: window.scrollY }
        opening = move.origin
      }
    } else if (from.panel === 'forecast' && to.panel !== 'forecast') {
      if (to.panel === null && source !== null && source.pageId === to.pageId) closing = source
      source = null
    }

    const outgoing = opening !== null ? tileCard(opening) : closing !== null ? pageSurface() : null
    const animate = outgoing !== null
      && typeof document.startViewTransition === 'function'
      && !move.animatedByBrowser
      && !prefersReducedMotion()
      // Growing into "Loading forecast…" would be worse than cutting to it.
      && (opening === null || isForecastLoaded())
      // The morph paints above everything, so it would cover an open sheet.
      && document.querySelector('[role="dialog"], [role="alertdialog"]') === null
      && inViewport(outgoing)

    if (!animate) {
      // Leaving the page a transition is still painting: stop it.
      if (current !== null && from.panel !== to.panel) {
        current.transition?.skipTransition()
        end(current)
      }
      show()
      return
    }

    end(current)
    const run: Run = { transition: null, named: null, frame: null }
    current = run
    if (closing !== null) {
      // On Back the browser moves the window to the dashboard's scroll right
      // after popstate. Undo that in the frame that takes the page's picture,
      // or the picture is of a stretch the operator was not reading.
      const readAt = window.scrollY
      run.frame = requestAnimationFrame(() => scrollWindowTo(readAt))
    }
    name(run, outgoing)
    document.documentElement.setAttribute(ATTRIBUTE, '')
    const transition = document.startViewTransition(() => {
      dropFrame(run)
      // Superseded before the browser got here: the screen has moved on, so
      // tell subscribers and touch neither the names nor the scroll.
      if (current !== run) {
        flushSync(notify)
        return
      }
      unname(run)
      flushSync(show)
      // Back to where the tile was tapped, or it may not be in view.
      if (closing !== null) scrollWindowTo(closing.scrollY)
      const incoming = closing !== null ? tileCard(closing.widgetId) : pageSurface()
      if (incoming && inViewport(incoming)) name(run, incoming)
    })
    run.transition = transition
    transition.ready.catch((error: unknown) => {
      if (!SKIPPED.includes((error as { name?: string } | null)?.name ?? '')) window.reportError(error)
    })
    transition.finished.then(
      () => end(run),
      (error: unknown) => {
        end(run)
        window.reportError(error)
      },
    )
  }
}
