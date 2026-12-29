import { afterEach, beforeEach } from 'vitest'

/**
 * The floorplan tile measures itself; this says how big it is. Call it once in
 * the test file: every test starts with a body 1400 px wide and 600 px tall,
 * and may set another. Anything else it measures is 1000 by 600.
 */
export function stubFloorplanSize() {
  const size = { bodyWidth: 1400, bodyHeight: 600 }
  const original = globalThis.ResizeObserver
  beforeEach(() => {
    size.bodyWidth = 1400
    size.bodyHeight = 600
    globalThis.ResizeObserver = class {
      constructor(private callback: ResizeObserverCallback) {}
      observe(el: Element) {
        const body = el.getAttribute('data-testid') === 'floorplan-body'
        const width = body ? size.bodyWidth : 1000
        this.callback([{ target: el, contentRect: { width, height: body ? size.bodyHeight : 600 } } as ResizeObserverEntry], this as unknown as ResizeObserver)
      }
      unobserve() {}
      disconnect() {}
    } as unknown as typeof ResizeObserver
  })
  afterEach(() => { globalThis.ResizeObserver = original })
  return size
}

/** Lays a picture's box out 400 x 200, drawn at `scale` in the screen's corner, for a press to land on. */
export function stubPictureBox(el: Element, scale = 1) {
  const [width, height] = [400 * scale, 200 * scale]
  el.getBoundingClientRect = () => ({ left: 0, top: 0, width, height, right: width, bottom: height, x: 0, y: 0, toJSON: () => ({}) })
  Object.defineProperty(el, 'clientWidth', { configurable: true, value: 400 })
  Object.defineProperty(el, 'clientHeight', { configurable: true, value: 200 })
}
