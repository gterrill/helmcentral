/**
 * The load path used to drop a non-ok response on the floor: config stayed
 * at emptyTransportConfig() with `error` null, which reads as "loaded, and
 * nothing is configured" and is indistinguishable from that being the truth.
 * The fallback policy rules that out — a failed upstream read is surfaced,
 * not smoothed over — and the settings page now leans on the distinction,
 * since it refuses to save a draft that was never seeded from the server.
 */
import { describe, it, expect, vi, afterEach } from 'vitest'
import { act, renderHook, waitFor } from '@testing-library/react'

import { emptyTransportConfig, useAlarmTransports, type AlarmTransportConfig } from '@/hooks/use-alarm-transports'
import { PinCancelledError, usePinAsk } from '@/lib/security-pin'

const CONFIG: Partial<AlarmTransportConfig> = {
  ntfy: { enabled: true, server: 'https://ntfy.sh', topic: 'pikorua-alarms' },
}

interface Route { ok: boolean; status?: number; body?: unknown }

/** Routes are keyed "METHOD /path" so a GET and a POST to the same path can differ. */
function stubFetch(routes: Record<string, Route>) {
  const fetchMock = vi.fn(async (url: string, init?: { method?: string }) => {
    const method = (init?.method ?? 'GET').toUpperCase()
    const key = Object.keys(routes).find((candidate) => {
      const [routeMethod, path] = candidate.split(' ')
      return routeMethod === method && url.includes(path)
    })
    if (!key) throw new Error(`unstubbed ${method} ${url}`)
    const route = routes[key]
    return { ok: route.ok, status: route.status ?? (route.ok ? 200 : 500), json: async () => route.body ?? {} }
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

const OK_SECRETS: Route = { ok: true, body: { NTFY_TOKEN: true } }

describe('useAlarmTransports load', () => {
  afterEach(() => { vi.unstubAllGlobals() })

  it('reports loaded with the server config on success', async () => {
    stubFetch({ 'GET /api/alarm-transports': { ok: true, body: CONFIG }, 'GET /api/settings/secrets': OK_SECRETS })

    const { result } = renderHook(() => useAlarmTransports())

    await waitFor(() => expect(result.current.loading).toBe(false))
    expect(result.current.loaded).toBe(true)
    expect(result.current.error).toBeNull()
    expect(result.current.config.ntfy.topic).toBe('pikorua-alarms')
    // Absent keys still come back filled in from the empty config.
    expect(result.current.config.watchdog).toEqual({ stream_silence_seconds: 0, heartbeat_minutes: 0 })
    expect(result.current.secretsPresent).toEqual({ NTFY_TOKEN: true })
  })

  it('surfaces a non-ok config response rather than passing off an empty config as loaded', async () => {
    stubFetch({
      'GET /api/alarm-transports': { ok: false, status: 500 },
      'GET /api/settings/secrets': OK_SECRETS,
    })

    const { result } = renderHook(() => useAlarmTransports())

    await waitFor(() => expect(result.current.loading).toBe(false))
    expect(result.current.error).toMatch(/500/)
    expect(result.current.loaded).toBe(false)
  })

  it('surfaces a non-ok secrets response too', async () => {
    stubFetch({
      'GET /api/alarm-transports': { ok: true, body: CONFIG },
      'GET /api/settings/secrets': { ok: false, status: 403 },
    })

    const { result } = renderHook(() => useAlarmTransports())

    await waitFor(() => expect(result.current.loading).toBe(false))
    expect(result.current.error).toMatch(/403/)
    expect(result.current.loaded).toBe(false)
  })

  it('surfaces a transport-level failure', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('network down')))

    const { result } = renderHook(() => useAlarmTransports())

    await waitFor(() => expect(result.current.loading).toBe(false))
    expect(result.current.error).toBe('network down')
    expect(result.current.loaded).toBe(false)
  })

  /**
   * `loaded` answers "is there a server copy under this draft", which is not
   * the same question as "did the last request work". A refresh that fails
   * after a good load leaves the last good config in place, so the settings
   * page can still save against it.
   */
  it('keeps loaded and the last good config when a later refresh fails', async () => {
    const routes: Record<string, Route> = {
      'GET /api/alarm-transports': { ok: true, body: CONFIG },
      'GET /api/settings/secrets': OK_SECRETS,
      'POST /api/alarm-transports': { ok: true },
    }
    stubFetch(routes)

    const { result } = renderHook(() => useAlarmTransports())
    await waitFor(() => expect(result.current.loaded).toBe(true))

    // The write lands; it is the refetch behind it that fails.
    routes['GET /api/alarm-transports'] = { ok: false, status: 502 }
    await act(async () => { await result.current.save(result.current.config, {}) })

    await waitFor(() => expect(result.current.error).toMatch(/502/))
    expect(result.current.loaded).toBe(true)
    expect(result.current.config.ntfy.topic).toBe('pikorua-alarms')
  })
})

/**
 * A small model of the backend: saving the config clears a credential whose
 * destination changed, so the order of the two POSTs decides whether a token
 * entered in the same save survives.
 */
interface BackendOptions {
  /** The security PIN the server holds, if any. */
  pin?: string
  /** Answer a secrets POST with a 500 after the config POST has landed. */
  failSecrets?: boolean
}

/**
 * Also models the security PIN: the config POST wants it only when the ntfy
 * block changes, the secrets POST only when NTFY_TOKEN changes, and each
 * checks before it writes. `writes` lists the POSTs that took effect.
 */
function stubBackend(held: AlarmTransportConfig, stored: Record<string, string>, options: BackendOptions = {}) {
  let config = held
  const secrets = new Map(Object.entries(stored))
  const writes: string[] = []
  const refuse = (body: { security_pin?: string }) => options.pin !== undefined && body.security_pin !== options.pin
  const needsPin = () => ({
    ok: false,
    status: 403,
    json: async () => ({ error: 'Enter the security PIN.', needs_pin: true }),
  })
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
    const method = (init?.method ?? 'GET').toUpperCase()
    const body = init?.body ? JSON.parse(init.body) : {}
    let payload: unknown = {}
    if (method === 'POST' && url.endsWith('/api/settings/secrets')) {
      if (options.failSecrets) return { ok: false, status: 500, json: async () => ({}) }
      if (body.NTFY_TOKEN && body.NTFY_TOKEN !== secrets.get('NTFY_TOKEN') && refuse(body)) return needsPin()
      for (const [key, value] of Object.entries(body)) {
        if (key !== 'security_pin' && typeof value === 'string' && value !== '') secrets.set(key, value)
      }
      writes.push('secrets')
    } else if (method === 'POST' && url.endsWith('/api/alarm-transports')) {
      if (JSON.stringify(body.ntfy) !== JSON.stringify(config.ntfy) && refuse(body)) return needsPin()
      // An enabled ntfy with a blank server is filled in before the comparison.
      if (body.ntfy.enabled && body.ntfy.server === '') body.ntfy.server = 'https://ntfy.sh'
      if (body.ntfy.server !== config.ntfy.server) secrets.delete('NTFY_TOKEN')
      if (body.smtp.host !== config.smtp.host || body.smtp.username !== config.smtp.username) secrets.delete('SMTP_PASSWORD')
      config = { ...body, security_pin: undefined }
      writes.push('config')
    } else if (method === 'GET' && url.endsWith('/api/alarm-transports')) {
      payload = config
    } else if (method === 'GET' && url.endsWith('/api/settings/secrets')) {
      payload = Object.fromEntries([...secrets.keys()].map((key) => [key, true]))
    } else {
      throw new Error(`unstubbed ${method} ${url}`)
    }
    return { ok: true, status: 200, json: async () => payload }
  }))
  return { writes, config: () => config, secrets }
}

describe('useAlarmTransports save', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    // Don't let an unanswered PIN prompt carry into the next test.
    act(() => { renderHook(() => usePinAsk()).result.current?.cancel() })
  })

  const held: AlarmTransportConfig = {
    ...emptyTransportConfig(),
    ntfy: { enabled: true, server: 'https://old.example', topic: 'alarms' },
    smtp: { ...emptyTransportConfig().smtp, enabled: true, host: 'smtp.old.example', username: 'old' },
  }

  async function loaded() {
    const hook = renderHook(() => ({ transports: useAlarmTransports(), pin: usePinAsk() }))
    await waitFor(() => expect(hook.result.current.transports.loaded).toBe(true))
    return {
      get current() { return hook.result.current.transports },
      /** The open PIN prompt, once it has appeared. */
      prompt: async () => {
        await waitFor(() => expect(hook.result.current.pin).not.toBeNull())
        return hook.result.current.pin!
      },
    }
  }

  // A held config whose ntfy block is untouched, with a new SMTP host.
  const smtpMoved = { ...held, smtp: { ...held.smtp, host: 'smtp.new.example' } }
  const bothSecrets = { SMTP_PASSWORD: 'pw_new', NTFY_TOKEN: 'tk_new' }
  const bothStored = { SMTP_PASSWORD: 'pw_old', NTFY_TOKEN: 'tk_old' }

  it('keeps an ntfy token entered together with a new server', async () => {
    stubBackend(held, { NTFY_TOKEN: 'tk_old' })
    const result = await loaded()

    const next = { ...held, ntfy: { ...held.ntfy, server: 'https://new.example' } }
    await act(async () => { await result.current.save(next, { NTFY_TOKEN: 'tk_new' }) })

    expect(result.current.secretsPresent.NTFY_TOKEN).toBe(true)
  })

  it('keeps an SMTP password entered together with a new host', async () => {
    stubBackend(held, { SMTP_PASSWORD: 'pw_old' })
    const result = await loaded()

    const next = { ...held, smtp: { ...held.smtp, host: 'smtp.new.example', username: 'new' } }
    await act(async () => { await result.current.save(next, { SMTP_PASSWORD: 'pw_new' }) })

    expect(result.current.secretsPresent.SMTP_PASSWORD).toBe(true)
  })

  it('writes nothing when the PIN is cancelled on a token for an unchanged server', async () => {
    const backend = stubBackend(held, bothStored, { pin: '246810' })
    const result = await loaded()

    let outcome!: Promise<unknown>
    await act(async () => { outcome = result.current.save(smtpMoved, bothSecrets).catch((err) => err) })
    const prompt = await result.prompt()
    await act(async () => { prompt.cancel(); await outcome })

    expect(await outcome).toBeInstanceOf(PinCancelledError)
    expect(backend.writes).toEqual([])
    expect(backend.config().smtp.host).toBe('smtp.old.example')
    expect(backend.secrets.get('SMTP_PASSWORD')).toBe('pw_old')
  })

  it('saves both secrets and the new host once the PIN is entered', async () => {
    const backend = stubBackend(held, bothStored, { pin: '246810' })
    const result = await loaded()

    let outcome!: Promise<unknown>
    await act(async () => { outcome = result.current.save(smtpMoved, bothSecrets) })
    const prompt = await result.prompt()
    await act(async () => { prompt.submit('246810'); await outcome })

    expect(backend.config().smtp.host).toBe('smtp.new.example')
    expect(backend.secrets.get('NTFY_TOKEN')).toBe('tk_new')
    expect(backend.secrets.get('SMTP_PASSWORD')).toBe('pw_new')
  })

  it('refetches after a half-done save, so the page shows what was written', async () => {
    const backend = stubBackend(held, { NTFY_TOKEN: 'tk_old' }, { failSecrets: true })
    const result = await loaded()

    const next = { ...held, ntfy: { ...held.ntfy, server: 'https://new.example' } }
    await act(async () => {
      await expect(result.current.save(next, { NTFY_TOKEN: 'tk_new' })).rejects.toThrow()
    })

    expect(backend.writes).toEqual(['config'])
    await waitFor(() => expect(result.current.config.ntfy.server).toBe('https://new.example'))
    expect(result.current.secretsPresent.NTFY_TOKEN).toBeUndefined()
  })

  it('keeps a token entered with a blank server on first setup', async () => {
    const blank = { ...emptyTransportConfig(), ntfy: { enabled: false, server: '', topic: '' } }
    stubBackend(blank, {})
    const result = await loaded()

    const next = { ...blank, ntfy: { enabled: true, server: '', topic: 'alarms' } }
    await act(async () => { await result.current.save(next, { NTFY_TOKEN: 'tk_new' }) })

    expect(result.current.secretsPresent.NTFY_TOKEN).toBe(true)
  })

  it('still drops the old token when the server changes and no new token is given', async () => {
    stubBackend(held, { NTFY_TOKEN: 'tk_old' })
    const result = await loaded()

    const next = { ...held, ntfy: { ...held.ntfy, server: 'https://new.example' } }
    await act(async () => { await result.current.save(next, {}) })

    expect(result.current.secretsPresent.NTFY_TOKEN).toBeUndefined()
  })
})
