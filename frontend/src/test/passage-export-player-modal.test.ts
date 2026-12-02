import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { PLAYER_SOURCE, type ExportInput } from '@/lib/passage-export'
import { EXPORT_PHOTO_PREFIX } from '@/lib/passage-export-signs'
import type { ReplaySign } from '@/lib/replay-signs'

import { FakeMap, T0, INTRO_AND_A_BIT_MS, fullInput, lib, markup, resetFakes, useClock } from './export-player-harness'

// The card opened from a map button: the built player's initModal wires the
// launcher, builds the map on the first open, plays at once, and stops with the
// dialog. MapLibre is the harness's recorder.

let driver: ReturnType<typeof useClock>

// Not every DOM test environment implements <dialog>; this stands in for the
// parts the player uses.
function polyfillDialog() {
  const proto = HTMLDialogElement.prototype as unknown as Record<string, unknown>
  proto.showModal = function (this: HTMLDialogElement) { this.setAttribute('open', '') }
  proto.close = function (this: HTMLDialogElement) {
    if (!this.hasAttribute('open')) return
    this.removeAttribute('open')
    this.dispatchEvent(new Event('close'))
  }
}

function mountModal(input: Partial<ExportInput> = {}, maplibre: unknown = lib) {
  document.body.innerHTML = markup(fullInput({ modal: true, ...input }))
  const initModal = new Function(`${PLAYER_SOURCE}\nreturn HcPlayer.initModal`)() as (id: string, maplibre: unknown, doc: Document) => unknown
  initModal('hcp-t', maplibre, document)
  return {
    launch: document.getElementById('hcp-t-launch') as HTMLElement,
    dialog: document.getElementById('hcp-t-dialog') as HTMLDialogElement,
    root: document.getElementById('hcp-t') as HTMLElement,
    close: document.querySelector('[aria-label="Close"]') as HTMLElement,
  }
}

beforeEach(() => {
  resetFakes()
  driver = useClock()
  polyfillDialog()
  vi.spyOn(console, 'error').mockImplementation(() => {})
})
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); document.body.innerHTML = '' })

describe('the card opened from a map button', () => {
  it('builds no map until the button is pressed', () => {
    const { dialog } = mountModal()
    expect(FakeMap.all).toHaveLength(0)
    expect(dialog.hasAttribute('open')).toBe(false)
  })

  it('opens the dialog, builds the map once with no cooperative gestures, and plays at once', () => {
    const { launch, dialog, root } = mountModal()
    launch.click()
    expect(dialog.hasAttribute('open')).toBe(true)
    expect(FakeMap.all).toHaveLength(1)
    const map = FakeMap.last
    expect(map.options.cooperativeGestures).toBe(false)
    // Not loaded yet: the start waits for the style, as a Play press does.
    expect(root.className).toContain('hcp-flying')
    map.fire('style.load')
    driver.advance(INTRO_AND_A_BIT_MS)
    expect(root.className).toContain('hcp-playing')
  })

  it('pauses when the dialog closes, from the close button, Esc or the backdrop', () => {
    const { launch, dialog, root, close } = mountModal()
    launch.click()
    FakeMap.last.fire('style.load')
    driver.advance(INTRO_AND_A_BIT_MS)
    driver.advance(1000)
    expect(root.className).toContain('hcp-playing')
    close.click()
    expect(dialog.hasAttribute('open')).toBe(false)
    expect(root.className).toContain('hcp-paused')
    expect((root.querySelector('.hcp-btn-label') as HTMLElement).textContent).toBe('Resume')

    launch.click()
    driver.advance(1000)
    expect(root.className).not.toContain('hcp-paused')
    dialog.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true }))
    dialog.dispatchEvent(new MouseEvent('click', { bubbles: true })) // a click on the backdrop lands on the dialog itself
    expect(dialog.hasAttribute('open')).toBe(false)
    expect(root.className).toContain('hcp-paused')

    launch.click()
    dialog.close() // Esc closes it the same way
    expect(root.className).toContain('hcp-paused')
  })

  it('does not close for a click inside the card', () => {
    const { launch, dialog, root } = mountModal()
    launch.click()
    root.dispatchEvent(new MouseEvent('click', { bubbles: true }))
    expect(dialog.hasAttribute('open')).toBe(true)
  })

  it('opens again on the same map, resized, and plays on from where it stopped', () => {
    const { launch, dialog, root, close } = mountModal()
    launch.click()
    const map = FakeMap.last
    map.fire('style.load')
    driver.advance(INTRO_AND_A_BIT_MS)
    driver.advance(2000)
    close.click()
    const resizes = map.calls.filter(([k]) => k === 'resize').length
    launch.click()
    expect(dialog.hasAttribute('open')).toBe(true)
    expect(FakeMap.all).toHaveLength(1) // no second map
    expect(map.calls.filter(([k]) => k === 'resize').length).toBe(resizes + 1)
    expect(root.className).toContain('hcp-playing')
    expect(root.className).not.toContain('hcp-paused')
  })

  it('leaves a replay that had ended at its end', () => {
    const { launch, root, close } = mountModal()
    launch.click()
    FakeMap.last.fire('style.load')
    driver.advance(INTRO_AND_A_BIT_MS)
    driver.advance(60_000)
    expect(root.className).toContain('hcp-done')
    close.click()
    launch.click()
    expect(root.className).toContain('hcp-done')
    expect((root.querySelector('.hcp-btn-label') as HTMLElement).textContent).toBe('Replay')
  })

  it('plays again from the start when it closed during the opening move', () => {
    const { launch, root, close } = mountModal()
    launch.click()
    FakeMap.last.fire('style.load')
    driver.advance(500)
    expect(root.className).toContain('hcp-flying')
    close.click()
    launch.click()
    driver.advance(INTRO_AND_A_BIT_MS)
    expect(root.className).toContain('hcp-playing')
  })

  it('stays open when a drag that began on the map ends on the backdrop', () => {
    const { launch, dialog, root } = mountModal()
    launch.click()
    root.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true }))
    dialog.dispatchEvent(new MouseEvent('click', { bubbles: true })) // the click of a drag lands on the common ancestor
    expect(dialog.hasAttribute('open')).toBe(true)
  })

  it('closes when the press and the click are both on the backdrop', () => {
    const { launch, dialog } = mountModal()
    launch.click()
    dialog.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true }))
    dialog.dispatchEvent(new MouseEvent('click', { bubbles: true }))
    expect(dialog.hasAttribute('open')).toBe(false)
  })

  it('closes an open sign photo with the dialog, so Tab works on the page again', () => {
    const sign: ReplaySign = {
      id: 'a', t_ms: (T0 + 600) * 1000, title: 'Whale', note: 'Off the bow', document_id: null, photo_url: '/api/documents/a/content',
      visibility: 'passing', show_s: 4, starts_leg: false, photo_moment: false,
    }
    const { launch, dialog, root, close } = mountModal({ signs: [sign], photos: new Map([['a', `${EXPORT_PHOTO_PREFIX}QUJD`]]) })
    launch.click()
    FakeMap.last.fire('style.load')
    driver.advance(INTRO_AND_A_BIT_MS)
    driver.advance(5200)
    ;(root.querySelector('.hcp-btn') as HTMLElement).click() // pause, so a photo can open
    ;(root.querySelector('.hcp-sign-photo') as HTMLElement).click()
    const overlay = root.querySelector('[role="dialog"]') as HTMLElement
    expect(overlay.hidden).toBe(false)
    close.click()
    expect(dialog.hasAttribute('open')).toBe(false)
    expect(overlay.hidden).toBe(true)
    const tab = new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true })
    document.dispatchEvent(tab)
    expect(tab.defaultPrevented).toBe(false)
  })

  it('shows the map error once and does not set up again when the map cannot be made', () => {
    let tries = 0
    const broken = { ...lib, Map: class { constructor() { tries++; throw new Error('no webgl') } } }
    const { launch, dialog, root } = mountModal({}, broken)
    launch.click()
    const err = root.querySelector('.hcp-error') as HTMLElement
    expect(err.hidden).toBe(false)
    expect(err.textContent).toBe('The map could not load. Check your connection and reload the page.')
    expect((root.querySelector('.hcp-btn') as HTMLElement).hidden).toBe(true)
    expect(console.error).toHaveBeenCalled()
    expect(tries).toBe(1)
    dialog.close()
    launch.click()
    expect(dialog.hasAttribute('open')).toBe(true)
    expect(tries).toBe(1)
  })

  it('keeps the Play button working inside the dialog', () => {
    const { launch, root } = mountModal()
    launch.click()
    FakeMap.last.fire('style.load')
    driver.advance(INTRO_AND_A_BIT_MS)
    ;(root.querySelector('.hcp-btn') as HTMLElement).click()
    expect(root.className).toContain('hcp-paused')
    ;(root.querySelector('.hcp-btn') as HTMLElement).click()
    expect(root.className).not.toContain('hcp-paused')
  })
})
