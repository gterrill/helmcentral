# Installing Helmcentral

The one-line installer covers most boats:

```sh
curl -fsSL https://raw.githubusercontent.com/gterrill/helmcentral/main/install.sh | sh
```

Then open `http://<this-machine>:8080/`. On first run Helmcentral searches the
network for a SignalK server and offers what it finds, so there's nothing
to configure by hand.

The other installation options are described below.

> [!WARNING]
> **Authentication is off by default** (`auth.mode: none`). A fresh install can
> control connected equipment, including generator start/stop and the hot
> water heater, with no login. Run it on a trusted boat LAN and do not port-forward
> it to the internet. For remote access, use a VPN or an authenticating reverse
> proxy. See
> [Configuration](../reference/configuration.md) for turning login on.

## Install script

The script detects the platform and downloads the program and the plugin
bundle. It checks both against the published checksums before it installs
anything, and it stops if either one doesn't match. Then it does four things:

- **Binary:** It installs to `/usr/local/bin`.
- **State:** It creates `/var/lib/helmcentral` for state.
- **Plugins:** It installs the reference plugin bundle.
- **Service:** On Linux with systemd, it installs the service and starts it.

**Re-run it any time to upgrade.** Settings and data are left alone. The script
restarts the service so the new version is the one running, which means anchor
watch and alarms pause for a few seconds. If the service can't restart, or
isn't running a couple of seconds after, the script says so. It then stops with
an error instead of reporting a good install.

Pin a version or change locations with `HELMCENTRAL_VERSION`,
`HELMCENTRAL_PREFIX` and `HELMCENTRAL_STATE_DIR`. The service uses whatever
locations you choose. A later plain re-run, without those set, picks them up
from the installed service, so it doesn't start a new empty install somewhere
else. Set them again to move an install on purpose.

If it can't read a location from the installed service in that plain form, it
stops and tells you which variable to set, rather than guessing.

The script writes the service file itself. It asks for `sudo` first, and then
reads the file and its drop-ins with it. It stops if it can't read one.

It stops before downloading anything if you've edited the `Environment`,
`EnvironmentFile`, `User` or `Group` lines, and it names each one. It replaces
the rest of the file, so keep any other edits in a drop-in. Put `User`, `Group`
and `SETTINGS_FILE` back as they were, because a drop-in can't hold them, and
remove any `EnvironmentFile` line, because the file the script writes has none.
`SETTINGS_FILE` must name the `settings.yaml` in the state folder. Other
`Environment` lines can move to a drop-in.

If the service is masked, which `systemctl mask` does, the script stops and
tells you to run `systemctl unmask helmcentral` and then run it again. A service
file that is a link to nowhere, or not a regular file, stops it too and is
named. A link to a real service file works as it did.

To change the port, put `Environment=PORT=<port>` under `[Service]` in
`/etc/systemd/system/helmcentral.service.d/override.conf`, put
`Environment=PORT=8080` back in the service file, and run the script again. A
line that carries on over the next one, with a backslash at the end, also
stops the script. Join it up or restore it.

`User` and `Group` must be the user this run would use, and two cases get their
own message:

- **`root`, with `useradd` there now:** An earlier run wrote `root` because the
  machine had no `useradd`. Delete the service file and run the script again
  with `HELMCENTRAL_PREFIX` and `HELMCENTRAL_STATE_DIR` set to where the install
  is.
- **`helmcentral`, with no `useradd` or `adduser`:** That's how v0.70.0 wrote
  the file on such a machine, and the service could never start. Create the
  `helmcentral` user, or delete the file and run the script again with both
  variables set to run as `root`.

Setting `HELMCENTRAL_STATE_DIR` is still the way to fix a broken state folder
line. It skips a state folder line that holds that one setting and nothing else,
with or without quotes and blanks around it. It also accepts a settings line
that names the old or the new state folder's `settings.yaml`. A line that sets
something more alongside it stops the script, and so does a state line it can't
read. In that case, restore the line to `Environment=HELMCENTRAL_STATE_DIR=/path`.
Leave only one such line.

A drop-in file in `helmcentral.service.d` may set the port or anything else,
except `ExecStart`, `User`, `Group`, `WorkingDirectory`, `EnvironmentFile`,
`HELMCENTRAL_STATE_DIR`, `SETTINGS_FILE` and an empty `Environment=`. Those
would override what the script installs, so it stops and names the file. Names
that start with a dot, and anything that isn't a regular file, are skipped,
because systemd ignores them too.

The service can't see `/home`, `/root`, `/run/user`, `/var/run/user`, `/tmp`,
`/var/tmp`, or `/var/home` and `/var/roothome` (the real home folders on Fedora
Silverblue), so the script refuses those for either location, and anything under
them, before it changes anything. For the state use a place such as
`/var/lib/helmcentral` or `/opt/helmcentral`. For the program use
`/usr/local/bin` or `/opt/helmcentral-bin`. On Linux the state folder may use
only letters, digits and `/ . _ -`, and so may the program's folder when there's
a service. On macOS there are no such limits.

On Linux the service's user takes ownership of everything in the state folder.
So the script accepts `HELMCENTRAL_STATE_DIR` only in these cases:

- it doesn't exist yet
- it's an empty folder (one holding only `lost+found` counts)
- it's the folder the installed service already uses
- it already holds `data`, `cache` and `plugins` folders
- it's a restored backup, which is a `data` folder with `helmcentral.sqlite` or
  `secrets.key` in it

Anything else, including a file, stops the install. It also stops if the state
path goes through a symbolic link. Give the state a new folder, such as
`/var/lib/helmcentral` or `/opt/helmcentral`.

For the same reason, the program's folder can't be the state folder or inside
it, or the service's user would own its own program. A state folder inside the
program's folder is fine, unless it's at or under the program file itself
(`helmcentral` in that folder). The script stops before downloading. If the installed
service already has that layout, run the script with `HELMCENTRAL_PREFIX` set to
another folder.

On Linux, `HELMCENTRAL_PREFIX` must be a full path starting with `/`. The script
works out where the program's folder really is, following any symbolic links,
checks that place and installs there, so the service file names the real folder.
So a link is fine when it leads somewhere allowed, such
as `/usr/local` on Fedora Silverblue, and refused when it leads into the state
folder or somewhere the service can't see. A link that leads nowhere stops the
script, and so does a path with `.` or `..` parts. The state folder may go
through no link at all. The program's folder is checked this way when there's a
service, and on any Linux install where the service user isn't `root`.

The script runs on the 64-bit boards and on the 32-bit ARMv7 ones, which means
a Pi 2 or later. It refuses the older ARMv6 boards (Pi 1, Pi Zero, Zero W and
Compute Module 1), because there's no program for them.

These two commands are useful afterwards:

```sh
systemctl status helmcentral
journalctl -u helmcentral -f
```

On macOS the script installs the binary and prints how to run it, but it
doesn't set up a launchd service. You need macOS 13 or newer. On Windows, download the `.zip` from the
[releases page](https://github.com/gterrill/helmcentral/releases).

## Manual binary download

Take the archive for your platform from the
[releases page](https://github.com/gterrill/helmcentral/releases), then:

```sh
tar -xzf helmcentral_<version>_linux_arm64.tar.gz
sudo install -m0755 helmcentral /usr/local/bin/helmcentral

# State needs an explicit home, or it lands in the working directory.
sudo mkdir -p /var/lib/helmcentral
HELMCENTRAL_STATE_DIR=/var/lib/helmcentral \
  SETTINGS_FILE=/var/lib/helmcentral/settings.yaml \
  helmcentral
```

The archive also contains `packaging/helmcentral.service` if you want the
systemd unit, and `settings.example.yaml` as a starting config.

## Docker

The image is multi-arch (amd64, arm64, armv7), so it runs on a Raspberry Pi 2
or later, including the Zero 2 W. It doesn't run on the older ARMv6 boards:
the Pi 1, Pi Zero, Zero W and Compute Module 1.
Take `docker-compose.yml` from the repository, then run these from the
directory containing it:

```sh
# 1. Add the reference plugins first. Compose bind-mounts ./plugins, and without
#    them there are no tide, weather, wave or warning providers. They are
#    deliberately not baked into the image, so you can add or update one without
#    repulling. Both commands run under sudo: the directory holding
#    docker-compose.yml is often root-owned (/opt, /srv), and sudo on mkdir
#    alone leaves tar unprivileged against the directory it just created.
sudo mkdir -p plugins && curl -fsSL \
  https://github.com/gterrill/helmcentral/releases/latest/download/helmcentral-plugins.tar.gz \
  | sudo tar -xz -C plugins

# 2. Start it.
docker compose pull
docker compose up -d --force-recreate
```

The dashboard is served at <http://localhost:9091>. To serve it elsewhere,
change the left-hand side of the port mapping. State goes to `./backend-data`,
which is created on first run, so nothing needs to exist beforehand.

Stop with `docker compose down`.

## Upgrading across a breaking release

See [Upgrading](upgrading.md).
