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
doesn't name, so look out for the hidden files some computers add. It tells you
what's wrong when you upload.

## Lights

A package can also describe up to 32 lights, and the tile shows which of them
are on. Tapping a lamp opens a panel that switches its light, if your switching
system lets SignalK control it. If you don't want lights, leave them out.

Only list lights here. Anything you list can be switched with a tap, so don't
add a pump or a heater as a light. Add those to Equipment instead, where they
get a time limit and their own alarms.

Each light needs a picture of its own. Draw that circuit's light alone on black
at full brightness, from the same view and at the same size as your night
picture. The boat itself isn't in it, because the tile adds the light on top of
the night picture.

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

A plan never changes once it's uploaded. To correct one, upload the corrected
package as a new plan, point the tile at it and delete the old one.

Next, [put readings on the floorplan](put-readings-on-a-floorplan.md).
