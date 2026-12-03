import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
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
  type HotWaterSetupView,
} from '@/lib/hot-water'

type FieldErrors = Partial<Record<HotWaterSetupField, string>>

export interface HotWaterSettingsFormValue {
  /** null until the setup has been read from the server. */
  draft: HotWaterSetupDraft | null
  /** What the server holds, with the heater's name and switch; the form reads them to label a saved heater. */
  setup: HotWaterSetupView | null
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
  /** True from the PUT until it settles. The draft cannot change meanwhile: the form is read-only and `update` and `reset` do nothing. */
  saving: boolean
}

const HotWaterSettingsContext = createContext<HotWaterSettingsFormValue | null>(null)

// The chargers are a set: the same ones ticked in another order are no change.
function normField(value: HotWaterSetupDraft[HotWaterSetupField]): string {
  return JSON.stringify(Array.isArray(value) ? [...value].sort() : value)
}

function sameDraft(a: HotWaterSetupDraft | null, b: HotWaterSetupDraft | null): boolean {
  if (a === null || b === null) return a === b
  return (Object.keys(a) as HotWaterSetupField[]).every((key) => normField(a[key]) === normField(b[key]))
}

// A switch chosen from the boat is the heater item and the source it will be
// made from, so the two are one choice and are merged together.
const HEATER_CHOICE: HotWaterSetupField[] = ['hot_water_heater', 'hot_water_heater_source']

function sameField(a: HotWaterSetupDraft, b: HotWaterSetupDraft, key: HotWaterSetupField): boolean {
  return normField(a[key]) === normField(b[key])
}

/**
 * What the draft becomes when the server's values arrive. A field the operator
 * has not changed from `base` takes the server's value; an edited one keeps the
 * draft's. `base` is what the draft was last known to match: the previous
 * snapshot. The heater and its
 * source are one choice, so they change together.
 */
function mergeServer(base: HotWaterSetupDraft, draft: HotWaterSetupDraft, server: HotWaterSetupDraft): HotWaterSetupDraft {
  const merged = { ...server }
  for (const key of Object.keys(server) as HotWaterSetupField[]) {
    if (HEATER_CHOICE.includes(key)) continue
    if (!sameField(base, draft, key)) (merged as Record<string, unknown>)[key] = draft[key]
  }
  if (HEATER_CHOICE.some((key) => !sameField(base, draft, key))) {
    merged.hot_water_heater = draft.hot_water_heater
    merged.hot_water_heater_source = draft.hot_water_heater_source
  }
  return merged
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
  // One state, so the draft and what it is compared with always change together.
  const [{ draft, savedSnapshot }, setPair] = useState<{ draft: HotWaterSetupDraft | null; savedSnapshot: HotWaterSetupDraft | null }>({ draft: null, savedSnapshot: null })
  const [serverErrors, setServerErrors] = useState<FieldErrors>({})
  const [saving, setSaving] = useState(false)
  // The same fact for the callbacks, which must not wait for a render to see it.
  const savingRef = useRef(false)

  // Whatever the server holds is the saved snapshot, so Reset and the dirty
  // signal compare with it. It reaches the draft field by field: one the
  // operator has not touched since the last snapshot takes the server's value,
  // an edited one keeps the operator's. A refetch (a remount, a focus) never
  // costs the operator their typing, and a change made elsewhere still reaches
  // the fields they left alone.
  useEffect(() => {
    if (setup === null) return
    const next = toSetupDraft(setup)
    setPair((previous) => (previous.draft === null || previous.savedSnapshot === null
      ? { draft: next, savedSnapshot: next }
      : { draft: mergeServer(previous.savedSnapshot, previous.draft, next), savedSnapshot: next }))
  }, [setup])

  const update = useCallback((patch: Partial<HotWaterSetupDraft>) => {
    if (savingRef.current) return
    setPair((previous) => (previous.draft === null ? previous : { ...previous, draft: { ...previous.draft, ...patch } }))
    setServerErrors((previous) => {
      const next = { ...previous }
      for (const key of Object.keys(patch) as HotWaterSetupField[]) delete next[key]
      return next
    })
  }, [])

  const reset = useCallback(() => {
    if (savingRef.current) return
    setPair((previous) => ({ ...previous, draft: previous.savedSnapshot }))
    setServerErrors({})
  }, [])

  const dirty = !sameDraft(draft, savedSnapshot)
  const errors = useMemo<FieldErrors>(() => (draft === null ? {} : settingsDraftErrors(draft)), [draft])

  // A save called while one is out returns that save's own promise, so the
  // second caller waits for the same answer and sees the same failure. Checked
  // before anything else: while the save runs the draft is still unsaved.
  const inFlight = useRef<Promise<void> | null>(null)

  // Untouched means no request, and a draft that never loaded is never written.
  const persist = useCallback((): Promise<void> => {
    if (inFlight.current) return inFlight.current
    if (!dirty || draft === null) return Promise.resolve()
    const first = Object.values(errors)[0]
    if (first) return Promise.reject(new Error(first))
    savingRef.current = true
    setSaving(true)
    const run = (async () => {
      let saved: HotWaterSetupView
      try {
        saved = await saveHotWaterSetup(fromSetupDraft(draft))
      } catch (err) {
        const field = refusedField(err)
        if (field !== null) setServerErrors({ [field]: err instanceof Error ? err.message : 'The server refused this.' })
        throw err
      } finally {
        savingRef.current = false
        setSaving(false)
      }
      setServerErrors({})
      // The server's answer, not the draft, is what was saved: choosing a switch
      // from the boat becomes an item the answer names. The fields were locked
      // for the save, so nothing was edited meanwhile: the draft and the snapshot
      // both become the answer, whatever the refetch did with the save's own
      // write to the cache.
      const answer = toSetupDraft(saved)
      setPair({ draft: answer, savedSnapshot: answer })
    })()
    inFlight.current = run
    const clear = () => {
      if (inFlight.current === run) inFlight.current = null
    }
    void run.then(clear, clear)
    return run
  }, [dirty, draft, errors])

  const value = useMemo<HotWaterSettingsFormValue>(
    () => ({ draft, setup, update, errors, serverErrors, loadError: error, dirty, save: persist, reset, saving }),
    [draft, setup, update, errors, serverErrors, error, dirty, persist, reset, saving],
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
