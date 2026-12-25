# ADR 0317: A Floor Map Tile Shows Which Lights Are On

## Status

Superseded by
[ADR 0322](0322-a-floorplan-tile-shows-the-boat-and-switches-its-lights.md)
(2026-12-26), before it was built. The tile is now called Floorplan, carries
readings as well as lights, and switches the lights.

Proposed (2026-12-12). Builds on
[ADR 0031](0031-generic-embed-widget.md) (config on the layout item, the
`<kind>:<token>` id),
[ADR 0039](0039-bindable-gauge-widgets.md) (the server pushes bound paths on
`gauge-values`),
[ADR 0068](0068-stale-source-marking-on-tiles.md) and
[ADR 0083](0083-ages-ride-the-gauge-values-stream.md) (ages and the stale mark),
[ADR 0011](0011-mbtiles-satellite-chart-upload.md) (an uploaded file is its own
catalog),
[ADR 0156](0156-locations-draw-on-deck-plans.md) (points as fractions of the
picture) and
[ADR 0312](0312-the-czone-switches-tile-is-removed.md) (Helmcentral switches no
CZone circuit).

## Context

The boat's lights run on CZone. A bridge on the boat now publishes every CZone
circuit under SignalK's `electrical/switches`: `.state` reads 1 or 0, and a
dimmer adds `.dimmingLevel`, a ratio from 0 to 1. The main deck alone has ten
dimmable lighting circuits: the saloon's forward, aft, accent and floor lights,
the galley, the day head, the cockpit's overhead, accent and floor lights, and
the deck stairs.

The CZone display lists those circuits by name. A list answers "is the galley
on?" and fails the question asked from the cabin at midnight: what is still
lit? A plan of the deck answers that at a glance.

A Home Assistant floor-plan card shows the idea. It stacks a lights-off picture
of a home, an all-on picture and a mask per lamp, and each lamp's brightness
sets its mask's opacity. The pictures in the widely shared example came from an
image model, so the lit areas miss the rooms and the fixtures are invented.

The boat has something better: a 3D model drawn to the deck plan. A mock-up
rendered it straight down, cut at 1.25 m so the roof and flybridge drop away,
and produced pixel-aligned pictures: a day base, a night base, and one picture
per circuit holding only that circuit's light, at full brightness, on black.
Composited in a browser, the mock-up showed four things:

- **Adding light works at night.** Each circuit's picture, added over the night
  base at an opacity equal to its level, gives pools that overlap and brighten
  as real light does. CSS `mix-blend-mode: plus-lighter` does the adding.
- **Adding light fails by day.** Over a sunlit base, even 30% washes the deck
  out. By day, the lit circuits read better as small amber lamps at their
  fixtures.
- **The pictures are small.** The main deck's twelve WebP pictures, at
  2400 × 1245 px, total 652 KB.
- **The hard part is the rendering:** where the fixtures sit, how bright each
  circuit is, how much light escapes through the glazing. None of that belongs
  in Helmcentral.

ADR 0312 settles one question in advance. The map shows the lights and switches
none of them.

## Decision

### 1. A floor map is one uploaded package

The operator uploads a zip holding `floormap.json` and the pictures it names.
Helmcentral unpacks it into `<FLOOR_MAPS_DIR>/<id>/` (default
`data/floor-maps`), following the satellite charts of ADR 0011: the manifest is
the source of truth, and no catalog sits beside it to drift.

```json
{
  "name": "Main deck",
  "size": [2400, 1245],
  "night": "night.webp",
  "day": "day.webp",
  "layers": [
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

- **Pictures:** `night`, `day` and every layer's `image` are required. Each is
  PNG, JPEG or WebP, exactly `size` pixels, at most 4096 px on the long side.
- **Paths:** `path` names the switch node. The tile reads `<path>.state` and
  `<path>.dimmingLevel` for every layer, and `dimmable` says which of the two
  should arrive (§5).
- **Lamps:** fractions of the picture, x across and y down, as ADR 0156 §4
  stores pins. Each layer has at least one.
- **Limits:** at most 32 layers and 25 MiB, packed or unpacked.

The upload reads `floormap.json` first, then extracts only the entries it
names, into a temporary directory, and renames the directory into place once
every check passes:

- **Names:** an entry the manifest doesn't name, or a name holding `..`, a
  leading `/` or a link, is refused before anything is written.
- **Size:** the extractor counts the bytes it actually writes and stops at
  25 MiB. A zip's own declared sizes are never trusted.
- **Content:** a missing picture, a picture of the wrong size or a layer with
  no lamps fails the upload.

Any fault fails the whole upload, the temporary directory is removed, and the
message names the fault.

Every upload gets a new random id from the server, never one taken from the
manifest or the zip's name, and an id is never reused. A package therefore
never changes under its id. A fixed package is a new upload: the operator
points the tile at it in the tile's dialog, then deletes the old one.

Four routes serve the packages:

- `POST /api/floor-maps` takes the zip.
- `GET /api/floor-maps` lists id, name, size and layer count, read from each
  manifest.
- `GET /api/floor-maps/:id/:file` serves a picture. The server looks `:id` up
  among the loaded manifests and serves `:file` only if that manifest names it
  as `night`, `day` or a layer's `image`. It never joins URL parts onto the
  directory, so the route can reach nothing but pictures. Pictures are cached
  as immutable, which is safe because an id's files never change.
- `DELETE /api/floor-maps/:id` removes a package. It is refused while a tile
  names the map, and the refusal names the pages.

The backend holds the manifests in memory, read at start and on every upload or
delete, so nothing reads the disk on a stream tick. A delete and a page save
both take the dashboard pages lock first and the manifest store's lock second,
so a save cannot add a tile for a map that a delete is removing.

The pictures are not documents. The document store would read and index twelve
pictures of light on black and list them in Documents, where they help nobody.
Pictures that only work together are stored together.

### 2. The tile is `floor-map:<token>`

The tile follows ADR 0031: a multi-instance id, `floor-map:<token>`, and its
config on the layout item as `floorMap: {map_id}`. The backend rejects
`floorMap` on any other id. It rejects a save that sets a `map_id` to an id
with no package, but not a save that leaves an unknown `map_id` as it was: a
page restored before its package is uploaded again stays editable, and its
tile says "Floor map not found" until the package arrives. The tile's title is the manifest's `name`. One tile shows one deck, and
a page may hold several.

The tile's dialog picks a map from the list, uploads a new package or deletes
one no tile uses.

### 3. The server pushes the circuits

`gaugeBoundPaths` adds `<path>.state` and `<path>.dimmingLevel` for every layer of every floor-map tile on every page. Values and ages
ride the existing `gauge-values` event. No new stream or subscription is
needed. The walker's comment already warns that a kind left out stays blank
with nothing in any log, so the floor map registers there in the same change
that adds the tile.

### 4. How the tile draws

The tile keeps the picture's aspect ratio and stacks plain images in one box.
It uses no canvas and no WebGL.

- **Night theme:** the night base, then every layer with
  `mix-blend-mode: plus-lighter`. A layer's opacity is its level when `.state`
  is 1 and 0 when it is 0. A circuit that is not dimmable draws at 1 when on.
  Opacity eases over 500 ms, so a dimmer's ramp reads as one change.
- **Day theme:** the day base, with the layers hidden. Each circuit that is on
  shows amber dots at its lamps, held at a constant on-screen size as ADR 0156
  holds its labels.
- **Auto** follows whichever theme is showing.

A circuit is **on** when `.state` is 1 and, for a dimmer, its level is above 0.
The header, the footer, the lamps and the pools all use that one test, so a
dimmer reporting on at 0% counts as off everywhere. The header says
"3 of 10 on" or "All off", where 10 counts every layer with a reading. A
footer lists each lit circuit and
its level, such as "Galley Lights 60%". Each layer's lamps form one focusable
SVG group with an accessible name: "Galley Lights, on, 60%" or "Galley Lights,
off". Hover or tap shows the same words in a pin. A tap does nothing else.

`plus-lighter` is inside the Baseline 2024 target.

### 5. What it shows when it can't read

- **No reading:** a layer whose `.state` has never arrived, or whose own age is
  over 120 seconds, draws dark. Its lamps read "Galley Lights, no reading", and
  the header adds "2 with no reading". A circuit with no reading never draws as
  on, so a renamed circuit whose old path keeps its last values cannot stay lit
  on the map.
- **Map and circuit disagree:** a layer marked `dimmable` whose `.state` arrives
  but whose `.dimmingLevel` does not, or a layer not marked `dimmable` that
  reports a level, draws dark. Its lamps read "Galley Lights, map doesn't
  match circuit", and the header counts it apart from the missing readings. A
  wrong flag in the manifest shows as a fault, never as a wrong brightness.
- **Stale:** ADR 0068's rule, taken from the freshest circuit on the map, as the
  Solar tile takes it from its freshest controller. When every circuit is older
  than 120 seconds, the tile dims, its header shows the age, and it blanks as
  ADR 0068 says: no pools, no lamps, and `—` in place of the count and the
  levels. A dead bridge blanks the whole map; one quiet circuit draws dark on
  its own.
- **The bridge must re-send.** A light left on all evening changes nothing for
  hours. A bridge that publishes only on change would age past 120 seconds and
  blank the map while every reading is right. The bridge must re-send every
  value at least once a minute. Helmcentral does not relax the rule for this
  tile, because a quiet source looks the same idle as dead.
- **Package gone:** when a tile's map is missing from disk, the tile says
  "Floor map not found" and draws nothing else.

### 6. The map is read-only

No tap, key or long press switches a circuit, and no route writes to SignalK.
ADR 0312 stands until the boat can test switching, and a map that switches
would need its own ADR.

### 7. Helmcentral doesn't render

Helmcentral takes the package as given. For this boat, a script renders it from
the 3D model. Another boat could photograph its own, as long as every package
keeps three rules:

- **Aligned:** every picture is the same size and lines up pixel for pixel.
- **One circuit per layer:** a layer holds that circuit alone, at full
  brightness, on black. Scaling it by the level then approximates the circuit
  at that level.
- **Lamps at the fixtures:** the day theme and the hit targets rely on them.

## Rejected

- **An Embed tile pointing at the mock-up** (ADR 0031). It needs no Helmcentral
  code and suits a trial of the look. For the long run it fails three ways: the
  page opens its own SignalK socket from every browser and skips the ages and
  the stale mark, it follows the theme only through a URL parameter, and the
  sandboxed iframe sits outside the tile's chrome.
- **Pictures as documents.** See §1.
- **Glow drawn on an ADR 0156 deck plan.** Radial gradients at pins on the
  builder's drawing need no 3D model, so any boat could have one. A gradient
  ignores bulkheads, though: the galley's light would spread into the day head,
  and no lit surface shows. A boat without a rendered package may want this
  later, under its own ADR.
- **Compositing in a canvas or WebGL.** CSS adds the layers on the GPU with no
  per-frame code, and the lamps stay DOM elements with accessible names.
- **Generated pictures**, as in the Home Assistant example. They misplace rooms
  and invent fixtures.

## Out of scope

- Switching (ADR 0312).
- Colour circuits. The boat's lighting circuits are white dimmers. A tint layer
  can come later.
- Circuits other than lights. A layer can name any switch, but only light means
  anything drawn this way.
- Zoom and pan.
- Editing lamps or paths in Helmcentral. A fix goes into the manifest, and the
  operator uploads the package again.
- Mate reading the map.

## Consequences

- **Storage:** `data/floor-maps` sits inside the `backend-data` volume ADR 0011
  mounted, so packages survive a container rebuild.
- **The stream grows** by two values per circuit: twenty for the main deck.
- **The bridge changes first.** Until it re-sends once a minute, each circuit
  goes dark two minutes after it last changed, and the map blanks two minutes
  after the last switch.
- **Help pages:** `docs/features/dashboard.md` gains the tile, and a how-to
  describes the package. The CHANGELOG entry comes with the build.
- **The pictures stay out of the repo.** They show one boat, and Helmcentral
  serves whatever package the operator uploads.
