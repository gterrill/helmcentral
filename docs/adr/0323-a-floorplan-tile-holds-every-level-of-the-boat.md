# ADR 0323: A Floorplan Tile Holds Every Level of the Boat

## Status

Accepted (2026-12-29). Amends
[ADR 0322](0322-a-floorplan-tile-shows-the-boat-and-switches-its-lights.md):
one tile may hold several plans, and zooming to a level comes into scope. Free
zoom and pan stay out. Everything ADR 0322 says about readings, lights, pumps
and missing data applies to each level unless this record changes it.

## Context

The boat has three levels: flybridge, main deck, and accommodations in the two
hulls. ADR 0322 gives a tile one picture, so three levels need three tiles. Each
would be small, and each would repeat the house bank and the wind.

Home dashboards meet the same problem with a tab per floor, buttons that swap the
picture, or a stacked "dollhouse" that opens a floor when tapped. The first two
hide every floor but one. The operator wants one large tile that zooms.

## Decision

### 1. A tile holds up to six plans

Each plan is a level, listed from the top of the boat down. A plan is still one
uploaded package and doesn't know it is a level, so existing packages work
unchanged. A tile can't list the same plan twice.

A tile with one plan looks and behaves as it does today: no overview, no level
buttons.

Both hulls are one level. They share a frame with the main deck, so they sit under
it where they belong, and nobody has to choose between port and starboard.

### 2. The overview

The tile opens on all its levels, stacked in order and tilted back 55 degrees.
Beside each stands its name and:

- **Its lights:** "3 lights on", in the header's words. A level whose plan has no
  lights says nothing about them.
- **Up to two readings:** any at a warning or alarm level first, worst first, then
  any that have gone silent, then the first ones in the tile's list. A dead tank
  sender would otherwise hide behind two healthy readings. When more than two have crossed a level, the
  second line counts the rest, alarms apart from warnings: "1 more alarm, 1 more
  warning". It takes the colour of the worst it counts.

The header says "Floorplan" on the overview and the level's name when one is open.
Its light count covers every level, counting a circuit that is on two of them once.

The tilt is for size. In a 1600 × 756 px tile, flat pictures come out about 450 px
wide and tilted ones about 800.

Tapping a level, on its picture or beside it, opens it. Lamps on the overview show
light but take no taps: they are millimetres apart.

### 3. One level

The level's picture grows to fill the space and turns flat. It then has everything
ADR 0322 gives a tile: pins, labels, lamps, the light panel and a tank's pumps.

The names stay beside it as buttons, with the same counts and readings. A black
water warning in the hulls therefore stays in sight while the saloon is open. **All
levels** goes back.

A new warning never changes the level by itself. The picture must not move under a
hand that is reaching for a light.

For 0.6 seconds after a level opens or closes, the tile ignores presses on whatever
has moved. The second tap of a double tap would otherwise open a pump's panel or
another level. In a wide tile the security switch never moves, so it always answers.
The list scrolls, and a second tap there could land on **Off**, so it waits too.

### 4. Going back by itself

After two minutes untouched, the tile returns to the overview. It waits while a
light or pump panel is open. On a wall display it also returns when the page turns.

The tile always opens on the overview. A setting to open on one level is left for
later: it can be added without changing a saved tile.

### 5. Readings

The column belongs to the tile and stays put on every level. A pin belongs to a
level. A reading has one place: one pin on one level, or the column.

The limit becomes 24 pinned readings a level, and 24 in the column.

The settings dialog gains a list of levels to add, order and remove. Placing a pin
works on the level selected there. Swapping a level's plan for a corrected one keeps
its pins, and when the new picture has different proportions the dialog says "This
picture is a different shape. Check the pins." Removing a level moves its readings to
the column, and the dialog says so before it saves. If the column has no room for
them, the dialog says how many to delete first and doesn't remove the level.

The dialog also lists the uploaded plans this tile doesn't use, each with its upload
date and **Delete**. Without that list, nobody could delete a replaced plan.

### 6. What is saved

The tile stores `plans`, a list of plan ids from the top down. A pin gains `plan`,
the id of its level. The server refuses a pin that names a plan the tile doesn't
list. Swapping a level's plan carries its pins to the new id.

A tile saved with today's single `plan_id` is read as a list of one, with its pins
on that plan, and is written in the new form at its next save. An empty `plan_id`
means no plan has been chosen: it becomes an empty list, and any pins become column
readings.

A delete is refused while any level of any tile uses the plan. A save accepts a
missing plan under ADR 0322's rules, plan by plan.

### 7. Small pictures for the overview

Drawn from full-size pictures, an overview with every light on would hold about 230
MiB of decoded pictures for two decks alone, with the hulls on top. At 1100 px wide
all three levels take about 50 MiB.

The server makes the small copies while a package uploads, one picture at a time,
keeps them in the plan's directory and serves them from the same route with
`?size=small`. An upload takes a second or two longer. Making each copy when a screen
first asks for it would keep uploads quick, but the first overview would then wait
for up to 17 pictures, and a light command could queue behind them.

The copies are PNG. The server has no WebP encoder, and JPEG has no transparency.
A copy carries no rotation tag, so every picture is drawn as its pixels are stored,
whatever its tag says. It carries no colour profile either: pictures should be saved in
sRGB, or the overview's colours will differ slightly from the open level's.

A plan uploaded before this has no small copies. It works as before in a tile with
one plan, and must be uploaded again to be one of several levels.

The overview uses only small copies. Full-size pictures load when a level opens and go when it
closes. While they load, the small ones stay in view, enlarged.

If a small copy can't be made, the upload is refused. If one goes missing later, the
request fails and the log says why. The overview then draws that level's lamps as dots, as ADR 0322 does for any picture that won't
load. It doesn't fall back to the full-size picture, which is what would exhaust a
wall display.

A level without its night or day picture keeps its place, its name, its light count
and its readings, and says "Picture not loaded". One whose plan is gone from disk says
"Floorplan not found" in place of its name. Both still open.

### 8. Transparent pictures

A night or day picture may have a transparent background, so the levels read as one
boat and not as three cards. Then each light's picture must be transparent in the
same places. An opaque black one, added to nothing, draws a black rectangle. This
amends ADR 0322's rule that a light is drawn on black: that holds for a solid
background only. An upload is refused if a light is solid where the night picture is clear, and
the message names the picture. The reverse does no harm: a light that is clear where
the night picture is solid adds nothing there.

A package with solid backgrounds still works. Its levels look like cards.

### 9. Where a level sits

Levels are drawn to one scale and in line fore and aft if their packages say where
they sit. `floorplan.json` gains an optional `span`: the distance in metres from the
stern to the picture's left and right edges, such as `[1.8, 11.8]`. An edge can lie
outside the boat, so either number may be negative or longer than the boat. If any
level of the tile lacks it, every level is centred and drawn to the same height.

### 10. Narrow and short tiles

The level names take 260 px beside the picture. ADR 0322's widths, heights and room
for each label are measured on what is left, so a tile needs 1340 px to show an open
level with labels and 1600 px to have the column beside it too.

These widths are the tile's own. The code measures inside the tile's padding and
border, 34 px less, and allows for it, so a 1600 px tile has the column beside the
picture. Each level name also needs about 110 px of height, and **All levels** a
little more. When the column stands below, the names keep their height and the
readings scroll in what is left. A tile too short for that gets the list.

A tile that would get ADR 0322's list, on a phone or because it is too short, gets
the overview as a list too: each level's tilted picture with its name, lights and
readings under it, then the column's readings. An open level is ADR 0322's list,
under a row of buttons for **All levels** and each level. A button carries a warning
icon when a reading on its level has crossed one, so opening the main deck on a phone
doesn't hide a tank in the hulls.

## What it can't do

- **Switch a cabin light.** The switching system has no circuit for one. It
  reports the supplies that feed the cabins, such as "Supply VIP Lights", and
  turning one off would probably leave the cabin's own switches dead. Those supplies must not
  be listed as lights. Accommodations shows readings, and no lights.
- **Show which level somebody is on.** Nothing aboard reports it.

## Order of work

1. **Pictures.** Render accommodations from the 3D model, by day and by night, and
   render all three levels with transparent backgrounds and a `span`. This is work
   in the model's project, not here.
2. **Server.** The saved form, plans by level, `span`, and small pictures.
3. **Tile.** The overview, opening a level, and going back.
4. **Dialog.** Levels, and pins by level.

Steps 2 to 4 go out in one release. The web app moves to `plans` first, still drawing
one level, the top one. The server goes on reading `plan_id` from saved tiles and
returns only the new form.

## To test at the boat

- **The tilt on a wall display.** Its browser has drawn a rotated embedded page
  blank before. If it does so here, the overview draws flat on every screen.
- **Every light on, in the overview,** for memory and for how fast a level opens.

## Rejected

- **Three tiles.** They work today, and are what the operator asked to replace.
- **Buttons that swap the picture, with no overview.** Less to build, but a light
  left on upstairs is out of sight.
- **Levels side by side.** The pictures come out about 430 px wide.
- **One picture of all three levels, with zoom.** It would need a picture sharp
  enough for the deepest zoom, several times the 4096 px limit.
- **Pinch to zoom.** A level already fills the tile, and a pinch fights the page's
  own scrolling.
- **A tile that opens the level with the alarm.** See section 3.

## Out of scope

- Turning off every light on a level at once.
- Swiping between levels.
- Opening on a chosen level, for the tile or for one wall display.

## Consequences

- **Pins placed now are kept.** A tile set up today becomes the first level of the
  new one.
- **Packages should be uploaded again** to gain transparent backgrounds and `span`.
  A plan never changes once uploaded, so each is a new plan that replaces the old
  one on its level.
- **Help pages:** the dashboard page, both floorplan how-tos and the tiles
  reference change with the code, as does the CHANGELOG.
