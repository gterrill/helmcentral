# The dashboard

The dashboard is the screen you look at whilst the boat is in operation. It
shows the readings that are relevant to what you're doing at that moment. That
means depth and wind when you're conning, battery state and solar yield over an
overnight anchor, and engine temperature and fuel burn on passage. You set up
the screens yourself so that the readings in front of you are the ones that
actually matter.

Each layout is a **page**, and pages are how you switch jobs. Most boats end up
with a handful: Anchored, Underway and an engine watch. Each page is a grid of
instrument tiles that read live from the boat's instrument network.

## Connection loss

If this screen loses its link to Helmcentral, a **Server connection
unavailable** banner appears across the top of the page, on a phone and at the
helm. You can't dismiss it. Everything below it is the last thing that arrived,
whether telemetry, anchor-watch state or alarm status. Read it as history, not
the boat's current state.

The dashboard reconnects on its own. Here is how it detects a lost link and how
the warning clears:

- **Instant warning:** If the link fails outright, or the device reports itself
  offline, the banner appears immediately.
- **Silent drops:** If the link goes quiet without failing, it takes 45 seconds
  to catch.
- **Waking up your device:** When you return to the screen, the dashboard checks
  the clock again. A phone that slept through an outage therefore doesn't wake
  up showing a stale screen as if it were live.
- **Clearing the warning:** Only a fresh reading clears it.

The banner tracks one thing: this screen's link to Helmcentral. A source
dropping off the boat's network is a different problem, covered under [When a
source goes quiet](#when-a-source-goes-quiet). Alarms carry on running on the
Helmcentral box while a phone can't reach it. The phone just can't tell you what
they're doing.

## Instrument tiles

Twenty built-in tiles cover the boat's core systems, from Vessel and Wind
through Current, Battery & Power, Autopilot, Security Alarm and Forecast
Conditions. You can
also build seven more types yourself, including these:

- **Gauge:** Shows any single reading that has no dedicated tile of its own.
- **Engine cluster and gauge group:** Each shows one piece of your equipment.
- **Embed:** Shows a URL, such as a camera feed or a Grafana panel. To see it
  away from the boat, follow [Reach embed tiles away from the
  boat](../how-to/reach-embed-tiles-away-from-the-boat.md).
- **Nearby map:** Shows the points of interest around the vessel (see [Nearby
  map](#nearby-map) below).
- **Floorplan:** Shows a picture of your boat with readings on it (see
  [Floorplan](#floorplan) below).

See [Tiles](../reference/tiles.md) for the full catalogue and every tile's
fields.

## The indicator ribbon

The indicator ribbon is a strip of labelled status cells and a CHK cell, pinned
above the grid on every dashboard page, inside whatever skin that page uses. The
strip belongs to the vessel, not the page. It has the same lamps in the same
order wherever you look, so a glance always means the same thing.

It stays off the Forecast, Windy, Anchor Watch and Settings panels, which rely
on the alarm banner instead. It also stays off wall displays, where it would
spend a third of a 360px-tall strip on the least page-specific information on
screen.

Each cell shows an icon, the full name of the system and a short reading: On,
Off, or `--` when nothing is reporting.

- **Colour:** A cell fills green when the system is on and stays dark when it's
  off.
- **No data:** A dashed outline means the boat isn't getting data for it, which
  isn't the same as off. A source that goes quiet never keeps showing its last
  "on".
- **Alarms:** While an active alarm is on a cell's signal, the cell turns amber
  or red to match the alarm, whether the system is running or not. That way the
  ribbon never disagrees with the alarm card. Tapping a cell with an alarm opens
  the alarms panel.
- **Groups:** Cells can be given a group such as Propulsion or Power, and
  neighbouring cells in the same group share one heading.
- **Narrow screens:** The row wraps onto more lines on a narrow screen instead
  of scrolling.

The CHK cell sits first. When it's quiet, it reads CHK. With alarms active, it
widens, takes the colour of the worst one, and shows the number active and that
alarm's title.

The order never changes on its own. A lamp that trips doesn't jump to the front,
and a lamp that clears doesn't vanish, because a ribbon earns its place only if
you can memorise it. Sorting out which alarm matters most is the alarm banner's
job, and it counts each severity currently active, worst first.

If one page wants status lamps beyond the vessel-wide set, add an indicator tile
to that page directly. It's configured the same way and leaves the pinned ribbon
alone. See [Pin an indicator ribbon](../how-to/pin-an-indicator-ribbon.md).

## Day, night and auto

The button at the right of the header sets the theme for this browser. Each
press steps Day, then Night, then Auto. Auto shows the night theme from sunset
to sunrise and the day theme the rest of the time, using sunrise and sunset on
the Clock tile. A helm display therefore dims itself at dusk without anyone
touching it. The button reads "Auto" with a sun or moon for the current theme,
and its hover text gives the time the theme ends.

Auto needs a forecast with sunrise and sunset. Without one, it keeps the current
theme and doesn't guess. The hover text then says sunrise and sunset aren't
available. Day or Night will hold the theme you want until the forecast returns.

## Arranging it

Toggle layout mode in the header to drag, resize, remove and add tiles, name or
delete the page, switch its skin, or put it on a wall display. You can also
promote one tile to **hero**, an enlarged, full-width row above the rest of the
grid. It's useful for the one reading a page exists for, such as anchor distance
on an anchorage page. Everything else keeps the position you gave it.

The Wind and Engine Cluster tiles are drawn at a fixed proportion and fill
whatever size you give them, centred in the tile, up to twice their usual size.
Drag one larger and the dial and its readings grow with it. Make it smaller and
they shrink. On a phone or in a narrow window, they fit the screen width as
before.

When its list is empty, the Nearby Vessels tile says why. It shows "AIS
unavailable" when Helmcentral can't read AIS, and "AIS silent for 25m" when
SignalK is working but no vessel has reported for over ten minutes. On a narrow
tile, a long vessel name takes a second line instead of being cut off.

Nearby Vessels is a list that grows and shrinks as contacts come and go. How
tall it is drawn depends on what's under it:

- **Lowest in its column:** When nothing is below it, the tile is drawn only as
  tall as its list needs, down to a header and one line. It's never taller than
  the height you set, and the space below is left empty rather than padded.
- **Another tile underneath:** The tile keeps the height you gave it, so nothing
  on the page shifts when a contact appears or leaves.
- **Layout mode:** Every tile shows the height you set, so dragging and resizing
  work on your own numbers.

Helmcentral saves everything on the box as you make each change, not in the
browser. A tablet at the helm and a phone in a bunk therefore show the same
arrangement and find it again next session. Page order is shared the same way:
the sidebar and the page dropdown follow one saved sequence.

The grid itself shows and updates live on any screen. Layout mode, the toolbar
and the tile picker need a screen at least 1024px wide, so a laptop or a
landscape tablet.

See [Create a dashboard page](../how-to/create-a-dashboard-page.md) for the
full walkthrough, including renaming and deleting, and [Reorder dashboard
pages](../how-to/reorder-dashboard-pages.md) for changing the sequence.

## Full screen

Tap the full screen button (four outward corners) in the header, and the
sidebar, header and browser bars disappear, leaving the tiles across the whole
screen. A tablet mounted at the helm or a screen at the nav station then reads
like a dedicated instrument. Here is how full screen behaves:

- **Alarms:** A live alarm still shows over the grid, because full screen never
  quiets one.
- **Coming back:** To bring the sidebar and header back, press Esc. On a screen
  with no keyboard, tap the small exit button in the corner. Following an alarm
  banner into the alarms list also brings them back, since you need the sidebar
  to get anywhere else from there.
- **Swiping between pages:** On a touchscreen, swipe left or right anywhere on
  the grid to move to the next or previous page. They're in the same order as
  listed normally. A page name and its position ("2 / 4") show briefly in the
  middle of the screen, so you know where you landed. A map or chart keeps its
  own drag for panning or reading values. Swiping across one moves the map or
  chart instead of the page.
- **Keeping the screen awake:** While full screen is on, the screen stays awake
  instead of dimming and locking on its usual timeout. That only works if you
  reached Helmcentral by an `https://` address (the Tailscale name, for
  example). Over a plain `http://` address, the browser won't hold the screen
  on, and it sleeps as normal. A phone in low-power mode may still dim it.
- **iPhone and Home Screen:** Full screen isn't offered on an iPhone, which
  doesn't support it, or in Helmcentral opened from an iPad's Home Screen icon.
  A Home Screen copy on either already fills the screen with no browser bars,
  and it keeps the screen awake while it shows the dashboard, again only over an
  `https://` address. Open another section, such as Settings or Forecast, and
  the screen sleeps on its usual timeout again.

## Wall displays

A wall display is a screen somewhere on the boat that shows the dashboard and
nothing else: no sidebar, no header, no way to click into anything. It cycles
through the pages you give it, in page order, and runs unattended. You can have
several, and they don't have to be alike. A 1920 by 360 strip at the flybridge
helm and a 55-inch television in the saloon are both wall displays, each with
its own pages.

- **One display per page:** A page belongs to one display at a time. A board
  laid out for a helm strip isn't one you want filling a television. So a page
  you like moves to another screen as a duplicate, and you rearrange it for its
  new shape.
- **No hero tile:** A page loses its hero tile once it's on a display, since the
  hero's extra row spends the vertical room the wall is measuring.
- **Deleting a display:** This never deletes its pages. They return to the
  ordinary page list.
- **No ribbon:** The pinned indicator ribbon never draws on a wall display,
  whatever page is showing. If a page needs status lamps there, it carries its
  own indicator tile.
- **Always dark:** A wall display always runs the dark theme, whatever this
  browser has stored for the ordinary dashboard.

See [Set up a wall display](../how-to/set-up-a-wall-display.md) for the device
check, mounting and adding a screen, and
[Tiles](../reference/tiles.md#wall-display-fields) for what each field on a
display's record does.

## Linking to a page

The address bar follows the panel you are on, so you can link straight to it.

| URL | Opens |
| --- | --- |
| `/` | The dashboard. On first load, this browser's remembered page if it still exists, otherwise the first page. |
| `/dashboard/<page id>` | The dashboard, that page. |
| `/forecast` | The forecast drawer. |
| `/radar` | The Windy weather map. |
| `/anchor-watch` | Anchor watch. |
| `/alarms` | The alarms panel. |
| `/settings` | Settings, General section. |
| `/settings/<section id>` | Settings, that section. |
| `/display/<address>` | That wall display: fullscreen, no sidebar, cycling the pages assigned to it. |

The first page answers to `/` as its canonical address. If you reorder the pages
so a different one comes first, the address follows, without switching the page
you're looking at.

Back and Forward move between panels the way they move between pages on any
other site. If you open Forecast, then Windy, Back returns you to Forecast
rather than closing the app. Tapping an alarm notification on your phone opens
the Alarms panel, not the dashboard.

## When a source goes quiet

The boat's instrument network keeps serving the last value a source sent. If you
stop the feed, the number stays unchanged and is easily mistaken for a live
reading. Solar output frozen at 0 W before sunrise can still read 0 W an hour
after the array started producing.

Every tile watches how long it has been since its source last sent data. After
two minutes, its header gains a `STALE` marker with the age and the tile dims.
Its readings go to `—`, because a stale reading shown as current is worse than
no reading at all.

A tile reading `—` with no `STALE` marker means something else entirely. That
reading isn't being published at all, so check the source before you go hunting
for a dead link. See [Staleness](../reference/tiles.md#staleness) for how this
plays out on Solar, gauge groups and engine clusters, and on numbers the
dashboard works out from more than one reading.

## Tile state

A tile's edge takes the colour of the worst alert level any of its readings is
currently in. That's sky for alert, amber for warn, red for alarm, and a deeper
red wash for emergency. A dot beside the title carries the same colour, since a
border alone is easy to miss along the edge of a screen.

A tile with every reading in its normal band draws no attention at all, because
colour is spent only where something needs it. A reading with no warn or alarm
threshold stays quiet until you set one in Settings. See [Tile state
colours](../reference/tiles.md#tile-state-colours) for the full rule, including
how a stale tile overrides its band colour.

## Battery & Power

The tile has four cards: State, Net, Solar and Loads. A Shore line joins them
once the shore charger has something to report. State is the big number, the
state of charge, with a bar underneath. Neither turns amber or red until you set
a matching alarm rule (see [Set the battery state-of-charge
bands](../how-to/set-battery-state-of-charge-bands.md)).

The footer projects the same state of charge at sunrise, the **Dawn figure**, so
you can tell whether the bank holds until morning. See [Battery & Power
fields](../reference/tiles.md#battery--power-fields) for what each card shows
and how the Dawn figure is worked out.

## Current

The Current tile tells you at a glance whether the water is helping the boat or
holding it back. It's two columns wide, like a Gauge tile, so it fits under one.
You add it from the tile picker, and it reads only while you're under way,
motoring or sailing. At anchor or on a mooring it shows `—` and says "Shows
under way", because the small set and drift you'd see there is noise.

It has three rows, each a small label over a reading in the same type as a
Gauge tile's:

- **Speed and From:** The speed of the current in knots, and the angle it comes
  from, measured off the bow the way the Wind tile measures wind. S35 means the
  water is coming from 35 degrees off the bow on the starboard side, and P35
  means the same on the port side. Dead ahead reads 0 and dead astern reads 180,
  because neither has a side.
- **Helping or Hindering:** The third row is the speed the current adds to or
  takes off your progress along your course. Its label is the word. "Helping"
  over +0.4 kt in teal means you're gaining four tenths of a knot from the
  water. "Hindering" over −1.8 kt in amber means the water is costing you nearly
  two knots. When the current adds or takes off less than a twentieth of a knot,
  the word is "No effect" in a plain colour.
- **Still water:** When the current is under a twentieth of a knot, the Speed
  reads 0.0, and the word is "No current". The From angle reads `—`, because
  still water has no direction worth naming.
- **When it can't tell you:** The reason replaces the label, so it needs no
  separate line. With no current reading, every row shows `—` and the Helping or
  Hindering label says "No current reading". With no compass heading, the tile
  still shows speed and the helping or hindering figure, and the From label says
  "No heading" over a `—`.
- **No navigation state:** If Helmcentral isn't getting a navigation state at
  all, the tile can't tell whether you're under way. It shows `—` and the label
  says "No navigation state", rather than claiming the boat isn't moving.
- **Stale readings:** Like the other tiles, it gets an amber outline and a
  `STALE` marker when the current stops updating, but only while it's showing
  readings. A tile left blank has nothing to go stale. See [When a source goes
  quiet](#when-a-source-goes-quiet).

Helmcentral doesn't work the current out itself. The `signalk-derived-data`
plugin in SignalK does, by comparing your speed through the water from the log
and your heading from the compass against your movement over the ground from
GPS. A log that reads high therefore shows up as a foul current that isn't
there. If the tile always says Hindering, check the log calibration before you
believe it.

## Tanks

Each tank gets a bar showing its level in percent, plus a state word that stays
readable in glare. Fuel and water turn amber and then red as they run low, and
waste turns amber and then red as it fills. A tank turns amber below its warn
level and red below its alarm level, or above them for waste. These are the same
levels the tank alarms use, so the colour on the tile and the alarm always
agree. See [Tank level alarms](alarms.md#tank-level-alarms) for the defaults and
how to change them.

The tile lists only the tanks you've given an equipment item.

If a tank has a pump, its row has a power button. Hold it to start the pump and
tap it once to stop. While the pump runs, the row shows its amps and the time
left. See [Tank pumps](tank-pumps.md).

While a fresh water or fuel tank is being filled, its state word (OK, LOW or
CRIT) gives way to the time left to full, as in "12 MIN". Until Helmcentral can
work out the time left, it reads FILLING.

- **How it knows:** The tank sender reports in steps of a couple of percent and
  holds each one for a minute or two. Helmcentral counts those rising steps and
  checks again on every update, so nothing stays switched on by itself. A step
  only counts when it takes the level above where the last step left it. A
  reading that dips and comes back, or a sender that flickers between two
  values, isn't taken for a fill. Two steps within seven minutes, with the level
  at its highest, means a hose or nozzle. Three steps within half an hour, the
  latest of them recent, means a slow watermaker. Either way the level has to
  have gained at least two percentage points, so a sender that reports tenths of
  a percent can't fake a fill with noise.
- **When it goes away:** A step down in the level ends it at once. After a hose
  is turned off it clears about seven minutes later. A watermaker's can linger
  for up to 15 minutes, because its steps come so far apart, but never for more
  than twice the usual gap between its steps.
- **Time left:** It's the time to 100% at the rate the tank has been rising.
  The minutes round to the nearest one under 30 minutes and the nearest five up
  to two hours, then read as hours and minutes. When the rate is uneven, or the
  tank is under a minute from full, the tile says just FILLING.
- **Only while stopped:** The word shows only when the boat's speed over ground
  is under one knot. If the boat has no speed reading, or the reading is out of
  date, the tile never shows a fill. The same goes for a tank whose sender has
  stopped reporting.
- **What stays the same:** Waste tanks never show a fill. A tank below its warn or
  alarm level keeps its amber or red bar and percent while it fills, and the
  alarms don't change. It takes a few minutes of filling before the word
  appears, and a restart of Helmcentral makes it start counting again.

## Floorplan

The Floorplan tile shows your own picture of the boat with live readings on it,
so you can see where each figure belongs. A tank level sits on the tank, and the
house bank charge sits beside the picture.

- **Your picture:** You upload it as a package with a night and a day version.
  The tile draws the night one on a dark screen and on wall displays.
- **Readings:** Pin a reading to a spot on the picture, or leave it in the list
  beside or below it. On a narrow tile, such as on a phone, the picture shows
  dots and every reading is listed under it.
- **Warnings:** A reading that's reached a warning or alarm level turns amber or
  red and gets a warning triangle. Tanks use the same levels as the Tanks tile,
  and equipment readings use the bands on the item's profile. Like a gauge,
  those profile bands raise alarms too.
- **Missing readings:** A reading that stops reporting shows `—` with how long
  it's been. The rest of the tile carries on.

### Several levels

One tile can show up to six levels of your boat, such as the flybridge, the
main deck and the cabins. Each level is a floorplan of its own. A tile with one
level has no overview and no level buttons.

The tile always opens on the overview, which shows the levels stacked from the
top of the boat down. Beside each level you see these:

- **Its name:** This is the floorplan's name.
- **Its lights:** You see how many are on, such as "3 lights on". A level with no
  lights says nothing about them.
- **Up to two readings:** Readings at a warning or alarm level come first, worst
  first. Then come any that have stopped reporting, and then the first ones in
  your list.
- **More warnings:** A level can have more than two readings at a warning or
  alarm level. The second line then counts the rest, such as "1 more alarm, 1
  more warning".

Tap a level, on its picture or its name, to open it. You can't switch lights on
the overview, because the lamps are too close together there.

An open level has everything the tile does with one picture: pins, labels,
lights and tank pumps. The level names stay beside it, so that a warning on
another level stays in sight. Tap another name to go to that level, or **All
levels** to go back.

The tile never changes level because of a new warning, so the picture won't move
while you're reaching for a light. It does go back to the overview by itself
after two minutes untouched. It waits while a light or pump panel is open. On a
wall display, it also goes back when the page changes.

For just over half a second after a level opens or closes, a tap on anything that
moved does nothing. That way a double tap can't open a pump panel by mistake.

Readings that aren't pinned to a picture belong to the whole tile, so they stay
put on every level. The top of the tile says "Floorplan" on the overview and the
level's name when one is open. Its light count covers every level.

A tile needs room to show all this:

- **Labels on an open level:** The tile has to be at least 1340 pixels wide.
- **Readings beside the picture:** It has to be at least 1600 pixels wide.
- **Height at 1600 pixels wide or more:** Three levels need about 430 pixels.
- **Height when it's narrower:** Three levels need about 460 pixels. A tile this
  wide puts its other readings below the picture. That takes the height to about
  520 pixels, or 580 with the security alarm switch.
- **More than three levels:** Allow another 110 pixels of height for each one.

A phone, a tablet or a short tile gets a list instead. The overview shows each
level's picture with its name, lights and readings under it. When you open a
level, a row of buttons takes you to **All levels** or to another level. A button
gets a warning icon when a reading on its level has reached a warning or alarm
level.

If a level's picture won't load, the level says "Picture not loaded". If its
floorplan can't be found, it says "Floorplan not found" instead of its name. You
can still open either one.

### Lights

If your package describes [lights](../how-to/build-a-floorplan-package.md#lights),
the tile shows which are on:

- **By night:** On a dark screen and on wall displays, a light that's on lights up
  its part of the picture, dimmed as far as the circuit is.
- **By day:** On a light screen, an amber dot marks each lamp that's on.
- **Lights that are off:** A small dim dot marks each lamp, so that you can see
  where to tap.
- **Silent lights:** A hollow ring marks each lamp of a light that isn't
  reporting, because a dim dot would look switched off.
- **The count:** The top of the tile says how many are on, such as "3 lights on,
  2 silent".

You can switch the lights from the tile too:

- **Opening a light:** Tap a lamp, or the light's row on a narrow tile. A panel
  opens with **On**, **Off** and, if the light dims, a **Brightness** slider. The
  tap itself never switches anything, because lamps can sit close together. The
  light you opened gets a ring around its lamps.
- **Waiting for the boat:** The panel says "Turning on…" until the light reports
  that it's on. If it doesn't, the panel says so and asks you to check the light.
  Helmcentral never sends the command again by itself.
- **Brightness:** The slider only works while the light is on.
- **Wall displays:** You can switch lights there as well. The panel closes after
  30 seconds untouched and when the page changes.
- **Lights it can't switch:** Your switching system has to let SignalK control
  the light. When it doesn't, the panel says "This light can't be switched from
  here." The same goes for a light that isn't reporting. A switch that belongs to
  an item in Equipment, such as a pump, can't be switched here either.

If a tank on the tile has a pump, tap the tank's reading to start or stop it. The
reading says "Pumping" while the pump runs. You can't run a pump from a wall
display. See [Tank pumps](tank-pumps.md).

The tile can also switch the security alarm, if you turn that option on.

See [Build a floorplan package](../how-to/build-a-floorplan-package.md) and [Put
readings on a floorplan](../how-to/put-readings-on-a-floorplan.md).

## Nearby map

The Nearby map is a map of the area around the vessel. It shows the points of
interest within a range you set: anchorages, marinas, fuel, dive sites and more.
You add it from the tile picker like an embed or a gauge. You can add more than
one to a page or to different pages, each with its own range and categories.

- **Switches:** Two switches control nearby AIS traffic and your own vessel's
  trail.
- **Footer:** It names the current data provider and how old its answer is. The
  age keeps counting visibly rather than going blank when a fetch fails.
- **Framing:** The map is framed with the vessel at the centre and the five
  nearest matches in view. The range sets how far Helmcentral searches, not how
  far the map shows, so a close-up is possible and places beyond the five
  nearest can fall off the map. After that, it stays still while the boat marker
  moves. It reframes with one instant jump when the boat nears the edge or when
  you resize the tile or change its layout or range. It also reframes when a
  different set of five matches comes into range.
- **Highlighted match:** In the map-and-list layout, one row at a time is
  highlighted. It moves to the next match every few seconds and goes back to the
  first once it reaches the end, and that match's marker gets a ring. The row's
  description shows too when it has one, though many points of interest,
  especially from OpenStreetMap, don't have any.
- **Arrow:** In the map-and-list layout, a curved arrow runs from the boat to
  the highlighted match, so you can see where it is without reading the list. It
  switches to the next match with the list. It's left out when the match is too
  close to the boat for an arc, and while the GNSS badge shows.
- **Vessels:** With **Show AIS traffic** on, the map-and-list layout adds a
  Vessels group to the list. It shows up to four AIS contacts within 5 km (or
  the tile's range, if that is smaller), alarmed first and then nearest. Each
  shows distance and bearing, and a vessel you have met shows "Seen 7x before,
  last 2d ago". The list then has a Places heading and a Vessels heading. On a
  short tile, the two groups sit side by side, and on a tall tile, Vessels goes
  below Places. It says why when it can't list vessels, for example, "AIS
  unavailable". If no vessel has reported for ten minutes, it says "AIS silent"
  and for how long, rather than "No vessels". See [Add a Nearby
  map](../how-to/add-a-nearby-map.md#vessels-in-the-list).
- **Summary cycle:** The Summary cycle is how long each match stays highlighted.
  A longer one, 15 to 20 seconds, gives you more time to read a description.
- **Route:** The route SignalK is navigating shows as a line, with the leg
  you're on drawn brighter.

See [Add a Nearby map](../how-to/add-a-nearby-map.md) for setup, and [POI
categories](../reference/poi-categories.md) for what each category matches and
how well your cruising ground is likely to be mapped.

## Beyond the grid

### Anchor watch and the rode planner

Its own page. See [Anchor watch](anchor-watch.md).

### Following the route

Helmcentral doesn't plan or activate routes. Plan them on your chartplotter, or
in a SignalK app such as Freeboard, and activate them there. The Route tile
shows the route SignalK is navigating, with the distance left to its end and the
arrival time at your speed over the ground. When the plotter only sends the
waypoint you're heading for, the tile shows that waypoint instead. See
[Tiles](../reference/tiles.md).

### Autopilot

The Autopilot tile covers engage and disengage, mode, heading nudges, tack and
gybe either way, and dodge. Helmcentral drives pilots only through the modern
autopilot interface. A pilot offering only the older legacy steering controls
won't respond, and Helmcentral won't quietly fall back to them.

- **What it reports:** The tile reports what the pilot last said about itself,
  never what your last press asked for.
- **Quiet steering data:** It greys itself out if steering data goes quiet.
- **Unavailable actions:** It disables, without hiding, any action the connected
  pilot isn't currently advertising.
- **Changing who is steering:** Anything that changes who is steering takes a
  press and hold.

### Windy

The **Windy** panel in the sidebar shows a Windy weather map centred on the
boat. The map comes from Windy, so it needs an internet connection and waits for
a GPS position before opening.

Here is what you can change on it:

- **Layer and units:** Pick the **Layer** (radar, wind, temp or pressure), the
  **Wind Unit** and the **Temp Unit**, and turn **Menu** and **Marker** on or
  off. Tap **Apply**.
- **Following the boat:** The map doesn't move as the boat does, because
  reloading it on every position update would interrupt you. Tap **Recenter** to
  bring it back to the boat.
- **A bigger view:** **Open in Windy** opens the same map on its own.

### Max wind gust

Over a window you pick per readout: 10m, 30m, 1h or 24h.
