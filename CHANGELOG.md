# Changelog

What changed in each Helmcentral release, written for the person upgrading the
boat. Read the **Breaking** section of every release between the one you run and
the one you are installing: it says what you have to change before or after the
upgrade.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and
releases use [Semantic Versioning](https://semver.org/). While the version is
0.x, a minor release can break things.

## [Unreleased]

## [0.76.0] - 2027-01-02

### Breaking

- **The Windy page is gone, and a Rain Radar tile takes its place.** Add the
  **Rain Radar** tile to a page to get a radar picture back. Windy's wind,
  temperature and pressure maps aren't replaced, so if you use those, add an
  embed tile with the address from Windy's own embed option, which starts with
  `https://embed.windy.com/`. An ordinary Windy link won't show in a tile. An
  old `/radar` bookmark now opens the dashboard.

### Added

- **A Rain Radar tile tells you when rain will reach the boat.** It says it in
  words, such as "Rain from 2.25 PM", over a radar picture with the boat in the
  middle. Zoom from 10 to 60 nm, or play the last two hours and what's expected
  next. It gives a time from the radar only when the rain is moving steadily, and
  never more than 30 minutes past the newest picture. If your weather provider
  has a minute-by-minute rain forecast, it uses that for the next hour. Anything
  later is the hourly chance of rain. The pictures come from RainViewer,
  which learns where the boat is to about a kilometre while this tile or Current
  Conditions is on a screen. See [Rain radar](docs/features/rain-radar.md).
- **Ask Mate to log the invoices waiting in the Inbox.** Mate reads each one and
  puts the service entries on one card, and **Apply** saves them and attaches the
  PDFs. The card names any invoice Mate read and left in the Inbox, and any job it
  didn't tick and why. It reads PDFs with text only, one file for each entry, so
  a photo or a scan stays in the Inbox and the card may not mention it.
  Mate's chat model gets the file names, date, supplier, cost, hours, item and
  description of the work. Your document model gets the invoice's text with
  payment details and long numbers taken out. Once attached, the whole file is in Documents, which sends
  it to OpenRouter to be read when Mate is on, as it does any document.
- **You can open a photo or PDF in the Inbox to see what it is.** Tap **Open**
  under it to see the photo at full size or read the PDF before you decide where
  it goes, without marking it.
- **Log a service picks the item when the invoice carries its serial number.**
  If a PDF invoice prints the serial number you've recorded on one piece of
  equipment, that item is already picked and the list says why. You still tap
  **Choose**.

### Changed

- **Current Conditions says the same about rain as Rain Radar.** It now knows
  from radar when it's raining on the boat, whatever the forecast said. The rain
  bars show only where your weather provider has a true short-range rain
  forecast, so on Open-Meteo outside North America and Central Europe they're
  gone.

### Fixed

- **Log a service gets the repair date from a crowded invoice header.** Where a
  header labelled "Date in Service" and "Repair Date" ran those dates into other
  numbers, you got the invoice date or nothing. Helmcentral now reads the repair
  date itself, on the boat, when it's sure of it, and the form shows both dates.
- **Log a service no longer reads an invoice date back to front.** A date printed
  as 20/10/26 could be filled in as 26 October 2020. That mistake is now corrected
  to day first, or the date is left blank if it isn't clear which was meant. Still
  check a date such as 05/06/26, which can be read as May or June.

## [0.75.0] - 2026-12-30

### Added

- **One Floorplan tile can show every level of the boat.** Add up to six
  floorplans in the tile's settings. The tile opens on all of them with their
  lights and most urgent readings, and you tap a level to open it. There's
  nothing you have to do on upgrade, and a tile with one floorplan works as
  before. The overview can't show a floorplan you uploaded before this version, so
  upload each package again. To line the levels up, first add a `span` to each
  package. See
  [Build a floorplan package](docs/how-to/build-a-floorplan-package.md). On a tile
  that already has a floorplan, an upload no longer swaps the picture, so pick the
  new one from **Replace with…**. Helmcentral now also refuses a package with a
  broken picture, or with a light that's solid where a transparent night picture
  is clear.

### Changed

- **A tank's pump now has a power button on its row in the Tanks tile.** Hold it
  to start the pump and tap it once to stop, so a stray touch can't start one.
  The row shows the amps and the time left while the pump runs, and a greyed
  button means the pump can't be switched from that screen. Tapping the row no
  longer opens the pump's controls, and the recent runs are now only on the
  pump's page in Inventory.
- **The forecast grows out of the tile you tap.** Tap Today & Now or Depth & Tide
  and the tile opens up into the Forecast page, then closes back into its place
  when you return to the dashboard. Alarms can still be acknowledged while it
  moves. An older browser, or a device set to reduce motion, switches straight
  over as before.
- **If you might go back to v0.74.0, copy `dashboard-pages.json` first.** See
  [Where Helmcentral keeps its state](docs/reference/configuration.md#dashboard-pages-file). After you change any dashboard page or wall display
  in this version, v0.74.0 can't show your Floorplan tiles, and you'd have to put
  the copy back or set them up again. It can't open a floorplan that has a `span`
  either, so you'd have to upload that one again without it.

### Fixed

- **The Tanks tile fits a tablet held upright.** The percents used to be cut off
  at the tile's edge. Each tank's name now has a line of its own there, with the
  bar and the percent under it.
- **Mate brings you back to the berth you left from.** When you plan a trip and
  ask about getting back to the marina, Mate now takes it to be where the boat is
  moored or anchored, not your home marina. If you ask once you're away, it goes
  by what you've said in the conversation, or asks you which marina. It also works
  out which day you're coming back before it looks up the tide.
- **Mate gives the tide times at your own berth or anchorage.** Once the boat's
  sounder has learned how the tide there differs from the tide station's, Mate
  quotes the local times and no longer sends you to a tidal stream atlas for the
  difference. Ask before you leave, because once you've gone Mate only has the
  station's times.
- **The tide calibration now follows a tide up to 90 minutes off the station's.**
  Before, a tide that ran more than 30 minutes earlier or later than the station's
  was shown as 30 minutes. A new stay may take a little longer to calibrate,
  usually by about a quarter of an hour, because there are more timings to rule
  out.
- **A working device no longer raises a "has stopped sending" alarm because
  SignalK prefers another one.** When several devices send the same reading, such
  as four solar chargers, SignalK may pass on only one of them. Helmcentral took
  the others for dead. It now checks that a device has really gone quiet before
  it raises the alarm. If you told Helmcentral to ignore a device because of this,
  you can restore it under **Ignored sensors** in **Settings → Alarms**.

## [0.74.0] - 2026-12-28

### Breaking

- **The security alarm's Off, Aboard and Away switch has moved to its own
  tile.** It used to sit at the top of the Alarms page, and it's no longer
  there. Add the **Security Alarm** tile to a page, and to your phone's page,
  to turn the alarm on and off. It works on a wall display too.

### Added

- **A Floorplan tile puts your readings on a picture of the boat.** Upload a
  night and day picture, then pin tank levels, equipment readings, house bank
  charge, wind, depth and more where they belong. Warnings show on the picture
  and old readings show as `—`. Drag a pin or its label in the tile's settings to
  move it, and turn on **Show the security alarm switch** to have Off, Aboard and
  Away on the tile too. If your package describes lights, the tile shows which
  are on: lit up on the night picture, amber dots on the day one and hollow rings
  for a light that isn't reporting, with a count at the top. Tap a lamp to turn
  its light on or off and set its brightness. This only works for lights your
  switching system lets SignalK control, and the panel tells you when it doesn't.
  Tap a tank that has a pump to start or stop the pump, except on a wall display.
  See
  [Build a floorplan package](docs/how-to/build-a-floorplan-package.md) and
  [Put readings on a floorplan](docs/how-to/put-readings-on-a-floorplan.md).

- **You can tap in the security PIN on a keypad.** Every PIN prompt now has one,
  and a wall display asks for the PIN too, so you can turn the alarm off there.
  On a wall the prompt closes after 30 seconds untouched.

- **A new help page shows how to run your own ntfy server.** On the public
  ntfy.sh server, anyone who guesses your topic's name can read your alarms,
  and Helmcentral never sends a security alarm's picture there. The page sets
  up a private server on the computer Helmcentral runs on, with accounts for
  Helmcentral and your phone, and reaches it over Tailscale when you're away.
  See [Run your own ntfy server](docs/how-to/run-your-own-ntfy-server.md).

- **The forecast page shows the tide calibration too.** While you're anchored or
  moored, today's Tide chart has the same **Calibration** line as the Depth &
  Tide tile, so you can see how the tide where you lie differs from the tide
  station. The curve and the highs and lows are still the station's prediction.

### Fixed

- **Indicator lamps and gauges now work with switches that report true or
  false.** Some switches report 1 or 0 and others report true or false. An
  indicator lamp or gauge on a true or false switch showed `--`, as if there
  was no reading. Lamps now show On or Off, and gauges show 1 or 0.

- **Holding Enter on a tank no longer starts its pump.** On a keyboard, holding
  Enter on a tank in the Tanks tile opened the pump's controls and then pressed
  **Start**. Now it only opens the controls.

- **A token pasted with a new ntfy server is kept.** Setting a new ntfy
  **Server** and pasting its **Access token** in the same save used to lose
  the token, so **Send Test** failed with "ntfy returned status 403" until you
  pasted it again and saved a second time. One save now keeps it. The same
  goes for an SMTP password entered with a new host or username. Changing the
  server without entering a token still clears the old one, so a new server
  never receives a token meant for the last.

- **Your dashboard pages are no longer lost if their file can't be read.** If
  the file was damaged or locked when Helmcentral started, it could be replaced
  with a single default page or an empty one, and every page, wall display and
  indicator ribbon you had set up was gone. Helmcentral now leaves the file
  alone, says on screen that it couldn't be read and refuses changes until you
  fix the file and restart. The rest keeps running, but alarms set on dashboard
  gauges are off until then. See
  [Where Helmcentral keeps its state](docs/reference/configuration.md#dashboard-pages-file).

## [0.73.0] - 2026-12-25

### Added

- **Helmcentral can be the boat's security alarm.** If you have a Dahua camera
  recorder that detects people, Helmcentral can now tell your phone when a camera
  sees someone, with a picture, and without the camera maker's app or cloud. Set
  the alarm to **Off**, **Aboard** or **Away** at the top of the Alarms page. You
  need a PIN to turn it off or to acknowledge a security alarm. The alerts go out
  by ntfy, and the pictures only ever go to your own ntfy server. It also tells
  you when the recorder stops answering while the alarm is on. Set it up in
  Settings → Security alarm.
- **The tide calibration now works at a berth, and the Depth & Tide tile shows
  it.** Helmcentral used to learn how the tide runs at your spot only while an
  anchor watch was set. Now it also learns whenever the boat is anchored or moored
  with no watch. The tile gets the same **Calibration** line the Anchor Watch page
  has, such as **83% of range · 8 min earlier · 12 h of readings**, or **in
  progress** with a ready time while it's still learning. Mate quotes the
  calibrated low water at a berth too. A stay carries on while the boat stays
  within 100 m and the last reading is under an hour old, and starts again
  otherwise. The calibration still needs the low-water clearance in Settings →
  Anchor Watch before it calls itself ready, at a berth as well as at anchor. The
  Anchor Watch map tint still follows the watch only. To fit the line, the
  Depth & Tide tile's smallest height at wider sizes is 20 px taller.
- **Mate can connect equipment to what the boat reports.** Ask Mate to set up a
  pump, and its card now gives the pump its switch as well as its tank, so one
  tap on **Apply** makes it ready to run from the Tanks tile. Before, Mate made
  the item but left the switch for you to find. Mate only picks switches and
  senders the boat reports, and it doesn't take one that another item already
  has. Giving a pump its switch doesn't start it.
- **A new help page shows how to reach embed tiles away from the boat.** A tile
  set to a boat address goes blank once you leave, and a plain `http://`
  address stays blank whenever you open Helmcentral over `https://`. The page sets the
  device up with `tailscale serve`, so one `https://` address works aboard and
  away. It also shows how to check that the page stays on the boat's network
  when you're aboard. See [Reach embed tiles away from the
  boat](docs/how-to/reach-embed-tiles-away-from-the-boat.md).

### Fixed

- **A pump's page says what it's really missing.** A pump with its tank but no
  switch used to say it needed both. The Pump section now lists only what's
  missing, and the panel above it says Start appears once the pump is saved
  with its switch and its tank.
- **New engines watch for unusual readings straight away.** An engine or other
  item created with its source used to wait until its next save or a restart
  before Helmcentral watched it for unusual readings.

## [0.72.0] - 2026-12-17

### Breaking

- **Choose another document model if OpenRouter has retired yours.** If you've
  ever saved anything in Settings, your box keeps its old model, google/gemini-2.5-flash,
  which OpenRouter no longer serves. Open Settings → Mate → Document indexing and
  choose another, then reindex any documents that failed. The default is now
  google/gemini-3.1-flash-lite, and Mate says on the photo when OpenRouter can't
  run the model instead of trying again.
- **Reindex the PDFs you've already filed from a web browser, Word or an
  accounting tool.** Helmcentral couldn't read the text in many of them, and they
  stay that way until you reindex them once. It's free with Mate off. Switch off
  **Enable Mate** in Settings → Mate, tick those PDFs in Documents and tap
  **Reindex…**. When they're indexed, switch Mate back on. Leave out scans and
  photos, because reindexing those with Mate off takes away text Mate read from
  them. If you leave Mate on, every PDF you reindex goes to OpenRouter to be
  read, at about $0.002 a page. Summaries and tags Mate wrote before stay as they
  were if you reindex with Mate off.
- **Assign the generator's AC meter to the generator item.** The **Generator AC
  input** choice under Settings > SignalK > Roles is gone, because an AC meter
  now belongs to an item. Your old choice is ignored, and Helmcentral says so in
  the log at start-up. Open Settings > SignalK > Discovery, find the meter under
  **AC meters**, choose **Assign to item** and pick the generator item. Until you
  do, the Generator tile shows no power figure and says "<generator name> has no
  AC meter". That isn't a gap in the Setup list, because a generator can be
  without one. Saving the Roles page drops the old choice from your settings.
- **Choose the solar chargers for hot water again.** The heater now watches
  solar charger equipment items, not GX ids. Your old list is ignored, and
  Helmcentral says so in the log at start-up. Until you choose them, the heater
  doesn't count spare solar. If the controllers aren't equipment items yet, make
  them items under Settings > SignalK > Discovery, then tick them under
  Settings > Hot water. If a watched item loses its solar source, the heater
  stops counting spare solar and an alarm names the item. Deleting a watched
  item takes it off the list.
- **On a Mac, Helmcentral now needs macOS 13 or newer.** If yours is on an older
  version, update macOS before you install this release.
- **Choose the item again on alarms for equipment, and on the house bank's
  state-of-charge band.** An alarm now watches one reading of a piece of
  equipment, of a role such as the house bank, or of the vessel, so it stays
  with the right tank or engine when you swap sources. Alarms on depth, wind and
  weather carry over as they were. Alarms on a battery, tank, engine or other
  equipment source keep working on the path they had, but they're marked **Choose
  its item** in the Alarms rules list. Open each one, set **Watches** to the
  equipment, and save. The old tick box "Follow the house bank's state of
  charge" is gone. The house bank's bands keep working on the path they had when
  you upgraded, but they no longer follow a change of house bank. To make them
  follow it, open each band, set **Watches** to **House bank** and **Reading**
  to `capacity.stateOfCharge`, and save. Do the bands before you change anything on
  the battery's own page. Saving that page ties them to that one battery and takes
  the **Choose its item** mark off, so they'd look finished. If that has happened,
  open them and change **Watches** all the same.
- **Removing equipment now deletes its alarms when it has no source left.** When
  you remove equipment that still has a source, its alarms go back to the vessel.
  When it has none, for example the tank that gave its source to another, they
  are deleted. The list of what depends on the equipment names them before you
  confirm.

### Added

- **Start and stop a tank's pump from the Tanks tile.** Make the pump an
  equipment item of the new kind **Pump**, give it its switch, and set **Part
  of** to the tank it empties. Tap the tank's row to open **Start** and **Stop**.
  The row says PUMPING while the pump draws current. Helmcentral stops every pump
  you start after 2 minutes, or the **Stop after** time you set on the pump, from
  10 seconds to 10 minutes, even with the screen closed. It also switches the
  pump off if it draws no current for 8 seconds. If the pump doesn't stop, you
  get a "Pump Still On" alarm and Helmcentral keeps trying. The panel lists
  recent runs with the tank's level before and after. Start doesn't ask you to
  confirm, so check the seacock first. Stay beside the pump's own switch the
  first time you try it.
- **Log a service from an invoice in the Inbox.** Mark the invoice, a PDF or
  photos of the paper, and tap **Log a service**. Pick the equipment item and
  the **Add log entry** form opens with **Kind** set to **Maintenance**. When
  you save, the marked files go onto the entry and leave the Inbox. If you
  cancel, nothing is sent. Mate can read a PDF invoice and fill in the form for
  you, as the next entry describes. Without Mate, you type in the date, who and
  the cost.
- **Mate can read an invoice PDF and fill in the service log form.** With Mate
  set up, tapping **Log a service** on a PDF that has text starts a read. The
  equipment picker shows what the invoice names, such as "Yanmar 4JH57", in its
  search box, and you still pick the item. The form opens at once and fills in
  the date, who, the cost, the currency and a description when Mate answers. It
  only fills fields you haven't touched, marks each as from the invoice, and
  saves nothing until you tap **Save**. Only the text of the PDF is sent for this.
  On the boat, every number of six or more digits that isn't a date or an amount
  with its cents is removed first, so Mate doesn't see account, card, invoice,
  ABN or phone numbers, and IBANs and SWIFT codes go too. A whole-dollar total
  of six digits, or a row of whole-dollar amounts, goes with them, so type the
  cost yourself. The removal is best effort: details written without digits, such
  as a PayID email or a bank's name, or a number split over two lines or by
  letters, can still get through, so look at an invoice with unusual payment
  details before you use it. A very long invoice is cut, and the form says when
  Mate only read the first part. Photos, scanned PDFs or a PDF Helmcentral can't
  read reliably aren't sent for this, and the form says so. Saving is different: the
  invoice is also filed in Documents, and with Mate on, Documents sends
  its contents to OpenRouter to be read, numbers and all, photos and scans
  included. Switching Mate off first only holds that back: when Mate is on again,
  the invoice's text is sent so that search can find it. To keep an invoice on the
  boat for good, log the service by hand and don't attach the invoice. The equipment list never leaves the boat. With Mate off, nothing is asked and
  the form works as before.
- **A service log entry can hold a PDF as well as photos.** Add one from the
  entry's own photo strip, or from the Inbox. It shows as a file tile that opens
  in Documents. Removing a photo or a PDF from an entry, or deleting the entry,
  leaves the file in Documents.
- **An item can hold one source of each kind, so a MultiPlus is one item with
  its charger and its inverter.** Open the item in Inventory and use **Add a
  source** under **SignalK sources**. It offers every kind the item doesn't hold
  yet, and each source has its own row. Choose the same MultiPlus item for both
  **Shore charger** and **Inverter** under Roles. An item reads the source of
  its own kind: a MultiPlus set to the Inverter kind reads its inverter, and you
  can choose the charger on a tile or alarm. An item of kind Other that holds
  two kinds reads them in the order the Add a source list gives. Your two existing items keep working as they are. To join
  them, add the charger source to the inverter item and delete the empty item.
- **A generator can hold the relay the GX starts it with.** On the generator
  item, **Add a source** offers **Switch**. Helmcentral reads that relay and never
  switches it, because the GX generator service owns it, and the hot water
  heater can't use it. A start from the panel or the generator's own button shows
  through the AC meter, as before.
- **A gauge or lamp on an item can show any of its sources.** In the **Reading**
  list of a gauge group, an engine cluster slot or a lamp strip, each other
  source the item holds has its own heading, such as the generator's **AC
  meter**. Choose the AC meter's real power and the generator's gauge shows it.
  Tiles you've already set up read the item's own source as before. If you take
  the source off the item, the gauge or lamp shows a dash.
- **A part that runs with its item stays quiet while the item is off.** An
  alternator that's part of an engine no longer raises "Silent" when the engine
  is switched off, and your own alarm rules on its readings read as off too, as
  an engine's do. While the engine runs, the alternator goes on alarm about three
  minutes after its last reading (120 seconds of silence, then the usual 60
  second wait), counted from the engine's start if that's later, and the card
  says "Port alternator has stopped
  sending while Port engine is running". The same goes for a generator and
  anything that runs only with it. If Helmcentral can't tell whether the item
  runs, the part is watched as before. A profile says it with `runs_with_item`.
  The generic Alternator profile has it set to `true`, and Helmcentral adds it
  to your copy once, the first time it starts, if it's missing. It never touches
  a value you've set, and a field you delete later stays deleted. A watermaker that runs only with the generator needs its own Other
  profile with `"runs_with_item": true`.
- **An alarm says which item it is on.** Under the alarm's title, the card
  names the equipment item the alarm is about and the larger item that item is
  part of, such as "Port starter battery · Port engine". If the title already
  starts with the item's name, as in "Fuel starboard Low", the line gives only
  the larger item, or nothing when there isn't one. This covers alarms you set
  on an item or on a role such as the house bank, tank alarms, engine anomaly
  alarms and the bands of an item's gauge. Hot water, anchor, collision and
  forecast alarms, a band set on a tile with no item, and messages from other
  instruments on the network show no line yet.
- **Save a note as a PDF.** **Export PDF**, next to **Edit** on a note, lays it
  out for paper and opens the print sheet, where you choose **Save as PDF** or a
  printer. A checklist prints as plain tick boxes, in two columns when it's long.
- **Rename a manual's sections and chapters.** Each line in a manual's table of
  contents now has a menu with **Rename**, and **Details…** for a section.
  Before, a section filed in a manual couldn't be renamed at all.
- **Say what an item is part of.** An equipment item now has a **Part of**
  choice in the Organisation section, so you can say that a starter battery sits
  inside its engine. The larger item lists its parts, each one a link to its
  page. Part of means physically inside: it doesn't say what powers what. If you
  delete the larger item, its parts stay as items of their own, and the delete
  confirmation names them first. Mate can set it too. A heater with no switch of
  its own is still refused as the hot water heater, and the message now says why:
  a heater on a shared circuit can't be controlled, so give it a switch of its
  own.
- **The Hot Water tile shows the tank temperature.** If you've assigned a
  temperature sensor to the heater item, the tile shows a line such as "Tank 58
  °C" in your units, or "Tank --" when the sensor has nothing to say. If the
  sensor stops reporting, you get the heater's "Temperature Sensor Silent" alarm.
  The heater carries on as before, because the temperature never decides
  anything. A boat with no sensor sees no line and no alarm, and Settings > Hot
  water shows which sensor is assigned.
- **Assign a temperature sensor to an item.** A temperature sensor on a GX input,
  such as one in the hot water tank, now shows up in Settings > SignalK >
  Discovery under **Temperature sensors**, with its live reading. Choose **Assign
  to item** and pick your heater item or one of kind Other. An item keeps its own
  source when you assign it a sensor, and **Add a source** on its page offers
  **Temperature sensor** beside the AC meter. If you have no heater item yet,
  make that first. Adding or taking off a sensor on the heater item doesn't
  need an admin, because the switch itself is untouched.
- **An item can hold an AC meter as well as its own source.** The generator's
  Power on the Generator tile now comes from the AC meter on the generator item.
  On an item's page, **SignalK sources** has a row for each source, and **Add a
  source** puts an AC meter beside the item's own source. A swap or a move
  works on one source at a time, and the message in the Save bar names it, for
  example "Move electrical.ac.1 from Shore meter. Shore meter will have no AC
  meter." An alarm on an item that holds two sources asks which one it watches,
  and the Watches list shows "Generator · AC meter".
- **The Vessel now appears in Inventory as an item of its own.** It stands for
  the boat itself and holds every reading no other item owns, such as depth and
  wind. Open it to rename it to your boat's name, then attach hull documents and
  maintenance to it like any other item. It can't be deleted, and it owns no
  SignalK source.

### Changed

- **The rain nowcast sits at the bottom of Current Conditions.** On a tall
  tile, the next hour's rain no longer floats under the readings with empty
  space below it.
- **A gauge's alarm names the item that holds its path.** When you pick a path
  for a gauge yourself, such as a tank's level, and you set a zone that raises an
  alarm, the alarm card now names the equipment item that holds that path's
  source, and the item's page lists the alarm. Nothing you saved changes. If you
  give the source to another item, the alarm moves with it. A path no item holds
  still gives an alarm with no item named.
- **A part's gauges show a dash, not STALE, while its item is off.** An
  alternator that's part of a switched-off engine now shows a dash on its
  gauges, gauge groups and lamps once its reading is more than two minutes old,
  as the engine's own gauges already do. A temperature sensor you've given to
  the alternator follows it. A reading that's still arriving keeps showing, the
  Alternator tile isn't changed, and nothing changes when the engine runs or
  Helmcentral can't tell whether it does.
- **Equipment gets its own "Silent" alarms.** When a source an item holds stops
  sending, you get an alarm on that item, such as "Diesel tank Silent", "Port
  engine Silent" or "Generator AC Meter Silent". It says "Diesel tank has stopped
  sending", or "Some of Diesel tank's readings have stopped" when another device
  under the same source is still sending. The card keeps an **Ignore** button for
  the silent device. A sensor that is still connected but sends no value raises
  no alarm, whether it's a tank sender or the heater's temperature sensor. When a gateway that serves several items
  dies, each item has its own alarm. The shared "Instruments Silent" card now
  lists only the devices no item holds. When a device goes quiet is judged as
  before: it isn't reported when the engines were switched off, when shore power
  was lost, or when you've ignored it. The new alarms wait 60 seconds, aren't in
  the rules list and can't be edited.
- **The hot water heater's temperature sensor alarm is the general one.** A
  quiet sensor raises "Hot water heater Temperature Sensor Silent" after 60
  seconds, in place of the "Hot Water Temperature Missing" alarm that waited 30.
  The tile still shows "Tank --" while the sensor has nothing to say. A sensor
  that is still connected but sends no value raises no alarm; the tile shows a
  dash.
- **Hot water alarms name the heater.** Every hot water alarm now says which item
  it is on, and the larger item that item is part of.
- **Saving a note happens at the top of the screen.** When you edit a note,
  **Save** and **Discard** now appear at the top as soon as you change
  something, the same as on every other page you edit. They used to sit under
  the text, so a long checklist meant scrolling to the end to save. In the
  Documents viewer they sit in the viewer's own row of buttons. The note's
  **Title** now sits above the text while you edit, so you can rename it in the
  same edit. Picking another section or leaving with changes unsaved now asks
  first, where before the changes were dropped.
- **A circuit can't be the hot water heater.** Switching a circuit switches
  everything on it, so Helmcentral now refuses a Circuit item as the heater and
  leaves circuits out of the switch list. If your heater's item is changed to a
  circuit later, Helmcentral stops sending it commands, raises a "Hot Water
  Heater On A Circuit" alarm and shows the tile as unavailable. Change the item
  back, or choose a switch of its own.
- **A pump can't be the hot water heater.** The heater can stay on for hours, and
  a pump left running that long can burn out. Helmcentral now refuses a Pump item
  as the heater, leaves pumps out of the switch list and won't let you change the
  heater's item to a pump.
- **Equipment sources move to new storage on the first start.** Helmcentral
  copies each item's source across by itself, so you've nothing to do and every
  mapping stays as it was. If it can't read an item's source, start-up stops and
  the log names the item. Clear or fix that item's source as the log says, then
  restart.
- **Equipment has a kind, and each kind has a built-in generic profile.** The
  kinds are engine, alternator, generator, battery, heater, tank, solar charger,
  charger, inverter, circuit, pump and other. Items you made without a profile show as
  Other until you choose their kind, and the item's page suggests one from what
  it reports, for example "Reports as a battery: make it a Battery". Nothing
  stops working. The old Profile choice is now two: **Kind**, then **Make and
  model**. Choosing a kind puts the item back on that kind's generic profile,
  and the page asks you to confirm any service jobs that go. You can edit a
  generic profile in Inventory, Profiles, but you can't delete it. Items you
  create from Settings, SignalK start on their kind's generic profile.

### Fixed

- **Text in PDFs from web browsers, Word and accounting tools is now read
  properly.** Documents used to store many of these as unreadable codes, so a
  search never found the words inside them and Mate's summary had nothing to go
  on. Every PDF you upload from now on is read as it was written, and one whose
  text can't be read is treated as a scan. For the ones you've already filed,
  see **Breaking**.
- **Several ways a damaged or deliberately crafted PDF could hang or crash
  Helmcentral are closed.** The file is refused with an error, and the alarms
  keep running. This doesn't cover every crafted file. Text that a PDF splits
  between parts of a page, or places beside a picture, is no longer lost.

## [0.71.0] - 2026-12-04

### Breaking

- **The hot water heater's relay and solar chargers moved to Settings, Hot
  water.** They used to sit under Settings, SignalK, Roles. Now you choose
  them in the hot water form, with the timings, or with **Set up** on the Hot
  Water tile. The Roles page no longer shows them and saving it leaves them
  alone. Your solar chargers carry over, but the heater's relay doesn't: see the
  next entry.
- **Choose the hot water heater's switch again.** The heater is now an
  equipment item, so it shows in Inventory, Maintenance and Documents, and Mate
  finds it like any other gear. Until you choose its switch the heater is left
  alone and the tile says "Not set up". Open Settings, then Hot water, or press
  **Set up** on the Hot Water tile, and pick the switch under "Hot water heater
  switch". Choosing one from "From the boat" makes the item for you when you save, called "Hot
  water heater", and you can rename it in Inventory. The old relay path is
  ignored, and the log says so when Helmcentral starts. If Helmcentral's own
  record says the heater was on when you upgrade, it switches the old switch off.
  Check that the heater is off after you upgrade. From then on, when you delete
  the heater's item, give the heater another switch or set it back to "Not set",
  Helmcentral sends the old switch an Off even if it looks off already, so it
  isn't left running. If you use that switch for something else, expect it to be
  switched off once. If the Off doesn't work, an alarm says the heater may still
  be on, and Helmcentral keeps trying, even across a restart, until the switch
  is off.
- **The install script now stops if the service file, a drop-in or the state
  folder is not what it expects.** It stops before it downloads anything, and
  the message names the line or folder. It replaces the rest of the service
  file, so what you may need to do is:
  - If you edited `Environment`, `EnvironmentFile`, `User` or `Group` lines
    in `/etc/systemd/system/helmcentral.service`, put `User`, `Group` and
    `SETTINGS_FILE` back as they were, and remove any `EnvironmentFile`, since
    the file the script writes has none. Move other
    `Environment` lines into a drop-in. To change the port, put
    `Environment=PORT=<port>` under `[Service]` in
    `helmcentral.service.d/override.conf` and put `Environment=PORT=8080` back
    in the service file.
  - Remove `ExecStart`, `User`, `Group`, `WorkingDirectory`,
    `EnvironmentFile`, `HELMCENTRAL_STATE_DIR` and `SETTINGS_FILE` settings,
    and an empty `Environment=`, from any drop-in.
  - If the service file runs as `root` and this machine can now create the
    `helmcentral` user, the script stops. If it runs as `helmcentral` on a
    machine with no `useradd` or `adduser`, as v0.70.0 wrote it there, the
    script stops too. Either way the message says what to do: delete the file
    and run the script again with `HELMCENTRAL_PREFIX` and
    `HELMCENTRAL_STATE_DIR` set, or create the user.
  - On Linux the state folder must be new, empty, the one the installed service
    uses, or already Helmcentral's, including a restored backup. Anything else
    stops the script, so use a folder such as `/var/lib/helmcentral`.
  - The program's folder can't be the state folder or inside it. The script
    works out where the folder really is, so a link doesn't get round this. If
    your install is laid out that way, run the script with `HELMCENTRAL_PREFIX`
    set to another folder, such as `/usr/local/bin`. The state folder may be
    inside the program's folder, but not at the program file itself.
  - On Linux, `HELMCENTRAL_PREFIX` must be a full path starting with `/`.
  - The state folder may go through no symbolic link, so give its real path.
    The program's folder may go through links, as `/usr/local` does on Fedora
    Silverblue, as long as it really sits somewhere the service can use.
  - If the service is masked (`systemctl mask`), the script stops and tells you
    to run `systemctl unmask helmcentral` and then run it again.

  [Installing Helmcentral](docs/how-to/install.md) has the details.
- **Export your blog maps again.** A blog map you've already posted still loads
  the old version of the map library, which has a security hole. Open the
  passage, choose **Copy blog embed** and paste the new one over the old one. If
  you've put a page from **Download embed as HTML** somewhere, download it again
  and replace it.

### Security

- **The map library has a security fix.** The maps in Helmcentral, and any blog
  map you export from now on, use MapLibre 5.24.1. It closes a hole that could
  let unsafe text slip past the library's own check on the HTML it shows.

### Added

- **Helmcentral tells you when something new turns up on the boat.** Once the
  first setup is done, a line under the header says "New on the boat" when the
  boat has been reporting a source steadily for 10 minutes and no item owns it.
  The first time, that includes gear already on the boat that has no item.
  Choose **Review** to answer. For a switch it asks what it powers: the hot water
  heater (which makes the item and opens the heater's setup form), something else
  (you name it and it becomes an item), or **Ignore**. The heater answer shows
  only until the heater is set up. Other kinds of source can be
  ignored or given an item from Discovery. Anyone who can write sees the line, but
  only an admin can answer. A switch counts as there for as long as SignalK
  lists it, so a relay you've removed but SignalK still remembers can be offered
  until SignalK restarts. Choose **Ignore** for it.

- **Set up the hot water heater from its tile.** The Hot Water tile now has a
  **Set up** button while the heater isn't set up, and adding a Hot Water tile
  to such a boat opens the same form straight away. The form has the heater's
  switch, the solar chargers to watch and every timing in one place, and you
  save it there. The wall display's tile says where the setting is. If you're
  signed in with write access but aren't an admin, you can look at the form
  and it says only an admin can change it.

- **A passage on your blog can open from a map button.** Tick **Open from a
  map button** in the passage's **Export** menu, and the blog embed shows one
  row with a map icon, the title and the dates. Pressing it opens the map over
  the page and the replay starts straight away. Closing it pauses the replay.
  Nothing for the map is fetched until a reader opens it, so a post with
  several of these stays quick to load. Without the tick, the embed is the
  card it was before.

### Changed

- **Saving the hot water heater's settings is all or nothing.** A save that
  finds a bad timing or a switch SignalK won't take commands for changes
  nothing in the heater's setup, and the message appears under the field it's about.
- **The heater's item keeps its switch, and only an admin can change that.** You
  choose a different switch under Settings, Hot water. The item itself can't lose
  its switch or take a source that isn't a switch: choose another item for the
  heater first. Only an admin can change the item's source or delete the item, in
  Inventory or through Mate.

- **Depth & Tide and Generator can be made shorter when they are wider.** Both
  tiles used to stop at the height their narrowest layout needs, which left
  empty space under the figures on a wide tile. The least height now follows
  the width the tile is drawn at. You can drag a wide tile shorter, down to the
  height its content needs, and it grows again if you narrow it. A new Generator
  tile starts a row taller than before, and one you already have can grow a row
  at some narrow widths, so the timed run and the running timer fit without
  clipping.

### Removed

- **The CZone Switches tile is gone.** It was never tested on a boat, because
  switching CZone circuits through SignalK needs a developer switch turned on
  at the CZone end, so it has been taken out until that can be tried. A page
  that still has the tile loses it the next time Helmcentral starts, and you
  don't need to do anything. Switch CZone circuits from your CZone display. The
  hot water heater is unaffected.

### Fixed

- **Re-running the install script now starts the new version.** It used to
  leave the old program running until the next restart. The script now
  restarts the service, so anchor watch and alarms pause for a few seconds. It
  clears a "failed" mark from an earlier crash first, so a unit that had
  given up still restarts. If the service can't restart, or isn't running
  afterwards, the script says so and stops with an error instead of reporting a
  good install.
- **The install script keeps a custom install and state location.** A location
  set with `HELMCENTRAL_PREFIX` or `HELMCENTRAL_STATE_DIR` now reaches the
  service, and a plain re-run reads the locations from the installed service
  instead of switching to the defaults and an empty state folder. If the
  installed service's file doesn't show a location in the plain form the
  script expects, it stops and asks you to set `HELMCENTRAL_STATE_DIR` or
  `HELMCENTRAL_PREFIX` rather than guessing. The script refuses `/home`,
  `/root`, `/run/user`, `/var/run/user`, `/tmp` and `/var/tmp`, which the
  service can't see, before it changes anything. The report shows the port
  the service really uses.
- **The install script works on Alpine and checks the service's unit before
  installing.** The service user now gets a group of its own, including when
  the user already exists without one, so the state folder can be handed to
  it. A release archive with a damaged service unit is caught before anything
  is installed or created. Pressing Ctrl+C, or a dropped connection, now stops
  the script and cleans up after it.
- **The install script checks the plugin bundle as well as the program.** It
  downloads and verifies both before installing either, and stops if the bundle
  is missing or doesn't match. Releases up to v0.70.0 never listed the bundle, so
  for those it warns that the bundle is unverified and carries on.
- **The install script refuses the older ARMv6 boards.** The Pi 1, Pi Zero,
  Zero W and Compute Module 1 used to get a program that can't run on them. The
  script now says so and stops before downloading.
- **The install script and release notes no longer say there is no login.**
  Helmcentral has a login, but it's off by default. Until you turn it on in
  Settings, Security, anyone on your network can control connected equipment.
  Keep it on a trusted boat network and don't port-forward it, even with login
  on.

## [0.70.0] - 2026-12-02

### Breaking

- **Import your own Overpass server again if it was cropped to a box, and
  refresh the coastline beyond the old edge.** The Overpass server app file
  now imports the whole region. With a crop, nothing warned you when the boat
  sailed past its edge: place names and Mate found nothing there, and the
  offline coastline saved those squares as open water. What to do:
  - If your server imports the whole region, or you never cruise near its
    edge, nothing.
  - Otherwise, import it again with the new file, then remove the coastline
    squares beyond the old edge and download them again. [Run your own
    Overpass server](docs/how-to/run-your-own-overpass-server.md) has the
    steps.

### Added

- **Helmcentral can now run the hot water heater for you.** It switches the
  heater on while shore power is on and when the batteries are charging with
  power to spare, runs it for an hour each morning, and cuts it off if the house
  bank falls to the floor. The Hot Water tile shows whether it's on and why, and
  has **1 h**, **2 h**, **Off** and **Auto** buttons. Nothing happens until you
  choose the heater's relay and the solar chargers to watch under Settings >
  SignalK > Roles. Every time and limit is under Settings > Hot water, which
  only an admin can change. See [Hot water](docs/features/hot-water.md).
- **Mate can explain the hot water heater.** Ask why the hot water is off, or
  whether the heater will come on, and Mate answers from the heater's reason,
  recent changes and settings. It can't switch the heater. It points you to the
  Hot Water tile for that. Outside assistants can read it too once you switch
  it on for their token in Settings > Outside assistants. See
  [Hot water](docs/features/hot-water.md).

### Fixed

- **A refused collision profile stays on your SignalK displays while it
  stands.** Helmcentral cleared its own Collision Profile Not Changed alarm
  from SignalK moments after raising it, so a plotter or buzzer listening on
  SignalK lost it. It now stays until the problem clears.
- **Passage distances now route through narrow rivers and channels, such as
  the Coomera River.** A berth up a river could be told there was no way
  through to open water, even though boats use it every day. Rivers, canals and
  creeks wider than about 23 m now route, kept to the middle. When there's
  still no way through, the message says the only gap may be too narrow.

## [0.69.0] - 2026-11-26

### Breaking

- **Replace your Open-Meteo Marine plugin again if you placed it by hand, so
  the comfort model can match a forecast to the sea it learned from.** The
  plugin's wave forecast now names its model and how to word it. What to do:
  - If you installed Helmcentral with the installer, nothing. It replaces the
    plugin.
  - If you placed `open-meteo-marine.wasm` by hand, copy the one from this
    release's plugin bundle over it. With the old plugin nothing you see today
    changes, and the comfort model says to update the wave plugin when it needs
    the forecast.
- **Replace your Open-Meteo Marine plugin if you placed it by hand, so each
  passage can show the sea it was in.** Helmcentral now asks the plugin for the
  swell and wind waves of the past hours your passages ran through. What to do:
  - If you installed Helmcentral with the installer, nothing. It replaces the
    plugin.
  - If you placed `open-meteo-marine.wasm` by hand, copy the one from this
    release's plugin bundle over it. With the old plugin no passage shows a sea,
    and the log says to install the updated plugin.
  - Helmcentral never fills a past hour from the forecast. An hour it can't fetch
    stays empty, with the reason, and it tries again at the next hourly look.

### Added

- **Mate now quotes each plan leg's comfort and suggested departure exactly as
  the Forecast page shows them.** Before, Mate could name the first Go time
  while the page had picked a calmer one. Now Mate, the outside assistants and
  the reviews Mate writes for alarms and watch reports all pick the departure
  the page picks, and say what it was chosen on. Each leg also comes with the
  same Comfort line the page shows, with the clock times and the stretch of the
  passage each part covers. Mate quotes those words and doesn't guess how the
  sea will feel. A leg with no ETA, such as a boat with no
  engine rpm recorded under way, has no comfort either, and Mate says why.
- **Mate now corrects itself when it gives a plan's leg a comfort the plan
  didn't.** When a draft names both stops of a leg and says the leg is
  Comfortable, Lively or Rough, Helmcentral checks that against what the plan
  gave for that leg. If the plan gave that leg a different comfort, the draft
  is sent back once and Mate answers again from the plan's own Comfort line.
  Sentences that name only one stop, or that say something general about the
  sea, aren't checked. The box under your question shows the step, as "Draft
  sent back: comfort the plan did not give for that leg".
- **You can now mark a solar charger's input so it stops raising impossible
  readings.** Some solar chargers report the panel's voltage under a battery
  number, and 80 volts from the panels looks like an impossible battery. In
  **Settings → SignalK → Discovery**, choose **Mark as charger input** on that
  battery number. Helmcentral then treats it as a charger's input, not a
  battery, and leaves it out of the impossible-reading check and the list of
  banks you can pick. **Unmark charger input** puts it back. A number
  Helmcentral already recognises on its own needs nothing from you.
- **Mate now shows its work under your question.** While Mate works, a small
  box shows what it's thinking, with the section titles the model gave it, and
  keeps scrolling to the newest step. Each run of lookups is one line naming
  what Mate looked up, with a count such as "1 failed" when some didn't go well.
  Tap that line to see each lookup and why one failed. When the answer begins,
  the box folds into one line above it, such as "Thought 12 s · 4 lookups · 3¢".
  Tap the line to see every step and what each round cost. A lookup that failed,
  was cut off by the time limit or was stopped says so. Words Mate wrote before going off to look something up
  move into the box instead of appearing in the answer and disappearing. A draft
  that Helmcentral sent back says why, such as "Draft sent back: shelter at the
  anchorage", and you can read it. A model that keeps its reasoning to itself
  shows "Thinking…" and says so once. A question that fails or that you stop
  stays open, ending with the error or "Stopped". This replaces **Run details**
  and the line of waiting phrases. The cost and the lookup count moved from the
  reply's footer into the line above the answer, so the footer now names the
  model and any cached tokens.
- **You can now choose how hard Mate thinks.** Settings → Mate → Chat has a new
  **Thinking** choice next to the model: Model default, Low, Medium or High.
  Model default leaves it to the model, as before. Low, Medium and High ask the
  model to think that hard before every reply, which is slower and costs more.
  The choice also applies to the reviews Mate writes for watch reports and
  alarms.
- **A leg on a passage plan now says how the ride should feel, hour by hour.**
  Under a leg with a verdict, a new Comfort line reads like "Lively for the first
  2 h: roll, swell 0.6 m 4 s on the port bow. Then Comfortable." A second line gives
  the most snap and pounding on the leg, and a tap shows every hour. It comes
  from how your boat moved in the seas she has recorded and from the passages
  you've rated, so until Helmcentral has learned both the line says "Comfort not
  learned yet" or why it can't judge. A wind wave in sheltered water is cut to the
  fetch where the boat will be that hour, and a swell inside enclosed water isn't
  judged. An hour Helmcentral can't judge says why and is never shown as
  Comfortable. A sea rougher or steeper than anything you've recorded says so. The
  word has no Go or No-Go colour, and Go, Marginal and No-Go are unchanged.
- **The passage page now says what Helmcentral has learned about how your boat
  answers the sea.** Under the Felt line, one new line reads like "Comfort
  model: sway learned from 12 passages (skill 0.42); snap and pounding not yet:
  needs 5 passages with 10 Hz motion, has 1." Helmcentral learns from your
  recorded passages and the sea each spell was in, and trusts sway, snap or
  pounding only once it has enough passages and guesses better than a fixed
  figure would. The line also says when passages are still waiting for their
  figures to be worked out, and when new sea hours are waiting for the wave
  plugin. Sea hours stored by an earlier release didn't keep the model's combined
  wave height, so Helmcentral fetches them again over the following hourly looks,
  within the same limits as any other hour. Until an hour is fetched again, a
  spell with no swell or wind wave says the plugin gave no split, and is never
  shown as a calm sea. Nothing on a plan changes yet.
- **A passage's wind wave is now checked against the shore, so sheltered water
  stops reading rough.** The wave model can't see a bay or a river, so it gave
  wind waves several times higher than the boat felt. Helmcentral now estimates
  how far the wind ran over water before it reached you, using the shore held in
  Offline coastline, and holds the wind wave to what that distance allows. The
  label then reads like "wind wave 0.3 m 2 s on the port bow (fetch-limited from
  0.9 m 5 s: 3.1 nm fetch in 14 kn)", and names only what was lowered. A wave
  under the limit, or in open water, is left as it was and says so. When
  Helmcentral can't check a spell, because Offline coastline is off, a square
  hasn't downloaded or the boat recorded no wind, it shows the model's figure and
  says "not checked against fetch" with the reason. Swell in a bay the shore
  closes round is marked "not judged in enclosed water", and swell Helmcentral
  can't judge for want of the shore says "not checked for enclosed water" with
  the reason. Helmcentral works the shore out during its hourly look at the sea,
  so a passage's checks appear within the next hourly look, and until then a
  spell says "not worked out yet". Passages you've already recorded are worked
  out again when Helmcentral starts, so nothing needs doing. Nothing is rated or
  ranked from this yet.

- **Each spell of a passage now shows the sea it was in.** The replay strip's
  label for a spell names the swell and the wind wave with their height, period
  and which way they came from relative to your heading, such as "Sea: swell
  0.8 m 9 s on the port beam, wind wave 0.6 m 4 s on the port bow". The Felt
  line adds one line for the whole passage: the largest swell and wind wave and
  when each was. Directions use the same words Mate does, such as "ahead",
  "on the starboard bow" and "astern". When there's no sea for a spell, it says
  why, such as "GFS-Wave has no value at this cell.", that Open-Meteo wouldn't
  give that date, or that the hour hasn't been fetched yet. Helmcentral waits
  until an hour is 12 hours old, because the model keeps adjusting its figures
  for about that long. It then looks over every passage once an hour, and when it
  starts, and fetches the sea for the hours that have none. So a passage's sea
  shows up about 12 hours after the hour it covers, within the next hourly look,
  and that includes a passage you split, merge, trim or import. Each spell takes
  the model's figure for the hour nearest its middle. Helmcentral keeps the sea
  so it can learn from it later without asking Open-Meteo for old data again.
  When only some spells have a sea, the Felt line says how many don't, such as
  "(no sea for 3 of 12 spells)". A date Open-Meteo refuses is not asked again.
  One it couldn't answer is tried at the next hourly look. Nothing is rated or
  ranked from it yet.

- **A passage now records how much the boat rolled, pitched and heaved.** Under
  "How it went" the passage page shows the biggest roll, pitch and heave, such
  as "Max roll 14°, pitch 6°, heave 0.8 m", to help you choose the score. The
  maximum speed, the strongest gust and each of those motion figures is a
  button that jumps the replay to the moment it happened. Motion is only
  recorded from this version on, so earlier passages say "Motion not recorded
  for this passage".
- **Passages now record more about how the boat was running.** Each position
  also notes heading, true wind angle, speed through the water, the average
  engine speed and how the boat moved, including how sharply she rolled and
  how hard she pounded. Helmcentral opens a second connection to SignalK for
  the motion, so it can hear the attitude sensor every time it sends. Nothing
  shows on screen yet.
- **Older passages get their sway back from InfluxDB.** If InfluxDB is set up,
  Helmcentral goes through the positions logged before this release, as far back
  as the InfluxDB history goes, and fills in how much the boat rolled and pitched
  and how much she heaved, plus heading, wind angle, speed through the water and
  engine speed where InfluxDB has them. It keeps going on each start until every
  one of those positions has been tried, then stops. How fast she rolled, how
  sharply the roll changed and pounding can't be recovered from history, because
  InfluxDB keeps about one reading a second, so they stay empty on those
  passages. Nothing recorded live is changed, and a gap after this release stays
  empty. Without InfluxDB nothing happens.
- **Enter your helm height to get the sideways push felt at the helm.** Under
  **Settings → Vessel → Particulars**, **Helm height above the waterline (m)**
  turns how sharply the boat rolled into the sideways push at the helm, in g.
  It's blank until you fill it in, and with it blank there's no figure. Change
  it and every passage, old ones too, uses the new height. The passage page
  shows it as the snap on the Felt line.
- **Settings → SignalK shows how fast the attitude sensor was sending.** The new
  **Motion feed** line gives the attitude and heave rates from the last position
  Helmcentral recorded and how long ago that was, like "attitude 10 Hz (12 s
  ago)". Below 8 times a second it says that roll sharpness and pounding aren't
  being recorded. If the feed has never connected, has gone quiet, or sends
  timestamps Helmcentral can't use, it says why.

- **A passage now says how it felt.** Under **How it went**, a new **Felt**
  line gives the passage a word, **Comfortable**, **Lively** or **Rough**,
  beside your own rating, with the figure in degrees, the snap and the pounding.
  Snap is the sideways push at the helm, or the roll acceleration until you
  enter your helm height. Snap and pounding are buttons that jump the replay to
  the moment they happened. Helmcentral learns the words from the passages you've
  rated on this boat. Until three are rated, in two neighbouring ratings, the
  line says "Not learned yet". **Rough** only appears once you've rated a
  passage **Shouldn't have gone**. Your rating is never changed. A passage with no
  motion, or recorded before the fast motion feed, says why instead of showing a
  number, and each of the felt figure, the snap and the pounding gives its own
  reason. Earlier passages are worked out again when Helmcentral starts, after it
  has filled in motion from InfluxDB history.
- **The replay has a thin strip showing how each stretch felt.** It runs along the
  slider, one stretch for every 15 minutes under way, coloured green, amber or
  red for Comfortable, Lively or Rough, and grey until the words are learned. Tap
  a stretch to jump the replay to it. On a phone a tap between two narrow
  stretches jumps to the nearest.
- **The passages list has a Felt column.** It shows the word for how each passage
  felt, or the figure in degrees until the words are learned.

### Changed

- **Mate now times a passage on the same learned cruise pace as your passage
  plans, and says how.** Before, Mate worked the time out from the speed your log
  recorded, so its answer could differ from the plan's. Now it uses your boat's
  cruise pace and quotes the same words the plan shows, such as "Cruise 7.4 kn.".
  If you give a speed, Mate uses yours and says so. The fuel still comes from your
  logged fuel use, read at the rpm of that cruise pace, and every hour is charged
  at that burn, slow water included. If the speeds your log covers don't reach
  that rpm, or a speed you give, Mate gives no fuel figure and says so. If no
  engine rpm has been recorded under way, Mate gives no time and says "No ETA: no
  engine rpm recorded under way". It doesn't guess a time from some other speed.
  The distance still shows. Without InfluxDB you now get the time with no fuel
  figure, and Mate says why.
- **On a passage plan, the arrival now includes the modelled current.** Each
  stretch of open water is timed at your cruise speed plus the current along
  your course when you get there, so leaving a quarter of an hour later can move
  the arrival by more or less than a quarter of an hour. A fair current lets you
  leave later and still arrive in daylight, and a foul one makes you leave
  earlier. The line under the times now says what the current did, for example
  "Cruise 10.1 kn, current against you 0.4 kn, current not modelled for 2 nm, 5
  min in slow water." Slow water takes no current, and a stretch the model has no
  current for is timed at cruise speed. Two things now leave a leg with no
  arrival: the current couldn't be read ("No ETA: the modelled current could not
  be read", or a leg too long for one request to the model, or no wave plugin to
  bring the current), or the current against you leaves the boat under 0.5 kn
  somewhere on the leg. A suggested time with either is left out, and a time you set or the
  leg you're on says "No ETA". Every leg with a time has its arrival worked out
  with the current, even when it has no verdict because your passage limits aren't
  set. A suggested leg that can't read the current says so before it looks for a
  daylight window. When every time ahead is out, the note names the most common
  reason. A row with no time or no arrival shows no hours or speed. A run the
  current stretches past a day gets the overnight note. The slips on the plan now
  use the same arrivals.
- **On a passage plan, the leg you're on now gets its arrival time from where
  the boat is, and the Current figure is one average over the open water.** The
  arrival for the leg under way is worked out from your latest recorded
  position, found on the route, with the rest of the route timed from the time
  of that position. The row shows when the boat left and that arrival, with no
  suggested departure and no new verdict. It no longer depends on the departure
  time you set, so a leg you left without setting one has an arrival too. If
  the latest position is more than 15 minutes old or is more than a mile off the
  route, the leg says "No ETA" and why, rather than
  timing from the wrong place. The Current cell now
  shows one figure for the leg: the model's current along your course, averaged
  by distance over the open water, each stretch read for the time you'd be
  there. Berths and fairways are left out, and so is a stretch the model has no
  figure for. A leg the model covers only in part now shows its figure, where
  the cell used to show a dash when under half the leg was covered. The arrival
  doesn't use the current yet. Nothing needs doing on upgrade.
- **A passage plan's arrival time now uses the speed your boat makes at its
  usual cruising revs, and slows for water where it has been seen crawling.**
  Helmcentral learns your cruising revs and speed from your recorded passages,
  and runs a leg at that speed except through a berth, a fairway or a lock where
  the record shows you slow. Under the times, a line says what it used, such as
  "Cruise 10.3 kn, 40 min in slow water." The old figure was one average for every
  leg, which put arrivals out at both harbour ends. The ETA needs engine revs on
  your recorded passages, with 2 hours at cruising revs over 3 passages. A boat
  that has only sailed, or whose passages have no revs, now shows "No ETA" with
  the reason, where it showed an arrival before. Nothing needs doing to keep the
  rest of the plan. To get the ETA back, record a passage under engine with the
  engine feed on. The current isn't in the arrival yet.
- **The Solar tile shows one bar split by array instead of a card for each.**
  Each array's slice of the bar is its share of today's yield, and an array that
  has gone quiet shows as a hatched slice. Under the bar, a line reads "4 arrays
  · no faults", or names an array with a controller error or one that has gone
  quiet, for example "Array 290 · error 38". Tap the bar to see each array's
  power now, yield today and yesterday, and mode. The tile now fits in five rows
  instead of six, though a wall page still needs six. A Solar tile already on a
  page keeps its height until you drag it shorter in layout edit mode. On a
  narrow tile the four figures sit one to a row instead of running out of their
  boxes.

- **The words Mate writes while it looks things up no longer show up in the
  answer and then disappear.** When Mate says "Let me check the tide" and goes
  off to look, those words used to appear as if they were the answer and vanish
  a second later. Mate now holds its first paragraph back until it knows
  whether it's the answer, so a long answer starts a moment later than before and
  a short one appears whole. A draft Mate sends back for a second look is still
  removed from the answer area, as before. Nothing to do on upgrade.
- **A suggested departure on a passage plan now goes to the calmest ride, then
  the fairest stream.** Among the Go times for a leg, or the Marginal ones when
  none is Go, Helmcentral works out how each would feel and picks the time whose
  roughest hour is the calmest, with the fewest whole hours in it. The stream
  settles a tie. A small line under the suggested time says why it was chosen,
  for example "Chosen for comfort: Lively for 1 h instead of 3 h." When some
  times couldn't be judged, the line says how many. When comfort can't rank the
  times, because it isn't learned yet, the wave forecast can't be judged yet or
  the check took too long, the line says so and the time with the fairest
  stream stands. Go, Marginal and No-Go don't change, a time you set is never
  moved, and Mate's suggested departures still go by the stream alone.
- **The engine cluster's fuel gauge is easier to read.** The percentage for
  each tank sits under its arc, and the total shows with its capacity below it.
  The scale is now labelled every 20 percent. On the instrument skin the fills
  are bright near-white with a soft glow. On every other theme a healthy fill is
  one flat colour instead of the old gradient.
- **The passage page's figures are tidier.** The wind tile says it's the mean
  wind, fuel burned shows the fuel per nautical mile, the house battery tile is
  left out when the battery stayed within 5 points, and distances read "nm"
  to match "kn". The heading's second line is now the day and time the passage
  ran in the boat's own time. The score you pick under How it went is now
  clearly filled in.
- **Tapping a sign on a passage's map or slider no longer opens the editor.**
  It moves the replay to that sign and, if the sign has a photo, shows a small
  thumbnail beside the boat instead of a large card over the route. Tap the
  thumbnail to see the photo full size. To edit a sign, press **Signs** first,
  then pick the sign there. Nothing to do on upgrade.
- **A passage's map now fits the route snugly.** The map opens with the whole
  route framed with a small margin, where a short passage used to fill a small
  part of it. With the **Overview map** on, the route is framed clear of it.
- **A sign's title can run to two lines.** A long title on a photo card is no
  longer cut off after one line.
- **The replay time shows its zone only when it's different.** A time such as
  "17 Nov 5.05 AM" is in the boat's own zone. The label, such as UTC+10, now
  appears only when the passage was sailed in another zone.
- **The replay length list now has a label.** It reads **Replay length** beside
  the list.

### Fixed

- **A Mate lookup that times out on its own now shows as failed, with the
  reason.** Before, it showed as cut short, as if Mate had run out of time.
- **Settings → Logs no longer fills with a repeated SignalK warning about
  boats' AIS details.** The same warning came in every few seconds and pushed
  everything else out, so the log only reached back a few minutes. It now
  appears only now and then, and the log covers hours again.
- **The bar across the bottom of a passage's map is readable again.** The map
  credit showed as white text on a white bar, so it looked empty. It's now
  white text on a dark pill, and folds down to its small icon when the map has
  loaded.
- **A narrow Depth & Tide tile keeps its readings inside the tile.** On a
  narrow tile the 3h trend gives way to the depth, and High and Low sit one
  over the other instead of the Low time running past the edge. The tile is
  now at least 3 columns wide and 8 rows tall. A Depth & Tide tile saved
  shorter than 8 rows grows to 8 by itself, and the one in Mate's answers is a
  row taller.
- **A narrow Battery & Power, Alternator, Generator or Hot Water tile no longer
  runs its figures out of their boxes.** When the tile is narrow, the figures
  sit one to a row, and the Hot Water buttons sit two by two. On a narrow
  Alternator tile, amps, volts and temperature become lines under the output.
- **Battery & Power, Alternator, Generator and Hot Water can no longer be made
  too short to show everything.** Each tile's smallest size now holds its
  tallest content: 10 rows for Battery & Power, 7 for Alternator, 7 for
  Generator, and 4 rows by 3 columns for Hot Water. A tile already saved
  shorter grows to that size by itself, and the tiles under it move down.

## [0.68.0] - 2026-11-19

### Breaking

- **On a systemd install, copy over the new `helmcentral.service`.** The
  updated service file keeps retrying any failed start every 5 seconds for
  about eleven minutes. That gives a fault that clears slowly, such as the data
  disk mounting late after a power cut, time to clear. If starts keep failing
  quickly after that, it gives up and `systemctl status helmcentral` shows it
  as failed. The old file never gave up. What to do: copy the updated
  `helmcentral.service` over the old one and run
  `sudo systemctl daemon-reload`. Docker installs need nothing.

  Separately, and whichever service file you run, Helmcentral with login set
  to SignalK now waits for SignalK after a power cut instead of exiting.
  Whenever SignalK gives no answer at all, it tries again 5 seconds after each
  failed try. The log shows the real error on the first try and then once a
  minute, and says when SignalK answers. If SignalK does answer and its
  security is switched off, it still refuses to start. An answer that its
  login address doesn't exist (404) is waited on for up to 2 minutes first,
  because SignalK can give it before it has finished starting.

### Changed

- **Inventory's Maintenance section is now called Service schedule.** It's the
  same list of rules with the same address, so your saved links and tags still
  work. The name changed in the sidebar, the page heading, the breadcrumb and
  the help. Nothing to do on upgrade.
- **The Service schedule tells same-named items apart.** When two items share a
  name, such as two engines both called Cummins QSB 6.7, each row, the **Item**
  picker in the rule editor and any dialog opened from such a row now say which
  one it's for, using the item's alias or else its location. Names that differ
  only in capitals or extra spaces count as the same. A rule with no interval offers
  **Set interval**. **Complete** steps back to a quieter button unless a
  service is due or overdue.
- **Inventory's sections now sit under Inventory in the sidebar.** Equipment,
  Locations, Stocktake, Service schedule and Profiles are listed there while
  Inventory is open, the same way your dashboard pages sit under Dashboard.
  On a phone they're always listed in the sidebar, so you can open any of them
  straight from another page.
  The list that used to take up the left of every table is gone, so tables get
  the full width, and on a phone there's no scrolling strip above the page.
  Each section now has its own heading. Nothing to do on upgrade, and your
  saved links still work.
- **Outside assistants no longer see the facts Mate keeps.** The list under
  the standing notes in Settings → Mate now stays with Mate. Claude, ChatGPT
  and any other connected assistant used to read it in the boat context, and
  they no longer do. Mate's own chats and reviews use it as before. Nothing
  to do on upgrade.
- **The watch report no longer flags alarms raised while you were under way.**
  The Alarms finding used to count every alarm since the last report, so a
  passage with a busy AIS could fill it with collision alarms you had already
  seen. Helmcentral now notes whether you were under way when each alarm was
  raised. You're under way when SignalK's navigation state says motoring or
  sailing, which the autostate plugin keeps, and no anchor watch is set. The
  finding leaves those alarms out and says how many. At anchor or in port every
  alarm still counts, and so does the latest raise of an alarm still active
  when the report runs.
  The Alarms section still lists everything raised. Without that navigation
  state nothing is left out, and neither are alarms raised before you update.
  If Helmcentral can't read which alarms are still active, it counts them all
  and says why in the report.
- **The Anchor Watch tile no longer shows the current.** The Wind tile
  already shows the set and drift, so the Anchor Watch tile leaves it out.
  The Anchor Watch page still shows it.

### Added

- **Jobs has its own page, between Documents and Inventory.** It's the list of
  what needs doing on the boat: your open jobs, and the services that are
  overdue or due soon, with the same **Complete** and **Ack** buttons you have
  in the Service schedule. The row in the sidebar shows how many there are, and
  the number goes away when there's nothing to do. A service you've
  acknowledged isn't counted or listed here. It stays in the Service
  schedule. If an item's profile is missing or invalid, Helmcentral can't
  check its services, so the row shows an amber **!** in place of the number.
  Open Jobs, where an alert names the item to fix. Open
  jobs used to sit at the top of Inventory → Maintenance, and they've moved to
  Jobs. Mate's links to them go there too. Each item's own page still shows its
  jobs.
- **A new help page shows how to choose which GPS SignalK uses.** On a boat
  with several receivers, SignalK can hop between them, so the position jumps
  while the boat sits still. That can make the boat look like it's under way
  at the dock and reset your collision profile. The page walks through ranking
  the receivers in SignalK's Source Priorities. See
  [Choose which GPS SignalK uses when you have several](https://github.com/gterrill/helmcentral/blob/main/docs/how-to/choose-a-gps-when-you-have-several.md).
- **Mark engines stopped when their data goes quiet.** Some engine gateways
  stop sending anything when the engine is switched off, so SignalK goes on
  saying the engine is started and the autostate plugin calls the boat motoring
  whenever it moves. A new switch under Settings → SignalK → Engines, **Mark
  engines stopped when RPM goes quiet**, lets Helmcentral set a mapped engine to
  stopped on SignalK once the engine's data has been quiet for about two
  minutes. It only acts when another device on the same connection to SignalK is
  still sending, and an engine that is alone on its connection is never marked.
  If the engine's own interface, such as a CANvu, fails or loses power while the
  engine runs and the rest of the NMEA 2000 network keeps talking, that looks
  the same as a key-off, so after about two minutes the running engine is marked
  stopped until RPM returns. While the engine
  stays quiet, Helmcentral checks every 15 seconds that SignalK still says
  stopped, so a SignalK restart that brings the old started state back gets
  corrected. It's off until you turn it on, so nothing changes on upgrade, and
  it writes the state only, never an RPM. Turn it on only if your gateway really
  goes quiet when the engine stops.
- **Drop pins on the Anchor Watch map before you anchor.** Tap or click open
  water and choose **Pin** while no watch is set. Each pin shows its range and
  bearing from the boat, so you can mark both sides of a channel and see how
  wide it is. Pins you drop this way stay for the next anchoring, and Drop
  leaves them alone. Raise still clears every pin, and you can remove one by
  hand at any time.
- **A record of how Helmcentral itself is running.** Helmcentral now keeps track
  of how long its own database work takes and how much memory it uses. It adds
  one line a minute to a file in a `vitals` folder beside your database, and
  keeps seven days. It's there for tracking down slowness, so you don't need to
  do anything with it.

### Fixed

- **Maintenance dates now follow the boat's day, not your phone's.** The date
  on a new service log entry, the age of an open job and its "passed" marker,
  and the age of a hand-read hours reading all counted from the device's
  calendar day. A phone a zone ahead of the boat could show a date a day late
  or early. They now use the boat's day. Until the boat has its first
  position, the log date stays blank, **Save** waits for you to pick one, and
  the ages and the "passed" marker are left out.
- **A new plan's first arrival starts on the boat's day, not your phone's.**
  The **First arrival** date on a new plan used the device's calendar day, so a
  phone a zone ahead of the boat could start a day late or early. It now starts
  on the boat's day. Until the boat has its first position the date stays
  blank, and **Save plan** waits for you to pick one. A saved plan keeps its own
  first arrival.

## [0.67.0] - 2026-11-16

### Added

- **Move a camera shot in time, and pick shots from a row of buttons.** With a
  shot picked in the replay's **Camera** editor, **Move shot here** puts it at
  the moment the slider is on, and **−1 min**, **−10 s**, **+10 s** and
  **+1 min** shift it a little at a time. The editor also lists every shot as a
  button with its number, mode and time, so you no longer have to find its mark
  on the slider.

### Changed

- **A shorter ten-day summary.** The summary above the ten-day forecast now
  names one wind change, the one that matters most of those still to come, and
  the weather of the next few days, such as "A Southerly change expected
  tomorrow around 1 AM. Drizzle expected the next 4 days." It picks the first
  change that reaches your marginal wind, or the first change if none does, and
  skips any whose hour has already gone. Other changes and days are on the day
  cards below it. Nothing to do on upgrade.
- **Maintenance follows the boat's calendar day.** Whether a service is due,
  due soon or overdue, the date Mate works from, and the date that **Log a
  reading**, **Record meter replacement** and **Mark done** start on now come
  from today's date on the boat, not from the phone, tablet or wall screen
  you're using. A device set to another time zone no longer moves a due date by
  a day, and **Log a reading** won't take a date the boat hasn't reached. A
  Maintenance page left open overnight moves to the new day at the boat's
  midnight. Until the boat has reported a position, maintenance waits for it:
  the Maintenance page says the boat's date isn't known and shows no statuses;
  saving a rule, a service or a hand reading, adding or dropping a job, and
  applying a Mate suggestion all stop with the same words; and neither Mate nor
  an outside assistant can read the maintenance list. Mate also can't keep a
  fact, suggest a change or save a place with a depth until then. Nothing to do
  on upgrade.
- **"In your plan" on forecast days.** A screen reader now says "in your
  plan" for a forecast day that a passage plan covers, where it used to say
  "planned stay".
- **Plans sit in a sidebar beside the forecast.** On a wide screen the Forecast
  page shows your passage plans in a sidebar on the right, like the Rode
  Planner, so the forecast starts at the top of the page. Each day of a plan
  is a card with its readings labelled. On a smaller screen the plans come
  first, above the forecast. Hide them to a narrow strip when you want the
  forecast to have the whole screen, and that screen keeps them hidden until
  you tap **Show plans**.

### Fixed

- **The replay slider keeps its width while you edit.** Opening **Camera** or
  **Signs** used to squeeze the slider to a sliver. Play, the slider and the
  time now have a row to themselves, with the length, **Camera**, **Signs** and
  **Overview map** controls underneath.
- **The lightning key no longer talks about a stay.** When you open the
  forecast for a stop in a passage plan, or for the middle of a leg, the key
  now reads "Lightning is for the boat's position, not this place."
- **A forecast that fails now says why in a few words.** The Forecast Offline
  panel in the Forecast drawer and the plan days beside the forecast give a
  reason, such as the forecast not arriving in time, instead of a page of
  technical detail that ran out of its row.

## [0.66.0] - 2026-11-15

### Breaking

- **Plan a stay is now Passage plans, and your saved stay is gone.** The
  Forecast page's **Plan a stay** button and chip are replaced by **New plan**.
  A plan is a run of stops with the nights at each, so one marina booking is a
  plan with one stop. Helmcentral drops the stay you saved. After you upgrade,
  open the Forecast page, choose **New plan**, search for the place, set your
  arrival date and nights, and save. Mate can no longer set a stay for you, so
  ask it to make a plan instead, or make the plan yourself. The old
  `/api/planned-stay` address is gone.
- **The Planned stay tool for outside assistants is now Passage plans.** A token
  you made before this keeps the tools it was given, so it loses the planned stay
  and doesn't get your plans. Open **Settings, Outside assistants**, choose the
  token and switch **Passage plans** on. New tokens have it on already.

### Added

- **Search the Parts used list and add a spare from it.** When you complete a
  job or log a repair, type in **Add a part** and the list narrows by name,
  part number, manufacturer or model. If the part isn't in inventory, such as a litre
  of hydraulic oil, choose **Add "hydraulic oil" as a spare**. It is saved as
  a spare and put in the box; set the quantity and press the plus button to
  add it to the job.
- **The forecast marks a change in the wind.** When one steady wind gives way
  to another from 90 degrees or more away, even through a few hours of light
  air, the day card gets a chip such as "N→SE 2 PM", and the ten-day summary
  opens with a line like "Northerlies until a SE change Tue 17 around 2 PM,
  15–20 kn behind it." The chip turns amber when the
  wind after the change reaches your lowest marginal wind from your passage
  limits, so set those if you haven't. A change more than about three days out
  is marked as less certain. The weather section of a watch report gets one
  line when a change is coming.
- **A passage plan shows a wind change instead of the day's average.** If the
  wind turns between your departure and your ETA, even on an overnight leg, the
  Wind column reads, for example, "NNW→SE 7 AM" with "astern → ahead" under it,
  so a southeasterly arriving on the day you have to be somewhere can't hide
  behind an average. It turns amber when the new wind reaches your marginal wind
  for that side of the leg, using your passage limits. A lay day shows a change
  between 6 PM and 6 AM, and a passage row adds the night you arrive. A row says
  "changes not checked" when it couldn't look, for example when your passage
  limits aren't set, and the reason shows when you hover over it. Mate now lists the same changes when you ask it about the wind,
  and says so if it couldn't judge them against your limits.
- **Plan a run stop by stop and see every day of it on the Forecast page.** Add
  the places in order with the nights at each, and add a via place on a leg
  where the route needs steering. The table has one row per day with the
  distance by water, the wind against your course, the gusts and the waves, and
  **+1 night** moves every later date. Days past the ten-day forecast say "No
  forecast yet". A leg that can't be routed says why and shows no distance. If
  the charted shoreline closes off the water between two stops, the row says so
  and tells you to move a stop or add a via place. On a phone each row is a
  card. There's no lightning column, because the lightning forecast is only
  worked out for the boat's own position.
- **Each leg of a plan now says Go, Marginal or No-Go, with when to leave and
  when you'll arrive.** The last column judges a passage against your passage
  limits and names what decided it, like "No-Go: gusts 32 kn ahead". If you
  didn't set **Leave at**, Helmcentral suggests a time in italics. It's the Go
  time with the fairest stream, never a No-Go unless every time is one, and it
  never changes a time you set. It looks from first light to the last departure
  that still arrives in daylight when your passage limits ask for a daylight
  arrival, and to sunset where you leave when they don't. The arrival comes
  from the speed your boat made on the
  passages Helmcentral recorded over the last twelve months, and says so when
  there are none yet. A new **Current** column shows the modelled current along
  the leg as helping or hindering. A lay day shows an official warning that
  covers that night. A line above the table says when the verdicts were worked
  out, and they update each time the forecast refreshes. After you change the
  plan, the verdict and current show "…" until the new answer arrives, and a
  check that fails says why. Set your limits under
  **Settings → Mate → Passage limits**, or the page says they aren't set. A leg
  that runs past a day, or a day past the forecast, gets no verdict.
- **A plan now knows what you've sailed, how much it can slip, and what changed
  since you last looked.** Set **Arrive by** on any stop and a line above the
  table says "Slack 1 day", or "Late by 1 day" in red. The first stop has no
  arrive-by, since the plan starts where the boat is. A plan you've fallen
  behind on counts its slack from today and says "Behind plan by 4 days". Below it, the page tells
  you what slipping the plan one day at a time would meet and names the worst
  leg for each, like "Slip 2 days: Mooloolaba → Manly Thu meets wind 18 kn
  ahead, No-Go (late by 1 day)". A leg is marked **Done** when a passage you
  recorded ends within one and a half nautical miles of its destination, and
  stops you sailed past read **Skipped**. When you're still at a stop an hour
  after the time you set to leave, the row says so and **Slip a day** adds a
  night there. A leg whose verdict has changed since your last visit reads "was
  Go, now Marginal". Nothing in your plan is rewritten.
- **Mate reads your plans and can make or change one.** Ask about your plan and
  Mate gives each leg's Go, Marginal or No-Go from the plan itself, the same
  answer the table shows, and doesn't judge the leg a second time. Paste a
  day-by-day plan or describe one, and Mate looks up every stop and asks you if a
  stop has no match or two places match. It never guesses a position. A lay day
  becomes a night at its stop, and a via place it can't find is left out and
  mentioned. The card under its reply has a row for each stop, and once you
  choose **Apply** it has **Open plan**, which takes you to that plan once and
  closes any plan you had open for editing. Mate asks for the nights at every
  stop and won't guess them. Ask Mate to change a plan and the card
  says only what differs, such as "Manly: 1 night → 2 nights. Later stops move a
  day: The Boat Works arrives Wed 18 Nov." Mate only touches a plan when you ask,
  and it can't delete one. Outside assistants can read your plans but can't make
  or change one. Mate can't read a picture of a plan yet.
- **The forecast charts show how likely lightning is at the boat.** A thin
  violet band across the top of the Cloud, Temperature & Rain chart and the
  Upper Air trace has one block for every three hours. A block is pale from a
  10% chance, stronger from 30% and solid from 60%, and a window under 10%
  draws nothing. Hours the forecast doesn't cover, such as the days past its
  14.5-day reach, are hatched instead of left blank. The key says what the
  shades mean, and the tooltip gives the chance for the hour you're reading.
  Each card in the day strip carries the same shades as a thin line along its
  bottom edge, and the day's summary says when lightning is likely, possible
  or a slight chance. It's for the boat's position only, so a place's forecast
  opened from a plan shows no band and says so. Once the lightning plugin has
  answered, a failed update is shown in the key, even beside a band that's
  still drawn. Until it has answered, the key stays empty, and a boat with no
  lightning plugin sees nothing about it. The plugin bundle includes the Met
  Office lightning plugin, which needs no key. It downloads about 60 MB a day,
  so mind that on a metered connection. Its credit is behind the ⓘ button in
  the lightning key.

### Changed

- **The Maintenance list reads more plainly.** The first column is headed
  **Equipment / service**, and **Complete** now says that it logs the service
  and that the next one falls due counted from it.

### Fixed

- **Mate can now work out a passage from a marina up a river, or from an
  island's name.** Before, a start such as Bundaberg Port Marina or Great
  Keppel Island came back as "on land", because the charts close the river
  mouth and mark an island in its middle. Mate now measures from the water in
  front of the place, up to a mile and a half out, and says how far it moved
  and that the stretch up the river is not in the distance, time or fuel. A
  town well inland, such as Bundaberg itself, is still refused, and Mate then
  looks for that town's marina or harbour and says which one it used.

## [0.65.0] - 2026-11-12

### Added

- **The Tanks tile shows the time left while you fill a water or fuel tank.**
  With the boat stopped, the state word (OK, LOW or CRIT) gives way to the time
  to full, such as "12 MIN", once the level has stepped up a couple of times.
  It reads FILLING until the time can be worked out. A step down in the level
  ends it at once. When a hose is turned off it clears within about seven
  minutes, and a watermaker's can linger for up to 15 minutes. Waste tanks never say it,
  and the tank alarms don't change.
- **The Today & Now tile shows your barometer.** A new row along the bottom
  gives the reading in millibars, a small chart of the last three hours, and
  how far the pressure has moved, with an arrow for rising or falling. The
  change says how much time it covers, such as 40m, until a full 3h of readings
  are in. A change under 1 mb reads as steady. A gap in the readings shows as
  a gap in the chart. If the boat has no barometer, or it has stopped
  reporting, the row reads `—` with no chart. If Helmcentral can't load the
  reading, the row says "Barometer unavailable" where the chart would be. The
  tile is now at least five rows tall, so a page that had it four rows tall
  shows it one row taller and the tiles below it move down a row. On a wall
  page laid out to fill the screen, check the bottom row still fits.

- **Share photos and PDFs from your phone to a new Inbox, then sort them on
  the laptop.** Open **Inbox** in the sidebar, then tap **Share photos**, or put
  `/inbox/upload` on your phone's Home Screen. The sidebar shows how many are
  waiting. Pick a whole camera roll:
  photos already in the Inbox, or already filed from it, are skipped before any
  work is done, so picking the same ones twice is harmless and quick. A photo
  whose filed copy you have since deleted from Documents comes in again. The rest
  are shrunk on the phone and sent one at a time with a small preview.

  In the Inbox, photos sit in groups by passage in the order they were taken.
  Add them to a passage as signs, send them to a Documents folder, or delete
  them. Near-identical and blurred shots are flagged, and nothing is deleted
  until you confirm. A photo whose phone position is well off the boat's track
  gets a warning: the phone's clock or time zone is probably wrong.

  The Inbox lives in `data/inbox` (set `INBOX_DIR` to move it), so include it in
  your backups. Notes with no folder are called **Unfiled notes**, so the word
  Inbox means only this.

- **Share to Helmcentral from an Android phone.** Install Helmcentral as an app
  from Chrome, over the secure Tailscale address, then pick **Helmcentral** in
  the phone's share sheet from Photos or Files. The photos go onto a waiting list
  on the phone and Helmcentral opens on the upload page with them listed. Tap
  **Upload** to send them; nothing is sent until you do. Whatever is not yet in
  Helmcentral stays on that list, so a lost connection or a closed app doesn't
  lose a share. Next time you open Helmcentral on that phone, a banner says how
  many photos are waiting, with **Upload now**, which opens the upload page, and
  **Discard**. Files you pick on the upload page upload straight away and don't
  use the list; to carry on after an interruption, pick them again and
  Helmcentral skips what it already has. An iPhone has no share sheet entry for
  web apps, so it keeps using the upload page.

  If Helmcentral is already installed as an app on your phone, **Helmcentral**
  can take up to a day to appear in the share sheet, because Chrome only
  refreshes an installed app's details now and then. To get it straight away,
  remove the app from the Home Screen and install it again from Chrome's menu.

- **Put Inbox photos on an equipment item or an open job.** Mark the photos in
  the Inbox and tap **Add to equipment** or **Add to a job**, then search for the
  item or job and tap **Add here**. The photos join that item's or job's own
  photos, and leave the Inbox. You pick the item yourself, and the list opens on
  the one you used last. Only JPEG or PNG photos go: a PDF or any other file
  stays in the Inbox, and if you marked both, Helmcentral says how many files
  stayed.

- **Mate sorts the Inbox and writes the titles.** If Mate is set up, it looks at
  each photo as it arrives and suggests whether it's scenery, a document or
  equipment. The Inbox then gathers them into **Documents**, **Equipment** and
  **Unsorted** groups, beside the passages. Nothing is filed for you, and every
  button still works on every group. When you tap **Add to passage**, Mate also
  writes each title from the photo, the boat's course over ground and the five
  nearest named islands and bays. It names a place only if the photo shows it,
  and a title it has written is kept, even across a restart. If Mate can't sort a
  photo or write a title, or runs out of time on one photo, the Inbox says why
  instead of quietly doing something else. When Mate can't sort a photo, for any
  reason, the photo says "Mate couldn't sort this yet" and the time Mate will try
  again. It tries after 1 minute, then 5, then 30, then every hour. If Mate is
  switched off, the photo says so instead of promising a try. Changing the
  assistant switch, the document model or the OpenRouter key sends every failed
  photo back for another try at once, and a **Sort again** button does the same
  whenever you like. Switching Mate off, or changing its model or key, also takes
  effect part-way through a batch that is being sorted. If Mate's settings can't be
  read when you ask for titles, you still get place-name titles, with a line
  saying so. When Mate writes a title, the island or bay the photo faced is
  always among the places it's shown. Photos that were waiting while Mate was off are
  sorted as soon as you turn it on. Mate writes titles for up to 20 photos at a
  time. Each photo is sent to your document model, so it costs a little, and only
  when Mate is set up. If it isn't, nothing changes.

- **Photos that carry a direction get a better title without Mate.** When the
  phone recorded which way it faced, the suggested title is now the nearest named
  island or bay within 25 degrees of that direction, out to 10 nautical miles. If
  there's none, it's the nearest named place, as before. In a crowded
  archipelago, where the list of places can be cut short, the row says so and is
  left empty instead of guessing.

### Changed

- **Uploading a photo in the Replay sign editor shrinks big ones, and takes HEIC.**
  A photo longer than 2560 pixels or larger than about 4 MB is shrunk on your
  device, as in the Inbox, and sent as a JPEG. A smaller PNG, GIF, JPEG or WebP
  goes as it is. An iPhone's HEIC or HEIF photos now work too. The editor turns away a
  file that isn't a photo. The time the photo was taken is still read from the
  original. Photos you pick from Documents are used as they are.

- **Equipment search now matches each word you type, and also looks in the zone.**
  Typing "Volvo Penta D2-40" or "engine room" finds the item, because every
  word only has to appear somewhere in its name, maker, model, aliases or zone,
  in any order. This applies on the Equipment screen and in the Inbox picker.

- **The Anchor Watch tide panel is easier to read.** The high and the low each
  get their own line, with the sooner one first, and the clearance under the keel
  sits under the low. The panel header now says just **Tide**. The tide station,
  the calibration note and the shallowest sounded spot no longer take up room of
  their own. Tap the small **i** beside the tide direction to read them. The
  **i** turns amber when the boat has sounded ground shallower than where it lies.

### Fixed

- **The browser no longer offers your Helmcentral sign-in for API keys, the ntfy
  token or the SMTP password.**
- **On a phone, sign-in, SignalK paths, web addresses and bin codes no longer
  get a capital first letter or autocorrect.** Saved places also waits until
  you leave the latitude, longitude or depth box before saying it's wrong, and
  pressing Save on a wrong one says what is wrong instead of doing nothing.
  Pressing Sign in with a box empty says which one and puts you in it.
- **A file too big to upload now says so.** Uploading an oversized file to
  Documents, an equipment item, a deck plan, a maintenance entry, an import or
  an open job showed a bare error code. It now says the file is over the limit.
- **Typing in Chinese, Japanese or Korean no longer submits early.** Pressing
  Enter to pick a character used to send a Mate question or save a field before
  you'd finished typing, and Escape to cancel a character threw the edit away.
  Both keys now only work the character picker until it closes.

## [0.64.0] - 2026-11-11

### Breaking

- **Replace your Open-Meteo Marine plugin if you placed it by hand, so Mate can
  plan a fair-tide departure from the current forecast.** Mate now follows the
  Open-Meteo forecast of the total current, the tide plus ocean currents such as
  the East Australian Current, along your route. It ranks the departures on it and
  gives the average and strongest stream along your course, in knots. What to do:
  - If you installed Helmcentral with the installer, nothing. It replaces the
    plugin.
  - If you placed `open-meteo-marine.wasm` by hand, copy the one from this
    release's plugin bundle over it. With the old plugin Mate tells you it is too
    old for currents.
  - Where the forecast has no current for part of your run, such as near shore,
    Mate works from the rest and tells you which stretches it left out, so you
    can check them against the tidal stream atlas.
  - Mate times the stream from high and low water only when it has no route or the
    forecast has nothing at all for the run. It then uses the flood direction from
    your standing notes, from you, or from its own general knowledge, and says
    which.
  - The forecast is on a grid about 9 km wide, so it understates the stream in
    river entrances, narrow straits and over shoals.

### Changed

- **The impossible-reading check now also covers exhaust temperature and fuel
  rate.** A sender that reports an exhaust temperature above 827°C or below
  −23°C, or a fuel rate below zero or above 1,800 litres an hour, raises the same
  card as any other impossible reading, with an **Ignore** action. A sender you
  have already ignored stays ignored.
- **The Anchor Watch tide panel is shorter and easier to read.** Under the depth
  you now get the tide and its direction, then one line with the next high and
  the next low at your boat, each with its time and depth, and the clearance
  under the keel after the low. A third line, **Calibration**, says how much of
  the station's range the water here runs, how many minutes earlier or later the
  tide turns, and how many hours of readings sit behind it. While it's still
  learning, it says **Calibration in progress** with a guess at when it will be
  ready. A margin of error only shows when it's 0.1 or more, so **±0.0** is gone.
  The separate method line, the high-water line and the tide-match note are gone,
  because the new lines say the same thing.
- **Sounded ground is easier to see on the Anchor Watch map.** The ground your
  boat has crossed is now tinted cyan inside the swing circle. Before, the ground
  you hadn't crossed was darkened, which was hard to see on satellite imagery and
  hidden under the gold trail.

### Added

- **A new help page shows what each sensor on the boat gives you.** The
  Hierarchy of sensor needs starts from what works with no instruments at all,
  then goes up through GPS, depth and compass, wind, AIS, batteries, engines
  and tanks, and the systems you steer and switch. Each level lists the tiles
  and features it opens up, and the SignalK plugins some of them need. You'll
  find it under Reference on the help contents page.
- **The help has a page of frequently asked questions.** It covers what
  Helmcentral needs to run, what works without an internet connection, what it
  costs, where in the world it works, where its forecasts and tides come from,
  using it from ashore, and keeping it secure. The security answer says how
  passwords and keys are kept, what leaves the boat and where, and what
  Helmcentral can't protect you from, such as a spoofed GPS position or a false
  AIS target. The hardware answer says which sensors you need, and points to
  the hierarchy of sensor needs. You'll find it under Reference on the help
  contents page.
- **The configuration help now says what to do if the key to your stored
  passwords is lost.** Helmcentral won't start with a store it can't unlock.
  The page explains how to tell a damaged key from a lost one, how to start
  again with an empty store, and how to get web push working again on each
  phone.
- **A new Current tile shows whether the water is helping or hindering you.** Add
  it from **Add Tile**, under Navigation. It gives the speed of the current and
  the angle it comes from, read off the bow the way the Wind tile reads wind, so
  "2.1 kt, S35" is 2.1 knots from 35 degrees off the starboard bow. A third row
  says "Helping" over +0.4 kt in teal or "Hindering" over −1.8 kt in amber, the
  speed the current adds or takes off along your course. The tile is two columns
  wide like a Gauge tile, with its readings in the same type. It reads only while
  you're motoring or sailing, says why in the row label when it can't, and gets
  the amber stale outline if the current stops updating. It works the current
  out from your log and compass against GPS, so if it always says Hindering,
  check the log calibration.
- **Watch reports can point out engine readings that look unusual for that
  engine.** Helmcentral learns each engine's usual coolant temperature, oil
  pressure, boost, load, fuel rate and the rest at each rpm from your InfluxDB
  history. When a stretch of three minutes or more falls outside that, the watch
  report shows an **Unusual** block under **Needs a look**, for example "Port
  engine oil pressure ran low from 2.10 AM to 2.40 AM: 280 kPa against a usual
  340 kPa at 1,800 to 2,000 rpm". It's a suggestion, never an alarm, and it isn't
  counted as something to look at. It works on a boat with one engine. It needs
  InfluxDB, and a report from a boat without it leaves the block out. A speed band is judged once it has an hour of steady running from at
  least two separate runs, so bands fill in as the boat motors at different
  speeds, and the report says so when it can't judge. See
  [Anomaly detection](docs/features/anomaly-detection.md#unusual-engine-readings).
- **Watch reports can point out house bank readings that look unusual for the
  bank, too.** Helmcentral learns the bank's usual voltage and current from your
  InfluxDB history, for each combination of what is charging it (shore power,
  solar, the generator, the engines) and how full it is. When a stretch of three
  minutes or more falls outside that, it shows in the same **Unusual** block, for
  example "House bank voltage ran low from 2.10 AM to 2.40 AM: 25.6 V against a
  usual 26.1 V with nothing charging, 60 to 80 % charge". The engines and the
  bank share the block's two lines, worst first. It needs a house bank chosen in
  Settings, and a boat without one is judged on its engines alone. Choosing or
  changing the bank, an alternator, the shore charger, the inverter or the
  generator starts new learning within a minute. **Real**, **Normal** and **Don't
  know** work as they do for an engine, and a repair logged on the bank or any of
  those items leaves its fault days out. See
  [Anomaly detection](docs/features/anomaly-detection.md#unusual-house-bank-readings).
- **You can tell Helmcentral what you think of an unusual stretch.** Under each
  stretch in a watch report there are now three buttons: **Real**, **Normal** and
  **Don't know**. Your answer shows under the stretch, and you can change it. A
  stretch you call real is left out of what the engine learns as normal, so the
  fault isn't learned. A stretch you call normal is never pointed out again for
  those minutes, and it's kept in what the engine learns. The same pattern on
  another day can still be raised until the engine has run that way enough to learn
  it. Mate sees your answers, so it won't raise a stretch you called normal again. Your answers are saved in `data/anomaly-normal-answers.json`, which
  can't be rebuilt, so include it in your backups. See
  [Anomaly detection](docs/features/anomaly-detection.md#telling-it-what-you-think).
- **A repair can say when the fault started showing.** When you log a repair, a new
  **Started showing** date says when the fault first showed. For an engine, the house bank or
  anything that charges it, the readings from that day until the repair are left
  out of what Helmcentral learns as normal. When you log a repair by hand, leave it blank and nothing changes.
  Completing an open job as a repair fills it with the day you opened the job, so
  clear it if the fault didn't show then. See
  [Log a service](docs/how-to/log-a-service.md).
- **Mate and outside assistants can ask for the unusual readings.** The new
  lookup gives the same stretches, for the engines and the house bank or for one
  of them, for the last day or up to 7 days, and counts the minutes it couldn't
  judge, with the reason. Outside assistants don't get it until you switch it on
  for a token in **Settings, Outside assistants**.
- **A new optional setting, One-minute bucket, under Settings → InfluxDB.** If
  you keep a bucket of one-minute averages, name it and Helmcentral learns from
  it. Left blank, it works the minutes out from your main bucket. Under it,
  **Learned normal** shows when and from where Helmcentral learned, and lists each
  engine's and the house bank's readings with a switch and the reason beside any it left out. A switch
  uses the **Ignored sensors** list, so a reading you turn off there is also left
  out of the frozen and impossible-reading checks.
- **A new help page shows how to keep a longer history in InfluxDB.** You set
  it up in InfluxDB yourself: full readings for 90 days, and one-minute
  averages for two years. Then the readings from the start of a slow fault are
  still there when you look for them. Nothing changes until you follow the
  steps. See [Keep a longer history in InfluxDB](docs/how-to/keep-longer-history-in-influxdb.md).
- **Anchor Watch shows where nearby boats have anchored.** Once a boat near you has
  swung round far enough, the map draws a small anchor at its estimated anchor
  position and a dashed circle for where it may swing, drawn like your own alarm
  circle. The circle is its swing scaled up by the same proportion of room you
  leave round your own. Both are amber, and turn red when its circle overlaps
  yours. It's a guess from the boat's positions since it settled, and the whole
  time at anchor counts, so it only appears once both your boat and theirs have
  swung a quarter turn or more. It shows only for boats still near your anchor,
  and it never raises an alarm.

## [0.63.0] - 2026-11-09

### Added

- **Anchor Watch learns the tide where you're anchored.** From the moment you drop
  the anchor it notes the depth and your position every minute and works out how
  the water here differs from the tide station's prediction. Until it's sure, the
  low-water line reads **Depth based on tide station prediction**, or **Depth based
  on tide model prediction** when your tide comes from the worldwide model that
  follows the boat's position and has no station. Once the margin
  of error is smaller than your clearance setting it reads **Locally calibrated
  depth estimate** with the hours of readings and a figure like **2.4 m ±0.2**.
  With the clearance at 0 there's nothing to judge the margin by, so it stays on
  the prediction and asks you to set a clearance.
  The too-shallow warning is now judged on the bottom of that margin, and on the
  shallowest spot the boat has sounded, which the line names when it sets the
  warning. It also shows the depth at the next high, and when the tide here
  doesn't follow the station it says how much of the station's range it runs.
  A noisy sounder keeps the estimate on the station figure and the line says the
  readings are too scattered. Mate quotes the same method and margin of error.
- **The Anchor Watch map shades the ground you haven't sounded.** Inside the swing
  circle, the part the boat hasn't crossed since the drop is shaded, and the part
  it has crossed is clear, so you can see how much of the circle the depth
  estimate can speak for.
- **Tides now work anywhere there's sea, with nothing to set up.** Until you
  choose a tide provider, tides come from a worldwide model that follows the
  boat's position (the anchor's, while an anchor watch is set, so the figures
  stay put as the boat swings), so a boat in the Mediterranean or the Caribbean gets a tide
  on the Depth & Tide tile and the forecast. The model's heights are measured
  from mean sea level, not chart datum, so they're often negative and they
  include surge and air pressure. Wherever heights show, they say "from mean sea
  level", and Mate says so when it quotes them. Anchor Watch can't work out the
  depth at chart datum from them, so Save depth explains why instead of saving a
  wrong figure. The tide line, the low-water clearance and the rode at high
  water still work, because they only use how far the water rises and falls. If
  you've already chosen the Australian or US provider, nothing changes. If you
  want published predictions on chart datum, choose that provider in Settings
  under Plugins. The new plugin file, `tides/open-meteo.wasm` (not the weather
  plugin of the same name), comes in the plugin bundle, so re-fetch the bundle
  as in the [install guide](https://github.com/gterrill/helmcentral/blob/main/docs/how-to/install.md)
  and restart. Until you do, the tide section says the tide plugin isn't installed.
- **A tide below chart datum now shows.** A minus tide from a NOAA station, such as
  -0.6 ft, used to be blanked on the Depth & Tide tile and treated as no reading
  elsewhere. It shows everywhere now, and Save depth uses it. Only a tide with no
  reading at all is left blank.

### Changed

- **The low-water clearance line on Anchor Watch is stricter and says more.** It's
  now judged to a tenth of a metre as shown, so 0.46 m meets a 0.5 m margin, and
  a clearance below zero always reads too shallow, even with the margin at 0.
  A missing tide reads **No tide station** when none is set up and **Tide
  unavailable** when one is set up but can't be read. If a refresh fails, the
  last verdict stays on screen, faded, with "not updated since" and the time,
  instead of vanishing or passing for a current one. When the boat isn't
  anchored or moored and no watch is set, the line is left out.
- **The rode planner now shows only what you need at the moment of anchoring.**
  It answers how much to pay out, whether what's out is enough, and what to set
  the alarm to. The line under each tab that repeated your depth, wind and
  chain, the sum under Swing, the legend under the drawing and the line saying
  where the boat length came from are gone. The badge under the rode you have
  out now reads "Enough rode" or "Short by" and how much more to pay out, in
  place of Scope OK, Low or Insufficient. It judges against the method on the tab
  you have open, and shows nothing when there's no recommendation yet. The **Apply as alarm radius** button is now **Set alarm
  to** and the radius, for example "Set alarm to 65 m". The Depth caption reads
  "From the bow roller, at high tide" or "From the bow roller, no tide station".
  A depth saved on a different tide source from the one in use now reads
  "Saved on a different tide source, so no rise is added", and the plan leaves
  out the rise to high water. The tabs are called Catenary and Ratio. The warning that asks you to set the boat length is still there.
- **A radar guard-zone alarm can now be stopped with "Stop showing".** It used
  to be one of the alarms that can never be hidden. It's now an ordinary alarm
  from another device on your network. It still reads "Radar Guard Zone 1", but
  it no longer shows the target's bearing and range. One Stop showing covers
  that zone on every range of the radar. Collision, anchor and distress alarms
  still can't be hidden.
- **Radar targets, the radar picture on the anchor map and the Mayara settings
  are gone.** Helmcentral no longer reads radar at all: the Radar Targets tile,
  the radar overlay and its toggle on the Anchor Watch map, the radar triangles
  on that map and the Mayara section in Settings have all been taken out. A
  Radar Targets tile on a saved page disappears on its own, and a `mayara:`
  block left in `settings.yaml` is dropped the next time you save Settings.
  Collision warnings use AIS only. Mate no longer answers questions about radar
  contacts. Your radar and mayara keep working on the boat, and anything else
  that reads them is unaffected.
- **Other boats' trails on the Anchor Watch map now fade over the time you've
  seen them.** They used to fade over a fixed 24 hours, so a boat seen for only
  a few hours looked solid all the way along. Now they fade the way your own
  trail does, from when the boat was first seen to now. The fade spreads over
  at least an hour and never more than 24 hours.

### Fixed

- **Mate can now explain "Too shallow at low water" from the Anchor Watch page.**
  Asked "Why is it too shallow here?", it used to say it had no depth and send
  you to a chart, which Helmcentral doesn't have, and it offered to check
  whether a watch was running when the page already showed one. Now it works
  through the same figures the page shows, for the spot the boat is on: the
  depth you have, the depth it expects at the next low and the time, less your
  draft, compared with your clearance. When you're short, it links to the Anchor
  Watch settings so you can change the clearance you want. A depth Mate reads
  from your own sounder is no longer held back as unsourced, and for a place
  elsewhere with no depth saved, it says the depth is unknown instead of telling
  you to check a chart. If the sounder has been silent for two minutes, the
  clearance line says **No depth** rather than using the last figure it heard.
- **Paying out the Catenary tab's Pay Out figure now reads "Enough rode".**
  The rode badge used to compare your rode with the exact recommendation, so a
  recommendation of 55.3 m showed "Pay out 55 m", and paying out 55 m still
  said you were short. It now judges your rode against the Pay Out figure
  shown on the tab you have open. A rode shorter than that figure reads, for
  example, "Short by 5 m".

## [0.62.0] - 2026-11-07

### Breaking

- **Rebuild and reinstall your weather plugin after upgrading.** The plugin now
  reports a missing wind direction as missing instead of as 0°. With an older
  plugin build, an hour with no wind data reads as a calm wind from the north.
  What to do: build the Open-Meteo or Apple WeatherKit plugin from the same
  release and replace the one in your weather plugins folder. A plugin you
  wrote yourself should send `null` for a wind direction it doesn't have.
- **Tank senders must report the level as a ratio from 0 to 1.** A tank at
  1 percent used to read as full, because Helmcentral guessed the scale from the
  number, which also kept the low-fuel and low-water alarms quiet. It now reads
  every level as a ratio, the way SignalK reports them, so 0.5 is half full. A
  sender that reports 0 to 100 now shows that tank as no reading, and its tank
  alarms can't fire. What to do: after upgrading, look at the Tanks tile. If a
  tank shows no reading, set its sender, or the SignalK plugin that publishes
  it, to report a ratio from 0 to 1.

### Added

- **Open jobs: a list of problems you know about and haven't fixed.** "Shower
  pump leaks at the outlet" now has somewhere to go. The **Open jobs** group
  sits at the top of Inventory → Maintenance, above Overdue, and on the page of
  the item the problem is on. Each job shows how many days it has been open and
  the date you want it fixed by, if you set one. **Done** writes one line to
  the service log and closes the job. **Drop** closes it with no log line.
  Mate can read the list, and you can ask it to add a job, which you then
  confirm with **Apply**. A job never raises an alarm.
- **Hours you read by hand now count for gear with no hour meter.** A watermaker
  filter change, or any rule on an item without an engine or generator meter,
  used to show "Hours unknown" for ever. Tap **Log a reading** on the item's page
  or on the rule, and type what the gauge shows. The hours you enter when you
  complete a rule, log a service or set last done count too. The list, the
  Complete form and Mate show the figure as "Read by hand" with its age, never
  as a live reading. An item that has an hour meter takes no hand readings, so a
  silent meter still shows "Hours unknown".
- **A side view of each method's rode in the rode planner.** Each method now
  draws the seabed, the water, the bow and the chain from the anchor up to the
  bow roller, with the depth from the bow roller to the bottom, the bow height and the
  rode length.
  A warning shows when the rode is too short to lie on the bottom under the
  planned load, and on the Ratio tab it says the ratio rule is too short for
  the planned conditions.
- **Anchor Position Lost alarm.** With an anchor watch set, Helmcentral now
  raises an alarm when the GPS fix has been missing or untrustworthy for a full
  minute. Before, a dead or jammed GPS left the anchor watch quietly frozen,
  and a dragging boat raised nothing. The alarm says the position is unknown,
  not that you're dragging. It reaches you through the same channels as the drag
  alarm, and it clears when a good fix returns. A drag alarm already sounding
  stays up until then.

### Fixed

- **The Catenary Method now gives the full length of chain to reach the bottom.**
  Its figure came out a few percent short of that length. It now gives the full
  length, so once the wind takes the figure past the 3:1 minimum you'll see a
  slightly longer rode. In light air the 3:1 minimum still applies, as before.
- **The rode planner's Swing now includes the GPS to bow distance before you
  drop, after a Drop with no heading, and after you place the anchor by hand.**
  In those three cases Swing left the distance out, so **Apply as alarm radius**
  set a circle smaller than it should have. It now counts the distance you set
  in Settings → Anchor Watch. After a Drop with no heading, or one made before
  you set the distance, the anchor mark sits at the GPS, one distance short of
  the real anchor. Swing counts the distance twice there, and the line under it
  says so, for example "2 × 10 m GPS to bow".
- **The Anchor Watch page no longer scrolls on a wide screen when the rode
  planner is open.** Where the planner sits beside the map, the page now fits the
  window and the planner scrolls inside its own panel, so the map stays in view.
- **Save depth no longer offers to replace a saved depth with the same sounded
  figure.** When the saved place already holds the depth shown, sounded on the
  day the anchor went down, the page says "Already saved at" that place and
  "today", and doesn't show the Save link. A place with the same figure from a
  chart, or from an earlier day, still shows it, so you can replace the chart
  figure or give the sounding a new date.
- **The SignalK stream alarm now fires when your own instruments go quiet.**
  Other boats' AIS traffic used to keep the watchdog satisfied, so a dead
  instrument feed in a busy anchorage raised nothing. The alarm now also fires
  when SignalK never connects after a restart, such as after a power cut.
- **Drop anchor no longer accepts a position with no fix.** The Drop button is
  greyed out while GPS has no fix or the fix isn't trusted, and the server
  refuses an anchor set at an unusable position. The Route and Nearby tiles
  no longer treat a boat with no fix as sitting at 1°S, 1°W.
- **Tracks and the Nearby list ignore a missing fix.** A boat with no fix no
  longer adds a point to its track or ranks other boats around a made-up
  position, and an AIS target missing a coordinate is left out.
- **A wind from due north now shows as N on the forecast.** The hourly strip,
  the day cards and the current conditions showed "—" for a wind from exactly
  0°. Mate and the passage check already read it correctly. An hour where the
  weather provider gave no direction still shows "—".
- **A silent wind instrument no longer reads as a calm.** When the apparent
  wind has gone quiet for five minutes, or the instrument has never reported,
  the Wind tile shows "—" instead of 0 kts, and the anchor rode planner
  doesn't seed a calm wind and pick the shortest scope. The gust history no
  longer records a calm for those minutes.
- **Max gust and today's peak solar show the highest figure when two devices
  report them.** Before, the last device to answer won, even when it was the
  lower one. The history charts for a reading two devices share now show one
  average instead of lines from both.
- **Frequency alarms read in hertz.** An alarm on shore power or inverter
  frequency showed "3600 RPM" on its card, in email, ntfy and webhooks. Only
  an engine's revolutions are read in RPM now.
- **Helmcentral no longer connects to the default SignalK address when it
  can't read your settings.** It logs the problem, shows SignalK as
  disconnected and keeps retrying until the settings can be read.
- **Kiosk launchers that check the page first now start.** A launcher that
  waits for the display page with `wget --spider` or `curl -I` got "not found"
  on every page, so the wall display never opened. Those checks now get the
  same answer as opening the page in a browser.
- **A silent AIS receiver no longer reads as an empty sea.** When SignalK is
  working but no vessel has reported for ten minutes, the Nearby Vessels tile
  and the Vessels list on the Nearby map say "AIS silent for 25m" (or "No AIS
  reports heard") instead of "No vessels". A reconnect to SignalK doesn't
  reset that count. The Nearby Vessels tile also says "AIS unavailable" when
  Helmcentral can't read AIS at all, as the Nearby map already did, or that the
  boat needs a GNSS fix when that is the likelier cause.
- **Long vessel names are readable on a phone.** In the Nearby Vessels tile,
  and in the Nearby map's list when it sits under the places, a long name takes
  a second line instead of being cut off.
- **Save now shows it's working in every tile settings dialog.** In the gauge,
  gauge group, indicator lamps, ribbon, embed and Nearby map dialogs, the
  button reads "Saving…" and stays greyed out until the tile is saved, so a
  slow connection no longer leaves it looking ready to tap again. If the save
  fails, the dialog stays open and shows "Could not save the tile" (or "Could
  not save the indicator ribbon"), and you can try again. A pop-up message still
  gives the cause. The embed and Nearby map dialogs used to close before the
  save had finished. Duplicate on a gauge group and Remove ribbon wait for a
  save in progress too.

### Changed

- **The maps on Mate's marina and anchorage cards are easier to read.** The
  anchorage map now has a small key in its bottom-left corner saying what each
  shelter colour means, on the card and in full screen. Both maps now show
  place names: bays and straits, islands, peaks and towns, and on the anchorage
  map the names of marinas too. On the marina map, a name that appears twice
  close together, such as two fuel docks on one wharf, is written once, though
  every dot stays. Opening full screen starts where you had panned and zoomed the
  card, and closing it puts the card back where you left the full-screen map.
- **During an anchor watch the nearby boats list stops at 40.** It holds the
  boats nearest you, plus those near your anchor, so a very crowded anchorage
  can't swamp a phone. It keeps the ones closest to your anchor if there are
  more than that, and the anchor-watch map, the Nearby map and the Nearby
  Vessels tile all say how many boats it left out.
- **Choosing squares to download on the offline coastline map is easier, and a
  plain drag now moves the map instead of selecting a block.** You can cancel
  with **Cancel** or Escape, drag the map and zoom it while you're choosing,
  and use the **+** and **−** buttons on the map. Tap or click a square to
  select it. To select a block, hold Shift and drag with a mouse, or press and
  hold on the first square and then drag on a touch screen. The screen gives a
  short buzz when the hold takes, if your phone can. After you
  confirm a download or a removal, the map goes back to normal.


## [0.61.0] - 2026-11-06

### Breaking

- **Watch report titles now count what there is to look at.** A title reads
  "Overnight check: 2 to look at" instead of "Overnight check: 2 findings", and
  the Watches page shows the same count, on older runs too. If you have a webhook
  or a filter that reads this title, change it to expect the new wording.
  Webhooks also get Mate's questions, and a finding Mate adds to another says
  which one.
- **AIS trails now only show during an anchor watch, and the tracks plugin is
  no longer needed.** Helmcentral records AIS trails itself, so the SignalK
  `tracks` plugin can come out. If you set `SIGNALK_TRACKS_PATH`, delete it,
  because Helmcentral no longer reads it. The same goes for
  `SIGNALK_VESSELS_PATH`: delete it if you set it, because nothing reads it.
  With no watch set, the anchor map shows AIS boats as markers with no trail.
  The trails you saw before are gone, and a watch that is already set starts
  recording from the upgrade. If a script or tool of yours reads AIS trails from
  Helmcentral, change it. `/api/tracks` now carries only your own boat's track.
  `/api/anchor-watch/trails/ais/:id` is gone, and `/api/anchor-watch/trails/ais`
  now answers in a new shape, so read it again from the start.

### Added

- **You can ask for offline coastline squares ahead of the boat.** In Settings →
  Offline coastline, zoom the coverage map in, choose **Select squares**, pick
  squares by tapping or dragging, and choose **Download**. Squares you ask for
  download before the ones around the boat and show in amber while they wait.
  **Remove** deletes held squares and cancels ones still waiting. The
  offline coastline has to be on, and one request takes up to 100 squares.

### Changed

- **The day's wind line now names a change of direction.** It used to compare
  only the first and last hour, so a day that began north-westerly, went calm
  and came back south-easterly could read as a steady "NNW-E". Now the line
  describes the day in stretches and says when the wind turns, for example
  "NNW to NW 3 to 5 kts, going light around 4 AM, then turning SSE around 5 AM and settling E 3 to 8 kts. Gusts to 20 kts around 5 PM."
  A calm ends a stretch, and the wind coming back is a new one with its own
  speeds. An odd hour or two between steady stretches reads as "variable" or
  "briefly variable" rather than as a turn, and its speed still counts, so a
  one-hour squall shows in the range. A slow swing over the day reads "from X
  to Y" without a time. A steady day still reads as one short sentence. See
  [Forecast](docs/features/forecast.md).
- **Mate describes the wind along a whole leg, not just its worst hour.** The
  weather window now tells Mate how the wind lies on each leg: its direction and
  speed range, and how many hours the leg runs with the wind ahead, abeam and
  astern. Before, a northerly that was ahead for the first half hour out of a
  creek and astern for the rest could come back as "dead to windward the whole
  way". The lines on the card now read "Wind 16 kn from N, ahead" and "Gusts 16 kn
  from N, ahead", so a gust names its direction too.
- **The Engine Cluster settings now work from a picture of the card.** Click the
  ring, an arc, a readout card, the alternator, the battery, the exhaust or the
  fuel rail, and only that part's settings open beside it. The four tabs and the
  long forms are gone. A part that needs a reading has an amber outline, a part
  that shows nothing has a dashed one, and the dialog opens on the first part
  that needs you. The quantity and unit are folded away under **Units and
  quantity**, and the **Display** choice is gone because the tile never used it.
  **Fill slots from profile** is now **Fill from profile**, and the exhaust
  picker says what to pick. Nothing you saved changes.
- **AIS trails on the anchor map are now recorded by Helmcentral, newest
  brightest.** While a watch is set, it records every AIS boat that comes within
  500 m of your anchor, at most one point every 30 seconds for each boat unless
  it has moved 25 m, with the real time of its report. The newest part of a
  trail is solid amber and the oldest fades out, over the 24 hours that are
  kept. It fades by the boat's clock, so a screen with the wrong time still
  shows the same trails as the others. There's no line where a boat
  left the circle and came back, or where more than 15 minutes passed between
  reports, including when Helmcentral was stopped. Dropping the anchor starts
  the trails fresh and raising it clears them. Moving the anchor position keeps
  them, and boats are then recorded within 500 m of the new position. During a
  watch, every boat within 500 m of your anchor
  now shows on the anchor map and in the Nearby list, as well as the 10 nearest
  to you, so a crowded anchorage can't hide a boat you're recording.
- **The Radar panel in the sidebar is now called Windy.** It's the Windy weather
  map, so the new name and a wind icon stop it being mistaken for the boat's own
  radar. Its **Mayara settings** gear is gone because the map doesn't use Mayara,
  and **Help** now opens a section about the map. You'll still find Mayara under
  Settings. The `/radar` address and the **Radar Targets** tile keep their names.
- **A watch's page now opens on its latest report.** It leads with the opening
  sentence of Mate's review in large type, then what needs a look, then the
  rest of the review and the readings in larger type. The watch's name and
  **What to look out for** moved to the column at the side, and **Run now** is
  at the top of the page. Folded runs now show Mate's opening sentence instead
  of the cost, which is at the foot of the open run. Older runs also show their
  time as 6.00 AM rather than 06:00.
- **Watch reports say each thing once, and show what wasn't checked.** A check
  that couldn't run now has its own **Not checked** box, so it can't pass for a
  reading. The alarm finding is a short summary, with every title in a list under
  **Readings**. Tanks show how far they've moved since the last report. When Mate
  adds to a finding, its words sit under that finding, and it won't chart the same
  reading twice. Mate keeps its review to four sentences and asks its questions
  separately, each with an **Answer** button.
- **The Documents folders and Cruises panes now match the Rode Planner.** They
  sit in the same style of panel on the left, with a small arrow at the top to
  hide them. Hidden, a thin strip stays down the edge instead of a button above
  the list, so the list keeps its full height. If you had a pane hidden, it
  stays hidden until you open it. The Tags column on the Documents page is also
  narrower, so Size and each row's menu fit on a laptop screen when the main
  menu is collapsed. With the main menu open, the table still scrolls sideways.
  Long folder names no longer show a sliver of a third line.
- **The Nearby list now has a Places heading.** With **Show AIS traffic** on,
  the places sit under their own heading, the same as the Vessels group
  next to them. A list too long for its tile now scrolls instead of stretching
  the map, so the map no longer jumps when a long description comes up.
- **Moving the anchor no longer wipes the swing trail.** The yellow line stays
  when you move the anchor position in **Adjust**, and when you tap **Undo**,
  because it shows where the boat has actually been. Only raising the anchor
  clears it, and the next drop starts a new one.

### Fixed

- **A watch report that answers "no." now ends its first sentence there.** A
  review opening "Shore power: no." used to run on into the next sentence in the
  headline and the push. "No. 2" still reads as a number.
- **Selecting offline coastline squares works past the 180° meridian.** If the
  coverage map is showing the far side of the date line, tapping or dragging a
  square now picks the right one, and the grid is drawn there too.
- **A photo moment now grows the sign's card itself.** In a replay and in a
  video, the small card used to stay on the map behind the grown one. Now the
  card leaves its place as it grows and comes back as it shrinks, so you only
  ever see one.
- **Your own swing trail now ages by the boat's clock.** A display whose own
  clock is wrong, such as a wall screen with no internet, used to shade the
  yellow trail at the wrong pace. It now follows the clock on the box, so it
  looks the same on every screen.
- **Your own swing trail now brightens towards the present.** On the anchor map
  it ran light yellow at the oldest end to darker amber at the newest, which read
  backwards. It's now dim yellow where you were longest ago and bright yellow
  where you are now, in a few steps across the whole stay.
- **The weather window no longer calls a passage go on hours with no wind
  forecast.** The last few hours of a long forecast can come back empty. The
  check read those hours as flat calm, so a leg running into them could show go.
  That leg now shows no data.
- **Save on an engine cluster now shows it's working.** The button reads
  "Saving…" and stays greyed out until the tile is saved, so a slow connection
  no longer leaves it looking ready to tap again. If the save fails, the button
  comes back and the dialog stays open.
- **Mate now reads a wind from due north.** A forecast hour with the wind from
  exactly north used to reach Mate with no direction at all, so Mate couldn't say
  which way it blew, how it sat against your course, or how sheltered the
  anchorage was from it. An hour with no wind and no direction is still treated as
  unknown.
- **A tile you cancel no longer appears on the page.** If you tapped **Save**
  on an engine cluster whose zones were still saving, then cancelled, the tile
  could turn up anyway. Cancel now leaves the page as it was. The same delay
  could also close the next tile's dialog under you, with your edits in it, and
  that no longer happens.
- **A tile that fails to save stays open.** When the connection to the boat
  drops as you tap **Save** on a new tile, the dialog now stays open with what
  you typed, so you can tap **Save** again. Before, it closed and your changes
  were gone.
- **Mate no longer counts a passage check that failed as one that ran.** If the
  go/no-go check errored and Mate then talked about wind against your course or
  your passage limits, the answer went out as it was. Mate now answers again and
  says the check couldn't run. If the check failed because a limit is missing,
  Mate can still tell you which one to set. A wind forecast that failed, or that
  came back without wind angles, no longer counts as the angle either. Mate also
  no longer takes a blank depth as one you gave it when it describes an
  anchorage.
- **Discovery no longer says a named battery has no name.** "The boat gives it
  no name" now only appears on a battery that you haven't assigned to an
  equipment item yet.
- **Discovery keeps marking a charger input when it goes quiet.** "Charger
  input, not a battery" now has its own line, so a long name can't cut it off,
  and it stays when the source stops reporting, so that you don't assign a
  charger input as a battery by mistake.
- **Asking Mate the same words twice now asks twice.** If you tapped **Ask Mate**
  with the same question while the Mate sheet was still open, nothing happened
  the second time. It now sends the question again.
- **A watch report's answer draft stays linked to its report.** If you opened
  Mate about one report and then opened it about another while the first answer
  was still coming in, the second chat could lose its link to its report. It
  keeps it now.

## [0.60.0] - 2026-11-04

### Breaking

- **The generator role no longer tells the overnight checks about charging.**
  They now read the power coming into the inverter. Choose your inverter under
  **Settings → SignalK → Roles**, or the morning report's overnight finding says
  charging wasn't checked. If your generator feeds standalone chargers instead
  of the inverter, its charging isn't seen, so a night it charged can sit in the
  comparison.
- **A watch's webhook writes its times the new way.** In the report it sends,
  `boat_time` and `since` now read like Thu 29 Oct 3.00 AM UTC+13, the same way
  as everywhere else in Helmcentral, and the run's `boat_time` does too. If a
  receiver reads `boat_time` or `since` as a date and time, change it to read
  `generated_at` and `since_at` in the report instead. Both are UTC times written
  for a program, like 2026-10-28T14:00:00Z. `since_at` is new in this version, so
  change the receiver after you upgrade. The run's own `boat_time` has no such
  field, and a webhook with no report has neither.
- **Saved Engine Cluster tiles need the alternator chosen again.** The
  alternator is now one choice for the whole tile, so the alternator choices a
  tile had saved row by row are no longer used. Until you save, the tile's
  alternator part shows nothing, and the alarms raised from its readings don't
  run. Re-save each tile straight after upgrading. Open each Engine Cluster
  tile's settings, check that the alternator filled in from Roles, and choose
  **Save**. If it didn't fill in, choose the alternator on the **Alternator &
  more** tab first. Readings already on the tile are kept.
- **Anchorage cards saved in a Mate chat before this version show an error
  instead of the card.** Ask Mate for the anchorage again to get a fresh card.

### Added

- **The Nearby map lists the vessels around you.** With **Show AIS traffic** on
  and the **Map and list** layout, the list gains a Vessels group beside the
  places, or under them on a tall tile. It shows up to four contacts within 5 km,
  or the tile's range if that's shorter, alarmed first and then nearest, with
  distance, bearing, and "Seen 7x before,
  last 2d ago" for vessels you have met. A vessel in a collision alarm or warning
  takes the same red or amber as the Nearby Vessels tile and is listed even
  outside the tile's range, and a position more than three minutes old says so.
  On a narrow, short tile the Vessels group goes first while one of them is in
  alarm or warning, so the alarm isn't the part that's cut off.
  Ship markers now show the vessel's name. When the group can't list vessels it
  says why: "Vessels need a GNSS fix", "AIS
  unavailable" or "No vessels within 5 km". If your AIS receiver goes silent
  while SignalK is still running, Helmcentral can't tell, and the group reads as
  no vessels.

- **Mate keeps lasting facts about your boat.** Say "remember that" and a fact,
  such as "the fuel polisher has no sampling port on its discharge manifold",
  and Mate keeps it and reads it in every conversation and every watch review.
  A card under the reply has an **Undo** button. If Mate works out a fact for
  itself, it offers it on a card and keeps it only when you tap **Remember
  this**. A fact that contradicts one already kept shows both and waits for you
  to tap **Replace fact**.
  Where you are and other things that change aren't kept. Settings → Mate lists
  the facts under the standing notes, with **Edit**, **Remove** and **Add
  fact**. The list holds 50. Outside assistants can read it but not change it.
- **Mate's morning report stops asking what you've already answered.** The next
  review gets its own last review and is told not to repeat a question unless the
  figures changed. If you tapped **Ask Mate about this run** and told Mate
  something, the next review also gets what you said, marked as your words and
  not as instructions. Only your messages about the last run are passed on, and
  never Mate's replies.
- **A cruise replay frames each passage, and names it.** In the replay of a
  cruise, or of passages you select together, the camera now frames the passage
  the boat is on, rather than the whole trip. At each stay it pulls out to the
  whole cruise, so the route so far builds up on the screen, and comes back in
  on the next passage. As each passage sets sail, a small label names it, such
  as "Day 3 · Funnel Bay → Thomas Island", with the day counted by the boat's own
  dates from the first departure. A camera shot you saved still takes over
  wherever it applies, on the passage you saved it in. The video you export from
  a cruise does the same, in landscape and portrait. A single passage replay is
  as it was.

- **A cruise replay now stops at each anchorage.** The replay of a cruise, or
  of passages you select together, used to jump from one passage's end to the
  next one's start. Now it holds for a moment at each stay, with the sun and
  sky running from the day you arrived to the day you left, so a night at
  anchor passes as dusk, dark and dawn, and a small label says how long you
  stayed and where, such as "2 nights · Blue Pearl Bay". Every passage also
  gets at least four seconds of the length you chose, so a short hop doesn't
  flash past, and the length list for a cruise adds 2 and 3 minutes and starts
  on 60 seconds. A single passage replay is as it was. The video you export
  from a cruise holds at each stay the same way.

- **Documents open full screen.** The document viewer has a **Full screen**
  button beside **Download** that fills the whole window, so a network diagram
  or an engine drawing is big enough to read without opening it in another
  tab. Tapping a picture in the viewer does the same, and the picture then
  scales to fit the window, even a small one. **Exit full screen** takes you
  back to the side panel, and closing the viewer does too. A PDF fills the
  window as well. See [Documents](docs/features/documents.md).

### Changed

- **Helmcentral converts the positions you type to Mate.** Mate once took
  021º40.271' S / 150º17.341' E and worked it out wrongly, so the shelter check
  and the passage estimate used a spot 0.4 nm south of where you meant. Now
  Helmcentral reads positions in your messages itself and tells Mate the
  decimal figures to use, and your figure wins over a place search. It reads
  degrees and minutes, with or without seconds, when each half has N, S, E or W, a
  degree mark and a minute mark. Anything it can't read exactly, such as 75
  minutes, is left alone, and Mate is told to ask you to rewrite it. Decimal
  degrees aren't converted, since Mate only has to copy them. We can't make a
  model obey, so Mate could still ignore the figure it's given.
- **Mate is told to carry on after its answer is sent back.** When Mate's first
  draft judges shelter or the wind without looking it up, Helmcentral sends it
  back to check. Mate once took that as you objecting, apologised, and asked
  where you were bound when you had already said. The message now tells Mate
  that you didn't write it, not to mention it in the answer, and not to ask for
  anything you've already told it. We can't make a model obey, so it may still
  slip. **Run details** now shows a draft Mate was made to redo, and why.
- **Every time reads the same way, like 1.30 PM.** Reports, Mate's answers,
  alarm text, emails, schedules and tiles all use one form, with a dot between
  the hour and minutes, AM or PM in capitals, and the minutes always shown. Chart
  axes keep it short, as in 1 PM, and what you see when you point at a chart gives the full
  time. There is no setting for 12 or 24 hours. The time boxes on forms and the
  cron fields for a watch keep your browser's format. Reports and alarm messages
  already saved keep their old wording.
- **Mate no longer mixes up UTC and boat time.** A morning report once said fresh
  water fell between 02:00 and 04:00 when it fell at 1.30 PM on the boat. Mate now
  receives every time already written on the boat's clock, and quotes it as given
  instead of working it out.
- **An Engine Cluster tile asks for the alternator once.** The tile's **Footer**
  tab is now called **Alternator & more**. You choose the alternator at the top
  of it, and the current, output power, temperature, charge stage and charge
  current limit all read from it. It starts as the alternator you named under
  **Settings → SignalK → Roles** for the engine's side, and each part fills in
  with the reading the alternator sends. If you type a reading the alternator
  isn't sending, the tile won't save until you pick another or clear it, and an
  alternator that sends nothing at all gets a note under it.
- **The morning report compares the late night, and counts generator charging.**
  The overnight finding now measures each night from 10.00 PM to dawn, so an
  evening spent charging doesn't make the usual drain look lighter than it is.
  It shows its working: what it compared, when most of the fall came, and how
  many nights with charging it left out. Charging is read from the inverter you
  chose under **Settings → SignalK → Roles**, from shore or from the generator,
  because the generator's own state doesn't change when it runs. If no inverter
  is chosen, or it has no history, the finding says charging wasn't checked.
  The Battery & Power tile's Dawn figure still looks at the whole night, but it
  now skips any night with the inverter charging, so it can read lower than it
  did. A night the inverter logged nothing for is skipped too, and the Dawn
  hover text says "charging not checked" when there is no inverter history.
  The finding no longer waits for the Dawn figure to find enough clean whole
  nights, so it still runs on a boat that charges most evenings. Mate also sees
  the nights that were compared and left out, and where the logbook puts the
  boat, and says so when your explanation doesn't fit them. If the logbook
  can't be read, the report says so.

- **A watch's page puts its settings at the side and folds its run history.**
  The schedule, report sections and notifications now sit in a column beside
  the watch, or below everything on a phone. The run history shows the newest
  run open and folds every other run to its time, findings and cost. It also
  says when a run wasn't delivered. Tap a run to open it, and open several at
  once to compare them. The **When to send** choices are now plain rows, the
  same as **Send to**, instead of bordered boxes. Under **Report sections**, the
  words and number fields now line up under each section's name, and you can tap
  anywhere on a section's row to tick it.

- **Choices in more dialogs are easier to tap.** The choices in the place map
  tile's settings, the lamp strip's CHK option, Mate's equipment links on a note
  and the zone conflict questions on a tile now use the same rows as a watch's
  page. You can tap anywhere on a row, and any words under a choice line up with
  its name. The same goes for the notifications in Alarm settings, **Enabled**
  and **Mate reviews it** on an alarm, the option to delete an item's photos,
  and **Manual** on a new folder. In the import steps, the words under a ticked
  row now line up with its title too.

- **The maps on Mate's marina and anchorage cards open full screen.** If a
  card's map is too small to read, tap the full screen button at the top of its
  buttons. The map fills the screen with zoom buttons, one finger drags it and
  a pinch zooms it. Close it to come back to the card.

- **The blog map now plays exactly like the replay.** The animated map in a
  blog embed opens with the same fly-in from the globe, runs the same clock, and
  shows the same things: the light and sky following the sun, the track coloured
  by speed with a wake behind the boat, and your photo moments, where the card
  grows to fill the map. A cruise or a
  selection holds on each stay, with a label such as "2 nights · Scawfell
  Island", names each passage as it sets sail, frames each passage in turn, and
  ends on the whole route. Each passage gets at least its share of the play
  length. Tapping the map ends the fly-in or a photo moment, and pressing
  **Play** part way through carries on without flying in again. An embed larger
  than before is the price: the player is about 30 KB bigger, and a photo whose
  moment is on is now shipped at 1280 pixels on its long edge instead of 960,
  which the size shown in the **Export** menu includes. A photo with its moment
  off stays at 960. **Re-export to get the new look.** Embeds you have already pasted
  into posts keep working as they were. The blog map still shows the chart only,
  never satellite photographs.
- **Save depth moves into the rode planner.** On a wide screen the Anchor Watch
  page no longer squeezes the map to make room for it, and the planner's
  collapsed rail stays at the right edge. Open the rode planner and the line is
  at the foot, below **Apply as alarm radius**: "4.2 m at datum, from the
  sounder", with a **Save…** link. The confirm step now names the saved place it
  will write to.
- **The rode planner shows what its Swing is made of.** Under the Swing figure
  it reads, for example, "54 m rode + 8 m GPS to bow + 16 m boat".
- **The "anchor point corrected forward of GPS" note is gone from the top of
  Anchor Watch.** If there was no heading when you dropped the anchor, the
  readings now say "Anchor mark is at the GPS, not the bow". When the map is
  showing, they add that you can move it with Adjust.
- **A cruise's or a selection's figures now say how many passages it is of.**
  The strip of figures on the exported pictures, the blog card and the end of
  an exported video reads "Passages 3" after the time underway, whenever the
  export holds more than one passage. The strongest gust stays at the end of
  the strip wherever there is room for it. On a satellite picture the map
  credit now drops onto a line of its own, when it would otherwise push a
  figure off the strip.

- **The Nearby map stays still and draws an arrow to the highlighted match.**
  The map used to fly in to each match in turn, which was too slow on the wall
  display. Now it holds still while the boat marker moves, and reframes with a
  single instant jump when the boat nears the edge or the nearest matches
  change. In the map-and-list layout, a curved arrow runs from the boat to the
  highlighted match. When a match is too close to the boat for an arrow, only
  the ring on its marker shows. The map also now zooms in to fit the five
  nearest matches, however wide the range is. The range still sets how far
  Helmcentral searches.

- **A photo moment now grows the whole sign card.** The card's frame and its
  title and note grow with the photo, to fill about seventy percent of the map,
  so you can read the caption as well as see the picture. On a short map, where
  seventy percent would hardly be bigger than the card already is, it grows up
  to ninety percent of the map's height instead, and never smaller than it was.
  Only the photo zooms slowly inside its frame while the card holds still. The
  video you export does the same. With reduced motion the card shows at full
  size for the moment and then goes.

### Fixed

- **A sign card no longer runs off the map.** On a short map, such as a wide
  one 400 pixels high, a card whose boat was near the middle could hang off the
  bottom, with the lower part of its photo and the whole caption cut off. The
  card now always stays whole inside the map: above the boat if there is room,
  else below it, else beside it, and if the map is too short for any of those it
  is shown smaller. A card stays on the side of the boat it is on until that side
  has no room, so it doesn't jump across as the camera moves. When the boat has
  just crossed the edge of the map its card stays whole inside it, with no line to
  the boat, and a boat far off the map shows no card. The notes are wrapped by
  measuring the text, so the card on the map, the photo moment and the video agree
  on the card's height. The video's cards and the cards in the HTML card you put on
  your blog follow the same rule.
- **Collision Profile Not Changed no longer goes stale or floods the log.** If
  the boat moves to a navigation state with no collision profile of its own,
  the warning now clears after about a minute, once Helmcentral can read the
  profiles, instead of describing the old state. If SignalK lets Helmcentral
  read the profiles but refuses the switch, for example over its login,
  Helmcentral retries at longer and longer gaps, up to every ten minutes. If
  the boat moves to a state that wants a different profile, that profile is
  tried at once, unless it's still waiting out a gap from its own earlier
  failure. The log gets a line when the
  refusal or its cause changes, not one a minute. A profile you pick by hand still clears the
  warning at the next check. See [Alarms](docs/features/alarms.md).

## [0.59.0] - 2026-11-02

### Breaking

- **Mate's "Anchorage shelter" lookup is now "Anchorage details", and a
  program that connects to Helmcentral loses the old one.** The new lookup
  needs the time the boat arrives, so a program that asked for shelter with
  only a position has to say when. A token that could use Anchorage shelter
  doesn't gain Anchorage details by itself. What to do: in **Settings, Outside
  assistants**, switch on Anchorage details for each token that used it. Until
  then, a program that asks for the old tool is told it doesn't exist.

- **Update the osm-overpass plugin bundle to get the map features in
  Anchorage details.** The plugin in this release has a new lookup for what's
  mapped within a nautical mile of an anchorage. With an older plugin, or with
  google-places as the place-names plugin, Mate still gives the shelter, the
  forecast and the tide, and the features part says the plugin doesn't provide
  them. What to do: install the plugin bundle from the same release as
  Helmcentral, as described in [Provider plugins](docs/reference/plugins.md).

### Added

- **Export a passage replay as a video.** **Export**, then **Video**, on a
  passage, cruise or selection makes an MP4 of the replay as it's set: the
  length you picked, your camera shots, the map and satellite picture, 3D, and
  your signs with their photos, including the photo moments. It opens with the
  fly-in from the globe and ends on a closing card with the title, dates and
  figures. You choose landscape (1920 × 1080) or portrait (1080 × 1920). Your
  browser makes it, one frame at a time, with a progress bar and **Cancel**,
  and nothing is stored on the boat: you download the file, or share it on a
  phone or tablet. If the browser can't make H.264 video, or the satellite
  picture, the 3D land or the chart doesn't load, it stops and says so instead
  of giving you a video with gaps.

- **A sign's photo can fill the map for a moment in the passage replay.** When
  the replay reaches a sign with a photo, it holds still while the photo grows
  out of the sign's card to fill most of the map, zooms in slowly for a second
  and a half, then shrinks back into the card and the replay carries on. The
  moment takes about 2.3 seconds and is added on top of the replay length you
  chose, and the slider still runs over the sailing alone. Pausing pauses the
  moment, touching the map ends it, and with reduced motion the photo simply
  shows full size and goes. It is on for every sign with a photo. In the sign
  editor, the new **Photo moment** switch turns it off for one sign.

- **The passage replay follows the sun, colours the track by speed and opens on
  the globe.** The sky and the map in the replay now match the real time of day
  where the boat is. At night the sky is deep blue and the map is dimmed and
  tinted dark blue, in twilight the tint is blue to purple, and around sunrise
  and sunset the horizon and the map turn a light amber. The track, the wake
  and the boat stay bright on top. The shading on the hills moves with the sun
  as well, and the replay shows the right light when you pause or drag the
  slider. The part of the track you've sailed is coloured by speed, from purple
  for slow to green and yellow for fast, with a wide pale wake fading out
  behind the boat. Pressing **Play** from the start now opens on the globe and
  comes down onto the track. Touching the map during that move stops it where
  you are. A track broken into more than 12 pieces keeps its plain colour.
- **Anchor watch can save the depth under the anchor to a saved place.** Set
  **Transducer Depth** in **Settings, Anchor Watch**, the distance from the
  waterline down to your depth transducer. Once the anchor is down, Anchor watch
  shows a line such as "Save 4.2 m at datum" with a button, and says whether the
  figure comes from the sounder or from a depth you typed in the rode planner.
  It saves to the nearest saved place within 0.1 nm that has a depth, else the
  nearest place there, or asks for a name if there's none, and only after you
  confirm. If the place already has a depth, the confirm step shows the old
  figure and the new one. The depth is saved as sounded, dated the day the
  anchor went down. A sounder reading gets the transducer depth added; a depth
  you typed is taken as depth below the surface. The transducer depth applies
  here only, not yet to the rode planner or the clearance check. If something
  is missing, you get a sentence saying what instead of a button. A watch set
  before this release doesn't record where its depth came from, so enter the
  depth again in the rode planner.
  See [Manage the places you've given Mate](docs/how-to/manage-saved-places.md).

- **Mate assesses an anchorage for your stay, and shows an anchorage card.**
  Tell Mate when you'll arrive, and when you'll leave if you know. It reads the
  shelter from each wind direction, the wind and waves every three hours over
  your stay with the shelter from each wind, the tide at arrival, each high and
  low water and their range, and what OpenStreetMap records within a nautical
  mile. That's restricted areas, marine parks, public moorings with the biggest
  vessel they take, anchorage areas, seabed areas and the bay. Without a leave
  time the stay ends at the first 08:00 local time at least six hours after
  arrival, and Mate says so.
  The card under the answer shows a ring of 36 spokes coloured by shelter, the
  forecast and tide tables, the local features, and a map folded under **Map**.
  If the forecast, the tide or the map lookup fails, that part says why and
  shows nothing. Only the shelter is needed for the lookup to run. Mate says an
  anchorage where anchoring is prohibited is a no-go, and gives no holding
  from this lookup. See [Mate](docs/features/assistant.md).

- **Saved places can hold a depth, and Mate checks the swing and the water
  under the keel.** Tell Mate how deep the water is at a spot, or type it in
  **Settings, Saved places**, and the place keeps it with the date, as a
  charted figure. When you ask Mate about an anchorage, it uses a depth you gave
  in the conversation, or else the depth of the nearest saved place within 0.1
  nm that has one, and says which. With a depth, it works out the water under the keel at the
  lowest low water in your stay against the clearance you want, the chain you
  need at the highest high water against the chain you have aboard, and how
  far the boat swings. The anchorage card has a new Depth and swing section, and
  its map draws the swing circle. The chain is worked out by the ratio method.
  If your scope method is set to catenary, Mate skips the chain and swing checks
  and says why: the catenary method needs the sea state and the seabed, and
  Helmcentral doesn't know them for a stay that hasn't begun. Set the method to
  ratio under **Settings, Anchor Watch** to have them checked. With no depth,
  Mate says the depth is unknown and those checks are skipped. A check that is missing the draft, the tide, the
  forecast, the boat's length or an anchor setting is skipped too, and says what
  it lacked. If the tide prediction ends before your stay does, the water,
  chain and swing checks say so, and the card shows it. Mate never gives a depth from its
  own knowledge, and an answer that does is sent back, even when the Offline
  coastline is off. See [Mate](docs/features/assistant.md#depth-swing-and-clearance)
  and [Places you give Mate](docs/features/place-names.md#places-you-give-mate).

### Changed

- **The passage replay's night is darker.** The map at night is tinted a very
  dark blue and dimmed more, and twilight is a little darker to match. The
  track, the wake and the boat stay bright.
  
- **A watch's Notifications section is easier to read.** Only the channels
  that are on get a checkbox, and the ones that aren't are named in a line
  underneath with a link to Alarm settings. A channel the watch still uses
  but that has been turned off keeps its checkbox, with a warning and a link
  to turn it on. When no channel is on, the section says reports stay on the
  page. **Send** is now **When to send**, with both choices laid out and what
  each one means shown under it.
  
- **Asking Mate about the same anchorage again is faster.** The map lookup
  inside Anchorage details is kept for six hours per spot, so changing the
  arrival or leave time doesn't wait for the map server a second time. Asking
  again about the same position within six hours reuses the earlier lookup.
  Mate says when it used a kept lookup, and the map's own date is still the one shown. A lookup that fails is
  never kept, and a failure never falls back to an older answer.

- **The engine card's fuel bars match the dial.** The two tank bars now draw
  in the same blue sweep as the RPM dial, so amber and red only show up when a
  tank has dropped past its warn or alarm level. The scale numbers, tick marks
  and FWD and AFT labels are larger and match the dial. The bars are wider, and
  the two labels sit on one line under them.

- **Boat names on the anchor watch map are larger.** The name, range and
  bearing under each AIS boat, radar target and marked spot are a third bigger,
  so they read at arm's length. When two boats sit close together on screen,
  the farther one hides its label sooner.

### Fixed

- **Grabbing the map during a replay's opening move stops it where you let
  go.** Dragging the map while the replay was still flying down onto the track
  could throw the view somewhere unrelated, such as the far side of the world.
  The opening move now stops when you touch, drag or scroll the map, and the
  replay carries on playing. See [Passages](docs/features/passages.md).
- **The anchorage card's shelter ring shows the sheltered side, and the card
  stays honest.** Directions with land close by had spokes too short to see, so
  the ring looked like exposure only. A thin band around the ring now shows the
  shelter from all 36 directions, and the "15 NM" label no longer sits on the
  "N". A marine park no longer ends in a string of numbers such as "1;2;4;6".
  If Mate looks up the same anchorage twice in one answer, you get one card, the
  later one. See [Mate](docs/features/assistant.md).
- **The Collision Profile Not Changed warning clears once you've fixed the
  profile.** Before, it stayed up until the boat next changed state, whatever
  you did. While it stands, Helmcentral now looks again about once a minute. If
  you've put real numbers in the profile it wanted, it switches the plugin to
  that profile and the warning goes. If you've switched the plugin by hand to
  another profile that can raise alarms, it leaves your choice and the warning
  goes. The warning stays while the plugin is still on the profile it was on
  when Helmcentral refused, or while Helmcentral can't read the profiles. This
  holds across a restart. See [Alarms](docs/features/alarms.md).
- **The engine card fits a short, wide tile whole.** On the wall display the
  bottom row of the card, with the battery, alternator, gearbox and exhaust,
  ran off the bottom of the tile and was cut off. The card now scales down to
  fit the tile's height. When the tile is wide and short, the card puts those
  four readings in a column beside the readout cards, so the dial can stay
  larger. When a tile is wider than the card needs, the readout cards stretch
  to fill the extra width.
- **The Instruments Silent card names a Victron device behind a GX.** A
  silent shore charger used to show as "An instrument has stopped sending".
  The card now uses the name you set for the device on the GX. If there isn't
  one, it says what kind of device it is, such as "Victron charger".
- **Save in a plugin's settings closes the dialog once it has saved.** It used
  to stay open with nothing to show it had worked, so it looked as if Save did
  nothing. If the save fails, the dialog stays open and says why. After you
  change the Allowed Hosts or Allowed Secrets lists, the dialog stays open on
  purpose so that its reminder about restarting the backend stays in view.
- **Turning a plugin's option on or off no longer saves its allowed hosts as
  though you'd edited them.** It used to, so hosts added by a later version of
  the plugin were ignored. Saving now leaves the allowed hosts alone unless you
  change the Allowed Hosts or Allowed Secrets lists.
- **Mate reads the charted shoreline before it says an anchorage is exposed
  or sheltered.** Asked about Thomas Island South, Mate said the bay was open
  to a northerly when it faces south and is well protected. The wind forecast
  for an anchorage now says, for each wind direction, whether the spot is
  sheltered or exposed, using the Offline coastline held on the boat. If Mate
  still gives a shelter opinion without it, the answer is sent back to be
  checked.
- **Mate can route into marinas with a narrow entrance.** A route to the basin
  at Mackay Marina used to fail with "no water route found", because the gap
  between the breakwaters is only 93 m wide. Mate now finds the way in and
  keeps the route off the shore.
- **The passage-window check no longer fails when a model formats the legs
  differently.** Some models sent the list of legs as text instead of a list,
  and the check refused it. Mate now reads both.

## [0.58.0] - 2026-10-31

### Breaking

- **A self-hosted Overpass server needs a re-import for the weekly coastline
  check to work.** The check asks the server which map objects changed since
  you downloaded each square. The server can only answer if it keeps element
  timestamps and applies the daily map updates, so that its data stays
  current. The Overpass app file now does both, but a server you
  installed earlier does neither, so the check can't run. Under the switch, the
  page shows "Edit check on hold" and says the server was set up without
  timestamps, or that its map data is more than three days old. New squares
  keep downloading meanwhile. What to do: follow **Re-import a server
  set up before timestamps were kept** in
  [Run your own Overpass server](docs/how-to/run-your-own-overpass-server.md).
  Set `OVERPASS_META` to `"yes"`, set `OVERPASS_DIFF_URL` to the `-updates/`
  feed of the same Geofabrik region as `OVERPASS_PLANET_URL`, check that
  `OVERPASS_UPDATE_SLEEP` is set, delete the app's `db` folder and start the
  app. The import takes as long as the first one did, and lookups wait until it
  finishes. The database also grows, so check the free disk space first.

- **Update the osm-overpass plugin bundle.** The plugin in this release reports
  the date of the map data, and has the marina lookup Mate needs. With an older
  plugin, downloads of new coastline squares pause, and the Offline coastline
  page says "Neither the osm-overpass plugin nor the Overpass server gave the
  date of its map data". Mate also can't look over a marina. What to do:
  install the plugin bundle from the same release as Helmcentral, as described
  in [Provider plugins](docs/reference/plugins.md).

- **Offline coastline squares downloaded before this version are downloaded
  again, in the background.** Each square now remembers the date of the map
  data it came from, and the weekly edit check counts changes from that date.
  Your old squares have no date. They stay on the boat and Mate keeps using
  them for shelter and passage distances, so nothing is lost if you upgrade
  offshore. Helmcentral downloads each one again, one at a time, and replaces
  it only when the download works. That needs internet, so with no signal the
  old square simply stays, and the weekly edit check skips it until it's been
  downloaded again. The Offline coastline page counts them as "awaiting
  refresh". What to do: nothing, but let the boat reach internet for a while
  after the upgrade, and don't switch Offline coastline off until the count
  reaches zero.

- **Pick your collision profile again after the first start.** Helmcentral
  now remembers the boat's last state, so a restart no longer resets the AIS
  collision profile. The first start after this update has nothing remembered
  yet, so it may put the profile back to harbor one last time. What to do: once
  Helmcentral is running, pick your profile again in the collision plugin, if you'd set one by hand.

- **If you turned on Tailscale Funnel on port 8443, turn it off and set it up
  again on 443.** Claude only connects on port 443. What to do: turn Funnel off
  on 8443 and follow **Connect Claude on your phone or the web** again.

### Added

- **A marina's own map can live in Documents and be linked to the marina.**
  Ask Mate for a marina's map and it finds the marina's map page or PDF, if web
  search is on, and gives you the link. You download the file and upload it to
  Documents yourself, because Helmcentral never downloads files from the web.
  Give the document a tag that is the marina's name, or ask Mate to add the tag
  and tap **Apply** on the card. From then on Mate reads the document whenever
  it looks at that marina, for berth numbers and the layout, and the marina card
  shows it under "In Documents:" with a link. Two marinas with exactly the same
  name share their documents.

- **Mate can look over a marina.** Ask about a marina you're thinking of
  stopping at and Mate reads what OpenStreetMap records about it: the berth
  count, fee and power, fuel, a travel lift, a boatyard, the ramp, the pontoon
  arm names, the entrance beacons, the phone and website, and the shops and
  services ashore. It also compares any mapped draught and length limit with
  your boat's draft and length overall, and says so plainly when your boat is
  over one. The map is volunteer-kept, so Mate treats anything it doesn't list
  as unknown, not missing, and tells you to call the marina to confirm berths,
  depth and fuel. It needs the OpenStreetMap place-names plugin and a version
  of that plugin that includes the marina lookup, so update the plugin file
  when you upgrade. Outside assistants can use it too, and a new token starts
  with it switched on. Mate also shows a marina card under its answer, with a
  map of the marina's outline, pontoons and facilities over satellite imagery,
  and the date the map data was last updated. Shops and services ashore are on
  the map once you tap the shop button.

- **Alarms on your phone and in your email now come with a chart.** When one of
  your alarm rules, the house bank rule or a tank level alarm goes off, the
  notification carries the last 6 hours of that reading, with the alarm's limit
  drawn as a dashed line. A tank chart shows both the warning and the alarm
  level. It appears under the message in an email, as an attachment on ntfy, and
  as a picture and the numbers behind it in a webhook. Alarms about anchor
  dragging, a lost instrument connection, collisions and anything raised by
  another device have no chart, and neither do clears. The chart never holds an
  alarm back. If the history takes longer than 3 seconds, or InfluxDB isn't set
  up, the alarm goes out on time with a line saying "Chart left out" and why.
  A tank alarm that gets worse, such as warning to alarm, carries a chart too.
  The alarm email no longer has a "Path:" line with the instrument's internal
  name. It shows the message, state, value and time.

- **Mate can keep places you name.** When you give Mate the position of a spot
  the map doesn't name, such as "Thomas Island South, 020°32.676' S
  149°07.136' E", it now offers to save it. You tap **Apply** and Mate finds it
  by name in every later conversation, instead of searching again. See and
  change your places, or add one yourself, under **Settings → Saved places**.
  Outside assistants that can look up place names find your saved places too.

- **Mate can now work through a long question.** It used to stop looking after
  eight rounds, and a question about a passage with several legs could run out
  of time before Mate wrote anything. Now Mate keeps looking for as long as it's
  finding something new. It answers with what it has when two rounds in a row
  bring nothing new, after 30 rounds, or after 10 minutes of lookups. The answer
  gets its own 2 minutes, so it can't be starved by the lookups, and an answer
  Mate has already started writing when the lookups run out is left to finish.
- **A question Mate couldn't answer stays in the conversation.** Instead of
  vanishing, it shows a line such as "Mate stopped before answering: it ran out
  of time after 11 rounds". It's still there after you reload, and **Run
  details** under it gives the error.
- **Run details under every answer.** Tap **Run details** to see each round, how
  long it took, what it cost, the lookups it made and how the run ended.
  Details are kept for a week, or for as long as an answer is rated, and for 30
  days when there was no answer.
- **Verbose run log.** Turn it on in Settings → Mate to log a line for every
  round of every run, while you're working out why Mate is slow. A failed run
  always logs why, whatever this is set to.

- **ChatGPT can now read the boat.** ChatGPT can't send the header that Claude's
  connector uses, so it signs in instead. It opens a Helmcentral page, you paste
  an outside assistant token and select **Allow**, and that token is used for
  every request after. Tailscale Funnel needs `/.well-known` passed on as well as
  `/mcp`, so add it by following **Give outside assistants a public address**.
  Claude's connector keeps working as it did.

- **Mate can review an alarm the moment it goes off.** Each alarm rule has a new
  switch, **Mate reviews it**, off until you turn it on. You can turn it on in the
  rule editor while Mate is on, and you can ask Mate to set it for you. With
  Mate off, no alarm is reviewed. When a rule
  with the switch on raises its alarm, Mate looks at the reading and what else
  was going on, then writes a short review in a conversation named after the
  alarm. The alarm card says **Mate reviewed this**, shows the first sentence and
  what the review cost, and links to the conversation. A second message, "Mate on
  House Bank Low", goes to the same channels as the alarm, after it, with a link
  if you've set the Address for links. If the alarm clears before Mate is done,
  nothing is sent. The same alarm is reviewed at most once an hour. If a review
  fails, the card says why. Alarms from the boat's network, tank levels, gauge
  bands and Helmcentral's own checks can't be reviewed yet.

### Changed

- **Watch reports say which vessels a repeated Collision Risk came from.** The
  Alarms line used to say only "Collision Risk, 111 times". It now says how many
  vessels raised it and names the three that raised it most, for example "from 31
  vessels, AIS closest approach (most: Bella Breeza 4, Encore 4, Whitsunday
  Bullet 4)". A vessel with no name is counted but not listed. Mate's review
  reads the same figures, so it no longer guesses a cause for them.

### Fixed

- **The boat stays on top of the track in a 3D replay.** Once a replay
  started, the line for the stretch already sailed was drawn over the boat.
  The boat is now drawn last, above the whole track.

- **Outside assistants get the whole passage window.** When ChatGPT or another
  outside assistant ran the passage window, it was told a grid was showing under
  its reply. No grid appears there, so it could leave the day-by-day verdicts
  out of its answer. It now gets the verdicts to write out itself.

- **Mate checks the wind against your course before it judges it.** Asked which
  day to leave on a southbound leg with a northerly forecast, Mate called a
  following wind a head sea, and told you to set passage limits you had already
  set. If an answer talks about wind or sea relative to your course, or about
  your passage limits, and Mate hasn't run the go/no-go check, Mate now runs the
  check and answers again. It also reads your passage limits fresh on every
  question, so it no longer says they're unset when they are set.

- **A collision profile you pick by hand now stays picked after Helmcentral
  restarts.** Helmcentral changes the AIS collision profile when the boat
  anchors, moors or gets under way. It used to treat every restart as one of
  those changes, so an update put the marina back on the harbor profile even
  when you'd chosen another. It now remembers the boat's last state, and only a
  real change of state switches the profile.

- **The steps for Claude on the phone and the web now work.** The help page said
  to turn on Tailscale Funnel on port 8443, but Claude only connects on port 443,
  so the connector said it couldn't reach the address. The page now uses port
  443. If your Tailscale machine already uses 443 to open the dashboard, it shows
  how to run a second, small Tailscale machine just for Claude, so the dashboard
  stays on your tailnet.

## [0.57.0] - 2026-10-30

### Breaking

- **Your alarm rules are now kept in the database.** They used to be in
  `data/alarm-rules.json`. The first time you start this release, Helmcentral
  copies every rule into `data/helmcentral.sqlite`, along with the record of
  which built-in sets it has already offered, so none of them reappear. It then
  renames the file to `alarm-rules.json.imported` and leaves it in the same
  folder as a copy of what you had. The Alarms drawer works as before. What you
  need to do: back up `data/helmcentral.sqlite` from now on. A backup that only
  took `alarm-rules.json` will no longer have your rules. If the old file can't
  be read, Helmcentral won't start and says why, and the file stays as it was.

### Added

- **Use the blend where the wave model has no data.** Near a coast the wave model
  Helmcentral uses, NOAA's GFS-Wave, has no figures for the cell your boat is
  in. A new switch, **Use Open-Meteo's blend where GFS-Wave has no data**, asks
  Open-Meteo's own blend of models for that spot instead. It's off until you
  turn it on. To turn it on, open Settings, find the Open-Meteo Marine wave
  provider, tap its gear icon, switch it on and tap **Save**. When the blend
  supplies the figures, the Wave card says so in its footer, and Mate says so
  when it quotes them.

- **Previous and next on every details page.** Equipment, locations, decks,
  bins, watches, documents and wall displays now have the two arrows at the
  right of the title that passages already had, and the **[** and **]** keys do
  the same. They step through the list in the order you saw it, with the same
  filter, search and sort. The filter, search and sort now stay in the page's web
  address, so going back from a record returns you to the list as you left it. A
  bin steps through the other bins in its location, and a wall display saves a
  name or address you were typing before it moves on. Unsaved edits are held, as
  they are with the back arrow. The wall display page also gets a back arrow in
  place of its trail.
- **Outside assistants can read the boat.** A program on your own computer, such
  as Claude Code or Claude Desktop, can now connect to Helmcentral over MCP and
  ask about the house bank, the active alarms, the alarm log, how a reading has
  behaved, your passages and the maintenance schedule. It gets figures in your
  units and a description of your boat written fresh from your equipment and
  roles. It can only read, it doesn't use Mate or your OpenRouter key, and it
  never gets Mate's conversations or your contact details. Open **Settings,
  Outside assistants** to make a token for each program. The token is shown once,
  you can switch each tool on or off for it, and you can revoke it on its own.
  Until you make a token, every request is refused. It works on your boat's
  network and on Tailscale. Claude on the phone and the web reach it through
  Tailscale Funnel, below.
- **Claude on the phone and the web can reach outside assistants through
  Tailscale Funnel.** Claude's phone apps, claude.ai and connectors added in
  Claude Desktop connect from Anthropic's servers, so they couldn't reach an
  address on your own network. You can now turn on Tailscale Funnel for `/mcp`
  alone, which gives it a public HTTPS address, and add that address as a
  custom connector with its own token. Funnel makes the address public, so the
  token is the only thing that stops a stranger who finds it. If a Funnel
  command is mistyped and shares more than `/mcp`, Helmcentral refuses
  everything else that arrives through Funnel and says so in the log. See
  **Connect Claude on your phone or the web** in the help pages for the steps.
- **Watch reports can show a chart.** A finding about a trend now comes with a
  chart: pressure over 12 hours when it falls, the house bank's charge and current
  over the night it measured, and a tank's level since the last report. Mate can
  attach a chart to a finding it adds. The Watches page draws it under the finding,
  and the email carries it as a picture under that finding. ntfy sends the first
  one as an attachment, and the webhook gets each chart's points and a picture. A
  chart is only drawn from readings Helmcentral recorded. When it can't read them,
  the finding says why instead. If your ntfy server won't take attachments, the
  report goes as text and the run says so. Phone push is unchanged.
- **Watches can notify you.** Each watch now has a **Notifications** section. Pick
  where its report goes: ntfy, email, a webhook or phone and browser push, the
  same channels your alarms use. A new watch starts with every channel that's
  switched on. The default is **Only when it finds something**, which sends a
  report only when it has a finding the last one didn't, so a problem that stays
  doesn't tell you every hour, and tells you again if it clears and comes back.
  A finding counts as told only once a channel has accepted the report, so if
  every channel is off or failing, the run says "Not sent" and why, and the next
  run tries again. **Every report** sends them all. A report arrives
  as its own message at normal priority. It never appears as an alarm, and it
  never goes to SignalK. Email carries the whole report, and the webhook posts it
  as data, described in the new Watch report webhook reference page. A new
  **Address for links** in the Notifications settings, empty until you set it,
  puts a link to the run in ntfy, email and the webhook. The link opens the
  Watches page at that run, even an old one. Each run on
  the Watches page says which channels it reached, or that one hasn't been
  delivered yet and why, and Helmcentral keeps trying for up to 24 hours. Watches
  you made before this send nothing until you pick channels on them. Mate can set
  the channels and the sending rule when it proposes a watch.
- **Watches.** A new **Watches** page, in the sidebar, for regular checks of the
  boat. A watch runs on a schedule you pick: hourly, every few hours, daily at a
  time, chosen days, or hours such as 22:00 to 06:00. Each run builds the same
  short report, in your units: power, anchor, alarms, tanks, weather and
  instruments, whichever you choose. Rules you can change decide what counts as a
  finding, such as an alarm raised, a sensor gone quiet, the boat outside the
  anchor watch radius, a tank moving 10 points, or pressure down 3 hPa in
  3 hours. Mate reads every report and adds its view, and may add a finding but
  never removes one. Each run shows its report, its findings, Mate's review, what
  the review cost and an **Ask Mate about this run** button. Times are on the
  boat's clock, so a watch waits when the boat has no position and says so.
  Every run is kept for a year, runs with findings are kept for good, and you can
  delete any run. Ask Mate for "a check every 2 hours while we're at anchor" and
  it shows a card to apply, and it can run a watch for you straight away. The
  timed watch Mate starts on a reading now appears here too, as a one-off watch,
  and it carries on if Helmcentral restarts.
- **Mate can show you the Depth & Tide tile.** Ask "what's our depth?" or
  "what's the tide doing?" and Mate answers in words, then puts the tile under
  the answer. The newest answer shows the live tile. An older answer shows the
  readings as they were when Mate answered, with the time, so the picture still
  matches the words. A reading the boat doesn't have shows as a dash, and Mate
  says which one is missing. More tiles will follow.

- **Ask Mate about an alarm.** Every alarm card in the Alarms drawer, and every
  row in its History, has an **Ask Mate** button. It opens a new conversation
  with the question already asked, such as "Why did House Bank Low go off?".
  Mate looks at the alarm, the level it fires at, the reading and how recent it
  is, how the reading moved in the half hour either side, how often the alarm
  has gone off in the last week and what else went off nearby, then draws the
  chart. It says whether the reading looks real or looks like a sensor problem,
  and leaves out what it can't show. The alarm card keeps its own words. If the
  level looks wrong for your boat, Mate offers a card to change it, and nothing
  changes until you tap **Apply**.

- **Mate can set up alarms for you.** Say "tell me if the house bank drops below
  50%" and Mate checks the alarms you already have, then shows a card with the
  alarm, where it fires, where it clears and how long the reading has to hold,
  in your units. Nothing is set until you tap **Apply**, and then it's watching
  straight away. Ask "what should I be monitoring?" and it suggests a few
  readings that have no alarm yet, each one a card you can tap. Tank and gauge
  alarms are still changed on the tank's equipment item or the gauge.

- **Barometer alarms say what the move means.** A 6 mb move in three hours is
  strong wind, 10 mb is a gale, and a 24 mb fall in a day is a weather bomb.
  The card says which, and gives the wind to expect.

- **Mate gives a boat status in one go.** Ask "how's the boat?" or for a quick
  update and Mate answers with figures under Power, Tanks, Outside and Boat: the
  house bank, solar and DC load, each tank, depth, true wind and gust, pressure
  and how it has moved over three hours, engines, anchor, alarms, and how far
  the boat is from your planned stay. It finishes with up to three things worth
  a look, such as a sensor gone quiet, or the house bank draining faster
  overnight than it usually does, put as a question and never as an alarm. A
  reading it can't get is left out with the reason, never filled in. Figures
  are rounded the way an instrument shows them, such as 761 W and 11.3 kn.
- **Mate can draw a wind rose.** Ask "where has the wind been coming from?" and
  Mate shows petals for each compass direction, split by wind speed in your
  units, with calm and gusts noted.
- **Fix two items' sources the wrong way round in one save.** On an item's
  **Source** list, a source that another item has now shows its reading and who
  has it. Pick it and the Save button becomes **Swap sources**, or **Move
  source** when the item has nothing of that kind to hand back. Before, you had
  to clear one item, change the other and go back.
- **Mate can summarise your passages for any dates.** Ask "how far did we go in
  August?" or "where did we stay longest?" and it adds up the passages in those
  dates, with the stays worked out from the gaps between them.

### Changed

- **A deck's plan picture is uploaded where it will appear.** A new deck shows
  **Upload plan** under **Locations on this plan**, in the space the picture
  will fill. Once the plan is up, **Replace plan** sits under it. The separate
  Plan image section is gone.
- **Times on screen now follow the boat's time zone, not the device's.** The
  clock, tide times, sunrise, alarm times, passage dates, the "Off since" time
  on an engine tile and every other time you read are now in the zone the boat
  is in. A phone or tablet ashore, or a wall screen left on UTC, shows the same
  time as the boat. The clock tile says "last fix" when the zone is kept from
  the last good position, and "UTC · no position yet" before the first position
  arrives. Times you recorded yourself, such as when a document was uploaded or a
  checklist step was ticked, stay on the device's own clock. There's nothing for
  you to do.
- **The Tanks tile lists tanks by name.** Within each tank type the tanks are
  sorted by name, so Fuel Port Aft and Fuel Port Fwd sit together. A faint
  line separates one tank type from the next.
- **Mate can set a tank's alarm levels.** When you ask it to change an item's
  tank warn level, alarm level, or to switch a tank's alarms off, it can now
  propose that, and the same checks apply as on the item page. The alarm level
  has to be further into the bad side than the warn level, and both stay between
  0 and 100 percent.
- **A barometer alarm's clear point moves under the card.** "Clears once the
  rise eases to 5.5 mb" now sits beside the time it was raised, in the alarms
  drawer. The banner across the top shows what is happening and no longer says
  how it clears.

- **Mate's charts read right.** Asked about the wind, Mate used to draw speed
  and direction on one chart with two scales, and the direction was in radians.
  Now readings in different units each get their own panel, stacked on one time
  scale. Directions are in degrees, marked °T or °M, drawn as dots on a scale
  that runs from north round to north. A direction is averaged properly, so a
  wind swinging between 350° and 10° comes out as north and not south. When
  there is no average direction, Mate says so. Each line also shows a pale band
  from its lowest to its highest reading, which for wind speed is the gusts.
  Charts Mate drew before this still open and show in the new layout.

- **The engine cluster's settings are split into tabs.** Dial, Readouts,
  Footer and Fuel each have their own tab, so you no longer scroll past every
  slot to reach the one you want. On a wider screen, a small picture of the
  card shows which part you're editing. The footer rows fold shut and say what each one shows, or
  **Not shown**. When **Save** is greyed out, the line beside it says what's
  missing, and a tab with an empty slot has an amber dot.

- **Mate tells your season from the Passages page.** Ask it to summarise the
  season, a cruise or a trip and it now reads the passages you've recorded, with
  their place names, distances, fuel, ratings and notes. Before, it counted runs
  of logged speed over the last 60 days, so a season came back with a fraction of
  its passages. It tells the story in order, then the longest legs and the
  longest stays. Dates you give it, such as "August", are days on the boat's
  clock. A passage still under way is mentioned apart and not counted until it
  ends. If the Passages page has nothing to read, Mate says so.

### Fixed

- **No more flat calm where the wave model has no data.** Over a bay or anchorage
  close to land, the wave model could report every figure as zero, and the Wave
  card showed "0.0 m from the N" with a flat line, as though the sea were
  glassy. A wave with no period isn't a wave, so Helmcentral now treats those
  hours as having no data. At the boat's own position the Wave card and the
  Forecast Conditions tile now say in quiet grey text "The wave model has no
  data at this position", with no Retry button, and the sea temperature still
  shows. For a place you have searched for, the card says there is no wave
  forecast for that spot, as before. Mate tells you the same when you ask.

- **Applying Mate's changes now updates the page you are on.** If you had
  Decks, Equipment, Maintenance or the vessel details open beside Mate and
  tapped Apply, the page stayed as it was until you reloaded it. It now shows
  the new decks, locations, bins, equipment, maintenance and vessel details as
  soon as you apply them. Apply also shows a short "Applied 3 changes" message,
  so you can see it went through.

- **The boat's clock now follows daylight saving and half-hour zones.** It used
  to be worked out from longitude alone, which put a boat in Sydney an hour out
  all summer and a boat in Adelaide half an hour out. Helmcentral now finds the
  time zone for the boat's position, so Sydney is on UTC+11 in summer and
  Adelaide on UTC+9:30. Offshore it uses the ship's zone for the longitude.
  Mate, the Watches page, passages and the forecasts all use the same clock, and
  a forecast for a place you ask about uses that place's own time. If the
  position drops out, the boat keeps the zone of its last good position and Mate
  says "last fix". Before the first position ever arrives, times are UTC and
  Mate says so. There's nothing for you to do.
- **Watch reports are shorter and stick to the facts.** Repeated alarms are
  grouped by title, with how many times, the first and last time, and "active
  now" when the alarm is still going. Times say "yesterday" or the day when they
  aren't today, and a first report says "in the last 24 hours". The count covers
  every alarm in the period. Mate's review of a report is shorter, doesn't
  repeat the report, and sticks to what the figures show. It no longer says an
  alarm cleared when it didn't, or suggests changes the figures don't point to.
- **Collision Profile Not Changed no longer opens a fresh entry each time
  Helmcentral restarts.** The entry still open from before is picked up, kept
  up to date and cleared when the profile changes.
- **Collision Profile Not Changed now shows in the Alarms drawer while it
  stands.** It was raised but never listed as active.
- **The collision profile alarm no longer piles up.** When Helmcentral couldn't
  change SignalK's collision profile, it added a new entry to the alarm history
  every time the boat went from anchored to under way and back. One refusal now
  stays as one entry, and its card is updated if the reason or the state
  changes. The card also says what went wrong in plain words, such as SignalK
  refusing Helmcentral's login, and is titled Collision Profile Not Changed.
  Entries already piled up in your history stay there and don't clear by
  themselves.

- **Mate's answers about an alarm are plainer.** Asked why an alarm went off,
  Mate no longer quotes paths, rule ids or lists what it couldn't find. It says
  when an alarm keeps going off, and ends with what to check next when the cause
  points to something you can act on, such as giving Helmcentral's SignalK user
  read access. It also no longer calls Helmcentral's own checks a deleted rule.

- **Mate can give a passage distance through the islands.** Asked how far
  Goldsmith Island was from Airlie Beach, Mate used to say the coast was too
  intricate and ask you to plan shorter legs. It now gives the distance by
  water, 37 nm for that run. Mate still asks for shorter legs if a run is over
  300 nm, or if a stretch of coast is so broken that it can't search it.

- **Engine Cluster footer parts now pick their reading from the equipment.**
  Choose the starter battery for the footer and the tile sets its voltage from
  what the battery is sending. Before, you had to type the reading yourself, and
  if you didn't, the part was dropped on save and the tile showed `--`. If the
  equipment isn't sending the reading the part needs, the field says so and lists
  what it does send. Helmcentral won't save a footer part with equipment and no
  reading. Open the tile's settings and check any footer part that stayed blank.

## [0.56.0] - 2026-10-28

### Breaking

- **Mate now needs the offline coastline to give a passage distance.** Ask how
  far it is to a place, or for the time and fuel to get there, and Mate finds
  the shortest way by water, round the islands and headlands in the way. Before,
  a place on the far side of an island came back as the line across it, so the
  run looked shorter than it was and the time and fuel were too low. Turn on
  **Settings → Offline coastline** and let the squares round the boat download.
  Until then, or if a square is missing, a position is on land or no water joins
  the two places, Mate says it can't give a distance and why. It never falls
  back to the straight line.

- **Engine Cluster fuel bars no longer raise alarms or set their own colours.**
  A fuel bar now takes its colours from the tank's alarm levels, and the tank
  raises the alarm. Fuel bar zones you set before are ignored. Open the tank's
  equipment item and check **Tank levels**, or change the defaults for every
  fuel tank under **Settings → Alarms → Tank levels**. A fuel bar that was
  bound only to a SignalK source, with no tank equipment item behind it, no
  longer raises a low fuel alarm. Add the tank as equipment to get one.

### Added

- **Mate can measure a leg between two places.** Ask how far one place is from
  another and Mate gives the distance by water and the course of the first leg,
  starting from the place you name rather than the boat.

- **Previous and next on a passage.** Two arrows at the right of the passage's
  title step to the passage that started later or earlier, within the list you
  opened it from, and the **[** and **]** keys do the same. The ends grey out
  instead of wrapping. Unsaved edits are held, as they are with the back arrow.
- **Zoom and fit buttons on the passage map.** **Zoom in**, **Zoom out** and
  **Fit track** sit under the 3D and satellite buttons. They grey out whilst a
  replay is playing.
- **Tank alarms.** Helmcentral now raises its own alarm when a tank gets low, or
  when a waste tank gets full, for any tank that has an equipment item. Fuel and
  fresh water warn at 20 percent and alarm at 10. Waste warns at 80 and alarms
  at 90. The level has to hold for a minute before the alarm is raised, and it
  clears once the tank is 5 percentage points back. The card is named for the
  tank, such as "Fuel Port Fwd Low", and shows the level and the litres left,
  with where it clears underneath. You can change the defaults under **Settings
  → Alarms → Tank levels**, give one tank its own levels, or switch a tank's
  alarms off on its equipment page.

- **Move a sign in time.** With a sign picked in the replay's sign editor,
  **Move sign here** puts it at the moment the slider is on, and **−1 min**,
  **−10 s**, **+10 s** and **+1 min** shift it a little at a time while the
  replay jumps to the new moment. For a sign with a photo, **Photo**, then
  **Back to photo time** puts it back where the photo was taken. You no longer
  have to delete a sign and add it again to change when it appears.

### Changed

- **The Tanks tile warns fuel at 20 percent.** It used to warn at 30. The tile
  and the fuel bars now use the same levels as the tank alarms, so the colour
  you see is the alarm you get.

### Fixed

- **The Nearby map's boat trail keeps up with the boat.** The trail used to
  redraw only about once a minute, and it stopped altogether while nearby
  places were failing to load. It now follows the boat every few seconds.
- **The dashboard does much less work while it sits open.** Every time
  Helmcentral checked the forecast, the tide, the route or the CZone
  switches, it used to redraw every tile on the page, even when nothing had
  changed. Now a tile redraws only when something it shows changes, so an
  older tablet or the wall display has more to spare.
- **A wall display with a map page no longer slows down and freezes after a few
  hours.** The screen used to rebuild every tile on each page change, and a
  small kiosk board never gave that memory back. Pages now stay loaded and only
  the one showing is visible. A camera embed still loads when its page comes up
  and lets go when it leaves.
- **The passage map no longer keeps redrawing while the replay is paused.** With
  3D on, the map redrew many times a second even when nothing was playing, and
  Chrome flagged the Passages tab as slowing the browser. It now draws only
  when the boat moves.
- **Tiles no longer say there's nothing there before the boat has reported.**
  When a page first opens, the Autopilot tile used to say no autopilot was
  detected, the Solar tile said there was no controller data, and the
  Alternator tile said the engines weren't running, all before Helmcentral had
  heard a word from the boat. Each now shows a dash until its first reading
  arrives. The Alternator tile also shows `--`, not "Engines not running", when
  no engine is set up in the roles or none is reporting, because it can't tell
  either way.
- **The header no longer says "At Anchor" before the boat has reported.** When
  a page first opened, the Vessel tile showed "At Anchor" for a moment whether
  or not the boat was. It now shows only the model until the boat's state
  arrives. The clock shows dashes until it has the boat's time, rather than
  the time on the screen you are using.
- **The anchor map no longer says there's no radar before the radar has
  reported.** When a page first opened, the greyed radar button on the anchor
  map said no radar was configured. It now says it is waiting for radar data
  until the first radar report arrives.
- **The anchor watch's automatic raise notice no longer comes back on every
  reload.** After Helmcentral raised a watch on its own, opening or reloading
  the dashboard showed "Anchor watch raised automatically" again, as if it had
  just happened. It now shows only when a raise happens while the page is
  open.
- **Documents, Passages, Inventory and Settings no longer redraw on every
  instrument update.** They sit still until something on the page changes, so
  they use less battery and processor time, and the Passages map stays smooth.
- **Gauges, Engine Cluster, gauge group and lamp tiles redraw only when their
  own reading changes.** They used to redraw every second when any instrument
  updated, so a busy dashboard page now uses less battery and processor time.
  Switching pages, or the wall display moving to its next page, still shows the
  last reading straight away.
- **The alarm banner, the Alarms page and the lamps redraw only when an alarm
  changes.** Helmcentral checks the alarm list every two seconds. It used to
  redraw the whole dashboard each time, even when nothing had changed, so a
  page now uses less battery and processor time whilst alarms are up.
- **Wind, depth, position and the other boat tiles redraw only when their own
  reading changes.** A new position no longer redraws the Wind tile, and a
  reading that's only a second older doesn't redraw anything. The dashboard
  used to redraw every tile each second, so it now uses less battery and
  processor time, and the last reading still shows straight away when you
  switch pages.
- **The Alarms page no longer says All clear before it has heard from the
  boat.** Until the first alarm list arrives it says **Waiting for the alarm
  list**, and the CHK lamp shows no data instead of clear. A page you open
  later always shows the last list Helmcentral received, never an empty one.

## [0.55.0] - 2026-10-26

### Added

- **Rate a passage.** A passage's edit panel has a **How it went** section with
  **Comfortable**, **Lively** and **Shouldn't have gone**. It saves as soon as
  you press it, and pressing the chosen one again clears it. A passage you
  sailed from a Mate weather window now also shows a **Planned with Mate** line
  under its route, with the day and verdict you sailed, a way to correct what
  Helmcentral recorded, and a link back to the chat if it still exists.

- **What you did with a passage plan is kept.** On a Mate weather window card
  you can mark **Went** (for a day on the card), **Stayed** or **Just looking**,
  and change it whenever you like. Helmcentral fills it in for you, marked
  "(inferred)", when the boat leaves on a planned day, within 4 hours of the
  plan and within 2 NM at each end of the first leg. It marks the card Stayed
  once the days have passed. Cards from before this update have no line.

- **Merged passages keep their legs.** Merging passages now leaves each one
  drawn in its own colour, with a sign named for the place where they met, and
  you can merge several at once from the passages list or from View together.
  A new **Starts a new leg** switch in the sign editor starts a fresh colour
  anywhere on a passage. The colours show on the map, the replay, the exported
  stills and the blog map, and splitting within a minute of that sign cuts at it and gives both halves the name
  back.

- **Choose the corner and zoom of the overview map.** On the passage replay,
  with Overview map on, the slider icon beside it puts the small map in any
  corner and makes it wider or closer by up to three steps. The choice is saved
  with the passage, and the blog embed and the still images draw it the same
  way. A passage you have not set keeps today's look, top right at the automatic
  zoom.

- **Settings → Offline coastline links to running your own Overpass server.**
  The coastline squares come from the same map server as place names, and a
  server aboard fills them far faster than a public one. The link opens the
  how-to in the help.

### Changed

- **The weather window card shows the wave period.** A wave line now reads
  "Waves 1.8 m · 6 s abeam" when the forecast has a period, so you can tell a
  short, steep sea from a long swell of the same height. There's no new limit.

- **Tidier replay bar.** The replay length is now one list instead of four
  buttons, and every choice is named by how long the replay runs: 60 s, 30 s,
  15 s or 8 s. Slow, Normal and Fast are now 30 s, 15 s and 8 s. Overview map
  is a switch, with its placement button beside it in the same box. The
  placement button stays there, greyed out, while the overview map is off.

- **Help pages rewritten to read the way you'd say them.** Every help page now
  uses shorter sentences and everyday words. Paragraphs that walked through
  several cases are now lists, one case per point, so it's quicker to find the
  one that applies to you. The contents page also links the anchor watch,
  alarm threshold and alarm notification guides and the Tiles, Alarm rules and
  Mate lookups reference pages, which were missing from it.

- **The Anchor Watch page is all map.** Depth, tide and the low-water clearance
  warning now sit in the readout panel in the map's top-left corner, above
  current, distance, bearing and radius, instead of in a card above the map.
  Drop and Raise float over the bottom of the map rather than taking a row
  under it. Adjust is the icon in the map's control stack. The chart now
  centres the boat and anchor in the part of the screen the panel leaves clear.
  On a phone the quiet low-water clearance line is left out; a shallow-water
  warning always shows. With no GPS fix, or on a display that cannot
  draw the map, the readings card and the Drop/Raise row stay as they were.
- **The overview map on the replay now frames the coast the way the blog embed
  and images do.** It shows a little more of the surrounding coast than before
  at the automatic zoom.
- **The power catamaran on the passage replay looks like a power catamaran.**
  Boats set to the power catamaran hull type are now drawn as two slender hulls
  with fine bows, open stern steps down to swim platforms, a salon with a
  near-vertical windscreen, and a flybridge with an enclosed helm under a
  hardtop. The boat is drawn to the length overall and beam in your vessel
  details.
- **Bigger photos on passage signs.** In the passage replay and in an exported
  blog card, a sign now shows its photo across the top of the card, with the
  title and note underneath, instead of a small thumbnail beside them.
  A sign with no photo stays a compact text card.
- **The camera shot you are editing is named.** On the passage replay, with
  Camera on, a line above the shot's settings reads "Shot 2 of 3 · from 09:41
  to 10:20" (with dates on a multi-day replay). The picked mark on the scrubber is larger and ringed so it is not
  mistaken for the playhead, and hovering any mark shows its number and time.

### Fixed

- **Hours with no wave forecast no longer pass as calm.** Where the wave
  forecast has no height for an hour, the weather window card now lists wave
  height under "Not checked". And where it has a height but no direction, the
  card no longer reads the sea as coming from the north. It compares the
  height with your wave limit for each sector and uses the answer if all three
  agree, because then the direction can't matter. Otherwise it lists
  "Not checked: wave direction". The Open-Meteo Marine plugin is rebuilt with
  the change, so there's nothing to do on upgrade.

- **Sign cards near the edge of the map are no longer cut off.** A card now
  slides sideways to stay inside the map, or drops below its point when there
  is no room above it, and keeps doing so as the camera moves during replay.
- **Passage replay no longer wobbles.** The camera and the boat turn smoothly
  with the course instead of twitching at every fix.

## [0.54.0] - 2026-10-24

### Added

- **See the forecast for a marina you're booked into.** On the Forecast page,
  choose **Plan a stay**, find the place by name and give your arrival and
  departure dates. A button beside the heading then switches the page to that
  place and back to the boat. The ten days show which are yours; days past the
  forecast say "No forecast yet" and when they will arrive. Times, tide station,
  warnings and the upper-air trend are the place's, and the heading always says
  it is not the boat's position. The dashboard, the clock and the alarms keep
  using the boat's own position. The stay disappears the day after you leave.
  Mate can read it and can propose one for you to apply.
- **Use an Overpass server on your own network.** Place names, Nearby and
  Mate's place lookups can now use an Overpass server aboard over plain http,
  for example `http://192.168.1.20:12345/api/interpreter`. Plain http is
  accepted only for addresses on the boat's own network: private and Tailscale
  addresses, `localhost`, a single word such as a Docker service name, and
  names ending `.local`, `.lan`, `.internal`, `.home.arpa` or `.ts.net`. Every
  other server still has to be https. Add the server's address to the plugin's
  allowed hosts and restart Helmcentral, as for any other server. Steps are in
  [Run your own Overpass server](https://github.com/gterrill/helmcentral/blob/main/docs/how-to/run-your-own-overpass-server.md).
- **Stop showing an alarm you can't act on.** Alarms raised by other devices on
  the boat, such as the plotter's Waypoint Passed, now have a **Stop showing**
  button on their card in the alarms drawer. Confirm it and that kind of alarm
  leaves the board and the banner, and stops reaching your phone, other
  notifications and Mate, whichever device raises it. Safety alarms (man
  overboard, fire, flooding, anchor, collision, grounding, distress calls, radar
  guard zones and anything marked as an emergency) never have the button. Find
  what you stopped, with the date, under Settings → Alarms → Ignored alarms, and
  choose **Restore** to see it again. Settings → Alarms → Ignored sensors now
  shows its dates too, and your existing ignored sensors carry over on their own.

### Changed

- **Place lookups reach twice as far.** Searching for a place by its full
  name, from the Forecast page or by asking Mate, now looks up to 200 nautical
  miles from the boat instead of 100. A partial name still searches the
  nearest 20.
- **Pick a sign to edit from a list.** The Signs panel in the passage replay
  now shows every sign as a button in time order, with its photo, title and
  time. Press one to jump to it and edit it. The marks on the scrubber and the
  pins on the chart are also bigger and easier to hit.
- **The plotter's route alarms read plainly.** "Perpendicular passed" is now
  **Waypoint Passed** and "Arrival circle entered" is now **Arriving at
  Waypoint**, each with one sentence saying what it means.
- **Offline coastline no longer downloads squares that are all land.** Squares
  with no part of them within 20 nm of the sea, such as the interior of a
  continent, are skipped, so the first fill finishes sooner and uses less of
  your data. Settings → Offline coastline says how many were skipped. Squares
  you already hold are kept. Asking Mate for the shelter at an inland position
  now says the spot is inland.

### Fixed

- **A web page tile that runs a few pixels past a wall display's edge no
  longer goes blank.** It is now trimmed to the screen instead. On a wall
  mounted upside down, a live camera picture still needs the camera page's own
  wall mode (HelmCam's kiosk view) to show.
- **A sign you opened on the chart no longer stays up through the replay.**
  Pressing Play now closes it, so each sign shows only for the time it is set
  to.
- **The "SignalK found" prompt no longer appears after an update restart, and
  never offers the server you already use.** It now waits until SignalK has
  been unreachable for a full 30 seconds, with the live feed connected, before
  searching, and leaves out the server you have saved, including when you
  saved it by name such as `boat.local`. If a search fails it tries again a
  minute later, and if the settings cannot be read during a restart it keeps
  trying to read them rather than treating the boat as unconfigured.

## [0.53.0] - 2026-10-24

### Added

- **Signs go into the blog card.** The Export menu has an **Include signs**
  switch, ticked to start with, with a line such as "5 signs, 3 photos" for the
  passages you are exporting and the size of the card. Readers see your signs
  as markers on the track at rest and cards on a line from the track while the
  replay plays, by the settings you gave them, and can open a photo large while
  the replay is paused. Photos are shrunk to 960 pixels on the longest side and
  saved again as new files, so the position and camera details inside the
  original do not go on your blog. A card can be at most 3 MB: over that, Copy
  and Download stop and name the largest photos, and you untick **Include
  signs** or take photos off some signs. A photo that cannot be read stops the
  export and names the sign. A card already on your blog does not change:
  export again to pick this up.
- **The blog map plays the 3D replay.** The blog embed and the downloaded page
  now show the land standing up, your boat as a model and the camera shots you
  set, with a **3D** switch in the Export menu that starts the way the passage
  map's 3D button is set. Readers get the hills and the sky, the camera follows
  or circles the boat and slows where you set a pace, and your chosen play
  length stretches by those paces. A reader can take hold of the map and the
  camera leaves it to them until the next shot. Without shots the card plays as
  before. The reader's browser now also asks Amazon's public elevation data for
  the land heights and, with a hull type set, a public software library for the
  boat model; nothing goes through the boat. A card already on your blog does
  not change: export again to pick this up.
- **Pin notes and photos to the passage replay with signs.** A **Signs** button
  on the replay bar opens a sign editor. Add a sign at any point on the slider
  with a title and a short note, or add a photo and it is placed where it was
  taken, from the time stored in the picture (read in the boat's time zone if the
  photo has none), and the editor shows the time used. A sign shows as a card
  as the boat passes, always, or from then on, and only two show at once. Before
  you press Play every sign is a small mark on the track, and tapping a card
  while the replay is paused opens its photo. Photos you upload are kept in a
  Documents folder called Passage photos. Signs survive splitting and merging
  passages.
- **Direct the passage replay with camera shots.** A **Camera** button on the
  replay bar opens a shot editor. Add a shot at any point on the slider, then
  choose Overview, Follow (chase the boat from astern, abeam or any angle) or
  Orbit (circle her), with its own zoom and pitch, and a pace of full, half or
  quarter speed to slow a stretch down. Shots show as marks on the slider and
  survive splitting and merging passages. With none, the replay frames the
  track as before. There is also a 60 second replay length. If your device asks
  for reduced motion, the camera cuts between framings instead of moving.
- **The replay shows your boat as a model.** With 3D on, the marker becomes a
  sailing or power monohull or catamaran to match the hull type set under
  Anchor Watch settings, sized from your vessel's length and beam and pointing
  along the course she is sailing. It stays at least about 40 pixels long when
  you zoom out; with no length recorded it is drawn at that size at every
  zoom, not to scale. With no hull type set, 3D off or the terrain unavailable, the
  plain dot stays.
- **Mate can tell you which wind directions an anchorage is sheltered from.**
  Ask about a bay or a position and Mate reads the charted coastline and reefs
  around it, then reports the compass arcs it is sheltered, partly sheltered
  and exposed from, with how far the nearest land or reef is in each direction.
  When you are weighing anchorages against a forecast, it sets those arcs
  against the forecast wind for the stay. Inside a reef it gives the reef's
  width each way and says that reef shelter depends on the tide. It is an
  estimate from the chart: it cannot see wind bending round a headland, gusts
  down a valley or swell wrapping a point, and Mate says so.
- **An offline coastline, kept aboard.** A new **Offline coastline** section in
  Settings downloads the coastline and reefs for every 1° square within 200 nm
  of the boat, in the background and nearest first, and keeps squares you have
  downloaded before. Mate's shelter answer reads it, so it works with no
  signal. It is off until you switch it on, because filling it uses the
  internet. A map shows what is held, how old each square is, and any square
  that failed and why. If the public map server rate-limits or refuses the
  boat, the page says so and when it will try again, and nothing is marked as
  failed. A full set (around 50 squares at 200 nm) takes 40 to 60 minutes on a
  good link. Once a week Helmcentral checks whether the public map has
  changed inside each square; the page shows how many edits since, and an
  **Update** button downloads those squares again when you choose. **Clear
  coverage** deletes everything. Where the coastline is off, missing, or still
  downloading, Mate says exactly that instead of guessing. It needs the updated
  OpenStreetMap place-names plugin that ships with this release; with an older
  copy the page says the plugin is too old. Areas across the 180° meridian or
  near a pole are not covered.
- **The passage replay can show the land in 3D.** A 3D button beside the
  satellite button tilts the map and raises hills and headlands, with the sea
  kept flat so the chart and photographs lie level on the water. You can drag to
  turn and tilt the map. It is on by default and remembers your choice
  separately; switch it off for the flat map as before. If the elevation data
  cannot be fetched the map says "Terrain unavailable" and stays flat. The
  overview map stays flat.
- **The replay draws the track as the boat sails it.** The line is solid up to
  the boat and faint ahead of it, instead of lighting a whole passage at once.
- **The passage map can show satellite photographs.** A satellite button in the
  top right corner switches the map between the chart and aerial photography,
  with the track edged in white and place names kept on top. It is on by
  default and remembers your choice separately from the Anchor Watch map. Saved
  pictures (the 1200 × 630 and 2:1 images) follow the button and carry the
  photograph credit when photographs show; if any of the photographs cannot be
  fetched the picture is not saved, rather than saved with a patch missing.
  The blog embed is unchanged and always shows the chart. The overview map in
  the replay moves down a little to make room for the button.

### Changed

- **The anchor swing trail now shows everything since the anchor went down,
  and survives a restart.** It used to hold only the last hour and a half or
  so, which on a long night left a small scribble hidden under the boat
  arrow, and it was lost whenever Helmcentral restarted. It is now kept
  until the anchor is raised. A point is saved when the boat has moved a
  metre or a minute has passed, and the newest 10,000 points are kept and
  drawn. Moving the anchor position starts the trail again; changing only the
  radius does not. If the trail cannot be restarted, dropping, moving or
  raising the anchor now reports the failure instead of carrying on.

### Fixed

- **An upside-down wall display with room to spare starts at the top left.**
  Below magnification 1, the pages sat in the bottom right corner with an
  empty band along the top and left edges, and the bottom row could fall under
  the screen's frame. The spare room now goes along the right and bottom
  edges, as on an upright screen.
- **Mate no longer moves the page when an answer finishes.** If you scrolled
  to keep reading while an answer was still being written, the view jumped
  away from where you were reading as soon as it finished, often back to an
  earlier question. It now stays where you left it.
- **The chart works again on a new install or after clearing the map cache.**
  Carto changed the map style Helmcentral draws its chart from, and a boat with
  nothing stored yet got a blank chart. Helmcentral now reads the new style, and
  keeps place names for islands, bays, straits, marinas and peaks. Some water
  names in the Whitsundays (Cid Harbour, Nara Inlet, Hayman Channel) are not in
  Carto's new data and no longer appear.
- **The Battery & Power dawn figure no longer shows tonight's state of charge
  as tomorrow's when the bank's capacity is unknown.** Without a capacity
  there is no charge rate, and the tile treated that as a bank holding steady:
  79% at 22:00 read as 79% at dawn while the bank discharged at 35 A. It now
  shows `—`, and the hover says whether the bank's capacity or its current is
  missing. A bank sitting at rest now reads `+0.0 %/h` rather than `—`, so a
  steady bank and an unknown rate no longer look the same.

### Breaking

- **The stored chart is dropped on the first start after upgrading.** Carto's
  new map data cannot be drawn from what was saved for the old, so Helmcentral
  deletes the saved chart tiles, style and fonts and fetches them again as you
  use the chart. Do this while you have an uplink: open the chart over the
  areas you will need before heading out of range. Saved satellite imagery is
  not touched.

## [0.52.0] - 2026-10-22

### Changed

- The engine cluster no longer shows a RUN tab while the engine is healthy;
  WARN or ALARM now shows in the tile's title row. Engine hours sit in the dial
  centre, under the scale note. The card is shorter, and the tile can be
  resized down to five columns by eight rows (it was six by fourteen), so it
  no longer carries empty space above and below the card.

### Fixed

- **Disconnecting shore power no longer raises "Instruments Silent" for the
  shore charger.** When your boat reports its AC input switching to battery
  (a Victron GX does), a device whose last report was within a minute of the
  switch, before or after, is left off the card. A device that goes quiet on
  shore power, or more than a minute from the switch, is still reported.

## [0.51.0] - 2026-10-21

### Breaking

- **The Routes page is gone.** Saved routes are no longer kept; plan and
  activate routes on your chartplotter or in a SignalK app. The Route tile now
  shows the route SignalK is navigating, or the next waypoint when the plotter
  only sends a go-to, and does nothing when tapped. If SignalK names a route
  that cannot be read, the tile keeps the next waypoint and says why the route
  details are missing. The arrival time uses your
  speed over the ground alone, so it is blank while you are stopped. The
  Nearby map and the clock follow the same route. What to do on upgrade: if you
  want to keep a route you planned here, recreate it on your plotter first; the
  old `routes.json` file in the data folder is no longer read and can be
  deleted. The `ROUTES_FILE` environment variable is gone too; remove it from
  your compose file if you set it. A bookmark to `/routes` now opens the
  dashboard.

### Added

- **Rate Mate's answers.** Under each answer Mate gives you in the chat there
  are now a thumbs-up and a thumbs-down, with an optional short note about what
  was good or what was wrong. Tap the thumb you chose again to take the rating
  back. A rating stays with the answer and shows again when you reopen the
  conversation; older answers you never rated cannot be rated later. Helmcentral
  also keeps which lookups Mate made for each answer so it can be traced:
  kept for rated answers, cleared after seven days for the rest.

### Changed

- **Engine and equipment lists offer only real sources.** A source is offered
  for an engine only if it reports RPM, and likewise voltage for a battery,
  level for a tank and so on for each kind. A source that carries a single stray
  reading, such as `propulsion.0` with only exhaust temperature, is no longer
  listed. Helmcentral now keeps its own record of what the boat reports, so an
  engine that is switched off is still listed once Helmcentral has seen it
  report, marked "Not reporting now" with the day it was last seen (for up to 90 days). On a new
  install, Discovery says since when it has been watching. If you log to
  InfluxDB, Helmcentral reads that log once to start the record, so
  switched-off engines are listed straight away; InfluxDB is not required. This
  applies to Discovery, the Roles lists and the Source list on an item's page.
- **Mate no longer works from saved routes.** It no longer finds waypoints from
  saved routes when you ask about a place, and it no longer offers to create a
  route after a passage recommendation.

### Fixed

- **An engine set to a source that never reports RPM is flagged.** An item
  whose source reports other readings but has never reported its own shows a
  red warning in Discovery, under its role and on its own page, and the Engines
  step in Setup stays open and names the item and the source. Helmcentral says
  this only after watching the boat for a week with SignalK connected (or reading a
  history log); until
  then, and for a source it has never seen, the step stays done and says it
  couldn't check yet. If an engine item was set to the wrong source, choose the
  one that reports RPM on the item's page.
- **Mate's passage time estimate says which engine reading is missing.** When
  an engine's fuel rate or RPM was not logged in the window, the answer names
  the engine instead of "no underway history", and points at its source in
  Settings when that source has never reported RPM.
- **The weather window card no longer fails when Mate gives both a passage time
  and a speed.** The passage time is used and Mate is told the speed was ignored.

## [0.50.0] - 2026-10-20

### Breaking

- **Passage limits are no-go only.** **Settings → Mate → Passage limits** now
  asks for two figures per wind sector: the no-go wind and, if you want waves
  checked, the no-go wave height. Marginal is worked out as 70% of no-go, and
  gusts are judged against the no-go wind plus 10 knots, so there are no gust
  or marginal boxes any more. **Wind against tide** is now one number, **Reduce
  wind limits by**, in knots: while the stream runs against the wind, the no-go
  wind comes down by that much, marginal follows at 70% of the lowered figure,
  and gust limits do not change. A marginal cell on the weather window card
  says what made it so, such as "Wind SE 12 kn ahead (marginal from 10.5)".
  What to do on upgrade: open **Settings → Mate → Passage limits** and check
  your no-go wind and wave figures, which carry over. Your marginal and gust
  figures are dropped, because they are worked out now; compare the card's
  marginal and gust results with what you meant. If you had set a wind against
  tide band, it is dropped too, and the check stays off until you enter a
  reduction. Settings pages left open from before the upgrade must be reloaded
  before saving.

### Fixed

- **Mate now grades your passage.** Asking whether or when to go, or for the
  outlook on a trip, now makes Mate check the trip against your passage limits
  and show the go/no-go card alongside its briefing. Before, it gave the
  briefing alone and the card never appeared. If the limits are not set, Mate
  tells you to set them in **Settings → Mate → Passage limits**.

## [0.49.0] - 2026-10-20

### Added

- **Passage limits.** **Settings → Mate** has a new **Passage limits** group:
  marginal and no-go levels for wind, gusts and wave height, set separately for
  wind ahead, abeam and astern, plus a wind-against-tide limit and a
  daylight-arrival switch. Nothing is filled in for you. While Mate is on, the
  Setup list shows **Passage limits** as an optional step that never holds up
  the rest of setup.
- **Which days can we go?** Ask Mate about a trip in legs, with stays along
  the way, and the answer comes with a grid card: one row for each departure
  day, one column for each leg, and in each cell go, marginal, no-go or no
  data, with the times and the figure that decided it. Each leg is judged on
  the day it would actually sail, against your passage limits for the wind
  angle on that part of the course. Anything not checked, such as wave height
  with no wave forecast, is listed rather than passed.
- **Charts from Mate.** Ask Mate to chart any logged reading, such as
  alternator current against house bank state of charge or engine RPM against
  load, over time or one against the other, and across date ranges you name
  for a before-and-after. The chart appears under the answer and redraws when
  you change its dates.

### Fixed

- **Alarm units.** Alarm cards and notifications for readings that come from
  the boat's instruments (battery, tank, engine, wind and the rest) now show the
  reading in your units. They had been showing the raw figure with no unit and
  no conversion, such as a battery at 12 per cent as 0.12 or a pressure in
  pascals, because Helmcentral never received the unit the boat declares for
  each reading. It now does, and it remembers the last unit each reading
  declared, so an alarm on a device that is switched off, or that has not
  reported since Helmcentral restarted, still names its unit. A reading that
  has never declared a unit still shows none. Nothing to do on upgrade.
- **Silent instrument alarm.** A serial (NMEA 0183) instrument that goes quiet
  is now named for its connection, once, instead of as six "An instrument (1
  of 6)" rows. The card says what the device carried ("Vesper Cortex has stopped
  sending AIS, position, heading, wind, depth, boat speed, log and weather"), is titled "Vesper Cortex Silent" ("Partly Silent" when some of
  it still sends, "Instruments Silent" when several devices are quiet) and keeps
  that title until it clears, and has a single **Ignore Vesper Cortex**
  button.
- The **Embed** tile's settings now say "inside this tile", not "inside this
  widget".

## [0.48.0] - 2026-10-17

### Added

- **Setup list.** **Settings → SignalK** opens with a **Setup** list: connect to
  SignalK, assign engines, choose the house bank, then the charging and power
  sources. Only the next step shows its detail, with a button that goes to the
  exact control. On the dashboard, a quiet line under the header ("Setup: 2 of
  4 done · Next: House bank") opens the same place. Both are worked out from
  what is saved, so a step that comes undone, such as a deleted item or a
  cleared role, comes back by itself, and both go away when setup is done. A
  SignalK dropout does not reopen a finished setup. Neither appears on wall
  displays.
- **Roles lists what the boat reports.** Each dropdown under **Settings →
  SignalK → Roles** now lists, after your items, a **From the boat** group of
  sources no item owns, with the boat's own name and a live reading. Choosing
  one makes an equipment item named after the role and picks it; the item
  exists at once, while the role itself is saved with **Save**. When the boat
  reports nothing of that kind, or SignalK isn't connected, the dropdown says
  so.
- **This boat has none.** The alternators, shore charger, inverter, generator
  and generator AC input can be answered **This boat has none**, which finishes
  that setup step and shows no figures, the same as **Not set**. With no
  generator, its AC input is not needed and is cleared. The house bank and the
  voltage readout battery still need an item.

### Changed

- The Battery & Power tile now says "No house bank chosen" and links to
  **Settings, SignalK, Roles** when no house bank is chosen, instead of showing
  dashes that looked like a bank that had stopped reporting. If the chosen
  bank's item has lost its SignalK source, it says that instead. Solar, Loads,
  Shore and the readout battery's voltage still show. A chosen bank that is not
  reporting still shows a dash (—).
- The Generator tile's "not set up" message points to **Settings, SignalK,
  Roles**, where it used to name Settings, Vessel. With the generator answered
  **This boat has none**, it says the boat has no generator.
- Both tiles' links open the house bank and generator dropdowns directly.

## [0.47.0] - 2026-10-16

### Breaking

- **Engines, batteries, tanks and the rest are now equipment items.** On the
  first start after upgrading, Helmcentral moves your Settings → Vessel engines
  and house bank, your alternator and electrical choices, and your tank labels
  onto equipment items and a new **Roles** list in **Settings → SignalK**. Every
  battery, solar controller and tank you had only named, and every engine row you
  had not linked to an item, gets an equipment item created for it, with that
  name and mapped to that source, so no name is lost. A tank's item is named for
  what it holds, such as Fresh water PORT, Black water STBD or Fuel PORT FWD,
  because the old labels were per type. Delete any you do not want
  on the Equipment page. Then check what it could not move. Under **Roles**, choose the port and starboard
  alternators, the shore charger, the inverter, the generator and the voltage
  readout battery if they show **Not set**, then choose **Save**. Until you do,
  those figures show no data. The startup log lists every name and role it could
  not move.
- **Hour meters come from the item's source.** The hand-entered hour meter on
  an equipment item is gone. An engine or a generator reads its hours from its
  SignalK source. Where the old path named an engine's or generator's runtime
  counter it was converted; otherwise assign the item a source (**Source**
  on the item's page) to get its hours back.
- **House bank figures moved to the bank's item.** Capacity, cell count and the
  voltage overrides are now on the house bank's equipment item, under
  **SignalK source**. The conversion copies them.
- **Settings → Vessel** now holds only the boat's identity and particulars.
  **Battery names**, **Solar names** and the **Labels** on the SignalK page are
  gone: a source takes the name of the equipment item assigned to it.
- **State-of-charge bands can follow the house bank.** Rules that watched the
  old house bank were converted to follow it. Add new ones with **Follow the
  house bank's state of charge** in the Alarms drawer.

- **Tiles that read the boat's equipment now follow an equipment item.** On the
  first start after upgrading, Helmcentral switches these to the item that owns
  the source they read, keeping their layout and display choices:
  - every Engine Cluster;
  - every gauge group whose gauges all read under one source, whatever the kind
    of equipment: an engine, battery, alternator, solar controller, tank,
    generator, charger or inverter;
  - every indicator lamp, on a page strip or the ribbon, that reads under the
    source of an item.

  Then check what is left. A cluster or gauge group whose source has no item
  yet, and a fuel bar for a tank with no item, shows **Pick equipment**: open
  the tile's settings in Layout mode and choose the equipment, mapping the item
  first under **Settings → SignalK → Discovery** if it has no source. A lamp
  whose source has no item keeps its path, so it does not follow an item until
  you change it to read equipment. A gauge group whose gauges read several
  different sources stays a group of the paths you picked. A reading the old
  tile took from outside its engine, such as an exhaust temperature under
  `propulsion.0` on a boat whose engines are `port` and `starboard`, is dropped
  and has to be re-added to a tile that can read it. The startup log lists each
  tile and reading it changed or could not move.
- **Gauge zones live on the equipment profile, and none are lost.** A zone on
  one of those tiles moved to the equipment's profile when the profile had none
  for that reading, converted into the profile's unit. In every other case the
  tile keeps its zones, stored on the tile, and they keep raising the same
  alarms under the same names: when the tile has no equipment yet (it says
  **Pick equipment**, and your oil pressure, coolant, RPM and alternator alarms
  carry on from the source it read), when the equipment has no profile, when the
  profile has no gauge for the reading, and when the profile already has
  different zones for it (the profile's apply until you choose). Open the tile's
  settings and choose the equipment. Zones move to its profile when you save the
  tile; if the profile has its own for a reading you see both sets and choose
  which to keep. If the equipment has no profile yet, link one on the item's
  page, and the zones move the next time you save the tile. A reading on one of
  these tiles now always uses the profile's unit once its zones are on the
  profile. The startup log lists every tile whose zones stayed. The alarms from
  zones on the profile have new names and start with no history or
  acknowledgement; look in the Alarms drawer to confirm they are all there. A
  fuel bar keeps its own low-fuel zones, because a tank has no profile, and its
  alarm is kept. Engine cluster telltales (coolant, gearbox) now raise alarms
  from their zones too, which they did not before.
- **Apply gauge zones is gone** from the equipment page, along with the equipment
  profile dialog on the Add Tile menu and the find-and-replace in gauge groups.
  Add an Engine Cluster or a gauge group and choose the equipment instead.
- **Engine Cluster tiles are rebuilt for the new card.** The temperature strip
  under the dial is replaced by two arcs and the footer, a readout card shows one
  reading, a fuel rail shows two tanks and has no caption or edge choice (it sits
  on the outer edge for the engine's side). On the first start the coolant
  moves to the left arc and the gearbox temperature to the right arc, and any other strip reading is dropped (the log says which). Open each
  cluster's settings in Layout mode, choose **Engine side**, press **Fill slots
  from profile**, then choose the starter battery, alternator and exhaust
  equipment for the footer. The exhaust needs an equipment item mapped to its
  own source (for example `propulsion.0`), because it is not part of either
  engine. The alarms from a footer or arc reading's zones are named for its
  equipment and start with no history.
  A cluster that held several readings in a corner or more than two tanks keeps
  the first reading of each corner and the first two tanks (the startup log says
  what was dropped), and a cluster narrower than the new card is drawn six
  columns wide.

### Changed

- AIS distress alarms are now titled "AIS Distress" instead of showing the
  receiver's internal name, and they clear on their own about ten minutes
  after the beacon was last heard, never while the SignalK feed is down or has
  just reconnected. Before, a SART that had stopped
  transmitting stayed on the board indefinitely.

- The Engine Cluster tile is redrawn as one full engine card: a lit tachometer
  that reads plain rpm, four readout cards with bars drawn from each reading's
  own limits, coolant and gearbox oil temperature arcs, forward and aft fuel arcs
  with litres, and a footer with the starter battery voltage, the alternator
  (current, power, temperature, charge stage, a one-hour trace and the battery
  management system's charge limit), the gearbox oil pressure and the exhaust. A starboard
  tile is a mirror of a port one. An engine that is switched off says `OFF` once,
  in the tile's title, and the status word (RUN, WARN or ALARM) appears only
  while the engine is turning on live readings. The tile needs half the board's width. The
  alternator, battery and exhaust are equipment items like the engine: choose
  them in the tile's settings, and **Fill slots from profile** takes the
  alternator the Roles setting names for the engine's side.

### Fixed

- The Acknowledge and View buttons in the alarm banner are readable on an
  emergency. They were white on white.

### Added

- **Helmcentral lists what uses an equipment item before you clear its source or
  delete it.** Clearing or changing the item's **Source**, or deleting the item,
  now asks you to confirm when anything uses it, and names what: the tiles by
  page and title, the features that read it, the roles it plays and the alarm
  rules that watch it. An item nothing uses asks nothing more than before.
  Deleting an item also clears the roles that named it, so they show **Not
  set** instead of pointing at an item that no longer exists.
- Helmcentral now warns when an engine stumbles. If rpm at a steady throttle
  repeatedly dips and recovers (three times in ten minutes on one engine), a
  warning such as "Port Engine RPM Dips" is raised, with the count and the
  deepest dip on the card. It needs no setup: every engine that reports rpm is
  watched, the warning arrives switched on, and it clears once the engine has
  gone ten minutes without a stumble. Dips that hit both engines of a twin at
  the same moment are treated as sea state and ignored.
- **Settings → SignalK → Discovery** lists what the boat reports (engines,
  batteries, alternators, solar controllers, tanks, generators, chargers and
  inverters) with live readings and the equipment item each belongs to. Assign
  a source to an item, or create an item for it.
- **Source** on the equipment page picks the item's SignalK source from what the
  boat reports. A battery item holds its cell count and capacity.
- **Tiles pick equipment from a list.** An Engine Cluster, a gauge group set to
  show equipment, and an indicator lamp for an engine, generator, charger,
  inverter or alternator choose an item instead of a SignalK path, so a tile
  follows the item when its source changes and shares the profile's alarm limits
  with every other tile and alarm for that equipment. An item that is not mapped
  yet can be mapped from the picker. A tile whose equipment is missing, not
  mapped or not reporting says so, with a link to the item.

## [0.46.0] - 2026-10-15

### Breaking

- Choose your engines and your house bank in **Settings → Vessel** after
  upgrading. Helmcentral no longer works out which engines you have, or which
  battery is the house bank, from what the boat reports. Until you pick them,
  the Alternators tile stays hidden, anchor auto-raise does nothing, Mate says
  engines are not set up when asked for a passage estimate, and the Battery &
  Power tile shows `--` for state of charge, voltage, current, power and
  capacity, with no dawn figure. The Generator tile leaves out its Battery at
  Finish forecast during a timed run. Tick your engines under **Engines** and
  pick the bank under **Power**. If the bank's battery monitor does not report
  its capacity, enter it under **Power** too, or the charge rate and the time
  to full or empty read `--`.
- State-of-charge band alarm rules must be on the house bank you chose. The
  bands on the Battery & Power tile only read rules for that bank's state of
  charge. If your rules are on another battery, edit their **SignalK path** in
  the Alarms drawer to the chosen bank's state of charge (see Set battery
  state-of-charge bands).
- The `INFLUX_SOC_MEASUREMENT` setting is gone. The dawn projection and the
  state-of-charge history now follow the house bank, so remove the variable
  from your environment; it is ignored.

- Choose your port and starboard alternators in **Settings → Vessel →
  Alternators** after upgrading. Until you do, the Alternators tile shows
  nothing, because Helmcentral no longer assumes which of the boat's alternator
  numbers is port and which is starboard. Each list shows the alternators the
  boat reports, with their live current, so you can tell them apart with the
  engines running. Leave a side as Not set if the boat has none there.

- Choose your generator, generator AC input, shore charger, inverter and voltage
  readout battery in **Settings → Vessel → Electrical**, and name your solar
  controllers under **Solar names**, after upgrading. Helmcentral no longer
  assumes which of the boat's numbers is which. Until you do: the Generator tile
  says the generator is not set up and its Start and Stop buttons are gone
  (before, they sent the command to whichever generator was number 0); the
  Shore line, the generator's power and the AC part of Loads on the Battery &
  Power tile are blank; the voltage beside the charge rate in that tile's
  footer is left out; and each solar controller is named "Array" and its
  number. The voltage that used to be labelled 24V is now whichever battery you
  pick, with that battery's name.
- The `INFLUX_SHORE_MEASUREMENT` and `INFLUX_GENERATOR_MEASUREMENT` settings are
  gone, so remove them from your environment; they are ignored. The dawn
  projection now skips nights when shore power was connected or the generator
  ran by looking at the shore charger and generator you pick under Electrical.
  A night is not screened for one you leave as Not set.

### Added

- Passages, cruises and selected passages can be shared from the new **Export**
  button. **Copy blog embed** shows an animated map to copy and paste
  into a Ghost HTML card: readers tap play, the map drops from a view of the
  globe onto the track, and the boat follows it with the local time, each night
  at anchor shown as a short pause, and the distance, time underway, nights,
  fuel and highest gust underneath. Choose a 15, 30 or 60 second replay and
  whether the small overview map shows. The embed loads public map tiles and
  never connects to the boat. **Download embed as HTML** gives a page for
  previewing it, and two image downloads (1200 × 630 and 2:1) make a still
  picture of the track with its title and figures.
- Helmcentral now keeps its own log of where the boat has been, with speed,
  wind, house battery, fuel rate, generator and fresh water recorded alongside
  each position. It starts on its own after the upgrade and needs no setting;
  to include the house battery, choose the house bank under Vessel settings.
- A new **Passages** page in the sidebar lists every leg the boat has run,
  newest first, with the distance, time underway and the places it went from
  and to. Open one to see its track on the chart, replay it with a moving boat
  and the local time, and read its speed, fuel, wind and battery figures.
  Figures the boat did not record show `--`.
- Passages can be grouped into a **cruise**. A cruise page replays its passages
  one after another and adds nights, fuel, wind underway and at anchor,
  generator hours, the lowest house battery and its charge at dawn each night,
  and the fresh water used and taken on, with each fill marked as Watermaker or
  Dock fill.
- Passages can be edited: rename them, change the two ends, add notes, split
  one in two, trim its start or end, merge neighbours, hide one, or move it to
  another cruise.
- Trips Helmcentral did not record can be added with **Import GPX** on the
  Passages page. See the new pages on importing GPX tracks and editing
  passages in the help.

### Changed

- A phone, tablet or laptop no longer reloads itself when a new version is
  deployed. It checks every five minutes, shows an "Update available" message
  with a **Reload** button, and changes the version line in the menu to "Update
  available · Reload". If you have unsaved work, including a note draft, a new
  note or a service log entry, you are asked before the page reloads. Before,
  an unsaved note could be lost.
- The wall display and a Home Screen dashboard still reload by themselves, as
  soon as an update is found. A Home Screen app on any other page or with
  a sheet or dialog open over the dashboard, and a dashboard in the browser's
  full screen mode, ask instead.
- A screen that cannot open after an upgrade now says so and offers Reload,
  whether the update or the connection is the likely cause. Before, the whole
  page could go blank.

### Fixed

- The "Helmcentral updated to" message now appears whenever a browser first
  loads a version it hasn't shown before, including after a manual refresh, in
  a new tab and when reopening a Home Screen app. Before, it appeared only
  after the page had reloaded itself. The wall display shows it for a few
  seconds too.
- The tidal current on the Wind tile and in Anchor Watch now shows which way
  it is setting as well as its rate when the instruments report the two
  together. Before, it showed only the rate, or nothing at all.
- A moment with no GPS position, or only half of one, no longer raises a GNSS
  alarm at anchor when the next fix arrives. The boat's position holds at the
  last good fix through the gap.
- Mate now knows which page or document you are on for every question asked
  from the Mate sheet, including ones you type. Before, only a question that
  arrived by voice, from Help, Settings or a text selection carried it.
- Questions sent to Mate from Help, a Settings page or a text selection get an
  answer written for reading. Only a question you speak gets one written to be
  read aloud.
- Asking Mate a second question while it is still answering the first now says
  "Mate is still answering the last question." instead of a technical error.

## [0.45.0] - 2026-10-14

### Added

- Mate can see the active alarms, so asking it about an alarm investigates the
  sensor that raised it, not a guess from the device name on the card.

### Fixed

- The solar chargers' panel voltage (for example 72 V) no longer raises an
  "Impossible sensor reading" alarm named after an alternator regulator. A
  device that only reported an empty value for a battery no longer counts as
  sharing that battery.

### Changed

- In Inventory, clicking **Equipment** while an item is open now takes you
  back to the equipment list. It used to do nothing.
- In Inventory, the unsaved-changes prompt now appears only when a click would
  close the item you are editing or the bin or stocktake you are working in.
  Moving around Inventory while that stays on screen no longer asks.
- In Documents, choosing a folder while reading a manual section now takes one
  press of Back to undo, not two.
- **New item** in Inventory now always shows the equipment list address, rather
  than the address of the item you had open before.
- Going back to a page you opened in the last few minutes shows what it had at
  once and brings it up to date behind the scenes, instead of a spinner each
  time. Lists also stay in step with each other: adding an item from a bin, or
  moving a document, updates every other list showing it without a reload.
- When the server refuses a change, the message you see is now the server's own
  reason wherever it gives one, rather than a generic "could not save".
- If a list can't be refreshed (a dropped link to the boat, a server restart),
  Inventory, Maintenance, Documents, wall displays and the dashboard keep
  showing what they last had, with a small "Couldn't refresh" line saying why,
  instead of replacing the whole list with an error.

## [0.44.0] - 2026-10-12

### Added

- A document's Details page now shows where it is filed as a trail of
  clickable folders (**Documents** > folder > document), so there is an obvious
  way back to the list. It also has a **Move** button that files the document
  in another folder, and the **About the file** column shows its current
  folder.
- Mate knows which document you are looking at. Open Mate from a document's
  Details page and "what period does this cover?" is taken to mean that
  document; Mate reads it instead of asking which source you mean.
- The screen stays awake while the dashboard is full screen, so a tablet at
  the helm no longer dims and locks mid-watch. This works only when you open
  Helmcentral by an `https://` address such as the Tailscale name; over plain
  `http://` the screen sleeps as before. On an iPad or iPhone, where
  Helmcentral opened from a Home Screen icon has no full screen, the screen
  stays awake while that copy shows the dashboard.

### Changed

- The Documents page now has a folder pane on the left. It shows every folder
  as a tree with the number of documents in each, so you can jump to any folder
  in one click instead of stepping through the levels. The breadcrumb and the
  folder rows in the list are gone, and the list shows documents only.
  A manual's count covers every document inside it. **Unfiled notes** moved from a button in the toolbar to the bottom of the
  pane. Rename, Move, Treat as a manual and Delete for a folder are now on the
  menu beside the folder in the pane. Drag a document, or several ticked
  documents, onto a folder to file them. On a phone, tap **Folders** to open
  the pane.
- The Documents list now has an **Added** column showing when each file came
  into Helmcentral, and Name, Added and Size sort when you click their headers.
  The list opens newest first and remembers your sort.
- The Documents list no longer has a Status column. A document still being read
  shows an amber icon, a failed one a red icon, and the reason stays under its
  name. Tags show three to a row with a "+N" count for the rest.
- Mate's reply footer now shows how many tokens of the prompt came from the cache, when any did. Follow-up questions in a conversation stay with the same provider, so the cache is reused more often and replies cost less.
- The place name on the position tile now shows the marina or harbour when
  you are alongside, where it used to show a dash. A marina within about
  500 m ranks below an anchorage and above a bay. The lookup also reaches about 10 km
  from the boat, up from about 5 km, so open water off a coast is more likely
  to get a bay or island name.
- The Anchor Watch map no longer shows a Scope row in its readout panel. The
  rode planner still gives the recommended rode.

### Fixed

- In Documents, going Back to a manual section you were reading in another
  folder now reopens that section, and Forward still works afterwards.

## [0.43.0] - 2026-10-08

### Added

- The indicator ribbon now shows labelled cells instead of small dots. Each
  cell has an icon, the full name and a reading (On, Off, or `--` with no
  data), and fills green when on. A cell turns amber or red while an active
  alarm is on its signal, and tapping it opens the alarms panel. A dashed
  outline means no data or a silent source. The CHK cell now shows how many
  alarms are active and the worst one's title. Lamps can be given an icon and
  a group heading in the ribbon dialog; existing ribbons pick up icons
  automatically and need no change.
- Mate fills in PDF forms. Attach an insurer's declaration or a marina's
  application and ask it to fill it in. Mate reads the form, takes what it needs
  from your vessel details, asks you once for anything missing, and puts the
  filled-in form under its reply to open, download, save to Documents under a
  title and folder you choose, or dismiss. It works on fillable forms and on
  flat ones, where it writes after the question and ticks the box beside the
  right marina or option. It never fills a signature, and never puts the form
  in Documents until you save it. A form that is a scan cannot be read.
- Settings, Vessel has a new **Owner & insurance** section: owner name, phone
  and email, insurer, policy number, home marina, berth and storm delegate, and
  Particulars gains length overall and beam. Mate reads these for forms and can
  offer to save answers you give it in a chat.
- **Mate answers history questions from the logged instrument history.** Ask
  "when do the alternators cut off charging on the last few passages" and Mate
  finds the recent passages from the logged speed, then reads what that reading
  did on each one, instead of answering from documents and old conversations.
  It needs the history log set up.
- **Battery names** in Settings → Vessel. Each battery number the boat reports
  is listed with what the boat calls it; type your own name for it, such as
  "Port Engine Starter Battery". Alarms use it. Leave it empty to keep
  the boat's own name.
- The version in the sidebar footer now opens that release's notes.
- After Helmcentral updates itself, a message says which version it is now
  running, with a link to that release's notes.

### Changed

- The Tanks tile no longer shows fuel aboard, range and time to empty under
  the tank bars. It was showing STALE on range and time to empty with the
  engines off.
- The impossible, frozen and silent sensor alarms now name each sensor and say
  what is wrong, for example "Port Engine Starter Battery voltage 75.7 V ·
  above the 70 V any 12, 24 or 48 V bank reaches", instead of a count and a
  raw SignalK path. The Ignore button and the Ignored sensors list in Settings
  use the same names. Notifications carry the same text.

### Fixed

- **Fuel economy, range and time to empty no longer show stale with the
  engines off.** With every engine switched off they read `--`, the same as
  when stopped. A stale marker now means a reading has actually stopped, such
  as a gateway going quiet.
- A solar charger's panel voltage, which the boat's network reports under a
  battery number, no longer raises an Impossible sensor reading alarm. Battery
  numbers that only chargers report, where those chargers also feed another
  battery number, are not checked as batteries.
- An indicator cell for an inverted lamp, such as a bilge float where off is
  healthy, now reads what the signal is doing. A signal at zero reads Off and a
  signal present reads On, while the colour still shows whether that is
  healthy.
- Indicator ribbon cells no longer get cut off on a tile that is too short for
  every row. The cells scroll inside the tile, so a lamp with an active alarm is
  always reachable.
- A silent-device alarm for a device with no name set now reads "An
  instrument has stopped sending", or the maker's name when it is known,
  instead of showing a network address or plugin name.
- Saving a filled-in form from Mate again, after you deleted the document it
  made, now makes a new document instead of failing with an error.

## [0.42.0] - 2026-10-06

### Added

- A **Summarise to note** button beside the microphone in the Mate message
  box saves what a conversation worked out as a note. Mate writes up the facts
  established about your boat, what was ruled out and why, and the procedure
  that worked, and shows it to you first; nothing is saved until you press
  Save. You can edit the title and text, and tick the equipment to link the
  note to. A conversation keeps one note, and the button then reads **Update
  note**.
- Searching your Mate conversations now finds a word anywhere in a
  conversation, not just in its title. A match inside a conversation shows a
  line of the matching text under the title, on both the Mate page and the
  search from the Mate sheet.
- Mate now checks your earlier conversations before it advises on a specific
  piece of the boat's equipment, and whenever you refer to earlier work. What
  you established then, such as a fitting you showed it is not there or a
  procedure you ruled out, is treated as fact about your boat, so Mate stops
  suggesting it again in a new conversation. Mate also no longer offers
  options that depend on a valve, port or fitting it has not confirmed is
  aboard.

### Changed

- The Nearby tile's tour of places no longer loses the boat off the edge of
  the map. A place close by still gets a street-level view centred on it; for
  one further off, the view slides toward the boat so both stay on screen.
- An engine you have switched off now reads **OFF** in grey on its engine
  cluster tile, with no amber edge, instead of **STALE** with the hours since
  the engine went quiet. Hover over it for the time it was switched off.
  Gauges, gauge groups and lamps bound to that engine's readings show **--**
  with no **STALE** marker, so the tiles agree, and a stale-data alarm rule
  on those readings stays quiet. If the network feeding the engine goes quiet
  as well, the tile still shows amber **STALE**, since that is a failed link.
  The exception is an engine wired to a network of its own: if that network
  fails while the engine runs, it reads **OFF**.
- A single gauge tile no longer draws a frame inside its own border. Numeric
  and lamp gauge tiles can be made as short as two rows, and their reading
  grows and stays centred as the tile is made bigger.
- Mate now remembers a place lookup for a day, so asking about the same marina
  or anchorage again answers straight away instead of searching again. A
  search that found nothing is remembered for six hours.

### Fixed

- **Mate's finished answer stays where you were reading it.** When Mate
  finished an answer, the conversation could jump elsewhere in the thread,
  sometimes back to the top. It now stays at the start of that answer.
- **Dictating on an Android phone no longer repeats each phrase.** Speaking
  into the message box or any dictation field used to type the growing
  sentence over and over; each phrase now appears once. The microphone keeps
  listening between phrases until you tap it off.
- **A switched-off radar no longer shows as present after a restart.** For the
  first few minutes after Helmcentral restarted or reconnected to the boat's
  network, a radar that was off could appear as transmitting, and the anchor
  map could fail to load its radar overlay for the rest of the session. A
  radar now appears once it is actually reporting, which can take a short
  while after Helmcentral connects.
- **Fuel economy, time to empty and range show with only one engine running.**
  They used to stay blank because the stopped engine's last reading was still
  being counted as current. An engine that has gone completely quiet for more
  than two minutes, while the other engine and the rest of the network are
  still reporting, now counts as off. If only its fuel rate has stopped, or
  everything on its connection has gone quiet, the figures stay blank. An
  engine wired to its own separate connection is the exception: if that
  connection fails while the engine runs, it counts as off and range reads
  high.

## [0.41.0] - 2026-10-04

### Breaking

- **Settings > Tiles** is now **Settings > Plugins**, at `/settings/plugins`.
  Each kind of plugin (Weather, Wave, Tide, Forecast Warnings, Place names,
  Nearby) has its own section on one page instead of a tab, and each section
  says which parts of Helmcentral use it. A bookmark to `/settings/tiles` now
  opens General settings: update any bookmark to `/settings/plugins`.

### Added

- Mate can now watch live readings for you. Ask it to keep an eye on
  something for a few minutes, such as "watch port and starboard engine load
  for five minutes and tell me if port spikes", and it watches up to six
  readings once a second for up to 30 minutes, then explains what it saw in
  the same conversation: the range, any spikes or dips with their times, and
  any stretch where a reading dropped out. With two readings in the same units
  it compares them second by second. A line above the message box shows what is being watched
  and when it ends, with a **Stop** button. Restarting Helmcentral cancels a
  watch in progress. Nothing needs changing on upgrade.

### Fixed

- Mate looks at engine and other history at one-minute detail when the data only
  covers a short stretch, so it can see brief spikes.

## [0.40.0] - 2026-10-03

### Breaking

- **Alarm notification titles have changed.** Push notifications and emails
  for alarms raised by other instruments now carry a plain title such as
  "Radar Guard Zone 1" or "Collision Risk" instead of the instrument's
  address. If you filter or route alarm notifications on their text, in ntfy,
  your mail client or a webhook, check those filters after upgrading.

### Added

- Mate can now search the web when your boat's documents and instruments
  can't answer a question, such as a harbour's opening hours, a recent notice
  or what a fault code means. Turn on **Web search** under Settings, Mate. It
  is off by default and each search costs a small extra amount on your
  OpenRouter account. Pick which model carries the search with **Search
  model**; a cheap one is fine. The pages Mate used appear in its answer as links that
  open in a new tab. Nothing needs changing on upgrade.
- Mate can now propose changes to your equipment, locations, bins and decks, as
  well as the maintenance schedule. Ask it to file a spare into a bin, rename a
  location or set up a deck from a drawing in your documents, and it answers
  with a card that shows each change as it is now and as it will become, and
  says what a removal takes with it. Several changes that belong together, such
  as a new deck and the locations moved onto it, are one card that applies all
  of them or none. Nothing changes until you tap **Apply**. Mate can't see
  pictures, so a card that sets a deck's plan shows you the picture to check,
  and a PDF can't be used as a plan yet. Nothing needs changing on upgrade:
  cards Mate wrote earlier carry over and work as before.
- Locations can now be drawn on deck plans. Add a picture of each deck, such as
  the builder's general arrangement drawing, outline your locations on it and
  pin your bins, then find them by looking at the boat. Locations has a new
  **Plan** view next to the list, a location's page and a bin's page show where
  it sits, and the new **Decks** list, opened from the menu at the top right of
  Locations, is where you add a plan and draw on it. Nothing needs changing on
  upgrade, and locations without a plan work as before.
- Mate can now recommend a departure time that gives you a fair tidal stream
  on a passage leaving from the boat. It names the best departures and the one
  to avoid, says how much of the run has the stream with you, and warns when
  the stream sets against the wind. It works from the nearest tide station's
  high and low water times, so it knows which spell of flood or ebb you will be
  in, not how fast the stream runs. It takes the direction the flood sets from
  your standing notes, else from its own general knowledge, and says which. Add
  the local flood direction, and any lag before the stream turns, to your
  standing notes to have Mate use them.

### Changed

- Alarm cards raised by other instruments on the network now name the event
  in plain words instead of showing the instrument's address. A radar guard
  zone alarm reads "Radar Guard Zone 1", and while the radar is still
  tracking the target it gives its bearing, range and closest approach. An AIS
  collision alarm reads "Collision Risk" and names the vessel. The
  "Clears when the source clears it" line is gone, and so is the address under
  each card. With two radars running, a guard zone title adds the name you
  gave that radar. Push notifications and emails carry the same title as the
  card. The anchor drag alarm now reads "Anchor 45 m from the drop point".

### Fixed

- The Battery & Power tile's charge rate (%/h) and time to full or empty now
  need the house bank's capacity, either reported by the battery monitor or
  set in **Settings → Vessel**. Without it they show a dash, instead of a
  figure that flickered and mostly read nothing. When the battery monitor
  stops reporting current, they and the Net readout show a dash rather than a
  false 1 A discharge, and a real 1 A discharge is shown as one.

## [0.39.0] - 2026-10-02

### Added

- Helmcentral reloads itself after an update has been installed, so a screen
  never runs an old version. A phone or tablet reloads when you come back to
  it, and a wall display that stays on screen checks by itself once an hour.
  The reload waits while a Settings, document or inventory edit is unsaved, a
  stocktake scan or bin quick-add is in progress, or a Mate message is typed
  but not sent.
- On a phone, the Mate page now has **Chats** and **New** buttons at the top.
  **Chats** opens a list of your recent conversations that you can filter by
  typing, so earlier chats are reachable on a small screen.
- A new Mate conversation opens with a short list of what Mate can check,
  in place of the example question.
- While Mate is thinking and has nothing to look up, its status line shows a
  nautical phrase that changes every few seconds instead of "Thinking…".

### Changed

- The Mate message box now reads "Ask Mate".
- In **Settings → Mate**, the document indexing model is now picked from the
  catalog of models that can read images, the same way as the Mate model,
  instead of typed in. Turning Mate off now hides its other settings.
- The Inventory side menu is in two groups: **Inventory** (Equipment,
  Locations, Stocktake) and **Servicing** (Maintenance, Profiles).

### Fixed

- On a phone, picking a page from the side menu now closes the menu, so you
  land on the page instead of having to dismiss the menu to see it.

## [0.38.0] - 2026-10-02

### Added

- The header's Day and Night button now has a third setting, **Auto**. Press
  the button to step Day, Night, Auto. Auto shows the night theme from sunset to
  sunrise and the day theme otherwise, using the same sunrise and sunset as the
  Clock tile, and changes over by itself while the page is open. If the
  forecast has no sunrise and sunset, Auto keeps whichever theme is showing and
  the button's hover text says it cannot decide.
- Wall displays now check themselves against the screen they run on. Open a
  display's address on its screen once and its page under **Wall displays**
  shows "Measured on this screen", the size that screen's browser really
  reports. If the canvas times the magnification is bigger than that, the page
  says how many pixels are cut off at the right and bottom and offers **Fit to
  screen**, which sets the magnification to the largest value that fits. The
  Wall displays list flags the same problem, and the wall itself shows a small
  note when its page is larger than the screen. Magnification now takes two
  decimals. The display probe page also prints the reported viewport size
  large at the top.
- With Google Places selected, the Nearby tile now shows Google's AI-written
  overview, or its summary of reviews, for places that have no description of
  their own. These are marked as summarized by Google.

### Changed

- The Nearby map now dives in to the first highlighted place and tilts, holds
  there, then flies on to each next place in a high arc that shows the boat
  and the whole area on the way. After the last place it pulls back out to the
  view centred on the boat and rests on it before starting again. A longer
  Summary cycle (15 to 20 seconds) gives each place a longer hold.
- Tile titles now sit in a pill on the tile's top edge, with the state dot at
  the right end of the same edge, instead of in a row of their own. A tile's
  controls, such as the gear shown while editing or the Wind tile's toggles,
  sit on the same edge at the right as matching pills, and turn amber or red
  with the tile's edge. Tiles stacked in a column sit a little further apart
  so each title clears the tile above it.
- In layout mode, a tile's **Remove** and **Duplicate** buttons sit at its
  bottom right corner, clear of the title and the gear on the top edge.
- The Wind tile's gust and Drift readouts show the number alone, without
  "kts". The unit under the wind speed in the middle of the dial is larger.
- The Anchor Watch tile no longer has a **Raise** button. Raise the watch from
  the Anchor Watch page, so a stray touch on a dashboard tile can't end it.
- In full screen, the button that leaves full screen is now at the top right,
  where the full-screen button was. An alarm banner keeps its **View** and
  **Acknowledge** buttons clear of it.

### Fixed

- The Nearby tile keeps the boat at the centre of the map and zooms out far
  enough to show every place in its list. It used to sit the boat off to one
  side, zoomed in twice too far, so places further down the list fell off
  the edge.

## [0.37.0] - 2026-10-01

### Added

- Print QR labels for bins and equipment. **Print label** on a bin's page or an
  item's editor shows a label with a QR code and the bin code or item name
  printed large beneath it. **Print bin labels** in the Locations page menu
  prints every bin on one sheet, three across, to cut out. Any phone camera
  reads the code, and it opens the same page an NFC tag does, so the phone
  needs to reach the boat.
- Import from YachtWave, in **Settings → Import**. Upload YachtWave's Vessel
  Export and go through it one page per topic: vessel particulars, locations,
  equipment and spares, the service log, notes, then each document and photo.
  Nothing is written until you confirm on the last page, and your choices are
  kept if you stop halfway. Where the export can't say which engine a service
  was on, you pick. Duplicates, placeholder names and figures that can't be
  right are flagged, not corrected. YachtWave tasks come in as notes. Notes
  that hold a password or wifi key are left behind. Checklists don't come
  across, because the export doesn't include their steps. Documents and
  photos stay on YachtWave's servers, so for each one you open its link,
  save the file and paste it in, or skip it. Importing a later export brings
  across only what's new.
- Vessel particulars in **Settings → Vessel**: builder, model, year, HIN,
  flag, hailing port, hull, displacement, shore power, system voltage,
  registration, IMO, EPIRB id and date acquired. Name, MMSI, call sign,
  length, beam, draft and air height still come from the boat's instruments.
- Spares keep a part number and how many you mean to carry, and can be at
  zero on board. An item with fewer on board than you carry shows as below
  what you carry.
- Mate can read your maintenance schedule and service log. Ask what's
  overdue, when the generator was last serviced, or whether the main
  engine's schedule is complete. For a review it compares your rules with
  the manufacturer's recommended services on the item's profile and with
  your manuals, and names the gaps. If an item's running hours aren't being
  read, it says the hours are unknown instead of guessing.
- Mate can propose changes to the maintenance schedule. Ask it to set up a
  schedule from a manual, add a rule, change an interval, record when
  something was last done, log a job as done or acknowledge a rule, and it
  answers with a card listing each change in
  one line. Nothing changes until you tap **Apply**, and then every line is
  made together or none is. **Dismiss** drops the card. If a rule was edited
  after Mate wrote the card, Apply refuses and says so, and you ask Mate to
  redo it. A read-only session sees the card without the buttons. Mate can't
  delete rules or log entries, edit past log entries, or add photos, parts or
  meter replacements; those are still done in Inventory → Maintenance.
- Mate keeps a trip or weather window you've been discussing in mind for the
  rest of the conversation. When a later question brings in a fresh forecast,
  such as asking about conditions after moving anchorage, it says whether the
  window has opened, closed or shifted, and tells you when an earlier call no
  longer holds.
- **Settings → Mate**: Choose a model takes a model ID typed in directly, for
  OpenRouter models the catalog doesn't list, such as routers.
- **Settings → Mate**: a new Document indexing section lets you choose the
  model that reads and labels your documents and photos.

### Breaking

- Run `helmcentral convert-profile-rules --apply` once after upgrading,
  before starting Helmcentral (with Docker Compose:
  `docker compose run --rm helmcentral /app/helmcentral convert-profile-rules --apply`). It
  moves your equipment profiles out of the `plugins/engine-profiles` folder
  and turns maintenance rules copied from a profile into live profile jobs,
  keeping their history and any interval you had changed. Run it without
  `--apply` first to see what it will do. Helmcentral refuses to start until
  it has run. If an item points at a profile that no longer exists, the run
  stops and names it: choose the right profile on the item, or add
  `--detach-unresolved` to keep those rules as the item's own. After that
  the `plugins/engine-profiles` folder is no longer read and can be deleted.
- **Use profile schedule** is gone from an item's Maintenance block; the
  profile's jobs are already there.

- Reload the Helmcentral page in any browser tab or phone home-screen app
  that was open before you upgraded. An old tab can't tell Mate today's
  date, so its questions fail with an error naming the missing date until
  the page is reloaded.

### Changed

- The engines, house bank and particulars under **Settings → Vessel** now
  save with the **Save** bar like the rest of Settings, instead of with
  **Save Vessel Settings** and **Save particulars** buttons of their own.
  Leaving Settings with unsaved changes there now warns you, and **Discard**
  puts them back.
- Settings pages now show a save bar across the top of the screen as soon as
  you have unsaved changes, with **Save** and **Discard**. It replaces the
  **Save Settings** button at the foot of each page, and **Discard** puts every
  field, including passwords and notification settings you have typed in, back
  to what was saved. The bar goes away when there is nothing to save. Each
  settings page is now one column of headed sections, with secondary actions
  such as clearing the logs gathered under **Tools** at the bottom.
- Switching a data provider under **Settings > Tiles** now tells you when the
  change could not be saved, instead of leaving the old provider selected
  without a word.
- Inventory → Locations is now a list of your locations with how many bins
  each holds, searchable by name. Press **New location** to add one, or tap a
  location to open its own page, where you rename it, add and remove its bins,
  or delete it. Bin codes and names still edit in place. Back from a bin's
  page returns to its location.
- An item's maintenance schedule now follows its equipment profile live.
  Correct an interval on the profile and every item using it follows at
  once, instead of each item keeping the copy it took. An item's page lists
  its profile's jobs apart from the ones you added for it. A unit that
  differs can change a job's description or intervals for itself only, or
  mark it not applicable; the change is marked and **Reset to profile** puts
  it back. If an item's profile is missing or damaged, its profile jobs are
  not shown and the Maintenance list says which item and why.
- Choosing a different profile for an item first shows which jobs keep their
  history, which leave and which arrive new. A job that leaves keeps its
  history under **No longer in the profile** on the item's page. Saving a
  profile that drops a job some item has history for asks you to confirm and
  names the items, and a profile still in use can't be deleted.
- Equipment profiles are now kept with the rest of your boat's records and
  can be saved on the boat. The profiles that ship with Helmcentral are a
  catalogue: **Add from catalogue** on **Inventory → Profiles** copies one in
  as yours to edit. A profile's service job names must be lowercase letters,
  numbers, dots, underscores and hyphens.
- The service log export has a new last column saying whether each entry's
  job came from the item's profile or was added for that item.
- The Wind and Engine Cluster tiles now fill the tile you give them. Drag
  either one taller or wider and the dial and its readings grow with it, up to
  twice their usual size, centred in the tile. Wind no longer stops growing at
  its old width. On a phone or narrow window they still fit to the screen
  width.
- Nearby Vessels and Radar Targets shrink to fit their list when they are the
  lowest tile in their column. The tile is drawn only as tall as its contacts
  need, never taller than the height you set, and eases to the new height as
  contacts come and go. A tile with another tile below it keeps its height,
  and layout mode always shows the height you set.
- Nearby Vessels with nothing in range now says how far it looked, for example
  "No vessels within 5 km" (or nautical miles, if your display is set to
  imperial), in place of "No nearby targets".
- The alarms drawer now shows when an alarm from the boat's network was
  acknowledged, even if it was acknowledged at the chartplotter or before
  Helmcentral restarted. This needs SignalK 2.31 or later. On SignalK 2.33 an
  acknowledged alarm also comes back as active when it gets worse.
- The Anchor Watch tile on a dashboard page is now just the map. The large
  distance readout is gone (the map's own panel still shows distance), and
  the water-under-the-keel-at-low-tide line, including its too-shallow
  warning, now shows only on the full-page Anchor Watch view. The re-centre
  button is back on the tile's map, under the zoom buttons.
- Documents is rearranged to match the rest of Inventory. The page is titled
  with the folder you are in, with the path back up above it; **Upload** is
  the button at the top right, and **New folder** and **New note** moved
  into the menu beside it (**More actions**). Folders and documents share
  one list, folders first. Tick the boxes (or **Select all**) and a bar shows
  how many are selected with **Move to…**, **Reindex…** and **Delete**. The
  tag filter is now a drop-down, the **Search** field opens the same
  full-page search as before (you can also start typing in it), and files
  being uploaded show as a list above the table. A document's Details page
  keeps its editable fields on the left and the file and indexing facts in a
  column beside them, with Save and Discard in the save bar at the top of the
  screen while you have changes.
- The Documents list on an equipment item now shows each document with a
  thumbnail or file icon, its title, the date it was added and a type label
  such as PDF, JPG or NOTE. Click one, or choose Open from its menu, to read it
  in a panel from the right without leaving the item. The menu also has
  Download, and Remove from item, which takes the link off this item only and
  waits for the save bar.
- The silent sensor source warning no longer goes off when you turn the
  engines off. Engine computers, equipment that switches off with them
  (alternator regulators, DC-DC chargers) and SignalK plugin status are left
  out of it. A device that dies while an engine is running, or long after one
  stopped, is still raised, and so is a whole network gateway failing.
  Ignore this sensor remains the answer for something you switch off by
  hand. An engine computer that drops out while the engine is running is not
  raised by this warning; the engine tiles show dashes.
- Mate no longer shows a broken document icon when it refers to a help page.
  It names the page in words instead.
- The forecast page's chart legends and data-source lines are bigger and
  easier to read at a glance, and now sit together at the bottom of each
  chart instead of split between the top and bottom. The cloud, wind and
  wave keys sit beside their chart's title. Rain and sun, and wave height
  and the largest wave you're likely to meet, now read as one sentence each
  instead of two.
- The Equipment page's list can now be sorted by tapping a column heading,
  such as Name or Status, tapping again to reverse the order. Each row
  carries its own menu for opening or deleting that item, alongside the
  existing tap-to-open. On a phone, the list shows as a stack of cards
  instead of a cramped table.
- The duplicate Help button above the Inventory and Settings sections is
  gone. Use the `?` in the header - it opens the right page for whichever
  section you're looking at.
- The Equipment page now shows status, location and organisation details -
  deployed or stored, verified aboard, zone, bin, location detail, the tag
  address, the profile, aliases, install date and hour-meter path - in a
  side column next to the record, instead of mixed in with the rest of the
  form. A save bar replaces the header while you have unsaved changes,
  with Save and Discard, and gives the header back once you save or
  discard. Short fields such as manufacturer and model, or serial and
  quantity, now sit side by side where there is room.
- Equipment no longer has a Category or "Serviced by" choice. An item either
  has an hour meter or it doesn't: the Maintenance section now opens with an
  optional Hour meter field, shown for every item including a new one. Leave
  it blank for gear with no hour meter. If an item has service rules counted
  in hours and no hour meter, the Maintenance section warns that those rules
  can't count hours until one is set. The Equipment list loses its
  "Serviced by" column and filter, and picking a profile no longer changes
  anything but the blank manufacturer and model.
- Anchor Watch's Adjust mode no longer ties the alarm radius to the map's
  zoom. Pinch or scroll to zoom in and look around while positioning the
  anchor, the same as anywhere else on the chart, without changing the
  radius. A small − / + control under the Adjust icon changes the radius
  instead, and Cancel / Save now sit over the bottom of the map rather than
  in a bar that used to take a chunk of it. Entering Adjust no longer changes
  the zoom, resizes the map or hides the page around it: the data cards on
  the left stay up and show distance and bearing from the new position as
  you pan. The two
  radius shortcuts ("Rode + LOA", "Planner swing") are gone; use the − / +
  control, or the rode planner's own "Apply as alarm radius" button.
- **Settings → Mate**: with OpenRouter Auto on, allowed and excluded models
  show as chips you can remove one at a time, and the Clear buttons are gone.
  The cost tier is now "Cost cap", sits below them, and reads "No cost cap"
  when unset. Add models from **Manage…**.

### Fixed

- The header's `?` now opens the correct help page for the Inventory
  section you're actually on - Locations, Maintenance, Profiles and
  Stocktake, not just Equipment.
- Arrival circle and waypoint perpendicular passed alarms from the plotter's
  route no longer stay lit forever after the route is stopped or cancelled;
  they now clear themselves within a few minutes of the plotter going quiet.

## [0.36.0] - 2026-09-28

### Breaking

- **Documents, inventory, equipment, maintenance, Mate's conversations, the
  nearby-vessel sighting history, alarm history, registered phone alert
  devices and plugin settings now live in one file, `helmcentral.sqlite`.**
  They previously sat in six separate database files. After upgrading,
  Helmcentral refuses to start until you run a one-time migration:
  - Docker Compose: `docker compose run --rm helmcentral /app/helmcentral migrate-db`,
    then `docker compose up -d helmcentral`.
  - Native install: stop the service, run
    `sudo -u helmcentral HELMCENTRAL_STATE_DIR=/var/lib/helmcentral /usr/local/bin/helmcentral migrate-db`,
    then start it again.

  The migration renames your existing database into place and copies your
  Mate conversation history, sighting log, alarm history, registered phone
  alert devices and plugin settings into it; nothing is deleted - the old
  files are kept alongside it with a `.migrated` suffix. If it fails partway
  through, it puts your database back the way it found it, so you can fix
  the problem and run the same command again. If you set
  `DOCUMENTS_DB_PATH`, `ASSISTANT_DB_PATH`, `NEARBY_CONTACTS_DB_PATH`,
  `ALARM_LOG_DB`, `WEBPUSH_DB_PATH` or `PLUGIN_OVERRIDES_DB_PATH`, those are
  gone; set `HELMCENTRAL_DB_PATH` instead if you need a non-default
  location. Back up `helmcentral.sqlite` with Helmcentral stopped, or with
  `sqlite3 helmcentral.sqlite ".backup ..."` while it's running - copying
  the file directly while it runs can miss data still waiting to be written
  through. Alarm history still trims its own old entries. If you used to
  delete `alarm-log.sqlite` to clear it, don't delete `helmcentral.sqlite`
  instead: it now holds your documents, inventory and maintenance records
  too. See
  [Configuration](https://github.com/gterrill/helmcentral/blob/main/docs/reference/configuration.md)
  for details.

### Added

- The dashboard has a full screen button in the header. It hides the sidebar
  and header so the tiles fill the whole screen, for a tablet at the helm or a
  screen at the nav station. Live alarms still show. On a touchscreen, swipe
  left or right on the grid to move between pages. Press Esc, or the small
  exit button in the top corner, to bring the sidebar and header back. Not
  offered on an iPhone, which doesn't support it.
- The Nearby Vessels tile now marks any vessel with a live collision alarm:
  the row picks up a red or amber highlight and a "Collision alarm" or
  "Collision warning" label depending on severity, and that vessel moves to
  the top of the list, worst first, above everything else nearby.

### Changed

- The Wind tile's two MAX GUST cards now show their time window (10M,
  30M, 1HR, 24HR) as a small button with an up/down marker, in the same
  style as the Apparent/True and Course Up/North Up toggles. They were
  always tappable to change the window; now it's visible that they are.

### Fixed

- Solar tile Today, Yesterday and Peak Today now reset at local midnight
  instead of 10 am (for a boat on UTC+10), and each array's own Today and
  Yesterday yield show kWh rather than a wildly inflated raw figure.
- The Link and Image buttons in the note editor now open their popup where
  you can actually reach it. It was rendering behind the document viewer
  panel, so a note could not be given a link or a photo at all.
- Picking the item for a new maintenance rule, the kind or a part when
  logging service work, and a note's type when capturing one now all open
  their list where you can actually reach it. Each was rendering behind the
  dialog or sheet it lives in, so there was no way to make the pick at all.
- The Nearby map's summary cycle now actually cycles. It used to advance only
  through points that have a description, and most points of interest -
  especially from OpenStreetMap - don't have one, so on a typical live feed
  the highlight got stuck on a single point instead of moving through the
  list. It now moves through every point in the ranked list in turn, ring on
  its marker and row highlighted, showing the description only when that
  point has one. Its map markers, name labels and rank badges are also
  bigger, for reading from across the cabin on the wall display.
- A camera feed in an embed tile shows on the flybridge wall display again.
  The display's browser stopped drawing live camera video on a scaled or
  upside-down display; the embed is now drawn so that browser can show it.

## [0.35.0] - 2026-09-27

### Added

- Inventory has a new **Maintenance** section: rules for what's due on
  running hours, on the calendar, or both, grouped by Overdue, Due soon,
  Never recorded, Hours unknown, Interval not set and OK. Completing a rule
  writes a dated service log entry (with hours, cost, parts used and
  photos) and resets it to count down again; a rule can be acknowledged
  with a short reason without hiding it from the list. Certificates and
  expiries with no equipment behind them - flares, the EPIRB battery,
  insurance, registration - live in the same list under their own heading.
  An equipment record with a profile can copy its manufacturer service
  schedule in with one action, and each item's own page shows its rules
  and recent service history. The whole service log, or one item's own,
  exports as a CSV file.
  Running hours come from the engine's own hour reading on the network,
  which holds while the engine is off, or from the figure you read off
  the gauge. Record an hour meter swap once and the totals carry on
  across it.
- Mate now cites documents it found in the library as small icon links
  instead of describing them in a sentence. Tap or click one to open that
  document, and hover or focus it to see its title. A citation to a
  document that's since been removed shows a muted, broken icon instead of
  silently disappearing.
- The Mate sheet (the quick channel opened from any page's header) now has
  its own conversation search: tap the search icon for a filterable list,
  showing your 8 most recent conversations until you type something to
  narrow it.
- Documents has a full-page search overlay: a **Search** button in the
  toolbar (or ⌘K / Ctrl+K from anywhere on the page) opens a large search
  box with **Recent searches** and your most-used tags when it's empty, arrow
  keys to move between results, and Enter to open the highlighted one. The
  **All folders** scope switch moved into the overlay alongside it.
- Selecting several documents in the library now offers **Reindex…**
  alongside Move to… and Delete, with one confirmation showing the total
  page count and, if any selected document is a scan or a photo, the
  estimated OCR cost - the same information the single-document Reindex
  already shows, summed across the batch.
- The note editor's image button can now take or add a photo directly:
  **Take photo** shoots one on the spot and drops it into the note at the
  cursor, and **Add from library** does the same for photos already on the
  device, filing several in the order you pick them. Pasting a document id
  from Documents still works exactly as before.
- Alarms, Anchor Watch, Mate and Radar now have a settings button in the
  header (next to Help) that opens straight to that page's own section of
  Settings. It is left off on a phone, where the header has no room for
  it.

### Changed

- Small text on tiles, drawers and settings is easier to read at the helm.
  Secondary readouts such as voltage, charge rate, time to dawn and unit
  suffixes were a size too small to read at arm's length in glare, and are
  now the same size as the rest of the small print. Uppercase labels and
  status lines that sat at that size moved up with them.

- Opening Mate, from the sidebar panel or the header's quick sheet, now
  always starts a fresh, empty conversation rather than resuming whichever
  one was most recently updated - even if you were just looking at one a
  moment ago. Pick an earlier conversation from the list or search when you
  want to return to it. A conversation is only saved once you send its
  first message, so starting fresh and changing your mind leaves nothing
  behind. A reply already being written keeps arriving if you close and
  reopen the sheet mid-answer, rather than being cut off.
- A note's row in the document library now lines up exactly with a plain
  file's row - the type icon and title no longer sit slightly further
  right than a file's.
- The Settings menu is now grouped into Boat & app, Connections, Features and
  System, and both the Settings and Inventory menus read in plain sentence
  case instead of all capitals. The header now shows the page and, where it
  has one, the section you're on (for example Settings > Logs) instead of
  always starting with Dashboard.

### Fixed

- Settings > Logs now lists the newest line at the top.

## [0.34.0] - 2026-09-26

### Added

- Anchor Watch now warns when the boat will be too shallow at the next low
  tide: it projects the live depth reading forward to the next low and
  compares what would be left under the keel against your vessel's draft
  and a clearance margin you set in Settings → Anchor Watch (**Clearance at
  Low Water**, 0.5 m by default). The tile and the full-page anchor watch
  view show the shortfall and the time of the next low when it's too
  shallow, or the expected clearance when it isn't.
- The full-page Anchor Watch view now has an **Adjust** control (the Move
  icon on the map, or a text button in the header when the display has no
  map) for moving the anchor's saved position or changing the alarm radius.
  Pan the chart to move the anchor, pinch or scroll to size the radius, or
  tap a shortcut to match your deployed rode or the rode planner's
  recommended swing. Nothing changes on the boat's instrument network until
  you confirm, a warning appears first if the change would leave the boat
  outside the alarm circle right now, and a short undo window follows every
  save.

### Changed

- The full-page Anchor Watch view now opens with live depth and tide
  context instead of distance from the anchor: a header above the map shows
  depth, the tide's direction, the next high or low with its height and
  time, and the low-water clearance warning together. Distance, bearing,
  the alarm radius, current and recommended scope now read from the map's
  own readout panel instead. The interim −/+ alarm-radius buttons from the
  last release are gone; the new **Adjust** control above replaces them
  with a proper radius stepper plus the ability to move the anchor, and the
  rode planner's **Apply as alarm radius** still works alongside it.

### Fixed

- The Depth & Tide tile no longer skips a low tide of exactly 0.0 in favour
  of the one after it, and no longer shows a made-up high or low (at "now"
  or a day ahead) when the tide station has none left in its forecast; that
  reading now stays blank instead. Tides that fall below chart datum now
  show their real height.
- Some builder drawings and equipment manuals that previously failed to
  index (their text couldn't be read) now index normally. Documents already
  showing as failed for this reason don't fix themselves: open them in
  Documents and choose Reindex.
- A failed document in Documents now tells you what to try next instead of
  showing a raw technical error. A HEIC photo says to convert it to JPEG,
  and Mate being off or unconfigured says so directly, so you know which
  setting to fix. The original detail is still there if you want it, under
  Error details on the document's own page.
- After a long search runs out of research steps, Mate now reliably answers
  from what it already found instead of giving up. This previously could
  still fail outright with no answer at all, depending on which model
  answered the question.

## [0.33.0] - 2026-09-26

### Breaking

- **House bank capacity moved.** The Overnight electrical estimate no
  longer falls back to a built-in default capacity; it now comes only from
  the house bank you pick under Settings → Vessel → Power. Re-enter your
  bank's capacity there after upgrading. Until you do, the overnight
  estimate reports capacity as not set rather than assuming a number.
- **Drop the anchor again after upgrading.** On a Docker install, updating
  used to clear a running anchor watch and its marks without warning. The
  watch now lives with the rest of your saved settings, so from here on it
  survives updates and restarts. This upgrade clears a running watch one
  last time, on any install: drop the anchor again once you're on the new
  version. If the saved watch is ever damaged and can't be read back, the
  Anchor Watch tile and page say so plainly instead of guessing at a
  position. The rest of the boat's alarms keep running, and dropping the
  anchor again starts a fresh watch.

### Added

- Anomaly detection: three new alarm checks. A frozen, impossible or newly
  quiet sensor reading; a house bank still being charged by its alternators
  or chargers after it has already finished; and, for two or more engines
  running matched, one pulling away from the others on coolant temperature,
  oil pressure, boost pressure, load or transmission readings. Set your
  engines and house bank up under Settings → Vessel; a dead sensor can be
  excluded from its own alarm card. See
  [Anomaly detection](https://github.com/gterrill/helmcentral/blob/main/docs/features/anomaly-detection.md)
  and
  [Set up your vessel](https://github.com/gterrill/helmcentral/blob/main/docs/how-to/set-up-your-vessel.md).

### Changed

- The anchor alarm radius is now set with − / + buttons on the Anchor Watch
  page, next to the radius reading, or by choosing Apply as alarm radius in
  the rode planner. A change that fails says why, and offers Retry when
  trying again could work. Dragging the swing circle's edge and dragging the
  anchor marker are gone until a later release brings back moving the
  anchor.

### Fixed

- When a question needs many lookups (for example, tracing when several
  instrument feeds went quiet), Mate now answers from what it found instead
  of stopping with "did not produce an answer," and says plainly what it
  wasn't able to check.
- Tapping or panning the anchor watch map, on the Anchor Watch page or on a
  dashboard tile, no longer changes the alarm radius or moves the anchor.
- The anchor watch map now opens with the whole swing circle in view,
  instead of it being hidden under the anchor marker at some radii, and
  opens on the boat when no anchor is set, instead of the last anchorage.
- A rode planner change that fails to save now goes back to the saved value
  and says so, instead of showing a figure the boat never stored.

## [0.32.0] - 2026-09-25

### Added

- Mate can now answer questions about nearby vessels: who is around, how
  close, and how long they have been in range - and when you last crossed
  paths with a boat that has since moved on.
- Mate can now diagnose missing or stale vessel telemetry itself: ask "is the
  depth reading working" or "when did the tank levels stop updating" and it
  checks the live instrument connection and, with a history log configured
  for the boat, finds the last recorded time for a reading and names the
  specific feed that went quiet, instead of pointing you at the SignalK
  admin console.
- The Wind tile (previously "Apparent Wind") adds two toggles: switch the
  reading between apparent and true wind, and switch the compass between
  Course Up, which turns with your heading, and North Up, which holds true
  north at the top. True wind needs boat speed and heading feeding the wind
  instrument; where that isn't fitted, True mode reads a dash rather than
  showing the apparent figures in its place.

### Changed

- Current Conditions now shows true wind speed with an arrow for its
  direction, and its observed-gust marker reads the last hour's highest
  true wind.

### Fixed

- In Course Up, the Wind tile's set arrow now points relative to the bow,
  matching the compass beside it; before, it always pointed as if North Up.
- The rode planner's Depth field now shows the figure the plan is actually
  computed against: depth at this spot at the next high tide, plus bow
  roller height. Before, it showed the bare sounder reading labelled "Tide
  adjusted", though the recommended rode already allowed for the tide.
  Typing over it still overrides the plan, and a figure with no water left
  once tide and bow height are backed out is refused rather than saved.

## [0.31.0] - 2026-09-25

### Added

- Every storage bin has its own URL. Write it to an NFC tag from the bin page,
  and tapping the tag with a phone opens that bin.
- Equipment can carry photos, taken or picked on a phone and shown on the item
  and on its bin.
- Quick add, for putting an item into the bin you are standing at without
  opening the full editor.
- Stocktake: scan bins in turn and confirm, move or flag what is in each.

### Changed

- Removing a photo from an item, or deleting an item, only takes the picture
  off that item. The picture stays in Documents. When you delete an item, you
  can also delete photos no other item uses.
- Pictures already linked to an item as documents now also appear in its
  photo row.
- Adding a photo that is already in Documents links that picture instead of
  being refused.

### Fixed

- A photo that fails to upload stays queued against its own item until you
  retry it.
- Retrying a photo that could not be prepared no longer sends the full-size
  original.
- Leaving the bin page, quick add, stocktake or an item with photos waiting to
  retry asks first.
- A photo or name entered while quick add is still saving is no longer lost.
- "Full item" from a bin no longer asks about changes you never made.
- Write tag can be cancelled.
- Saving an item's documents can no longer unlink photos added earlier in the
  same visit.

## [0.30.0] - 2026-09-23

### Added

- Forecast Conditions tile for a wall display.
- The wall clock shows the ETA at the next waypoint when a route is active.
- A next-hour rain nowcast on the wall display.

## [0.29.0] - 2026-09-23

### Added

- Inventory: an equipment registry organised by zone and bin. Equipment
  profiles now live under the Inventory panel.
- Nearby tile shows the active route, cycles through place summaries, and
  frames the map to fit the points of interest.
- Select text in a note or manual section and ask Mate about it.
- One dictation control, shared by the Mate composer and the note editor.
- A new note opens straight into the editor.

### Changed

- Turning Mate on is the consent to index your documents. Mate indexes them in
  the background and no longer asks item by item.
- Notes are created from Documents only.

### Fixed

- An alarm on a SignalK value that goes missing reads as absent, not as -1.
- The tide chart tooltip lines up with the cursor.
- Long notes scroll in the document viewer.

## [0.28.0] - 2026-09-21

### Added

- Notes: capture, file and read notes in Documents, with photos, links between
  notes, and a rich-text editor.
- Checklists run as a checklist, from either place a note is read.
- A folder of documents is a manual.
- Save one of Mate's answers as a note. Mate sees pinned notes and knows which
  manuals exist.
- Acknowledge an alarm from the banner. Forecast warnings link to the bulletin.
- The alarm banner is coloured by the alarm's severity.
- Wall displays are managed on their own page.
- Uploaded satellite charts can be removed.
- Edit a document's details on its own page.

### Changed

- The sidebar is ordered the way the boat is run, and the manual is called
  Help.

## [0.27.0] - 2026-09-19

### Breaking

- **Wall displays have a new address.** A wall display is now set up as its
  own screen, with a name, size, magnification and orientation, and is opened
  at `/display/<name>`. The old `/kiosk` address no longer exists. After
  upgrading, create the display under Wall displays, assign its pages to it,
  and point the wall browser at the new address. See
  [Set up a wall display](https://github.com/gterrill/helmcentral/blob/main/docs/how-to/set-up-a-wall-display.md).
- **SignalK and InfluxDB credentials are no longer read from environment
  variables.** `SIGNALK_USERNAME`, `SIGNALK_PASSWORD` and `INFLUXDB_TOKEN` are
  ignored. If you set them in the environment, enter them in the SignalK and
  InfluxDB sections of Settings before upgrading, or Helmcentral will connect
  to SignalK without logging in and its alarm writes will be refused.

### Added

- More than one wall display, each with its own pages. A television display
  gets slow pixel shift against burn-in, remote-control keys to step and pause
  the rotation, and an optional screen wake lock.

### Changed

- Wall display pages are listed under their screen in the sidebar, not among
  the navigation pages.

### Security

- Plugins can no longer read the key that protects stored credentials.
- Clearing or repointing a notification destination clears the credential
  bound to it.
- Webhooks cannot be aimed at addresses on the Helmcentral host itself, and
  dashboard embeds cannot point back at Helmcentral.
- A document's contents cannot instruct Mate as if they came from you.
- A malformed PDF, an oversized satellite chart upload or a bad SignalK update
  can no longer stall or crash the helm display.

## [0.26.0] - 2026-09-18

### Added

- Document search matches by meaning as well as by keyword, when Mate is set
  up with an OpenRouter key. Search says when it ran keyword-only and offers to
  index the rest.
- A new dashboard page opens already named, with its controls at the top.

### Changed

- Everything on a dashboard page is called a tile.

[Unreleased]: https://github.com/gterrill/helmcentral/compare/v0.76.0...HEAD
[0.76.0]: https://github.com/gterrill/helmcentral/compare/v0.75.0...v0.76.0
[0.75.0]: https://github.com/gterrill/helmcentral/compare/v0.74.0...v0.75.0
[0.74.0]: https://github.com/gterrill/helmcentral/compare/v0.73.0...v0.74.0
[0.73.0]: https://github.com/gterrill/helmcentral/compare/v0.72.0...v0.73.0
[0.72.0]: https://github.com/gterrill/helmcentral/compare/v0.71.0...v0.72.0
[0.71.0]: https://github.com/gterrill/helmcentral/compare/v0.70.0...v0.71.0
[0.70.0]: https://github.com/gterrill/helmcentral/compare/v0.69.0...v0.70.0
[0.69.0]: https://github.com/gterrill/helmcentral/compare/v0.68.0...v0.69.0
[0.68.0]: https://github.com/gterrill/helmcentral/compare/v0.67.0...v0.68.0
[0.67.0]: https://github.com/gterrill/helmcentral/compare/v0.66.0...v0.67.0
[0.66.0]: https://github.com/gterrill/helmcentral/compare/v0.65.0...v0.66.0
[0.65.0]: https://github.com/gterrill/helmcentral/compare/v0.64.0...v0.65.0
[0.64.0]: https://github.com/gterrill/helmcentral/compare/v0.63.0...v0.64.0
[0.63.0]: https://github.com/gterrill/helmcentral/compare/v0.62.0...v0.63.0
[0.62.0]: https://github.com/gterrill/helmcentral/compare/v0.61.0...v0.62.0
[0.61.0]: https://github.com/gterrill/helmcentral/compare/v0.60.0...v0.61.0
[0.60.0]: https://github.com/gterrill/helmcentral/compare/v0.59.0...v0.60.0
[0.59.0]: https://github.com/gterrill/helmcentral/compare/v0.58.0...v0.59.0
[0.58.0]: https://github.com/gterrill/helmcentral/compare/v0.57.0...v0.58.0
[0.57.0]: https://github.com/gterrill/helmcentral/compare/v0.56.0...v0.57.0
[0.56.0]: https://github.com/gterrill/helmcentral/compare/v0.55.0...v0.56.0
[0.55.0]: https://github.com/gterrill/helmcentral/compare/v0.54.0...v0.55.0
[0.54.0]: https://github.com/gterrill/helmcentral/compare/v0.53.0...v0.54.0
[0.53.0]: https://github.com/gterrill/helmcentral/compare/v0.52.0...v0.53.0
[0.52.0]: https://github.com/gterrill/helmcentral/compare/v0.51.0...v0.52.0
[0.51.0]: https://github.com/gterrill/helmcentral/compare/v0.50.0...v0.51.0
[0.50.0]: https://github.com/gterrill/helmcentral/compare/v0.49.0...v0.50.0
[0.49.0]: https://github.com/gterrill/helmcentral/compare/v0.48.0...v0.49.0
[0.48.0]: https://github.com/gterrill/helmcentral/compare/v0.47.0...v0.48.0
[0.47.0]: https://github.com/gterrill/helmcentral/compare/v0.46.0...v0.47.0
[0.46.0]: https://github.com/gterrill/helmcentral/compare/v0.45.0...v0.46.0
[0.45.0]: https://github.com/gterrill/helmcentral/compare/v0.44.0...v0.45.0
[0.44.0]: https://github.com/gterrill/helmcentral/compare/v0.43.0...v0.44.0
[0.43.0]: https://github.com/gterrill/helmcentral/compare/v0.42.0...v0.43.0
[0.42.0]: https://github.com/gterrill/helmcentral/compare/v0.41.0...v0.42.0
[0.41.0]: https://github.com/gterrill/helmcentral/compare/v0.40.0...v0.41.0
[0.40.0]: https://github.com/gterrill/helmcentral/compare/v0.39.0...v0.40.0
[0.39.0]: https://github.com/gterrill/helmcentral/compare/v0.38.0...v0.39.0
[0.38.0]: https://github.com/gterrill/helmcentral/compare/v0.37.0...v0.38.0
[0.37.0]: https://github.com/gterrill/helmcentral/compare/v0.36.0...v0.37.0
[0.36.0]: https://github.com/gterrill/helmcentral/compare/v0.35.0...v0.36.0
[0.35.0]: https://github.com/gterrill/helmcentral/compare/v0.34.0...v0.35.0
[0.34.0]: https://github.com/gterrill/helmcentral/compare/v0.33.0...v0.34.0
[0.33.0]: https://github.com/gterrill/helmcentral/compare/v0.32.0...v0.33.0
[0.32.0]: https://github.com/gterrill/helmcentral/compare/v0.31.0...v0.32.0
[0.31.0]: https://github.com/gterrill/helmcentral/compare/v0.30.0...v0.31.0
[0.30.0]: https://github.com/gterrill/helmcentral/compare/v0.29.0...v0.30.0
[0.29.0]: https://github.com/gterrill/helmcentral/compare/v0.28.0...v0.29.0
[0.28.0]: https://github.com/gterrill/helmcentral/compare/v0.27.0...v0.28.0
[0.27.0]: https://github.com/gterrill/helmcentral/compare/v0.26.0...v0.27.0
[0.26.0]: https://github.com/gterrill/helmcentral/releases/tag/v0.26.0
