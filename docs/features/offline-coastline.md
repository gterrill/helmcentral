# Offline coastline

The offline coastline is a copy of the charted coastline and reefs, kept aboard
for the water around the boat. It means questions about land and shelter still
get an answer at anchor with no signal. Today Mate uses it to say which wind
directions an anchorage is protected from. It also uses it to work out how far a
passage is by water, round the islands and headlands in the way. A land layer
for the chart and distance-to-land checks could use it later.

It's **off until you turn it on**, because filling it uses the internet. The
steps are in [Turn on the offline
coastline](../how-to/turn-on-the-offline-coastline.md).

## What it holds

The map is cut into squares 1° of latitude by 1° of longitude. Each one is a
**coverage square**, named by its south-west corner. The square at 21°S 148°E
runs from 21°S to 20°S and from 148°E to 149°E. In each square Helmcentral keeps
the coastline and the reefs, taken from OpenStreetMap, and the date it was
downloaded.

**Coverage** is every square any part of which lies within 200 nautical miles of
the boat, plus every square you've downloaded earlier. Squares that are all land
are left out (see below). That's roughly 40 to 60 squares, and tens of
megabytes to download.

- **New squares only:** As the boat moves, only squares newly within 200 nm are
  fetched.
- **Squares behind you stay:** Sailing a cruise home again needs no downloads.
  Only **Clear coverage** removes them.

**Squares that are all land are skipped.** A square with no part of it within 20
nm of the sea, such as the middle of a continent, can't matter to a shelter
estimate. A shelter estimate looks no further than 15 nm from the water.
Helmcentral doesn't download such a square, and the page says how many it left out.

- **When in doubt, it downloads:** The Caspian Sea and Antarctica count as
  coastal, and so does any island too small for the land data to show.
- **Squares you already hold:** A square of that kind that you already hold
  stays.
- **Asking about an inland spot:** A shelter estimate asked for a position in an
  all-land square answers that the spot is inland, with no anchorage shelter to
  estimate.

Squares come down one at a time, nearest the boat first, with a pause between
each. They come from the Overpass server set in **Settings → Plugins →
OpenStreetMap (Overpass)**, the same one place names use. A public server can
take the better part of a minute per square in busy hours. A server aboard
answers in seconds. See [Run your own Overpass
server](../how-to/run-your-own-overpass-server.md).

A square held from an older version of Helmcentral has no map-data date. It stays
on the boat and Mate keeps using it for shelter and passage distances. Helmcentral
downloads it again in the background, one square at a time, and replaces it only
when the download works. That needs internet, so with no signal the old square
stays as it is. The page counts these as **awaiting refresh**. If a try fails, it
lists the square with the reason and says the old copy is kept. The page also
says when it will try again. The weekly edit check skips a square until it has
been downloaded again.

## Asking for squares

Coverage follows the boat, so it can't help with a coast you haven't reached.
To fill squares ahead of a passage, ask for them yourself in **Settings →
Offline coastline**. The steps are in [Turn on the offline
coastline](../how-to/turn-on-the-offline-coastline.md).

- **Zoomed in:** Squares can be picked only when the map shows about 30° across
  or less.
- **Switch on:** The switch has to be on. A request never turns it on, and with
  it off the page says so.
- **Before the ring:** Squares you ask for download before the squares around
  the boat. They go in the order you asked, and within one request the nearest
  the boat comes first.
- **One hundred at a time:** A request can add up to 100 squares. If you
  select more, the confirm says how many need downloading and asks you to select
  fewer.
- **All land:** An all-land square can be selected. It isn't downloaded, and the
  confirm says how many it skips.
- **Changing your mind:** **Remove** on a square you asked for, while it's still
  waiting or has failed, cancels the request.
- **Kept like any other:** A square you asked for is held once it arrives. It's
  checked each week, counted by **Update** and removed only by you.

Requests are kept if the switch goes off or Helmcentral restarts, and carry on
when it's back. **Clear coverage** cancels them as well.

A square with no coastline in it, which is open sea, is still a square, and
it's stored as one. If a square fails, Helmcentral keeps the reason, shows it on
the page, and tries it again later, waiting longer after each failure.

Helmcentral can't tell which squares are near without a position fix. It waits,
and the page says **Waiting for a position fix**. A fix means a position the GPS
has validated. An old or suspect position doesn't count. Mate keeps answering
from the squares already held.

## Keeping it current

Once a week Helmcentral asks whether the public map has changed inside each
square since you downloaded it, and keeps the count as that square's **edits
since**. It never replaces a square on its own. When some squares have edits
since, the page shows an **Update** button, and tapping it downloads those
squares again. New coverage, by contrast, downloads by itself, since it only
adds shoreline where there was none.

The check needs two things from the Overpass server. If either is missing, the
page shows a line starting "Edit check on hold" under the switch, and the check
tries again later. Downloading new squares carries on meanwhile, because it
needs neither.

- **Element timestamps:** The server can only say what changed if it keeps them.
  The server set up in [Run your own Overpass
  server](../how-to/run-your-own-overpass-server.md) does. A server without
  them can't answer, and the page says it was set up without element
  timestamps. You fix that by importing the server again with timestamps on.
- **Current map data:** A server whose own data is more than three days old
  has stopped applying its daily updates. A count of zero
  would be misleading. The page then says the server's map data is from a
  given date and that it has stopped applying its daily updates. No square shows
  a count until the server catches up. A square you downloaded after the
  server's last update has nothing to count yet, and is simply checked again
  the following week. A server set up with the guide applies
  daily updates, so this points to updates that have stopped.

If the page says neither the osm-overpass plugin nor the Overpass server gave
the date of its map data, there are two likely causes. The plugin may be older
than Helmcentral, or the server may still be importing. Wait for the import to finish. If the message
stays, update the plugin bundle. Downloads of new squares wait too in that case.
A square can't be saved without that date.

The count is a hint, not a diff. It sees coastline and reef outlines that were
edited or added. It doesn't see a deleted outline, or a point nudged within one
that wasn't otherwise touched. A square with a handful of edits from years of
mapping is usually not worth the bandwidth. One with many, or one you're about to
rely on, is.

## What Mate does with it

If you ask Mate to assess an anchorage, it estimates the shelter from this
coastline alone. That's a **shelter estimate**. Mate reads the shoreline out to 15 nm in
every direction and reports the **sheltered arcs**. These are the runs of
compass directions the spot is sheltered, partly sheltered or exposed from, with
the distance to the nearest land or reef each way. Inside a reef it reports
**reef shelter** instead, which depends on the tide and is never better than
partial. See [Mate](assistant.md) for how it uses the result.

A shelter estimate needs every square its 15 nm reaches. Near a square's edge
that includes the neighbouring squares, up to three more at a corner. If any of
them isn't held yet, Mate says which, and why:

- **Offline coastline is off.** Turn it on in Settings → Offline coastline.
- **Inland.** The position is on land well clear of the sea, so there's no
  anchorage shelter to estimate.
- **Outside coverage.** The position isn't in any square held, and it isn't
  within 200 nm of the boat.
- **Still downloading.** The square is in range and on its way.
- **A square failed.** It gives the reason the download failed.

Mate never falls back to looking the coastline up over the internet at that
moment. Either the squares are aboard or it says they aren't.

### Passage distances

When you ask how far it is to a place, Mate finds the shortest way **over
water** from the boat, or from a start you name. It does the same when you ask
for the time and fuel to get there. It goes round any island in the way. So a
place on the far side of an island gives you the real run, not the line across
the chart.

- **What it says:** The distance by water, the straight-line distance beside it
  for comparison, the course of the longest leg, each leg, and the bends it rounds.
- **Clearance:** In open water the route keeps about 90 m (0.05 nm) off the
  charted shore. In a narrow river, creek or canal it runs down the middle
  instead, so it can use water down to about 23 m wide. Anything narrower
  counts as closed, and Mate says so when it can't find a way through.
- **A place on the shore:** A town, jetty or marina is often charted a few
  metres inland. A marina up a river can sit further back, because the charts
  close the river mouth, and an island's marked point sits in its middle. Mate
  measures to the water in front of the place, up to a mile and a half out, and
  says how far it moved. That stretch isn't in the distance, time or fuel.
- **Reefs:** A reef isn't treated as land. Mate's route can cross one, so check
  the chart.

A route needs every square between the two ends and a few miles either side, so
if one is missing Mate says which and gives no distance:

- **A square isn't downloaded.** It names the square, such as 21°S 148°E.
- **A position is on land.** Either end is more than a mile and a half inland,
  as a town usually is. Mate then looks for that town's marina, harbour or
  anchorage and says which one it used.
- **No way through.** No water joins the two within 50 nm of the line.
- **Too far.** A run over 300 nm needs shorter legs.
- **Too intricate.** Very rarely, a run crosses so much broken coast that Mate
  can't search all of it at once. It also gives up if the search runs longer
  than 30 seconds. Either way it says so and asks for shorter legs.

Mate never replaces a missing route with the straight line. It says it can't
give a passage distance and why.

## Where it stops

- Coverage doesn't cross the 180° meridian or reach the poles. In those areas
  the page says so and downloads nothing, and you can't pick squares there.
- Mate can't ask for squares. It names the missing one and points you to
  **Settings → Offline coastline**.
- It's OpenStreetMap's coastline, so it's only as accurate and complete as the
  people who drew it. A position drawn as open sea reads as exposed all round.
- A route knows nothing of depth, tidal gates, restricted areas or reefs. It
  finds the shortest water the charted coastline allows, so check it against the
  chart.
- A shelter estimate can't see wind bending round a headland, gusts funnelling
  down a valley, or swell wrapping a point or crossing a reef. Treat it as a
  first look and compare it with the forecast.
- It needs the current OpenStreetMap place-names plugin (see [Provider
  plugins](../reference/plugins.md)). With an older copy, the page says the
  plugin needs updating and nothing downloads.
