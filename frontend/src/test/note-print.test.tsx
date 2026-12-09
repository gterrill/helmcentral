import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'

import { NotePrintButton } from '@/components/documents/note-print'

// Export PDF lays the note out for print and opens the browser's print sheet;
// the operator picks Save as PDF there. jsdom cannot print or paginate, so
// this pins what it can: what is mounted for the print rules to show, when
// window.print runs, and that the page title and the print root are put back.
// The layout itself (tick boxes, two columns, A4 margins) is CSS in index.css.

const printRoot = () => document.querySelector('.note-print-root')

let print: ReturnType<typeof vi.fn>

beforeEach(() => {
  print = vi.fn()
  vi.stubGlobal('print', print)
  document.title = 'Helmcentral'
})

afterEach(() => {
  vi.unstubAllGlobals()
  document.title = ''
})

function afterPrint() {
  act(() => { window.dispatchEvent(new Event('afterprint')) })
}

describe('NotePrintButton', () => {
  it('is disabled until the note body has loaded', () => {
    render(<NotePrintButton title="Departure Checklist" body={null} />)
    expect(screen.getByRole('button', { name: 'Export PDF' })).toBeDisabled()
  })

  it('mounts the note under a print root with its title and items, then prints', async () => {
    render(<NotePrintButton title="Departure Checklist" body={'- [ ] Seacocks open\n- [ ] Check bilge\n'} />)
    expect(printRoot()).toBeNull()

    fireEvent.click(screen.getByRole('button', { name: 'Export PDF' }))

    await waitFor(() => expect(print).toHaveBeenCalledTimes(1))
    const root = printRoot() as HTMLElement
    expect(root.parentElement).toBe(document.body)
    expect(root.querySelector('h1')).toHaveTextContent('Departure Checklist')
    const items = Array.from(root.querySelectorAll('li'))
    expect(items.map((li) => li.textContent?.trim())).toEqual(['Seacocks open', 'Check bilge'])
    expect(items.every((li) => li.querySelector('input[type="checkbox"]'))).toBe(true)
  })

  it('names the page after the note while printing and puts the title back afterwards', async () => {
    let titleAtPrint = ''
    print.mockImplementation(() => { titleAtPrint = document.title })
    render(<NotePrintButton title="Departure Checklist" body={'- [ ] Seacocks open\n'} />)

    fireEvent.click(screen.getByRole('button', { name: 'Export PDF' }))
    await waitFor(() => expect(print).toHaveBeenCalled())
    expect(titleAtPrint).toBe('Departure Checklist')

    afterPrint()
    expect(document.title).toBe('Helmcentral')
  })

  it('removes the print root after printing', async () => {
    render(<NotePrintButton title="Departure Checklist" body={'- [ ] Seacocks open\n'} />)

    fireEvent.click(screen.getByRole('button', { name: 'Export PDF' }))
    await waitFor(() => expect(print).toHaveBeenCalled())
    expect(printRoot()).not.toBeNull()

    afterPrint()
    expect(printRoot()).toBeNull()
  })

  it('can be exported a second time', async () => {
    render(<NotePrintButton title="Departure Checklist" body={'- [ ] Seacocks open\n'} />)

    fireEvent.click(screen.getByRole('button', { name: 'Export PDF' }))
    await waitFor(() => expect(print).toHaveBeenCalledTimes(1))
    afterPrint()

    fireEvent.click(screen.getByRole('button', { name: 'Export PDF' }))
    await waitFor(() => expect(print).toHaveBeenCalledTimes(2))
  })

  // Some browsers never fire afterprint (or fire it only after the sheet is
  // dismissed on another turn); the button must not be left dead.
  describe('when afterprint never fires', () => {
    const printRoots = () => document.querySelectorAll('[data-print-root]')

    it('enables the button again once window.print has returned', async () => {
      render(<NotePrintButton title="Departure Checklist" body={'- [ ] Seacocks open\n'} />)

      fireEvent.click(screen.getByRole('button', { name: 'Export PDF' }))

      await waitFor(() => expect(print).toHaveBeenCalledTimes(1))
      await waitFor(() => expect(screen.getByRole('button', { name: 'Export PDF' })).toBeEnabled())
    })

    it('a second export leaves exactly one print root', async () => {
      render(<NotePrintButton title="Departure Checklist" body={'- [ ] Seacocks open\n'} />)

      fireEvent.click(screen.getByRole('button', { name: 'Export PDF' }))
      await waitFor(() => expect(screen.getByRole('button', { name: 'Export PDF' })).toBeEnabled())
      expect(printRoots()).toHaveLength(1)

      fireEvent.click(screen.getByRole('button', { name: 'Export PDF' }))
      await waitFor(() => expect(print).toHaveBeenCalledTimes(2))
      await waitFor(() => expect(screen.getByRole('button', { name: 'Export PDF' })).toBeEnabled())

      expect(printRoots()).toHaveLength(1)
      expect(document.title).toBe('Departure Checklist')
    })

    it('puts the page title back when the button goes away', async () => {
      const { unmount } = render(<NotePrintButton title="Departure Checklist" body={'- [ ] Seacocks open\n'} />)

      fireEvent.click(screen.getByRole('button', { name: 'Export PDF' }))
      await waitFor(() => expect(screen.getByRole('button', { name: 'Export PDF' })).toBeEnabled())
      expect(document.title).toBe('Departure Checklist')

      unmount()

      expect(document.title).toBe('Helmcentral')
      expect(printRoots()).toHaveLength(0)
    })

    it('still cleans up on afterprint when it does arrive later', async () => {
      render(<NotePrintButton title="Departure Checklist" body={'- [ ] Seacocks open\n'} />)

      fireEvent.click(screen.getByRole('button', { name: 'Export PDF' }))
      await waitFor(() => expect(screen.getByRole('button', { name: 'Export PDF' })).toBeEnabled())
      afterPrint()

      expect(printRoots()).toHaveLength(0)
      expect(document.title).toBe('Helmcentral')
    })

    it('cleans up at once when afterprint fires inside window.print', async () => {
      print.mockImplementation(() => { window.dispatchEvent(new Event('afterprint')) })
      render(<NotePrintButton title="Departure Checklist" body={'- [ ] Seacocks open\n'} />)

      fireEvent.click(screen.getByRole('button', { name: 'Export PDF' }))

      await waitFor(() => expect(print).toHaveBeenCalledTimes(1))
      await waitFor(() => expect(printRoots()).toHaveLength(0))
      expect(document.title).toBe('Helmcentral')
      expect(screen.getByRole('button', { name: 'Export PDF' })).toBeEnabled()
    })
  })

  describe('with a picture in the note', () => {
    const body = 'Engine bay\n\n![Fuel manifold](hc-doc:0f3b1c2e-8a4d-4f21-9c33-1d2e3f4a5b6c)\n'
    let complete = false

    beforeEach(() => {
      complete = false
      Object.defineProperty(HTMLImageElement.prototype, 'complete', { configurable: true, get: () => complete })
    })
    afterEach(() => {
      Reflect.deleteProperty(HTMLImageElement.prototype, 'complete')
    })

    it('waits for the picture to load before opening the print sheet', async () => {
      render(<NotePrintButton title="Engine bay" body={body} />)
      fireEvent.click(screen.getByRole('button', { name: 'Export PDF' }))

      const img = await waitFor(() => {
        const found = printRoot()?.querySelector('img')
        if (!found) throw new Error('picture not mounted yet')
        return found
      })
      // Give a premature print a chance to happen.
      await new Promise((resolve) => setTimeout(resolve, 50))
      expect(print).not.toHaveBeenCalled()

      complete = true
      act(() => { img.dispatchEvent(new Event('load')) })

      await waitFor(() => expect(print).toHaveBeenCalledTimes(1))
    })

    it('does not print once the button has gone while a picture was still loading', async () => {
      const { unmount } = render(<NotePrintButton title="Engine bay" body={body} />)
      fireEvent.click(screen.getByRole('button', { name: 'Export PDF' }))
      const img = await waitFor(() => {
        const found = printRoot()?.querySelector('img')
        if (!found) throw new Error('picture not mounted yet')
        return found
      })

      unmount()
      complete = true
      img.dispatchEvent(new Event('load'))
      await new Promise((resolve) => setTimeout(resolve, 50))

      expect(print).not.toHaveBeenCalled()
      expect(printRoot()).toBeNull()
    })

    it('does not hang on a picture that fails to load', async () => {
      render(<NotePrintButton title="Engine bay" body={body} />)
      fireEvent.click(screen.getByRole('button', { name: 'Export PDF' }))

      const img = await waitFor(() => {
        const found = printRoot()?.querySelector('img')
        if (!found) throw new Error('picture not mounted yet')
        return found
      })
      act(() => { img.dispatchEvent(new Event('error')) })

      await waitFor(() => expect(print).toHaveBeenCalledTimes(1))
    })
  })
})
