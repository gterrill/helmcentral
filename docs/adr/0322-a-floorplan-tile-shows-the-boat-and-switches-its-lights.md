# ADR 0322: A Floorplan Tile Shows the Boat and Switches Its Lights

## Status

Accepted (2026-12-26). Supersedes
[ADR 0317](0317-a-floor-map-tile-shows-which-lights-are-on.md), which was never
built: its package, its drawing and its missing-reading rules move here. Amends
[ADR 0312](0312-the-czone-switches-tile-is-removed.md) and
[ADR 0319](0319-a-tank-s-pump-runs-from-its-row-for-a-limited-time.md):
Helmcentral now also switches the lights a floorplan names. Builds on
[ADR 0031](0031-generic-embed-widget.md) (config on the layout item),
[ADR 0068](0068-stale-source-marking-on-tiles.md) and
[ADR 0083](0083-ages-ride-the-gauge-values-stream.md) (ages and stale readings),
[ADR 0156](0156-locations-draw-on-deck-plans.md) (points as fractions of the
picture), [ADR 0187](0187-equipment-items-own-their-signalk-source.md)
(readings follow an equipment item) and
[ADR 0321](0321-a-security-alarm-listens-to-the-camera-recorder.md) (the
security alarm and its PIN).

## Context

The operator liked two mock-ups of the boat with live labels. "From above" looks
down on the main deck at night, with engines, tanks and the anchor labelled where
they sit. "From the port quarter" labels a picture of the whole boat. Beside
each, a column holds readings that belong to no one place: house bank, DC load,
wind, pressure.

ADR 0317 had already designed a deck picture that shows which lights are on. Two
tiles drawing the same deck, one with lights and one with readings, would split
one question, "how is the boat?", across two pictures. The operator chose one
tile, named it Floorplan, and wants to switch the lights from it.

ADR 0317 ruled switching out until the boat could test it. Since then:

- **The bridge switches circuits.** It confirms each command against the switching
  display, sends nothing to a circuit already in the requested state, and refuses
  any circuit its owner hasn't allowed. ADR 0319's tank pumps run through it.
- **It re-sends every value every 30 seconds,** so a light left on all evening
  stays inside the 120-second limit. ADR 0317 was waiting on this.
- **The pictures exist.** The main deck and the flybridge are rendered by day, by
  night and once per lighting circuit.

## Decision

### 1. One tile, any picture

The tile is `floorplan:<token>`. Its config sits on the layout item and names one
uploaded plan. "From above" and "From the port quarter" are two plans, not two
features. A page can hold several tiles, and two tiles can share a plan.

The tile adds no alarm bar, boat name or clock. The dashboard has them already.

### 2. A plan is one uploaded package

A zip holds `floorplan.json` and the pictures it names:

```json
{
  "name": "Main deck",
  "size": [2485, 1245],
  "night": "night.webp",
  "day": "day.webp",
  "lights": [
    {
      "label": "Galley Lights",
      "image": "galley-lights.webp",
      "path": "electrical.switches.czone.galley-lights",
      "dimmable": true,
      "lamps": [[0.41, 0.82], [0.47, 0.82]]
    }
  ]
}
```

- **Pictures:** `night` and `day` are required. Every picture is PNG, JPEG or
  WebP, exactly `size` pixels, at most 4096 px on the long side.
- **Lights:** optional, at most 32. Each names its switch, a picture of that
  circuit's light alone at full brightness on black, and at least one lamp. No
  two lights share a path. A picture from the port quarter has none.
- **Honest pictures:** `night` and `day` show every light off and nobody aboard.
  A picture with the saloon lit says the saloon is lit.
- **Size:** 25 MiB, packed or unpacked.

Helmcentral reads the manifest first, extracts only the files it names into a
temporary directory, counts the bytes it writes, and renames the directory into
`FLOORPLANS_DIR` (default `data/floorplans`) once every check passes. A name
holding `..`, a leading `/`, a link, or a file the manifest doesn't name fails the
upload. The message names the fault.

Each upload gets a new random id, and a plan never changes under its id, so its
pictures can be cached for good. A corrected plan is a new upload that the
operator points the tile at. The readings live on the tile, so they stay put.

| Route | Does |
|---|---|
| `POST /api/floorplans` | takes a package |
| `GET /api/floorplans` | lists the plans |
| `GET /api/floorplans/:id/:file` | serves a picture the manifest names, and nothing else |
| `DELETE /api/floorplans/:id` | removes a plan; refused while a tile uses it, naming the pages |
| `GET /api/floorplans/:id/lights` | says which lights take commands (§5) |
| `PUT /api/floorplans/:id/lights/:index` | switches one light (§5) |

Uploading and deleting are admin only, because a plan decides which circuits the
tile can switch. A delete and a page save take the dashboard pages lock first and
the plan store's lock second, so a save can't add a tile for a plan that is being
deleted. An edit still accepts a plan that has gone missing if that page already
used it, so the page stays editable. A new page accepts one that any page uses,
because "Duplicate to" creates the copy as a new page. Equipment readings that the
profile no longer describes follow the same two rules. If the pages file couldn't
be read, a delete is refused: no pages would look like no tiles.

### 3. Readings, pinned or in the column

The tile holds an ordered list of at most 24 readings. Each is one of two sorts:

- **An equipment reading** names an item and one of its measures, as a gauge does.
  Its path, name, units and warning levels follow the item. The dialog offers only
  measures of the item's own source that its profile describes, and a tank's level.
  For any other measure
  nothing says what unit it is in or when it is too high.
- **A built-in reading** is one of: house bank, DC load, solar, true wind,
  pressure, depth, anchor. Each uses the value its own tile shows, with an age of
  its own (§7).

Each built-in shows one figure: charge for the house bank, true speed and
direction for the wind, and distance out of the alarm radius for the anchor, or
"Not anchored". Solar adds a line when chargers have gone silent, because Victron
can send a fresh total without them.

An equipment reading raises the alarm a gauge tile would raise for the same
measure. Otherwise the picture could show red while the alarm list stayed empty.
Tanks raise their own alarms already. Built-in readings have no warning colour yet,
because their levels have no common source.

A reading with a pin is drawn on the picture. A reading without one goes in the
column. That is the only difference between them.

A pin stores its point as `[x, y]` fractions of the picture, the height of its
label, and the side of the line the words sit on. The line is vertical, and the
label height may run from -0.15 to 1.15, so labels can stand clear above and
below the boat, as in "From above", or over the picture, as in "From the port
quarter". A label over the picture sits on a card-coloured plate: a shadow alone
can't keep white text legible on a day picture.

Labels above the picture share a row, and so do labels below it. Where they would
collide, the tile moves them apart sideways, each as little as it can, and its line
jogs just outside the picture's edge to reach it. Labels keep the order of their
pins, so lines never cross. The pin itself never moves.

A tank also draws its level bar and its warning mark. A reading at its warning or
alarm level turns amber or red and gains a warning icon, so colour is never the
only sign. An equipment reading is judged against the profile's thresholds, as its
alarm is, and the most severe one crossed wins. The bands a gauge draws from them
overlap, and stop at the end of the scale.

The operator places a pin by tapping the picture in the tile's dialog, then drags
the pin or its label. Dragging stays in the dialog, because a tile under 1080 px
draws no labels to drag, and the dialog already has a draft to cancel. Only the
selected reading's pin and label can be dragged: handles big enough for a thumb on
all 24 would cover a phone's picture and leave nowhere to scroll from. Dragging a
label sets its height, and dragging it across its line changes its side. It has no
sideways position to save, because the tile spreads labels itself.

### 4. How it draws

The pictures are stacked images in one box, with no canvas and no WebGL.

- **Night theme, or a page with the instrument skin:** the night picture, with
  each lit circuit's picture added by `mix-blend-mode: plus-lighter` at an opacity
  equal to its level. Pools of light overlap and brighten as real ones do.
- **Day theme:** the day picture, with amber dots at the lamps of each lit
  circuit. Added light washes out a sunlit deck.

A light is **on** when `.state` is 1 and, if it dims, its level is above 0. A
circuit that doesn't dim draws at full brightness.

A light that is off has a small dim dot at each lamp, day and night. Without one
there would be nothing to aim at.

A light's picture is mounted only at night and only while the light is on, so a
wall display isn't holding a full-size picture for every dark circuit. There is
no fade. Until one has loaded, and if it won't, that light's lamps get amber
dots; the tile asks for a failed picture again after a minute, so a lit circuit
never looks dark.

Lamps are amber dots, so reading pins are drawn in the text colour. Two kinds of
amber dot on one picture couldn't be told apart.

The tile measures itself, not the window:

| Tile width | Layout |
|---|---|
| 1340 px and over | column beside the picture |
| 1080 to 1339 px | column below the picture |
| under 1080 px | picture with dots, then every reading in one list |

A layout also needs 130 px for each label in its fuller row, and gives way to the
next one down without it. A tile whose body is under 300 px tall, or 420 px with the
column below, gets the list too, because the list scrolls. The rule counts labels rather than measuring them, so a
value gaining a digit can't change the layout. In the list, the picture takes at
most half of a tile of fixed height. Otherwise it would push a reading in alarm out
of sight.

The list also holds the lights, so a phone needs no accurate tap on a small lamp.
The tile doesn't suit a 1920 × 360 strip.

### 5. Switching a light

Tapping a lamp opens a panel with the light's name, On and Off, and a level slider
if it dims. The first tap switches nothing. Lamps on different circuits sit
centimetres apart on the plan, and a thumb covers several.

The picture is one surface: a tap goes to the nearest lamp within 22 px, a tap on
a label goes nowhere, and a press that moves more than 10 px is a scroll. Separate
buttons that size would overlap. Each light also has one real button, in the list,
for the keyboard and a screen reader. The open light's lamps wear a ring. While
the page is being edited nothing can be tapped.

On a wall display the panel closes after 30 seconds untouched and when the page
turns, so the next person doesn't find a slider under their hand.

- **The browser names a light, never a path.** It sends the plan, the light's index
  and `{"on": true}` or `{"level": 0.6}`. The server finds the path in the
  manifest.
- **The server refuses** a circuit that any equipment item holds as a source, so a
  plan can't get round the rules that guard a pump or the hot water heater. The
  refusal needs the item to exist: see "What it can't do". It also refuses one whose metadata doesn't say it takes commands, and one
  with no fresh reading. If it can't read the equipment items, it switches
  nothing, on or off.
- **A level runs from 1% to 100%,** and only while the circuit is on. At level 0 the
  bridge reads the light as on and On then does nothing, and a level sent to a
  circuit that is off might light it. A light dimmed to 0 somewhere else is drawn
  as off but still takes a level, the only way to bring it up.
- **The login comes before the checks,** because it can take seconds. One forced by a
  401 has them made again before the command is resent.
- **One press sends one request,** through ADR 0319's `putSwitchOnce`. Nothing is
  retried: on some circuits a second press undoes the first. The slider sends when
  it is let go. On and Off are sent even when the reading already agrees, because
  the reading can lag and the bridge sends nothing to a circuit that is there.
- **A circuit takes one command at a time,** from any screen and through any plan
  that names it.
- **A command finishes though the browser leaves.** The server follows it for up to
  25 seconds and keeps the circuit claimed until it has an answer.
- **The picture waits for the boat.** The panel says "Turning on" until the reading
  changes, or for 5 seconds after the command is accepted. The light is never drawn on because somebody pressed On.
- **A failure stays in the panel,** in words: "Galley Lights didn't confirm. Check
  the light." Every failure where the command may have gone reads that way: a
  5xx, even the bridge's own 503, a dropped connection, a request still pending
  when the wait ends. There is no alarm and no time limit. A light left on is not
  a pump left on.

Any session with write access can switch a light, and so can a wall display. A
wall display can't run a pump because a pump can do harm unattended; a light
can't. Mate switches nothing, as before.

A circuit that takes no commands shows its state, and its panel says "This light
can't be switched from here." The live stream carries no metadata, so the server
reads `supportsPut` from SignalK when a light's panel opens, answering for the
whole plan, and again on each press. If it can't, the panel says so and offers no
switch. On this boat that covers the cockpit accent and floor lights, which the
bridge can read but not press.

### 6. What else the tile controls

Every control reuses one that exists. The tile adds no second way to run anything.

- **A waste tank with a pump:** tapping its reading opens the pump panel of ADR
  0319, with its time limit, its alarms and its refusal on wall displays.
- **The security alarm:** an option puts Off, Aboard and Away at the top of the
  column, to the left of the readings when they sit below, and above the picture
  in the list, where it can be reached without scrolling. It is the Security Alarm
  tile's own switch, PIN included. In the list the picture then gives up half its
  room, so a reading in alarm stays in sight.

There is no general switch. A circuit is a light a plan names, or it belongs to
equipment with rules of its own.

### 7. What it shows when it can't read

- **A reading over 120 seconds old** shows `—` and how long it has been silent. It
  never keeps its last value. Each reading is judged alone: a dead tank sender
  says nothing about the wind.
- **A light with no fresh reading** draws dark. Its lamps show a hollow ring, not
  the dim dot, which means off. Its panel says "No reading" and offers
  no switch.
- **A light that contradicts its manifest,** by reporting a level when it isn't
  marked `dimmable` or the reverse, is treated the same way, and its panel says
  "The plan doesn't match this circuit."
- **The header counts the lights:** "3 lights on", "All lights off", or "3
  lights on, 2 silent". A mismatched light counts as silent. "All lights off"
  needs every light known.
- **Every light silent:** the header says "Lights not reporting". The readings
  carry on.
- **Equipment deleted:** the reading says so, and doesn't fall back to a path.
- **Plan missing from disk:** the tile says "Floorplan not found" and lists its
  readings without a picture. The page can still be saved.

Light and equipment paths register in `gaugeBoundPaths`, so values and ages ride
the `gauge-values` event.

Built-in readings need new work on the server, because the feeds behind them can't
keep the 120-second rule:

- **House bank and DC load:** the feed's age is the newest timestamp anywhere under
  `electrical`. The lighting bridge writes there every 30 seconds, so a dead
  battery monitor would look live for as long as the bridge runs.
- **True wind:** the value lasts five minutes, and live apparent wind keeps the
  feed's age fresh.
- **Pressure:** the browser polls for it every minute, the answer has no age, and
  the value lasts five minutes.

The server therefore sends each built-in reading a floorplan uses with the age of
the very paths its value came from. It measures that age on its own clock, not
against GPS time, which stops when the GPS does. While the GPS position is
distrusted, the anchor shows no distance.

## What it can't do

- **Know a bulb works.** It shows the circuit, not the lamp.
- **Tell a light from any other circuit.** A plan could name a pump or a relay as a
  light. The server refuses it only if an equipment item holds that switch. With no
  item, On would start a pump that has no time limit and no alarm. Two other things
  stand in the way: admin-only uploads, which mean nothing while login is off, and
  the bridge's own allowed list, which has to include the tank pumps.
- **Mark what the picture can't show.** From the port quarter, a tank in the far
  hull gets a pin on the hull side, not on the tank.

## Order of work

1. **Readings.** Upload, both themes, the column, the three layouts, missing
   readings and the built-in readings' own ages, in two pull requests: server, then
   tile. The dialog places a pin by tap.
2. **Editing and security.** Dragging pins and labels, then the security switch, in
   two pull requests.
3. **Lights, shown.** Pools, lamps and the header's count.
4. **Lights, switched.** The panel, the route and the pump panel on a tank.

The fourth may be released before it is tested, while the bridge's allowed list
blocks every light. Adding a light to that list is what waits for the test: every
switchable light goes on, off and, if it dims, to a set level, with the operator
at the switching display. ADR 0319 set that rule after a pump that started would
not stop. Before the test, every switch on the allowed list that isn't a light
must belong to an equipment item, and the bridge must be the version that judges
commands from the display's current session and refuses a level for a light that
is off.

## To test at the boat

- **Setting a level on a light that is off.** We don't know whether it comes on.
  Until we do, the slider is disabled while the light is off.
- **Blending on a wall display.** Ten blended layers may be too much for its
  browser.

## Rejected

- **A page type of its own.** A tile already gets a page, a skin and a wall
  display.
- **Two tiles, one for lights and one for readings.** Same deck, twice.
- **Tap to toggle.** Quicker, and wrong each time a thumb lands on the next lamp.
- **An equipment item per light.** Ten entries in Inventory with no service
  history, made only to hold a path the plan already holds.
- **Readings stored in the package.** Moving a label would mean building and
  uploading a zip.
- **Raw SignalK paths as readings.** They would bring back the names and warning
  levels that equipment items replaced.

## Out of scope

- Zoom and pan, blinds, colour lighting, scenes and schedules.
- Turning several lights on or off at once.
- Building pictures. Helmcentral takes the package as given; for this boat, a
  script renders it from the 3D model.
- Mate reading the plan.

## Consequences

- **The pictures need work first.** The rendered decks need a `floorplan.json` and
  lamp positions. The port quarter picture has lit rooms and people in it, and
  needs a day and a night version with neither.
- **The pictures stay out of the repo.** They show one boat, and Helmcentral ships
  none.
- **Plans survive an upgrade,** because `data/floorplans` sits in the volume that
  holds the rest of the data.
- **Help pages:** the dashboard page gains the tile, and two how-tos cover building
  a plan and placing readings. They come with the code, as does the CHANGELOG
  entry.
