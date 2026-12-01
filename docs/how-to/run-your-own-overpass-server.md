# Run your own Overpass server

Place names, Nearby, Mate's place lookups and the
[offline coastline](../features/offline-coastline.md) all ask an Overpass
server for OpenStreetMap data. The public ones are shared, and over a boat's
link they're slow when they answer at all. A server aboard answers in a
fraction of a second. It never turns Mate away, it keeps working when the link
is down, and it keeps the boat's position off the internet.
[Place names and nearby places](../features/place-names.md#running-your-own-server)
weighs the benefit against the cost.

You need three things:

- **A home server:** One that runs Docker apps (these steps use ZimaOS).
- **Disk space:** About 15 GB free for all of Australia. See [How much
  disk it needs](#how-much-disk-it-needs).
- **Internet:** A connection for the first import, then for a few minutes
  once a day to apply the map's updates.

## Install the server

1. Get the app file:
   [docker-compose.yml](https://github.com/gterrill/helmcentral/blob/main/packaging/overpass/docker-compose.yml)
   (or the
   [raw file](https://raw.githubusercontent.com/gterrill/helmcentral/main/packaging/overpass/docker-compose.yml)
   to save). It isn't part of the release download. Its header comment repeats
   these steps.
2. Choose your region and edit the two placeholders in the file. They're
   blank on purpose, so an unedited file won't start.
   - `OVERPASS_PLANET_URL`: the download for everywhere you might cruise, not
     only where you are now. Browse
     [download.geofabrik.de](https://download.geofabrik.de/), pick your country,
     and copy the link ending `-latest.osm.pbf`. For Australia it is
     `https://download.geofabrik.de/australia-oceania/australia-latest.osm.pbf`.
   - `OVERPASS_DIFF_URL`: the daily updates. It must be the `-updates/` feed of
     the same Geofabrik region as `OVERPASS_PLANET_URL`: the same address with
     `-updates/` in place of `-latest.osm.pbf`. For Australia it is
     `https://download.geofabrik.de/australia-oceania/australia-updates/`. A
     feed for a different region would corrupt the database.

   The server imports the whole region. You can crop it to a smaller box to
   save disk, and the file's header comment says how. Be careful, though.
   Nothing warns you when the boat sails past the edge of the box. Place names
   and Mate find nothing out there, and the offline coastline saves those
   squares as open water, so a route runs straight over the land. Crop only if
   the disk can't hold the whole region, and keep the box well beyond anywhere
   you might go.

   The file also keeps the server's element timestamps on and applies the daily
   updates. The weekly [offline
   coastline](../features/offline-coastline.md#keeping-it-current) check needs
   both. The timestamps let the server say what changed. The updates keep its
   map data current enough for there to be something to find.
3. On the home server, add the file as a custom app. On ZimaOS that is **App
   Store → Custom Install → Import**.
4. Start the app. The first start downloads the extract and builds the
   database. Expect one to several hours. The server doesn't answer until that
   finishes.

Once it's running, the server applies the map's daily updates by itself, so
its data stays within a day or so of the public map. To import again, for a
different region or after changing a crop, delete the app's `db` folder
(`/DATA/AppData/overpass/db` on ZimaOS) and start the app again.

If you cropped the region and the boat has since sailed past the edge, import
again with a bigger box or none. Then download the offline coastline squares
beyond the old edge again. Until you do, they still show as held but have no
coast in them.

1. Open **Settings → Offline coastline** and choose **Select squares**.
2. Select the squares beyond the old edge, choose **Remove** and confirm.
   Squares within 200 nm of the boat download again by themselves.
3. Select the others again and choose **Download**, as in [Turn on the offline
   coastline](turn-on-the-offline-coastline.md). Don't use **Clear coverage**
   for this. It deletes every square you hold, not just the empty ones.

## How much disk it needs

Here's one measured import, all of Australia with element timestamps, in
November 2026:

- **Download:** about 1 GB. The import deletes it once it's converted.
- **Converted copy during the import:** about 1.9 GB. The import deletes it
  when it finishes.
- **Finished database:** 9.1 GB, about nine times the download.
- **Time:** about 2 hours 15 minutes on one processor core.

The database size goes with the size of the download, not the size of the
country. Allow about 15 times the download free before you start, which is
15 GB for Australia. That covers the finished database, the converted copy
and some room to spare. Look at the size of the `db` folder once the import
finishes so you know your own figure. The daily updates grow it slowly after
that.

## Re-import a server set up before timestamps were kept

Re-import the server if the offline coastline page shows either of these under
the switch, after "Edit check on hold":

- **No timestamps:** "The Overpass server was set up without element
  timestamps, which the weekly edit check needs."
- **Stale data:** "The Overpass server behind the osm-overpass plugin has map
  data from ..., so it has stopped applying its daily updates and has nothing
  new to check."

A server installed before the weekly coastline check was added keeps no element
timestamps and applies no daily updates. It gives the first message, and the
second once it has timestamps. Changing the settings does nothing to the data already
imported. The server has to import again, with both set:

1. Update the app file. Either copy the current
   [docker-compose.yml](https://github.com/gterrill/helmcentral/blob/main/packaging/overpass/docker-compose.yml)
   again, keeping your own `OVERPASS_PLANET_URL` and any crop, or edit the
   existing settings. Set `OVERPASS_META` to `"yes"`, and set
   `OVERPASS_DIFF_URL` to the `-updates/` feed of the same Geofabrik region as
   `OVERPASS_PLANET_URL`. Make sure `OVERPASS_UPDATE_SLEEP` is there too
   (`"86400"`, one day).
2. Stop the app, then delete the app's `db` folder (`/DATA/AppData/overpass/db`
   on ZimaOS).
3. Start the app. It imports again, which takes the same hours as the first
   import. The server doesn't answer until the import finishes, so lookups and
   the weekly check wait until then.

Check that the disk has room before you start. [How much disk it
needs](#how-much-disk-it-needs) has the figures.

If the stale-data message comes back on a server you've already re-imported,
the server isn't applying its updates. Check that `OVERPASS_DIFF_URL` is set to
the right region's feed and that the app is running.

## Point Helmcentral at it

1. Open **Settings → Plugins → OpenStreetMap (Overpass)**.
2. Set **Overpass server** to `http://<server-address>:12345/api/interpreter`,
   using the home server's address on the boat network, for example
   `http://192.168.1.20:12345/api/interpreter`.
3. Add the server address to **Allowed Hosts** (comma-separated), for example
   `192.168.1.20`. Saving that field replaces the whole list, so keep the
   entries already there, `en.wikipedia.org` in particular (it supplies the
   short descriptions). Keep the public servers too if you want them as a
   fallback you can switch back to.
4. Save, then restart Helmcentral. Changes to allowed hosts only take effect
   after a restart. The Overpass server field itself applies at once.

Plain http is accepted here because the server is on your own network. Any
address outside it has to be https.

## Check it

Open a Nearby map or ask Mate where the nearest anchorage is. If a lookup
fails, check three things:

- **The import:** It may still be running.
- **The restart:** You may not have restarted Helmcentral since you added the
  address to Allowed Hosts.
- **The address:** The address and port in **Overpass server** may not match
  the app.

Once all three are right, answers come back at once.

To check that the daily updates are being applied, ask the server for its data
date the day after the import, and again a day later. In the answer to any
query, `timestamp_osm_base` under `osm3s` should have moved forward by about a
day. If it stays put, the updates aren't running.
