# ADR 0309: Hot Water Is Set Up In One Place

## Status

Accepted (2026-12-02). Amends
[ADR 0307](0307-the-hot-water-heater-runs-on-shore-power-and-spare-charge.md)
(where the relay and the solar chargers are chosen, and the settings routes) and
[ADR 0308](0308-mate-reads-the-hot-water-heater-and-never-switches-it.md)
(where Mate sends the operator). Amended by
[ADR 0310](0310-the-hot-water-heater-is-a-switch-item.md): the form's relay is a
switch item, `hot_water_relay` became `hot_water_heater` (an item id), and a
swap or an edit of that item's source is checked like a new choice.

## Context

Setting up the heater took three stops. The Hot Water tile said "Not set up",
the relay and the solar chargers were two controls among the battery and
alternator roles under Settings > SignalK > Roles, and the timings sat under
Settings > Hot water, whose text pointed back to Roles. Each stop was there
because of how the code was organised, not how the boat is thought about.

The heater's rules also run on the server whether or not a tile exists, and
Mate reads the same settings. A tile is a way in to them. It is never where they
live.

[ADR 0190](0190-first-run-setup-status.md) rejected a
pop-up wizard, because setup is never finished: gear arrives a season later.
This ADR adds a form, not a wizard. It opens when the operator asks for it, and
it opens once after adding a tile to a heater nobody has set up.

## Decision

**One form holds everything about the heater.** `HotWaterSetupForm` holds the
relay, the solar chargers to watch and every timing. Two places render it over
the same draft:

- Settings > Hot water, saved by the settings page's Save bar like the other
  sections.
- The Hot Water tile's **Set up** dialog, with its own Save and Cancel. App owns
  it, the way it owns the ribbon's dialog, so every Hot Water tile opens the
  same one. Adding a Hot Water tile opens it straight away when the heater isn't
  set up. The dialog says the settings are shared by every Hot Water tile and by
  Mate. The wall display has no dialog, so its tile says where the setting is.

**One endpoint saves it.** `GET /api/hot-water/setup` (read tier) returns the
relay, the chargers and the timings in one flat body. `PUT /api/hot-water/setup`
(admin tier) takes all of them and checks everything before it writes anything:
the timings by the rules they had, the relay and the chargers by the shape rules
Roles had, and a changed relay by asking SignalK whether it accepts commands. A
refusal is `{"field": ..., "error": ...}` with the field's own name, so either
form can show it under the control. Only then does it write the two role fields
and the timings. `GET`/`PUT /api/hot-water/settings` are gone, since nothing
else read them.

**Storage stays in `roles:`.** The relay and the chargers remain
`hot_water_relay` and `solar_chargers_to_watch` in the roles block. Item deletes,
`loadHotWaterWiring` and every other reader work as before, and nothing the
operator saved moves. The setup endpoint changes those two fields under
`settingsWriteMu` and leaves the rest of the block alone.

**Roles no longer owns the two fields.** `POST /api/settings` keeps whatever is
stored for them and drops what arrives, so a Roles save from a page that loaded
before the dialog saved can't undo the dialog's work. The relay check moved out
of that path into the setup endpoint.

**Who can change it.** Changing the setup is admin. The read is read tier, so a
session that can only write sees the dialog read-only, with a line saying only
an admin can change it. Pressing the tile's buttons stays write tier.

**Mate's words follow.** With no relay chosen, `hot_water_status` names
Settings > Hot water and the tile's Set up button.

## What fails, and when

- A bad timing refuses the whole save, so the relay is not written. A relay SignalK
  refuses refuses the whole save, so the timings are not written.
- SignalK unreachable while the relay changes is a 502 on `hot_water_relay`. An
  unchanged relay is not asked again, so a change of timing works with SignalK down.
- The two writes are not one transaction, so the order carries the guarantee.
  The timings go first and the roles second. If the roles write fails, the
  previous timings are put back and the save reports the failure. Only a
  failure of that undo, which is logged, leaves the timings changed.
- A roles block that doesn't parse reads as nothing saved for the heater's two
  fields, as the Roles save treats it, so a save here can still choose a relay.
  The read says the roles can't be read and why. A Roles save over such a block
  keeps the two fields when they are still readable in it.
- On the add flow, a failed status read opens nothing. The tile shows its own
  load error.

## Rejected

- **Keep the relay in Roles and only link to it.** It is the three stops again.
- **Move storage to the heater's store.** It breaks item deletes and the
  wiring loader for no gain, and it moves what the operator saved.
- **Make the dialog the only way.** Settings is where an admin looks for a
  setting, and the page's Save bar already saves it.
- **A wizard after adding the tile.** ADR 0190's reasoning holds. The dialog
  opens once, closes without saving, and nothing remembers that it was shown.
