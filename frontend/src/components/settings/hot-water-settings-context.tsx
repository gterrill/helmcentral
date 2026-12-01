import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react'

import { saveHotWaterSetup, useHotWaterSetup } from '@/hooks/use-hot-water'
import { ApiError } from '@/lib/api-query'
import {
  fromSetupDraft,
  settingsDraftErrors,
  toSetupDraft,
  type HotWaterSetupDraft,
  type HotWaterSetupField,
} from '@/lib/hot-water'

type FieldErrors = Partial<Record<HotWaterSetupField, string>>

export interface HotWaterSettingsFormValue {
  /** null until the setup has been read from the server. */
  draft: HotWaterSetupDraft | null
  /** Changes some fields of the draft; a field the server refused is cleared of its message. */
  update: (patch: Partial<HotWaterSetupDraft>) => void
  /** Why the draft cannot be saved yet, by field. */
  errors: FieldErrors
  /** What the server refused on the last save, by field. Not part of `errors`, so it never blocks the next try. */
  serverErrors: FieldErrors
  loadError: string | null
  dirty: boolean
  save: () => Promise<void>
  reset: () => void
}

const HotWaterSettingsContext = createContext<HotWaterSettingsFormValue | null>(null)

function sameDraft(a: HotWaterSetupDraft | null, b: HotWaterSetupDraft | null): boolean {
  if (a === null || b === null) return a === b
  // The chargers are a set: the same ones ticked in another order are no change.
  const norm = (value: HotWaterSetupDraft[HotWaterSetupField]) => JSON.stringify(Array.isArray(value) ? [...value].sort() : value)
  return (Object.keys(a) as HotWaterSetupField[]).every((key) => norm(a[key]) === norm(b[key]))
}

/** The field a refused save names, when the body names one. */
function refusedField(err: unknown): HotWaterSetupField | null {
  if (!(err instanceof ApiError)) return null
  const field = (err.body as { field?: unknown } | undefined)?.field
  return typeof field === 'string' ? (field as HotWaterSetupField) : null
}

/**
 * Owns the heater's setup draft, in the same shape as TankLevelsProvider. The
 * settings page mounts it for the whole page so an edit counts toward the
 * page's one dirty signal and one Save bar; the tile's dialog mounts its own
 * around the same form. The setup lives behind its own endpoint, so saving it
 * is a further request inside one save.
 */
export function HotWaterSettingsProvider({ children }: { children: ReactNode }) {
  const { setup, error } = useHotWaterSetup()
  const [draft, setDraft] = useState<HotWaterSetupDraft | null>(null)
  const [savedSnapshot, setSavedSnapshot] = useState<HotWaterSetupDraft | null>(null)
  const [serverErrors, setServerErrors] = useState<FieldErrors>({})

  useEffect(() => {
    if (setup === null) return
    const next = toSetupDraft(setup)
    setDraft(next)
    setSavedSnapshot(next)
  }, [setup])

  const update = useCallback((patch: Partial<HotWaterSetupDraft>) => {
    setDraft((previous) => (previous === null ? previous : { ...previous, ...patch }))
    setServerErrors((previous) => {
      const next = { ...previous }
      for (const key of Object.keys(patch) as HotWaterSetupField[]) delete next[key]
      return next
    })
  }, [])

  const reset = useCallback(() => {
    setDraft(savedSnapshot)
    setServerErrors({})
  }, [savedSnapshot])

  const dirty = !sameDraft(draft, savedSnapshot)
  const errors = useMemo<FieldErrors>(() => (draft === null ? {} : settingsDraftErrors(draft)), [draft])

  // Untouched means no request, and a draft that never loaded is never written.
  const persist = useCallback(async () => {
    if (!dirty || draft === null) return
    const first = Object.values(errors)[0]
    if (first) throw new Error(first)
    try {
      await saveHotWaterSetup(fromSetupDraft(draft))
    } catch (err) {
      const field = refusedField(err)
      if (field !== null) setServerErrors({ [field]: err instanceof Error ? err.message : 'The server refused this.' })
      throw err
    }
    setServerErrors({})
    setSavedSnapshot(draft)
  }, [dirty, draft, errors])

  const value = useMemo<HotWaterSettingsFormValue>(
    () => ({ draft, update, errors, serverErrors, loadError: error, dirty, save: persist, reset }),
    [draft, update, errors, serverErrors, error, dirty, persist, reset],
  )

  return <HotWaterSettingsContext.Provider value={value}>{children}</HotWaterSettingsContext.Provider>
}

export function useHotWaterSettingsFormContext(): HotWaterSettingsFormValue {
  const context = useContext(HotWaterSettingsContext)
  if (!context) {
    throw new Error('useHotWaterSettingsFormContext must be used within a HotWaterSettingsProvider')
  }
  return context
}
