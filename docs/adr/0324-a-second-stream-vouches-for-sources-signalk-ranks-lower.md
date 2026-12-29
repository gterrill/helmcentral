# ADR 0324: A Second Stream Vouches For Sources SignalK Ranks Lower

## Status

Accepted (2026-12-29). Amends [ADR 0147](0147-silent-source-ignores-key-off-and-plugins.md):
a source is reported silent only when a second stream has not heard it either.
The stream follows the pattern of
[ADR 0295](0295-passages-record-snap-and-pounding-from-a-10-hz-motion-stream.md).

## Context

SignalK can hold several sources for one path and rank them. Its default
stream then delivers the winning source's value and drops the rest. The boat
relies on that ranking: before it, two GPS receivers mixed on one position path
read as motoring at the berth.

The silent-source check hears only that stream. Four Victron solar chargers on
the boat publish the same battery paths about every 1.5 seconds, and SignalK
delivers one of them. The other three reached Helmcentral only through an
occasional charger-state message. When those messages stopped, the check
reported three working chargers as silent. It did so five times between 25 and
29 December 2026, mostly around dawn.

Asked for every source, SignalK delivered all four chargers.

## Decision

### 1. A second stream, for evidence only

A second websocket subscribes to every path of the boat's own vessel with
`sourcePolicy=all`, policy `fixed` and a 15 second period. It feeds one field,
`Heard`, on the entry the main stream already keeps for each source: the newest
timestamp the source declared. It writes nothing else. Readings, source
history, engine state and the main stream's own freshness still come from the
main stream alone, so SignalK's ranking keeps deciding every value on screen.

Measured against the boat, the stream settles at 27 messages a second, after
one burst of about 900 when it connects. At the main stream's one second period
the same subscription costs 162.

### 2. Evidence can clear a source, never accuse one

A source is silent when both its last delivered update and `Heard` are older
than its quiet threshold. Evidence creates no entry, so a source the main
stream has never delivered stays unwatched.

The threshold still comes from the main stream's history alone. It is ten times
a source's average gap, and a newer end time without a matching count would
stretch that gap until a dead device stayed hidden for days.

The key-off and shore-power windows of ADR 0147 compare the later of the two
times. A charger SignalK ranks lower, which loses its power with the shore, is
therefore still excused. The engine's own key-off counts at either time, because
a gateway can go on sending a lower-ranked reading after its engine data stops.

### 3. Who may use it

| Uses `Heard` | Does not |
| --- | --- |
| The shared silent card | `quietSources`, which decides whose readings the detectors trust |
| Each equipment item's silent alarm | Engine state, and whether a generator runs |
| The "Some of..." wording, and a serial device's other talkers | The key-off test, and the age of a pump's switch |

`quietSources` stays out because a live device can still own a stale reading.
A charger that lost its rank days ago leaves its last voltage in Helmcentral's
tree, and a reconnect replays that value as if it had just arrived. Evidence
that the charger still sends says nothing about that old number.

### 4. When the evidence stream is down

The alarm raises as it did before. Holding it back would hide a dead sensor
behind a fault of our own. Helmcentral logs, once per episode, that it judged a
source without the evidence stream, and names the source. The cost is that the
false alarm can return about three minutes into such an outage.

A timestamp that is missing, or more than 5 seconds ahead of Helmcentral's
clock, is no evidence. Values SignalK replays on connect carry the time they
were first sent, so an old one clears nothing.

## Rejected

- **`sourcePolicy=all` on the main stream.** A message does not say which source
  won, so Helmcentral would have to copy SignalK's ranking to choose a value.
- **Polling SignalK's sources list.** It times NMEA 2000 devices only, and
  counts address claims and other traffic that is not a reading.
- **Ignoring the chargers.** Ignoring hides a real failure as well, and lets the
  detectors trust the ignored device's old readings.
- **Watching the sources SignalK hides completely.** It would catch a spare
  device dying. It would also watch the GPS receiver's separate talkers, which
  may come and go with the satellites in view.

## Consequences

- A device SignalK never delivers can die unreported.
- A lower-ranked device is watched only after the main stream has delivered 30
  of its updates, so its death soon after a restart can be missed.
- A lower-ranked device's few delivered updates are far apart, so its threshold
  can be longer than two minutes and its alarm later. This is unchanged.
- A device that stops one reading and keeps sending others is not reported by
  this check. This is unchanged.
- The card still names a device as SignalK does. SignalK kept the name "DST810"
  for an address a solar charger now uses.
