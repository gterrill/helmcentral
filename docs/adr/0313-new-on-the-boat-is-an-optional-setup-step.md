# ADR 0313: "New On The Boat" Is An Optional Setup Step

## Status

Accepted (2026-12-02). Amends [ADR 0190](0190-first-run-setup-status.md) in two
places: §2 (the ignore list is a stored dismissal, one per source) and §5 (the
dashboard line shows an optional step once setup is complete, and the people who
see it are not all people who can answer it). Builds on
[ADR 0196](0196-equipment-sources-must-carry-their-signature.md) (the source
registry), [ADR 0311](0311-the-hot-water-heater-is-a-switch-item.md) (a switch
is an item) and [ADR 0309](0309-hot-water-is-set-up-in-one-place.md) (the
heater's setup dialog).

## Context

Setup never finishes. The boat gets a new relay, a second battery monitor or a
tank sender a season after the first run, and nothing says so: the source reports
in SignalK, no item owns it, and no tile shows it. ADR 0190 rejected a wizard for
the same reason, because gear arrives later and a wizard is only entered once.
The heater made it concrete. Once the heater is a switch item (ADR 0311), the
first sign that a new relay exists is the operator remembering to look for it
under Settings.

The boat does know when something new has turned up. The source registry already
records, per path, when the boat first and last reported it (ADR 0196). A step
can read that record and ask.

## Decision

**An optional step, `new_gear`, titled "New on the boat".** It sits after the
passage limits in `GET /api/setup/status`. It lists each source that

- has **settled**: it was last seen at least 10 minutes after it was first seen,
  and last seen within the registry's 90-day listing lookback;
- is **reporting now**: its last sighting is within 15 minutes of the newest
  sighting of anything that is not a switch. The 15 minutes allow for the
  registry saving a path only every 5 minutes. The yardstick is the registry's
  own newest sighting, not the wall clock, so a source that went quiet while
  others report drops off the list, but when SignalK disconnects the newest
  sighting stops moving and the list stays as it was. The step's text says
  "reporting now" only while SignalK is connected, and "when SignalK last sent
  data" otherwise. Switches are left out of the yardstick because a present
  switch is counted at every scan and would keep moving through an outage;
- carries its kind's signature (an engine has RPM, a switch has a state), so a
  numbered instance with one stray reading is never offered;
- no item owns, and no item overlaps (a switch that is a dotted prefix of an
  item's switch could be read as the item's, and the item could not be saved);
- is not a charger's own input battery (the rule Discovery uses); and
- is not on the ignore list.

The step is `todo` while the list is not empty and `done` when it is. It never
holds `complete` open. The status gives each listed source its path and kind, the
ignored paths, and whether the heater is already set up.

**Settling is measured on the whole span.** The window is last minus first, so a
source that flaps keeps the time it has already shown and is listed once the
span passes 10 minutes. A source that reports for 30 seconds and stops has a span
of 30 seconds and is never listed. A renumbered instance is a new path with a new
first, so it is listed 10 minutes after it starts. A source an item used to own
is listed at once after the item is deleted or swapped away, because its first is
old: the operator has just said it is unowned.

**The registry tracks a switch's state leaf, and only that.** ADR 0311 kept
switches out of the registry so that Discovery would not grow a row for each of
them. The registry now notes a path that is exactly `electrical.switches.<id>.state`
(`trackedSourceOfPath`), in the same table and with the same first and last
columns. Discovery still skips the switch group and the InfluxDB seed still uses
`recordedSourceOfPath`, so neither changes. A switch with only a `.name` or a
`.meta` leaf is never recorded, so it is never offered. `sourceRecord` exposes
`First` beside `Last`. Nothing else is stored apart from the ignore list.

**Every group but switches is dated by the reading's own timestamp.** The
registry already ignores a reading older than ten minutes
(`sourceRegistryFreshness`), so a value the gateway replays after a restart does
not count as a sighting.

**A switch counts as seen while it is present.** A relay publishes only when it
changes, so its own timestamp can be hours old on a relay that is working. On
each registry scan (once a minute), a switch whose
`electrical.switches.<id>.state` is in the live tree counts as seen at that scan,
whatever the reading's timestamp. Its `last` advances on every scan that finds
it, and its `first` is the first scan that did. The step lists it once last
minus first reaches 10 minutes, as for any other source. A switch that leaves the
tree stops advancing `last`. A present switch does not count as proof that the
feed is live, so it adds nothing to the time the registry credits as watched.

**The seed starts a source with first equal to last.** The one-time InfluxDB
seed sets both to the time the path was last logged. A seeded source that is not
reporting has a span of zero and is not offered. One that reports again gets a
last of now and keeps its old first, so it is offered on its first live reading.
That is the right answer for a source the boat reported before and nobody owns.

**The ignore list is its own.** `ignored_new_gear` is a third table on the
generic ignore store, keyed by source path. The sensor list silences the frozen
and silent-source checks (ADR 0190 §2 said nothing is stored, and this keeps to
that for everything but the dismissal itself). Reusing it would turn those checks
off for any source the operator waved away here. Ignores are kept by path, so a
renumbered source is asked about again. `POST /api/setup/new-gear/ignored` and
`DELETE /api/setup/new-gear/ignored/:path` are admin-only and idempotent; a
restore lists the source again at once.

**What the operator answers.**

- A **switch** asks "What does this switch power?" with three answers. **Hot water
  heater** calls the existing `PUT /api/hot-water/setup` with the switch as
  `hot_water_heater_source`, so the admin check, the "accepts commands" check and
  the item's creation are the ones the setup dialog already runs, then opens that
  dialog. It is not offered once the heater has its item. **Something else** asks
  for a name and makes an electrical item that owns the switch, through the
  ordinary equipment create. **Ignore** adds the path to the list.
- A source of **any other kind** offers **Ignore** and **Add an item**, which goes
  to Discovery's list for that kind. There is no naming flow for these here.

**Where it shows.** The dashboard line already hid once `complete` was true. It
now also shows "New on the boat: 2 sources · Review" when an optional step sets
`announce`, and only this step does. The passage limits stay out of the line,
because a boat with no limits entered would be nagged for good. A required step
that is open still comes first. **Review** opens the answers in a dialog. The
Settings checklist lists the step like any other optional step, with the same
button, and keeps a **Review ignored** button when everything left is ignored.

**Who sees it, and who answers.** The line shows for sessions that can write, as
before, and the answers need an admin. A session that can write but is not an
admin sees the list and the controls disabled, with "Only an admin can answer
these.", as the heater's setup dialog does.

## When it can't answer

- **The record can't be read.** If the registry failed to load (`rec.Err`), the
  step is `blocked` and says why, never an empty list. The line does not announce
  a blocked step; the Settings checklist shows it and its reason.
- **SignalK is down.** The list stays, since the record is Helmcentral's own. The
  answers are disabled with "Waiting for SignalK to reconnect.", because making
  the heater's item asks SignalK whether the switch takes commands.
- **The server refuses an answer.** The refusal shows on the row, and nothing
  changes. A heater answer that fails never opens the setup dialog.

## What it does not know

- **A relay SignalK still remembers.** SignalK keeps a removed relay in its tree
  until it restarts, so Helmcentral keeps counting it as present and offers it.
  Ignore handles that. The same goes for a switch the gateway replays after a
  restart: presence is the rule for switches, so a replayed switch counts as seen.
- **What a switch powers.** Helmcentral reads a state, not a load. The operator
  says what it is.

## Alternatives rejected

- **Dating a switch by its own timestamp.** A relay nobody has operated for hours
  is never recorded, so the step would offer it only after it changed state twice,
  10 minutes apart. The operator chose presence instead.

- **Reusing the sensor ignore list.** It would silence the frozen-sensor and
  silent-source checks for anything ignored here.
- **A flood rule for switches.** A CZone bus carried dozens of switches, which
  made one necessary. ADR 0312 removed CZone, so switches are listed one by one.
- **Keeping the switch out of the registry and reading first seen from SignalK's
  own history.** It does not give a first-seen time that survives a restart, and
  it makes a second place that knows when a source began.
- **Announcing every optional step on the dashboard line.** The passage limits
  would raise the line on every boat that has not entered them.
- **A wizard.** ADR 0190's reasons stand: gear arrives later, and a line that
  appears when something is new is not re-entered.

## Consequences

- `sourceRecord.First` and `trackedSourceOfPath` are new. A test pins that the
  seed and Discovery still leave switches out.
- The registry holds a row per switch state path in `signalk_source_seen`, up to
  the same distinct-path cap as everything else it records.
- A step can now carry data (`new_gear`) and an `announce` flag. Nothing else
  reads either.
- A third ignore list means the ignore store's schema creates one more table. It
  is empty until the operator ignores something.
