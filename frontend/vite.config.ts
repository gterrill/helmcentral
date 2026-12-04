import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vitest/config'

import { passagePlayer } from './vite-plugin-passage-player.ts'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const apiProxyTarget = process.env.VITE_API_PROXY_TARGET || 'http://localhost:8080'

// The suite runs on UTC whatever machine runs it. Screens read the boat's
// zone, never the device's, so a test that needs a zone names one, and a zone
// that differs from the runner's is how a test proves it. TZ has to be in the
// environment before the test workers start: setting it from inside a worker
// does not change the zone Date has already read.
if (process.env.VITEST) process.env.TZ = 'UTC'

// The load cap, for `make check` only. Several sessions often share this Mac,
// and a full run at the default worker count, on a machine already past half
// its cores, failed a few random files a run on 30 s timeouts and workers that
// never started, while the same files passed alone. scripts/check.sh hands over
// the 1-minute load from when its run started, before its own backend tests,
// and once that is at least half the cores vitest takes only the cores left
// free (2 to the usual cores - 1) and gives each test and hook 90 s. Plain
// `npm test`, CI and the dev server and build never see the variable and run
// as before.
function checkLoadCap(): { workers: number; timeout: number } | null {
  const raw = process.env.HELMCENTRAL_CHECK_START_LOAD
  if (!process.env.VITEST || raw === undefined) return null
  const load = Number(raw)
  if (!Number.isFinite(load) || load < 0) {
    throw new Error(`HELMCENTRAL_CHECK_START_LOAD must be a load average, got ${JSON.stringify(raw)}`)
  }
  const cores = os.availableParallelism()
  if (load < cores / 2) return null
  const workers = Math.min(cores - 1, Math.max(2, Math.floor(cores - load)))
  console.info(`vitest load cap: load ${load.toFixed(1)} on ${cores} cores, ${workers} workers, 90 s per test and hook`)
  return { workers, timeout: 90_000 }
}
const loadCap = checkLoadCap()

export default defineConfig(({ mode }) => ({
  // React Fast Refresh. Without this plugin Vite has no component boundary to
  // swap at, so every save under src/ degraded to a full page reload — losing
  // component state (an open drawer, a half-filled settings form, map pan and
  // zoom) on each edit. The plugin also supplies the automatic JSX runtime, so
  // components no longer need React in scope.
  //
  // tailwindcss() is Tailwind v4's own Vite plugin (CSS-first config, no
  // postcss.config.js and no autoprefixer: v4 ships its own vendor-prefixing
  // and content scanning). It has to run before react() sees any CSS import
  // so index.css is compiled by Tailwind's Vite plugin rather than passed
  // through as plain CSS.
  plugins: [tailwindcss(), react(), passagePlayer(__dirname)],
  resolve: {
    alias: {
      '@': path.resolve(__dirname, './src'),
    },
  },
  // react-grid-layout's bundled react-draggable reads `process.env.NODE_ENV` (a Node/webpack
  // convention) for a dev-only debug log. Vite doesn't polyfill `process` in the browser, so
  // without this define the reference throws `ReferenceError: process is not defined` on every
  // drag-start mousedown, aborting the drag before it engages.
  define: {
    'process.env.NODE_ENV': JSON.stringify(mode),
    // The build stamp, from the release build's environment (see lib/build-stamp.ts).
    __APP_VERSION__: JSON.stringify(process.env.APP_VERSION || 'dev'),
    __APP_REVISION__: JSON.stringify(process.env.APP_REVISION || 'unknown'),
  },
  server: {
    port: 5173,
    host: '0.0.0.0',
    // No usePolling here on purpose. This was `usePolling: true, interval: 300`,
    // which stat-polled every watched file every 300ms, forever, whether or not
    // a browser was connected — the container bind-mounts the whole repo
    // (~32k files) at /workspace, and that poll loop was the frontend
    // container's entire ~5% idle CPU baseline.
    //
    // Polling was tested and rejected, not merely never tried: Docker Desktop
    // for macOS forwards FSEvents into the container as inotify over VirtioFS,
    // so native watching works. Verified end to end with a real browser on
    // :5173 — appending a module-level `console.log` to src/main.tsx made the
    // browser execute the new code on its own, with no manual reload. With
    // @vitejs/plugin-react now in `plugins` above, that update is a true Fast
    // Refresh component swap rather than a full page reload. If you are on a
    // setup where inotify does not cross the mount (older Docker Desktop with
    // gRPC-FUSE/osxfs, some Windows/WSL2 layouts) and HMR stops firing, restore
    // polling with `interval: 1000` and an `ignored` list covering
    // '**/.git/**', '**/dist/**', '**/ds-bundle/**' and '**/backend/**' —
    // Vite only needs frontend/src, but the mount gives it the whole repo.
    watch: {
      ignored: ['**/settings.yaml'],
    },
    fs: {
      allow: ['..'],
    },
    proxy: {
      '/api': {
        target: apiProxyTarget,
        // Deliberately NOT changeOrigin. The backend builds the basemap
        // style's absolute sprite URL from the incoming Host (MapLibre
        // rejects a relative sprite URL and aborts the whole style load),
        // and in production it serves the frontend itself, so Host is the
        // browser-facing origin. Rewriting Host here would make dev the
        // only place that disagrees, handing the browser a sprite URL on
        // the backend's own port. The target is our own Go server, which
        // does not vhost on Host, so preserving it costs nothing.
        // See docs/adr/0067-carto-basemap-proxy-and-offline-cache.md.
        changeOrigin: false,
      },
      // Outside assistants (ADR 0231) connect to /mcp on the backend's own
      // port; this lets the address Settings shows work in dev too.
      '/mcp': {
        target: apiProxyTarget,
        changeOrigin: false,
      },
    }
  },
  build: {
    target: 'ES2020',
    // Vite 8 minifies CSS with lightningcss, which takes browser versions
    // rather than a JS language target — `target: 'ES2020'` above is not a
    // value it accepts, and leaving it to inherit fails the build outright
    // with `Unsupported target "ES2020"`. These versions encode the Baseline
    // 2024 target that AGENTS.md sets for this project, so authored CSS is
    // downlevelled no further than that floor. It drops Safari below 16.4.
    cssTarget: ['chrome111', 'edge111', 'firefox111', 'safari16.4'],
    outDir: 'dist',
    rollupOptions: {
      output: {
        // rolldown's own grouping API (output.codeSplitting.groups), not the
        // deprecated Rollup-compat `manualChunks(id)` function this replaced.
        // The two are not equivalent here: manualChunks is shimmed onto a
        // *single* codeSplitting group with one dynamic `name()`, which by
        // default (`includeDependenciesRecursively: true`) recursively pulls
        // a captured module's dependencies into whichever group visited it
        // first - so @base-ui/react's direct `require('react-dom')` was
        // dragging the real react-dom implementation into dashboard-vendor
        // regardless of manualChunks separately saying react-dom's own id
        // belonged in react-vendor. Explicit `priority` across real groups
        // fixes that: rolldown resolves groups highest-priority first and
        // removes whatever a group captures from every lower-priority
        // group's pool (see the CodeSplittingGroup.priority doc in
        // node_modules/rolldown/dist/shared/define-config-*.d.mts), so
        // react-vendor claims react/react-dom/scheduler before
        // dashboard-vendor is ever evaluated, and dashboard-vendor ends up
        // importing them from react-vendor like any other cross-chunk
        // reference instead of re-bundling them.
        codeSplitting: {
          groups: [
            {
              // Vite's own runtime helper that every React.lazy()/dynamic
              // import() call gets wrapped in (__vitePreload, module id
              // "\0vite/preload-helper.js" - the leading \0 marks it a
              // virtual module, never a real node_modules path). It has no
              // group of its own to match against, so with no explicit
              // claim here the "recursively pull a captured module's
              // dependencies into whichever group visited it first" behaviour
              // described below swept it into map-vendor - one lazy() call
              // anywhere in the app (say, sea-state-tile.tsx's) pulls in this
              // shared helper, and since map-vendor's own maplibre-gl/
              // react-map-gl modules happened to be the first group to touch
              // it, the *entire* 1 MB map-vendor chunk became a static,
              // eagerly-preloaded dependency of the entry chunk purely to
              // supply this one tiny function - defeating every map
              // component's own lazy-split. Top priority claims it before
              // any other group's recursive capture can.
              name: 'vite-preload-helper',
              priority: 20,
              test: (id) => id === '\0vite/preload-helper.js',
            },
            {
              name: 'react-vendor',
              priority: 10,
              // Matched on path segments rather than a bare
              // `id.includes('react')`: react, react-dom and scheduler are
              // what every other group below actually shares, and a loose
              // substring would also catch react-markdown, react-map-gl,
              // react-grid-layout, react-resizable, react-smooth,
              // react-transition-group, react-draggable and react-is - none
              // of which belong in this chunk.
              test: (id) =>
                id.includes('/node_modules/react/') ||
                id.includes('/node_modules/react-dom/') ||
                id.includes('/node_modules/scheduler/'),
            },
            {
              name: 'map-vendor',
              priority: 8,
              test: (id) =>
                id.includes('maplibre-gl') ||
                id.includes('react-map-gl') ||
                // Path-segment, not a bare `id.includes('mapbox')`: the
                // only real "mapbox" dependency this project pulls in is
                // the @mapbox/* scope (point-geometry, vector-tile, ... -
                // all maplibre-gl transitive deps). react-map-gl only
                // imports its own maplibre provider
                // (`react-map-gl/maplibre`), so its sibling
                // `@vis.gl/react-mapbox` package never actually reaches the
                // bundle, but a loose substring match is one dependency
                // bump away from silently pulling in whatever unrelated
                // package next happens to spell "mapbox" somewhere in its
                // path.
                id.includes('/node_modules/@mapbox/'),
            },
            {
              name: 'dashboard-vendor',
              priority: 6,
              test: (id) =>
                id.includes('react-grid-layout') ||
                id.includes('react-resizable') ||
                id.includes('@base-ui') ||
                // Path-segment, not a bare `id.includes('@floating-ui')`:
                // @base-ui/react only reaches @floating-ui/react-dom (and
                // its own @floating-ui/dom -> @floating-ui/core chain), not
                // the separate @floating-ui/react package - `npm ls
                // @floating-ui/react` shows the only thing in this project
                // that depends on it is @platejs/floating (note-editor-
                // impl.tsx's lazy chunk, ADR 0117). A loose substring match
                // would sweep that one into this EAGER chunk right alongside
                // the ones @base-ui/react genuinely needs, the identical
                // "manualChunks groups by module id, not import graph
                // reachability" trap chart-vendor's own comment describes.
                id.includes('/node_modules/@floating-ui/core/') ||
                id.includes('/node_modules/@floating-ui/dom/') ||
                id.includes('/node_modules/@floating-ui/react-dom/'),
            },
            {
              // recharts split out of dashboard-vendor on purpose (kiosk
              // bundle-split follow-up): react-grid-layout is genuinely
              // eager (the dashboard grid itself), so grouping recharts
              // alongside it forced the whole ~395 KB library into the
              // startup bundle even after sea-state-tile.tsx/forecast-
              // drawer.tsx started reaching it only through a React.lazy()
              // boundary - manualChunks groups by module id, not by import
              // graph reachability, so a "vendor" chunk is only as lazy as
              // its least-lazy member. A dedicated group lets this one be
              // exactly as lazy as its own (lazy) importers.
              name: 'chart-vendor',
              priority: 5,
              test: (id) => id.includes('recharts'),
            },
            {
              name: 'markdown-vendor',
              priority: 4,
              test: (id) =>
                id.includes('react-markdown') ||
                id.includes('remark-gfm') ||
                id.includes('github-slugger') ||
                // Path-segment, not a bare `id.includes('marked')`: no
                // "marked" package is actually a dependency here, but that
                // substring also matches lucide-react's
                // dist/esm/icons/book-marked.js - the moment anything
                // imports the BookMarked icon, a loose match would
                // silently route it into markdown-vendor instead of
                // ui-vendor.
                id.includes('/node_modules/marked/'),
            },
            {
              // The note editor's own dependency graph (note-editor-
              // impl.tsx, reached only through note-editor.tsx's
              // React.lazy() - ADR 0117, this task's kiosk guard). By far
              // the largest chunk this project has ever split out: Slate
              // plus Plate. A dedicated, NAMED group (rather than letting
              // it fall through to rolldown's automatic chunking) is what
              // lets scripts/check-entry-chunk.mjs assert by name that
              // nothing eagerly-loaded ever pulls this chunk in - automatic
              // chunking gives every lazy dependency graph an unpredictable
              // hashed name with nothing stable to assert against.
              //
              // @floating-ui/react (not @floating-ui/core/dom/react-dom -
              // see dashboard-vendor's own comment on the distinction)
              // arrives via @platejs/floating and belongs here, not in
              // dashboard-vendor, because nothing eager uses it.
              //
              // @radix-ui/react-slot and @radix-ui/react-compose-refs
              // (platejs -> @udecode/react-utils) are deliberately NOT
              // listed here. Both are ref/prop-merging utilities with no
              // portal, focus-trap or dismiss layer of their own (verified
              // via `npm ls` when this dependency was added - see
              // note-editor-impl.tsx's own module comment and ADR 0117), so
              // ADR 0117's Risk 7 concern - two focus/portal/dismiss models
              // in one app - does not apply, and there's no reason to name
              // them: with nothing eager importing them either, rolldown's
              // automatic chunking already keeps them out of the startup
              // bundle same as everything else this project deliberately
              // leaves unmatched (see the "No catch-all group" note below).
              name: 'editor-vendor',
              priority: 3,
              test: (id) =>
                id.includes('/node_modules/platejs/') ||
                id.includes('/node_modules/@platejs/') ||
                id.includes('/node_modules/@udecode/') ||
                id.includes('/node_modules/@floating-ui/react/'),
            },
            {
              name: 'ui-vendor',
              priority: 2,
              test: (id) =>
                id.includes('lucide-react') ||
                id.includes('clsx') ||
                id.includes('tailwind-merge') ||
                id.includes('class-variance-authority') ||
                id.includes('sonner'),
            },
            // No catch-all group. A `vendor` group matching bare
            // `node_modules` used to make every unmatched dependency a
            // candidate for an eagerly loaded chunk even when only a
            // lazy-loaded drawer imports it - leaving a dependency
            // unmatched instead lets rolldown's automatic chunking place it
            // with whatever chunk actually imports it, so a dependency used
            // only behind a React.lazy() boundary stays out of the startup
            // bundle.
          ],
        },
      },
    },
  },
  test: {
    // Migrated from jsdom: Vitest's own breakdown showed per-file environment
    // setup as the dominant cost, roughly 2-3x cheaper here than under jsdom on
    // the same machine, with no change to test bodies. setup.ts carries the two
    // happy-dom-specific stubs this move needed (window.confirm/alert, which
    // neither environment implements, and forcing off Element.getAnimations,
    // which happy-dom implements and jsdom doesn't, so Base UI's exit-animation
    // completion hook took its synchronous no-Animations-API fallback under
    // jsdom but not here).
    environment: 'happy-dom',
    // Unlike jsdom, happy-dom actually navigates an <iframe>'s src, which
    // means EmbedTile's tests (fixtures point at real boat and Grafana hosts,
    // e.g. 192.168.50.240:3030) were making real outbound TCP connections
    // that only failed because nothing in this sandbox answers on them. No
    // test depended on that navigation completing, so turn it off rather
    // than let the suite's pass/fail depend on network reachability.
    environmentOptions: {
      happyDOM: { settings: { navigation: { disableChildFrameNavigation: true } } },
    },
    globals: true,
    setupFiles: ['./src/test/setup.ts'],
    // Tests that render whole pages or hundreds of frames take 2 s or more on an
    // idle Mac, and the default 5 s turned them red under CI load, on a required
    // check, for PRs that never touched them. Under `make check` on a busy
    // machine, the load cap above raises it, lengthens hooks and caps workers.
    testTimeout: 30_000,
    ...(loadCap ? { maxWorkers: loadCap.workers, testTimeout: loadCap.timeout, hookTimeout: loadCap.timeout } : {}),
    // Worker threads rather than Vitest's default child-process forks. Nearly
    // all of this suite's wall clock is per-file fixed cost (happy-dom setup, then
    // transforming and importing the module graph) rather than the test bodies
    // themselves, and threads start cheaper and share a module cache across
    // files, which cuts transform and import time roughly in half.
    //
    // Files stay isolated (pool isolation is still on): the suite depends on
    // it, since Testing Library's auto-cleanup is per-file and sharing one
    // happy-dom document across files leaves mounted trees behind, breaking every
    // getByText that then matches twice.
    pool: 'threads',
    // Node 25 and later define a localStorage of their own, undefined without
    // --localstorage-file, and it hides happy-dom's. Off, the tests use
    // happy-dom's, as they did on Node 24.
    execArgv: ['--no-experimental-webstorage'],
  },
}))
