import { apiRequest, declareQuery, invalidateQueries, useApiQuery } from '@/lib/api-query'
import type { FloorplanSummary } from '@/lib/floorplan'

const PATH = '/api/floorplans'
// A wall display never reloads, so it has to ask again to learn of a new plan.
const REFETCH_MS = 60_000

declareQuery(['/api/floorplans'], { structuralSharing: true })

/** The uploaded plans. `plans` is null until the list has answered. */
export function useFloorplans() {
  const { data, error } = useApiQuery<FloorplanSummary[]>({ queryKey: [PATH], path: PATH, refetchInterval: REFETCH_MS })
  return { plans: data ?? null, error: error?.message ?? null }
}

/** Uploads a package and answers with the new plan. The server's own words reject it. */
export async function uploadFloorplan(file: File): Promise<FloorplanSummary> {
  const body = new FormData()
  body.append('file', file)
  const plan = await apiRequest<FloorplanSummary>(PATH, { method: 'POST', body })
  await invalidateQueries([PATH])
  return plan
}

export async function deleteFloorplan(id: string): Promise<void> {
  await apiRequest(`${PATH}/${encodeURIComponent(id)}`, { method: 'DELETE' })
  await invalidateQueries([PATH])
}
