# Set up your vessel

Helmcentral needs to know which engines, battery bank, generator, charger and
inverter are yours before it can show or watch them. These features all read
what you set up here:

- **Tiles:** The Alternator tile, the Battery & Power tile (including its dawn
  projection and state-of-charge bands), and the Generator, Solar and Tanks
  tiles.
- **Anchor auto-raise:** It needs to know when an engine is running before it
  lifts the anchor watch for you.
- **Mate's passage estimates:** Mate works out a passage's fuel from the fuel
  rate your engines have logged. The time comes from your boat's learned cruise
  pace, which needs engine rpm recorded under way.
- **Anomaly detection:** It catches frozen and impossible sensor readings,
  charging into a full house bank, and twin engines pulling apart.

Nothing is pre-filled for your boat. Until you set it up, those features show
no data or stay off, rather than guessing from whatever the boat reports.

The idea is simple. Each engine, battery, alternator, solar controller, tank,
generator, charger and inverter is an item in your equipment registry. Each
item owns the one thing the boat reports for it, called its SignalK source (for
example `propulsion.port` or `electrical.batteries.1`). The item's name is the
name you see on tiles and alarms. A few single-choice parts, such as which
battery is the house bank, are then picked from those items under **Roles**.

## Follow the Setup list

On a fresh install, **Settings → SignalK** opens with a **Setup** list, and the
dashboard shows one quiet line under the header: "Setup: 2 of 4 done · Next:
House bank". Choose that line, or the button under the next step in the list, and
Helmcentral takes you to the exact control and puts the cursor on it. The steps,
in order:

1. **Connect to SignalK.** Enter the address and port, choose **Test
   Connection**, then **Save**.
2. **Engines.** In **Discovery**, create an item for each engine the boat reports.
   An engine item counts only if its source has reported RPM. One set to a source
   that never has stays open, and the step names it.
3. **House bank.** Under **Roles**, choose the house bank.
4. **Charging and power sources.** Under **Roles**, answer the port and
   starboard alternators, the shore charger, the inverter and the generator. Each
   takes an item, or **This boat has none**. The step names the ones still open.
   The generator's AC meter isn't asked here. You assign it to the generator item
   under **Discovery**, and a generator without one doesn't hold the step open.

A step counts when it is saved. Until SignalK is connected on a new install, the
other steps wait for it. Once you've set things up, a dropped connection doesn't
reopen the list. The tiles' stale indicators say so instead.

The list and the dashboard line work out where you are every time you look.
So if an instrument is renumbered, an item is deleted or a role is cleared, the
step comes back by itself. Both go away when the last step is done, apart from
the optional **New on the boat** step described next.

## When something new turns up on the boat

Gear arrives after the first setup: a new relay, a second battery monitor, a tank
sender. So the Setup list keeps one more step after the four above, called
**New on the boat**. When something is waiting, the line under the header comes
back and says "New on the boat: 2 sources · Review". Choose it to open the list.

The step never holds the setup open. It lists only things that the boat has
reported steadily for at least 10 minutes, that are still reporting, and that no
item owns. A device that flickers for a moment is never asked about, and neither
is one that has gone quiet.

For a switch, Helmcentral asks "What does this switch power?":

- **Hot water heater:** It makes the heater's item from that switch and checks
  that SignalK accepts commands for it. Then it opens the heater's setup form so
  you can set the timings. It isn't offered once the heater is set up.
- **Something else:** Type a name, such as "Cabin fan", and choose **Add item**.
  That makes an item for the switch, which you can fill in from Inventory.
- **Ignore:** Helmcentral stops asking about that switch.

Anything else the boat reports, such as a new tank or battery, can be ignored or
given an item. **Add an item** takes you to that kind's list under **Discovery**.

Ignoring is remembered for that exact source. If the boat renumbers it, it's a
new source and Helmcentral asks again. To bring an ignored source back, open
**Settings → SignalK**, choose **Review** (or **Review ignored**) under **New on
the boat** and choose **Ask again** beside it.

Anyone who can change things sees the line, but only an admin can answer. Others
see the list with the buttons switched off. While SignalK is disconnected the
list stays and the buttons are off too, and the step says so. If Helmcentral
can't read its own record of what the boat has reported, the step says that
instead of showing an empty list.

A switch counts as there for as long as SignalK lists it, even if nobody has
switched it for hours. So it's offered once it has been listed for 10 minutes.
One catch: SignalK keeps a relay you've removed until it restarts, so Helmcentral
can offer it. Choose **Ignore** for that one.

## Assign each source to an item

1. Open **Settings → SignalK**. Once Helmcentral is connected, **Discovery**
   lists what the boat reports, grouped by kind: engines, batteries,
   alternators, solar controllers, tanks, generators, chargers, inverters, AC
   meters and temperature sensors. Each row shows its live readings so you can tell one from another, for
   example "RPM 1800 rpm · Coolant 77 °C" for an engine.
2. On a row with no item yet, choose **Assign to item** and pick one of your
   existing items that doesn't own a source yet. Or choose **Create item**,
   type a name such as "Port engine" and choose **Create**. A new item starts
   with just that name and the right system. Fill in the rest on its own page.
3. A row that names an item is done. Choose **Open** to go to the item.
4. An AC meter row offers **Assign to item** only, with no **Create item**,
   because a meter belongs to a piece of equipment that already exists. The list
   holds your generator items and items of kind Other that have no AC meter yet.
   An item keeps its own source when you assign it a meter.
5. A temperature sensor row, a GX input that reports a temperature, works the
   same way. It offers **Assign to item** only, to your heater items and items
   of kind Other that have no sensor yet. If you haven't made the heater item
   yet, the row says to make it first, and then you come back and assign the
   sensor to it. An item keeps its own source when you assign it a sensor, so
   the heater keeps its switch. A GX input that reports only humidity or
   pressure isn't listed.
6. A MultiPlus reports a charger and an inverter, which are two rows. Assign
   both to one item. Choose **Create item** on either row and name it, for
   example "MultiPlus". Then, on the other row, choose **Assign to item** and
   pick that same item. A row offers an item of kind Inverter or Charger that
   holds the other one, as well as items that hold nothing yet. An item can hold
   only one source of each kind, so a row never offers an item that already has
   one of its kind.

You don't have to visit Discovery first for the Roles. Each dropdown under
**Roles** lists your items for that kind. After them comes a **From the boat**
group. It lists sources the boat reports that no item owns, each with a live
reading, for example "electrical.batteries.512 · 13.24 V · 87%". Choosing one creates an
item named after the role, such as "House bank", and picks it. If the item can't
be made, you're told why and the role stays as it was.

When the boat reports nothing of that kind, the dropdown says so ("The boat isn't reporting any
batteries.") or says SignalK isn't connected.

A source belongs to one item. A source an item still owns that the boat has
stopped reporting stays in the list and says **Not reporting now**.

You can also set a source from the item itself: open the item in Inventory and
use **Source** under **SignalK sources**. The list is the same one Discovery and
Roles use, so there is nothing to type. An item holds at most one source of each
kind: a MultiPlus has its charger and its inverter, a generator has its AC meter,
and a heater has its temperature sensor. The source of the item's own kind is shown
under **Source**, such as the inverter on an item of kind Inverter, and every other one has its own row under it, such as
**Inverter** or **AC meter**. **Add a source** lists each kind the item doesn't
hold yet. Choose **None** on a row to take that source off, and the item keeps
the rest. If you choose a source of a kind the item already holds, the editor
says so and changes nothing. Tiles and alarms that name no kind read the
**Source** row, which for a MultiPlus of kind Inverter is the inverter. Choose the
kind on the tile or alarm to read the charger. An item of kind Other that holds
several kinds shows the first in the Add a source order.

If you made a charger item and an inverter item for the same MultiPlus before,
you don't have to join them. They carry on as they are. To join them, open the
inverter item, choose **Add a source** then **Charger**, and pick the charger
source. Because the other item has it, Helmcentral offers to move it, then you can
delete the empty charger item.

## Swap two items' sources, or move one

If you find two tanks the wrong way round, you can put them right in one save.
On the item's **Source** list, its **AC meter** list or its **Temperature
sensor** list, a source that another
item has is still there. It
shows its live reading and the item that has it, for example
"tanks.fuel.5 · 62% · on Fuel port".

1. Open the item that should have the source and choose that source under
   **Source**.
2. Read the message that replaces "Unsaved changes" at the top of the page.
   If the item already has a source of the same kind, it says "Swap sources
   with Fuel port. Fuel starboard gets tanks.fuel.5, Fuel port gets
   tanks.fuel.2." and the button reads **Swap sources**.
3. If the item has no source, or its source is a different kind of thing, it
   says "Move tanks.fuel.5 from Fuel port. Fuel port will have no source of its own." and
   the button reads **Move source**. A tank is never handed an engine's source,
   so a different kind is always a move.
4. Choose the button. A message at the bottom of the screen says "Sources
   swapped" or "Source moved". Choosing **Discard** puts everything back.

An AC meter, a MultiPlus's charger or inverter, and a generator's start relay work
the same way, one source at a time, and the owner keeps whatever else it holds. Moving the
inverter off a MultiPlus leaves the MultiPlus with its charger and its rules on it. For an AC meter, the
message reads like this. If the item already has an
AC meter, it says "Swap AC meters with Shore meter." and the button reads **Swap
AC meters**. If it has none, it says "Move electrical.ac.1 from Shore meter.
Shore meter will have no AC meter." and the button reads **Move AC meter**.
A temperature sensor works the same way. If the item already has a sensor, it
says "Swap temperature sensors with Cabin sensor." and the button reads **Swap
temperature sensors**. If it has none, it says "Move environment.venus.24 from
Cabin sensor. Cabin sensor will have no temperature sensor." and the button
reads **Move temperature sensor**. Taking a sensor away from the heater item
doesn't touch its switch or its place as the hot water heater.
Helmcentral does one swap or move per save, so a second source another item has
stays greyed out until you save the first.

In a swap, each item keeps its own bank or tank figures, because they describe
that battery or tank and not the source. A move leaves the other item with no
source, and an item with no source can't hold those figures. The message says
so ("...will have no source of its own and loses its tank figures"), and you enter them
again when you give that item a new source.

If something uses the other item, such as a tile or a role, Helmcentral asks
you to confirm first. It asks the same thing as when you change an item's own
source.

If either item's source changes while you have the page open, the save is
refused and says so. Reload the page and pick it again. That way you only get
the result you read.
A new item that hasn't been saved yet can't take a source. Save it first.

## Only real sources are offered

The bus sometimes publishes a numbered source that carries one stray reading
beside the source that carries the rest. On a twin-engine boat, for example,
`propulsion.0` and `propulsion.1` may carry only exhaust temperature while
`propulsion.port` and `propulsion.starboard` carry RPM, fuel rate and engine
hours. Helmcentral offers a source only when it reports what that kind of
equipment needs:

| Kind | Must report |
| --- | --- |
| Engine | RPM |
| Battery | voltage |
| Alternator | output current |
| Solar controller | panel power |
| Tank | level |
| Generator | state or run time |
| Charger | output current |
| Inverter | AC output power |

Reporting now isn't required. Helmcentral keeps its own record of what the
boat has reported. So an engine that is switched off is still offered once
Helmcentral has seen it report, shown as **Not reporting now · last seen 16
Oct**.

A new install starts watching when it first connects. So until an engine has
run, Discovery and the item's page say "Helmcentral has been watching the boat
since 18 Oct" and list only what has reported since then. If you keep a history
log in InfluxDB, Helmcentral reads it once, the first time it sees your boat,
and can list switched-off engines straight away. A log isn't required.

Sometimes an item is set to a source that reports other readings but has never
reported its own. When that happens, Helmcentral says so in red on that source
(in Discovery, under the role, and on the item's page). The Setup step stays
open with the item's name and the source. Open the item and choose the source
that does report it.

Helmcentral makes this call only after it has watched the boat for a week. Time
the connection to SignalK was down doesn't count. A history log counts for the
days it covers, together with the time watched. Before that, it doesn't guess.
It doesn't guess either for a source it has never seen at all, such as an engine
laid up since before it started watching. The step stays done and notes that it
couldn't check yet.

Names come only from items. There are no separate battery names, solar names,
engine names or tank labels any more. A tank shows on the Tanks tile once an
item owns it. A battery or solar controller no item owns shows under its
number. If you upgraded from the old Vessel settings, an item was made for each
battery, solar controller, tank and engine you had named. You can delete the
ones you don't want.

## Engines

An engine is an equipment item mapped to a `propulsion.` source. Map one for
each engine the boat has.

- Give the item an engine profile and the engine's tiles take that profile's
  ranges and alarm limits. Add an Engine Cluster tile and choose the engine
  from the list. See [Show equipment on a tile](show-equipment-on-a-tile.md).
  There is nothing to copy across, and no per-tile limits to keep in step.
- The Alternator tile appears when a mapped engine is turning, and anchor
  auto-raise only acts while one is. With no engine mapped, or none reporting,
  the tile stays hidden and auto-raise does nothing.
- Mate's passage estimates use these engines for fuel history, and say engines
  aren't set up if you have mapped none.
- The frozen-sensor check is ready once one engine is mapped. The
  engine-differential check (comparing engines against each other) needs two.

### When an engine goes quiet instead of reading zero

Some engine gateways stop sending anything once the engine is switched off,
instead of sending an RPM of zero. SignalK then goes on saying the engine is
started, and the autostate plugin reports motoring whenever the boat moves, even
when you're sailing.

If your boat does this, you can have Helmcentral correct SignalK:

1. Open **Settings → SignalK** and find **Engines**.
2. Turn on **Mark engines stopped when RPM goes quiet**.
3. Choose **Save** in the bar across the top of the screen.

After that, once a mapped engine's data has been quiet for about two minutes,
Helmcentral sets that engine to stopped on SignalK. It writes the state only,
never an RPM. SignalK sets the state back to started when the engine next runs.

Helmcentral keeps checking every 15 seconds while the engine stays quiet. If
SignalK still says started, it writes stopped again, and it stops once SignalK
says stopped. That way a SignalK restart that brings the old started state back
whilst the engine is still off gets corrected too.

If a mapped engine has no state on SignalK at all, there's nothing to correct
and Helmcentral can't mark it. It says so once in the log.

It only acts when another device on the same connection to SignalK is still
sending. If Helmcentral loses the whole connection to the engine data, that
looks like a lost connection and not a switched-off engine, so nothing is
marked. For the same reason, an engine that is alone on its connection is never
marked, since a dead connection looks just the same as a switched-off engine
there.

Here's the risk you take by turning it on. Say the engine's own interface, for
example an engine gateway like a CANvu, fails or loses power while the engine
is running. If other devices on the same NMEA 2000 network keep talking, that
looks exactly like the engine being switched off. After about two minutes Helmcentral
marks the running engine stopped. SignalK puts started back as soon as RPM
returns.

It's off until you turn it on, because it only suits a gateway that really goes
quiet when the engine stops.

## House bank

1. Map the bank's battery source to an item as above, for example "House bank".
2. Open the item. Under **SignalK sources**, enter its **Cells** and **Capacity**.
   Leave **Warn override** and **High override** blank to use the profile's own
   thresholds, multiplied out by your cell count. Fill either in only if your
   bank needs a different number than the profile gives.
3. Under **Profile**, pick the battery profile: the chemistry and charge
   thresholds. Save the item.
4. Open **Settings → SignalK**, find **Roles**, and set **House bank** to that
   item. Choose **Save** in the bar across the top of the screen.

This is the bank the Battery & Power tile reads for state of charge, voltage,
current and power. If the bank reports its own nominal capacity, Helmcentral
uses that. Otherwise it uses the capacity on the item. The overnight dawn projection and
the state-of-charge bands follow the same bank. With no house bank chosen, the
tile says "No house bank chosen" and links to **Settings, SignalK, Roles**, and
the bands and dawn figure are absent. Solar, Loads, Shore and the voltage of the
readout battery still show. A bank that is chosen but not reporting shows a dash.
See [Set battery state-of-charge
bands](set-battery-state-of-charge-bands.md).

If you later move the house bank, either by choosing another item or by giving
the item another source, the state-of-charge bands move with it.

## Alternators

The Alternator tile shows what each engine's alternator is putting out. The
boat's instruments number the alternators in their own order. That order can
change when equipment is reinstalled, so Helmcentral doesn't assume which number
is port and which is starboard.

1. Map each alternator to an item ("Port alternator", "Starboard alternator").
   With the engines running, the one that is charging shows a current in
   Discovery.
2. Under **Roles**, set **Port alternator** and **Starboard alternator**. An
   item chosen for one side can't be chosen for the other.
3. Choose **This boat has none** if the boat has no alternator on that side. With
   only one side set, the tile shows a single alternator.
4. Choose **Save** in the bar across the top of the screen.

A side that isn't set shows no reading on the Alternator tile. Until you set
at least one side, the tile is empty.

## Electrical

The boat's instruments number the generator, the AC meters, the chargers and
the inverters in their own order. That order can change when equipment is
reinstalled, so Helmcentral doesn't assume which number is which.

1. Map the generator, the shore charger and the inverter to items, and any
   battery you want as the voltage readout. A MultiPlus is one item that holds
   both its charger and its inverter, so you can choose it for both **Shore
   charger** and **Inverter**.
2. Under **Roles**, set **Generator**, **Shore charger**, **Inverter** and
   **Voltage readout battery** to those items.
3. Under **Discovery**, assign the AC meter the generator feeds to the generator
   item. **AC meters** lists each circuit the boat reports with its live power.
   Start the generator and pick the one that reads load. You can also open the
   generator item and use **Add a source**.
   On the generator item, **Add a source** also offers **Switch**, for the relay
   the GX uses to start the generator, such as `electrical.switches.venus-0`.
   Discovery doesn't list switches, because a boat with a CZone bus has dozens, so
   you pick the relay from the item. Holding it records which relay belongs to the generator, so that
   nothing else uses it. Helmcentral never switches that relay: the GX generator service owns it. The
   Start and Stop buttons on the Generator tile ask the GX to start or stop the
   generator, and the GX moves the relay. If you start the generator from the
   panel by the distribution cabinet or from its own button, Helmcentral sees it
   run through the AC meter.
4. Choose **This boat has none** for any the boat lacks. That is an answer, and
   it finishes the setup step. **Not set** means you haven't answered yet. Both
   show no figures. Choose **Save** in the bar across the top of the screen.

What each one does:

- **Generator.** The Generator tile reads its state and runtime from it, and its
  Start and Stop buttons control it. With none chosen the tile says the generator
  isn't set up, links to **Settings, SignalK, Roles**, and offers no Start or
  Stop.
- **The generator's AC meter** is the Generator tile's Power card. With no meter
  on the generator item, the card says "<generator name> has no AC meter" and
  shows no power figure.
- **Shore charger** is the Shore line on the Battery & Power tile.
- **Inverter** is the AC part of Loads on the Battery & Power tile. Not set
  leaves it blank, and Loads reads `--` because the total would otherwise leave
  out the AC draw.
- **Voltage readout battery** is the voltage in the tile's footer, labelled with
  the item's name. Not set, or a battery that isn't reporting, leaves the
  voltage out.

The shore charger and the inverter also decide which nights the dawn projection
and the morning report's overnight check trust. A night when shore power was
connected is skipped. So is a night when the inverter was charging the bank from
shore or from the generator, because the bank didn't discharge naturally. A
night is only screened for the ones you chose. A night the inverter logged
nothing for is skipped too, because there is nothing to say it didn't charge.
With no inverter chosen, or no history for it at all, charging isn't checked and
nights stay in. The Dawn figure's hover text says "charging not checked" then,
and so does the morning report's overnight finding whenever it appears. The
generator itself isn't used for this, because it can run without its own state
ever changing.

## Hour meters

An engine or a generator has an hour meter, read from the source you mapped it
to. You don't enter a path. Open the item and **Maintenance** shows the hour
meter, read only. If it says **Not reporting**, either the item has no engine or
generator source mapped, or the source doesn't publish a runtime counter. In
that case, service rules counted in hours can't count hours for it.

## Saving, and what each check needs

Assigning a source or creating an item takes effect at once, like any change on
an item's own page. The roles save together with the rest of Settings. The bar
appears as soon as you change one, **Discard** puts it back, and if you try to
leave Settings with changes unsaved you are asked first.

The house bank and the voltage readout battery don't offer **This boat has
none**: the bank is needed for most of the electrical tiles.

Under **Roles**, each check shows whether it is ready, or what is still
missing, so you always know what saving will turn on.

If an item loses its source while a role still points at it, the role's figure
shows no data and the log says why. The role list shows **Item no longer
assigned** until you choose again. If the item is deleted, the role is cleared
and shows **Not set**. Other settings still save.

## Before you clear a source or delete an item

Clearing an item's source, moving it to another, or deleting it affects
everything that uses it. When something does, Helmcentral lists what first and
asks you to confirm, for example:

> Used by 2 tiles (Underway: Port, Wall: Engines: Port), anchor auto-raise, the
> engine checks, the House bank role, 3 state-of-charge alarm rules.

Tiles are named by their page and title. The list also covers these:

- **Features:** The ones that read an engine, battery or tank.
- **Roles:** The roles the item plays.
- **Alarm rules:** The rules that watch its readings, including limits set on a
  gauge.

Nothing is removed behind your back:

- **Clearing the source** leaves every tile in place, showing **Not mapped**
  with a link to the item. The roles stay on the item, and the figures and alarm
  rules that depend on its source show no data until you map it again.
- **Moving the source** takes everything that uses the item to the new source.
- **Deleting the item** leaves its tiles showing **Equipment removed** and
  clears the roles it played. The state-of-charge rules stay in place, watching
  nothing until you choose a new house bank.

If nothing uses the item, you are asked nothing more than before. If Helmcentral
can't work out what uses it, the confirmation stays switched off and says why.

## Excluding a sensor you know is dead

A sender that has failed outright (a stuck or open-circuit reading) can
trip the frozen or impossible-reading check forever. There's no settings list
for this. You handle it from the alarm itself. Open the alarm card for that
check and choose **Ignore** followed by the sensor's name (for example
**Ignore Port engine exhaust temperature**) for the reading you want excluded.

To see everything currently ignored, or to bring one back, open **Settings →
Alarms** and look under **Ignored sensors**.

The same list decides which engine readings Helmcentral learns from. Open
**Settings → InfluxDB** and look under **Learned normal**. Each engine's readings
are listed there with a switch and the reason beside any Helmcentral has left
out by itself, such as a sender that never changes. Turn a switch off and that
reading is added to **Ignored sensors**, so it's left out of the learned normal
and of the frozen check. Turn it back on and it's removed from the list. The
rpm and coolant readings can't be switched off, because Helmcentral uses them to
tell when the engine is running steadily.

Every reading starts switched on. You don't have to visit this page for a sender
you've just repaired, because Helmcentral starts using it once it has an hour of
running.

## Owner and insurance

Mate fills in insurance declarations and marina applications from these, so
they are worth entering once. None of them is needed for anomaly detection.

1. Open **Settings → Vessel** and find **Owner & insurance**.
2. Enter the owner's name, phone and email, the insurer and policy number, the
   home marina and berth, and the storm delegate. The storm delegate is whoever
   prepares the boat when you're away, along with how to reach them.
3. Under **Particulars**, enter the length overall and beam in metres. The
   boat's live instruments supply a length too when they publish one, shown at
   the top of the section. The figure you enter here is the one kept for
   forms.
4. Choose **Save** in the bar across the top of the screen.

Leave a field blank if you don't want Mate to use it. It asks instead. See
[Fill in a form with Mate](fill-in-a-form-with-mate.md).

## Helm height

Helmcentral turns how sharply the boat rolls into the sideways push you feel at
the helm, in g. For that it needs to know how high the helm sits above the
waterline. There's no standard figure for a boat, so it doesn't guess one.

1. Open **Settings → Vessel** and find **Particulars**.
2. In **Helm height above the waterline (m)**, enter the height in metres,
   measured from the waterline up to where you stand or sit at the helm. It
   must be more than 0 and no more than 30. Leave it blank if you'd rather not
   set it.
3. Choose **Save** in the bar across the top of the screen.

Until you enter a height, there's no sideways g for any passage. Change it
later and every passage, old ones included, uses the new height straight away,
because Helmcentral works the figure out each time it reads one. No screen shows
it yet. For how the figure behaves, see [Passages](../features/passages.md).
