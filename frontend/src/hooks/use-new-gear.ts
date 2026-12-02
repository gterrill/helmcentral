import { apiRequest, invalidateQueries } from '@/lib/api-query'

const IGNORED = '/api/setup/new-gear/ignored'

/** Stops asking about a source. Kept by path, so a renumbered source is asked about again. */
export async function ignoreNewGear(path: string): Promise<void> {
  await apiRequest(IGNORED, { method: 'POST', json: { path } })
  await invalidateQueries(['/api/setup/status'])
}

/** Asks about an ignored source again; it is listed at once if it still qualifies. */
export async function restoreNewGear(path: string): Promise<void> {
  await apiRequest(`${IGNORED}/${encodeURIComponent(path)}`, { method: 'DELETE' })
  await invalidateQueries(['/api/setup/status'])
}
