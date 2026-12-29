# Build a floorplan package

The [Floorplan tile](../features/dashboard.md#floorplan) draws a picture of your
boat with readings on it. You give it the picture as a package, which is a zip
file holding two pictures and a short text file that describes them. It can
also hold a picture for each [light](#lights).

## Make the pictures

You need two pictures of the same view, one for night and one for day.

- **What to draw:** A plan or a cutaway of the boat, with every light off and
  nobody aboard.
- **Night and day:** The tile shows the night picture on a dark screen and the
  day picture on a light one. Draw both from exactly the same view, because a
  pin sits at the same spot on each.
- **Format:** PNG, JPEG or WebP.
- **Size:** Both pictures have to be the same number of pixels, with neither
  side over 4096.
- **Colour:** Save them in sRGB. Otherwise the colours on the overview of
  [several levels](../features/dashboard.md#several-levels) differ a little from
  the open level's.
- **Background:** It can be solid or transparent. With a transparent one, the
  levels on the overview read as one boat. With a solid one, each looks like a
  card. JPEG can't be transparent.

## Write floorplan.json

Put this in a file called `floorplan.json`, next to the two pictures:

```json
{
  "name": "Main deck",
  "size": [2400, 1200],
  "night": "night.webp",
  "day": "day.webp"
}
```

| Field | What goes in it |
| --- | --- |
| `name` | The plan's name, up to 48 characters. It's the title on the tile. |
| `size` | The width and height of the pictures in pixels. |
| `night` | The file name of the night picture. |
| `day` | The file name of the day picture. |
| `span` | Where the picture sits along the boat. You can leave it out. |

`span` is two distances in metres from the stern: one to the picture's left edge
and one to its right. Draw the boat with the bow to the right. For example,
`"span": [1.8, 11.8]` is a picture that starts 1.8 m forward of the stern and
ends 11.8 m forward of it. An edge can fall outside the boat, so a number can be
negative or longer than the boat. Each has to be between -200 and 200, and the
second at least 1 m more than the first.

When every level on a tile has a `span`, the overview draws them to one scale and
lines them up fore and aft. If any one is missing it, they're all centred and
drawn the same height.

Picture names can use letters, digits, dots, dashes and underscores. A name
can't start with a dot.

## Zip it

1. Select the files themselves, not the folder they're in. That's
   `floorplan.json`, your two pictures and a picture for each light.
2. Zip them. From a terminal in that folder,
   `zip -j floorplan.zip floorplan.json night.webp day.webp` does it for a plan
   with no lights. Add each light's picture to the end of the line.

The package can't be over 25 MiB, either zipped or unzipped. Helmcentral
refuses a package with folders in it or with a file that `floorplan.json`
doesn't name, so look out for the hidden files some computers add. It also
refuses a picture that's broken and can't be opened. It tells you what's wrong
when you upload. An upload takes a few seconds, because Helmcentral makes a
small copy of each picture.

## Lights

A package can also describe up to 32 lights, and the tile shows which of them
are on. Tapping a lamp opens a panel that switches its light, if your switching
system lets SignalK control it. If you don't want lights, leave them out.

Only list lights here. Anything you list can be switched with a tap, so don't
add a pump or a heater as a light. Add those to Equipment instead, where they
get a time limit and their own alarms.

Each light needs a picture of its own. Draw that circuit's light alone at full
brightness, from the same view and at the same size as your night picture. The
boat itself isn't in it, because the tile adds the light on top of the night
picture. What goes behind the light depends on your night picture:

- **Solid background:** Draw the light on black.
- **Transparent background:** The light's picture has to be transparent in the
  same places, because solid black there shows as a black rectangle. Helmcentral
  refuses the upload and names the picture.

Lights go in a `lights` list in `floorplan.json`:

```json
{
  "name": "Main deck",
  "size": [2400, 1200],
  "night": "night.webp",
  "day": "day.webp",
  "lights": [
    {
      "label": "Galley lights",
      "image": "galley-lights.webp",
      "path": "electrical.switches.czone.galley-lights",
      "dimmable": true,
      "lamps": [[0.41, 0.82], [0.47, 0.82]]
    }
  ]
}
```

| Field | What goes in it |
| --- | --- |
| `label` | The light's name, up to 48 characters. |
| `image` | The file name of the light's picture. Put it in the zip with the others. |
| `path` | The switch that works it, under `electrical.switches`. Stop before `.state`. Each light needs its own. |
| `dimmable` | `true` if the circuit dims. Leave it out if it doesn't. |
| `lamps` | Where the lamps are, as a list of points. Each point is two numbers from 0 to 1, across and then down the picture. |

`dimmable` has to match the circuit. If it doesn't, the light gets hollow rings
instead of showing as on or off, and a narrow tile says "The plan doesn't match
this circuit" beside its name.

## Change a plan later

A floorplan never changes once it's uploaded. To correct one:

1. Upload the corrected package as a new floorplan.
2. In the tile's settings, put it in the old one's place with **Replace with…**,
   so that your pins move across.
3. Tap **Save**, because the old one can't be deleted while the saved tile uses it.
4. Open the tile's settings again and delete the old one.

[Replace a floorplan](put-readings-on-a-floorplan.md#replace-a-floorplan) has
each step.

Next, [put readings on the floorplan](put-readings-on-a-floorplan.md).
