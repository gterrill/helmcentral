import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ApiError } from '@/lib/api-query'
import { applyAssistantProposal } from '@/lib/assistant-proposal-actions'

// Apply writes records the open pages read. Each op type names the cached
// reads it changes, so a page already on screen reads them again.
const invalidated: string[] = []
const skips: Array<{ path: string; skip?: (key: readonly unknown[]) => boolean }> = []
const refetched: Array<{ key: readonly unknown[]; path: string }> = []
vi.mock('@/lib/api-query', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api-query')>()
  return {
    ...actual,
    refetchQuery: vi.fn((key: readonly unknown[], path: string) => {
      refetched.push({ key, path })
      return Promise.resolve()
    }),
    invalidateQueries: vi.fn((prefix: readonly unknown[], skip?: (key: readonly unknown[]) => boolean) => {
      invalidated.push(String(prefix[0]))
      skips.push({ path: String(prefix[0]), skip })
      return Promise.resolve()
    }),
  }
})

function proposalBody(types: string[], action = 'create', id?: string) {
  return {
    proposal: {
      id: 'p1',
      message_id: 'm1',
      status: 'applied',
      ops: types.map((type) => ({ type, action, id, description: 'x' })),
    },
  }
}

describe('applying a proposal refreshes the pages it changed', () => {
  beforeEach(() => {
    invalidated.length = 0
    skips.length = 0
    refetched.length = 0
  })
  afterEach(() => vi.unstubAllGlobals())

  function reply(types: string[], action = 'create', id?: string) {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => proposalBody(types, action, id) }))
  }

  it('reaches the Equipment details page when an item is updated', async () => {
    reply(['equipment'], 'update', 'e1')
    await applyAssistantProposal('p1')
    expect(invalidated).toContain('/api/inventory/equipment/e1')
    expect(invalidated).toContain('/api/inventory/equipment')
  })

  it('reaches the document’s own Details page when its tags change', async () => {
    reply(['document'], 'update', 'd1')
    await applyAssistantProposal('p1')
    expect(invalidated).toContain('/api/documents/d1')
  })

  it('leaves the deleted item’s own maintenance reads alone', async () => {
    reply(['equipment'], 'delete', 'e1')
    await applyAssistantProposal('p1')
    expect(invalidated).not.toContain('/api/inventory/equipment/e1')
    const rules = skips.find((c) => c.path === '/api/inventory/maintenance/rules')
    expect(rules?.skip?.(['/api/inventory/maintenance/rules', { equipment: 'e1' }])).toBe(true)
    expect(rules?.skip?.(['/api/inventory/maintenance/rules', { equipment: 'e2' }])).toBe(false)
  })

  it('reads the decks and zones again after a deck is added', async () => {
    reply(['deck'])
    await applyAssistantProposal('p1')
    expect(invalidated).toContain('/api/inventory/decks')
    expect(invalidated).toContain('/api/inventory/zones')
  })

  it('reads zones again for a bin, which lives inside its zone', async () => {
    reply(['bin'])
    await applyAssistantProposal('p1')
    expect(invalidated).toContain('/api/inventory/zones')
  })

  it.each([
    ['equipment', '/api/inventory/equipment'],
    ['equipment', '/api/setup/status'],
    ['location', '/api/inventory/zones'],
    ['maintenance_rule', '/api/inventory/maintenance/rules'],
    ['maintenance_log', '/api/inventory/maintenance/log'],
    ['vessel_particulars', '/api/vessel/particulars'],
    ['document', '/api/documents'],
    ['document', '/api/documents/tags'],
  ])('%s refreshes %s', async (type, path) => {
    reply([type])
    await applyAssistantProposal('p1')
    expect(invalidated).toContain(path)
  })

  it('reads only the list of plans again, not the assessment, slips and legs under /api/plans', async () => {
    reply(['plan'], 'update', '7')
    await applyAssistantProposal('p1')
    expect(refetched).toEqual([{ key: ['/api/plans'], path: '/api/plans' }])
    expect(invalidated).not.toContain('/api/plans')
  })

  it('refreshes the union of every op in the proposal', async () => {
    reply(['deck', 'vessel_particulars'])
    await applyAssistantProposal('p1')
    expect(invalidated).toContain('/api/inventory/decks')
    expect(invalidated).toContain('/api/vessel/particulars')
  })

  it('refreshes the same pages when the changes were saved but Apply reported an error', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({ ok: false, status: 500, json: async () => ({ error: 'reload failed', ...proposalBody(['deck']) }) }),
    )
    await expect(applyAssistantProposal('p1')).rejects.toBeInstanceOf(ApiError)
    expect(invalidated).toContain('/api/inventory/decks')
  })

  function replyWithFiles(files: unknown[] | undefined) {
    const body = proposalBody(['maintenance_log'])
    const result = { ops: [{ type: 'maintenance_log', action: 'create', id: 'e1', files }] }
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => ({ proposal: { ...body.proposal, result } }) }))
  }

  // Apply again, the retry of a filing, comes through the same call.
  it('reads the Inbox and Documents again when the change moves an Inbox file', async () => {
    replyWithFiles([{ inbox_id: 'i1', filename: 'port.pdf', sha256: 'abc', status: 'attached', document_id: 'd1' }])
    await applyAssistantProposal('p1')
    for (const path of ['inbox', 'inbox-count', '/api/documents', '/api/document-folders/tree']) {
      expect(invalidated).toContain(path)
    }
  })

  it('leaves the Inbox alone when no file is involved', async () => {
    replyWithFiles(undefined)
    await applyAssistantProposal('p1')
    expect(invalidated).not.toContain('inbox')
    expect(invalidated).not.toContain('/api/documents')
  })

  it('says so when a type has no entry, rather than skipping it quietly', async () => {
    const spy = vi.spyOn(console, 'error').mockImplementation(() => {})
    reply(['sprocket'])
    await applyAssistantProposal('p1')
    expect(spy).toHaveBeenCalledWith(expect.stringContaining('sprocket'))
    spy.mockRestore()
  })
})
