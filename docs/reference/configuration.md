# Configuration reference

Helmcentral doesn't need a configuration file to start. It copes with a missing
`settings.yaml`, and on first run the dashboard searches your network for a
SignalK server and offers what it finds. This page is for tuning an existing
installation.

## Where things live

A native install (via `install.sh`) uses:

| Path | Contents |
| --- | --- |
| `/usr/local/bin/helmcentral` | The binary. Self-contained: the web UI is embedded in it. |
| `/var/lib/helmcentral/settings.yaml` | Operator settings, rewritten by the Settings UI on save. |
| `/var/lib/helmcentral/data/` | Databases, dashboard pages, uploaded charts, the anchor watch and its placemarks. |
| `/var/lib/helmcentral/cache/` | Plugin forecast caches. |
| `/var/lib/helmcentral/plugins/` | Provider plugins, by category (`tides/`, `weather/`, `waves/`, `forecast-warnings/`). |
| `/etc/systemd/system/helmcentral.service` | The service unit. |

Under Docker the same tree lives in the `./backend-data` bind mount, with
plugins mounted separately at `/app/plugins`.

### Back this up

`data/secrets.key` decrypts the secrets store. **If you lose it, every stored
credential is unrecoverable.** You'd have to re-enter the SignalK login, the
InfluxDB token, the email password, the ntfy token, the WeatherKit and Google
Places keys and the OpenRouter key. Back up the whole state directory, or at
minimum that file. There is no key recovery.

Helmcentral won't start with a secrets store it can't unlock. Read the error
first. A key that's the wrong length or can't be read is a damaged key, not a
lost one, and restoring it from a backup brings the store back. If the key
really is gone, move `data/secrets.sqlite` aside so that Helmcentral starts
with an empty store. Then enter each credential again. The web push keys were
in the old store too, so on each phone turn web push off and then on again
in Settings → Alarms.

`data/documents/` (every uploaded file's bytes) and `data/helmcentral.sqlite`
are one backup unit. The database holds documents, notes, the equipment
registry, inventory, maintenance, Mate's conversation history, the AIS sighting
log, alarm history, your alarm rules, registered phone alert devices and plugin
settings. That's
everything Helmcentral knows about your boat and this installation.

On its own the database describes files it can no longer produce, and the
folder on its own is just anonymous content hashes. Once a few manuals and a
season's worth of receipts and photos have gone through it, expect
`data/documents/` to be the largest single thing in the state directory.

Alarm history trims itself, so you never need to clear it out by hand. Don't
delete `data/helmcentral.sqlite` to tidy up old alarms, because that would take
your documents, inventory and maintenance records with it.

`data/helmcentral.sqlite` runs in WAL mode. A plain file copy taken while
Helmcentral is running can therefore miss data still sitting in its `-wal`
sidecar. Back it up with the service stopped, or take a live backup with the
`sqlite3` tool instead of copying the file directly:

```sh
sqlite3 data/helmcentral.sqlite ".backup /path/to/backup/helmcentral.sqlite"
```

Never copy `-wal` or `-shm` separately from the main file while Helmcentral is
running.

## Environment variables

Non-secret settings use standard environment variables. There is no `.env` file
and nothing loads one. The backend reads these from the process environment
only. Set them in the systemd unit's `Environment=` lines, the compose
`environment:` block, or your shell.

### Common

| Variable | Default | Purpose |
| --- | --- | --- |
| `PORT` | `8080` | HTTP listen port |
| `HELMCENTRAL_STATE_DIR` | *(unset)* | Roots all relative state paths here instead of the working directory. Set by the systemd unit. Strongly recommended for any manual run. |
| `SETTINGS_FILE` | `../settings.yaml` | Path to the settings file. The default assumes running from inside `backend/` during development. |
| `VESSEL_STATUS` | `At Anchor` | Fallback status when SignalK reports none |
| `HELMCENTRAL_MASTER_KEY` | *(auto-generated)* | Base64, exactly 32 bytes. Overrides the generated `data/secrets.key`. |
| `CORS_ALLOWED_ORIGINS` | *(unset)* | Comma-separated extra origins allowed to call the API with credentials, on top of the server's own origin (always allowed). Only needed for a frontend hosted somewhere other than this binary. |
| `DAWN_LINEAR_FALLBACK` | `true` | When overnight state-of-charge history is unavailable (InfluxDB not configured, unreachable, or too few usable nights), extrapolate the live rate to sunrise and label the result as such. Set `false` to show a dash with the reason instead. |

There's also a profiling switch for diagnosing a running instance's performance.
See [Configuration internals](../developers/configuration.md) if you've been
asked to use it.

### Authentication

| Variable | Default | Purpose |
| --- | --- | --- |
| `SESSIONS_DB_PATH` | `data/sessions.sqlite` | Session store (see State paths below). |

You set `auth.mode` in `settings.yaml` (or from Settings → Security in the
running application). It has no environment-variable override, so
`settings.yaml` is its only source. Changes take effect on the next request,
without a restart.

Helmcentral keeps no user database. It forwards credentials to your SignalK
server. The server answers with a `readonly`, `readwrite` or `admin` level, and
Helmcentral maps that onto matching Helmcentral permissions. An unrecognised
role gets no access.

### SignalK

| Variable | Default | Purpose |
| --- | --- | --- |
| `SIGNALK_VESSEL_PATH` | `/signalk/v1/api/vessels/self` | Self-vessel path |
| `SIGNALK_READ_TIMEOUT_MS` | `3000` | Per-request read timeout |
| `HELMCENTRAL_DISCOVERY_SUBNET` | *(derived)* | `/24` to sweep when the browser hostname and configured address give no usable hint |
| `HELMCENTRAL_DISCOVERY_DIAL_TIMEOUT_MS` | `600` | Per-host dial timeout during discovery |

The server address and port themselves come from `settings.yaml`'s `signalk:`
section, set from the Settings UI.

### Overpass

The Overpass server is the `osm-overpass` points-of-interest plugin's own
setting, not an app-level one. The gear icon on osm-overpass's card opens the
same **Overpass server** field, under either **Settings → Plugins → Nearby** or
**Settings → Plugins → Place names**. There is no environment-variable override
and no `settings.yaml` entry. Saving takes effect on the plugin's next call,
with no restart.

- **Blank:** The default. It uses the public
  `https://overpass-api.de/api/interpreter`.
- **What the save accepts:** It rejects anything that isn't an absolute URL.
- **Plain `http://`:** The plugin itself refuses it on every call unless the
  address is on your own network. That means a private or loopback address,
  `localhost`, a name ending `.local`, `.lan`, `.internal`, `.home.arpa` or
  `.ts.net`, a Tailscale address, or a single-word name. Everything else must be
  `https://`.

This one setting serves everything the plugin does. Nearby, place-name
resolution (the position tile, the anchor pin) and Mate's place-name questions
all use it, so there's one Overpass address to keep. Point it at a mirror such
as `https://overpass.openstreetmap.fr/api/interpreter` when your network refuses
`overpass-api.de`. See
[poi-categories.md](poi-categories.md#the-default-provider-openstreetmap-via-overpass)
for what this plugin covers.

A mirror other than those two also needs adding to the plugin's own allowlist
file. See [Provider plugins](plugins.md#plugin-declared-settings) and the
developer documentation for how. To run a server of your own aboard, see [Run
your own Overpass server](../how-to/run-your-own-overpass-server.md).

### Anchor Watch

`anchor.min_clearance_at_low_m` in `settings.yaml` (or **Clearance at Low
Water** under Settings → Anchor Watch) is the water, in metres, that you want
left under the keel at the next low tide. Anchor Watch's low-water clearance
warning appears when it would be less. There is no environment-variable override. It
defaults to `0.5`. Zero is accepted (a deliberate "warn only once the keel would
touch"), but a negative value isn't.

`anchor.transducer_depth_m` in `settings.yaml` (or **Transducer Depth** under
Settings → Anchor Watch) is how far below the waterline the depth transducer
sits, in metres. Only the anchor watch's **Save depth** uses it, and only for a
sounder reading. The rode planner and the clearance check don't use it yet. There is no
default and no environment-variable override. Leave it empty, or `0`, to say
it isn't set. A value below zero or above `5` is refused when you save.

### State paths

Each of these overrides one file or directory and takes precedence over
`HELMCENTRAL_STATE_DIR`. Defaults are relative, and when a state dir is set
they're resolved against it.

| Variable | Default |
| --- | --- |
| `ANCHOR_WATCH_FILE` | `data/anchor_watch.json` |
| `ANCHOR_PLACEMARKS_FILE` | `data/anchor_placemarks.json` |
| `DASHBOARD_PAGES_FILE` | `data/dashboard-pages.json` |
| `ALARM_RULES_FILE` | `data/alarm-rules.json` (see below) |
| `ANOMALY_NORMAL_FILE` | `data/anomaly-normal.json` |
| `ANOMALY_NORMAL_ANSWERS_FILE` | `data/anomaly-normal-answers.json` |
| `SECRETS_DB_PATH` | `data/secrets.sqlite` |
| `SECRETS_KEY_PATH` | `data/secrets.key` |
| `SESSIONS_DB_PATH` | `data/sessions.sqlite` |
| `HELMCENTRAL_DB_PATH` | `data/helmcentral.sqlite` |
| `DOCUMENTS_DIR` | `data/documents` |
| `INBOX_DIR` | `data/inbox` |
| `FLOORPLANS_DIR` | `data/floorplans` |
| `TILE_CACHE_PATH` | `data/tile-cache.sqlite` |
| `PLUGINS_TIDES_DIR` | `plugins/tides` |
| `PLUGINS_WEATHER_DIR` | `plugins/weather` |
| `PLUGINS_WAVES_DIR` | `plugins/waves` |
| `PLUGINS_FORECAST_WARNINGS_DIR` | `plugins/forecast-warnings` |
| `WASM_PLUGIN_TIMEOUT_MS` | `15000` |

The `vitals` folder sits beside the business database, so `data/vitals/` by
default, and moves with `HELMCENTRAL_DB_PATH`. It has no variable of its own.
Once a minute Helmcentral adds a line to that day's `server-vitals-YYYY-MM-DD.jsonl`
with how long its own database work took. The date in the name is the UTC date,
not the boat's, so the file changes over at UTC midnight. Helmcentral deletes
files older than seven UTC days. The files are safe to copy, read or delete. The last minute and the total
since start are also at `/api/debug/vitals`.

#### Dashboard pages file

`DASHBOARD_PAGES_FILE` holds your dashboard pages, your wall displays and the
indicator ribbon, so keep it in your backups. If Helmcentral can't read it at
start, it leaves the file as it is and says so where your pages would be. You
can't change pages, wall displays or the ribbon until it's fixed, and alarms set
on dashboard gauges are off. You also can't delete equipment or change where it
gets its readings, because Helmcentral can't check which tiles use it. The reason is in Settings → Logs. Fix the file or
put a backup in its place, then restart Helmcentral. If the file is missing
altogether, Helmcentral takes it for a new installation and starts you with one
default page.

#### Alarm rules file

`ALARM_RULES_FILE` is only read on the first start after upgrading from a
release that kept your alarm rules in a file. If the file is there, Helmcentral
copies the rules into `data/helmcentral.sqlite` and renames the file to
`alarm-rules.json.imported`, in the same folder. After that the file is never
read or written again, and your rules are edited in the Alarms drawer as before.
If the file can't be read, Helmcentral won't start and leaves it as it is. It
also won't start if `alarm-rules.json.imported` is already there, so move the
older copy aside first.

## InfluxDB

The `influxdb:` block in `settings.yaml` is set under **Settings → InfluxDB**.
Its keys are `enabled`, `url`, `org` and `bucket`, and one that's optional:

| Key | Default | What it does |
| --- | --- | --- |
| `minute_bucket` | blank | A bucket that already holds one-minute averages of your readings. Helmcentral learns the usual readings of each engine and of the house bank from it for [unusual engine readings](../features/anomaly-detection.md#unusual-engine-readings) and [unusual house bank readings](../features/anomaly-detection.md#unusual-house-bank-readings). Leave it blank and Helmcentral works the minutes out from the main bucket. |

If you name a bucket and Helmcentral can't read it, it says so and keeps the
normal it learned before. It doesn't quietly read the main bucket instead. The
name can't contain `$` or `{`. To make a bucket of one-minute averages, see
[Keep a longer history in InfluxDB](../how-to/keep-longer-history-in-influxdb.md).

What Helmcentral learns is saved in `data/anomaly-normal.json`. It's rebuilt
every 24 hours from your InfluxDB history. If you delete the file, it comes back
at the next run.

Your answers to unusual stretches (**Real**, **Normal**, **Don't know**) are saved in
`data/anomaly-normal-answers.json`. Unlike the learned normal, they can't be
rebuilt, so keep that file in your backups. If it can't be read, learning stops and
says why, rather than forgetting what you said.

## Secrets

SignalK credentials, `INFLUXDB_TOKEN`, the `WEATHERKIT_*` keys,
`OPENROUTER_API_KEY` and the `VAPID_*` web push keys are **not** environment
variables in normal use. They live in an AES-256-GCM encrypted store. You enter
each one in the Settings section it belongs to (SignalK, InfluxDB, Mate,
Alarms) or in a weather provider's settings.

Keeping them out of the process environment is deliberate. Every plugin's own
`${VAR}` configuration expansion reads from the environment, so a value placed
there is visible to any plugin.

Each credential belongs to the destination it was entered for, so a save that
repoints the destination drops it:

- **SignalK:** Changing the SignalK address (or port) clears the stored SignalK
  username and password.
- **InfluxDB:** Changing the InfluxDB URL clears `INFLUXDB_TOKEN`.
- **Re-entering:** Enter the credential again in the same section.
- **Other edits:** Editing anything else on the Settings page, including the
  rest of the InfluxDB block (org, bucket), never touches either credential.

The `assistant:` block in `settings.yaml` holds Mate's non-secret
configuration:

- `enabled`
- `model`
- `document_model` (separate model the document library's indexer uses for
  OCR and suggested title, summary and tags. Blank uses a default. Also set in
  Settings → Mate → Document indexing, where it's picked from the models that
  can read images)
- `embedding_model` (separate model the document library's indexer uses for
  semantic search, vectorising every chunk of a consented document. Blank turns
  semantic search off entirely and leaves keyword search as the library's only
  retriever)
- `embedding_dimensions` (vector length requested from `embedding_model`. `0`
  or a negative value uses a default, and anything above 4096 is capped there)
- `notes`
- `allowed_models` (list of model patterns for OpenRouter Auto)
- `excluded_models` (list of model ids to block for OpenRouter Auto)
- `cost_tier` (`low`, `medium`, `high`, `xhigh`, `max`)
- `voice_input`
- `read_aloud`
- `wake_word`
- `verbose_run_log` (writes a log line for every round of every Mate run. Off by default. A run that fails always logs why)

`allowed_models`, `excluded_models`, and `cost_tier` only affect routing when
`model` is `openrouter/auto` (or `openrouter/auto-beta`).

Mate's conversation history lives in `helmcentral.sqlite`
(`HELMCENTRAL_DB_PATH`) alongside your other records. The in-app help Mate
reads when a question is about Helmcentral itself is separate. It ships built
into every official release and doesn't depend on your conversation history or
this database.

`VAPID_PUBLIC_KEY` and `VAPID_PRIVATE_KEY` are the exception, because you don't
manage them from the UI. Helmcentral generates the keypair itself on first start
and never rotates it. **Losing it is unrecoverable.** Every registered web push
device stores the public key it subscribed with, so a new pair means every phone
has to re-subscribe. Helmcentral discards orphaned registrations at boot and
logs the count, so pushes don't fail silently. Back up
`backend/data/secrets.sqlite` and `backend/data/secrets.key` together.

## Roles

Which equipment item plays each single-choice part is chosen under **Settings →
SignalK → Roles** and kept in the `roles:` block of `settings.yaml`. Each value
is an equipment item's id, except the solar charger items to watch, which are a
list of item ids. A role finds its item through the source of its own kind. The
Shore charger role looks for a charger source and the Inverter role looks for an
inverter source, so one MultiPlus item can fill both. The generator's AC meter isn't a role: it's a source of the
generator item, assigned under **Settings → SignalK → Discovery**. The two hot water roles, the heater's switch item and the solar
charger items, are kept here but chosen under **Settings → Hot water**, or with
**Set up** on the Hot Water tile, and saving the Roles page leaves them as they
were. An older `solar_chargers_to_watch` list of GX ids, and an older
`generator_ac_instance`, are ignored and noted in the log. Any save of the roles
block drops them, whether that's the Roles page, the hot water setup, or deleting an item that clears a role.

| Key | Takes | Optional |
| --- | --- | --- |
| `house_bank` | battery item | no |
| `voltage_readout_battery` | battery item | no |
| `port_alternator`, `starboard_alternator` | alternator item (must differ) | yes |
| `shore_charger` | charger item | yes |
| `inverter` | inverter item | yes |
| `generator` | generator item | yes |
| `hot_water_heater` | switch item, whose source is such as `electrical.switches.gx.gxInternalRelay2` (SignalK must accept commands for it). Chosen under Settings, Hot water, not on the Roles page. An older `hot_water_relay` path is ignored | yes |
| `solar_items_to_watch` | a list of solar charger item ids (at most 12). The heater reads each item's source, so a swap or a move follows. Chosen under Settings, Hot water, not on the Roles page | yes |

An empty value means the question hasn't been answered. An optional role also
accepts the value `none`, the **This boat has none** choice. It counts as
answered for the Setup list and shows no figures, exactly like an empty role.
`none` is refused for the house bank and the voltage readout battery. Deleting
an item blanks the roles that named it and leaves `none` answers alone.

## Plugins

Tide, weather, wave, points-of-interest, forecast-warning and upper-air data
all come from provider plugins. They aren't built into Helmcentral itself, so a
provider can be added or swapped without an upgrade. See
[Provider plugins](plugins.md) for what ships, how to install one, and the
settings a plugin can expose.

## Startup behaviour

Startup is fail-fast. If the secrets store, session store, tile cache or
`helmcentral.sqlite` itself can't be opened, the process exits rather than
running degraded. The usual causes are a permissions problem on the state
directory or a `secrets.key` that no longer matches the store. Check
`journalctl -u helmcentral -n 50`.

Upgrading from a release that still wrote `documents.sqlite`,
`assistant.sqlite`, `nearby-contacts.sqlite`, `alarm-log.sqlite`,
`webpush-subscriptions.sqlite` or `plugin_overrides.sqlite` separately needs a
one-time migration before Helmcentral will start. If any of those files are
still in the state directory, startup refuses and names the exact command to
run. The **Breaking** entry for the release you're upgrading to in
`CHANGELOG.md` has that command too.

### Login and SignalK at startup

`auth.mode: signalk` adds one more check when Helmcentral starts. Because
delegated login needs SignalK to do the authenticating, Helmcentral asks
SignalK for its security status before it starts up. What happens next
depends on the answer:

- SignalK gives no answer at all: Helmcentral waits. That covers a refused
  connection, an unreachable network, a timeout, a host name that doesn't
  exist, a certificate error and a badly written address. Whatever the cause,
  it tries again 5 seconds after each failed try. A try can itself take up to
  5 seconds to fail, so the tries come a little further apart than that. This
  is the usual state after a power cut, when SignalK is still starting up.
  Helmcentral reads `settings.yaml` again on every try, so a corrected address
  takes effect without a restart. There's no time limit, and Helmcentral
  doesn't start until SignalK answers, so alarms and anchor watch are also
  down while it waits.
- What the log shows while it waits: the first failed try gets one line. It
  has the address, the actual error and a note that login can't start until
  SignalK answers. After that, one line a minute with the number of tries so
  far and the latest error. It writes one more line when SignalK does answer.
  A SignalK that never comes up leaves Helmcentral waiting, so check the
  address in `settings.yaml` and the error in the log if the lines keep coming.
- SignalK answers that its login address doesn't exist (HTTP 404): Helmcentral
  waits for 2 minutes, trying again every 5 seconds, because after a power cut
  SignalK can answer before its login address is ready. The log says SignalK
  answers but has no login route yet, on the first try and then once a
  minute. If the answer is still 404 after 2 minutes, Helmcentral takes it
  that SignalK's security is off and refuses to start. Settings → Security won't save `signalk` unless SignalK's security is
  on. So either SignalK's security was turned off afterwards, or
  `settings.yaml` was edited by hand. A wrong SignalK address in
  `settings.yaml` can look like this too, if something else answers at that
  address, so check the address before you change SignalK.
- SignalK answers with anything else: Helmcentral takes that as security
  being on and starts. Any answer other than a 404 means the login address
  exists, even a rejection of the empty login Helmcentral sends to test it.

When Helmcentral refuses to start, whatever started it has to start it
again. Here's how to get going once SignalK is up and its security is on:

- Docker with the shipped `docker-compose.yml`: The container has
  `restart: unless-stopped`, so it keeps restarting and comes up by itself. A
  container started with plain `docker run` and no `--restart` stays down, so
  start it again.
- The systemd service: It restarts Helmcentral after a failure, but it stops
  trying after 135 quick failed starts within 20 minutes. It waits 5 seconds
  between starts, so it keeps at it for about eleven minutes. That gives a
  data disk that mounts late after a power cut time to appear. If
  `systemctl status helmcentral` shows it as failed, run
  `sudo systemctl reset-failed helmcentral` and then
  `sudo systemctl start helmcentral`. A plain restart can be refused until
  the failure is cleared.
- macOS, Windows, or a binary you started by hand: Nothing restarts it, so
  start it again.

If SignalK's security has been turned off, turn it back on in SignalK first.
As a last resort, set `auth.mode: none` in `settings.yaml` and start
Helmcentral again. That turns login off for everyone, so turn it back on once
SignalK is sorted out. Turning login off this way never needs SignalK, so it
always works.

## Web push over Tailscale

Web push puts alarms on a phone's lock screen without an app install, but
browsers only offer the Push API in a **secure context**. Helmcentral ships no
TLS certificate of its own, so on an unencrypted `http://<lan-ip>:8080` address
the feature can't work. The alarm settings detect this and state the
requirement instead of showing an inactive toggle.

The supported configuration uses Tailscale on the machine running Helmcentral:

```sh
tailscale serve --bg 8080
```

That publishes the dashboard at `https://<machine>.<tailnet>.ts.net` with a
valid Let's Encrypt certificate. It needs no public DNS, no certificates on
each phone and no open ports on the boat. Open Helmcentral at that address,
then enable web push under Alarms → Notifications.

**Do not use `tailscale funnel`.** The push service never calls back into
Helmcentral. The only thing that needs the secure origin is the browser, which
is already on the tailnet. Funnel exposes the local network to the public
internet and isn't needed for web push.

**On iPhone and iPad**, add Helmcentral to the Home Screen first (Share → Add to
Home Screen) and open it from that icon. iOS grants the Push API only to
installed web apps, and only on iOS 16.4 or later. Install it
**from the `https://…ts.net` address**. An app installed from a LAN `http://`
address can't receive push, and nothing on screen tells you why.

Registered devices are stored in `backend/data/helmcentral.sqlite`
(`HELMCENTRAL_DB_PATH`), alongside your other records.

## Security

By default (`auth.mode: none`), Helmcentral has **no authentication** and its
API can control connected equipment (generator start/stop, the hot water heater, tank pumps).
It is designed for a trusted boat LAN in this mode.

- Do not port-forward it to the internet.
- For remote access, use a VPN (Tailscale, WireGuard) or place it behind a
  reverse proxy that enforces authentication.
- Anyone who can reach the port can change settings and operate equipment.

Set `auth.mode: signalk` to require login via your SignalK server's own
accounts before Helmcentral serves anything other than the login screen. This
still assumes a trusted network to reach the login screen itself. It doesn't
replace a VPN or reverse proxy for internet exposure. Every startup with
`auth.mode: none` logs a warning explaining the risk.

CORS uses an explicit allowlist (the server's own origin, plus any optional
`CORS_ALLOWED_ORIGINS`) rather than wildcard matching, so credentialed
cross-origin requests only succeed against explicitly named origins.
