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

const SOURCE = { js: 'http://127.0.0.1:9/maplibre-gl.js', jsSri: 'sha384-js', css: 'http://127.0.0.1:9/maplibre-gl.css', cssSri: 'sha384-css' }
type InitModal = (id: string, source: typeof SOURCE, doc: Document) => unknown
const win = window as unknown as { maplibregl?: unknown }

function wire(id: string) {
  const initModal = new Function(`${PLAYER_SOURCE}\nreturn HcPlayer.initModal`)() as InitModal
  initModal(id, SOURCE, document)
}

/** MapLibre already on the page, as when the theme or an inline card loaded it. */
function mountModal(input: Partial<ExportInput> = {}, maplibre: unknown = lib) {
  win.maplibregl = maplibre
  return mountUnloaded(input)
}

/** MapLibre not on the page: the first press has to fetch it. */
function mountUnloaded(input: Partial<ExportInput> = {}) {
  document.body.innerHTML = markup(fullInput({ modal: true, ...input }))
  wire('hcp-t')
  return {
    launch: document.getElementById('hcp-t-launch') as HTMLElement,
    dialog: document.getElementById('hcp-t-dialog') as HTMLDialogElement,
    root: document.getElementById('hcp-t') as HTMLElement,
    close: document.querySelector('[aria-label="Close"]') as HTMLElement,
  }
}

const settings = () => (window as unknown as { happyDOM: { settings: Record<string, boolean> } }).happyDOM.settings
let savedSettings: Record<string, boolean> = {}

beforeEach(() => {
  // happy-dom answers a script it may not load with an immediate error event. These tests fire load and
  // error themselves, so a script the page adds is made one the DOM does not try to fetch.
  const make = document.createElement.bind(document)
  vi.spyOn(document, 'createElement').mockImplementation(((tag: string) => {
    const el = make(tag)
    if (tag === 'script') (el as HTMLScriptElement).type = 'text/plain'
    return el
  }) as typeof document.createElement)
  savedSettings = { disableCSSFileLoading: settings().disableCSSFileLoading, handleDisabledFileLoadingAsSuccess: settings().handleDisabledFileLoadingAsSuccess }
  settings().disableCSSFileLoading = true
  settings().handleDisabledFileLoadingAsSuccess = true
  resetFakes()
  driver = useClock()
  polyfillDialog()
  vi.spyOn(console, 'error').mockImplementation(() => {})
})
afterEach(() => {
  vi.restoreAllMocks(); vi.unstubAllGlobals(); document.body.innerHTML = ''
  document.head.querySelectorAll('script, link').forEach((e) => e.remove())
  delete win.maplibregl
  Object.assign(settings(), savedSettings)
})

const scripts = () => Array.from(document.head.querySelectorAll('script[src]'))
const links = () => Array.from(document.head.querySelectorAll('link[rel="stylesheet"]'))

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

describe('MapLibre loaded on the first press', () => {
  const notice = (root: HTMLElement) => root.querySelector('.hcp-notice') as HTMLElement

  it('adds no script or stylesheet before the press', () => {
    mountUnloaded()
    expect(scripts()).toHaveLength(0)
    expect(links()).toHaveLength(0)
  })

  it('adds the script and stylesheet with their hashes on the first press, and builds nothing until the script loads', () => {
    const { launch, dialog, root } = mountUnloaded()
    launch.click()
    expect(dialog.hasAttribute('open')).toBe(true)
    expect(scripts()).toHaveLength(1)
    const script = scripts()[0] as HTMLScriptElement
    expect(script.getAttribute('src')).toBe(SOURCE.js)
    expect(script.integrity).toBe(SOURCE.jsSri)
    expect(script.crossOrigin).toBe('anonymous')
    expect(links()).toHaveLength(1)
    const link = links()[0] as HTMLLinkElement
    expect(link.getAttribute('href')).toBe(SOURCE.css)
    expect(link.integrity).toBe(SOURCE.cssSri)
    expect(link.crossOrigin).toBe('anonymous')
    expect(FakeMap.all).toHaveLength(0)
    // Not blank meanwhile: the title and dates are in, and a plain status says what is happening.
    expect((root.querySelector('.hcp-title') as HTMLElement).textContent).toBe('Out')
    expect((root.querySelector('.hcp-dates') as HTMLElement).textContent).not.toBe('')
    expect(notice(root).hidden).toBe(false)
    expect(notice(root).textContent).toBe('Loading the map')

    win.maplibregl = lib
    script.dispatchEvent(new Event('load'))
    return Promise.resolve().then(() => {
      expect(FakeMap.all).toHaveLength(1)
      expect(notice(root).hidden).toBe(true)
      expect(notice(root).textContent).toBe('')
      FakeMap.last.fire('style.load')
      driver.advance(INTRO_AND_A_BIT_MS)
      expect(root.className).toContain('hcp-playing')
    })
  })

  it('shares one load between two launchers', async () => {
    const a = mountUnloaded()
    document.body.insertAdjacentHTML('beforeend', markup(fullInput({ modal: true }, 'hcp-u')))
    wire('hcp-u')
    a.launch.click()
    ;(document.getElementById('hcp-u-launch') as HTMLElement).click()
    expect(scripts()).toHaveLength(1)
    expect(links()).toHaveLength(1)
    win.maplibregl = lib
    scripts()[0].dispatchEvent(new Event('load'))
    await Promise.resolve()
    expect(FakeMap.all).toHaveLength(2)
  })

  it('shows the map error at once for a script already on the page that left no MapLibre', async () => {
    const existing = document.createElement('script')
    existing.src = SOURCE.js
    document.head.appendChild(existing)
    const { launch, root } = mountUnloaded()
    launch.click()
    await Promise.resolve()
    await Promise.resolve()
    expect(scripts()).toHaveLength(1)
    expect((root.querySelector('.hcp-error') as HTMLElement).hidden).toBe(false)
    expect(console.error).toHaveBeenCalled()
    expect(FakeMap.all).toHaveLength(0)
  })

  it('shows the map error, not a blank dialog, when the card data is malformed', () => {
    const { launch, root } = mountUnloaded()
    ;(document.getElementById('hcp-t-data') as HTMLElement).textContent = '{not json'
    launch.click()
    expect((root.querySelector('.hcp-error') as HTMLElement).hidden).toBe(false)
    expect((root.querySelector('.hcp-error') as HTMLElement).textContent).toBe('The map could not load. Check your connection and reload the page.')
    expect(console.error).toHaveBeenCalled()
  })

  it('says so, and still plays, when the stylesheet fails', async () => {
    const { launch, root } = mountUnloaded()
    launch.click()
    links()[0].dispatchEvent(new Event('error'))
    expect(notice(root).hidden).toBe(false)
    expect(notice(root).textContent).toBe("The map's styles didn't load")
    expect(console.error).toHaveBeenCalled()
    win.maplibregl = lib
    scripts()[0].dispatchEvent(new Event('load'))
    await Promise.resolve()
    expect(FakeMap.all).toHaveLength(1)
    expect(notice(root).textContent).toBe("The map's styles didn't load")
  })

  it('builds no map in a dialog closed before the load, and builds and plays on the next open', async () => {
    const { launch, dialog, root } = mountUnloaded()
    launch.click()
    dialog.close()
    win.maplibregl = lib
    scripts()[0].dispatchEvent(new Event('load'))
    await Promise.resolve()
    expect(FakeMap.all).toHaveLength(0)
    launch.click()
    expect(FakeMap.all).toHaveLength(1)
    expect(root.className).toContain('hcp-flying')
    FakeMap.last.fire('style.load')
    driver.advance(INTRO_AND_A_BIT_MS)
    expect(root.className).toContain('hcp-playing')
  })

  it('uses MapLibre at once, and fetches no script, when the page already has it, adding only the stylesheet it lacks', () => {
    const { launch } = mountModal()
    launch.click()
    expect(scripts()).toHaveLength(0)
    expect(links()).toHaveLength(1)
    expect(links()[0].getAttribute('href')).toBe(SOURCE.css)
    expect(FakeMap.all).toHaveLength(1)
  })

  it('adds no second stylesheet when the page already carries this one', () => {
    const existing = document.createElement('link')
    existing.rel = 'stylesheet'
    existing.setAttribute('href', SOURCE.css)
    document.head.appendChild(existing)
    const { launch } = mountModal()
    launch.click()
    expect(links()).toHaveLength(1)
  })

  it('asks for the stylesheet again on a retry that finds MapLibre already loaded, and says so when that fails too', async () => {
    const { launch, dialog, root } = mountUnloaded()
    launch.click()
    links()[0].dispatchEvent(new Event('error'))
    expect(links()).toHaveLength(0)
    scripts()[0].dispatchEvent(new Event('error'))
    await Promise.resolve()
    await Promise.resolve()
    dialog.close()
    win.maplibregl = lib // another card's load got through, without our stylesheet
    launch.click()
    expect(links()).toHaveLength(1)
    expect(notice(root).hidden).toBe(true)
    links()[0].dispatchEvent(new Event('error'))
    expect(notice(root).hidden).toBe(false)
    expect(notice(root).textContent).toBe("The map's styles didn't load")
    expect(FakeMap.all).toHaveLength(1)
  })

  const settle = async () => { for (let i = 0; i < 4; i++) await Promise.resolve() }
  const ERROR_TEXT = 'The map could not load. Check your connection and reload the page.'

  it('shows the map error and hides Play when the script cannot be fetched, and takes the failed script off the page', async () => {
    const { launch, root } = mountUnloaded()
    launch.click()
    scripts()[0].dispatchEvent(new Event('error'))
    await settle()
    const err = root.querySelector('.hcp-error') as HTMLElement
    expect(err.hidden).toBe(false)
    expect(err.textContent).toBe(ERROR_TEXT)
    expect((root.querySelector('.hcp-btn') as HTMLElement).hidden).toBe(true)
    expect(notice(root).hidden).toBe(true)
    expect(console.error).toHaveBeenCalled()
    expect(scripts()).toHaveLength(0)
  })

  it('tries the fetch again on the next press, with the loading notice and the button back, and builds once it arrives', async () => {
    const { launch, dialog, root } = mountUnloaded()
    launch.click()
    scripts()[0].dispatchEvent(new Event('error'))
    await settle()
    dialog.close()
    launch.click()
    expect(scripts()).toHaveLength(1)
    expect((root.querySelector('.hcp-error') as HTMLElement).hidden).toBe(true)
    expect((root.querySelector('.hcp-btn') as HTMLElement).hidden).toBe(false)
    expect(notice(root).hidden).toBe(false)
    expect(notice(root).textContent).toBe('Loading the map')
    expect(FakeMap.all).toHaveLength(0)
    win.maplibregl = lib
    scripts()[0].dispatchEvent(new Event('load'))
    await settle()
    expect(FakeMap.all).toHaveLength(1)
    expect(notice(root).hidden).toBe(true)
  })

  it('clears the error and brings Play back when a retry finds MapLibre already loaded by another card', async () => {
    const { launch, dialog, root } = mountUnloaded()
    launch.click()
    scripts()[0].dispatchEvent(new Event('error'))
    await settle()
    expect((root.querySelector('.hcp-error') as HTMLElement).hidden).toBe(false)
    win.maplibregl = lib // another card's load got through
    dialog.close()
    launch.click()
    expect((root.querySelector('.hcp-error') as HTMLElement).hidden).toBe(true)
    expect((root.querySelector('.hcp-btn') as HTMLElement).hidden).toBe(false)
    expect(FakeMap.all).toHaveLength(1)
  })

  it('can fail and be tried again more than once', async () => {
    const { launch, dialog, root } = mountUnloaded()
    for (let i = 0; i < 3; i++) {
      launch.click()
      expect(scripts()).toHaveLength(1)
      scripts()[0].dispatchEvent(new Event('error'))
      await settle()
      expect((root.querySelector('.hcp-error') as HTMLElement).hidden).toBe(false)
      dialog.close()
    }
  })

  it('tries again on reopen when the fetch failed while the dialog was closed', async () => {
    const { launch, dialog, root } = mountUnloaded()
    launch.click()
    dialog.close()
    scripts()[0].dispatchEvent(new Event('error'))
    await settle()
    expect(scripts()).toHaveLength(0)
    launch.click()
    expect(scripts()).toHaveLength(1)
    expect((root.querySelector('.hcp-error') as HTMLElement).hidden).toBe(true)
    win.maplibregl = lib
    scripts()[0].dispatchEvent(new Event('load'))
    await settle()
    expect(FakeMap.all).toHaveLength(1)
  })

  it('lets every launcher on the page retry after one failed fetch, sharing the new request', async () => {
    const a = mountUnloaded()
    document.body.insertAdjacentHTML('beforeend', markup(fullInput({ modal: true }, 'hcp-u')))
    wire('hcp-u')
    const bLaunch = document.getElementById('hcp-u-launch') as HTMLElement
    const bDialog = document.getElementById('hcp-u-dialog') as HTMLDialogElement
    a.launch.click()
    bLaunch.click()
    expect(scripts()).toHaveLength(1)
    scripts()[0].dispatchEvent(new Event('error'))
    await settle()
    a.dialog.close()
    bDialog.close()
    a.launch.click()
    bLaunch.click()
    expect(scripts()).toHaveLength(1)
    win.maplibregl = lib
    scripts()[0].dispatchEvent(new Event('load'))
    await settle()
    expect(FakeMap.all).toHaveLength(2)
  })

  it('builds one map when the dialog is closed and reopened while the script is still loading', async () => {
    const { launch, dialog } = mountUnloaded()
    launch.click()
    dialog.close()
    launch.click()
    dialog.close()
    launch.click()
    expect(scripts()).toHaveLength(1)
    win.maplibregl = lib
    scripts()[0].dispatchEvent(new Event('load'))
    await settle()
    expect(FakeMap.all).toHaveLength(1)
    dialog.close()
    launch.click()
    expect(FakeMap.all).toHaveLength(1)
  })

  it('shows the map error, not a hanging dialog, when the script loads but leaves no MapLibre, and does not fetch again', async () => {
    const { launch, dialog, root } = mountUnloaded()
    launch.click()
    scripts()[0].dispatchEvent(new Event('load'))
    await settle()
    expect((root.querySelector('.hcp-error') as HTMLElement).hidden).toBe(false)
    expect(notice(root).hidden).toBe(true)
    expect(console.error).toHaveBeenCalled()
    dialog.close()
    launch.click()
    // The same script stays, and nothing new is asked for.
    expect(scripts()).toHaveLength(1)
    expect((root.querySelector('.hcp-error') as HTMLElement).hidden).toBe(false)
    expect(FakeMap.all).toHaveLength(0)
  })

  it('does not try again for a script on the page that this loader did not make', async () => {
    const existing = document.createElement('script')
    existing.src = SOURCE.js
    document.head.appendChild(existing)
    const { launch, dialog, root } = mountUnloaded()
    launch.click()
    await settle()
    existing.dispatchEvent(new Event('error'))
    dialog.close()
    launch.click()
    await settle()
    expect(scripts()).toHaveLength(1)
    expect(scripts()[0]).toBe(existing)
    expect((root.querySelector('.hcp-error') as HTMLElement).hidden).toBe(false)
  })

})
