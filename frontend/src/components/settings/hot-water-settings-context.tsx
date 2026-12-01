import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react'

import { saveHotWaterSettings, useHotWaterSettings } from '@/hooks/use-hot-water'
import {
  fromSettingsDraft,
  settingsDraftErrors,
  toSettingsDraft,
  type HotWaterSettings,
  type HotWaterSettingsDraft,
} from '@/lib/hot-water'

export interface HotWaterSettingsFormValue {
  /** null until the settings have been read from the server. */
  draft: HotWaterSettingsDraft | null
  setField: (field: keyof HotWaterSettings, text: string) => void
  /** Why the draft cannot be saved yet, by field. */
  errors: Partial<Record<keyof HotWaterSettings, string>>
  loadError: string | null
  dirty: boolean
  save: () => Promise<void>
  reset: () => void
}

const HotWaterSettingsContext = createContext<HotWaterSettingsFormValue | null>(null)

function sameDraft(a: HotWaterSettingsDraft | null, b: HotWaterSettingsDraft | null): boolean {
  if (a === null || b === null) return a === b
  return (Object.keys(a) as Array<keyof HotWaterSettings>).every((key) => a[key] === b[key])
}

/**
 * Owns the hot water draft for the settings page, in the same shape as
 * TankLevelsProvider: mounted for the whole page so an edit counts toward the
 * page's one dirty signal and one Save bar. The settings live behind their own
 * endpoint, so this is a further request inside one save.
 */
export function HotWaterSettingsProvider({ children }: { children: ReactNode }) {
  const { settings, error } = useHotWaterSettings()
  const [draft, setDraft] = useState<HotWaterSettingsDraft | null>(null)
  const [savedSnapshot, setSavedSnapshot] = useState<HotWaterSettingsDraft | null>(null)

  useEffect(() => {
    if (settings === null) return
    const next = toSettingsDraft(settings)
    setDraft(next)
    setSavedSnapshot(next)
  }, [settings])

  const setField = useCallback((field: keyof HotWaterSettings, text: string) => {
    setDraft((previous) => (previous === null ? previous : { ...previous, [field]: text }))
  }, [])

  const reset = useCallback(() => setDraft(savedSnapshot), [savedSnapshot])

  const dirty = !sameDraft(draft, savedSnapshot)
  const errors = useMemo(() => (draft === null ? {} : settingsDraftErrors(draft)), [draft])

  // Untouched means no request, and a draft that never loaded is never written.
  const persist = useCallback(async () => {
    if (!dirty || draft === null) return
    const first = Object.values(errors)[0]
    if (first) throw new Error(first)
    await saveHotWaterSettings(fromSettingsDraft(draft))
    setSavedSnapshot(draft)
  }, [dirty, draft, errors])

  const value = useMemo<HotWaterSettingsFormValue>(
    () => ({ draft, setField, errors, loadError: error, dirty, save: persist, reset }),
    [draft, setField, errors, error, dirty, persist, reset],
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
