import { inventorySectionOf, settingsSectionOf, type AppLocation, type PanelId } from '@/lib/app-location'
import type { SettingsSectionId } from '@/components/settings/settings-nav'
import type { InventorySectionId } from '@/lib/inventory-sections'
import { normalizePath, slugifyHeading } from '@/lib/markdown-links'

// slugifyHeading and normalizePath now live in markdown-links.ts (note-links.ts
// needs the slugger too, and importing a help module from a notes module would
// be the wrong dependency direction). Re-exported here unchanged so every
// existing import of these two names from '@/lib/help-links' keeps working.
export { slugifyHeading, normalizePath }

// ADR 0095: the in-app help. Pure and React-free, like app-location.ts and
// mate-screen.ts - it turns app state into "where in the help does this
// screen live" without importing App.tsx (which would create a cycle) and
// without pulling react-markdown or any DOM API into a module that's tested
// as plain data.

/** A page in the embedded help, and optionally a heading on it to land on. */
export interface HelpTarget {
  page: string
  heading?: string
}

/** The hand-written contents page - what the sidebar's Help item opens. */
export const HELP_INDEX: HelpTarget = { page: 'index' }

/**
 * Every dashboard/panel screen's help target, keyed by PanelId. This is a
 * `Record`, not a lookup function with a default case, so adding a PanelId in
 * app-location.ts without adding a row here is a compile error rather than a
 * silent fallback to the index.
 *
 * `settings`, `inventory` and `display` are never actually read through this
 * table - helpTargetFor branches settings and inventory off to their own
 * per-section tables before consulting this one, and the wall display route
 * (ADR 0110) mounts no Help affordance at all (App.tsx's kiosk-route early
 * return precedes the header, sidebar and every sheet). All three rows exist
 * purely so the Record stays total.
 */
export const PANEL_HELP_TARGETS: Record<PanelId, HelpTarget> = {
  forecast: { page: 'features/forecast' },
  radar: { page: 'features/dashboard', heading: 'Windy' },
  'anchor-watch': { page: 'features/anchor-watch' },
  alarms: { page: 'features/alarms' },
  assistant: { page: 'features/assistant' },
  // Revision "one panel, not three" (2026-09-20): Documents now renders
  // capture, notes and manuals as well as the file library, so its help
  // target covers docs/features/documents.md AND the dedicated
  // notes-and-the-manual.md page is reached from within that page's own
  // links rather than a second PANEL_HELP_TARGETS row - there is no longer
  // a second panel for a second row to point at.
  documents: { page: 'features/documents' },
  // Unreachable (see above) - set to the Equipment section's own target,
  // for totality (mirrors settings' own row just below).
  inventory: { page: 'features/inventory-tracking', heading: 'Equipment' },
  // Reachable, unlike the others: the management surface (ADR 0112)
  // mounts the ordinary header, so its Help affordance resolves here.
  'wall-displays': { page: 'features/dashboard', heading: 'Wall displays' },
  inbox: { page: 'features/inbox' },
  passages: { page: 'features/passages' },
  watches: { page: 'features/watches' },
  jobs: { page: 'features/jobs' },
  // Unreachable (see above) - set to General's target for totality.
  settings: { page: 'index' },
  // Unreachable (see above) - the help index, for totality.
  display: HELP_INDEX,
}

/** Every Settings section's help target, keyed by SettingsSectionId. Same
 * exhaustive-Record reasoning as PANEL_HELP_TARGETS above. */
export const SETTINGS_HELP_TARGETS: Record<SettingsSectionId, HelpTarget> = {
  // Units is documented nowhere yet - stated explicitly rather than pointed
  // at a page that doesn't cover it.
  general: HELP_INDEX,
  'boat-ui': { page: 'features/dashboard', heading: 'Battery & Power' },
  signalk: { page: 'reference/configuration', heading: 'SignalK' },
  influxdb: { page: 'reference/configuration', heading: 'Environment variables' },
  'anchor-watch': { page: 'features/anchor-watch', heading: 'The rode planner' },
  alarms: { page: 'features/alarms', heading: 'Getting told' },
  assistant: { page: 'how-to/set-up-the-assistant', heading: '2. Configure it in Helmcentral' },
  'hot-water': { page: 'features/hot-water' },
  'offline-coastline': { page: 'features/offline-coastline' },
  'saved-places': { page: 'features/place-names', heading: 'Places you give Mate' },
  'outside-assistants': { page: 'features/outside-assistants' },
  plugins: { page: 'reference/plugins' },
  security: { page: 'reference/configuration', heading: 'Security' },
  'security-alarm': { page: 'how-to/set-up-the-security-alarm' },
  logs: HELP_INDEX,
  import: { page: 'features/import' },
}

/** Every Inventory section's help target, keyed by InventorySectionId - ADR
 * 0123 moved equipment profiles out of SETTINGS_HELP_TARGETS.equipment into
 * this table's own 'profiles' row, alongside the new 'equipment' and
 * 'locations' rows, all three pointed at their own heading on the single
 * inventory-tracking feature page. Same exhaustive-Record reasoning as the
 * two tables above. */
export const INVENTORY_HELP_TARGETS: Record<InventorySectionId, HelpTarget> = {
  equipment: { page: 'features/inventory-tracking', heading: 'Equipment' },
  maintenance: { page: 'features/maintenance' },
  profiles: { page: 'features/inventory-tracking', heading: 'Profiles' },
  locations: { page: 'features/inventory-tracking', heading: 'Locations' },
  stocktake: { page: 'features/inventory-tracking', heading: 'Doing a stocktake' },
}

/** Where the dashboard grid itself (panel === null) opens in the help. */
export const DASHBOARD_HELP_TARGET: HelpTarget = { page: 'features/dashboard' }

/**
 * The empty-page prompt's own link (ADR 0107) — a page with nothing on it
 * yet points straight at the how-to for building one, rather than the
 * general dashboard feature page DASHBOARD_HELP_TARGET above sends the
 * header `?` to.
 */
export const CREATE_PAGE_HELP_TARGET: HelpTarget = { page: 'how-to/create-a-dashboard-page' }

/** The contextual `?`'s target for the screen `location` currently shows. */
export function helpTargetFor(location: AppLocation): HelpTarget {
  if (location.panel === null) return DASHBOARD_HELP_TARGET
  if (location.panel === 'settings') return SETTINGS_HELP_TARGETS[settingsSectionOf(location.route)]
  if (location.panel === 'inventory') return INVENTORY_HELP_TARGETS[inventorySectionOf(location.route)]
  return PANEL_HELP_TARGETS[location.panel]
}

/** Where a link found inside a rendered help page's markdown should go. */
export type HelpLink =
  | { kind: 'anchor'; hash: string }
  | { kind: 'page'; page: string; hash?: string }
  | { kind: 'external'; url: string }

// Matches the backend's own hardcoded repo reference (openrouter_client.go's
// HTTP-Referer, webpush_notify.go's webPushSubscriber) - one canonical
// spelling of "this project on GitHub" rather than a second copy that can
// drift from it.
export const REPO_URL = 'https://github.com/gterrill/helmcentral'

const RELEASE_TAG = /^v\d+\.\d+\.\d+$/

/**
 * Where the notes for `version` live, or null when it is not a release tag.
 * A dev or between-release build has no published notes, so it gets no link
 * rather than one that 404s.
 */
export function releaseNotesUrl(version: string): string | null {
  return RELEASE_TAG.test(version) ? `${REPO_URL}/releases/tag/${version}` : null
}

function splitHash(href: string): [string, string | undefined] {
  const index = href.indexOf('#')
  return index === -1 ? [href, undefined] : [href.slice(0, index), href.slice(index + 1)]
}

// A help page id's "directory": the part before its last slash, or '' for
// a root-level id like "index" (mirroring how loadHelp derives the id
// itself from a file path under help/).
function pageDirectory(pageId: string): string {
  const index = pageId.lastIndexOf('/')
  return index === -1 ? '' : pageId.slice(0, index)
}

const HELP_PAGE_PATH = /^docs\/(features|how-to|reference)\/(.+)\.md$/

// Resolves a markdown link's `href`, found on the page named `currentPageId`,
// to where the Help sheet should send the operator: an anchor on the same
// page, another in-tree help page, or an external GitHub URL for anything
// the help doesn't stage (adr/, examples/, the repo root, dotfiles).
export function resolveHelpHref(href: string, currentPageId: string): HelpLink {
  if (href.startsWith('#')) return { kind: 'anchor', hash: href.slice(1) }
  if (/^(https?:|mailto:)/.test(href)) return { kind: 'external', url: href }

  const [hrefPath, hash] = splitHash(href)
  const directory = pageDirectory(currentPageId)
  const joined = directory ? `docs/${directory}/${hrefPath}` : `docs/${hrefPath}`
  const normalized = normalizePath(joined)

  const helpMatch = HELP_PAGE_PATH.exec(normalized)
  const pageId = normalized === 'docs/index.md' ? 'index' : helpMatch ? `${helpMatch[1]}/${helpMatch[2]}` : null

  if (pageId !== null) {
    return hash ? { kind: 'page', page: pageId, hash } : { kind: 'page', page: pageId }
  }

  const isDirectoryLink = href.endsWith('/')
  const url = `${REPO_URL}/${isDirectoryLink ? 'tree' : 'blob'}/main/${normalized}`
  return { kind: 'external', url: hash ? `${url}#${hash}` : url }
}

// Strips body's leading "# Title" line (and the blank line after it) - the
// Help sheet's own header already shows the title, so the body would
// otherwise repeat it.
export function helpBodyWithoutTitle(body: string): string {
  const newlineIndex = body.indexOf('\n')
  const firstLine = newlineIndex === -1 ? body : body.slice(0, newlineIndex)
  if (!firstLine.startsWith('# ')) return body
  const rest = newlineIndex === -1 ? '' : body.slice(newlineIndex + 1)
  return rest.replace(/^\n+/, '')
}
