import { afterEach, beforeEach } from 'vitest'

/**
 * The floorplan tile measures itself; this says how big it is. Call it once in
 * the test file: every test starts with a body 1400 px wide, and may set another.
 */
export function stubFloorplanSize() {
  const size = { bodyWidth: 1400 }
  const original = globalThis.ResizeObserver
  beforeEach(() => {
    size.bodyWidth = 1400
    globalThis.ResizeObserver = class {
      constructor(private callback: ResizeObserverCallback) {}
      observe(el: Element) {
        const width = el.getAttribute('data-testid') === 'floorplan-body' ? size.bodyWidth : 1000
        this.callback([{ target: el, contentRect: { width, height: 600 } } as ResizeObserverEntry], this as unknown as ResizeObserver)
      }
      unobserve() {}
      disconnect() {}
    } as unknown as typeof ResizeObserver
  })
  afterEach(() => { globalThis.ResizeObserver = original })
  return size
}
