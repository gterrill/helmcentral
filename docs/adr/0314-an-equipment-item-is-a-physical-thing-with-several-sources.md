# ADR 0314: An Equipment Item Is A Physical Thing With Several Sources

## Status

Accepted (2026-12-07). Built across PR 1 to PR 8d, each described below. Amends
[ADR 0187](0187-equipment-items-own-their-signalk-source.md) (one source per
item, the item's kind taken from its source, the generator's AC input as a bare
instance, state-of-charge bands bound by `path_role`),
[ADR 0147](0147-silent-source-ignores-key-off-and-plugins.md) (the key-off
window, for parts of an engine),
[ADR 0307](0307-the-hot-water-heater-runs-on-shore-power-and-spare-charge.md)
(solar chargers to watch as raw GX ids) and
[ADR 0311](0311-the-hot-water-heater-is-a-switch-item.md) (the heater as a switch
item).

### Built in PR 1

Alarm rules now watch a reading of an item, of a role, or of the Vessel. A rule
stores `item_id`, `source_group` and `reading`, or `role` and `reading`, or the
reserved `item_id` "vessel" with the full path as the reading. The path is
worked out each time the rules are read and is never stored. `path_role` and
the rules that moved onto the house bank's path are gone. Old rows read as
Vessel rules on their path, and the rules list marks those that sit on an
item's source so the operator can choose the item.

The operator settled four cases the first design left open:

1. A plain edit that moves an item's source to an unclaimed source in the same
   group keeps the item's rules with the item. Only a change to a different
   group releases them to the Vessel.
2. Removing an item whose rules have no source left, such as the giver after a
   move, deletes those rules. The dependants list names them first.
3. Helmcentral's own per-engine checks are readings of the engine item, so they
   follow it through a swap.
4. A plain gauge tile with zones keeps its raw path and its rule id. Its rule
   names the item that holds the path's source, worked out each time the rules
   are derived, and the dependants list no longer matches by path prefix (PR
   8c).

### Built in PR 2

The hot water heater's solar chargers are now solar equipment items. The roles
block holds `solar_items_to_watch`, a list of item ids, at most 12. Each tick
the heater looks the items up, so a swap, a move or an edit of a source reaches
it without a save. `solarSourceOf` is the one place that decides what counts as
a solar charger.

The operator settled four decisions:

1. The old `solar_chargers_to_watch` list is not converted. It still parses, so
   the file loads, and the log names its entries once per process and says they
   are ignored. The next save drops the key. The operator chooses the chargers
   again.
2. A watched item that has no solar source, or is no item, holds the charging
   rule off and raises "Hot Water Solar Charger Not Set". The heater then runs
   only on shore power, the morning run or the operator's say, as it does for a
   charger that stops reporting.
3. Deleting an item, by the handler or by a Mate changeset, clears every role
   that names it, including its id in the solar list. Before this a changeset
   delete left the roles standing.
4. The setup form lists solar items, not Discovery rows. A saved entry that is
   not a solar item stays in the list so the operator can untick it, and the
   form says how many solar controllers have no item yet.

Still to build: everything under "Decision" that is not about alarm rules or
the solar chargers.

## Context

ADR 0187 gave each equipment item one SignalK source and took the item's kind
from it. That fitted a battery or a tank, and it has bent every time a real
piece of gear reported in more than one place:

- **The hot water heater** has a relay and may have a temperature sensor. ADR
  0307 kept the relay out of the item model; ADR 0311 brought it in by making a
  switch item and naming it "Hot water heater". The heater's manual and service
  history now hang off a relay. Replace the heater and keep the relay, and the
  new heater inherits the old one's records. Add a temperature sensor, and there
  is nowhere to put it.
- **The generator** reports its own readings under `electrical.generator.<id>`,
  is started by a switch, and has its real power measured by an AC meter. Only
  the first is on the item. The AC meter is a bare instance id in the roles
  block, and the switch is nowhere.
- **The engine** has a starter battery. Nothing says the battery belongs to the
  engine, so nothing can show a flat starter battery as the engine's problem.
- **Alarm rules** hold a literal path. One rule, the house bank's state of
  charge, follows a role through `path_role`; every other rule stays on its path
  when ADR 0220 swaps a source between two items, so a tank alarm can watch the
  wrong tank. The item's dependants list finds its rules by matching path
  prefixes, a guess the store could know for certain.
- **Solar chargers to watch** are raw GX ids, though `electrical.solar.<id>` is
  already an item group.

The same boat is described in three ways: items, roles that name items, and
paths that name neither.

## Decision

**An equipment item is a physical piece of the boat's gear.** It reports
through any number of sources, and a source belongs to one item. The nine
source groups of ADR 0187 and 0311 keep their shapes, and an item now holds a
list of them. Two groups join them, because this ADR's own examples need them:
an AC meter, `electrical.ac.<id>`, and a temperature sensor. The temperature
group's shape is settled when it is built, from what the boat reports.

An item holds at most one source of each group, and the store refuses a second.
*Generator → state* then names one path, never a choice between two. A second
switch on the generator, such as its preheat, is a part of the generator with a
switch of its own.

Because an item holds several sources, "the item's source" means nothing on its
own. A reader that means a group asks for that group: the inverter role finds a
MultiPlus through its inverter source, the battery figures need a battery group,
a tank's levels need a tank group, the hour meter comes from the engine or the
generator, and a take moves only the group taken. Only a reader with no group to
ask for, such as a tile that names none, uses the item's **own source**: the
first group it holds in the order engine, battery, alternator, solar, tank,
generator, charger, inverter, switch. An AC meter or a temperature sensor is
never an own source. A MultiPlus that holds a charger and an inverter reads as
its charger.

**The profile sets the item's kind.** A source no longer says what the item is:
the heater holds a switch and a temperature sensor, and neither makes it a
heater. Its profile does.

- Profiles today know four kinds: engine, alternator, generator and battery.
  New kinds join them for the rest of the boat's gear: heater, tank, solar
  charger, charger, inverter and circuit. The vessel has a kind of its own,
  which no other item can take. Other covers gear that has no kind yet, such as
  a bilge pump known only by its switch, so nothing waits on a new kind being
  written.
- Every kind has a generic profile, named for the kind alone ("Alternator").
  Choosing what an item is, as Discovery's Create item already asks, chooses
  that generic profile. A make and model is never required; the operator can
  pick one later, and it must be of the same kind.
- So every item has a profile and a kind, and no new user has to find a model
  number to get one.

- The heater holds its switch and, if fitted, its temperature sensor.
- The generator holds `electrical.generator.<id>`, the AC meter on its output
  and, if the operator wants it recorded, the relay the GX starts it with. The
  GX generator service drives that relay from `manualStart`, so Helmcentral reads
  it and never writes it. A start from the panel or the generator's own button
  shows through the AC meter. The `generator_ac_instance` role goes.
- An engine holds `propulsion.<id>`.

**One item may be part of another.** Each engine's starter battery is part of
that engine. An item is part of at most one other, and the store refuses a loop.
Removing the larger item unlinks its parts, which stay as items of their own.

**A switch belongs to the item it powers.** A switch that feeds more than one
item is a circuit, an item of its own: one breaker for both bilge pumps, or the
switch that joins the two starter batteries so one engine can start from the
other's. There is no switch item named after an appliance. Discovery still
never lists switches (ADR 0311); a switch is offered where an item asks for one.

**The vessel holds every source no item has claimed.** Depth, position, wind and
the like need no item, so the operator creates nothing to alarm on them. The
vessel is an item that is never removed and is part of nothing.

- When an item claims a source the vessel held, the rules on its readings go
  with it.
- When an item lets a source go, or is removed, the source returns to the
  vessel and its rules come back with it. Make a depth sounder item, then remove
  it, and depth is still alarmed.
- A swap or move between two items is not a claim: rules stay with each item
  (below).

**An alarm rule watches one reading of one item.** *Port engine → oil
pressure*, *House bank → state of charge*, *Vessel → depth below transducer*.

- A rule follows its item. A swap or a move between two items
  ([ADR 0220](0220-a-source-can-be-swapped-between-items.md)) leaves
  each rule on the physical thing it was written for, and the rule now reads
  the item's new source. That is the point of the swap: the mapping was wrong,
  the gear wasn't.
- A rule may watch a role instead of an item: *House bank → state of charge*
  watches whichever item the house bank role names, and choosing another bank
  moves it, as it does today. That is the one case where a rule does not stay
  with one item. The literal path behind `path_role` goes.
- The dependants list reads an item's rules from the store, with no prefix
  match.

**An alarm on a part also shows under the item it is part of**, and no higher.
A starter battery at 11.8 V names the battery and its engine, so the operator
reading the engine's card sees it there.

**A quiet source is an alarm on its item.** If the heater has a temperature
sensor and it stops reporting, the heater has the alarm. A vessel-held source
is watched as now: the silent-source check (ADR 0132, 0147) still reports a
network device that set up a pattern and stopped, so a dead depth sounder is
raised whether or not anyone made it an item.

**A part that runs with its item is quiet when that item is off.** The part's
profile says whether it reports only while the item it is part of runs.

- An alternator's profile says so. Quiet or staged null beside an engine that is
  off, it raises nothing; beside a running engine it raises an alarm on the
  alternator. The generator's own alternator, or a watermaker that runs only
  with the generator, follows the same rule under the generator.
- A starter battery's profile says it keeps reporting, so it is watched with
  the engine off.
- Helmcentral already tells an engine that is off from one whose gateway failed
  ([ADR 0163](0163-a-engine-cluster-reads-a-quiet-engine-as-off.md),
  [ADR 0292](0292-mark-silent-engines-stopped.md)): the engine's sources are
  quiet while their network device still carries other traffic. A generator's own readings say whether it runs.
  Each kind that parts can run with needs such a reading of its own.

For parts, this replaces the silent-source check's 60-second window
([ADR 0147](0147-silent-source-ignores-key-off-and-plugins.md)), which excuses
any network device that fell quiet within a minute of an engine: a guess from
timing where the store will now know what belongs to what. The window stays for
every other device, such as a DC-DC charger on the ignition circuit that nobody
made part of an engine.

**Roles keep naming items.** A role states what the item must have rather than
what it is: the heater role takes an item with a switch that accepts commands.
Solar chargers to watch become a list of solar items.

## What fails, and when

- A source claimed by a second item is refused with the owner's name, as now.
- An item made part of something already part of it is refused.
- The heater item losing its switch leaves the heater not set up, and the save
  says so first, as ADR 0311's "the heater item keeps a switch" does now.
- Removing a circuit leaves the items it fed in place, without that switch.
- A part whose profile says it runs with its item, under an item whose running
  can't be read (its own sources quiet with their network device quiet too), is
  watched like any other part: a lost gateway is not an engine switched off.
- A heater fed through a shared circuit can't be controlled. The heater role
  needs the heater's own switch, because switching a shared breaker switches
  everything on it; the setup refuses the heater and says why.

## Rejected

- **Keep one source per item and add items for each signal.** It is the model
  that produced the heater-as-relay. Every extra sensor becomes an item the
  operator has to create and name.
- **An item for every reading nobody owns.** A depth sounder item, a GPS item,
  a wind instrument item before any alarm can be set: too much data entry for
  no gain. The vessel holds them until an item wants one.
- **Let an item be part of several.** A battery serving two engines is the
  case. On Pikorua each engine has its own and a circuit joins them; a boat with
  one shared starter battery leaves it part of neither.
- **Take the kind from the item's first source.** The heater's first source is
  a switch, which says nothing about what it powers.
- **Require a make and model on every item.** Too fussy for a new boat being
  set up; the generic profile gives the kind without one.
- **Rules follow the source.** Then a swap moves the alarm to the wrong tank,
  which is the failure ADR 0220 was written to end.

## Consequences

- Stored state changes shape: the item's source becomes a list, rules carry an
  item and a reading, and the generator's AC input and the solar chargers to
  watch move onto items. One operator, no installed base, so nothing converts;
  the CHANGELOG entry under Breaking says what to choose again.
- Every reader that asks an item for its source asks for a source of a given
  group instead.
- Tiles keep naming items, and an equipment tile can show readings from any of
  the item's sources.

## Built in PR 3a

Kinds and generic profiles landed first, ahead of the Vessel row. The operator
settled four points on the way:

- **Generic profiles are seeded rows.** Each kind has a row `generic.<kind>` in
  the profiles table, inserted when the store opens and left alone if it already
  exists. An edit to one survives a restart, and a row that goes missing comes
  back empty. The operator can edit a generic's limits and service but cannot
  delete it, change its kind or id, or give another profile the `generic.`
  prefix. A constant in code would have made the first edit impossible.
- **No profile reads as Other, and the editor hints.** Existing items convert
  to nothing. An item whose source group maps to a kind (a battery source, an
  engine source) shows a one-click hint to make it that kind. A profile that is
  missing or failed to load gives no kind, shown as an error that names the
  profile, never as Other.
- **The server never fills a profile in from the source group.** Discovery's and
  Roles' Create item send the generic of the row's group explicitly, and the
  server stores what it is given. A kind taken from the source would have
  returned the heater-as-relay problem this ADR set out to end.
- **Changing the kind resets the item to that kind's generic.** The existing
  profile-change preview lists the maintenance jobs that leave, and the operator
  confirms them.

The vessel kind exists as a generic so 3b can use it, and the store refuses it
on any ordinary item, whoever asks: the REST handlers, Mate and import.

## Built in PR 3b

The Vessel is a real row. The documents store seeds the id `vessel`, named
"Vessel", on `generic.vessel` with no source, when it opens. The seed is an
`INSERT OR IGNORE`, so a rename survives a restart and a row removed by hand
comes back. It is a seed, not a conversion: nothing moves onto it.

- **The store enforces what the Vessel is.** `deleteEquipmentTx` refuses to
  delete it. `validateEquipmentSource` and `takeEquipmentSourceTx` refuse a
  source on it, and as the giver or taker of a swap or move. `updateEquipmentTx`
  refuses any profile but `generic.vessel` on it. The vessel profile stays
  refused on every other item, so the one exception is the pair of id and
  profile. REST, Mate and import meet the same checks.
- **Everything else is allowed.** The operator renames it and gives it notes,
  documents and maintenance like any item.
- **The holders endpoint reads its name from the row.** The made-up
  `{"id":"vessel","name":"Vessel"}` is gone, so a rename shows in the alarm
  rule Watches picker. A missing row is a server error, not a default name.
- **Readers that skip it by construction.** The Vessel has no source, so the
  source-based readers (roles, the tile pickers, the vessel view, discovery)
  never see it. Roles validation refuses its id for every role and for
  `solar_items_to_watch`. The editor hides Delete, the source section and Make
  and model, and shows Kind fixed.
- **Mate's `vessel_particulars` record is a different record type.** It uses the
  same id string, but a Mate change names its type as well as its id, so the two
  never meet.

## Built in PR 4a

An item's SignalK source moves into a table of its own, with no change an
operator can see. PR 4 is split in three: 4a is storage, 4b makes the API carry
`sources` keyed by group, and 4c adds the `ac` group, the editor's Sources list
and removes `generator_ac_instance`. Until 4b the API keeps `signalk_source` and
`source_kind`, and an item holds at most one source.

```sql
equipment_sources(item_id, source_group, source)
  PRIMARY KEY (item_id, source_group), UNIQUE(source),
  item_id REFERENCES equipment(id) ON DELETE CASCADE, CHECK (item_id <> 'vessel')
```

- **One row per group per item, and each source on one item.** The primary key
  and `UNIQUE(source)` replace the partial unique index on the old column, which
  is dropped. The check keeps the Vessel sourceless in the table as well as in
  the validators.
- **Deleting an item removes its rows.** The business database enforces foreign
  keys (`openSQLite` reads the pragma back), so the cascade fires, and the
  delete path reads the source first so the item's rules go back to the Vessel.
- **A swap or move deletes the giver's row before writing the taker's**, so
  `UNIQUE(source)` never trips inside the transaction.
- **A rule moves with its item only inside a group.** `updateEquipmentTx`
  releases an item's rules to the Vessel when its group changes, as before.

### The one-off copy

When the table does not exist yet, one transaction creates it, copies each
non-empty `equipment.signalk_source` into it and drops the old partial unique
index. On every later start the table exists and nothing is copied, so a source
the operator clears stays cleared. The old column is left as it was at upgrade
and never written again, so a rollback to the previous build still finds its
sources. It is a dead column, as `hour_meter_path` is.

This is an operator-approved exception to "nothing converts". The operator
decided it because the hot water heater's switch cannot be picked again by
hand, so a plain "start empty" would lose a mapping that cannot be rebuilt. A
stored value that does not parse, two items holding one source, or a source on
the Vessel stops startup with an error naming the items. Nothing is skipped.
The log carries one line with the number copied, and only when it copied any.

## Built in PR 4b

The equipment API now carries `sources`, an object keyed by source group, in
place of `signalk_source` and `source_kind`. An item still holds at most one
source, so an operator sees nothing change.

- **The shape.** An item reads `{"sources": {"battery": "electrical.batteries.512"}}`,
  or `{}` when it holds none, never null. A POST or PUT takes the same object.
  `hour_meter_source` stays, derived from the source as before.
- **A PUT must say what the item holds.** A body with no `sources` key is a 400
  naming the field, so a client that still sends `signalk_source` cannot clear
  an item's source without knowing. A POST may leave it out, meaning none. The
  old field is not read.
- **Each key is the group of its value.** `parseSource` decides the group; a
  key that disagrees, or a value that is no source, is a 400 on `sources`. A
  second entry is refused with "an item holds one source until AC meters
  arrive", which 4c lifts.
- **The store keeps one row per item.** `take_source_from` and `take_source_mode`
  are unchanged, and a swap or move reads the one source out of the map.
- **Mate** shows `sources` on the equipment snapshot and still cannot set it
  ([ADR 0320](0320-mate-can-give-an-item-its-sources.md) lets it). An
  update that leaves it out carries the current value through, as every other
  field does, and a refused source is a field error on `sources`.
- **Readers ask by group.** `sourceOf(item, group)` returns an item's source in a
  group. `tileSource(item)` returns the one source for the readers that have no
  group to ask for, such as tiles and lamps; PR 8b renamed it `ownSource`, and PR 8d
  made it follow the group order. The backend
  readers that work from the vessel's list of sources already hold one
  `(item, group)` row each, so they needed no change. On the frontend,
  `itemSource` and `tileSource` in `lib/equipment-sources.ts` do the same, and
  `sourcesOf` builds the object a save sends.

## Built in PR 4c

The AC meter is the second source an item can hold, and the generator's AC input
role is gone. An item now holds one source of its own plus at most one AC meter,
until PR 8d let it hold more.

- **The `ac` group.** `electrical.ac.<id>` is a source shape like the other
  nine. Its signature is a real-power leaf (`phase.A.realPower`,
  `phaseA.realPower` or `realPower`), so `electrical.ac.loads` and a node that
  carries only current are never offered, and `electrical.ac.0.phase.A` is not a
  source. Discovery lists the group through the same loop as the rest, and the
  old AC rows and their regular expression are gone. An AC meter row offers
  Assign only, to an item of kind generator or Other that holds no meter. It has
  no Create item, and the New on the boat list never offers one.
- **The limit.** `checkSources` refuses a second source outside the group with
  "an item holds one source plus an AC meter for now". One meter per item is the
  primary key. The editor's Add a source offers only what the server would
  accept.
- **Rules per group.** Assigning a meter claims the Vessel's rules on it.
  Clearing it releases only that group's rules to the Vessel, with their full
  paths. A plain edit within the group keeps them. A delete releases every group
  and deletes the rules whose source has already gone.
- **Take per group.** The taken source's group picks the slot. A take into a
  held slot is a swap and into an empty slot a move, and `take_source_mode`
  must agree. A move takes only that group from the owner, so the owner keeps
  its other source and its rules, and its rules for the moved group watch
  nothing. Battery and tank figures clear only when the moved group is a
  battery or a tank. One save does one take: a second source another item owns
  is refused.
- **A rule on an item with two sources must name its group.** The REST handler
  and Mate both go through `checkAlarmRuleTarget`, which refuses a rule with no
  `source_group` on such an item ("choose which of its sources"). Mate's
  `source_group` is writable on create for that reason. The holders list has one
  entry per item and source, with a group label on the AC meter entry of an item that holds both, and
  `alarmRuleNeedsItem` flags a Vessel rule under an AC meter an item owns.
- **Dependants take a group.** `GET .../dependants?group=ac` lists the rules
  with that group and, when the item is the generator, "Generator real power on
  the Generator tile". It lists none of the item's tiles. Without a group it is
  the whole item, as a delete needs.
- **The role is removed.** The vessel view fills `GeneratorACInstance` from the
  generator role item's AC meter, so the real-power read is unchanged. A
  generator item with no meter reads no real power, logs once that the
  generator's AC meter is not assigned, and the electrical payload carries its
  name in `generator_ac_missing`, which the Generator tile shows as "<name> has
  no AC meter". That is a fact about the boat, not a Setup gap. An old
  `generator_ac_instance` still parses, is logged once, is ignored and is
  dropped on the next save of the roles block, as `solar_chargers_to_watch` is.
  The operator assigns the meter to the generator item (CHANGELOG, Breaking).
- **Hour meter.** An item's hour meter comes from its own source, so a generator
  that holds a meter still reads the generator's runtime. A meter alone gives
  none.
- **Readers.** `tileSource` and `equipmentSourceExpr` mean the item's own source
  and skip the meter, so tiles, lamps and the source-item readers see no change.
  The source-item list has one row per source, so code that looks an item up by
  id skips the `ac` rows. The editor's Sources list has one row per source:
  Source, AC meter, and Add a source for what is still allowed.

## Built in PR 5a

The `temperature` group is the third source an item can hold, and the readers
that meant "the item's own source" no longer say it as "not the AC meter". An
item now holds one source of its own plus an AC meter and a temperature sensor,
until PR 8d let it hold more. PR 5b puts the heater's sensor on its tile.

- **The shape.** `environment.venus.<id>` is a source shape like the other ten,
  with `sourcePath` giving `"environment.venus." + id`. It covers GX inputs
  only. No tank sensor is fitted on the boat yet, so the shape widens when one
  is, rather than guessing at a path nobody has seen. Its signature is the
  `temperature` leaf, so a GX node that reports only humidity or pressure is
  never offered, and `environment.venus.24.temperature` is a leaf, not a source.
  `environment.outside`, `environment.water` and `environment.venus` belong to
  no item. `sourceOfPath` resolves `environment.venus.24.temperature` to
  `environment.venus.24`, and `electrical.batteries.1.temperature` still
  resolves to the battery. The noun is "temperature sensor", listed after the AC
  meter in `sourceGroupOrder`. The source registry and the InfluxDB seed build
  their patterns from the shapes, so both pick up the new paths with no change.
- **The limit.** `checkSources` refuses a second own source with "an item holds
  one source plus an AC meter and a temperature sensor for now". A sensor alone
  is allowed, so an item can be only a sensor. One sensor per item is the primary
  key and one item per sensor is `UNIQUE(source)`, as for the AC meter.
- **The extra groups are one list.** 4c wrote "the item's own source" as
  `source_group <> 'ac'`, `!= 'ac'` and `Group != sourceAC` in about
  fifteen places. With a second extra group each of those would have returned or
  overwritten the sensor's row. `extraSourceGroups` and `isExtraGroup` in
  `vessel_sources.go` now name the extra groups, and the frontend mirrors them
  as `EXTRA_GROUPS` and `isExtraGroup`. The rule for the next one: never test
  for a particular extra group when you mean "not an own source", ask the list.
  - The SQL builds `NOT IN (...)` from the list (`equipmentSourceExpr`,
    `equipmentSourceOf`), and `equipmentExtraSourceExprs` gives one column per
    extra group for the item and ref reads.
  - `tileSource`, `checkSources`, `sourcesMap` and `equipmentRef` read the list.
    The ref holds `Extras` by group in place of `ACSource`, and `heldGroups`
    lists the own source first and then each extra in list order.
  - The source-item list has one row per source, so a lookup by item id skips
    every extra row (`ownSourceItemsByID`). That covers the hot water solar
    wiring, the roles check and the vessel view. The heater's setup view reads
    the switch row by group, so a sensor on the heater item cannot stand in for
    the switch.
  - Dependants, the holders list, the gauge group's equipment kinds and "New on
    the boat" treat the sensor as they treat the AC meter.
- **Rules and takes need no new code.** Both already work per group: assigning a
  sensor claims the Vessel's rules on it, clearing it releases only the
  temperature group's rules, and a rule on an item with two or more sources must
  name its group. A take into an empty sensor slot is a move and into a filled
  one a swap. Moving or swapping a sensor leaves the owner's switch and its
  role alone.
- **The heater's admin gate.** The gate watches the item's own source, which the
  sensor is not, so a session that can write may add or clear a sensor on the
  heater item. SignalK is not asked.
- **Discovery.** "Temperature sensors" lists each GX node that reports a
  temperature, in degrees C from the kelvin the bus carries, as an engine's
  coolant is shown. A row offers Assign only, to items of kind heater or Other
  that hold no sensor yet. With no such item the row says to make the heater
  item first. There is no Create item, and the New on the boat list leaves the
  group out. Mapping a sensor gives no kind hint, since a sensor says nothing
  about what it is fitted to.
- **The editor.** The Sources list has an own row and a row for each extra group
  an item holds. Add a source offers only what the server would accept. The Save
  bar and the clear or change confirmation name the temperature sensor for that
  group, and the Watches list labels the sensor entry of an item that holds
  two sources. The read-only sensor line in the hot water setup form belongs to
  PR 5b, not to this PR.

## Built in PR 5b

The heater's sensor reaches its tile, a quiet sensor raises an alarm, and a
circuit can no longer be the heater. The sensor never decides anything: no
sensor means no tile line and no alarm, because not every tank has one.

- **The reading.** `loadHotWaterWiring` takes the heater item's `temperature`
  row, from the source-item list by the heater's id and the group, and reads its
  `.temperature` leaf each tick. `GET /api/hot-water` adds `water_temperature`
  (kelvin, null when the reading is absent, null or older than
  `stale_after_minutes`) and `has_temperature_sensor`. The tile shows it in the
  operator's distance units, °C or °F, a dash when a fitted sensor has no
  reading, and nothing when none is fitted.
- **The alarm.** `hot-water-temperature` is a controller problem appended in
  `syncAlarmsLocked` beside the write and left-on problems, so it is raised
  whatever `decideHotWater` returns, including when the relay is unreadable.
  It waits the usual 30 seconds. `decideHotWater`, Want and the writes don't see
  the sensor, so a quiet one changes nothing the heater does. Taking the sensor
  off the item clears the alarm. PR 7a moved this alarm to the general quiet-source
  rule and removed the controller's own: the sensor is one of the item's sources,
  so it is watched like any other.
- **The setup view.** `heater_temperature_source` is on the answer only. The
  setup request has no such field and decodes with `DisallowUnknownFields`, so
  the form shows the sensor as a read-only line and never sends it. The sensor
  is assigned in Discovery.
- **Circuits.** `sourceItem` carries `Kind`, read from the stored kind column of
  the item's profile. `validateVesselRoles` refuses a circuit-kind item for
  `hot_water_heater` on that field, which covers the setup save and the Roles
  save, and a role left as it is isn't judged again, so a saved circuit doesn't
  block a change of timings. The setup form leaves circuit items out of its list.
- **The runtime guard.** Changing a saved heater's kind to circuit is not
  refused. The wiring marks the heater `OnCircuit` and keeps its relay path, so
  the controller sees no change of switch and sends no let-go Off to a breaker
  the circuit shares. The rules set `NoWrite`, raise "Hot Water Heater On A
  Circuit" in place of the "switch unavailable" problem, and the tile shows
  Unavailable with that reason. Changing the kind back resumes control.
- **Dependants.** `?group=temperature` on the heater lists "Tank temperature on
  the Hot water tile", and a delete of the whole item lists it too.
- **Mate.** `hot_water_status` doesn't report the tank temperature. It answers
  why the heater is on or off, and the temperature plays no part in that. The
  quiet-sensor and circuit problems already reach it in its problems list.

## Built in PR 6a

PR 6 is split in two. 6a stores part of, lets the operator and Mate set it, and
shows it in the editor. 6b makes an alarm carry its item and the item above it,
so a "where" line can name both.

- **Part of means physically inside.** A starter battery is part of its engine
  because it sits in the engine's space. It says nothing about what powers what.
  There is no "fed by" link, so a heater on a shared circuit gets no say: the
  hot water heater role still needs the heater's own switch, and the refusal now
  reads "<name> has no switch of its own. A heater on a shared circuit can't be
  controlled: give it a switch of its own." Roles validation and the setup save
  use the same words, for a battery or an item that holds only a sensor.
- **An item may be part of the Vessel.** The operator chose this, against the
  planner's advice that the Vessel already holds everything no item owns. The
  Vessel itself is part of nothing, and the store refuses to give it a parent.
- **One column.** `equipment.part_of` is a nullable id with
  `REFERENCES equipment(id) ON DELETE SET NULL` and a check that the id is not
  its own and that the Vessel has none, with an index. Every item starts at
  null: nothing converts. Deleting the larger item unlinks its parts in the same
  transaction, with no code of its own, so a REST delete and a Mate changeset
  delete do the same. The delete confirmations name the parts, and Mate's
  delete effects count them.
- **The store refuses what a table can't.** `validatePartOfTx` runs on every
  create and update. It refuses a parent that is the item itself, one that
  doesn't exist, the Vessel as the child, and a parent whose chain of larger
  items reaches the item, which would make a loop. Each is a 400 on the
  `part_of` field over REST and a field error in a Mate changeset. A part of a
  part is allowed, and "one level up" applies to how alarms are shown in 6b only.
- **An update must carry the key.** As with `sources`, a PUT without `part_of`
  is a 400 that names it, because a client that doesn't know the field would
  otherwise unlink every part it saved. `null` and `""` mean none, and a POST
  may leave it out. A source swap or move keeps the taker's value, since the
  taker's whole record is what the save sends.
- **Mate can write it.** The equipment record type has a writable, nullable
  `part_of` that references equipment, and an update that leaves it out keeps it.
- **The editor.** A **Part of** choice follows Kind, leaves out the item and
  everything inside it, offers the Vessel and is hidden on the Vessel. The larger
  item shows a read-only **Parts** line, each name a link. The dependants list
  carries `parts`, filled only for the whole-item question, so a delete names
  them and a source change doesn't.
- **Not shown.** Part of is not in the index rows or in notification text.

## Built in PR 6b

An active alarm now carries its item and the item above it, and the alarm card
shows them as one "where" line. Nothing else shows it: not the item page, the
engine cluster chip, notification, email or push text, Mate's alarm context or
the index rows.

- **The engine sets the item.** `alarmStatus` gains `item_id`, and `evaluate`
  takes it from `alarmRule.heldBy()`: the rule's own item, or for a role rule the
  item the role names. `resolveAlarmRulePathsWith` records that item in an
  unserialised `resolvedItemID`, so the stored rule stays a role rule. A Vessel
  rule and a rule with no item give an empty id. Nothing guesses an item from a
  path prefix, so a Vessel rule on a path under an item's source stays without
  an item.
- **The names come at list time.** `activeAlarms` calls `withAlarmItems` after
  the reviews. It fills `item_name`, then `part_of` and `part_of_name` from the
  item's own parent, one level only and never the grandparent. The Vessel is a
  valid parent and reads under its own name. The refs come from the cached
  `equipmentRefs`, which now read `part_of`.
- **Failure shows nothing, loudly.** If the items can't be read, the alarm still
  lists with empty item fields and the failure is logged once. An alarm whose
  item is no longer in the store loses its `item_id` too, so the card never names
  an item that isn't there.
- **Which alarms carry an item.** Stored item and role rules, tank alarms, engine
  anomaly rules and the zone rules of an item's gauge (`zoneDerivedAlarmRules`
  sets their `ItemID`). A band on a tile with no item, a hot water problem, a
  bus notification and the collision, anchor and forecast alarms carry none.
  The hot water alarms got an item in PR 7a, with the quiet-source alarm; the
  vessel-wide alarms carry none, and PR 8d keeps it so (see PR 8d).
- **Cache.** Every equipment write already drops the cached refs, so a change to
  `part_of` alone and a delete that unlinks parts show on the next list. Tests
  hold that.
- **The card.** One `text-xs text-muted-foreground` line under the title, "Item
  · Larger item" with a middle dot, the item alone when it has no parent, and no
  line without an item. When the title already starts with the item's name
  (compared case-insensitively on the trimmed name), the line drops the item so
  it doesn't repeat the title: it gives the larger item alone, or nothing.

## Built in PR 7a

A source on any item that stops sending raises an alarm on that item. The
operator asked why the heater's sensor was watched differently from a tank
sender, and from this PR it isn't: every held source is judged the same way.
Only where the alarm shows changes. When a device counts as silent is still the
device-level check (`silentSources`): its key-off window, shore power, ignored
devices and plugins are untouched.

- **The verdict.** `judgeQuietItems` is pure. It takes the equipment refs, the
  silent devices the check reports, and the devices that published under each
  item source, and gives one verdict per item and held source group. A source is
  quiet when any of its devices is silent, and partial when others under it still
  send. "Still sends" means the device sent within its own quiet threshold, so a
  device that is only unwatched, ignored or excused doesn't make a dead source
  look partly alive. A source nobody has published gives no value, the Vessel and an item with
  no source are never judged, and a stream older than 10 seconds gives no values,
  as the silent-source check itself does.
- **The devices.** `itemSourceDevices` walks the snapshot under the item's source
  path and returns the distinct leaf `$source` ids. It leaves out server plugins
  (a bare id with no bus type) and Helmcentral's own labels (ADR 0292). A device
  under two items raises both.
- **The rule.** `quietItemDerivedAlarmRules` makes one rule per item and held
  group, id `quiet:<item>:<group>`, with `ItemID` set, on the derived path
  `helmcentral.anomaly.items.<item>.<group>.quiet`, above 0.5, 60 second dwell,
  warn. It is memoised on the refs, as the tank rules are on the items, and
  `derivedAlarmRules` appends it. Clearing a source drops its rule, and the
  engine drops a live alarm whose rule has gone, as it does for a tank.
- **A failed read holds the rules.** When the equipment can't be read,
  `quietItemDerivedAlarmRules` and `tankDerivedAlarmRules` return the last good
  rules, and none if there never were any. Returning none made the engine drop
  every live status without a cleared event and raise it again, unacknowledged,
  once the read recovered.
- **The words.** "<Item> Silent" for the item's own source, "<Item> <Noun>
  Silent" for an extra one ("Hot water heater Temperature Sensor Silent",
  "Generator AC Meter Silent"). The detector writes the card body as the
  path's evidence: "<Item> has stopped sending.", "<Item>'s temperature sensor
  has stopped sending." or, when other readings still arrive, "Some of <Item>'s
  readings have stopped." The engine takes it as the message at raise, and on every live tick it
  follows the evidence, emitting a changed event when a source goes from partly
  to wholly silent, as hot water does for "same alarm, new words". The card shows
  it in place of "Now 1. Clears below 0.5", as it does for a tank.
- **Ignore stays.** The detector writes the silent devices' sensor entries on
  the item's path, the alarm carries them as `sensors` and `live_sensors`, and
  the card offers Ignore for each, as the shared card did. An item whose source
  has no recognised group has no rule and no value.
- **The shared card.** `computeAnomalyReading` reads the refs once. It writes
  the quiet values, then builds "Instruments Silent" from the silent devices
  minus every device under any item source, whatever that item's verdict. A
  device that publishes both item and Vessel paths is reported on the item
  alone, and the count equals the card's entries. If the refs can't be read, the
  detector logs once, judges no item, and leaves every device on the shared card,
  so nothing goes unreported.
- **Built in, hidden, read-only.** A `quiet:` rule is a built-in check, so it has
  no chart and no review. The drawer's rules list and Mate's `list_alarm_rules`
  leave it out. REST and Mate refuse an edit with "comes from the item's
  sources". It still raises and shows as an active alarm, and `get_alarm_context`
  still finds it, with a built-in check note instead of the internal rule, and
  its investigate target is the item's source path.
- **Hot water.** The `hot-water-temperature` problem is gone. The temperature
  reading stays for the tile, a dash when the sensor has nothing to say. The
  wiring gains `HeaterID`, and every hot water alarm carries it as its item, a
  charger or solar problem included. With no heater set up there is no item.
- **A sensor that sends nothing.** A sensor that is connected but sends null, or
  one that never published, raises nothing: the check judges devices, so every
  sensor is handled the same way, a tank sender included. A "staged null" alarm
  is out of scope for PR 7.
- **Not built.** Folding a gateway's items
  into one card, which waits to see whether the cards prove noisy.

## Built in PR 7b

A part whose profile says it runs with its item is judged by that item's
running state instead of the 60-second key-off window.

- **The flag.** `runs_with_item` is an optional boolean on every profile kind
  (`engineProfile.RunsWithItem`, a pointer so an absent key and an explicit
  false stay apart). `profileRunsWithItem` is true only when the field is true.
  There is no default per kind in code: `generic.alternator` is seeded with
  `true`, every other generic with no key. At start-up `seedGenericProfiles`
  adds `runs_with_item: true` to an existing generic row whose seed carries it
  and whose stored body lacks the key, logs each addition, and never touches a
  key that is present, so an explicit false stays. It runs once: a row in
  `equipment_profile_updates` records it, so a key the operator deletes later
  stays deleted and reads false, and a run that changes nothing leaves
  `updated_at` alone.
- **The running reading.** `itemRunning` reads the parent's own source group.
  An engine uses `engineStates`: running is running, off is off whether
  witnessed or not, lost or no entry is unknown. A generator is running when
  its `<source>.state` reads running, warm up, warm uo or cool down, or its AC
  meter shows real power above 0, as `generator-tile.tsx` decides. Stopped with
  no power is off. An absent state leaf, a state or meter whose device is in
  `quietSources` or older than 120 s, or any other value is unknown unless
  power says running. Stopped is off only with a fresh AC meter reading of no
  power: a generator started at its panel leaves the controller's state at
  stopped. With the stream older than 10 s nothing is claimed, as for engines.
  Any other group, no source and the Vessel are unknown.
- **The judgement.** For an item whose profile runs with its item and whose
  direct `part_of` parent's running is known, `judgeQuietItems` ignores the
  silent set. Parent off gives 0. Parent running gives 1 when any non-ignored
  device under the source has been silent over a fixed 120 s
  (`silentSourceQuietFor`), with no cadence scaling because the part's history
  is full of its parent's off periods. Plugins and devices not yet watched
  (`silentSourceMinUpdates`, `silentSourceWatchAfter`) are skipped. Silence
  counts from the later of the last reading and the parent's running-since time,
  which the detector's `runningSinceTracker` sets when the parent turns running
  and clears when it is off or unknown; after a restart it is the first tick
  seen running. The alarm therefore comes about three minutes after the last
  reading or the start: 120 s plus the rule's 60 s dwell. The body is "<Item>
  has stopped sending while <Parent> is running." and the partial form follows
  7a's. Only the direct parent counts. Unknown, no parent or a missing or
  unloadable profile leaves the 7a rule, window included. Devices under such a
  part still leave the shared card.
- **The brief overlap.** An alternator that stops 5 s before its engine reads
  silent over 120 s for about 5 s while the engine still reads running, so the
  verdict is 1 briefly. The quiet rule's 60 s dwell never raises it.
- **Rules on the part's readings.** `engineAwareAlarmReader` reads a path under
  a runs-with part's source as `EngineOff` while the parent is off, so threshold
  and stale rules do not fire. Gauge values follow in PR 8a. A running or unknown
  parent changes nothing. If
  the equipment can't be read, the failure is logged once and rules read as
  before.
- **Not built.** A per-kind running reading beyond engine and generator. A
  watermaker needs its own Other profile with `runs_with_item: true`; the
  generator is the only other parent whose running can be read.

## Built in PR 8a

A gauge bound to a part's stale reading shows a dash instead of STALE while the
item the part runs with is off, as a gauge on an off engine's own readings
already did.

- **The rule.** `buildGaugeValuesPayload` gives no value and age -1 to a path
  when its source (`sourceOfPath`) is in `partsOffFor`, the same set
  `engineAwareAlarmReader` uses for alarm rules, and the reading is stale. The
  parent-is-off judgement stays in `runsWithPartsOff`; the payload only asks it.
  It asks once per build, on the first path under a source, and passes in the
  engine states the build already holds.
- **Only a stale reading.** Stale means older than 120 seconds
  (`derivedInputMaxAge`), the frontend's `STALE_AFTER_SECONDS`, and the two
  agree. A part still reporting while its item is off, such as a sensor cooling
  after shutdown or a regulator that stays powered, keeps its value and age. A
  reading with no age is not stale, as the gauge reads it. The change takes away
  a STALE badge and nothing else.
- **What it covers.** Every source the part holds, so an alternator's
  temperature sensor follows it. A path under no item, a Vessel path and a part
  whose profile lacks `runs_with_item` are untouched. A running or unknown
  parent changes nothing.
- **Who reads it.** Anything bound through the gauge-values event: gauges,
  gauge groups, lamps and the Engine Cluster and equipment tiles. The
  Alternator tile reads the electrical stream instead and is unchanged.
- **A failed read.** If the equipment can't be read, the failure is logged once
  for alarm rules and gauge values together, and gauge values are what they
  were. Nothing is blanked on a guess.
- **Not built.** An OFF pill on the tile.

## Built in PR 8b

A gauge slot or a lamp bound to an item can name which of the item's sources it
reads. A generator slot can read its AC meter's `phase.A.realPower` instead of
its own source.

- **The field.** `dashboardGaugeConfig` and `dashboardLamp` gain an optional
  `sourceGroup`, in Go and in the TypeScript types. It is not called `group`,
  because `LampConfig.group` is already the lamp's heading. Absent means the
  item's own source, so every saved tile loads unchanged: no conversion, no
  Breaking entry.
- **One lookup.** `equipmentRef.sourceFor(group)` is the tile resolvers' lookup.
  An empty group gives the own source, any other gives the source the item holds
  in that group, and a group the item doesn't hold gives "". `resolveSlot`,
  `resolveLamp` and the zone walker ask it. An empty result means no path, no
  subscription and no alarm, and never the own source, per the fallback policy.
  The frontend mirrors it as `sourceFor` in `equipment-sources.ts`.
- **The rename.** `tileSource` is now `ownSource`, on both sides, for the readers
  that have no group to ask for: category, battery figures, take detection and
  the editor. Its meaning is unchanged.
- **Validation.** `validateSlotConfig` and `validateLampStripConfig` refuse a
  `sourceGroup` that is not one of the eleven source shapes, with a 400 from the
  page save. A group that is valid but not held by the item saves, and the tile
  reads nothing until the item holds it. A gauge or lamp that reads a path takes
  no `sourceGroup`.
- **Profile gauges stay on the own source.** A profile gauge is keyed to the
  suffix under the own source, so a slot on another group never takes it: not
  its zones, quantity, unit or scale, on the server (`resolveSlot`,
  `collectSlot`) or in the editor (`resolveSlot`, `planTileZones`, which leaves
  such a slot's zones as `stays`). Its zones are its own, and its alarm is a
  plain-gauge rule under the tile's id, as for any plain gauge, with `ItemID` and
  `SourceGroup` set and the path of the resolved source.
- **Dependants.** A derived zone rule is on the group it carries, or on the
  item's own group when it carries none. `GET .../dependants?group=ac` lists the
  AC slot's zone rule and `?group=generator` does not. This replaces the earlier
  rule that every derived rule belongs to the own source, and applies to profile
  rules too: they carry no group, so they stay with the own source.
- **Subscription.** `gaugeBoundPaths` already walks `resolveSlot` and
  `resolveLamp`, so the AC path joins the stream with no further change.
- **The picker.** `otherSources(item)` lists the sources an item holds beside its
  own, labelled with the capitalised `SOURCE_KIND_NOUNS` noun ("AC meter"), the
  one the editor's Sources list and the quiet-source alarm titles use. The
  Reading list in `GaugeFields` and in the lamp strip dialog adds one `optgroup`
  per such source, filled from what the boat reports under it. An option's value
  is the bare suffix for the own source and `<group>|<suffix>` for another
  (`readingKey`); a suffix never holds a bar. Choosing one saves `sourceGroup`,
  and choosing an own-source reading removes it. A lamp whose item changes
  while it reads another source resets to the new item's default reading.
- **The own group is no group.** A `sourceGroup` that names the item's own group
  reads as none. `equipmentRef.otherGroup` (backend) and `isOtherSource`
  (frontend) are the one comparison, used by the resolvers, the zone walker, the
  dependants tile list and the editor, so the profile gauge and its alarms stay.
- **Tiles in the dependants list.** `?group=ac` lists every tile whose slots or
  lamps (cluster rows, arcs and footer, gauge group slots, lamp strips and the
  ribbon) read that group of the item, found by `tileReadGroups`. The own-group
  question skips a tile whose readings of the item are all on another source,
  and the whole-item question lists every tile.
- **Moving a reading.** Choosing a reading on another source, or moving off one,
  clears the slot's zones, scale, decimals, quantity and unit (back to raw), so
  thresholds in the old unit never follow it. Changing a gauge group's item
  clears the reading of each slot that was on another source, as the lamp strip
  does.
- **Footer slots on another item.** The Reading list offers the sources of the
  slot's own item, not the tile's. It still offers the tile item's profile
  readings to such a slot, as it did before.
- **Not built.** One source per group per item and the generator's start relay
  (built in 8d). Plain gauge zones are matched to their item in 8c.

## Built in PR 8c

A plain gauge's zone alarm now names the item that holds its path. The gauge
keeps storing a raw SignalK path, as decision 4 says; the item is worked out
when the rules are derived, so nothing stored changes and nothing migrates.

- **One index over every held source.** `equipmentIndex.holders` maps each
  source any item holds, extra sources included, to the item and the group it
  holds it in. `bySource` stays as it was, since the tile converters want own
  sources only. `holderOfPath` takes the longest held source that the path is,
  or sits under, matched on whole segments, so a switch's `dimmingLevel` and a
  path that is exactly a source both find their item.
- **The walker stamps the rule.** When a gauge names no item, `zoneDerivedAlarmRules`
  asks `holderOfPath` and sets `ItemID` on the rule, and `SourceGroup` only for an extra source: the
  own source is spelled "" as it is for profile and slot rules. A tile that names
  an item that has since been deleted keeps no item. The rule
  id (`zone:<widget>:<i>:<n>`) and the path are unchanged. This covers a
  standalone gauge, a gauge in a plain gauge group, and a cluster slot that
  names no item. The alarm card names the item through the 6b where line.
- **Dependants match by item.** The prefix match in `collectDependantRules` is
  gone. A zone rule is listed when it carries the item and the group asked for,
  with an empty group meaning the item's own, so `?group=` filters plain gauges
  as it does slot gauges.
- **A swap moves the alarm.** Because the item is looked up each time, a gauge on
  a source follows the source to its new holder after a swap or a take. The rule
  id stays, so an alarm already raised carries on under the same id.
- **Unreadable equipment.** If the equipment items can't be read, the index is
  empty and the rules derive with no item. `currentEquipmentIndex` logs the
  failure once, so nothing is hidden and the alarms still work.
- **Lamps.** A lamp has no zones, so there is nothing to derive for it.

## Built in PR 8d

An item now holds one source per group, with no other limit, so a MultiPlus is
one item that holds its charger and its inverter. The generator can hold the
relay the GX starts it with, which Helmcentral never writes.

- **The rule.** `checkSources` refuses a second source in a group, naming the
  group and the source already held ("an item holds one charger source, and it
  already holds ..."). The primary key `(item_id, source_group)` still backs it.
  The old limit of one own source, one AC meter and one temperature sensor is
  gone, and so is its message.
- **The own source follows the item's kind.** `ownGroupOf(sources, kind)` takes
  the held source of the group the kind stands for (`kindOwnGroups`: inverter for
  a MultiPlus, generator for a generator, tank for a tank), and falls back to the
  first group in `sourceGroupOrder` outside the extra groups when the item holds
  none of its kind's group or its kind (Other, Heater, Circuit) stands for none.
  This is the operator's decision, replacing "charger before inverter". The
  frontend `ownSource` mirrors it, and `equipmentSourceOf` (the SQL) orders by
  the kind's group, then the same rank, so tiles, profile gauges, the zone paths
  and the category agree and nothing depends on row order. `equipmentRef`
  carries the profile kind for it. `equipmentRef.Extras` holds every
  other source, so it is no longer only the AC meter and the sensor.
- **Readers ask for their group.** Roles look up `holdings.in(id, spec.group)`,
  in the role check, the vessel view and the alarm rule paths. Bank figures
  need a battery source, tank levels a tank source, the hour meter and the
  category come from the engine or generator source
  (`equipmentHourMeterSourceOf`), and the heater check keys on the switch group
  through `heaterSwitchChanges`. The dependants list treats the own group as the
  whole-item question and any other group as a question of its own.
  `resolveTank` asks for the tank group. Discovery shows bank or tank figures on a
  row only for a battery or a tank.
- **A move clears one group's figures.** A giver that loses its battery loses
  the bank figures only, and one that loses its tank loses the tank levels only.
- **A bad source is not dropped.** `sourcesFromList` names a second source that
  fails to parse in the log; only one fits the key the refusal reads.
- **A take moves one group.** `takeEquipmentSourceTx` already worked by the
  taken source's group. The giver keeps its other sources and the rules on them.
  The Save bar words a charger, an inverter or a switch by its noun, because the
  giver still holds something.
- **The generator's relay.** The GX drives the relay from `manualStart`. Helmcentral
  writes `manualStart` and `manualStartTimer` from the Generator tile and never
  the relay. The one writer of any switch is the hot water controller, and
  `refuseGeneratorSwitchWrite` refuses a write to a switch a generator item
  holds (a generator source, or a generator profile: one predicate,
  `isGeneratorItem`, for the role check, the wiring, the guard and the form). The
  heater role refuses such an item, `heaterSwitchItem` never returns it, and the
  heater's form leaves it out. A read failure never stops the heater being
  switched off: the guard is skipped for an OFF write when the equipment cannot
  be read (logged once), and an ON write is refused. A start at the panel or the generator's button is seen through the AC
  meter, as 7b reads it, so the running reading is unchanged.
- **Where the operator assigns it.** Discovery never lists switches, so there is
  no row to assign, and the Discovery page has no switch wording. A generator
  item's **Add a source** offers **Switch**, from the switches the boat reports.
  `candidateItems` still offers a generator item for a switch, Assign only.
  The relay never takes the Source row of a generator item: with the generator
  cleared it keeps its own row.
- **Candidates.** An item that holds a source is offered another group only by
  its kind: an inverter or charger item takes the other of the two, a generator
  takes a switch. An item of kind Other that holds a source is offered no more.
- **Vessel-wide alarms carry no item.** Anchor, collision and forecast alarms stay
  without one. This corrects PR 6b's "the rest follow in PR 8".
- **Mate.** The equipment snapshot already shows `sources` as a map, so a
  MultiPlus reads with both. Mate still can't set them, and nothing else changed.
- **No migration.** A boat that made a charger item and an inverter item keeps
  both. Adding the charger to the inverter item moves it, and the empty item can
  go.
- **Not built.** Gauge slots and tiles for a second own group read it by
  `sourceGroup`, as for an AC meter. Tile conversion (`bySource`) still knows only
  each item's own source.
