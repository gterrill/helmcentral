import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

import { WidgetHost, type WidgetHostProps } from '@/components/widget-host'

vi.mock('@/components/floorplan-tile', () => ({
  LiveFloorplanTile: ({ night, readOnly, interactive, onOpenSecuritySettings }: { night: boolean; readOnly?: boolean; interactive?: boolean; onOpenSecuritySettings?: () => void }) => (
    <div>
      {night ? 'night picture' : 'day picture'}
      {interactive && <span>pumps tappable</span>}
      {readOnly && <span>view only</span>}
      {onOpenSecuritySettings && <button type="button" onClick={onOpenSecuritySettings}>settings</button>}
    </div>
  ),
}))

const props = {
  widget: { i: 'floorplan:a', id: 'floorplan:a', x: 0, y: 0, w: 12, h: 14, floorplan: { plan_id: 'plan-1', readings: [] } },
  editing: false,
  interactive: true,
  distanceUnits: 'metric',
  readOnly: false,
  ctx: { items: [], profiles: {}, sources: {} },
  showAnchorImagery: false,
  actions: { onConfigure: () => {} },
} as unknown as Omit<WidgetHostProps, 'isDarkTheme' | 'forceDark'>

describe('what the floorplan needs for the security switch', () => {
  it('passes whether the session may write, and the way to Settings', () => {
    const onOpenSecuritySettings = vi.fn()
    render(<WidgetHost {...props} isDarkTheme={false} forceDark={false} readOnly actions={{ ...props.actions, onOpenSecuritySettings }} />)
    expect(screen.getByText('view only')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'settings' }))
    expect(onOpenSecuritySettings).toHaveBeenCalled()
  })
})

describe('which floorplan picture a page shows', () => {
  // The wall display reaches the tile as isDarkTheme: the shell sets it there.
  it.each([
    ['light theme', false, false, 'day picture'],
    ['dark theme and the wall display', true, false, 'night picture'],
    ['instrument skin on the light theme', false, true, 'night picture'],
  ])('%s', (_name, isDarkTheme, forceDark, expected) => {
    render(<WidgetHost {...props} isDarkTheme={isDarkTheme} forceDark={forceDark} />)
    expect(screen.getByText(expected)).toBeInTheDocument()
  })
})

describe('whether a tank on the floorplan opens its pumps', () => {
  it.each([
    ['a page someone is at', true, false, true],
    ['a wall display', false, false, false],
    ['a layout being edited', true, true, false],
  ])('%s', (_name, interactive, editing, tappable) => {
    render(<WidgetHost {...props} isDarkTheme={false} forceDark={false} interactive={interactive} editing={editing} />)
    expect(screen.queryByText('pumps tappable') !== null).toBe(tappable)
  })
})
