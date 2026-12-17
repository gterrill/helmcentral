# ADR 0320: Mate Can Give an Item Its Sources

## Status

Accepted (2026-12-18). Amends
[ADR 0314](0314-an-equipment-item-is-a-physical-thing-with-several-sources.md),
which let Mate read an item's `sources` but never set them. Builds on
[ADR 0158](0158-mate-changes-records-through-changesets.md) (changesets) and
[ADR 0319](0319-a-tank-s-pump-runs-from-its-row-for-a-limited-time.md) (tank
pumps).

## Context

The operator asked Mate to set up both macerator pumps. Mate made each item, set
its kind to pump and made it part of its tank, then stopped short: it could not
give the pump its switch. It wrote the switch's path into the item's notes
instead, and the pump panel said "It needs a switch and a tank to empty", though
only the switch was missing. The operator had no idea what to do next.

No ADR gave a reason for keeping `sources` read-only to Mate. ADR 0314 carried
the rule over from the time an item held one source, and the operator's tap on
**Apply** already guards every other change Mate makes.

## Decision

`sources` is writable through a changeset, on create and on update. Mate's change
goes through the checks the item page runs, plus one of its own.

### What Mate's change must pass

- **The item page's checks.** The store refuses a malformed source and one that
  another item holds. The hot water heater's item can't become a generator or a
  pump, and its switch must take commands. That last check asks SignalK, so it
  runs when the operator applies, before the transaction opens, never inside it.
- **No guessed sources.** Each source Mate sets that differs from the stored one
  must be one the boat reports now or Helmcentral has seen: a group Discovery
  lists is judged by Discovery's rule, and a switch by whether SignalK reports its
  `.state` path now. No record keeps switches seen before, so a switch missing
  after a SignalK restart is refused until it's back. A switch that doesn't take commands passes, as it does on the item
  page. With no SignalK data at all, the change is refused, and the refusal says
  why.
- **One item at a time.** Mate never takes a source from another item. The
  refusal names that item and sends the operator to its page, where the swap or
  move is a choice they make.
- **The heater's switch is an admin's.** A changeset knows nothing of who applies
  it, so the apply handler judges this before it opens the transaction, as it
  already did for deleting the heater's item. A non-admin's apply is refused with
  403, and the proposal stays pending.

### What doesn't change

- **Mate operates nothing.** Giving a pump its switch doesn't start it, and Mate
  still can't start or stop a pump, the heater or any circuit.
- **A pump's time limit** stays on the item page. Mate can't set `pump_limit_s`.

## When it fails

- **No SignalK connection:** every new source is refused, with "Helmcentral has no
  SignalK data". Mate tells the operator to set it on the item page.
- **A source on another item:** the card can't be applied. The message names the
  item that holds it.
- **A non-admin applies a change to the heater's switch:** 403, and nothing is
  written.

## Consequences

- One **Apply** sets up a pump that the Tanks tile can run, with no trip to the
  item page.
- The guessed-source check and Discovery share one rule for which sources count
  as reported (`sourceListed`), which reads no store. Calling Discovery itself
  inside a changeset transaction would read the store again and deadlock.
- The pump panel no longer claims both a switch and a tank are missing. It says
  Start appears once the pump is saved with both, and the Pump section lists
  what the item still needs, leaving out the tank line until the equipment list
  has loaded.
- An item created with sources, by Mate or on the item page, gets its
  unusual-reading checks at once, as a saved item does. Before, a created item
  waited for its next save or a restart.
- The heater check at Apply reads the roles outside the transaction, so a role
  assigned in the moment between that check and the apply isn't seen. That is
  accepted: assigning the heater is itself admin only.
