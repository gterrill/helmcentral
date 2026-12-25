# ADR 0312: The CZone Switches Tile Is Removed

## Status

Accepted (2026-12-02). Amends
[ADR 0215](0215-tiles-subscribe-to-live-data.md) (the CZone row leaves the
polled-feeds table),
[ADR 0217](0217-a-wall-display-keeps-its-pages-mounted.md) (the CZone switches
leave the polls that follow the mounted pages),
[ADR 0229](0229-mate-shows-tiles-in-its-answers.md) (the tile is no longer one
of the generator, switches and autopilot tiles that carry controls) and
[ADR 0311](0311-the-hot-water-heater-is-a-switch-item.md) (the switch reader the
heater uses now lives in `signalk_switches.go`, not `czone.go`).
[ADR 0322](0322-a-floorplan-tile-shows-the-boat-and-switches-its-lights.md)
(proposed) would switch the lights a floorplan names.

## Context

The CZone Switches tile listed every circuit under SignalK's
`electrical/switches`, showed each one's state and let the operator switch the
writable ones from the dashboard. It was never tested to the end. Switching a
CZone circuit from SignalK needs a developer switch turned on at the boat, and
nobody has been on board with the time to turn it on and try it. The tile has
sat in the default layout reading switches it could not safely write.

An untested control on a boat is worse than no control. A tap that does nothing
looks like a fault, and a tap that works on the wrong circuit is a fault. The
operator has decided to take the tile out until the boat can test it.

## Decision

Helmcentral stops offering CZone switching. Git history keeps the code, in case
the operator wants to try it again.

### 1. What goes

- **The tile:** the CZone Switches tile, its polling hook and the `czone-switches`
  tile id in the tile list, the sizing tables and the tile host.
- **The API:** `GET /api/czone/switches` and
  `PUT /api/czone/switches/:id/state`, with their handlers and the switch id
  check that only the second one used.
- **Mate:** the prompt no longer lists CZone switches among the things Mate can
  never operate. The hot water heater is still on that list.
- **The default layout:** a fresh install's first page no longer places the tile,
  and the hot water tile moves up into its row.

### 2. What stays

The hot water heater reads and writes its relay through the same SignalK
switch code (ADRs 0307, 0309 and 0311), so that code stays. It moves to
`backend/signalk_switches.go` with its tests, under names that don't say CZone:
`fetchSignalKSwitches`, the tree walk behind it, `parseSwitchState` and
`putSignalKValue`. Nothing about how they behave changes. They still read CZone
banks, Venus relays and GX internal relays alike, because they never knew the
difference.

### 3. Stored state is not migrated

One operator and one boat make a migration more code than it saves.

- **A saved page with a CZone Switches tile** loses the tile on load. The id
  joins the retired tile ids (ADR 0047), which are stripped from saved pages and
  written back. The log names each tile dropped.
- **A layout save that still holds the tile** goes through without it. A browser
  tab opened before the upgrade can send the tile back, and refusing the whole
  layout over a tile the operator can't see would be worse than dropping it. Page
  create and page patch both strip retired ids before they validate. Before this
  change, only the load did.
- **A `settings.yaml`** has no CZone key, so nothing there changes.

## Consequences

- **CZone circuits can't be switched from Helmcentral.** The operator switches
  them from the CZone display, as before the tile existed.
- **The hot water heater is unaffected.** Its tile, its relay, its setup and
  Mate's reading of it all run through the code that stayed.
- **A retired tile id can no longer fail a layout save.** That holds for every
  retired id, not only this one.
- **Reversal costs a revert,** plus a boat trip to turn the developer switch on
  and test it first.
