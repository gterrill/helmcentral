# ADR 0036: Distribution and Packaging for Open Source Release

## Status
Accepted

Establishes the artifacts a `vX.Y.Z` tag produces, and the state-directory
convention every non-Docker install depends on.

## Context

Helmcentral is being published as a public repository. The onboarding target is
that the only prerequisite is an existing SignalK server and an internet
connection — no toolchain, no checkout, no config file to hand-edit.

The only published artifact was a GHCR
image built for `linux/amd64` alone, which fails with `exec format error` on a
Raspberry Pi — the single most common SignalK host. The documented install
required cloning the repo, editing `settings.yaml` by hand, and running a
TinyGo container to compile seven WASM plugins from source. `docker-compose.yml`
carried hardcoded `dns:` entries pointing at a private LAN resolver, which
would have broken DNS for every other user.

Three properties support native binaries as the primary distribution channel:

- The backend is `CGO_ENABLED=0` throughout — SQLite is `modernc.org/sqlite`
  and the WASM runtime is wazero, both pure Go (a constraint ADR 0023 already
  defends). Cross-compilation does not require a target-specific C toolchain.
- The React frontend is already embedded via `//go:embed all:dist`
  (`backend/static.go`), so one binary serves the UI and the API.
- Build metadata is already injected by ldflags and surfaced on
  `/api/health` (`resolveBuildMetadata`).

Against that, SignalK itself is most often installed natively via npm on Pi OS.
Requiring Docker to run a companion dashboard is a real barrier for that
audience, while the homelab audience already has Compose working.

Two latent defects blocked distribution. The Docker build had masked both.

**The API base URL pinned port 8080.** Five frontend modules each carried
`import.meta.env.VITE_API_BASE_URL ?? \`${location.protocol}//${location.hostname}:8080\``.
The root Dockerfile set `VITE_API_BASE_URL=""` to force same-origin, so the
container was fine; any binary run on a different `PORT`, or anything behind a
reverse proxy, would have had its settings, discovery, vessel-identity and
secrets calls sent to the wrong origin.

**The frontend inlined `settings.yaml` at build time.** `app-config.ts` read the
repo-root settings file through an eager `import.meta.glob('?raw')`. Grepping a
local `npm run build` bundle confirmed the consequence: the builder's private
InfluxDB URL, LAN addresses and vessel details were embedded verbatim in the
shipped JavaScript. In the Docker build the file was absent so the fallbacks
applied, which is why this had never been noticed — but a maintainer running
`goreleaser` locally would have published their own boat's configuration.

## Decision

### 1. Both channels, binaries first

One `v*.*.*` tag drives `.github/workflows/release.yml`, producing:

- Cross-compiled archives for `linux/{amd64,arm64,armv7}`,
  `darwin/{amd64,arm64}` and `windows/amd64` via GoReleaser. armv7 is included
  because a substantial share of Pis still run 32-bit Pi OS.
- A `linux/amd64,linux/arm64,linux/arm/v7` image, via QEMU + buildx.
- The WASM plugin bundle (below).

Documentation leads with the install script; Docker is presented as an equal
alternative rather than the default. GoReleaser's `before` hooks build the
frontend and stage it into `backend/dist`, so a snapshot binary is the real
artifact, not an API-only build. `gomod.dir: backend` is required because the
module is not at the repo root.

### 2. Plugins ship as one architecture-independent bundle

The `plugins-builder` Compose service needs Docker, TinyGo *and* a checkout —
none of which a binary installer has. WASM output is architecture-independent,
so CI builds the seven reference plugins once per release
(`packaging/build-plugins.sh`, still pinned to `tinygo/tinygo:0.41.1`) and
attaches `helmcentral-plugins-<version>.tar.gz` to the release, plus an
unversioned `helmcentral-plugins.tar.gz` copy so the `releases/latest/download`
URL in the docs survives new releases. The installer
unpacks it into `<state dir>/plugins`.

They are deliberately not embedded in the binary and not baked into the image.
That preserves ADR 0017's central property — drop a plugin in without a
rebuild — and keeps each plugin's `allowed_hosts.json` sidecar travelling with
its `.wasm`, which the default-deny network allowlist depends on.

### 3. State lives at `/var/lib/helmcentral`

`cacheFilePath` (`backend/weather_tide.go`) already resolves every piece of
state through one choke point, rooting relative paths at
`HELMCENTRAL_STATE_DIR`. That variable existed only for E2E isolation
(ADR 0026); native installs now depend on it, set by
the systemd unit alongside `SETTINGS_FILE=/var/lib/helmcentral/settings.yaml`.

`settings.yaml` goes in the writable state directory rather than `/etc`
because `POST /api/settings` rewrites it whenever the operator saves from the
Settings UI. The old Compose file mounted it `:ro`, which meant saving settings
could never have worked in Docker; that mount is gone.

No code change was needed here, but the convention is now something installs
depend on, so it is recorded rather than left as an environment variable with a
test-only rationale.

### 4. The frontend is same-origin, always

`apiBaseUrl` is now a single exported constant (`frontend/src/config/api.ts`)
defaulting to `''`. Every shipped artifact serves the SPA and the API from one
Echo instance, so relative paths are the only correct answer, and they survive
any `PORT` and any reverse proxy. `VITE_API_BASE_URL` remains as a build-time
escape hatch for a genuinely split-origin deployment. Development is unaffected:
`vite.config.ts` already proxies `/api` to `localhost:8080`.

The port-8080 fallback was removed rather than kept alongside the new default,
per the repo's policy against retaining superseded paths "just in case".

### 5. No build-time configuration bake

The `import.meta.glob` on `settings.yaml` is gone, guarded by
`src/test/app-config-no-build-time-bake.test.ts`, which asserts against the
inlining mechanisms rather than the filename.

Removing it exposed that `units` and the `anchor` block had no runtime source
at all: they are operator-configurable and stored by the backend, but nothing
read them back, so every shipped artifact used the compiled defaults and an
operator who chose imperial still saw metric. That was already true of every
Docker install — the image never copied `settings.yaml` — so it was a
pre-existing defect rather than one the glob removal introduced.

It is now fixed. `app-config.ts` holds the defaults and pure normalizers;
`useAppConfig` (`src/hooks/use-app-config.ts`) reads `GET /api/settings` at
runtime and hands `App` both blocks. The store is module-level rather than a
context provider, because it is consumed from hooks that do not render beneath
`App`, and single-flighted so a dozen consumers issue one request. Every field
is validated individually — settings.yaml is hand-editable and the endpoint
returns whatever it was given, so one bad key falls back for that field alone
instead of discarding the rest.

A successful `POST /api/settings` publishes its own response to the store, so a
save takes effect immediately rather than after a reload, without a redundant
GET for data the app was just handed.

### 6. CI gates releases

The only existing automation built the image. To validate releases,
`.github/workflows/ci.yml` runs `go vet`, `go test -short`, the frontend suite,
lint, and a full `goreleaser build --snapshot` on every push and PR.

`-short` is deliberate: `wasm_ftp_*_test.go` performs live round-trips against
`ftp.bom.gov.au`, whose files rotate. Those tests were already failing locally
against a file BOM no longer serves. They stay available for anyone touching
the FTP fetch path, but they cannot be allowed to fail a release for reasons
unrelated to the change under review.

### 7. The security posture is documented, not fixed

At the first release Helmcentral had no authentication, set
`AllowOrigins: ["*"]`, and exposed generator start/stop and CZone switching.
Publishing the repo means strangers will follow the README onto their own boat
networks.

Adding authentication was deferred then, and the constraint was stated in the
README, `docs/configuration.md`, the installer's closing output and the
GoReleaser release notes footer. ADR 0040 has since added login, but it is off
by default (`auth.mode: none`). Until the operator turns it on in Settings,
Security, anyone on the network can control connected equipment. The
installer's closing output and the release notes footer now say exactly that:
trusted boat network only, and no port-forwarding, even with login on.

This accepts the default-open posture for release while making it explicit to
new operators.

### 8. What the installer guarantees

`install.sh` is a function-wrapped script ending in `main "$@"`, so a `curl | sh`
cut short runs nothing. These behaviours matter on an upgrade.

**Checksum coverage.** The installer downloads the archive and the plugin
bundle, then verifies both against `checksums.txt` before it installs either.
GoReleaser lists the bundle there through `checksum.extra_files`. A missing
download, a missing entry or a mismatch stops the install. Releases up to
v0.70.0 predate that listing, so only for those, and only when the entry is
absent, the installer warns that the bundle is unverified and carries on. A
listed bundle is always verified, and a version it cannot parse stops the
install.

**Unit rendering.** The installer renders a temporary copy of
`packaging/helmcentral.service` with the install's user, working directory,
`HELMCENTRAL_STATE_DIR`, `SETTINGS_FILE`, `ReadWritePaths` and `ExecStart`, and
installs that. The shipped file stays as the defaults. With no explicit
`HELMCENTRAL_PREFIX` or `HELMCENTRAL_STATE_DIR`, the installer reads both from
the installed unit, so a plain re-run does not move an install to an empty
state dir. It reads a value only when exactly one uncommented line mentions it,
in the plain form `Environment=HELMCENTRAL_STATE_DIR=<value>` with no quotes or
spaces, or as a single `ExecStart=` ending in `/helmcentral`. Anything else,
including a missing line, stops the install and names the variable to set, so
no default is guessed.

**Hand-edited units and drop-ins.** Before any download, the installer
checks the lines that decide where and as whom the service runs. Each
uncommented `Environment=` line must be `PORT=8080`, `HELMCENTRAL_STATE_DIR=<its
value>` or `SETTINGS_FILE=<that value>/settings.yaml`. `User=` and `Group=`
must name the user this run would use, and `EnvironmentFile=` must be absent. A
line that ends in a backslash never matches, because it carries on into the
next one. Otherwise the installer names the lines and stops. It replaces the
rest of the unit, so other edits belong in a drop-in. A port belongs in a
`helmcentral.service.d` drop-in, and the report shows that port, or 8080.

A user mismatch is not a hand edit, and gets its own message with a way out:
delete the unit and run again with both locations set. Two cases qualify. One
is root where this run would use `helmcentral`, left by an earlier root
fallback. The other is `helmcentral` where this run falls back to root, which
v0.70.0 wrote whether or not the user could exist (the service could never
start). The second message also offers creating the user. An unmodified root
fallback re-runs untouched.

An explicit `HELMCENTRAL_STATE_DIR` skips a state line that holds that one
assignment (blanks around it, quotes and trailing blanks allowed) and a
settings line that holds one assignment naming the old or the new state dir's
`settings.yaml`, so a broken state line can be fixed. A line with a second
assignment, or a settings file elsewhere, stops the install. The old state dir
comes from the one `Environment=` line that names it, read the same way.

The installer proves `sudo` before anything else, lists the unit folder through
it (a folder that is not there holds nothing), and reads the unit and the
drop-ins the same way. It dies when one exists and cannot be listed or read,
rather than treating it as clean. A unit that exists by name but links to
`/dev/null` is masked, so the installer stops and tells the operator to run
`systemctl unmask helmcentral`. A dangling link or a unit that is not a regular
file stops it too, named. A link to a real unit file reads as before. Drop-ins
follow systemd: names starting with a dot, and entries that `test -f` says are
not regular files, are skipped. A drop-in that sets `ExecStart`, `User`,
`Group`, `WorkingDirectory`, `EnvironmentFile`, `HELMCENTRAL_STATE_DIR` or
`SETTINGS_FILE`, or clears `Environment=`, also stops the install, because it
would override the rendered unit. Everything else in a drop-in stays.

**Paths.** Because the unit sets `ProtectHome` and `PrivateTmp`, a service
install refuses `/home`, `/root`, `/run/user`, `/var/run/user`, `/tmp`,
`/var/tmp`, `/var/home` and `/var/roothome` (Silverblue's real home folders)
and anything beneath them. On Linux the state dir, and the prefix when a service
is installed, must use only `A-Za-z0-9/._-` and contain no `//`, `.` or `..`
parts, and the prefix must be absolute whether or not there is a service. macOS
has no limits.

**Ownership of the state dir.** The installer runs `chown -R` on the state dir
for the service user, on every Linux install. A denylist of shared folders was
tried and dropped, since it could never name every shared folder. Instead,
before any download, the state dir must be absent, an empty folder, the folder
the installed unit names, or a folder holding `data`, `cache` and `plugins`
together, or a restored backup (a `data` folder holding `helmcentral.sqlite`
or `secrets.key`). A folder holding only `lost+found` counts as empty. These
markers are the only widening. Anything else, a file included, stops the
install and suggests `/var/lib/helmcentral` or `/opt/helmcentral`, leaving out
the one just refused. An empty shared folder such as
`/srv` passes, which is accepted. The installer looks through `sudo`, so a
private folder is seen. It also refuses a state dir with a symbolic link in any
existing part, always.

The prefix is never chowned and has no content rule, but its real location
matters. When a service is installed, or the service user is not root, the
installer finds the nearest existing part of the prefix, resolves it with
`sudo readlink -f`, and appends the rest as `REAL_PREFIX`. It stops when that
resolution fails or comes back empty, when a link leads nowhere, and when the
path has `.` or `..` parts. A link list was tried and dropped: no list of
allowed links can be right for every distribution, while the real location
always is. `/usr/local` pointing to `/var/usrlocal` on Silverblue and CoreOS
needs no special case. With a service, the installer checks `REAL_PREFIX`
against the hidden folders and the characters a unit may hold. Whatever the service, when the service user is not
root, `REAL_PREFIX` cannot be the state dir or inside it, because the chown
would give the service user its own program. The state dir is link-free, so
that comparison is exact, and it runs before the download. A state dir inside
the program folder is fine, except at or under the program file itself. From
then on the prefix is `REAL_PREFIX`: `ExecStart` and the binary install use it,
so neither runs through a link the service user could change.

**Order.** The installer decides the service user (existing, `useradd`,
`adduser` or root) before it downloads, renders and checks the unit before
`install_binary`, and only then creates the group and user. A bad archive
changes nothing. The group is made whether or not the user exists, with
`groupadd --system` or `addgroup -S`, because the chown names a group. A new
user joins it with `useradd --gid` or `adduser -G`. `EXIT` removes the
temporary folder, and `INT`, `TERM` and `HUP` exit with 130, 143 and 129.

**Restart.** After `daemon-reload` the installer runs `enable`, then
`reset-failed` (its failure for a never-loaded unit is expected, silenced and ignored),
then `restart`, so an upgrade runs the new binary even when the unit had hit
its start limit. Anchor watch and alarms pause for a few seconds. A restart
that fails, or a service that is not active after the check, makes the
installer print a warning and exit 1.

Only `armv7l` maps to the armv7 archive. `armv6l` and `arm` stop the install
before any download, because no ARMv6 binary is published.

## Consequences

- A new user runs one `curl | sh` and reaches a working dashboard with no file
  editing; the first-run SignalK sweep (ADR 0029) covers server configuration.
- Native installs make mDNS discovery viable, which ADR 0029 measured as
  unworkable from a bridge-networked container. The sweep endpoint is the right
  seam to add it behind later.
- Upgrades are `install.sh` re-run, or `docker compose pull`. Neither touches
  `settings.yaml` or the state directory.
- `data/secrets.key` becomes a backup obligation for a much larger group of
  people; ADR 0023's warning is now repeated in the operator docs and the
  installer output.
- Adding a release platform means one line in `.goreleaser.yaml`; adding a
  reference plugin means one line in `packaging/build-plugins.sh`.
