/**
 * The Forecast page's chunk. React.lazy shows its fallback on a first render
 * even when the import has resolved, which a view transition would grow into,
 * so a loaded page renders directly. The tests run in order: the loaded module
 * is remembered for the life of the file.
 */
import { act, render, screen } from '@testing-library/react'
import { Suspense, useEffect } from 'react'
import { describe, expect, it, vi } from 'vitest'

import { isForecastPageLoaded, LiveForecastPage, prefetchForecastPage } from '@/components/live-drawers'

const chunk = vi.hoisted(() => {
  let release!: () => void
  const gate = new Promise<void>((resolve) => { release = resolve })
  return { gate, release: () => release(), mounts: 0 }
})

vi.mock('@/components/forecast-page', async () => {
  await chunk.gate
  return {
    ForecastPage: () => {
      useEffect(() => { chunk.mounts += 1 }, [])
      return <p>forecast page</p>
    },
  }
})

vi.stubGlobal('fetch', vi.fn(async () => ({ ok: false, status: 500, json: async () => ({}) })))

const page = (canWrite: boolean) => (
  <Suspense fallback={<p>loading</p>}>
    <LiveForecastPage canWrite={canWrite} unit="metric" />
  </Suspense>
)

describe('LiveForecastPage and its chunk', () => {
  it('shows the fallback while the chunk loads, then the page, mounted once', async () => {
    expect(isForecastPageLoaded()).toBe(false)
    const view = render(page(true))
    expect(screen.getByText('loading')).toBeInTheDocument()

    await act(async () => { chunk.release() })
    expect(await screen.findByText('forecast page')).toBeInTheDocument()
    expect(isForecastPageLoaded()).toBe(true)

    view.rerender(page(false))
    expect(chunk.mounts).toBe(1)
  })

  it('renders a loaded page at once, with no fallback', () => {
    prefetchForecastPage()
    render(page(true))
    expect(screen.queryByText('loading')).toBeNull()
    expect(screen.getByText('forecast page')).toBeInTheDocument()
  })
})
