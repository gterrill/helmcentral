# Tiles

This page gives the field-level detail for what lands on a dashboard page. It
covers the built-in catalogue, the exact fields on the tiles that are dense
enough to need them, and the rules every tile follows for staleness and alert
colour. See [The dashboard](../features/dashboard.md) for what each of these is
for and how you put one on a page.

## Built-in tiles

There are twenty: Vessel, Wind, Depth & Tide, Position, Today & Now,
Anchor Watch, Tanks, Route, Nearby Vessels, Battery & Power,
Solar, Alternator, Generator, Hot Water, Security Alarm, Autopilot, Clock, Current
Conditions, Forecast Conditions and Current. Each one can appear once per page.

**Add Tile** groups all of these, plus the configurable types below, by what
they are for: Navigation, Weather, Situational, Power, Engine, Systems, At a
glance, and Custom.

Clock, Current Conditions and Forecast Conditions were sized for a wall
display's fold first, and the narrowest of those is a flybridge instrument
strip. Nothing stops you placing them on an ordinary page too.

- **Route**: the route SignalK is navigating, with the distance left to its end
  and the time to get there at your speed over the ground. When the plotter
  sends only the waypoint you're heading for, the tile shows that waypoint, or
  "Next waypoint" until the place has a name. It reads `--` when nothing is set.
  It reads `--` with "Route unavailable" when the route can't be read. Tapping
  it does nothing, so you start and stop routes on your plotter.
- **Current**: the water current against the bow: its speed, the angle it
  comes from (S35 is 35 degrees off the starboard bow), and whether it's
  helping or hindering your progress along the course. It reads only while
  motoring or sailing. It sits in Navigation in **Add Tile**, and it isn't on
  any page until you add it. See [Current](../features/dashboard.md#current).
- **Today & Now**: the weather now, today's high and low, the wind and the
  sea temperature from the forecast. Along the bottom, the barometer row shows
  your own barometer in millibars, how far it has moved, and a small chart of
  the last three hours. The change is labelled with the time it covers, such as
  40m, until a full 3h of readings are in. A change under 1 mb reads as steady.
  A gap in the readings shows as a gap in the chart. The row reads `—` with no
  chart when the boat has no barometer or it has stopped reporting, and the
  change reads `—` until about half an hour of readings are in. If Helmcentral
  can't load the reading, the row says "Barometer unavailable" where the chart
  would be, so you can tell a broken feed from a boat without a barometer. See
  [Sensor needs](sensor-needs.md#level-3-wind-a-speed-log-and-a-barometer).
- **Clock**: the time, date, sunrise, sunset, moon phase, where the boat is
  and when it gets where it's going.
- **Current Conditions**: depth, true wind speed with a small arrow for its
  direction, and outside temperature. Each is read against today's forecast
  range, and there's a look at rain in the next hour underneath.
- **Forecast Conditions**: the next five days' condition, high and low, above
  a wind-and-wave chart for the same five days, each day lined up under its
  own card.

Current Conditions' rain strip shows the next sixty minutes as a row of
bars, tallest where the rain is heaviest. A line says how heavy the rain will
be and whether it starts now, in so many minutes, or later in the day. A small
chance with no rain actually forecast reads as a chance, not as rain on the
way.

How fine that timing gets depends on your weather provider:

- **Apple WeatherKit:** It tracks rain minute by minute where it has coverage.
- **Open-Meteo:** The free default only has true fifteen-minute rain over
  North America and Central Europe. Everywhere else the strip is drawn from
  its hourly forecast, and it's labelled "hourly forecast" so you know.
- **No data for the next hour:** If your provider has nothing to say about the
  next hour at your position, the tile drops the strip. It falls back to the
  hourly and daily outlook rather than guessing.

The clock's arrival time follows whatever you're steering to:

- **A route active in SignalK:** It's the arrival at the route's last
  waypoint, at your speed over the ground, and it's blank while you're stopped.
- **Only a destination on the chartplotter:** It's the arrival at that point,
  named after the nearest place once one is found.
- **A TimeZero route:** The boat's instruments only pass on the waypoint
  you're heading for. So the time shown is the arrival at that waypoint, not
  the end of the passage.

An arrival that falls on another day carries the day, as in "Thu 9.40 AM".

## Tiles you configure yourself

Seven tile types take settings of your own and can appear on a page more than
once, unlike the built-ins above:

| Tile | What it's for |
| --- | --- |
| Gauge | Any single value the boat's instrument network publishes, as a number, radial dial, bar, lamp or trend. Coloured bands double as alarm rules. |
| Gauge group | Several gauges clustered under one title: the readings of one piece of equipment, or any paths you pick. A group for equipment follows the item you choose and takes its bands from the item's profile. See [Duplicate a gauge group](../how-to/duplicate-a-gauge-group.md). |
| Engine cluster | One engine's tachometer, readout cards, fuel arcs and electrical footer, mirrored for starboard (see [Engine Cluster](../features/engine-cluster.md)). You choose the engine from your equipment, and the footer's battery, alternator and exhaust the same way. It reads the engine's source and the bands on the engine's profile live. If the engine is not chosen, not mapped to a source or not reporting, the tile says `Pick equipment`, `Not mapped` or `Not reporting` and links to the item. Fills the tile you give it, up to twice its usual size, and needs at least five of the board's twelve columns. When the engine is switched off the tile reads `OFF` instead of going stale. See [Staleness](#staleness). |
| Indicators | A row of status lamps, either pinned as the vessel-wide ribbon or placed on one page. A lamp reads a path, or a reading of an engine, generator, charger, inverter or alternator you choose. See [Pin an indicator ribbon](../how-to/pin-an-indicator-ribbon.md). |
| Embed | Any URL in the grid: a Grafana panel, a camera feed, a windrose. **Frameless** drops the title bar and padding so the embedded page fills the tile. Layout mode still draws the frame, so you can always reconfigure an embed. On a wall display an embed loads when its page comes up and unloads when the page leaves. A camera that serves one viewer at a time is free between laps. Your browser loads the page straight from its device, so a boat address only works aboard. See [Reach embed tiles away from the boat](../how-to/reach-embed-tiles-away-from-the-boat.md). |
| Nearby map | Points of interest around the vessel. With **Show AIS traffic** on and the map-and-list layout, a Vessels group lists up to four AIS contacts within 5 km. A silent AIS receiver with SignalK still up reads as no vessels. See [Add a Nearby map](../how-to/add-a-nearby-map.md) and [POI categories](poi-categories.md). |
| Floorplan | Your own pictures of the boat, up to six levels, with readings on them. See [Floorplan fields](#floorplan-fields). |

## Floorplan fields

With one level, the tile's title is the floorplan's name. With several, it's
"Floorplan" on the overview and the level's name when one is open. See [Put
readings on a floorplan](../how-to/put-readings-on-a-floorplan.md) to set one up.

| Setting | What it takes |
| --- | --- |
| Levels | Up to 6 floorplans, from the top of the boat down, each once. |
| Readings on a level | Up to 24 pinned to each level's picture. |
| Readings in the column | Up to 24 that aren't pinned to a picture. |
| Show the security alarm switch | On or off. |

| Reading | What it shows |
| --- | --- |
| House bank charge | State of charge, as the one large figure. |
| DC load | Watts. |
| Solar | Total watts, with "1 solar charger silent" in amber under it when a charger has stopped reporting. |
| True wind | Speed in knots and direction in degrees true. |
| Pressure | Millibars. |
| Depth | Metres or feet, following your units. |
| Anchor | Your distance from the anchor against the alarm radius, such as "12 of 40 m", or "Not anchored". |
| Equipment reading | One measure from the item's profile, or its tank level. A tank also gets a thin level bar with a mark at its warning level. |

The lights come from the floorplan, so there's nothing to set up on the tile.

| Light | On the picture | In the list |
| --- | --- | --- |
| On, night picture | Its own picture adds light, as bright as the circuit is dimmed. | "60%", or "On" if it doesn't dim |
| On, day picture | An amber dot at each lamp. | The same |
| Off | A small dim dot at each lamp. | "Off" |
| Not reporting | A hollow ring at each lamp. | `—` and why, such as "No reading for 3m" |
| Doesn't match the plan | A hollow ring at each lamp. | `—` and "The plan doesn't match this circuit" |

- **Header:** The top of the tile counts them: "3 lights on", "All lights off"
  or "3 lights on, 2 silent". A light that doesn't match the plan counts as
  silent. When every light is silent it says "Lights not reporting".
- **Where the list is:** A narrow tile lists the lights by name under the
  readings. A wider tile draws them on the picture only, though a screen reader
  still gets the list.
- **Switching:** Tap a lamp, or a light's row in the list, to open its panel. The
  tap opens the lamp nearest to your finger.
- **Tank pumps:** A tank that has a pump opens the pump's controls when you tap
  its reading. Its reading says "Pumping" while the pump
  runs, or "Still on" in red when the pump hasn't stopped as it should. A wall
  display shows those words but doesn't open the controls.
- **A light picture that won't load:** Its lamps get amber dots, and the tile
  asks for the picture again after a minute.
- **Layout:** A tile 1340 pixels wide or more puts the unpinned readings in a
  column on the left. From 1080 pixels they sit in a row below. A narrower tile
  shows the picture with dots and lists every reading under it, pinned ones
  first. A tile that is short, or has too many labels above or below the
  picture, drops to a simpler layout.
- **Layout with several levels:** The level names take up 260 pixels. An open
  level needs a tile 1340 pixels wide for its labels, and 1600 pixels for the
  column beside the picture. Each level name needs about 110 pixels of height.
  Readings below the picture need about 100 more, or 160 with the security alarm
  switch. A phone, a tablet or a short tile gets a list. See [several
  levels](../features/dashboard.md#several-levels).
- **Security alarm switch:** If you turn on **Show the security alarm switch**,
  the tile gets the Security Alarm tile's own **Off**, **Aboard** and **Away**,
  and asks for the PIN in the same way. It sits at the top of the column, to the
  left of a row of readings, or above the picture on a narrower tile.
- **Crowded labels:** Labels above or below the picture move apart sideways so
  they don't cover each other. The pin stays where you put it.
- **Old readings:** A reading more than two minutes old shows `—` and "No
  reading for 4m". One that has never arrived shows "No reading", and one that
  arrives with no time shows "No reading time". The tile doesn't dim.
- **Engine off:** A reading from a switched-off engine says "Off".
- **Deleted equipment:** The reading says "Equipment removed".
- **Warning colours:** Equipment readings and tank levels turn amber or red with
  a warning triangle. The boat-wide readings don't, apart from the solar note.

| In the panel | What it does |
| --- | --- |
| On, Off | Sends one command. The panel says "Turning on…" or "Turning off…" until the light reports the change. |
| Brightness | From 1% to 100%, for a light that dims. It's sent when you let go. While the light is off it says "Turn the light on first." |

| The panel says | What it means |
| --- | --- |
| "This light can't be switched from here." | Your switching system doesn't let SignalK control this light. |
| "Galley Lights didn't confirm. Check the light." | The command may have been sent, but the light didn't report the change. |
| "On, but dimmed to 0%." | The light is on with no brightness, so the picture shows it as off. Move the slider to bring it up. |
| "Galley Lights belongs to Galley pump in Equipment, so it can't be switched here." | An item in Equipment has this switch. |
| "This floorplan has changed. Reload the page." | The plan was replaced or deleted. |
| "View only: this sign-in can't switch the light." | Sign in as someone who can make changes. |

## Wind fields

Two toggles sit in the Wind tile's header, each remembered on this device:

- **Apparent / True**: apparent wind is what you feel at the helm, the
  true wind combined with the boat's own motion through it. True wind is
  what's actually blowing over the water, independent of your speed and
  heading. That is the number for planning a passage or checking the
  instruments against a forecast. Switching also swaps the MAX GUST cards
  to that reading's own gust history, not a converted copy of the other
  one.
- **Course Up / North Up**: Course Up keeps the bow at the top of the
  compass ring and turns the ring as you turn. It's the everyday view for
  steering by. North Up holds true north at the top instead. It swings a
  small bow marker around the ring to show your heading, which helps when
  you're relating the wind to a chart or a compass bearing. North Up's bow
  marker, and the wind arrow in Apparent mode, both need a heading to
  place. Without one they drop from the ring rather than guess. The centre
  speed and angle keep reading.

Not every boat has a true-wind source. It needs boat speed and
heading feeding the wind instrument, not just wind alone. Where it is
missing or has gone quiet, True mode reads `—` rather than falling back to
the apparent figures.

The two MAX GUST cards each show the strongest gust over a window (10M,
30M, 1HR or 24HR), named in the small boxed tag beside the label. Tap
anywhere on the card to step to the next window. Each card keeps its own
window, remembered on this device, so you can watch the last ten minutes
against the whole day.

## Battery & Power fields

There are four cards, plus a Shore line that appears once the shore charger
reports anything:

- **State**: the big number, state of charge, with a bar underneath and a
  line reading "To full", "To 20%" or "To empty". Which one you see depends on
  whether the bank is charging, discharging above a threshold, or discharging
  with none set.
- **Net**, **Solar**, and the rate shown beside State: energy moving into or
  out of the bank.
- **Loads**: what the bank is feeding, shown as plain text since it is not a
  state of the bank itself.
- **Shore**: the charger's mode and AC input current. Absent, not blank,
  while nothing is plugged in. A charger error always shows, in red, even
  before anything else about the charger has reported. It reads the shore
  charger you picked under Settings, SignalK, Roles. If the boat has no shore
  charger, answer **This boat has none** there. The line stays absent either
  way.

The footer's left side shows the voltage of the **Voltage readout battery** you
picked under Settings, SignalK, Roles, with the name you gave that battery,
followed by the charge rate. Each Roles list offers your items first. After
those comes a **From the boat** group of batteries the boat reports that no
item owns, with a live reading. Choosing one makes the item and picks it.
With no readout battery picked, or one that isn't reporting, the voltage is
left out rather than replaced by another battery's.

With no house bank chosen, the State card is replaced by a message, "No house
bank chosen. Choose one under Settings, SignalK, Roles", with the last part a
link to the house bank list there. The house bank, unlike the other roles, has
no **This boat has none** answer. The Net card goes and Solar takes the whole
row. Solar, Loads and the Shore line read as usual. The footer still shows the
voltage of the Voltage readout battery, but not the charge rate. A bank that is
chosen but not reporting keeps the full layout and shows a dash for its
figures.

If the item chosen as the house bank has lost its SignalK source, or has been
deleted, the same card says "The house bank's item has no SignalK source.
Choose it again under Settings, SignalK, Roles", and the House bank setup step
says the same. Roles shows the choice as "Item no longer assigned".

The state-of-charge number and bar only turn amber or red once you've set a
matching alarm rule. See [Set battery state-of-charge
bands](../how-to/set-battery-state-of-charge-bands.md).

### The Dawn figure

The footer's right side projects state of charge at sunrise: `Dawn 6:08 ·
51% · 4 nights`. Here `6:08` is tomorrow's sunrise and `51%` is the projected
state of charge then. `4 nights` means enough history exists to base the
figure on the boat's own recent overnight draw, rather than tonight's rate
alone.

Helmcentral takes the median discharge rate from the most recent *clean*
nights it can find, up to seven, searching back as far as thirty. It applies
that rate to tonight, after first running the current rate forward to sunset.

A clean night meets all of these:

- **Sunset to sunrise:** It runs the whole way from sunset to sunrise.
- **No shore power and no charging:** Shore power is checked against the shore
  charger you picked under Settings, SignalK, Roles. Charging is checked against
  the inverter you picked there, so a night with the generator feeding the
  inverter at any point from sunset to sunrise is skipped. A night isn't
  screened for one you left as Not set, and charging isn't screened when the
  inverter has no history. A night the inverter logged nothing for is skipped,
  because nothing shows it didn't charge.
- **Enough samples:** There are enough samples to trust the slope.
- **No rise:** The bank didn't somehow rise.

A night that fails any test is skipped rather than averaged in. Hovering the
figure shows how many nights were skipped and why, and "charging not checked"
when no inverter history was available to screen with.

Short of two clean nights, the same spot reads `Dawn 6:08 · 61% · at current
rate` instead, holding whatever rate the bank is charging or discharging
right now all the way to sunrise. Read literally, this can project as high
as 100% in the early afternoon while the panels are charging. Once the sun
sets, the current rate *is* the night's rate and the figure is accurate. The
switch from "at current rate" to a night count happens on its own once two
clean nights exist.

While on shore power tonight, the line reads `Dawn 6:08 · on shore power`
instead of a percentage, since the bank is being held rather than run down.
Without a position there is no sunrise to project, so the segment drops out.
With a stale feed, or the live-rate fallback switched off and too little
history, it reads a dash. It also reads a dash with no charge rate, which needs
the bank current and the house bank's capacity in amp-hours. If your battery
monitor doesn't report a capacity, enter it on the house bank's equipment
record. The projected percentage takes the alarm band colours the same as the
live figure does.

## Generator fields

The Generator tile reads the generator you picked under Settings, SignalK,
Roles. It shows the state and runtime, with Start and Stop buttons. The GX
generator service owns the relay that starts the generator, so Start and Stop ask the GX and Helmcentral never switches the relay itself. The power
comes from the AC meter on the generator item. A generator item with no AC meter
shows "<name> has no AC meter" in place of the power. The Roles list offers your generator items, then a **From the
boat** group of generators the boat reports that no item owns. Choosing one makes
the item and picks it.

With no generator chosen, the tile says "The generator is not set up" and links
to the Roles list, and it offers no Start or Stop. If the boat has no
generator, choose **This boat has none** there. The tile then reads "This boat
has no generator." with no link, and the Setup list counts the question as
answered.

## Hot Water fields

The Hot Water tile shows the heater as On or Off with the reason under it, and
has **1 h**, **2 h**, **Off** and **Auto** buttons. Until the heater is set up,
the tile says "Not set up" and has a **Set up** button that opens the heater's
setup. The wall display has no button, so its tile says where the setting is.
Its **Log** button lists the recent changes. The
[Hot water](../features/hot-water.md) page has the rules.

## Security Alarm fields

The Security Alarm tile is where you turn the security alarm on and off. It has
**Off**, **Aboard** and **Away** buttons, with a sentence under them saying
which cameras are watching, such as "Every camera is watching." or "Away starts
in 42 seconds."

- **Turning it on:** Aboard and Away need no PIN.
- **Turning it down:** Off, or Aboard while it's on Away, asks for the security
  PIN. The PIN prompt has a keypad, so this works on a wall display too.
- **Warnings:** An amber line appears when something would stop an alert
  reaching your phone. "The camera recorder is not answering." is one, and
  "ntfy is off, so no alert reaches a phone." is another.
- **No answer:** If the boat doesn't answer within 15 seconds, the tile says
  "The boat didn't answer in time. Check the mode before you try again."
- **View only:** A sign-in that can't change things sees the buttons greyed out
  and "View only: this sign-in can't switch the alarm."
- **Not set up:** Until the alarm is set up, the tile says "The security alarm
  isn't set up." with a button that opens **Settings → Security alarm**. The
  wall display has no button.

The tile shows the mode only. Security alarms themselves appear in the alarm
banner and on the Alarms page, where you acknowledge them. The
[Security alarm](../features/security-alarm.md) page has the rest.

## Wall display fields

| Field | What it is for |
| --- | --- |
| Name | What you call the screen. "Flybridge", "Saloon TV". |
| Address | The last part of the screen's web address, so `flybridge` gives `/display/flybridge`. |
| Canvas | The width and height pages are laid out against. Start from the size the screen's own browser reports, which is not always the panel's actual size. |
| Magnification | How much larger to draw everything: more for a television read across a room, less for a strip read at arm's length. Canvas times magnification has to fit what the screen's browser reports, or the right and bottom are cut off. Takes two decimals. |
| Measured on this screen | Read-only. The size the screen's browser last reported when the display's address was open on it, with a warning and a **Fit to screen** button when the canvas is too big. |
| Upside down | For a panel mounted inverted. |
| OLED panel | Shifts the image a few pixels on a slow cycle, so a board left up all season does not burn in. |
| Keep awake | Asks the screen not to sleep. Cannot override the set's own power-saving menu. |

Each page assigned to a display carries its own dwell, 5 to 3600 seconds,
and a condition: **Always**, or a vessel state such as **While anchored**. A
page whose condition stops being true finishes the slot it's already showing
before dropping out, rather than cutting off mid-dwell. A rotation with
nothing currently eligible checks again every 15 seconds rather than sitting
blank.

See [Set up a wall display](../how-to/set-up-a-wall-display.md) for the
device check and setup steps.

## Staleness

A source's last reading stays on screen after the source itself stops
sending. Past two minutes of silence, a tile dims, its header gains a
`STALE` marker with the age, and its readings go to `—`. Blanking the
number is deliberate: a stale reading shown as current is worse than none.

- Solar tracks this per controller as well as for the array as a whole. One
  MPPT dropping off hatches only its slice of the bar, names it under the bar,
  and shows `—` on its row when you tap the bar.
- A gauge group or engine cluster badges the one reading that stopped and
  keeps reporting the rest. The tile as a whole only goes stale once every
  reading on it has.
- An indicator cell drops to the dashed no-data look rather than staying lit
  on an old value.
- An engine cluster for an engine that has been switched off reads `OFF`
  in place of `STALE`, in plain grey with no amber edge, and its readings go
  to `--`. Switching the key off powers the engine's own electronics down, so
  its readings simply stop. Hover over the marker for the time it went quiet.
  Helmcentral takes an engine as off once it has sent nothing for more than
  two minutes while the rest of its network is still reporting. Any gauge,
  gauge group or lamp bound to that engine's readings shows `--` with no
  `STALE` marker too, so the tiles on a page agree. If the whole network
  feeding the engine goes quiet, the tile stays amber `STALE`, because that's
  a failed link rather than an engine switched off. There are two cases it
  can't tell apart from a switch-off, and both read `OFF`. One is an engine's
  electronics dropping out while the engine runs, on a network that's
  otherwise healthy. The other is an engine wired to a network of its own that
  fails while the engine runs.
- A lamp goes dark with the same age marker rather than staying lit on an
  old value.
- A number worked out from more than one reading, fuel economy for example,
  goes stale with whichever input stopped first.

Ages are measured against the vessel clock at the moment the reading was
taken, so a tablet with a wrong clock, or one waking from sleep, will not
invent staleness. A tile reading `—` with no `STALE` marker means
something else: that reading is not being published at all, which is worth
checking on the source before assuming a dead link.

## Tile state colours

A tile's edge, and a dot beside its title, take the colour of the worst
alert level any of its readings currently sits in: sky for alert, amber for
warn, red for alarm, a deeper red wash for emergency. A tile with every
reading in its normal band draws no attention at all. Neither does a reading
with no warn or alarm threshold set for it. A stale tile shows its amber
staleness treatment instead, whatever band its last reading was in. That's
because a value the tile can no longer vouch for shouldn't also claim a state.
