# Equipment profiles

An equipment profile describes one piece of machinery. It lists the gauges the
machine needs, their display scales, its normal operating ranges and its
service intervals. An equipment item follows a profile, and every tile that
shows the item reads the profile's gauges and bands live. You set a limit once,
and the tile and its alarm both follow it.

Every profile has a `kind`, which says what sort of thing the equipment is. The
kinds are engine, alternator, generator, battery, heater, tank, solar charger,
charger, inverter, circuit, pump, vessel and other. The vessel kind is kept for the
vessel itself, so no ordinary item can use it. The first three also decide which
path suffixes a profile may use:

| `kind` | Covers | Path suffixes |
| --- | --- | --- |
| `engine` | Main propulsion engines | Anything except `phase.` or `total.` |
| `alternator` | Engine-driven alternators | Anything except `phase.` or `total.` |
| `generator` | AC gensets | Must start with `phase.` or `total.` |

## Kinds and generic profiles

Each kind has one **generic profile**. It's built in, it's called by the kind's
name (Engine, Battery, Tank and so on) and it starts out empty: no gauges, no
service jobs and no limits. When you pick a kind for an item in
**Inventory → Equipment**, the item moves onto that kind's generic profile. Then
you can add a make and model if the catalogue or your own list has one.

- **You can edit a generic profile.** Add limits, gauges or service jobs to it
  and every item on that kind's generic profile follows. What you add is
  checked the same way as any other profile.
- **You can't delete one.** **Inventory → Profiles** marks them as built in and
  offers no Delete. If one goes missing from your records it comes back empty
  the next time Helmcentral starts.
- **You can't change its kind or id**, and no other profile may use an id that
  starts with `generic.`. Creating, saving or copying one from the catalogue is
  refused.
- **An item with no profile is Other.** Nothing is converted for you. Items you
  made before kinds existed stay as they are and read as Other until you choose
  a kind. If the item reports from a source, such as a battery, the item's page
  offers a one-click hint, for example "Reports as a battery: make it a
  Battery".
- **An unreadable profile gives no kind.** If an item's profile is missing or
  failed to load, the item's page says so and names the profile, instead of
  showing Other.

A house bank on the generic battery profile isn't ready for the full-bank
charging check, the same as a bank with no profile, because the generic has no
charge limits until you add them.

Your profiles are stored with the rest of your boat's records. You manage them
from **Inventory → Profiles**, where you can add, edit, download and delete
them. **Add from catalogue** there copies one of the profiles that ship with
Helmcentral into your own list, where you can edit it freely. A profile that's
already in your list is greyed out in the catalogue. Your profiles appear under
**Add Tile → From equipment profile…**.

A profile can carry alarm thresholds, so you can open it and read the exact
value at which an alarm will fire.

If you ran an earlier version that kept profiles as files in a folder, run
`helmcentral convert-profile-rules` once to bring them across. It shows what it
would import and changes nothing until you add `--apply`. Helmcentral won't
start while profile files are waiting in the old folder and your profile list is
empty. Its message names this command.

## What ships, and what does not

A catalogue profile may carry a working alarm threshold, but only where the
manufacturer publishes the figure and the profile says so. Every threshold in a
catalogue profile cites its `source`, and a test refuses one that doesn't.

The three catalogue profiles land on both sides of that line:

| Profile | Thresholds |
| --- | --- |
| `cummins-5285862` (alternator) | Shipped, from the Prestolite Electric / Leece-Neville specification |
| `cummins-qsb67-550` (engine) | Empty slots |
| `cummins-onan-13-5kw-60hz` (generator) | Empty slots |

The two Cummins engines ship nothing because Cummins doesn't publish QSB 6.7
setpoints. They're in the operator's manual and in QuickServe. Public material
gives only general operating guidance. Say a forum claims cruise pressure runs
40 to 80, and you set a low oil pressure alarm at 25 psi because of it. That
would raise alarms your ECU doesn't, and it teaches you to ignore the alarm
list. A number nobody can source is worse than no number.

Where a figure is published, withholding it helps nobody, so the alternator
ships its charging window, its sustained output limit and its thermal limit.

Every catalogue profile also carries **green advisory bands** where a published
source exists, each citing it. Those colour the gauge and raise nothing.

Check any shipped threshold against your own installation before relying on it.
A specification describes the machine, not the way yours is mounted, loaded or
cooled.

A tile never holds a copy of a profile's bands. It reads them from the profile of
the equipment it shows, so changing a band changes every tile and every alarm
that uses the profile at once. The tile's own slots only choose which of the
profile's gauges to show, and how.

## Filling in your thresholds

There are two ways, and they give the same result. You can edit the profile in
**Inventory → Profiles**, or you can edit the zones on a gauge in the settings
of a tile that shows the equipment. The tile's form is easier to check against
the gauge layout as you go. Either way the zones are saved to the profile. The
form says which equipment and tiles the change applies to, for example "Applies
to every tile and alarm using Yanmar 4JH (Port engine, Starboard engine)". No
zone belongs to a tile alone.

A zone at any severity other than **Healthy** raises an alarm at its threshold.
It works the same way as any other alarm, with the banner, the CHK lamp,
acknowledgement and every configured notification transport. **Healthy** bands colour the gauge and
raise nothing, which is how advisory ranges work.

From an engine manual you usually want the low oil pressure warning and alarm,
the high coolant temperature warning and derate point, and the overspeed limit.
From an alternator manual, the temperature limit and the output voltage window.

## Format

```json
{
  "schema_version": 1,
  "kind": "engine",
  "id": "cummins-qsb67-550",
  "name": "Cummins QSB 6.7 550",
  "manufacturer": "Cummins",
  "model": "QSB 6.7",
  "rating_hp": 550,
  "source": "where these numbers came from",
  "notes": "shown in the apply dialog",
  "runs_with_item": false,

  "gauges": [
    {
      "path_suffix": "oilPressure",
      "label": "Oil Press",
      "hero": true,
      "display": "radial",
      "quantity": "pressure",
      "unit": "psi",
      "min": 0,
      "max": 100,
      "zones": [
        { "direction": "above", "threshold": 40, "state": "normal",
          "source": "sbmar.com: 40-80 psi at medium to high RPM" },
        { "direction": "below", "threshold": null, "state": "alarm",
          "note": "Low oil pressure: from your manual" }
      ]
    }
  ],

  "service": [
    { "id": "engine-oil", "description": "Engine oil and filter",
      "interval_hours": 250, "interval_months": 12, "first_at_hours": 250,
      "source": "Operator's manual §5-2" }
  ]
}
```

### Fields worth explaining

**`schema_version` and `kind`.** Both are required. `schema_version` is `1`.
Anything else is refused rather than guessed at. `kind` is one of the kinds listed
above, and for an engine, alternator or generator it decides which path suffixes
are legal. A
profile's kind has to suit the equipment that follows it. A profile written
before these fields existed still loads, read as a version 1 engine profile.

**`runs_with_item` says the part runs with the item it's part of.** It's `true`
or `false`, and it belongs to any kind. Leave it out and it reads as `false`.
It matters only for an item you've made part of a larger item, such as an
alternator that's part of an engine (you choose that in the item's **Part of** field).

- **While the larger item is off:** the part raises no "Silent" alarm, and your
  own alarm rules on its readings read as off, as an engine's readings do when
  the engine is off. They fire again as soon as the larger item runs. A gauge,
  group or lamp on its readings, or on those of a sensor it holds, shows a dash
  rather than STALE once the reading is more than 120 seconds old. The Alternator
  tile isn't changed.
- **While it runs:** the part goes on alarm about three minutes after its
  last reading, which is 120 seconds of silence and then the usual 60 second
  wait. If the larger item started more recently than that, the count begins
  when it started.
- **When Helmcentral can't tell:** if the larger item isn't an engine or a
  generator, or its running can't be read, the part is watched like any other.

The generic Alternator profile ships with `runs_with_item: true`. If your copy
of it was made before this field existed, Helmcentral adds `true` to it the
first time it starts, and logs that it did. It does that once. It never changes
a value that's already there, so `false` stays `false`, and if you delete the
field later it stays deleted and reads as `false`. To turn the behaviour off,
set it to `false` or delete it. Every other kind starts without the field. A watermaker
that runs only with the generator needs its own profile of kind Other, with
`"runs_with_item": true`, and the item made part of the generator.

**`path_suffix`, not a full path.** The instance, such as `propulsion.port` or
`electrical.alternator.1`, is the SignalK source of the equipment item that
follows the profile, so one file serves both engines. Map each item to its
source under **Settings → SignalK → Discovery** or on the item's page. The tile
joins the two.

**`hero` marks one gauge as the headline.** At most one per profile. It
renders larger and spans the tile's full width. Leave it out and every gauge is
the same size.

**Zones are a direction and a threshold**, not a from/to pair. `"direction":
"below"` with `"threshold": 15` covers everything below 15. A band has to
anchor to one end of the gauge scale, because that's the only shape that maps
to a single alarm threshold. A band floating in the middle of the range has no
equivalent, so it's rejected.

Thresholds are in the gauge's **display unit**, psi or °C, not SignalK's SI
unit. The conversion happens before the alarm engine sees the value, which is
why the next field matters.

**`quantity` and `unit` must both be recognised** (see
`frontend/src/lib/quantities.ts` and `backend/quantities.go`). An unknown unit
is refused at load time rather than quietly comparing psi against pascals.
These fields decide how your threshold is converted. A gauge declared as a raw
number would compare a Celsius threshold against a Kelvin reading and raise an
alarm that can never clear.

**`"threshold": null` is a slot.** The manufacturer has a number here and the
profile doesn't. It shows as "not set" in the profile so you know to look it
up. It draws no band and raises no alarm, and it isn't filled with a default
nobody chose.

**A threshold that is set must cite its `source`.** A test enforces this for
the catalogue profiles, not for your own. Follow it in yours anyway, because in a
year you'll want to know whether 100 came from the specification or from an
afternoon's guess.

**Service items with no interval are slots too.** They name a job the machine
needs without inventing an interval for it.

## When a profile does not load

A bad profile is skipped, logged and reported. The others still load, and
Inventory names the profile that failed and why. These are the common causes:

- an unknown `unit`, `quantity` or `display`
- a zone whose `direction` is neither `below` nor `above`
- `min` not below `max`
- a zone with a threshold on a gauge that has no scale
- a service item whose `id` isn't lowercase letters, numbers, dots, underscores
  and hyphens
- a generator gauge whose suffix doesn't start with `phase.` or `total.`
- an engine or alternator gauge whose suffix does

## Managing profiles over the API

| Method and path | Does |
| --- | --- |
| `GET /api/equipment-profiles` | Every profile, plus any that failed to load. Takes `?kind=` to filter. |
| `GET /api/equipment-profiles/:id` | One profile. |
| `GET /api/equipment-profiles/:id/download` | The same, as a file attachment. |
| `POST /api/equipment-profiles` | Create. Refuses an id that already exists. |
| `PUT /api/equipment-profiles/:id` | Replace. |
| `DELETE /api/equipment-profiles/:id` | Remove the profile. Refuses a generic profile, which is built in. |
| `GET /api/equipment-kinds` | The kinds in order, each with its label and the id of its generic profile. The vessel kind is marked reserved. |
| `GET /api/equipment-profiles/catalogue` | The profiles that ship with Helmcentral, and whether each is already in your list. |
| `POST /api/equipment-profiles/catalogue/:id` | Copy a catalogue profile into your list. Refuses an id that already exists. A body of `{"id": "new-id"}` saves the copy under another id. |

Every write is validated against the JSON schema and then against the same
rules the loader applies, so the API can't store a profile the dashboard would
refuse. A rejected write comes back with the failing field paths, which is what
**Inventory → Profiles** shows you in its editor.

`GET /api/engine-profiles` and `PUT /api/engine-profiles/:id` still work,
filtered to `kind: engine`.

A profile `id` must be lowercase letters, numbers, dots, underscores and
hyphens, starting with a letter or number.

## Service intervals

The `service` block is the maintenance schedule of every equipment record
that uses the profile. **Inventory → Service schedule** reads it live, so if you
change an interval here, every item using the profile follows at once. An entry
with no interval shows as a job whose interval isn't set yet. It isn't skipped.
An item can change a job's description or intervals, or mark it not applicable,
for itself only. Those changes are marked on the item, and you can reset them
to the profile's values.

Each service `id` is how an item keeps its history for that job, so keep it
stable. Renaming an id reads as removing one job and adding another. Saving a
profile that removes a job some item has history for asks you to confirm and
names the items. The old job's history stays on those items under **No longer
in the profile**. `first_at_hours` and `supersedes` are shown as written, but
they don't yet change when a job falls due. See
[Maintenance](../features/maintenance.md) and
[Set up a maintenance schedule](../how-to/set-up-a-maintenance-schedule.md).

There is no service-due alarm. The Service schedule is a list and a service log,
not a notification.
