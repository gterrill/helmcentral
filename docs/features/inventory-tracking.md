# Inventory

Inventory records every system aboard, where it is stowed and what has been
done to it. The equipment registry holds one record per piece of gear, from a
bilge pump to a main engine. That way "what generator is this and how do I
start it" has one answer, instead of five places to look.

The **Inventory** panel has five sections. While Inventory is open, they're
listed under it in the sidebar, so each table gets the full width of the
screen. On a phone the sidebar always lists them under Inventory, whichever
page you're on, so you can open any of them straight from another page. Open
the sidebar, then tap the section you want.

- **Equipment, Locations and Stocktake:** These cover what is aboard and where
  it is stowed.
- **Service schedule and Profiles:** These cover what keeps it running.

The Service schedule has its own page. See [Maintenance](maintenance.md). The
problems you haven't fixed yet are on the **Jobs** page, which sits just above
Inventory in the sidebar. See [Jobs](jobs.md).

## Equipment

Every system aboard gets its own record. A record holds what you need when
you're standing in front of the thing. It also holds what you need when you're
ordering a part for it, so you don't have to crawl into the compartment to read
the data plate:

- **What it is.** Name, manufacturer, model, serial number, and how many of
  it there are.
- **System.** Propulsion, electrical, water, fuel, bilge, anchoring, safety,
  air conditioning, navigation, appliances, structure. This is how the list
  groups itself, so the electrical gear reads as one block.
- **Where it is.** A zone and, if it lives in one, a bin, plus a line of
  detail for the part a bin code cannot carry: "outboard side, behind the
  raw water strainer".
- **Status.** *Deployed* is for gear in use, and *stored* is for a spare
  sitting in the lazarette. A spare impeller is a real record. Marking it
  stored keeps it out of maintenance reminders.
- **Spares stock.** A part number, how many are on board and how many you mean
  to carry. On board can be zero. A Racor seal kit you've used and not replaced
  is still a record, and it shows as below what you carry until you restock
  it.
- **SignalK source.** Optional. An engine, battery, alternator, solar
  controller, tank, generator, charger or inverter owns the one thing the boat
  reports for it, picked from the live instrument data your boat actually
  publishes. The item's name is then the name that tiles, alarms and Mate use.
  A battery item also holds its bank's cell count and capacity. Leave the field
  empty for gear the boat doesn't report on. An item can hold one source of each
  kind, so a MultiPlus is one item with its charger and its inverter. A generator
  can hold its AC meter, which is how it gets its power reading, and the relay the
  GX starts it with, which Helmcentral reads and never switches. A pump holds
  its switch, which is how Helmcentral starts and stops it. A heater can hold
  a temperature sensor, a GX input such as the one in the hot water tank. A
  source belongs to one item, but you can swap two items' sources or move one in
  a single save. See
  [Set up your vessel](../how-to/set-up-your-vessel.md).
- **Part of.** An item can be part of one larger item, such as a starter
  battery that sits inside its engine. You choose it under **Part of** in the
  Organisation section, and the larger item lists its parts under **Parts**,
  each one a link to its own page. Part of means physically inside, so it says
  nothing about what powers what. A part can have parts of its own. You can't
  make an item part of itself, or part of something that is already part of it.
  If you delete the larger item, its parts stay as items of their own, and the
  delete confirmation names them first.
- **Hour meter.** You don't enter it. An engine or a generator reads its
  runtime counter from its SignalK source, and the Maintenance section shows it
  read only, or **Not reporting**. Service rules counted in hours need that
  counter. Without it they can't count hours, and the Maintenance section says
  so.
- **Aliases.** What the crew actually calls it. "Genset" finds the
  generator.
- **Photos.** Any number, taken with the camera or picked from the library,
  one marked as the cover. See Tags and photos below.
- **Install date, notes, and whether you have verified it aboard.** The
  verified switch is there because a builder's handbook and the boat don't
  always agree, and an unverified figure should look unverified.

You create records by hand, from the New item button, or from a bin's own page.
See Tags and photos.

### The Vessel

The boat itself is an item in the list, called **Vessel** until you rename it.
It's there so the things that belong to the whole boat have a home: the hull
survey, the registration papers, the antifouling, the haul-out. You attach
documents and maintenance to it the same way as to any other item.

- **Rename it.** Give it your boat's name. The alarm rule **Watches** list shows
  that name for the readings no other item owns, such as depth and wind.
- **It can't be deleted.** If it ever goes missing from the list, Helmcentral
  puts it back the next time it starts.
- **It stays deployed and out of the bins.** You can't mark it stored or file it
  in a bin, so its maintenance always shows up in Jobs.
- **It has no SignalK source and no make and model.** It holds every reading no
  other item owns, such as depth, wind and position, so there's nothing to pick,
  and its kind stays Vessel.
- **It isn't offered as gear.** You can't choose it as the house bank, a tank
  or any other part of the boat.
- **Things can be part of it, and it's part of nothing.** An item that belongs
  to the whole boat rather than to one machine can be made part of the Vessel
  from its **Part of** choice. The Vessel itself has no **Part of**.

Tap a column heading (Name, Status and so on) to sort the list by it, and tap
again to reverse the order. Each row's own menu opens the record or removes it.
Those are the same choices as opening the record and using Delete there. On a
phone, the list shows as a stack of cards instead of a table.

Which system, status or zone you filtered by, what you typed in the search box
and the column you sorted by all stay in the web address. When you open an item
and press back, the list is as you left it.

Two arrows sit at the right of the item's title. They take you to the next item
in that list and the one before it, in the order you saw them. So a filtered and
sorted list is the one you walk through. When you reach the first or last item,
the arrow greys out instead of starting over.

The **[** and **]** keys do the same as the two arrows, as long as you aren't
typing in a field. If you have unsaved edits, the arrows ask what to do with
them, just as the back arrow does. A new item has no arrows, because it isn't in
the list yet.

### Documents

An equipment record links to anything already in the document library. That
can be the operator manual, a parts catalogue, a schematic, the warranty
certificate, the invoice from the last service, or a photo of the data plate.
Add them from the record's Documents list, which searches the whole library.

Each linked document shows as a line. The line has a thumbnail (photos) or a
file icon, the title, the date it was added to the library and a type label
such as PDF, JPG or NOTE. Here's what you can do with a line:

- **Open it:** Click the line, or choose **Open** from its menu, to read the
  document in a panel that slides in from the right without leaving the item.
- **Download it:** **Download** saves the file to the device you are on.
- **Remove it:** **Remove from item** takes the link off this item only. The
  document stays in the library, and the change waits for the save bar like any
  other edit.

Links point at documents, they don't copy them. What a document *is* comes from
its tags, so a manual tagged "manual" reads as one wherever you meet it. If you
delete a document from the library, the link goes with it. A record's own
photos (above) appear here too. The Photos row is the picture-sized view of the
same list, so removing a photo here takes it off the Photos row as well.

## Profiles

Equipment profiles are reference data about a make and model: its gauges, its
alarm bands and its manufacturer service intervals. They sit here, beside the
gear that uses them.

Every equipment record has a **Kind**: engine, alternator, generator, battery,
heater, tank, solar charger, charger, inverter, circuit, pump or other. Choosing a
kind puts the record on that kind's generic profile, a built-in, empty profile
you can edit but not delete. Under **Make and model** you can then pick a profile
for the actual machine, and the blank manufacturer and model fields fill
themselves in. The profile stays shared and unchanged, and the record just
points at it. Gear with no make and model is normal, and most of a boat will
never have one.

A record with no profile at all shows as **Other**, and nothing is converted
for you. When the record reports from a source, such as a battery, the page
suggests the kind: "Reports as a battery: make it a Battery". One click sets it.
If a record's profile can't be read, the page says so and names the profile
instead of showing Other. Changing the kind moves the record back to the new
kind's generic profile, so leaving a make and model asks you to confirm the
service jobs that go with it. Items you create from Settings → SignalK start on
their kind's generic profile.

For the profile format itself, see
[Equipment profiles](../reference/equipment-profiles.md).

## Locations

A location is an area of the boat: salon, flybridge, lazarette, engine room,
forepeak. A bin is a numbered container in one. Bin codes are short, because
they're meant to be printed on a label and stuck to the bin. An example is
`LAZ-02`, rather than something generated.

Locations opens on a list of your locations, with how many bins each holds.
Search narrows it by name, and the column headings sort it. Press **New
location**, give it a name, and its own page opens ready for bins. Tap any
location in the list to open that page. On that page you can:

- **Rename it.** Edit the name and press **Save** in the bar that appears at
  the top.
- **Add bins.** Type a code and, if you like, a name, then press **Add bin**.
- **Change or remove a bin.** Edit a bin's code or name in place, or press
  the trash button beside it to remove it.
- **Delete the location.** Use the menu at the top right, then confirm.

A bin belongs to one location, so naming the bin names the location. You can't
delete a location or bin with things filed in it until you've moved them. The
refusal tells you how many there are.

Tap a bin's code to open its own page: everything filed in it, with a photo of
each thing underneath. See Tags and photos.

A location's page, a deck's page and a bin's page all have the same two arrows
at the right of the title. The **[** and **]** keys do the same. Where they go
depends on the page:

- Location: Through the Locations list, as you searched and sorted it.
- Deck: Through the Decks list, in the order it was sorted.
- Bin: Through the other bins in the same location, in the order that
  location's page lists them.

The arrows grey out at the ends of the list. They ask what to do with unsaved
edits, as the back arrow does.

### Deck plans

A list says the spare impeller is in bin `ENG-03` in the engine room. That is
enough for whoever set the bins up. A crew member, a delivery skipper or you,
six months on, still has to find the engine room hatch and then the third bin.
A deck plan shows where.

A deck plan is a picture of one deck, usually the builder's general arrangement
drawing, with your locations outlined on it and your bins pinned. You add the
picture, trace each location, and drop a pin where each bin sits. None of it is
required. A location that isn't on a plan works as before, and you can plan one
deck and leave the rest.

The plan picture is a JPEG or PNG. A PDF drawing has to be exported to an image
first. Large pictures are shrunk to 3000 pixels on the long side, so that small
print on a drawing stays readable. The picture is kept in Documents like
any other file.

Where plans appear:

- **Locations, Plan view.** The switch at the top of Locations flips between
  the list (**Table**) and the plans (**Plan**). Plan shows one tab per deck.
  Tap a location's outline to open it, or a pin to open that bin.
- **A location's page.** An **On the plan** section shows a small plan with the
  location highlighted, and **Edit on plan** takes you to the deck to adjust
  it. A location that isn't on a plan says so.
- **A bin's page.** If the bin has a pin, its page shows the plan with the
  location highlighted and the bin marked.
- **Decks.** Open it from the menu at the top right of Locations. It lists your
  decks, whether each has a plan picture, and how many locations are on it.
  This is where decks are added, renamed and deleted, and where plans are
  drawn.

A location is on one deck. If a space runs across two decks, make it two
locations. A bin can have a pin only when its location is on a plan, and taking
a location off a plan clears its bins' pins. A pin doesn't have to fall inside
its location's outline, because outlines are traced loosely and a locker can
sit on an edge.

Deleting a deck doesn't delete the locations or bins. Its locations lose their
outlines, their bins lose their pins, and the confirmation says how many
locations that is. The plan picture stays in Documents.

Replacing a deck's picture keeps every outline and pin where it was on the
image. If the new picture's shape differs from the old one by more than a
couple of percent, you get a warning. The outlines will no longer line up with
the drawing, and they need checking.

You draw by touch or mouse. There is no zoom yet, so the plan draws at the
width of the page. On a large boat, bins can sit too close together to place by
finger. If that happens, use a bigger screen for the drawing. The steps are in
[Draw your deck plans](../how-to/draw-deck-plans.md).

## Tags and photos

Stick an NFC tag on a bin, tap it with a phone, and the phone opens straight
to that bin's contents. You get a list of what's inside, with a photo of each
item big enough to read the packaging off. It answers "what's in this locker"
while you're standing at it. It also lets you record what's in a bin the moment
you're looking into it, instead of typing it up later at a desk.

- **Tap a bin to see what's in it.** Every bin has its own page. You reach it
  by tapping its code in Locations, or by tapping a tag stuck to the bin
  itself. The page lists the contents with each item's photos underneath, and
  lets you add a new item on the spot. A photo and a name is enough.
- **Writing a tag needs an Android phone running Chrome.** Nothing else can
  write a physical tag today. On any other phone or computer, the bin's page
  offers the address to copy, ready to paste into a separate NFC-writing app.
- **A printed QR label works on any phone.** Print label on a bin's page or
  an item's editor gives a label with a QR code and the bin code or item
  name in large type. Print bin labels in the Locations menu does every bin
  on one sheet. An iPhone camera reads it, with no tag writing needed. Like a
  tag, it opens the page only for a phone that can reach the boat.
- **On metal, use anti-metal tags, and seal tags in the engine room.** A
  standard sticker won't read reliably stuck straight to a metal surface.
  Anti-metal tags cost a little more and solve it. Heat, damp and diesel
  fumes are hard on an unsealed tag, so seal or laminate one before it goes
  near an engine.
- **Renaming a bin's code breaks tags already stuck to it.** The tag still
  works as a sticker but stops opening anything useful, because the tag's
  address is built from the code. The app warns you the moment you rename
  one, and you can write a fresh tag afterwards.

An item's record works the same way. Open it from its editor and write a tag
for it directly, and a tap anywhere opens straight to that item.

See [Tag bins and equipment](../how-to/tag-bins-and-equipment.md) for the
steps, and [Photograph your gear](../how-to/photograph-your-gear.md) for
adding photos.

## Still to come

Locations, deck plans, photos, tags, a scan-based stocktake and maintenance
schedules are built. Mate can already look up an item, its hour meter and its
jobs (see [What Mate can look up](../reference/mate-tools.md)). These things
aren't built yet:

- **Cost across a system's whole life.** Maintenance records what each job
  cost, but nothing adds those up per system.
- **Minimum stock levels.** No warning yet when a consumable runs low.
- **Expiry dates.** Flares, EPIRB battery, liferaft service, extinguishers and
  medications have no due date to track, and no alarm when one lapses.
- **Inventory tiles.** Nothing from the inventory appears on a dashboard page.
- **Reading labels from a photo.** Type the manufacturer, model, serial and
  part number yourself, or read them off the photo.

## Scanning, or not

You can find items by NFC tap, barcode scan or manual entry, and mix them.
You don't need scanning hardware beyond a phone.

### NFC tags

See Tags and photos above for writing and using them. A tap opens a bin or an
item's own page directly. That's the fastest way to go from standing at a locker
to seeing what's supposed to be in it.

### Barcodes

A USB barcode scanner acts as a keyboard. It types what it reads and presses
Enter, with no setup beyond plugging one in. Print a bin's code as a barcode,
and scanning it sets that bin as the one you're working in during a stocktake.
That's the same as typing the code in by hand.

### RFID tags

RFID identifies a specific item. Sixteen identical tins of tomatoes share a
barcode, but no two RFID tags match. RFID support (a reader, and tags matched
back to your records) is designed and not yet built, so don't buy tags or a
reader yet. NFC tags and barcodes both work today.

Passive UHF RFID will have real limits when it does arrive. Range depends
heavily on what is in the way, and a closed aluminium locker of tinned food
may read nothing at all. On-metal tags cost more than standard ones. Readers
are region-specific (Australia and New Zealand use 920 to 926 MHz, the EU 865
to 868, North America 902 to 928), though tags are mostly universal.

### Typing it in

You can record items without tags. Every field a scanner fills in can be typed
or corrected by hand, and an item doesn't need a scannable identifier.

## Browsing and searching

The default view shows locations, then the bins in a location, then each bin's
contents. A location shows how many bins it holds, and a bin shows its contents
and their photos.

Search is fuzzy and covers names, part numbers, manufacturers and serials. It
lists matching items and highlights the bins that hold them.

## Doing a stocktake

Open Stocktake, then scan. Tap a bin's NFC tag with your phone, scan a
barcode of a bin's code, or type a bin code into the scan field and press
Enter. Once a bin is set, tap an item's own tag (or type its address) to
work through its contents.

Here's what each scan does:

- **Scanning a bin:** It sets that bin as the one you're working in. It also
  shows the bin's photo grid underneath, so you can check things off by eye as
  well as by scanning.
- **Scanning an item already filed in that bin:** It confirms the item, and
  marks it verified aboard if it wasn't already.
- **Scanning an item filed somewhere else, or nowhere:** It shows where the
  item is recorded and offers a **Move** button. Nothing moves until you press
  it.
- **Scanning something Helmcentral doesn't recognise:** Anything that isn't a
  recognised bin or item is reported as unrecognised, never guessed at.

The bin's items not yet scanned this pass stay listed while you work in it, so
you can chase them down or account for them by eye. Nothing changes for them
on its own.

**Nothing you scan can mark an item lost, move it, or delete it.** A stocktake
confirms what it finds, and every move is a press you make yourself.

See [Run a stocktake](../how-to/run-a-stocktake.md) for the steps.

## Photos

Items and bins both carry photos, taken from the device camera or picked from
the library. They are downscaled on the way in, so that a bin of twenty items
loads quickly over a Tailscale connection. The first photo is the cover. You
can make any photo the cover, and you can remove any photo.

If a picture is identical to a file already in Documents, Helmcentral links it
to the item instead of storing it a second time. Removing a photo from an item
only takes it off that item. The picture stays in Documents unless you choose
to delete it too. That choice is offered only for a picture that no other item
uses and that isn't filed in Documents. See
[Photograph your gear](../how-to/photograph-your-gear.md).

## What this is not

- Not a shopping tool. No supplier catalogues, no price lookups, no ordering.
- Not provisioning or meal planning.
- Not fleet inventory. One boat.
- Not a warehouse system. No pick lists, purchase orders or receiving.
- No automatic deletion of records after a failed scan.

## Your data

Inventory lives in `data/helmcentral.sqlite`, the same file as the document
library it links to. Photos are ordinary image files next to it. Export to
JSON or CSV is part of the design and not yet built. Include the state
directory in your backups. Once you have a few hundred photos, they will be
the biggest part of it.

Copy `helmcentral.sqlite` with Helmcentral stopped, or take a live backup
with `sqlite3 data/helmcentral.sqlite ".backup /path/to/backup/helmcentral.sqlite"`
rather than copying the file while it's running. The full backup guidance is
in [Configuration](../reference/configuration.md).
