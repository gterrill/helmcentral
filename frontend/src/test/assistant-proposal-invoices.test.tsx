import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { useState } from 'react'

import { toast } from 'sonner'

import { AssistantProposalCard } from '@/components/assistant-proposal-card'
import { mapProposal, type AssistantProposal, type ProposalApi } from '@/hooks/use-assistant-conversations'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), warning: vi.fn() } }))

// ADR 0326: a card that logs services from Inbox invoices. The entries are
// saved by Apply; each file is moved after, and says how that went.

type FileApi = NonNullable<NonNullable<ProposalApi['result']>['ops'][number]['files']>[number]

const file = (over: Partial<FileApi> = {}): FileApi => ({
  inbox_id: 'i1',
  filename: 'port.pdf',
  sha256: 'abc',
  status: 'attached',
  document_id: 'd1',
  ...over,
})

const notAttached = (over: Partial<FileApi> = {}) =>
  file({ status: 'not_attached', document_id: undefined, reason: 'the disk is full', ...over })

const description = 'Log a service on Port engine: 5 Oct 2026, by Example Diesel, AUD 1001.50, with port.pdf attached'

function wire(status: ProposalApi['status'], files?: FileApi[]): ProposalApi {
  return {
    id: 'p1',
    message_id: 'm1',
    status,
    ops: [
      {
        type: 'maintenance_log',
        action: 'create',
        description,
        notes: ['Matched by the serial number on the invoice.', 'This is the invoice date. The day the work was done couldn\'t be read.'],
        after: { performed_at: '2026-10-05', who: 'Example Diesel' },
      },
    ],
    result: files && { ops: [{ type: 'maintenance_log', action: 'create', id: 'e1', href: '/inventory/maintenance', files }] },
  }
}

function respond(status: number, body: unknown) {
  return vi.fn().mockResolvedValue({ ok: status >= 200 && status < 300, status, json: async () => body })
}

/** The card as the thread holds it: what Apply answers is what it renders next. */
function Thread({ initial, canWrite = true }: { initial: AssistantProposal; canWrite?: boolean }) {
  const [proposal, setProposal] = useState(initial)
  return <AssistantProposalCard proposal={proposal} canWrite={canWrite} onChange={setProposal} />
}

describe('a proposal card with Inbox invoices', () => {
  afterEach(() => {
    vi.mocked(toast.success).mockClear()
    vi.mocked(toast.warning).mockClear()
    vi.unstubAllGlobals()
  })

  it.each(['pending', 'applied', 'dismissed', 'stale'] as const)('%s: shows each note under the description', (status) => {
    render(<Thread initial={mapProposal(wire(status))} />)

    const note = screen.getByText('Matched by the serial number on the invoice.')
    expect(note).toHaveClass('text-xs', 'text-muted-foreground')
    expect(screen.getByText(/This is the invoice date/)).toBeInTheDocument()
    expect(screen.getByText(description, { exact: false }).compareDocumentPosition(note) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(note.compareDocumentPosition(screen.getByText('Who')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it.each(['pending', 'applied'] as const)('%s: says once, below the changes, what the card leaves out', (status) => {
    const left = ['Not on this card: port.pdf.', 'Not ticked: Port engine · Fuel filters, already done 3 Nov 2026.']
    render(<Thread initial={mapProposal({ ...wire(status), notes: left })} />)

    const changes = screen.getByRole('list')
    for (const text of left) {
      const note = screen.getByText(text)
      expect(note).toHaveClass('text-xs', 'text-muted-foreground')
      expect(changes).not.toContainElement(note)
      expect(changes.compareDocumentPosition(note) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    }
  })

  it('labels the work date in the operator\'s words', () => {
    render(<Thread initial={mapProposal(wire('pending'))} />)
    expect(screen.getByText('Date').closest('div')).toHaveTextContent('2026-10-05')
  })

  it('applied and attached: says so by name, with nothing left to do', () => {
    render(<Thread initial={mapProposal(wire('applied', [file()]))} />)

    expect(screen.getByText('port.pdf is attached to the log entry.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Attach file' })).not.toBeInTheDocument()
  })

  it('applied and attached but left in the Inbox: says that too, with nothing to retry', () => {
    render(<Thread initial={mapProposal(wire('applied', [file({ reason: 'It is still in the Inbox, so delete it there.' })]))} />)

    expect(screen.getByText('port.pdf is attached to the log entry. It is still in the Inbox, so delete it there.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Attach file' })).not.toBeInTheDocument()
  })

  it('applied and not attached: gives the reason and says the entry is saved, after a reload too', () => {
    render(<Thread initial={mapProposal(wire('applied', [notAttached()]))} />)

    expect(screen.getByText("port.pdf isn't attached: the disk is full. The log entry is saved.")).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Attach file' })).toBeEnabled()
    expect(screen.queryByRole('button', { name: 'Apply' })).not.toBeInTheDocument()
  })

  it('applied and still waiting: says it is not attached and offers to attach it', () => {
    render(<Thread initial={mapProposal(wire('applied', [file({ status: 'waiting', document_id: undefined })]))} />)

    expect(screen.getByText("port.pdf isn't attached. The log entry is saved.")).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Attach file' })).toBeEnabled()
  })

  it('offers no retry for a file that retrying cannot attach', () => {
    render(<Thread initial={mapProposal(wire('applied', [notAttached({ reason: 'no longer in the Inbox', retry: false })]))} />)

    expect(screen.getByText("port.pdf isn't attached: no longer in the Inbox. The log entry is saved.")).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Attach file' })).not.toBeInTheDocument()
  })

  it('offers no retry to a read-only session', () => {
    render(<Thread initial={mapProposal(wire('applied', [notAttached()]))} canWrite={false} />)

    expect(screen.getByText(/isn't attached/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Attach file' })).not.toBeInTheDocument()
  })

  it('Attach file posts Apply again, shows busy, and shows the answer with no toast', async () => {
    let answer: (v: unknown) => void = () => {}
    const fetchMock = vi.fn().mockReturnValue(new Promise((resolve) => { answer = resolve }))
    vi.stubGlobal('fetch', fetchMock)
    render(<Thread initial={mapProposal(wire('applied', [notAttached()]))} />)

    fireEvent.click(screen.getByRole('button', { name: 'Attach file' }))

    expect(screen.getByRole('button', { name: 'Attaching…' })).toBeDisabled()
    expect(fetchMock).toHaveBeenCalledWith('/api/assistant/proposals/p1/apply', expect.objectContaining({ method: 'POST' }))
    answer({ ok: true, status: 200, json: async () => ({ proposal: wire('applied', [file()]) }) })
    await screen.findByText('port.pdf is attached to the log entry.')
    expect(screen.queryByRole('button', { name: 'Attach file' })).not.toBeInTheDocument()
    expect(toast.success).not.toHaveBeenCalled()
    expect(toast.warning).not.toHaveBeenCalled()
  })

  it('a retry that fails outright shows why and leaves the card applied', async () => {
    vi.stubGlobal('fetch', respond(409, { error: 'the box said no' }))
    render(<Thread initial={mapProposal(wire('applied', [notAttached()]))} />)

    fireEvent.click(screen.getByRole('button', { name: 'Attach file' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('the box said no')
    expect(screen.getByTestId('assistant-proposal-card')).toHaveAttribute('data-status', 'applied')
    expect(screen.getByRole('button', { name: 'Attach file' })).toBeEnabled()
  })

  it('Apply that leaves a file behind says which, not that everything was applied', async () => {
    vi.stubGlobal('fetch', respond(200, { proposal: wire('applied', [notAttached()]) }))
    render(<Thread initial={mapProposal(wire('pending'))} />)

    fireEvent.click(screen.getByRole('button', { name: 'Apply' }))

    await screen.findByText(/isn't attached/)
    expect(toast.warning).toHaveBeenCalledWith("Saved, but port.pdf isn't attached")
    expect(toast.success).not.toHaveBeenCalled()
  })

  it('Apply that attaches every file confirms as usual', async () => {
    vi.stubGlobal('fetch', respond(200, { proposal: wire('applied', [file()]) }))
    render(<Thread initial={mapProposal(wire('pending'))} />)

    fireEvent.click(screen.getByRole('button', { name: 'Apply' }))

    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Applied 1 change'))
    expect(toast.warning).not.toHaveBeenCalled()
  })

  it('a file being filed elsewhere (423) is an ordinary error: still pending, Apply still there', async () => {
    const message = 'port.pdf is being filed right now. Try again in a moment.'
    vi.stubGlobal('fetch', respond(423, { error: message }))
    render(<Thread initial={mapProposal(wire('pending'))} />)

    fireEvent.click(screen.getByRole('button', { name: 'Apply' }))

    expect(await screen.findByRole('alert')).toHaveTextContent(message)
    expect(screen.getByTestId('assistant-proposal-card')).toHaveAttribute('data-status', 'pending')
    expect(screen.getByRole('button', { name: 'Apply' })).toBeEnabled()
  })
})
