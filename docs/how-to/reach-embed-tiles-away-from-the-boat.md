# Reach embed tiles away from the boat

An Embed tile shows a page from another device on the boat, such as a camera,
a Grafana panel or a Node-RED dashboard. Your browser loads that page straight
from the device, not through Helmcentral. So a tile set to a boat address like
`http://192.168.1.50:8080` only works while your phone or laptop is on the
boat's network. Away from the boat the tile stays blank, even though the rest
of the dashboard reaches you over Tailscale.

The fix is `tailscale serve` on the device that serves the page. It gives the
page its own `https://` address on your tailnet, and that one address works
aboard and away. Two quicker fixes look tempting, but each breaks somewhere:

- **The device's Tailscale address:** An address like `http://100.x.y.z:8080`
  works when you open Helmcentral over `http://`. It fails whenever you open
  Helmcentral over `https://`, such as its Tailscale name or a phone's Home
  Screen copy installed from that name. The browser refuses to show a plain
  `http://` page inside an `https://` one, and the tile stays blank without
  saying why.
- **A Tailscale route to the boat address:** A route to one device's boat
  address can send that device's traffic through Tailscale even while you're
  aboard. If the route stops working on board, you end up switching Tailscale
  off every time you're home.

The [dashboard](../features/dashboard.md) page covers the Embed tile itself,
and [Tiles](../reference/tiles.md) lists its settings.

## Before you start

You need these in place first:

- **The device on your tailnet:** The device that serves the page runs
  Tailscale and shows up in your Tailscale admin console.
- **HTTPS on your tailnet:** MagicDNS and HTTPS certificates are turned on in
  the Tailscale admin console. Tailscale's page on [Tailscale
  Serve](https://tailscale.com/kb/1312/serve) shows where. Each certificate
  puts the device's name on a public list of certificates, so give the device
  a name you don't mind anyone seeing before you serve it.
- **Tailscale on every viewer:** Each phone, tablet or laptop that shows the
  tile has Tailscale switched on, aboard as well as away.

## Give the page an https address

1. On the device that serves the page, run `tailscale serve status` to see
   which ports Tailscale already serves. Pick a port that isn't listed. Port
   443 gives the shortest address, but a port such as `8443` works as well.
2. Run this, with your chosen port and the port the page listens on:

   ```sh
   tailscale serve --bg --https=8443 http://127.0.0.1:8080
   ```

   If Tailscale runs in a Docker container on that device, put `docker exec
   <container name>` in front of the command. The container needs host
   networking, so that `127.0.0.1` means the device itself. If the container
   is set up with `TS_SERVE_CONFIG`, it replaces what you serve with that file
   every time it starts, so put the setting in that file instead.
3. The command prints the new address, such as
   `https://camera.your-tailnet.ts.net:8443/`. Open it in a browser on your
   phone to check that the page loads.
4. In Helmcentral on a laptop or tablet, open the dashboard page with the tile
   and turn layout mode on. Layout mode doesn't open on a phone-sized screen.
   Press the **Configure** control on the tile's title bar, the sliders icon.
   Put the new address in **URL**, with the same path and options as the old
   one, and press **Save**.

Tailscale keeps the setting through restarts. In Docker, that's only true when
the container keeps its Tailscale state in a folder on the device, and doesn't
use `TS_SERVE_CONFIG`. To stop
serving the page, run `tailscale serve --https=8443 off`.

## Check that it stays on the boat's network

Aboard, Tailscale normally connects your phone or laptop straight to the device
over the boat's network, so the page uses none of your internet data. When it
can't connect directly, it sends the traffic through one of its relay servers
on the internet instead, and nothing on screen tells you. A camera stream
through a relay can use a few gigabytes an hour. It also uses the boat's
internet twice, once on the way out and once on the way back. That matters on
a mobile data plan with a monthly limit.

Check it once, aboard, with Tailscale on:

```sh
tailscale ping camera
```

Use the device's Tailscale name in place of `camera`. The first few replies
can say `via DERP` while Tailscale looks for a direct path, so read the last
line:

- **Direct:** It names the device's boat address, such as `via
  192.168.1.50:41641`.
- **Relayed:** It still says `via DERP` with a short region code in brackets,
  such as `DERP(syd)`, and a line below says `direct connection not
  established`.

On a phone, open the Tailscale app, tap the device and ping it from there.

Away from the boat, the page always comes through the boat's internet
connection, whichever address you use.

## Where this stops

This fix has a few limits:

- **Wall displays off the tailnet:** A tile's address is the same on every
  screen that shows its page. A wall display that isn't on Tailscale can't open
  a `ts.net` address, so keep the boat address for the tiles on its pages.
- **Pages that load from elsewhere:** If the page fetches parts of itself from
  another port or a fixed `http://` address, those parts still fail away from
  the boat. Only what comes through the served port works.
- **Pages that refuse to be framed:** A page that won't show inside another
  site stays blank at any address. Grafana, for example, needs embedding
  allowed in its own settings.
