# ADR 0319: A Tank's Pump Runs From Its Row, for a Limited Time

## Status

Accepted (2026-12-16). Amends
[ADR 0312](0312-the-czone-switches-tile-is-removed.md), which said Helmcentral
switches no CZone circuit: it now switches the ones an operator gives to a pump
item. Builds on
[ADR 0314](0314-an-equipment-item-is-a-physical-thing-with-several-sources.md)
(kinds, sources, part of),
[ADR 0308](0308-mate-reads-the-hot-water-heater-and-never-switches-it.md) (Mate
switches nothing) and
[ADR 0311](0311-the-hot-water-heater-is-a-switch-item.md) (a switch belongs to an
item).
[ADR 0322](0322-a-floorplan-tile-shows-the-boat-and-switches-its-lights.md)
opens a pump panel from a floorplan.

**Amended 2026-12-28.** The Tanks tile no longer opens a panel. Each tank's row
carries a power button instead (section 8), and the run history moves to the
pump's own page. The floorplan keeps its panel, with the amps added and no
history.

## Context

Emptying a waste tank meant opening the switching display, finding the pump
among some forty circuits, and watching a tank level on another screen. The
operator wanted to run the pump from the tank it empties.

ADR 0312 removed switching because nobody had tested it, and an untested control
is worse than none. Since then a bridge has published the boat's circuits to
SignalK and confirmed each command against the display. Two findings at the boat
shape this decision:

- **A pump started and would not stop.** On 2026-12-16 the bridge started the
  pump, and three stop commands did nothing. The operator stopped it by hand. The
  circuit had separate commands for on and off, and the bridge had sent the
  wrong one.
- **The working stop command is a toggle.** Sent twice, it starts the pump again.
  The display also reports a change about half a second late, so a sender that
  retries too soon undoes its own stop.

A pump left running dry burns out, and one that starts with nobody aboard empties
a tank nobody is watching. The code must therefore assume that a stop can fail.

## Decision

### 1. A pump is an item, and its tank is what it is part of

A new kind, `pump`, holds an ordinary `switch` source and is part of an item that
holds a tank source. That alone puts the control on the tank's row: no second
list maps pumps to tanks. The item also holds `pump_limit_s`, where 0 means 120
seconds and anything else must lie from 10 to 600.

Helmcentral refuses a generator's switch and the hot water heater's, because
other controllers own them.

The heater's own rules put no time limit on what they switch, so the refusal runs
both ways. Helmcentral won't save a pump as the heater, won't turn the heater's
item or its profile into a pump, and if it meets one anyway it sends nothing and
raises "Hot Water Heater Is A Pump". It sends nothing when the heater moves to
another switch either: an Off can be a toggle, and would start a stopped pump. An
Off still waiting for the heater's old switch is dropped once that switch is a
pump's.

### 2. The server owns the run

A controller with its own one-second loop holds at most one run per pump. It
saves the run before it sends the command, so a run that can't be saved never
starts. The saved row keeps the switch path and the stop time, so the stop still
happens after a restart, after the item moves or after someone deletes it.

Within one process the limit runs on the monotonic clock. After a restart only
the wall clock is left. If it has passed the stop time, or has gone backwards,
Helmcentral stops the pump at once.

### 3. One press is one request

`putSwitchOnce` sends a single PUT and resends only after a 401, which SignalK
returns before it acts. It then follows the pending request to its final answer,
for up to 15 seconds. The older writers stay away from pumps: `generatorPut`
resends after any error, and `putSignalKValue` reads "accepted" as "done".

- **A start is never retried.** If its answer never comes, the run stays open
  until its stop time, so a pump that comes on late still has a limit.
- **A start that came on in part** (409, two circuits joined as one switch) is
  stopped at once.
- **An on reading outranks a missing answer.** SignalK can take 20 seconds to give
  up on a start. Once the switch reads on, the limit and Stop act at once, and a
  late refusal changes nothing.
- **The limit always sends a stop,** even when the switch reads off, because the
  off reading may be the late one.
- **A stop is retried** only after a final answer and three more seconds of fresh
  readings that still show on: once before the alarm, then every 30 seconds.
- **Off means three seconds of off.** A shorter gap may be two presses crossing,
  ours and the operator's, so the run stays open and the stop goes out again.

A run Helmcentral started stays with the switch it began on, even if somebody
then gives the item another one: the limit must stop what the start started. A
run begun at the switch follows the item instead, or Stop would switch off
whatever the old choice controls. A stop on a switch that the item no longer
names and that never reads again ends after a minute, unconfirmed. Otherwise the
alarm would stand for good and refuse every Start.

### 4. Current proves pumping

The controller reads `.current` beside the switch's `.state`. PUMPING needs both:
on, and drawing current. Eight seconds on without current switches the pump off.
Five seconds was the first proposal, but current appears up to 2.5 seconds after
on, and the stream and the loop can each add another second.

A switch that publishes no current keeps its time limit and loses the rest: no
amps, no early stop. The row says ON, and the panels say the switch reports no
current.

### 5. An alarm, not a guess

Ten seconds after the first stop, a pump that hasn't read off raises an alarm on
its item: "Pump Still On", or "Pump May Still Be On" when the switch can't be
read. The alarm uses the configured notification services. It makes no sound in
the app, as only the anchor alarm does.

### 6. Who may press

- **Any session with write access** starts and stops a pump and chooses its
  switch. Admin rights would guard the switch choice from people who can already
  press Start.
- **No confirmation dialog.** The operator chose this, for runs from off the
  boat too. On the tile the hold in section 8 is what guards a start. **Start**
  on the floorplan's panel and on the pump's page stays a single press, because
  somebody has already opened the pump to reach it.
- **A wall display** shows state and offers no buttons. The server can't
  identify a wall display, so the interface enforces this.
- **Mate** reads nothing it could press, and can't change the limit.

### 7. Every run is kept

`pump_runs` stores when a run started, how long it ran, who started it, why it
ended and the tank level on each side. The level after is read 20 seconds after
off, because the sender lagged by about nine seconds in the trial. A run begun at
the switch is stored only if Helmcentral saw it come on and, where current is
reported, saw it draw some. Only the pump's own page lists them.

### 8. The row is the control

A power button ends the row of each tank that has a pump. Two pumps on one tank
get a line each. The row's figures are the server's: amps and time left.

- **Hold 800 ms to start.** The popup used to put a second, deliberate press
  between a finger and a motor. Without it, one stray touch on the tile could
  start a pump, so the press must last as long as the autopilot's.
- **One tap to stop.** A stop must never be the harder of the two.
- **A press keeps the intent it began with.** A hold that starts the pump turns
  the button into Stop under the finger, and lifting it sends nothing. A press
  that began as Stop never starts.
- **A greyed button explains itself** when tapped: SignalK takes no commands for
  the switch, or the session can only view.
- **A wall display** draws the same mark and takes no press.

## What it cannot do

- **Stop a pump it can't reach.** If Helmcentral, SignalK or the network dies,
  the pump runs on. The bridge needs its own maximum on-time, set a little longer
  than the limit here, before anyone starts a pump from off the boat.
- **Know the seacock is open,** or that discharge is allowed where the boat lies.
- **Tell a crossed press from a real start** in the three seconds after a stop.
  It treats both as crossed and stops the pump.

## Considered and rejected

- **A general switch panel,** the tile ADR 0312 removed. It offers forty circuits
  to reach two.
- **A browser timer.** It dies with the tab, and the pump runs on.
- **A stop at a tank level.** The sender lags, reads in steps, and can't be
  trusted near empty.
- **Remembering a failed start** so that a pump coming on late, after its run had
  closed, was still ours to stop. Two reviews found four faults in it: it forgot
  across a restart or a second start, and it could stop a pump that somebody had
  started at its own switch. Such a pump now counts as begun at the switch. The
  row shows it and offers Stop, and the bridge's maximum on-time is what limits it.
- **Retrying a start.** On a toggle, the second start is a stop.

## Consequences

- **Helmcentral can now start a motor** through SignalK that nothing else aboard
  is watching. Release waits until each pump has started and stopped with the
  operator at the display.
- **A second event,** `pumps-state`, streams every second. `tanks-state` runs every
  ten, too slowly for a run that may last ten seconds.
- **The tank row needs no level to stop a pump.** A tank whose sender goes quiet
  leaves the tile, so the pump's own page has Start and Stop too.
