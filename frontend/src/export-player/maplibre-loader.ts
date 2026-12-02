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

type Tagged = HTMLScriptElement & { __hcpLoad?: Promise<Lib> }

function find<T extends Element>(doc: Document, selector: string, attr: string, url: string): T | undefined {
  return Array.from(doc.querySelectorAll<T>(selector)).find((e) => e.getAttribute(attr) === url)
}

/** `onStyleError` hears of a stylesheet this call added that failed to load; the map can still run. */
export function loadMaplibre(source: MaplibreSource, doc: Document, onStyleError?: (err: Error) => void): Promise<Lib> {
  const win = doc.defaultView as (Window & { maplibregl?: Lib }) | null
  if (win?.maplibregl) return Promise.resolve(win.maplibregl)

  // A script of that address this loader did not make, or one it made that has settled, will never
  // fire again: waiting on it would hang, so say so now.
  let script = find<Tagged>(doc, 'script[src]', 'src', source.js)
  if (script && !script.__hcpLoad) {
    return Promise.reject(new Error(`A script for ${source.js} is on the page but MapLibre is not defined`))
  }

  if (!find(doc, 'link[rel="stylesheet"]', 'href', source.css)) {
    const link = doc.createElement('link')
    link.rel = 'stylesheet'
    link.href = source.css
    link.integrity = source.cssSri
    link.crossOrigin = 'anonymous'
    link.addEventListener('error', () => onStyleError?.(new Error(`MapLibre's stylesheet could not be fetched from ${source.css}`)))
    doc.head.appendChild(link)
  }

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
    el.addEventListener('error', () => reject(new Error(`MapLibre could not be fetched from ${source.js}`)))
  })
  if (!el.isConnected) doc.head.appendChild(el)
  return el.__hcpLoad
}
