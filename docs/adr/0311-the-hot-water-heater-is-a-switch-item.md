# ADR 0311: The Hot Water Heater Is A Switch Item

## Status

Accepted (2026-12-02). Amends
[ADR 0187](0187-equipment-items-own-their-signalk-source.md) (nine source
groups, and an id that may hold dots),
[ADR 0307](0307-the-hot-water-heater-runs-on-shore-power-and-spare-charge.md)
(switches are now items, and the relay leaves the roles block as a path) and
[ADR 0309](0309-hot-water-is-set-up-in-one-place.md) (the setup carries an item
id, and a swap or an edit of that item's source is checked).
Amended by [ADR 0312](0312-the-czone-switches-tile-is-removed.md): the switch
reader now lives in `signalk_switches.go`, and the CZone tile that shared it
is gone.
Amended by [ADR 0313](0313-new-on-the-boat-is-an-optional-setup-step.md): the
source registry now notes a switch's state leaf, so "New on the boat" can say
when a switch settled. Discovery and the InfluxDB seed still leave switches out.

## Context

The heater's relay was a raw path in the roles block,
`electrical.switches.<id>.state`. ADR 0307 kept it out of the item model because
a switch is not a kind of gear: the same relay can power a heater, a pump or a
light, and the boat has dozens of switches. The cost showed up once the heater
was set up in one place. The heater was the one piece of equipment that Inventory,
Maintenance, Documents, the Inbox and Mate's equipment lookups couldn't see, so
its manual, its service history and its photos had nowhere to live. A role that
holds a path also dodges what every other role gets from holding an item: a
delete clears it, and a changed source moves it.

## Decision

**A switch is the ninth source group.** `switch`, shaped
`electrical.switches.<id>`, with the signature `state`. Its id may hold dots,
because the boat's switches do: `venus-0`, `gx.gxInternalRelay2`, `bank.1.3`.
Each dotted part is a plain name and none is empty. The other eight shapes keep
ids with no dots. An id can't end in `state` or `name`, since those are a
switch's own leaves, and no two items may own switches where one is a dotted
prefix of the other (`bank.1` and `bank.1.3`), because a path under the shorter
one could then belong to either. The check sits in the item save, beside the
taken-source check.

**A path finds its switch from its last segment.** A leading part of
`electrical.switches.bank.1.3.state` can't say where the id ends, so
`sourceOfPath` reads the last segment instead. A path ending in `.state` or
`.name` belongs to the switch before it. Anything else under
`electrical.switches` belongs to no source, so `electrical.switches.bank.1` is
not a switch while only `bank.1.3` reports.

**Discovery never lists a switch.** A CZone bus puts dozens on the boat, and
nobody wants Discovery to ask what each one is. Every table keyed by group, the
noun, the signature, the order and the frontend labels, carries the new group
and a test checks that each has an entry, so Discovery skips the group by name.
A switch is offered only where a role asks for one. Equipment tiles don't take
the kind either. The source registry and the InfluxDB seed leave switches out as
well: the heater reads its switch from the live tree, and recording every CZone
switch would add a row for each. `sourceOfPath` still knows switches, for the
tests and for any reader that wants one; the registry asks `recordedSourceOfPath`.

**The heater role holds an item id.** `hot_water_heater` joins `roleSpecs` with
group `switch`, and replaces `hot_water_relay`. It has no "none" answer: a boat
without a heater doesn't set one up. Deleting the item clears the role, as it
does for the house bank. `loadHotWaterWiring` resolves the item's source and
adds `.state`. The relay's "accepts commands" check walks the switch tree as it
did, now for the item's source.

**The setup carries the item.** `PUT /api/hot-water/setup` takes either
`hot_water_heater`, the item's id, or `hot_water_heater_source`, a switch source
no item owns. It refuses an item that isn't a switch item. `GET` answers with
the id and, beside it, `heater_name` and `heater_source`, so a session that
can't read roles still sees which switch the heater uses, and so does the
answer to a save, built from the items the save already read plus the one it
made. The form's switch list holds the switch items already made, then a "From
the boat" group of reporting switches no item owns. Choosing from that group
only notes the source in the draft. The save checks that SignalK accepts commands
for it, then makes the item named "Hot water heater", then writes the timings,
then the role, and removes the new item again if a later write fails. A switch
that an item took in the meantime is refused with a 409. Cancelling the form
therefore leaves no item behind. The operator can rename the item in Inventory.

**The switch is switched off when it is let go.** The old stored path, a deleted
heater item, and a heater given another switch all leave a relay that may be on.
When the controller's wiring loses its relay or changes it, and the relay was
last read On or last commanded On, the controller commands the old relay Off
before dropping it, and says so in the heater's log. On the first tick after an
upgrade the wiring has no heater, so the controller uses the ignored
`hot_water_relay` path for that one command, when its saved state says the last
command was On.

The path goes into the hot water store as pending-off before anything is sent
(`hot_water_pending_off`). Each tick the controller sends Off again to every
pending switch, one try in flight per switch, until one of three things
happens: the Off succeeds, the switch reads Off, or the operator chooses that
switch as the heater again. Then the path leaves the store. A failure is logged
when its reason changes, not on every tick. While a switch is pending after a
failure, a "Hot Water Heater May Still Be On" alarm names it. After a restart
every pending switch counts as failed, so the alarm is raised again at once and
the retries go on. The one gap left is the second or so between the heater being
let go and the next tick noticing; a restart in that window loses the path.

**A save that changes the heater's switch checks the new switch.** Choosing an
item, editing the heater item's source, and an ADR 0220 swap or move all give the
heater a switch, so each asks SignalK whether the switch accepts commands, and
each is refused when it doesn't. The check runs in `updateEquipmentHandler`
before the store writes, because it waits on SignalK and must not hold the
store's transaction. A swap changes two items, so both are judged: the one that
takes the source and the one that is handed the old source. Only a save that
really changes a source asks anything, so a rename works with SignalK down.

**Only an admin changes the heater's switch through its item.** Choosing the
heater is admin only (ADR 0309), so an item save that changes the heater item's
source, a swap or move that touches it, and deleting it are refused with a 403
for any other session, before SignalK is asked. Applying a Mate changeset that
deletes the heater item is refused the same way: the apply handler looks at a
pending proposal's operations before it writes anything, answers 403 with the
same words, which the card shows as the reason, and leaves the proposal pending
so an admin can still apply it. (Mate can't change an item's source, so
deleting is the only changeset route to the switch.) Saves and deletes of other
items, by hand or by changeset, and a rename of the heater item, stay open to
anyone who can write.

**The heater item keeps a switch.** A save that would leave the heater item with
a source that isn't a switch, or with none (a move that takes its switch away),
is refused with a line saying to choose another item for the heater first. An
item that silently stopped being the heater's switch would leave the heater
quietly not set up.

**The old stored path is ignored.** Nothing converts `roles.hot_water_relay`:
one operator, no installed base. Reading the roles logs once, per path, "the
saved relay path X is no longer used; choose the heater's switch under Settings >
Hot water". The heater then reads as not set up, which the tile and Mate already
say.

## What fails, and when

- SignalK unreachable while the heater's switch changes is a 502 on the field
  (`hot_water_heater` from the setup, `signalk_source` from an item save). An
  unchanged switch is never asked again.
- A switch that takes no commands is a 400 with the same words the setup has
  always used, and nothing is written, not the source, the swap or the timings.
- An item save reads only the heater's id from the settings, so a roles block
  that doesn't parse as a whole doesn't hold up an unrelated edit. Only a
  settings file that can't be read at all refuses a save that changes a source,
  with a 500. A save that changes no source never reads the settings.
- The check and the store write are two steps. A source changed by someone else
  between them is caught by the store's own stale-source errors, not by this
  check.
- Mate's equipment lookups list the heater like any item. Nothing excludes a
  switch item by kind. `hot_water_status` still says the heater isn't set up
  until the switch is chosen.

## Rejected

- **Keep the path and add an item beside it.** Two answers for one heater, and a
  delete or a swap would move only one.
- **List switches in Discovery.** A CZone boat would show dozens of rows nobody
  can name.
- **Convert the stored path into an item at start-up.** It needs a lookup that
  can fail while SignalK is down, for one operator who can choose again in a
  few seconds.
- **Check only the setup save.** An edit or a swap could then hand the heater a
  switch that takes no commands, and nothing would say so until the heater failed
  to switch.
