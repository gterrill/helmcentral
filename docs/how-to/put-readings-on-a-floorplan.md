# Put readings on a floorplan

This adds a Floorplan tile to a page and places your readings on it. You need a
floorplan package first, so [build one](build-a-floorplan-package.md) if you
haven't. Only an admin can upload a package.

## Add the tile

1. Open the dashboard page and turn on layout mode in the header.
2. Tap **Add Tile**, then **Floorplan…** under At a glance.
3. Under **Upload a floorplan package (.zip)**, choose your file. If you've
   uploaded it before, pick it from the **Floorplan** list instead.

Uploading and deleting a plan happen at once, so **Cancel** doesn't undo them.

## Choose the readings

A tile holds up to 24 readings.

- **Boat-wide readings:** Pick one from **Add a built-in reading**. You can
  choose house bank charge, DC load, solar, true wind, pressure, depth and
  anchor, each once.
- **Equipment readings:** Choose an **Equipment type**, then the **Equipment**
  and the **Measure**, and tap **Add reading**. The measures come from the
  item's profile. A tank also offers its **Level**.

Select a reading in the list to give it a **Name (optional)**. The arrows change
the order, and the bin removes it.

## Place a reading on the picture

1. Select the reading.
2. Tap **Place on picture**.
3. Tap the spot on the picture. Without a pointer, use the arrow keys, which
   move the pin half a percent at a time.
4. Drag the pin or its label until both sit where you want them. The pin goes
   anywhere on the picture. The label moves up and down, and if you drag it
   across its line, the words change sides.

Only the selected reading can be dragged, so you can't move a pin by accident
when you scroll. Tap another pin on the picture to select it. If you press
**Escape** in the middle of a drag, the pin goes back to where it was.

You can also type the label's position:

- **Label height (% of the picture):** 0 is the top of the picture and 100 is
  the bottom. You can go from -15 to 115, so a label can stand just above or
  below the picture.
- **Label side:** choose **Left** or **Right** of the line.

The tile may draw a label a little differently from the settings. It moves
crowded labels apart, and it changes sides when there's no room for the words.
On a narrow tile the picture shows only the pins, with every reading in a list
below it.

To take a reading off the picture, tap **Move to column**. It then sits in the
list beside or below the picture.

## Add the security alarm switch

Turn on **Show the security alarm switch** to have **Off**, **Aboard** and
**Away** on the tile as well. It's the same switch as the Security Alarm tile, so
it needs the alarm [set up](set-up-the-security-alarm.md) first and asks for your
PIN when you turn the alarm off.

Tap **Save** when you're done. See [Floorplan
fields](../reference/tiles.md#floorplan-fields) for what each reading shows.

## Delete a floorplan

Choose it in the tile's settings and tap **Delete floorplan**. Helmcentral won't
delete a plan that a tile still uses, and it names the pages so you can change
those tiles first.
