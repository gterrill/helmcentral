import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

import { OpenJobDialog } from '@/components/inventory/open-job-dialogs'
import type { OpenJob } from '@/hooks/use-open-jobs'

// A job has no cover photo, so its strip offers no Make cover.

vi.mock('@/hooks/use-vessel-clock', () => ({ useBoatDayKey: () => '2026-11-16' }))
vi.mock('@/hooks/use-inventory', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/hooks/use-inventory')>()
  return { ...actual, useEquipment: () => ({ items: [], loading: false, error: null, refresh: vi.fn() }) }
})

const job: OpenJob = {
  id: 'job-1', equipment_id: 'eq-1', equipment_name: 'Port engine', title: 'Oil pressure reads low', notes: '',
  opened_on: '2026-11-03', before_on: '', status: 'open', closed_on: '', drop_reason: '', log_entry_id: null,
  source: 'manual', source_link: '', source_label: '', created_at: '', updated_at: '', photo_ids: ['p1'],
}

describe('OpenJobDialog photo strip', () => {
  it('shows the job photo with no Make cover button', () => {
    render(<OpenJobDialog open job={job} onClose={vi.fn()} />)
    expect(screen.getByText('Photos')).toBeInTheDocument()
    expect(screen.queryByText('Make cover')).not.toBeInTheDocument()
  })
})
