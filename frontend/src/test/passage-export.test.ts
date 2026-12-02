import { createHash } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'

import { describe, expect, it } from 'vitest'

import { midnightsSince } from '@/lib/boat-nights'
import { IMAGE_SIZES, composeImageLayout } from '@/lib/passage-export-layout'
import { closingCardLayout } from '@/lib/passage-video/closing'
import { VIDEO_SIZES } from '@/lib/passage-video/schedule'
import {
  dateRangeLabel,
  combinedTitle,
  embedSize,
  escapeHtml,
  exportablePassages,
  exportZone,
  exportFileName,
  generateEmbed,
  generateStandalonePage,
  playerScript,
  POINT_BUDGET,
  prepareExport,
  safeJson,
  simplifyTracks,
  type ExportInput,
} from '@/lib/passage-export'
import {
  insetNeedsDot,
  insetZoom,
  MAPLIBRE_CSS_SRI,
  MAPLIBRE_CSS_URL,
  MAPLIBRE_JS_SRI,
  MAPLIBRE_JS_URL,
  MAPLIBRE_VERSION,
} from '@/lib/passage-export-style'
import type { CruiseStats, PassageDetail, PassageStats, TimedSegment } from '@/lib/passages'

const STATS: PassageStats = {
  distance_nm: 42.3,
  underway_seconds: 7 * 3600 + 5 * 60,
  mean_sog_kts: 6,
  max_sog_kts: 8,
  fuel_burned_l: 120,
  tws_mean_kts: 12,
  max_gust_kts: 24.4,
  soc_start_pct: null,
  soc_end_pct: null,
  soc_min_pct: null,
}

/** A straight run of `n` fixes, 60 s apart, from (lat, lon) heading east. */
function run(t0: number, n: number, lat = -20.3, lon = 148.9, step = 60): [number, number, number][] {
  return Array.from({ length: n }, (_, i) => [t0 + i * step, lat + Math.sin(i / 7) * 0.01, lon + i * 0.001])
}

function passage(over: Partial<PassageDetail> & { id: string; t0: number; points?: number }): PassageDetail {
  const pts = run(over.t0, over.points ?? 50)
  const base: PassageDetail = {
    id: over.id,
    start: new Date(over.t0 * 1000).toISOString(),
    end: new Date(pts[pts.length - 1][0] * 1000).toISOString(),
    from_name: 'Hamilton Island',
    to_name: 'Airlie Beach',
    title: '',
    notes: '',
    hidden: false,
    edited: false,
    cruise_id: null,
    created_at: '2026-09-14T00:00:00Z',
    stats: STATS,
    timezone: 'Australia/Brisbane',
    track: [pts.map(([, lon, lat]) => [lat, lon] as [number, number])],
    track_times: [pts.map(([t]) => t)],
    replay_track: [pts.map(([, lon, lat]) => [lat, lon] as [number, number])],
    replay_times: [pts.map(([t]) => t)],
  }
  return { ...base, ...over }
}

const T0 = Date.UTC(2026, 8, 14, 0, 0, 0) / 1000 // 14 Sep 2026 00:00Z, 10:00 at UTC+10
const ZONE = { offsetHours: 10, label: 'UTC+10' }

function input(over: Partial<ExportInput> = {}): ExportInput {
  return {
    kind: 'passage',
    title: 'Hamilton to Airlie',
    passages: [passage({ id: 'p1', t0: T0 })],
    units: 'metric',
    zone: ZONE,
    inset: true,
    playSeconds: 30,
    cardId: 'hcp-test',
    ...over,
  }
}

describe('safeJson', () => {
  it('escapes everything that could close or break a script element', () => {
    const out = safeJson({ t: '</script><img src=x onerror=alert(1)> & <!-- \u2028\u2029' })
    expect(out).not.toMatch(/[<>&\u2028\u2029]/)
    expect(JSON.parse(out).t).toBe('</script><img src=x onerror=alert(1)> & <!-- \u2028\u2029')
  })
})

describe('escapeHtml', () => {
  it('escapes markup characters and quotes', () => {
    expect(escapeHtml(`<a href="x">'&'</a>`)).toBe('&lt;a href=&quot;x&quot;&gt;&#39;&amp;&#39;&lt;/a&gt;')
  })
})

describe('simplifyTracks', () => {
  it('keeps every point when under budget', () => {
    const seg: TimedSegment = run(0, 20).map(([t, lon, lat]) => ({ t, lon, lat }))
    expect(simplifyTracks([[seg]], 1500)[0][0]).toHaveLength(20)
  })

  it('fits the budget across passages and keeps segment ends', () => {
    const mk = (t0: number): TimedSegment => run(t0, 4000, -20, 148, 10).map(([t, lon, lat]) => ({ t, lon, lat: lat + Math.sin(lon * 400) * 0.002 }))
    const a = mk(0)
    const b = mk(1_000_000)
    const out = simplifyTracks([[a], [b]], 1500)
    const total = out.flat().reduce((n, s) => n + s.length, 0)
    expect(total).toBeLessThanOrEqual(1500)
    expect(total).toBeGreaterThan(100)
    expect(out[0][0][0]).toEqual(a[0])
    expect(out[0][0].at(-1)).toEqual(a.at(-1))
    expect(out[1][0].at(-1)).toEqual(b.at(-1))
  })

  it('keeps both points around a long pause so the marker does not glide through it', () => {
    const seg: TimedSegment = [
      { t: 0, lat: 0, lon: 0 }, { t: 60, lat: 0, lon: 0.001 }, { t: 120, lat: 0, lon: 0.002 },
      { t: 3000, lat: 0, lon: 0.002 }, { t: 3060, lat: 0, lon: 0.003 }, { t: 3120, lat: 0, lon: 0.004 },
    ]
    const times = simplifyTracks([[seg]], 3)[0][0].map((p) => p.t)
    expect(times).toContain(120)
    expect(times).toContain(3000)
  })
})

describe('nights and dates', () => {
  it('counts boat-local midnights between passages', () => {
    // Arrive 15 Sep 16:00 UTC+10 (06:00Z), leave 16 Sep 07:00 UTC+10 (21:00Z on 15th)
    expect(midnightsSince(Date.UTC(2026, 8, 15, 6) / 1000, Date.UTC(2026, 8, 15, 21) / 1000, 10)).toBe(1)
    // Same local day: no night.
    expect(midnightsSince(Date.UTC(2026, 8, 15, 0) / 1000, Date.UTC(2026, 8, 15, 5) / 1000, 10)).toBe(0)
    // Three local midnights.
    expect(midnightsSince(Date.UTC(2026, 8, 14, 6) / 1000, Date.UTC(2026, 8, 17, 21) / 1000, 10)).toBe(4)
  })

  it('writes a date range in the boat zone', () => {
    const d = (day: number, h = 0) => Date.UTC(2026, 8, day, h) / 1000
    expect(dateRangeLabel(d(14), d(14, 5), 10)).toBe('14 Sep 2026')
    expect(dateRangeLabel(d(14), d(16), 10)).toBe('14 to 16 Sep 2026')
    expect(dateRangeLabel(Date.UTC(2026, 8, 28) / 1000, Date.UTC(2026, 9, 2) / 1000, 10)).toBe('28 Sep to 2 Oct 2026')
    expect(dateRangeLabel(Date.UTC(2026, 11, 30) / 1000, Date.UTC(2027, 0, 2) / 1000, 10)).toBe('30 Dec 2026 to 2 Jan 2027')
    // 20:00Z on the 14th is already the 15th at UTC+10.
    expect(dateRangeLabel(d(14, 20), d(14, 21), 10)).toBe('15 Sep 2026')
  })

  it('titles a hand-picked set from its ends, or by count', () => {
    const a = passage({ id: 'a', t0: T0, from_name: 'Mackay', to_name: 'Scawfell' })
    const b = passage({ id: 'b', t0: T0 + 86400, from_name: 'Scawfell', to_name: 'Hamilton' })
    expect(combinedTitle([b, a])).toBe('Mackay to Hamilton')
    expect(combinedTitle([passage({ id: 'c', t0: T0, from_name: '' })])).toBe('1 passages')
  })
})

describe('prepareExport', () => {
  it('fails fast when there is no track', () => {
    const empty = passage({ id: 'e', t0: T0, track: [], track_times: [], replay_track: [], replay_times: [] })
    expect(() => prepareExport(input({ passages: [empty] }))).toThrow(/no track/)
  })

  it('counts the nights across the selection, and names where each passage set out from and arrived', () => {
    const a = passage({ id: 'a', t0: T0, from_name: 'Mackay', to_name: 'Scawfell' })
    const b = passage({ id: 'b', t0: T0 + 3 * 86400, from_name: 'Scawfell', to_name: 'Hamilton' })
    const data = prepareExport(input({ kind: 'combined', passages: [b, a] }))
    expect(data.passages.map((p) => [p.f, p.t])).toEqual([['Mackay', 'Scawfell'], ['Scawfell', 'Hamilton']])
    expect(data.stats.find((s) => s.l === 'Nights')?.v).toBe('3')
  })

  it('carries no clock of its own for the nights: the page works its stays out as the replay does', () => {
    const data = prepareExport(input({ kind: 'combined', passages: [passage({ id: 'a', t0: T0 }), passage({ id: 'b', t0: T0 + 3 * 86400 })] }))
    expect(Object.keys(data)).not.toContain('nightSeconds')
    expect(Object.keys(data)).not.toContain('nightCap')
    expect(Object.keys(data.passages[1])).not.toContain('nb')
  })

  it('gives each passage its own colour and its heading when untitled', () => {
    const a = passage({ id: 'a', t0: T0, title: 'Leg one' })
    const b = passage({ id: 'b', t0: T0 + 86400 })
    const data = prepareExport(input({ kind: 'combined', passages: [a, b] }))
    expect(Object.keys(data.passages[0].l[0])).toEqual(['a', 'b'])
    expect(data.passages.map((p) => p.n)).toEqual(['Leg one', 'Hamilton Island → Airlie Beach'])
  })

  it('colours leg by leg when a join sign falls inside a passage', () => {
    const a = passage({ id: 'a', t0: T0 })
    const b = passage({ id: 'b', t0: T0 + 86400 })
    const mid = (T0 + 1500) * 1000
    const data = prepareExport(input({ kind: 'combined', passages: [a, b], joins: [{ t_ms: mid, starts_leg: true }, { t_ms: Date.parse(b.start), starts_leg: true }] }))
    expect(data.passages[0].l).toHaveLength(2)
    expect(data.passages[0].l[0].b).toBe(data.passages[0].l[1].a)
    expect(data.passages[1].l).toHaveLength(1)
    // Three legs in all, which the page and the images colour one after another.
    expect(data.passages.flatMap((p) => p.l)).toHaveLength(3)
  })

  it('stays under the point budget for a long track', () => {
    const long = passage({ id: 'l', t0: T0, points: 6000 })
    const data = prepareExport(input({ passages: [long] }))
    expect(data.passages[0].s.flat().length).toBeLessThanOrEqual(POINT_BUDGET)
  })
})

describe('stats strip', () => {
  it('shows distance, underway, fuel and gust for one passage, in the operator units', () => {
    const metric = prepareExport(input()).stats
    expect(metric.map((s) => s.l)).toEqual(['Distance', 'Underway', 'Fuel', 'Max gust'])
    expect(metric.find((s) => s.l === 'Fuel')?.v).toBe('120 L')
    expect(metric.find((s) => s.l === 'Distance')?.v).toBe('42.3 nm')
    expect(metric.find((s) => s.l === 'Underway')?.v).toBe('7 h 05 m')
    expect(metric.find((s) => s.l === 'Max gust')?.v).toBe('24.4 kn')
    const imperial = prepareExport(input({ units: 'imperial' })).stats
    expect(imperial.find((s) => s.l === 'Fuel')?.v).toBe('32 gal')
  })

  it('leaves out figures the log did not record', () => {
    const p = passage({ id: 'p', t0: T0, stats: { ...STATS, fuel_burned_l: null, max_gust_kts: null } })
    const strip = prepareExport(input({ passages: [p] })).stats
    expect(strip.map((s) => s.l)).toEqual(['Distance', 'Underway'])
    expect(strip.some((s) => s.v === '--')).toBe(false)
  })

  it('omits fuel for a combined selection when any passage lacks it, rather than undercount', () => {
    const a = passage({ id: 'a', t0: T0 })
    const b = passage({ id: 'b', t0: T0 + 86400, stats: { ...STATS, fuel_burned_l: null } })
    const strip = prepareExport(input({ kind: 'combined', passages: [a, b] })).stats
    expect(strip.some((s) => s.l === 'Fuel')).toBe(false)
    expect(strip.find((s) => s.l === 'Distance')?.v).toBe('84.6 nm')
  })

  it('uses the cruise figures, with nights counted the way the cruise page counts them', () => {
    const cruiseStats = {
      passage_count: 2, distance_nm: 100, underway_seconds: 36000, nights: 5, fuel_burned_l: 300,
      underway_max_gust_kts: 20, anchor_max_gust_kts: 33,
    } as CruiseStats
    const two = [passage({ id: 'a', t0: T0 }), passage({ id: 'b', t0: T0 + 5 * 86400 })]
    const data = prepareExport(input({ kind: 'cruise', cruiseStats, passages: two }))
    expect(cruiseStats.nights).toBe(5)
    expect(data.stats.map((s) => [s.l, s.v])).toEqual([
      ['Distance', '100.0 nm'], ['Underway', '10 h 00 m'], ['Passages', '2'], ['Nights', '5'], ['Fuel', '300 L'], ['Max gust', '33.0 kn'],
    ])
  })
})

describe('the number of passages on the strip', () => {
  const cruiseStats = {
    passage_count: 3, distance_nm: 100, underway_seconds: 36000, nights: 5, fuel_burned_l: 300,
    underway_max_gust_kts: 20, anchor_max_gust_kts: 33,
  } as CruiseStats
  const three = () => [passage({ id: 'a', t0: T0 }), passage({ id: 'b', t0: T0 + 86400 }), passage({ id: 'c', t0: T0 + 2 * 86400 })]
  const count = (stats: { l: string; v: string }[]) => stats.find((s) => s.l === 'Passages')?.v
  const labels = (stats: { l: string; v: string }[]) => stats.map((s) => s.l)
  const withGust = (list: PassageDetail[]) => list.map((p) => ({ ...p, stats: { ...p.stats, max_gust_kts: 31, fuel_burned_l: 40 } }))

  it('shows the count for a cruise, and for a selection of more than one', () => {
    expect(count(prepareExport(input({ kind: 'cruise', cruiseStats, passages: three() })).stats)).toBe('3')
    expect(count(prepareExport(input({ kind: 'combined', passages: three() })).stats)).toBe('3')
  })

  it('puts it after the time underway and keeps the strongest gust, last', () => {
    const combined = prepareExport(input({ kind: 'combined', passages: withGust(three()) })).stats
    const cruise = prepareExport(input({ kind: 'cruise', cruiseStats, passages: three() })).stats
    expect(labels(combined)).toEqual(['Distance', 'Underway', 'Passages', 'Nights', 'Fuel', 'Max gust'])
    expect(labels(cruise)).toEqual(['Distance', 'Underway', 'Passages', 'Nights', 'Fuel', 'Max gust'])
  })

  it('does not show it for a single passage, whose strip is as it was', () => {
    const strip = prepareExport(input()).stats
    expect(count(strip)).toBeUndefined()
    expect(labels(strip)).toEqual(['Distance', 'Underway', 'Fuel', 'Max gust'])
  })

  it('does not show it for a cruise of one passage, which keeps its gust', () => {
    const one = { ...cruiseStats, passage_count: 1 } as CruiseStats
    const strip = prepareExport(input({ kind: 'cruise', cruiseStats: one, passages: [passage({ id: 'a', t0: T0 })] })).stats
    expect(count(strip)).toBeUndefined()
    expect(labels(strip)).toContain('Max gust')
  })

  it('does not show it for a selection left with one passage that has a track', () => {
    const bare = passage({ id: 'bare', t0: T0 + 86400 })
    bare.track = []
    bare.track_times = []
    const strip = prepareExport(input({ kind: 'combined', passages: withGust([passage({ id: 'a', t0: T0 }), bare]) })).stats
    expect(count(strip)).toBeUndefined()
    expect(labels(strip)).toContain('Max gust')
  })

  it('counts a selection by the passages the export carries, so it agrees with the distance beside it', () => {
    const bare = passage({ id: 'bare', t0: T0 + 3 * 86400 })
    bare.track = []
    bare.track_times = []
    const stats = prepareExport(input({ kind: 'combined', passages: [...three(), bare] })).stats
    expect(count(stats)).toBe('3')
    expect(stats.find((s) => s.l === 'Distance')?.v).toBe(prepareExport(input({ kind: 'combined', passages: three() })).stats.find((s) => s.l === 'Distance')?.v)
  })

  it('counts a cruise by its own figure, as the cruise page does, even when one passage has no track', () => {
    const four = { ...cruiseStats, passage_count: 4 } as CruiseStats
    const bare = passage({ id: 'bare', t0: T0 + 3 * 86400 })
    bare.track = []
    bare.track_times = []
    expect(count(prepareExport(input({ kind: 'cruise', cruiseStats: four, passages: [...three(), bare] })).stats)).toBe('4')
  })

  describe('where the strip is drawn', () => {
    // Text wider than the real bold fonts: 0.75 em for a capital (Helvetica Bold's widest, M and W, are 0.83 but the labels are mostly
    // 0.7 to 0.75), 0.6 em for everything else (bold digits are 0.556). A fit here is a fit in the browser.
    const measure = (t: string, f: string) => {
      const px = Number(/(\d+)px/.exec(f)![1])
      return [...t].reduce((n, ch) => n + px * (/[A-Z]/.test(ch) ? 0.75 : 0.6), 0)
    }
    const stats = prepareExport(input({
      kind: 'cruise',
      cruiseStats: { ...cruiseStats, distance_nm: 486.4, underway_seconds: 27 * 3600 + 900, nights: 12, fuel_burned_l: 212, underway_max_gust_kts: 33 } as CruiseStats,
      passages: three(),
    })).stats
    const title = 'Fairey Reef to Blue Pearl Bay'
    const dates = '24 Oct to 28 Oct 2026'
    const shown = (l: { stats: { label: { text: string } }[] }) => l.stats.map((s) => s.label.text)
    const upToFuel = ['DISTANCE', 'UNDERWAY', 'PASSAGES', 'NIGHTS', 'FUEL']

    it('on both images, the blog card and the 2:1 image keep every figure including the gust', () => {
      for (const kind of ['og', 'wide'] as const) {
        const z = IMAGE_SIZES[kind]
        const l = composeImageLayout({ width: z.width, height: z.height, title, dates, stats, inset: false }, measure)
        expect(shown(l)).toEqual([...upToFuel, 'MAX GUST'])
      }
    })

    it('on satellite images the longer credit does not cost the fuel: it takes a line of its own', () => {
      for (const kind of ['og', 'wide'] as const) {
        const z = IMAGE_SIZES[kind]
        const l = composeImageLayout({ width: z.width, height: z.height, title, dates, stats, inset: false, satellite: true }, measure)
        expect(shown(l).slice(0, 5)).toEqual(upToFuel)
        // Below the figures, inside the image.
        expect(l.attribution.y).toBeGreaterThan(l.stats[0].value.y)
        expect(l.attribution.y).toBeLessThanOrEqual(z.height)
        expect(l.band.y + l.band.h).toBe(z.height)
      }
    })

    it('on the closing card of a video, landscape and portrait, with and without satellite', () => {
      for (const o of ['landscape', 'portrait'] as const) {
        for (const satellite of [false, true]) {
          const c = closingCardLayout(VIDEO_SIZES[o], { title, dates, stats }, satellite, measure)
          expect(shown(c.layout).slice(0, 5)).toEqual(upToFuel)
          expect(c.brand.y).toBeLessThan(c.layout.band.y)
        }
      }
    })

    it('drops the gust first when the room is tight', () => {
      const l = composeImageLayout({ width: 800, height: 630, title, dates, stats, inset: false }, measure)
      expect(shown(l)).toEqual(upToFuel.slice(0, shown(l).length))
      expect(shown(l)).not.toContain('MAX GUST')
    })
  })
})

describe('overview inset framing', () => {
  it('shows the coast, not the track: zoom 2.5 to 5, with a dot when the box would vanish', () => {
    const data = prepareExport(input())
    expect(data.insetZoom).toBeGreaterThanOrEqual(2.5)
    expect(data.insetZoom).toBeLessThanOrEqual(5)
    expect(insetZoom([148, -20.4, 149, -19.9])).toBeCloseTo(Math.log2(360 / (1.0 * 25)), 5)
    expect(insetZoom([148, -20, 148.001, -20.001])).toBe(5)
    expect(insetZoom([100, -40, 160, 0])).toBe(2.5)
    expect(insetNeedsDot([148, -20, 148.01, -20.01], 5)).toBe(true)
    expect(insetNeedsDot([148, -20.4, 149, -19.9], 3.8)).toBe(false)
    // The fixture track is about 0.05 degrees across: a dot.
    expect(data.insetDot).toBe(true)
  })
})

describe('overview corner and zoom in the export', () => {
  it('adds the zoom steps to the automatic zoom, keeps the corner, and decides the dot on the final zoom', () => {
    const auto = prepareExport(input())
    expect(auto.insetCorner).toBe('top-right')
    const closer = prepareExport(input({ insetView: { corner: 'bottom-left', zoomOffset: 2 } }))
    expect(closer.insetCorner).toBe('bottom-left')
    expect(closer.insetZoom).toBeCloseTo(Math.min(12, auto.insetZoom + 2), 2)
    const wider = prepareExport(input({ insetView: { corner: 'top-left', zoomOffset: -3 } }))
    expect(wider.insetZoom).toBeCloseTo(Math.max(0, auto.insetZoom - 3), 2)
    // The fixture track is tiny: a dot at zoom 5, and still a dot three steps wider (about 2 NM across the box at zoom 2).
    expect(auto.insetDot).toBe(true)
    expect(wider.insetDot).toBe(insetNeedsDot(auto.bounds, wider.insetZoom))
  })

  it('treats a new corner or step as a new export, not the cached one', () => {
    const first = input()
    const a = prepareExport(first)
    expect(prepareExport({ ...first })).toBe(a)
    const b = prepareExport({ ...first, insetView: { corner: 'bottom-right', zoomOffset: 0 } })
    expect(b).not.toBe(a)
    const c = prepareExport({ ...first, insetView: { corner: 'bottom-right', zoomOffset: 1 } })
    expect(c).not.toBe(b)
    expect(c.insetZoom).not.toBe(b.insetZoom)
  })
})

describe('nights agree with the cruise page', () => {
  // Server rule: boat-local midnights from the first departure to the last arrival.
  it('counts a night at sea and matches the cruise figure', () => {
    // Leg one leaves 14 Sep 20:00 UTC+10 and arrives 15 Sep 06:00 after ten hours: one midnight at sea.
    const leg1Start = Date.UTC(2026, 8, 14, 10) / 1000
    const leg1 = passage({ id: 'a', t0: leg1Start, points: 601 })
    // Two nights at anchor (the 16 Sep and 17 Sep midnights); leg two leaves 17 Sep 07:00.
    const leg2 = passage({ id: 'b', t0: Date.UTC(2026, 8, 16, 21) / 1000, points: 50 })
    const cruiseStats = {
      passage_count: 2, distance_nm: 50, underway_seconds: 40000, fuel_burned_l: null,
      underway_max_gust_kts: null, anchor_max_gust_kts: null,
      // 15, 16 and 17 Sep midnights between first departure and last arrival.
      nights: 3,
    } as CruiseStats
    const data = prepareExport(input({ kind: 'cruise', cruiseStats, passages: [leg1, leg2] }))
    expect(data.stats.find((s) => s.l === 'Nights')?.v).toBe(String(cruiseStats.nights))
  })
})

describe('what an export carries', () => {
  it('orders passages and drops trackless ones the same way for the zone, file date and card', () => {
    const empty = passage({ id: 'e', t0: T0 - 86400, track: [], track_times: [], timezone: 'America/Denver' })
    const later = passage({ id: 'l', t0: T0 + 86400, timezone: 'Australia/Sydney' })
    const first = passage({ id: 'f', t0: T0, timezone: 'Australia/Brisbane' })
    expect(exportablePassages([later, empty, first]).map((x) => x.p.id)).toEqual(['f', 'l'])
    expect(exportZone([later, empty, first])).toEqual({ offsetHours: 10, label: 'UTC+10' })
    const data = prepareExport(input({ kind: 'combined', passages: [later, empty, first] }))
    expect(data.start).toBe(T0)
  })

  it('reuses the prepared data for the same input', () => {
    const i = input()
    expect(prepareExport(i)).toBe(prepareExport({ ...i }))
    expect(prepareExport({ ...i, playSeconds: 60 })).not.toBe(prepareExport(i))
  })
})

describe('generateEmbed', () => {
  it('loads MapLibre 5.24.0 from jsDelivr with integrity hashes', () => {
    const html = generateEmbed(input())
    expect(html).toContain('https://cdn.jsdelivr.net/npm/maplibre-gl@5.24.0/dist/maplibre-gl.js')
    expect(html).toContain('https://cdn.jsdelivr.net/npm/maplibre-gl@5.24.0/dist/maplibre-gl.css')
    expect(html).toContain(`integrity="${MAPLIBRE_JS_SRI}"`)
    expect(html).toContain(`integrity="${MAPLIBRE_CSS_SRI}"`)
    expect(html).toContain('crossorigin="anonymous"')
  })

  it('uses the Voyager style with OpenSeaMap seamarks', () => {
    const html = generateEmbed(input())
    expect(html).toContain('https://basemaps.cartocdn.com/gl/voyager-gl-style/style.json')
    expect(html).toContain('https://tiles.openseamap.org/seamark/{z}/{x}/{y}.png')
    expect(html).toContain('OpenSeaMap contributors')
  })

  it('never points back at the boat', () => {
    const html = generateEmbed(input({ kind: 'combined', passages: [passage({ id: 'a', t0: T0 }), passage({ id: 'b', t0: T0 + 86400 })] }))
    expect(html).not.toMatch(/\/api\//)
    expect(html).not.toMatch(/localhost|127\.0\.0\.1|100\.\d+\.\d+\.\d+|192\.168\.|\.ts\.net|\.local\b|apiBaseUrl/)
    const hosts = new Set([...html.matchAll(/https?:\/\/([^/"'\s\\{]+)/g)].map((m) => m[1]))
    expect([...hosts].sort()).toEqual(['basemaps.cartocdn.com', 'cdn.jsdelivr.net', 's3.amazonaws.com', 'tiles.openseamap.org'])
  })

  it('cannot be broken out of by a malicious title', () => {
    const evil = '</script><img src=x onerror=alert(1)>'
    const p = passage({ id: 'p', t0: T0, title: evil, to_name: evil, from_name: evil })
    const html = generateEmbed(input({ kind: 'combined', title: evil, passages: [p, passage({ id: 'q', t0: T0 + 3 * 86400 })] }))
    expect(html).not.toContain('<img')
    expect(html).not.toContain(evil)
    // Exactly the elements the generator wrote: link, three scripts' worth.
    expect(html.match(/<\/script>/g)).toHaveLength(3)
    expect(html.match(/<script/g)).toHaveLength(3)
    const json = html.match(/<script type="application\/json" id="hcp-test-data">([\s\S]*?)<\/script>/)?.[1] ?? ''
    expect(JSON.parse(json).title).toBe(evil)
  })

  it('sets visible text with textContent only', () => {
    expect(playerScript('x')).not.toMatch(/innerHTML|outerHTML|insertAdjacentHTML|document\.write/)
  })

  it('scopes its styles to the card id and gives each card its own', () => {
    const a = generateEmbed(input({ cardId: 'hcp-one' }))
    const b = generateEmbed(input({ cardId: 'hcp-two' }))
    expect(a).toContain('id="hcp-one"')
    expect(a).not.toContain('hcp-two')
    expect(b).toContain('id="hcp-two"')
    const css = a.match(/<style>([\s\S]*?)<\/style>/)?.[1] ?? ''
    expect(css.length).toBeGreaterThan(1000)
    const selectors = css.split('}').map((r) => r.split('{')[0].trim()).filter((s) => s && !s.startsWith('@'))
    for (const sel of selectors) {
      for (const one of sel.split(',')) expect(one.trim()).toMatch(/^#hcp-one/)
    }
    expect(css).not.toContain('HCP_ID')
  })

  it('generates a random id when none is given and rejects an unsafe one', () => {
    const { cardId: _unused, ...rest } = input()
    void _unused
    const html = generateEmbed(rest)
    expect(html).toMatch(/id="hcp-[a-z0-9]{10}"/)
    expect(() => generateEmbed(input({ cardId: 'x" onload="y' }))).toThrow(/Invalid card id/)
  })

  it('carries the play length chosen at export', () => {
    for (const playSeconds of [15, 30, 60] as const) {
      expect(prepareExport(input({ playSeconds })).play).toBe(playSeconds)
    }
  })

  it('does not start playing by itself', () => {
    const html = generateEmbed(input())
    expect(html).toContain('class="hcp hcp-idle"')
    expect(html).toContain('<button type="button" class="hcp-btn">')
  })
})

describe('generateEmbed, opened from a map button', () => {
  it('is the inline card, with no launcher or dialog, unless asked', () => {
    for (const html of [generateEmbed(input()), generateEmbed(input({ modal: false }))]) {
      expect(html).not.toContain('hcp-launch')
      expect(html).not.toContain('<dialog')
      expect(html).not.toContain('HcPlayer.initModal(')
      expect(html).toContain('HcPlayer.initCard("hcp-test"')
    }
    expect(generateEmbed(input({ modal: false }))).toBe(generateEmbed(input()))
  })

  it('shows a launcher with the title and dates as escaped text, and a labelled dialog around the card', () => {
    const html = generateEmbed(input({ modal: true, title: 'Trip <b>&</b> back' }))
    expect(html).toMatch(/<button type="button" id="hcp-test-launch" class="hcp-launch">/)
    expect(html).toContain('Trip &lt;b&gt;&amp;&lt;/b&gt; back')
    expect(html).not.toContain('Trip <b>')
    expect(html).toContain('14 Sep 2026')
    expect(html).toContain('Play the passage')
    const launcher = html.match(/<button type="button" id="hcp-test-launch"[\s\S]*?<\/button>/)?.[0] ?? ''
    expect(launcher).toContain('<svg')
    expect(launcher).toContain('aria-hidden="true"')
    const dialog = html.match(/<dialog id="hcp-test-dialog" class="hcp-modal" aria-label="Passage map">([\s\S]*)<\/dialog>/)?.[1] ?? ''
    expect(dialog).toContain('<div id="hcp-test" class="hcp hcp-idle">')
    expect(dialog).toContain('aria-label="Close"')
    expect(dialog).toContain('hcp-btn')
    expect(html.indexOf('hcp-test-launch')).toBeLessThan(html.indexOf('<dialog'))
  })

  it('opens through initModal instead of initCard', () => {
    const html = generateEmbed(input({ modal: true }))
    expect(html).toContain('HcPlayer.initModal("hcp-test", ')
    expect(html).not.toContain('HcPlayer.initCard(')
    expect(playerScript('x', true)).toContain('initModal("x"')
  })

  it('leaves MapLibre to the first press: no stylesheet or script tag, the addresses and hashes in the call', () => {
    const html = generateEmbed(input({ modal: true }))
    expect(html).not.toMatch(/<link\b/)
    expect(html).not.toMatch(/<script[^>]*\bsrc=/)
    const call = html.match(/HcPlayer\.initModal\(([^\n]*)\);/)?.[1] ?? ''
    expect(call).toContain(JSON.stringify({ js: MAPLIBRE_JS_URL, jsSri: MAPLIBRE_JS_SRI, css: MAPLIBRE_CSS_URL, cssSri: MAPLIBRE_CSS_SRI }))
    expect(call).toContain('document')
    // The inline card still loads it with the page.
    const inline = generateEmbed(input())
    expect(inline).toContain(`<link rel="stylesheet" href="${MAPLIBRE_CSS_URL}" integrity="${MAPLIBRE_CSS_SRI}" crossorigin="anonymous">`)
    expect(inline).toContain(`<script src="${MAPLIBRE_JS_URL}" integrity="${MAPLIBRE_JS_SRI}" crossorigin="anonymous"></script>`)
    expect(inline).toContain('HcPlayer.initCard("hcp-test", window.maplibregl, document)')
  })

  it('scopes the launcher and dialog styles to the card id and resets the theme', () => {
    const html = generateEmbed(input({ modal: true, cardId: 'hcp-one' }))
    const css = html.match(/<style>([\s\S]*?)<\/style>/)?.[1] ?? ''
    expect(css).not.toContain('HCP_ID')
    expect(css).toContain('#hcp-one-launch')
    expect(css).toContain('#hcp-one-dialog')
    expect(css).toContain('#hcp-one-dialog::backdrop')
    const selectors = css.split('}').map((r) => r.split('{')[0].trim()).filter((s) => s && !s.startsWith('@'))
    for (const sel of selectors) for (const one of sel.split(',')) expect(one.trim()).toMatch(/^#hcp-one/)
  })

  it('gives the launcher and dialog the card colours through the same variables', () => {
    const css = generateEmbed(input({ modal: true, cardId: 'hcp-one' })).match(/<style>([\s\S]*?)<\/style>/)?.[1] ?? ''
    expect(css).toMatch(/#hcp-one, #hcp-one-launch, #hcp-one-dialog \{\s*--hcp-ink: #1c1917;/)
    const modalPart = css.slice(css.indexOf('#hcp-one-launch {'))
    for (const colour of ['#1c1917', '#e7e5e4', '#57534e', '#0369a1']) expect(modalPart).not.toContain(colour)
  })

  it('keeps the page safe from a malicious title', () => {
    const evil = '</script><img src=x onerror=alert(1)>'
    const html = generateEmbed(input({ modal: true, title: evil }))
    expect(html).not.toContain('<img')
    expect(html).not.toContain(evil)
    expect(html.match(/<script/g)).toHaveLength(2) // the card's data and its player; MapLibre is loaded by the player
  })

  it('reports the size as the exact byte length of the embed, modal and inline', () => {
    const bytes = (s: string) => new TextEncoder().encode(s).length
    expect(embedSize(input({ modal: true }))).toBe(bytes(generateEmbed(input({ modal: true }))))
    expect(embedSize(input())).toBe(bytes(generateEmbed(input())))
  })

  it('goes in the standalone page unchanged', () => {
    const page = generateStandalonePage(input({ modal: true }))
    expect(page).toContain('id="hcp-test-launch"')
    expect(page).toContain('<dialog')
  })
})

describe('generateStandalonePage', () => {
  it('wraps the snippet in a full page with an escaped title', () => {
    const page = generateStandalonePage(input({ title: '<b>Trip & back</b>' }))
    expect(page.startsWith('<!doctype html>')).toBe(true)
    expect(page).toContain('<title>&lt;b&gt;Trip &amp; back&lt;/b&gt;</title>')
    expect(page).toContain('id="hcp-test"')
    expect(page).toContain('name="viewport"')
  })
})

describe('exportFileName', () => {
  it('builds a plain name from the title and the boat-local first date', () => {
    expect(exportFileName('Hamilton → Airlie Beach', T0 + 20 * 3600, 10, 'png')).toBe('hamilton-airlie-beach-2026-09-15.png')
    expect(exportFileName('Café “Déjà vu”!', T0, 10, 'html')).toBe('cafe-deja-vu-2026-09-14.html')
    expect(exportFileName('  ///  ', T0, 10, 'png')).toBe('passage-2026-09-14.png')
  })
})

describe('the pinned MapLibre files', () => {
  const dist = join(__dirname, '../../node_modules/maplibre-gl/dist')
  const sri = (file: string) => `sha384-${createHash('sha384').update(readFileSync(join(dist, file))).digest('base64')}`

  it('match the installed 5.24.0 build, so the integrity hashes cannot go stale', () => {
    const pkg = JSON.parse(readFileSync(join(dist, '../package.json'), 'utf8')) as { version: string }
    expect(pkg.version).toBe(MAPLIBRE_VERSION)
    expect(sri('maplibre-gl.js')).toBe(MAPLIBRE_JS_SRI)
    expect(sri('maplibre-gl.css')).toBe(MAPLIBRE_CSS_SRI)
  })
})
