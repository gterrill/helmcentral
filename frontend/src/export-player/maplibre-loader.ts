// Fetching MapLibre for a card that opens in a dialog. The page does not carry
// it: the first press adds its stylesheet and script to the head, each with its
// integrity hash. One load serves every card on the page, as three-loader does
// for three.js, but the shared state is the script element itself: a second
// card, or a theme that put the same script there, finds it by address and
// waits on the same load.

import type * as MapLibre from 'maplibre-gl'

type Lib = typeof MapLibre

export interface MaplibreSource {
  js: string
  jsSri: string
  css: string
  cssSri: string
}

/** The script never arrived (offline, blocked, a failed integrity check): trying again can help. Every other failure will repeat. */
export function isFetchFailure(err: unknown): boolean {
  return err instanceof Error && (err as Error & { fetchFailed?: boolean }).fetchFailed === true
}

// A flag, not a class: the page's other cards may carry their own copy of this
// loader, and share the one script element, and so its rejection, with this one.
function fetchFailure(message: string): Error {
  return Object.assign(new Error(message), { fetchFailed: true })
}

type Tagged = HTMLScriptElement & { __hcpLoad?: Promise<Lib> }

function find<T extends Element>(doc: Document, selector: string, attr: string, url: string): T | undefined {
  return Array.from(doc.querySelectorAll<T>(selector)).find((e) => e.getAttribute(attr) === url)
}

/**
 * Puts MapLibre's stylesheet on the page unless the page has this address already. `onStyleError`
 * hears of one this call added that failed to load; it is taken off again, so the next call asks anew.
 * The map can still run without it.
 */
export function ensureStylesheet(source: MaplibreSource, doc: Document, onStyleError?: (err: Error) => void): void {
  if (find(doc, 'link[rel="stylesheet"]', 'href', source.css)) return
  const link = doc.createElement('link')
  link.rel = 'stylesheet'
  link.href = source.css
  link.integrity = source.cssSri
  link.crossOrigin = 'anonymous'
  link.addEventListener('error', () => {
    link.remove()
    onStyleError?.(new Error(`MapLibre's stylesheet could not be fetched from ${source.css}`))
  })
  doc.head.appendChild(link)
}

/** `onStyleError` hears of a stylesheet this call added that failed to load; the map can still run. */
export function loadMaplibre(source: MaplibreSource, doc: Document, onStyleError?: (err: Error) => void): Promise<Lib> {
  const win = doc.defaultView as (Window & { maplibregl?: Lib }) | null
  if (win?.maplibregl) {
    ensureStylesheet(source, doc, onStyleError)
    return Promise.resolve(win.maplibregl)
  }

  // A script of that address this loader did not make, or one it made that has settled, will never
  // fire again: waiting on it would hang, so say so now.
  let script = find<Tagged>(doc, 'script[src]', 'src', source.js)
  if (script && !script.__hcpLoad) {
    return Promise.reject(new Error(`A script for ${source.js} is on the page but MapLibre is not defined`))
  }

  ensureStylesheet(source, doc, onStyleError)

  if (!script) {
    script = doc.createElement('script') as Tagged
    script.src = source.js
    script.integrity = source.jsSri
    script.crossOrigin = 'anonymous'
  }
  const el = script
  el.__hcpLoad ??= new Promise<Lib>((resolve, reject) => {
    el.addEventListener('load', () => {
      const lib = win?.maplibregl
      if (lib) resolve(lib)
      else reject(new Error('MapLibre loaded but did not define window.maplibregl'))
    })
    el.addEventListener('error', () => {
      // A failed element keeps its rejected promise for good. Taking it off the page lets a later press
      // make a new request, and the loader finds nothing it would have to wait on.
      el.remove()
      reject(fetchFailure(`MapLibre could not be fetched from ${source.js}`))
    })
  })
  if (!el.isConnected) doc.head.appendChild(el)
  return el.__hcpLoad
}
