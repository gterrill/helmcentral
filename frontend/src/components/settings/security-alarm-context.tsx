import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'

import { apiRequest, setQueryData, useApiQuery } from '@/lib/api-query'
import { errorMessage } from '@/lib/errors'
import { PinCancelledError, withSecurityPin } from '@/lib/security-pin'

const SETTINGS_PATH = '/api/security/settings'

interface SecuritySettings {
  address: string
  username: string
  cameras: { channel: number; name: string; aboard: boolean; last_seen?: string }[]
  pin_set: boolean
  password_set: boolean
}

export interface SecurityCameraDraft {
  /** Tells the rows apart while they are edited. */
  key: number
  channel: string
  name: string
  aboard: boolean
  lastSeen?: string
}

export interface SecurityAlarmDraft {
  address: string
  username: string
  /** Empty keeps the saved one. */
  password: string
  cameras: SecurityCameraDraft[]
}

export interface SecurityAlarmSettingsFormValue {
  /** null until the settings have been read from the server. */
  draft: SecurityAlarmDraft | null
  update: (patch: Partial<SecurityAlarmDraft>) => void
  addCamera: () => void
  updateCamera: (key: number, patch: Partial<SecurityCameraDraft>) => void
  removeCamera: (key: number) => void
  hasPassword: boolean
  pinSet: boolean
  savePin: (current: string, next: string) => Promise<void>
  loadError: string | null
  /** Why the last save was refused, in full: the Save bar cuts it short on a phone. */
  saveError: string | null
  dirty: boolean
  save: () => Promise<void>
  reset: () => void
}

const SecurityAlarmSettingsContext = createContext<SecurityAlarmSettingsFormValue | null>(null)

const storeSettings = (next: SecuritySettings) => setQueryData<SecuritySettings>([SETTINGS_PATH], next)

const toDraft = (settings: SecuritySettings): SecurityAlarmDraft => ({
  address: settings.address,
  username: settings.username,
  password: '',
  cameras: settings.cameras.map((camera) => ({
    key: camera.channel, channel: String(camera.channel), name: camera.name, aboard: camera.aboard, lastSeen: camera.last_seen,
  })),
})

const fromDraft = (draft: SecurityAlarmDraft) => ({
  address: draft.address,
  username: draft.username,
  password: draft.password,
  cameras: draft.cameras.map(({ channel, name, aboard }) => ({ channel: /^\d+$/.test(channel.trim()) ? Number(channel) : 0, name, aboard })),
})

const sameDraft = (a: SecurityAlarmDraft | null, b: SecurityAlarmDraft | null) =>
  a === b || (a !== null && b !== null && JSON.stringify(fromDraft(a)) === JSON.stringify(fromDraft(b)))

/**
 * Owns the security alarm's settings draft, in the same shape as the other
 * settings providers, so it counts toward the page's one Save bar. The PIN is
 * not part of the draft: it is changed by its own dialog and saved at once.
 */
export function SecurityAlarmSettingsProvider({ children }: { children: ReactNode }) {
  const { data, error: queryError } = useApiQuery<SecuritySettings>({ queryKey: [SETTINGS_PATH], path: SETTINGS_PATH })
  const error = queryError?.message ?? null
  const [draft, setDraft] = useState<SecurityAlarmDraft | null>(null)
  const saved = useMemo(() => (data ? toDraft(data) : null), [data])
  const [refused, setRefused] = useState<{ draft: SecurityAlarmDraft; message: string } | null>(null)
  const savedRef = useRef<SecurityAlarmDraft | null>(null)
  const nextKey = useRef(-1)

  // A refetch reaches the form only while nothing in it has been edited.
  useEffect(() => {
    const before = savedRef.current
    savedRef.current = saved
    setDraft((current) => (current === null || sameDraft(current, before) ? saved : current))
  }, [saved])

  const update = useCallback((patch: Partial<SecurityAlarmDraft>) => setDraft((d) => (d === null ? d : { ...d, ...patch })), [])
  const addCamera = useCallback(() => {
    const key = nextKey.current--
    setDraft((d) => (d === null ? d : { ...d, cameras: [...d.cameras, { key, channel: '', name: '', aboard: false }] }))
  }, [])
  const updateCamera = useCallback((key: number, patch: Partial<SecurityCameraDraft>) =>
    setDraft((d) => (d === null ? d : { ...d, cameras: d.cameras.map((c) => (c.key === key ? { ...c, ...patch } : c)) })), [])
  const removeCamera = useCallback((key: number) =>
    setDraft((d) => (d === null ? d : { ...d, cameras: d.cameras.filter((c) => c.key !== key) })), [])
  const reset = useCallback(() => setDraft(saved), [saved])

  const dirty = !sameDraft(draft, saved)
  const save = useCallback(async () => {
    if (!dirty || draft === null) return
    setRefused(null)
    let answer: SecuritySettings
    try {
      answer = await withSecurityPin((pin) => apiRequest<SecuritySettings>(SETTINGS_PATH, { method: 'PUT', json: { ...fromDraft(draft), pin } }))
    } catch (err) {
      if (!(err instanceof PinCancelledError)) setRefused({ draft, message: errorMessage(err) })
      throw err
    }
    // Anything typed since the save was sent stays, still unsaved.
    setDraft((current) => (current === draft ? toDraft(answer) : current))
    storeSettings(answer)
  }, [dirty, draft])

  const savePin = useCallback(async (current: string, next: string) => {
    storeSettings(await apiRequest<SecuritySettings>('/api/security/pin', { method: 'PUT', json: { pin: current, new_pin: next } }))
  }, [])

  const value = useMemo<SecurityAlarmSettingsFormValue>(() => ({
    draft, update, addCamera, updateCamera, removeCamera, hasPassword: data?.password_set === true, pinSet: data?.pin_set === true,
    savePin, loadError: error, saveError: refused !== null && refused.draft === draft ? refused.message : null, dirty, save, reset,
  }), [draft, update, addCamera, updateCamera, removeCamera, data, savePin, error, refused, dirty, save, reset])

  return <SecurityAlarmSettingsContext.Provider value={value}>{children}</SecurityAlarmSettingsContext.Provider>
}

export function useSecurityAlarmSettingsFormContext(): SecurityAlarmSettingsFormValue {
  const context = useContext(SecurityAlarmSettingsContext)
  if (!context) {
    throw new Error('useSecurityAlarmSettingsFormContext must be used within a SecurityAlarmSettingsProvider')
  }
  return context
}
