import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { act, renderHook } from '@testing-library/react'

// Regression coverage for the production bug where the shared EventSource in
// use-telemetry-stream.ts had no `error` handler. Per the WHATWG spec, a
// non-200 response or wrong content-type (exactly what the dev proxy and
// nginx answer with while the Go backend restarts) is a *permanent* failure:
// readyState goes to CLOSED and the browser never retries on its own. That
// permanently killed the stream - including the position feed the anchor
// drag alarm reads (use-anchor-watch.ts) - with nothing in the UI to say so.
//
// FakeEventSource lets these tests drive readyState and fire `error` the way
// a real browser would, without a real network connection.

class FakeEventSource {
  static readonly CONNECTING = 0
  static readonly OPEN = 1
  static readonly CLOSED = 2

  readyState = FakeEventSource.CONNECTING
  onerror: ((ev: Event) => void) | null = null
  private listeners = new Map<string, Set<(e: Event) => void>>()

  constructor(public url: string) {
    instances.push(this)
  }

  addEventListener(type: string, listener: (e: Event) => void) {
    let set = this.listeners.get(type)
    if (!set) {
      set = new Set()
      this.listeners.set(type, set)
    }
    set.add(listener)
  }

  removeEventListener(type: string, listener: (e: Event) => void) {
    this.listeners.get(type)?.delete(listener)
  }

  close() {
    this.readyState = FakeEventSource.CLOSED
  }

  // --- test helpers, not part of the real EventSource API ---

  emitOpen() {
    this.readyState = FakeEventSource.OPEN
    for (const l of this.listeners.get('open') ?? []) l(new Event('open'))
  }

  /** Simulates the browser setting readyState and firing `error`. */
  emitError(readyState: number) {
    this.readyState = readyState
    this.onerror?.(new Event('error'))
  }

  emitMessage(eventName: string, data: string) {
    for (const l of this.listeners.get(eventName) ?? []) {
      l({ data } as MessageEvent)
    }
  }
}

let instances: FakeEventSource[] = []
let cleanups: Array<() => void> = []

async function loadModule() {
  vi.resetModules()
  const module = await import('@/hooks/use-telemetry-stream')
  return {
    ...module,
    subscribeTelemetry: (...args: Parameters<typeof module.subscribeTelemetry>) => {
      const cleanup = module.subscribeTelemetry(...args)
      cleanups.push(cleanup)
      return () => {
        cleanups = cleanups.filter((fn) => fn !== cleanup)
        cleanup()
      }
    },
  }
}

beforeEach(() => {
  instances = []
  vi.useFakeTimers()
  vi.stubGlobal('EventSource', FakeEventSource)
})

afterEach(() => {
  cleanups.forEach((cleanup) => cleanup())
  cleanups = []
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('use-telemetry-stream reconnection', () => {
  it('reconnects after a permanent close and redelivers events to a subscriber registered beforehand', async () => {
    const { subscribeTelemetry } = await loadModule()

    const onData = vi.fn()
    subscribeTelemetry('vessel-state', onData)

    expect(instances).toHaveLength(1)
    const dead = instances[0]

    // Permanent failure: non-200/wrong content-type -> readyState CLOSED.
    act(() => { dead.emitError(FakeEventSource.CLOSED) })

    // Nothing should be constructed before the backoff elapses.
    act(() => { vi.advanceTimersByTime(999) })
    expect(instances).toHaveLength(1)

    act(() => { vi.advanceTimersByTime(1) })
    expect(instances).toHaveLength(2)
    const revived = instances[1]
    expect(revived).not.toBe(dead)

    // The subscriber registered before the failure must still receive events
    // - delivered on the NEW instance, since the old one is dead.
    act(() => { revived.emitMessage('vessel-state', '{"depth":1}') })
    expect(onData).toHaveBeenCalledWith('{"depth":1}', expect.any(Number))
  })

  it('leaves a CONNECTING-state error alone (browser already retrying that instance)', async () => {
    const { subscribeTelemetry } = await loadModule()

    subscribeTelemetry('vessel-state', vi.fn())
    expect(instances).toHaveLength(1)
    const es = instances[0]

    act(() => { es.emitError(FakeEventSource.CONNECTING) })
    act(() => { vi.advanceTimersByTime(10_000) })

    expect(instances).toHaveLength(1)
  })

  it('reports a CONNECTING-state drop as reconnecting rather than leaving the status at connected', async () => {
    const { subscribeTelemetry, useTelemetryStatus } = await loadModule()

    subscribeTelemetry('vessel-state', vi.fn())
    const { result } = renderHook(() => useTelemetryStatus())

    act(() => { instances[0].emitOpen(); instances[0].emitMessage('vessel-state', '{}') })
    expect(result.current).toBe('connected')

    // A transport-level drop: the browser retries this instance on its own, so
    // no reconnect of ours is due - but the tiles are frozen for as long as it
    // takes, and the badge must not keep claiming the feed is live.
    act(() => { instances[0].emitError(FakeEventSource.CONNECTING) })
    expect(result.current).toBe('reconnecting')

    act(() => { instances[0].emitOpen(); instances[0].emitMessage('vessel-state', '{}') })
    expect(result.current).toBe('connected')
  })

  it('grows the backoff on repeated permanent failures and caps it at 30s', async () => {
    const { subscribeTelemetry } = await loadModule()

    subscribeTelemetry('vessel-state', vi.fn())
    expect(instances).toHaveLength(1)

    const expectedDelays = [1_000, 2_000, 4_000, 8_000, 16_000, 30_000, 30_000]

    for (const delay of expectedDelays) {
      const current = instances.at(-1)!
      act(() => { current.emitError(FakeEventSource.CLOSED) })

      act(() => { vi.advanceTimersByTime(delay - 1) })
      const countBefore = instances.length
      expect(instances).toHaveLength(countBefore)

      act(() => { vi.advanceTimersByTime(1) })
      expect(instances).toHaveLength(countBefore + 1)
    }
  })

  it('closes the connection and clears the pending reconnect timer once the last subscriber unsubscribes', async () => {
    const { subscribeTelemetry } = await loadModule()

    const unsubscribe = subscribeTelemetry('vessel-state', vi.fn())
    expect(instances).toHaveLength(1)

    act(() => { instances[0].emitError(FakeEventSource.CLOSED) })

    // Unsubscribe mid-backoff, before the reconnect timer fires.
    act(() => { unsubscribe() })

    act(() => { vi.advanceTimersByTime(60_000) })

    // No reconnect attempt should have happened, and no timer should be left running.
    expect(instances).toHaveLength(1)
    expect(vi.getTimerCount()).toBe(0)
  })

  it('reports connection status through useTelemetryStatus, and recovers to connected after reconnecting', async () => {
    const { subscribeTelemetry, useTelemetryStatus } = await loadModule()

    subscribeTelemetry('vessel-state', vi.fn())
    const { result } = renderHook(() => useTelemetryStatus())

    expect(instances).toHaveLength(1)
    act(() => { instances[0].emitOpen(); instances[0].emitMessage('vessel-state', '{}') })
    expect(result.current).toBe('connected')

    act(() => { instances[0].emitError(FakeEventSource.CLOSED) })
    expect(result.current).not.toBe('connected')

    act(() => { vi.advanceTimersByTime(1_000) })
    expect(instances).toHaveLength(2)

    act(() => { instances[1].emitOpen(); instances[1].emitMessage('vessel-state', '{}') })
    expect(result.current).toBe('connected')
  })

  it('does not claim live data until an event arrives, even after open', async () => {
    const { subscribeTelemetry, useTelemetryStatus } = await loadModule()
    subscribeTelemetry('vessel-state', vi.fn())
    const { result } = renderHook(() => useTelemetryStatus())
    expect(result.current).toBe('reconnecting')
    act(() => { instances[0].emitOpen() })
    expect(result.current).toBe('reconnecting')
    act(() => { instances[0].emitMessage('heartbeat', '{}') })
    expect(result.current).toBe('connected')
  })

  it.each([FakeEventSource.OPEN, FakeEventSource.CONNECTING])('replaces a silently stalled stream in readyState %s', async (state) => {
    const { subscribeTelemetry, useTelemetryStatus } = await loadModule()
    subscribeTelemetry('vessel-state', vi.fn())
    const { result } = renderHook(() => useTelemetryStatus())
    const old = instances[0]
    if (state === FakeEventSource.OPEN) {
      act(() => { old.emitOpen(); old.emitMessage('vessel-state', '{}') })
    }
    act(() => { vi.advanceTimersByTime(45_000) })
    expect(result.current).toBe('reconnecting')
    expect(old.readyState).toBe(FakeEventSource.CLOSED)
    act(() => { vi.advanceTimersByTime(1_000) })
    expect(instances).toHaveLength(2)
    act(() => { old.emitMessage('vessel-state', '{}') })
    expect(result.current).toBe('reconnecting')
    act(() => { instances[1].emitMessage('vessel-state', '{}') })
    expect(result.current).toBe('connected')
  })

  it('heartbeats keep a quiet stream alive', async () => {
    const { subscribeTelemetry, useTelemetryStatus } = await loadModule()
    subscribeTelemetry('vessel-state', vi.fn())
    const { result } = renderHook(() => useTelemetryStatus())
    for (let i = 0; i < 6; i++) {
      act(() => { vi.advanceTimersByTime(15_000); instances[0].emitMessage('heartbeat', '{}') })
    }
    expect(instances).toHaveLength(1)
    expect(result.current).toBe('connected')
  })

  it('checks wall-clock silence on resume and never treats online as proof of recovery', async () => {
    const { subscribeTelemetry, useTelemetryStatus } = await loadModule()
    subscribeTelemetry('vessel-state', vi.fn())
    const { result } = renderHook(() => useTelemetryStatus())
    act(() => { instances[0].emitMessage('vessel-state', '{}') })
    act(() => { vi.setSystemTime(Date.now() + 120_000); window.dispatchEvent(new Event('pageshow')) })
    expect(result.current).toBe('reconnecting')
    expect(instances[0].readyState).toBe(FakeEventSource.CLOSED)
    act(() => { window.dispatchEvent(new Event('online')) })
    expect(result.current).toBe('reconnecting')
  })

  it('marks offline immediately and cleans up watchdog and browser listeners', async () => {
    const { subscribeTelemetry, useTelemetryStatus } = await loadModule()
    const unsubscribe = subscribeTelemetry('vessel-state', vi.fn())
    const { result } = renderHook(() => useTelemetryStatus())
    act(() => { instances[0].emitMessage('vessel-state', '{}'); window.dispatchEvent(new Event('offline')) })
    expect(result.current).toBe('reconnecting')
    act(() => { unsubscribe() })
    expect(vi.getTimerCount()).toBe(0)
    act(() => { window.dispatchEvent(new Event('online')); window.dispatchEvent(new Event('pageshow')); vi.advanceTimersByTime(60_000) })
    expect(instances).toHaveLength(1)
  })
})

describe('use-telemetry-stream replay to a late listener', () => {
  it('hands the current payload to a listener that subscribes after it was sent, and to that listener only', async () => {
    const { subscribeTelemetry } = await loadModule()
    const early = vi.fn()
    subscribeTelemetry('alarms', early)
    act(() => { instances[0].emitMessage('alarms', '{"n":1}') })
    act(() => { instances[0].emitMessage('alarms', '{"n":2}') })
    expect(early).toHaveBeenCalledTimes(2)

    const late = vi.fn()
    subscribeTelemetry('alarms', late)

    expect(late).toHaveBeenCalledTimes(1)
    expect(late).toHaveBeenCalledWith('{"n":2}', expect.any(Number))
    expect(early).toHaveBeenCalledTimes(2)
  })

  it('delivers before subscribeTelemetry returns, so no live frame can be overtaken by the replay', async () => {
    const { subscribeTelemetry } = await loadModule()
    subscribeTelemetry('alarms', vi.fn())
    act(() => { instances[0].emitMessage('alarms', '{"n":1}') })

    const order: string[] = []
    subscribeTelemetry('alarms', (raw) => order.push(raw))
    order.push('returned')
    act(() => { instances[0].emitMessage('alarms', '{"n":2}') })

    expect(order).toEqual(['{"n":1}', 'returned', '{"n":2}'])
  })

  it('remembers a seeded event that nobody was listening to when the server sent it', async () => {
    const { subscribeTelemetry } = await loadModule()
    subscribeTelemetry('vessel-state', vi.fn()) // opens the connection
    act(() => { instances[0].emitMessage('alarms', '{"alarms":[],"worst":"normal"}') })

    const late = vi.fn()
    subscribeTelemetry('alarms', late)
    expect(late).toHaveBeenCalledWith('{"alarms":[],"worst":"normal"}', expect.any(Number))
  })

  it('remembers the pumps seed for a reader that mounts later', async () => {
    const { subscribeTelemetry } = await loadModule()
    subscribeTelemetry('vessel-state', vi.fn())
    act(() => { instances[0].emitMessage('pumps-state', '{"pumps":[],"error":""}') })

    const late = vi.fn()
    subscribeTelemetry('pumps-state', late)
    expect(late).toHaveBeenCalledWith('{"pumps":[],"error":""}', expect.any(Number))
  })

  it('keeps remembering a seeded event after its last listener leaves', async () => {
    const { subscribeTelemetry } = await loadModule()
    subscribeTelemetry('vessel-state', vi.fn())
    const first = subscribeTelemetry('alarms', vi.fn())
    act(() => { instances[0].emitMessage('alarms', '{"n":1}') })
    first()
    act(() => { instances[0].emitMessage('alarms', '{"n":2}') })

    const late = vi.fn()
    subscribeTelemetry('alarms', late)
    expect(late).toHaveBeenCalledWith('{"n":2}', expect.any(Number))
  })

  it('sends nothing to a late listener when the event has not been heard', async () => {
    const { subscribeTelemetry } = await loadModule()
    subscribeTelemetry('vessel-state', vi.fn())
    act(() => { instances[0].emitMessage('vessel-state', '{"a":1}') })
    const late = vi.fn()
    subscribeTelemetry('alarms', late)
    expect(late).not.toHaveBeenCalled()
  })

  it.each([
    ['a permanent close', (es: FakeEventSource) => es.emitError(FakeEventSource.CLOSED)],
    ['a transport drop the browser retries', (es: FakeEventSource) => es.emitError(FakeEventSource.CONNECTING)],
  ])('forgets every remembered frame after %s', async (_name, fail) => {
    const { subscribeTelemetry } = await loadModule()
    subscribeTelemetry('vessel-state', vi.fn())
    act(() => { instances[0].emitMessage('alarms', '{"n":1}'); instances[0].emitMessage('vessel-state', '{"a":1}') })

    act(() => { fail(instances[0]) })

    const lateAlarms = vi.fn()
    const lateState = vi.fn()
    subscribeTelemetry('alarms', lateAlarms)
    subscribeTelemetry('vessel-state', lateState)
    expect(lateAlarms).not.toHaveBeenCalled()
    expect(lateState).not.toHaveBeenCalled()
  })

  it('gives a listener after a reconnect only what the new connection sent', async () => {
    const { subscribeTelemetry } = await loadModule()
    subscribeTelemetry('vessel-state', vi.fn())
    act(() => { instances[0].emitMessage('alarms', '{"n":"before"}') })
    act(() => { instances[0].emitError(FakeEventSource.CLOSED) })
    act(() => { vi.advanceTimersByTime(1_000) })
    expect(instances).toHaveLength(2)

    const duringOutage = vi.fn()
    subscribeTelemetry('alarms', duringOutage)
    expect(duringOutage).not.toHaveBeenCalled()

    act(() => { instances[1].emitMessage('alarms', '{"n":"seed"}') })
    expect(duringOutage).toHaveBeenCalledWith('{"n":"seed"}', expect.any(Number))

    const after = vi.fn()
    subscribeTelemetry('alarms', after)
    expect(after).toHaveBeenCalledWith('{"n":"seed"}', expect.any(Number))
  })

  it('forgets everything when the last subscriber leaves', async () => {
    const { subscribeTelemetry } = await loadModule()
    const unsubscribe = subscribeTelemetry('alarms', vi.fn())
    act(() => { instances[0].emitMessage('alarms', '{"n":1}') })
    unsubscribe()

    subscribeTelemetry('vessel-state', vi.fn())
    const late = vi.fn()
    subscribeTelemetry('alarms', late)
    expect(late).not.toHaveBeenCalled()
  })

  it('tells a listener when each payload arrived: now for a live frame, the stored arrival for a replay', async () => {
    const { subscribeTelemetry } = await loadModule()
    const live = vi.fn()
    subscribeTelemetry('alarms', live)
    const arrival = performance.now()
    act(() => { instances[0].emitMessage('alarms', '{"n":1}') })
    expect(live).toHaveBeenCalledWith('{"n":1}', arrival)

    for (let i = 0; i < 10; i++) act(() => { vi.advanceTimersByTime(30_000); instances[0].emitMessage('heartbeat', '{}') })
    const late = vi.fn()
    subscribeTelemetry('alarms', late)
    expect(late).toHaveBeenCalledWith('{"n":1}', arrival)
  })
})
