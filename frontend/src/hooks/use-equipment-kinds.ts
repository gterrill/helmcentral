import { declareQuery, useApiQuery } from '@/lib/api-query'
import type { EquipmentKind } from '@/lib/equipment-kinds'

const NONE: EquipmentKind[] = []

declareQuery(['/api/equipment-kinds'], { structuralSharing: true })

/** The equipment kinds in the order the server lists them. A failed fetch gives no kinds and an error, never a made-up list. */
export function useEquipmentKinds(enabled = true) {
  const path = '/api/equipment-kinds'
  const { data, isLoading, error } = useApiQuery<EquipmentKind[]>({
    queryKey: [path],
    path,
    enabled,
    select: (raw: unknown) => (Array.isArray(raw) ? (raw as EquipmentKind[]) : NONE),
  })
  return {
    kinds: error ? NONE : (data ?? NONE),
    loading: isLoading,
    error: error?.message ?? null,
  }
}
