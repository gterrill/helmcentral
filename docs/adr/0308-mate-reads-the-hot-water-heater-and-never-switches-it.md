# ADR 0308: Mate Reads The Hot Water Heater And Never Switches It

## Status

Accepted (2026-12-01). Finishes the plan in
[ADR 0307](0307-the-hot-water-heater-runs-on-shore-power-and-spare-charge.md)
and uses the audience rules of
[ADR 0259](0259-a-mate-tool-says-who-may-call-it.md). Amended by
[ADR 0309](0309-hot-water-is-set-up-in-one-place.md): with no relay chosen, the
tool names Settings > Hot water and the tile's Set up button, not Roles.

## Context

The operator asks "why is the hot water off?" and "will the heater come on?".
The Hot Water tile answers both, but only to someone looking at it. Mate had
no way to read the heater, so it either guessed or said it didn't know.

Mate must never operate the boat. The prompt says so, and the heater joins the
autopilot and the generator on that list.

## Decision

**`hot_water_status` reads the controller's own status.** It returns the relay's
reading (on, off or unknown), the mode, the reason, shore power, the standing
problems, the last five log lines with who made each change, and the settings
that decide the answer. It calls the same `status()` the tile does, so the two
never disagree.

- **Mode and reason agree.** During a manual mode, `reason` repeats the mode in
  the tile's words, including "Switched on outside Helmcentral". `auto_would`
  carries what Auto would do once the operator presses Auto.
- **The relay is what it reads.** A relay that can be read but not written is
  still on or off, and the problem says why it can't be switched. "Unknown" means
  the relay can't be read.
- **Times are boat time.** The tool labels every time with the boat's clock,
  and the controller's own texts use the same 12-hour clock.
- **Audiences:** `effectReads`, so it can reach an audience at all. Alarm and
  watch reviews are denied, because neither has a use for it. An outside
  assistant may be granted it, and the MCP policy offers it switched off, so the
  operator opts in for each token.
- **Mate cannot switch the heater.** There is no write tool and no proposal
  type. The prompt tells Mate to point the operator to the tile's 1 h, 2 h, Off
  and Auto buttons.

## What fails, and when

- With no heater store, the tool fails and says so. It never reports an idle
  heater.
- Before the first controller pass, the heater is "starting" and the mode is
  "not known yet", never Auto.
- With no relay chosen, the tool says so and names Settings > Hot water, or the
  tile's Set up button.

## Rejected

- **Default-on for MCP:** The state of the boat's electrics is the operator's
  to share, token by token.
- **A switch tool behind a confirmation card:** The operator decided Mate stays
  read-only for anything that moves power.
