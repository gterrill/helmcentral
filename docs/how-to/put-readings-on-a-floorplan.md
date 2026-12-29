# Put readings on a floorplan

This adds a Floorplan tile to a page and places your readings on it. You need a
floorplan package first, so [build one](build-a-floorplan-package.md) if you
haven't. Only an admin can upload a package.

## Add the tile

1. Open the dashboard page and turn on layout mode in the header.
2. Tap **Add Tile**, then **Floorplan…** under At a glance.
3. Under **Upload a floorplan package (.zip)**, choose your file. If you've
   uploaded it before, pick it from the **Floorplan** list instead.

Uploading and deleting a floorplan happen at once, so **Cancel** doesn't undo
them.

## Add more levels

If you have a floorplan for each level of the boat, one tile can show up to six
of them. See [several levels](../features/dashboard.md#several-levels) for what
the tile then does.

1. If the floorplan isn't uploaded yet, upload its package. An upload doesn't
   change the levels the tile already has, and a line under it tells you it's
   ready.
2. Pick it from **Add a level**. It goes to the bottom of the list.
3. Use the arrows to put the list in order, from the top of the boat down.

A floorplan can only be on the tile once. When two have the same name, their
upload dates are shown so you can tell them apart. If the dates are the same too,
they're numbered from the oldest, such as "(1 of 2)".

A floorplan that was uploaded before levels were added can't be seen on the
overview. When the tile has two or more levels, it's marked "Uploaded before
levels were added. Upload it again to see it in the overview." You can still
save.

## Choose the readings

A tile holds up to 24 readings on each level and 24 more that aren't on a
picture.

- **Boat-wide readings:** Pick one from **Add a built-in reading**. You can
  choose house bank charge, DC load, solar, true wind, pressure, depth and
  anchor, each once.
- **Equipment readings:** Choose an **Equipment type**, then the **Equipment**
  and the **Measure**, and tap **Add reading**. The measures come from the
  item's profile. A tank also offers its **Level**.

A new reading starts in the column, which is the list beside or below the
picture. When the column has 24, you can't add another until you place one on a
picture.

Select a reading in the list to give it a **Name (optional)**. The arrows change
the order, and the bin removes it.

## Place a reading on the picture

1. If the tile has several levels, tap the level's name under **Levels**.
2. Select the reading.
3. Tap **Place on picture**.
4. Tap the spot on the picture. Without a pointer, use the arrow keys, which
   move the pin half a percent at a time.
5. Drag the pin or its label until both sit where you want them. The pin goes
   anywhere on the picture. The label moves up and down, and if you drag it
   across its line, the words change sides.

A reading can only be in one place. When you select one that's already on a
picture, its level opens. To move it to another level, tap that level's name and
then **Place on picture**. A level that already has 24 readings won't take
another.

Only the selected reading can be dragged, so you can't move a pin by accident
when you scroll. Tap another pin on the picture to select it. If you press
**Escape** in the middle of a drag, the pin goes back to where it was.

You can also type the label's position:

- **Label height (% of the picture):** 0 is the top of the picture and 100 is
  the bottom. You can go from -15 to 115, so a label can stand just above or
  below the picture.
- **Label side:** Choose **Left** or **Right** of the line.

The tile may draw a label a little differently from the settings. It moves
crowded labels apart, and it changes sides when there's no room for the words.
On a narrow tile the picture shows only the pins, with every reading in a list
below it.

To take a reading off the picture, tap **Move to column**. It then sits in the
list beside or below the picture. If the column already has 24, the reading stays
where it is.

## Replace a floorplan

When you've corrected a floorplan, you can swap it in and keep your pins.

1. Upload the corrected package.
2. Tap the name of the level you're replacing.
3. Pick the new floorplan from **Replace with…**.
4. Tap **Save**. You can then [delete the old one](#delete-a-floorplan).

The new floorplan takes the old one's place, and the pins move with it. If you
see "This picture is a different shape. Check the pins.", look over the pins on
that level before you save. The warning compares the new picture with the one
your pins were placed on, and it goes once you place or drag a pin there.

## Remove a level

Tap the bin beside the level. Its readings move to the column, and the tile's
settings tell you how many. If the column doesn't have room for them, the level
stays and you're told how many readings to delete first.

## Add the security alarm switch

Turn on **Show the security alarm switch** to have **Off**, **Aboard** and
**Away** on the tile as well. It's the same switch as the Security Alarm tile, so
it needs the alarm [set up](set-up-the-security-alarm.md) first and asks for your
PIN when you turn the alarm off.

Tap **Save** when you're done. See [Floorplan
fields](../reference/tiles.md#floorplan-fields) for what each reading shows.

## Delete a floorplan

1. If you've just removed or replaced the floorplan, tap **Save** and open the
   tile's settings again. If it's still on the tile, take it off first.
2. Under **Floorplans this tile doesn't use**, tap **Delete** beside it.

Helmcentral won't delete a floorplan that a tile still uses, and it names the
pages so you can change those tiles first.
