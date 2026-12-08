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
Amended by [ADR 0314](0314-an-equipment-item-is-a-physical-thing-with-several-sources.md): the heater is an item of kind heater that holds its switch as one of its sources; there is no switch item named after an appliance.
Amended again by ADR 0314 (PR 5b): an item of kind circuit is refused as the heater, and a saved heater whose item becomes a circuit is never written or let go.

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
When the controller's wiring loses its relay or changes it, the controller
commands the old relay Off before dropping it, and says so in the heater's log.
It does so whatever the relay reads, because the reading may be stale, an On
may be in flight or given up on and yet land, or the relay may be unreadable.
The cost is one needless Off to a relay that was already off.

On the first tick after an upgrade the wiring has no heater, so the controller
uses the ignored `hot_water_relay` path for that one command. It sends it when
the saved state says the heater was on: the last command was On, or someone
switched the heater on at its own switch, whatever its timer says now. It
never reads the old relay, which the operator may have given another use. The
saved state is cleared and stored in the same tick, so the next start does
not switch a relay off again.

The path goes into the hot water store as pending-off before anything is sent
(`hot_water_pending_off`). SignalK answers 202 to a command it has only
accepted, so an accepted Off is not a confirmed one. The controller keeps the
path pending and follows the switch. The path leaves the store when an Off has
been accepted since it was queued and the switch reads Off now, or when the
operator chooses it as the heater again. A reading of Off alone is not enough:
it may be older than an On that has yet to land. A switch that has not read Off
within the echo timeout of an accepted Off, or that can't be read at all,
counts as failed, as does a refused or failed Off. A failure is logged when its
reason changes.

A "Hot Water Heater May Still Be On" alarm names a switch while a try on it has
failed and it does not read Off now; a switch that can't be read counts as not
off. A failed try on a switch that reads Off keeps retrying quietly, with no
alarm. There is no dismiss and no giving up.

Each pending switch backs off on its own, as a failed heater write does: 30
seconds after the first failure, doubling to ten minutes. The first try is at
once, after a restart too, and a switch has no second Off while an earlier one
is awaited. Tries to different switches overlap. After a restart every pending
switch counts as failed and none as accepted, so an Off goes out again first,
and the alarm rises at once only for a switch that does not read Off.

An On that lands after its switch stopped being the heater's is not written
into the new switch's record. No Off is sent to a switch while a write to it is
still out, and no On is sent to a switch while an Off to it is still out, so
the two never race. Letting a switch go also forgets what the rules last saw of
it, so choosing it again is not read as a hand on the switch. Each time a switch
is let go it gets a fresh pending record, so an Off accepted in an earlier spell
(the heater moved away, came back, and moved away again) does not count.

A command of ours may land after we have stopped waiting for it. The controller
keeps the last command it sent to each switch, with its time, and refreshes the
time when the answer comes back. A refused command is forgotten, because a
refusal is definite. When a switch becomes the heater's, and when an answer
comes back for a switch that is already the heater's with nothing waiting on
it, a command from the last ten minutes that the switch does not already read
is kept as a late write. The switch then following it is that command, not a
hand on the switch. This covers an On that was out while the heater moved away
and back, and an Off that timed out, or was accepted more than 30 seconds
earlier, before its switch was chosen again. A command older than ten minutes,
or one that was refused, is not kept, so a flip after that is an outside switch.
A write the rules send next asks for the same thing as the late one, so its own
pending covers both.

The switch the heater ran on is stored with the rest of its state. At the first
tick after a restart, a stored switch that is no longer the heater's, because the
wiring changed while the program was stopped, is let go of like one changed
while running. A heater cleared while running stores no switch, so a later
restart sends nothing. If the pending Off can't be stored, nothing is sent and
nothing changes: the next tick tries again, and the failure is logged once.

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
