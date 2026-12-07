# ADR 0307: The Hot Water Heater Runs On Shore Power And Spare Charge

## Status

Accepted (2026-12-01). The tile (1 h, 2 h, Off and Auto), the Roles fields, the
Settings section and the help page are built on this. Mate's read-only tool
comes after them. Amended by
[ADR 0309](0309-hot-water-is-set-up-in-one-place.md): the relay and the solar
chargers are chosen on the hot water setup, beside the timings, not under
Roles, and `GET`/`PUT /api/hot-water/settings` became
`GET`/`PUT /api/hot-water/setup`. They are still stored in the roles block.
Amended by [ADR 0311](0311-the-hot-water-heater-is-a-switch-item.md): switches
are now items. The heater role holds the id of a switch item, and the relay path
this ADR describes is no longer stored.
Amended by [ADR 0314](0314-an-equipment-item-is-a-physical-thing-with-several-sources.md): the solar chargers to watch are solar charger items, not GX ids.

## Context

The hot water heater draws about 1,200 W and has its own thermostat. It sits on
the inverter's AC output and is switched by a relay on the Victron GX. At the
dock the Quattro's AC input isn't used: shore power reaches the batteries
through a Skylla-i charger, so "shore" is a charger stage, not an AC input.
Away from the dock the heater is only worth running when the batteries have
charge to spare, which is when the battery management is holding a solar
charger back or an alternator has reached absorption or float.

Nothing on the boat switched it on that basis. The operator did it by hand, and
forgot.

Three facts about the data shape the rules:

- The relay is `electrical.switches.<name>.state`, and the same relay shows up
  under a second path. SignalK's stream carries no metadata, so whether the
  relay accepts a command (`supportsPut`) has to be asked of the REST API.
- The solar chargers' NMEA 2000 stages (`electrical.converter.<n>.0.operatingState`)
  can't be trusted: on the live boat they stopped updating for four hours and
  kept saying "float", while the GX's own values refreshed every few seconds.
  The GX publishes `electrical.solar.<id>.operationMode`, and "voltage/current
  limited" is the battery management throttling the charger because the bank
  wants no more.
- The GX publishes an alternator's stage as null while its engine is off.

## Decision

**The controller acts only once the operator chooses the relay.** Roles holds
two new answers: the heater relay, as a switch's full state path, and a list of
solar chargers to watch, each a GX solar charger id such as 288 (or its
`operationMode` path), at most 12. They are not equipment items, because a
switch and a GX solar charger are not items here. Neither has a default. The alternators
come from the existing alternator roles, and the house bank and shore charger
from theirs. Choosing a relay that doesn't accept commands is refused at save.

**The rules run in one pure function** (`decideHotWater`), with the clock, the
boat's zone and every reading passed in. The controller around it reads, writes
and raises alarms on the alarm tick.

- **Shore power:** The shore charger in bulk, absorption, float or storage means
  shore, and shore turns the heater on. It counts as gone only after 60 seconds
  out of those stages.
- **Off shore, charging:** Any chosen solar charger in "voltage/current limited",
  or an alternator in absorption or float, for 5 minutes turns it on. "MPPT
  tracker active", "off" and anything else are not spare charge. None for 10 minutes turns it off. A flicker restarts
  whichever timer is running. After any automatic off the heater rests for 15
  minutes, except that shore power arriving turns it on at once. The timers are not stored, so a restart starts them again. On the
  first tick after a start, and the first off shore after shore power, the
  charging rule takes what it sees at once, so a handover doesn't cost five
  minutes and a cycle.
- **Morning run:** At 07:00 boat time the heater runs for an hour if the house
  bank is above the floor, once per boat date. A restart, or a clock that jumps
  past 07:00, catches up only inside the run's own window: a restart at 07:20
  runs until 08:00, and one at 08:00 or later runs nothing that day and doesn't
  count as a skip at the floor. The end time is stored when the run starts. The end of
  the run doesn't switch the heater off if the charging rule wants it on.
- **Floor:** At or below 50% the heater is cut, manual runs and the morning run
  included, but only off shore. The reading must be above the floor to run, so
  exactly 50% cuts. A morning run cut by the floor ends for the day.
- **Manual:** On runs for an hour and ignores the rest period, though the floor
  still applies off shore. Off holds until the schedule next goes from not
  wanting the heater to wanting it. Pressed on shore, it holds until Auto or
  until shore power goes. Shore power arriving ends an Off pressed off shore.
- **Outside switch:** A relay change with no write of ours pending is someone's
  hand. On becomes a manual On and off a manual Off, logged as "switched
  outside Helmcentral".

**A write counts when the relay says so.** The controller writes with the
login the generator uses, then waits up to 30 seconds for the relay's own state
to follow. Until then the write is pending, and a relay change meanwhile is
ours. A chosen relay that
doesn't accept commands, or whose check SignalK hasn't answered (for example
just after a restart with SignalK down), raises "Hot Water Switch Unavailable"
and writes nothing, but the rules keep running so the fail-safe still fires. An
unanswered check is treated as unknown and asked again, never as a no. A relay that doesn't follow raises an alarm and backs off from 30 seconds
to ten minutes. A 401 or 403 raises its own alarm.

**Freshness comes from the reading's own timestamp**, not from when Helmcentral
received it, because a restarted gateway replays old values. A reading older than
10 minutes (a setting) counts as missing. Only a reading the current rule needs
holds the heater off: on shore, the shore charger alone; off shore, every chosen
solar charger, the alternators that report a stage, and the house bank. Others raise
an alarm and nothing more. A null alternator stage and a missing alternator path
both mean "not charging" and raise nothing.

**Alarms** are Helmcentral's own, like the collision profile alarm: a missing
reading (named by the device's name), a shore charger or house bank that can't
be read, a write that failed or went unanswered, and a fail-safe when the relay
is on with the house bank at or below the floor off shore. A reading problem
raises after 30 seconds, and the write problems at once.

**State lives in `helmcentral.sqlite`:** one `hot_water_state` row (mode, override
end, what a manual Off waits for, the last automatic off, the morning date and
end, the last write and its backoff), one `hot_water_settings` row of JSON, and
`hot_water_events`, the log, trimmed to the newest 500 lines. All are empty on a
new install.

**Routes:** `GET /api/hot-water` (state, reason, mode, override end, problems and
recent events), `PUT /api/hot-water/mode` (`on`, `off`, `auto`), and
`GET`/`PUT /api/hot-water/settings`. Reads are read tier. Changing the mode is write tier, so anyone who can
use the tile can switch the heater; changing the settings, the battery floor
among them, is admin tier.

## Alternatives considered

- **Switch on the shore charger alone.** It leaves the boat's own charging
  unused and misses a morning run after a night on the batteries.
- **Read the NMEA 2000 stages.** They went stale while still saying "float", and
  some devices report "bulk" with the engines off. The GX's solar readings stay
  current, and the operator chooses which chargers to watch.
- **Fall back to the last good stage when a reading goes stale.** It would run
  a 1,200 W load on a reading nobody has seen for an hour. The heater holds off
  and says which reading is missing.
- **Store the five- and ten-minute timers.** After a restart the worst case is a
  few minutes of delay, and the first-tick rule covers the common one.

## Consequences

- A boat with no relay chosen sees nothing change. The tile says "Not set up".
- A marginal solar day can cycle the heater about every half hour, bounded by the
  rest period. The log shows it, and the times are settings.
- A press of On on the tile carries its own length, 1 h or 2 h, which the
  server accepts from one minute to eight hours. A press with no length, and a
  relay switched on outside Helmcentral, run for the manual-On setting.
- A relay switched by hand is believed. The heater doesn't undo it, and the next
  morning's run or Auto takes it back.
- Before Helmcentral has seen a position fix, the boat's clock is UTC, and so is
  the morning run's 07:00.
