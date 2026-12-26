# Build a floorplan package

The [Floorplan tile](../features/dashboard.md#floorplan) draws a picture of your
boat with readings on it. You give it the picture as a package, which is a zip
file holding two pictures and a short text file that describes them.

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

1. Select the three files themselves, not the folder they're in.
2. Zip them. From a terminal in that folder,
   `zip -j floorplan.zip floorplan.json night.webp day.webp` does it.

The package can't be over 25 MiB, either zipped or unzipped. Helmcentral
refuses a package with folders in it or with a file that `floorplan.json`
doesn't name, so look out for the hidden files some computers add. It tells you
what's wrong when you upload.

## Lights

A package can also describe up to 32 lights. **The tile doesn't show lights
yet**, so you can leave them out. Helmcentral still checks any you include.

Lights go in a `lights` list in `floorplan.json`. Each one has these fields:

| Field | What goes in it |
| --- | --- |
| `label` | The light's name, up to 48 characters. |
| `image` | A picture of the boat with that light on, the same size as the others. |
| `path` | The switch that works it, under `electrical.switches`. Each light needs its own. |
| `dimmable` | `true` if the light dims. You can leave it out. |
| `lamps` | Where the lamps are, as a list of points. Each point is two numbers from 0 to 1, across and then down the picture. |

## Change a plan later

A plan never changes once it's uploaded. To correct one, upload the corrected
package as a new plan, point the tile at it and delete the old one.

Next, [put readings on the floorplan](put-readings-on-a-floorplan.md).
