import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, test, vi } from 'vitest'

import { useRain } from '@/hooks/use-rain'
import * as fixtures from './fixtures/rain'

function serve(body: unknown, status = 200) {
  const fetch = vi.fn(async () => ({ ok: status < 300, status, json: async () => structuredClone(body) }))
  vi.stubGlobal('fetch', fetch)
  return fetch
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('useRain', () => {
  test('two readers share one request for /api/rain', async () => {
    const fetch = serve(fixtures.raining)
    const { result } = renderHook(() => [useRain(), useRain()])

    await waitFor(() => expect(result.current[0].rain?.answer.headline).toBe('Rain until 3.40 AM'))
    expect(result.current[1].rain?.answer.headline).toBe('Rain until 3.40 AM')
    expect(result.current[0].error).toBeNull()
    expect(fetch).toHaveBeenCalledTimes(1)
    expect(String((fetch.mock.calls[0] as unknown[])[0])).toContain('/api/rain')
  })

  test.each([
    'coming', 'dryShowerNearby', 'noCover', 'oldPicture', 'unreachable', 'loadingRadar', 'nowcastBars',
  ] as const)('reads the %s answer', async (name) => {
    serve(fixtures[name])
    const { result } = renderHook(() => useRain())

    await waitFor(() => expect(result.current.rain).not.toBeNull())
    expect(result.current.error).toBeNull()
    expect(result.current.rain).toEqual(fixtures[name])
  })

  const { raining, nowcastBars } = fixtures
  const barsWith = (point: object) => ({
    ...nowcastBars,
    bars: { step_minutes: 15, points: [{ ...nowcastBars.bars!.points[0], ...point }] },
  })

  test('reads -1 in a bar as no chance reported', async () => {
    serve(barsWith({ chance_pct: -1 }))
    const { result } = renderHook(() => useRain())

    await waitFor(() => expect(result.current.rain).not.toBeNull())
    expect(result.current.rain!.bars!.points[0].chance_pct).toBeNull()
  })

  test('says which part of an answer it could not read, once', async () => {
    serve({ ...raining, radar: { ...raining.radar, state: 'fine' } })
    const { result } = renderHook(() => useRain())

    await waitFor(() => expect(result.current.error).toBe('unexpected answer (radar.state)'))
  })

  test.each([
    ['no answer block', fixtures.malformed],
    ['no detail', { ...raining, answer: { headline: 'Rain' } }],
    ['no headline', { ...raining, answer: { ...raining.answer, headline: '' } }],
    ['no map id', { ...raining, radar: { ...raining.radar, base: undefined } }],
    ['a bar with no level', barsWith({ level: undefined })],
    ['a bar above heavy', barsWith({ level: 4 })],
    ['a null list', { ...raining, radar: { ...raining.radar, ahead: null } }],
    ['an unknown radar state', { ...raining, radar: { ...raining.radar, state: 'fine' } }],
    ['pictures with no position for now', { ...raining, radar: { ...raining.radar, now: null } }],
    ['pictures with no frames', { ...raining, radar: { ...raining.radar, frames: [] } }],
    ['a frame with a bad time', { ...raining, radar: { ...raining.radar, frames: [{ id: 'f', time: 'soon', level_here: 0 }] } }],
    ['bars with no step', { ...raining, bars: { step_minutes: 0, points: [] } }],
  ])('a payload with %s is an error, never read as dry', async (_, body) => {
    serve(body)
    const { result } = renderHook(() => useRain())

    await waitFor(() => expect(result.current.error).toMatch(/^unexpected answer \(/))
    expect(result.current.rain).toBeNull()
  })

  test('a failed request is an error in the server\'s words', async () => {
    serve({ error: 'rain is switched off' }, 500)
    const { result } = renderHook(() => useRain())

    await waitFor(() => expect(result.current.error).toBe('rain is switched off'))
  })

  const { loadingRadar } = fixtures
  test.each([
    ['radar pictures are on the way', loadingRadar, 5_000],
    ['the map is still being built', { ...raining, radar: { ...raining.radar, base: null } }, 5_000],
    ['the boat has no position yet', { ...fixtures.unreachable, radar: { ...fixtures.unreachable.radar, state: 'no_position' } }, 5_000],
    ['everything is in', raining, 60_000],
    ['there is no picture to wait for', fixtures.unreachable, 60_000],
  ])('asks again in good time when %s', async (_, body, after) => {
    vi.useFakeTimers()
    const fetch = serve(body)
    renderHook(() => [useRain(), useRain()])
    await act(async () => { await vi.advanceTimersByTimeAsync(0) })
    expect(fetch).toHaveBeenCalledTimes(1)

    await act(async () => { await vi.advanceTimersByTimeAsync(after - 1) })
    expect(fetch).toHaveBeenCalledTimes(1)
    await act(async () => { await vi.advanceTimersByTimeAsync(1) })
    expect(fetch).toHaveBeenCalledTimes(2)
    vi.useRealTimers()
  })
})
