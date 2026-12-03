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
watch and alarms pause for a few seconds. If the service isn't running a couple
of seconds after the restart, the script says so and stops with an error
instead of reporting a good install.

Pin a version or change locations with `HELMCENTRAL_VERSION`,
`HELMCENTRAL_PREFIX` and `HELMCENTRAL_STATE_DIR`. The service uses whatever
locations you choose. A later plain re-run, without those set, picks them up
from the installed service, so it doesn't start a new empty install somewhere
else. Set them again to move an install on purpose.

The service can't see `/home`, `/root`, `/run/user`, `/tmp` or `/var/tmp`, so
the script refuses those for either location, and anything under them, before
it changes anything. Use a place such as `/opt` or `/var/lib` instead. The
locations may use only letters, digits and `/ . _ -`. Without a service, such
as on macOS, there are no such limits.

The script runs on the 64-bit boards and on the 32-bit ARMv7 ones, which means
a Pi 2 or later. It refuses the older ARMv6 boards (Pi 1, Pi Zero, Zero W and
Compute Module 1), because there's no program for them.

These two commands are useful afterwards:

```sh
systemctl status helmcentral
journalctl -u helmcentral -f
```

On macOS the script installs the binary and prints how to run it, but it
doesn't set up a launchd service. On Windows, download the `.zip` from the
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
